package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xingtianwuganqi/go-admin-framework/core"
	"github.com/xingtianwuganqi/go-admin-framework/internal/security"
	"github.com/xingtianwuganqi/go-admin-framework/internal/viewmodel"
	"github.com/xingtianwuganqi/go-admin-framework/ui/pages"
)

type authed struct {
	session   core.Session
	principal core.Principal
	tokenHash string
}

func isHTMX(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("HX-Request"), "true")
}

func (s *Server) requireAuth(w http.ResponseWriter, r *http.Request, requestID string) (*authed, bool) {
	a, ok := s.loadSession(r)
	if !ok {
		s.unauthenticated(w, r, requestID)
		return nil, false
	}
	if r.Method == http.MethodPost {
		token := r.PostForm.Get("_csrf")
		if token == "" {
			token = r.Header.Get("X-CSRF-Token")
		}
		if token == "" || !security.ConstantTimeEqual(token, a.session.CSRFToken) {
			s.renderError(w, r, requestID, http.StatusForbidden, a.principal, "")
			return nil, false
		}
	}
	return a, true
}

func (s *Server) loadSession(r *http.Request) (*authed, bool) {
	cookie, err := r.Cookie(s.cfg.CookieName)
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	hash := security.HashToken(cookie.Value)
	sess, err := s.deps.Sessions.Get(r.Context(), hash)
	if err != nil {
		return nil, false
	}
	now := s.now()
	if sess.UserID == "" || !now.Before(sess.ExpiresAt) {
		_ = s.deps.Sessions.Delete(r.Context(), hash)
		return nil, false
	}
	if now.Sub(sess.LastSeenAt) >= s.cfg.SessionIdle {
		_ = s.deps.Sessions.Delete(r.Context(), hash)
		return nil, false
	}
	principal, err := s.deps.Authenticator.Resolve(r.Context(), sess.UserID)
	if err != nil || principal.ID == "" || principal.ID != sess.UserID {
		_ = s.deps.Sessions.Delete(r.Context(), hash)
		return nil, false
	}
	if err := s.deps.Sessions.Touch(r.Context(), hash, now); err != nil {
		return nil, false
	}
	sess.LastSeenAt = now
	return &authed{session: sess, principal: principal, tokenHash: hash}, true
}

func (s *Server) unauthenticated(w http.ResponseWriter, r *http.Request, requestID string) {
	loginURL := s.cfg.BasePath + "/login"
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", loginURL)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		http.Redirect(w, r, loginURL, http.StatusSeeOther)
		return
	}
	s.renderError(w, r, requestID, http.StatusUnauthorized, core.Principal{}, "")
}

func (s *Server) authorize(ctx context.Context, actor core.Principal, req core.AccessRequest) (bool, error) {
	ok, err := s.deps.Authorizer.Allowed(ctx, actor, req)
	if err != nil {
		return false, err
	}
	return ok, nil
}

func (s *Server) requireAccess(w http.ResponseWriter, r *http.Request, requestID string, actor core.Principal, req core.AccessRequest) bool {
	ok, err := s.authorize(r.Context(), actor, req)
	if err != nil {
		s.logger.Error("admin: authorization error", "request_id", requestID, "resource", req.Resource, "error", err)
		s.renderError(w, r, requestID, http.StatusInternalServerError, actor, "")
		return false
	}
	if !ok {
		s.auditDenied(r, actor, req)
		s.renderError(w, r, requestID, http.StatusForbidden, actor, "")
		return false
	}
	return true
}

func (s *Server) auditDenied(r *http.Request, actor core.Principal, req core.AccessRequest) {
	_ = s.appendAudit(r, core.AuditEvent{
		Time: s.now(), RequestID: r.Header.Get("X-Request-ID"), ActorID: actor.ID,
		Resource: req.Resource, RecordID: req.RecordID, Operation: req.Operation,
		Action: req.Action, Outcome: "denied", ErrorCode: "forbidden",
	})
}

func (s *Server) appendAudit(r *http.Request, event core.AuditEvent) error {
	if event.Time.IsZero() {
		event.Time = s.now()
	}
	if event.RequestID == "" {
		event.RequestID = r.Header.Get("X-Request-ID")
	}
	return s.deps.Audit.Append(r.Context(), event)
}

func (s *Server) handleLoginGet(w http.ResponseWriter, r *http.Request, requestID string) {
	if _, ok := s.loadSession(r); ok {
		http.Redirect(w, r, s.cfg.BasePath+"/", http.StatusSeeOther)
		return
	}
	token, ok := s.loginCSRFToken(r)
	if !ok {
		var err error
		token, err = security.NewToken()
		if err != nil {
			s.renderError(w, r, requestID, http.StatusInternalServerError, core.Principal{}, "")
			return
		}
		s.setLoginCSRFCookie(w, token)
	}
	vm := viewmodel.Login{
		Page: viewmodel.Page{
			Title:      "Sign in",
			AdminTitle: s.cfg.Title,
			BasePath:   s.cfg.BasePath,
			RequestID:  requestID,
			Assets:     s.assetPaths(),
		},
		CSRF: token,
	}
	s.render(w, r, http.StatusOK, pages.Login(vm))
}

func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request, requestID string) {
	token, ok := s.loginCSRFToken(r)
	formToken := r.PostForm.Get("_csrf")
	if !ok || formToken == "" || !security.ConstantTimeEqual(token, formToken) {
		s.renderError(w, r, requestID, http.StatusForbidden, core.Principal{}, "")
		return
	}
	username := strings.TrimSpace(r.PostForm.Get("username"))
	password := r.PostForm.Get("password")
	if len(username) > 128 || utf8.RuneCountInString(password) > 1024 {
		s.renderLoginError(w, r, requestID, http.StatusUnauthorized, "Invalid username or password.", username)
		return
	}
	ip := security.ClientIP(r)
	if !s.limiter.Allow(strings.ToLower(username), ip) {
		w.Header().Set("Retry-After", "60")
		s.renderLoginError(w, r, requestID, http.StatusTooManyRequests, "Too many attempts. Try again in a minute.", username)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.QueryTimeout)
	defer cancel()
	principal, err := s.deps.Authenticator.Authenticate(ctx, username, password)
	if err == nil && principal.ID == "" {
		err = errors.New("authenticator returned an empty principal id")
	}
	if err != nil {
		hashed := sha256.Sum256([]byte(strings.ToLower(username)))
		_ = s.appendAudit(r, core.AuditEvent{
			Time: s.now(), RequestID: requestID, ActorID: "login:" + hex.EncodeToString(hashed[:8]),
			Action: "login", Outcome: "failure", ErrorCode: "invalid_credentials",
		})
		s.renderLoginError(w, r, requestID, http.StatusUnauthorized, "Invalid username or password.", username)
		return
	}
	now := s.now()
	if old, err := r.Cookie(s.cfg.CookieName); err == nil && old.Value != "" {
		if err := s.deps.Sessions.Delete(r.Context(), security.HashToken(old.Value)); err != nil && !errors.Is(err, core.ErrNotFound) {
			s.logger.Error("admin: old session delete failed", "request_id", requestID, "error", err)
			s.renderError(w, r, requestID, http.StatusServiceUnavailable, core.Principal{}, "")
			return
		}
	}
	sessionToken, err := security.NewToken()
	if err != nil {
		s.renderError(w, r, requestID, http.StatusInternalServerError, core.Principal{}, "")
		return
	}
	csrf, err := security.NewToken()
	if err != nil {
		s.renderError(w, r, requestID, http.StatusInternalServerError, core.Principal{}, "")
		return
	}
	sess := core.Session{
		UserID:     principal.ID,
		CSRFToken:  csrf,
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  now.Add(s.cfg.SessionAbsolute),
	}
	if err := s.deps.Sessions.Create(r.Context(), security.HashToken(sessionToken), sess); err != nil {
		s.logger.Error("admin: session create failed", "request_id", requestID, "error", err)
		s.renderError(w, r, requestID, http.StatusServiceUnavailable, core.Principal{}, "")
		return
	}
	s.setSessionCookie(w, sessionToken, sess.ExpiresAt)
	s.clearLoginCSRFCookie(w)
	_ = s.appendAudit(r, core.AuditEvent{
		Time: now, RequestID: requestID, ActorID: principal.ID, Action: "login", Outcome: "success",
	})
	http.Redirect(w, r, s.cfg.BasePath+"/", http.StatusSeeOther)
}

func (s *Server) renderLoginError(w http.ResponseWriter, r *http.Request, requestID string, status int, message, username string) {
	token, err := security.NewToken()
	if err != nil {
		s.renderError(w, r, requestID, http.StatusInternalServerError, core.Principal{}, "")
		return
	}
	s.setLoginCSRFCookie(w, token)
	vm := viewmodel.Login{
		Page: viewmodel.Page{
			Title:      "Sign in",
			AdminTitle: s.cfg.Title,
			BasePath:   s.cfg.BasePath,
			RequestID:  requestID,
			Assets:     s.assetPaths(),
		},
		CSRF:     token,
		Username: username,
		Error:    message,
	}
	s.render(w, r, status, pages.Login(vm))
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, requestID string) {
	a, ok := s.requireAuth(w, r, requestID)
	if !ok {
		return
	}
	if err := s.deps.Sessions.Delete(r.Context(), a.tokenHash); err != nil && !errors.Is(err, core.ErrNotFound) {
		s.logger.Error("admin: session delete failed on logout", "request_id", requestID, "error", err)
		s.renderError(w, r, requestID, http.StatusServiceUnavailable, a.principal, "")
		return
	}
	s.clearSessionCookie(w)
	_ = s.appendAudit(r, core.AuditEvent{
		Time: s.now(), RequestID: requestID, ActorID: a.principal.ID, Action: "logout", Outcome: "success",
	})
	http.Redirect(w, r, s.cfg.BasePath+"/login", http.StatusSeeOther)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.CookieName,
		Value:    token,
		Path:     s.cfg.BasePath,
		Expires:  expires,
		MaxAge:   int(s.cfg.SessionAbsolute.Seconds()),
		HttpOnly: true,
		Secure:   s.cfg.SecureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.CookieName,
		Value:    "",
		Path:     s.cfg.BasePath,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		Secure:   s.cfg.SecureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) loginCSRFCookieName() string { return s.cfg.CookieName + "_login" }

func (s *Server) loginCSRFToken(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(s.loginCSRFCookieName())
	if err != nil {
		return "", false
	}
	return s.tokens.Verify(cookie.Value)
}

func (s *Server) setLoginCSRFCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.loginCSRFCookieName(),
		Value:    s.tokens.Sign(token),
		Path:     s.cfg.BasePath,
		MaxAge:   600,
		Expires:  s.now().Add(10 * time.Minute),
		HttpOnly: true,
		Secure:   s.cfg.SecureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearLoginCSRFCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.loginCSRFCookieName(),
		Value:    "",
		Path:     s.cfg.BasePath,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		Secure:   s.cfg.SecureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}

func isContextTimeout(err error) bool {
	return errors.Is(err, context.DeadlineExceeded)
}

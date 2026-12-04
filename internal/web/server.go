// Package web implements the net/http surface of the admin framework.
package web

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/xingtianwuganqi/go-admin-framework/core"
	"github.com/xingtianwuganqi/go-admin-framework/internal/registry"
	"github.com/xingtianwuganqi/go-admin-framework/internal/security"
	"github.com/xingtianwuganqi/go-admin-framework/internal/viewmodel"
	"github.com/xingtianwuganqi/go-admin-framework/ui/assets"
	"github.com/xingtianwuganqi/go-admin-framework/ui/pages"
)

const csp = "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// Options configures the web server.
type Options struct {
	Config   core.Config
	Registry *registry.Registry
	Deps     core.Dependencies
	Assets   fs.FS
	Now      func() time.Time
}

// Server is the admin http.Handler. It is immutable after construction.
type Server struct {
	cfg          core.Config
	reg          *registry.Registry
	deps         core.Dependencies
	logger       *slog.Logger
	assets       fs.FS
	tokens       *security.Tokens
	limiter      *security.Limiter
	actionTokens *security.ActionTokens
	flash        *security.FlashStore
	now          func() time.Time
	assetVersion string
}

// New builds an admin request handler.
func New(opts Options) (*Server, error) {
	if opts.Registry == nil {
		return nil, errors.New("web: registry is required")
	}
	if opts.Deps.Authenticator == nil || opts.Deps.Sessions == nil || opts.Deps.Authorizer == nil || opts.Deps.Audit == nil {
		return nil, errors.New("web: authenticator, session store, authorizer and audit sink are required")
	}
	tokens, err := security.NewTokens()
	if err != nil {
		return nil, err
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	logger := opts.Deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	assetFS := opts.Assets
	if assetFS == nil {
		assetFS = assets.FS()
	}
	s := &Server{
		cfg:          opts.Config,
		reg:          opts.Registry,
		deps:         opts.Deps,
		logger:       logger,
		assets:       assetFS,
		tokens:       tokens,
		limiter:      security.NewLimiter(security.LimiterOptions{PerAccount: opts.Config.LoginAttemptsPerAccount, PerIP: opts.Config.LoginAttemptsPerIP, Window: opts.Config.LoginRateWindow, Now: now}),
		actionTokens: security.NewActionTokens(15*time.Minute, 10000),
		flash:        security.NewFlashStore(5*time.Minute, 1000),
		now:          now,
		assetVersion: assets.Version(),
	}
	return s, nil
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID := newRequestID()
	w.Header().Set("X-Request-ID", requestID)
	s.setSecurityHeaders(w)
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logger.Error("admin: panic recovered", "request_id", requestID, "panic", fmt.Sprint(recovered))
			s.renderError(w, r, requestID, http.StatusInternalServerError, core.Principal{}, "")
		}
	}()

	if s.cfg.BasePath != "" && r.URL.Path == s.cfg.BasePath {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET")
			s.renderError(w, r, requestID, http.StatusMethodNotAllowed, core.Principal{}, "")
			return
		}
		http.Redirect(w, r, s.cfg.BasePath+"/", http.StatusMovedPermanently)
		return
	}
	if !strings.HasPrefix(r.URL.Path, s.cfg.BasePath+"/") {
		s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
		return
	}

	if r.Method == http.MethodPost {
		if err := s.parsePostForm(w, r); err != nil {
			status := http.StatusBadRequest
			if errors.As(err, new(*http.MaxBytesError)) {
				status = http.StatusRequestEntityTooLarge
			}
			if errors.Is(err, errUnsupportedMediaType) {
				status = http.StatusUnsupportedMediaType
			}
			s.renderError(w, r, requestID, status, core.Principal{}, "")
			return
		}
		if err := security.CheckOrigin(r, s.cfg.PublicOrigin); err != nil {
			s.renderError(w, r, requestID, http.StatusForbidden, core.Principal{}, "")
			return
		}
	}

	rel := strings.TrimPrefix(r.URL.EscapedPath(), s.cfg.BasePath)
	segments, err := splitPath(rel)
	if err != nil {
		s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
		return
	}
	if len(segments) == 0 {
		if !s.methodAllowed(w, r, http.MethodGet) {
			s.renderError(w, r, requestID, http.StatusMethodNotAllowed, core.Principal{}, "")
			return
		}
		s.handleDashboard(w, r, requestID)
		return
	}

	switch segments[0] {
	case "login":
		s.routeLogin(w, r, requestID, segments)
	case "logout":
		s.routeLogout(w, r, requestID, segments)
	case "assets":
		s.routeAssets(w, r, requestID, segments)
	case "r":
		s.routeResource(w, r, requestID, segments)
	default:
		s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
	}
}

func (s *Server) routeLogin(w http.ResponseWriter, r *http.Request, requestID string, seg []string) {
	if len(seg) != 1 {
		s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		s.handleLoginGet(w, r, requestID)
	case http.MethodPost:
		s.handleLoginPost(w, r, requestID)
	default:
		w.Header().Set("Allow", "GET, POST")
		s.renderError(w, r, requestID, http.StatusMethodNotAllowed, core.Principal{}, "")
	}
}

func (s *Server) routeLogout(w http.ResponseWriter, r *http.Request, requestID string, seg []string) {
	if len(seg) != 1 {
		s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		s.renderError(w, r, requestID, http.StatusMethodNotAllowed, core.Principal{}, "")
		return
	}
	s.handleLogout(w, r, requestID)
}

func (s *Server) routeResource(w http.ResponseWriter, r *http.Request, requestID string, seg []string) {
	if len(seg) < 2 {
		s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
		return
	}
	desc, ok := s.reg.Lookup(seg[1])
	if !ok {
		s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
		return
	}
	s.routeResourceDesc(w, r, requestID, desc, seg[2:])
}

func (s *Server) routeResourceDesc(w http.ResponseWriter, r *http.Request, requestID string, desc *registry.Descriptor, tail []string) {
	switch len(tail) {
	case 0:
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			s.handleList(w, r, requestID, desc)
		case http.MethodPost:
			s.handleCreate(w, r, requestID, desc)
		default:
			w.Header().Set("Allow", "GET, POST")
			s.renderError(w, r, requestID, http.StatusMethodNotAllowed, core.Principal{}, "")
		}
	case 1:
		if tail[0] != "new" {
			s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET")
			s.renderError(w, r, requestID, http.StatusMethodNotAllowed, core.Principal{}, "")
			return
		}
		s.handleNewForm(w, r, requestID, desc)
	case 2:
		if tail[0] != "records" {
			s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			s.handleDetail(w, r, requestID, desc, tail[1])
		case http.MethodPost:
			s.handleUpdate(w, r, requestID, desc, tail[1])
		default:
			w.Header().Set("Allow", "GET, POST")
			s.renderError(w, r, requestID, http.StatusMethodNotAllowed, core.Principal{}, "")
		}
	case 3:
		if tail[0] != "records" {
			s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
			return
		}
		switch tail[2] {
		case "edit":
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET")
				s.renderError(w, r, requestID, http.StatusMethodNotAllowed, core.Principal{}, "")
				return
			}
			s.handleEditForm(w, r, requestID, desc, tail[1])
		case "delete":
			if r.Method != http.MethodPost {
				w.Header().Set("Allow", "POST")
				s.renderError(w, r, requestID, http.StatusMethodNotAllowed, core.Principal{}, "")
				return
			}
			s.handleDelete(w, r, requestID, desc, tail[1])
		default:
			s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
		}
	case 4:
		if tail[0] != "records" || tail[2] != "actions" || tail[3] == "" {
			s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			s.handleActionGet(w, r, requestID, desc, tail[1], tail[3])
		case http.MethodPost:
			s.handleActionPost(w, r, requestID, desc, tail[1], tail[3])
		default:
			w.Header().Set("Allow", "GET, POST")
			s.renderError(w, r, requestID, http.StatusMethodNotAllowed, core.Principal{}, "")
		}
	default:
		s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
	}
}

func (s *Server) methodAllowed(w http.ResponseWriter, r *http.Request, allowed ...string) bool {
	for _, m := range allowed {
		if r.Method == m {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(allowed, ", "))
	return false
}

func (s *Server) setSecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
	h.Add("Vary", "HX-Request")
}

var errUnsupportedMediaType = errors.New("web: unsupported media type")

func (s *Server) parsePostForm(w http.ResponseWriter, r *http.Request) error {
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		return errUnsupportedMediaType
	}
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		return errUnsupportedMediaType
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxBodyBytes)
	if err := r.ParseForm(); err != nil {
		return err
	}
	return nil
}

func splitPath(rel string) ([]string, error) {
	if rel == "" || rel == "/" {
		return nil, nil
	}
	if !strings.HasPrefix(rel, "/") {
		return nil, errors.New("invalid path")
	}
	rawParts := strings.Split(strings.TrimPrefix(rel, "/"), "/")
	if len(rawParts) > 0 && rawParts[len(rawParts)-1] == "" {
		return nil, errors.New("trailing slash")
	}
	parts := make([]string, 0, len(rawParts))
	for _, raw := range rawParts {
		if raw == "" {
			return nil, errors.New("empty segment")
		}
		part, err := url.PathUnescape(raw)
		if err != nil || part == "" || part == "." || part == ".." ||
			strings.ContainsAny(part, "/\\\x00") {
			return nil, errors.New("invalid path segment")
		}
		parts = append(parts, part)
	}
	return parts, nil
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, component templ.Component) {
	var buf bytes.Buffer
	if err := component.Render(r.Context(), &buf); err != nil {
		s.logger.Error("admin: render failed", "request_id", w.Header().Get("X-Request-ID"), "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, requestID string, status int, actor core.Principal, message string) {
	title, msg, showLogin := errorText(status)
	if message != "" {
		msg = message
	}
	vm := viewmodel.Error{
		Page: viewmodel.Page{
			Title:      title,
			AdminTitle: s.cfg.Title,
			BasePath:   s.cfg.BasePath,
			RequestID:  requestID,
			Actor:      actor,
			Assets:     s.assetPaths(),
		},
		Status:    status,
		Title:     title,
		Message:   msg,
		LoginURL:  s.cfg.BasePath + "/login",
		ShowLogin: showLogin,
	}
	s.render(w, r, status, pages.ErrorPage(vm))
}

func errorText(status int) (title, message string, showLogin bool) {
	switch status {
	case http.StatusBadRequest:
		return "Invalid request", "The request could not be processed. Check the submitted values and try again.", false
	case http.StatusUnauthorized:
		return "Sign in required", "Your session has ended or you are not signed in. Sign in again to continue.", true
	case http.StatusForbidden:
		return "Access denied", "You do not have permission to perform this action.", false
	case http.StatusNotFound:
		return "Not found", "The requested page or record does not exist.", false
	case http.StatusConflict:
		return "Conflict", "The record changed while you were editing it, or the operation is no longer valid. Reload and try again.", false
	case http.StatusRequestEntityTooLarge:
		return "Request too large", "The submitted form exceeded the allowed size.", false
	case http.StatusUnsupportedMediaType:
		return "Unsupported request", "Only application/x-www-form-urlencoded forms are accepted.", false
	case http.StatusTooManyRequests:
		return "Too many attempts", "Too many requests were made. Wait a moment and try again.", false
	case http.StatusServiceUnavailable:
		return "Temporarily unavailable", "The service is temporarily unavailable. Try again shortly.", false
	case http.StatusGatewayTimeout:
		return "Request timed out", "The operation took too long and was cancelled.", false
	default:
		return "Something went wrong", "An unexpected error occurred. Quote the request ID when contacting support.", false
	}
}

func (s *Server) assetPaths() viewmodel.Assets {
	v := url.QueryEscape(s.assetVersion)
	base := s.cfg.BasePath + "/assets/"
	return viewmodel.Assets{
		CSS:  base + "app.css?v=" + v,
		JS:   base + "admin.js?v=" + v,
		HTMX: base + "htmx.min.js?v=" + v,
	}
}

func (s *Server) routeAssets(w http.ResponseWriter, r *http.Request, requestID string, seg []string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET")
		s.renderError(w, r, requestID, http.StatusMethodNotAllowed, core.Principal{}, "")
		return
	}
	if len(seg) < 2 {
		s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
		return
	}
	name := strings.Join(seg[1:], "/")
	if !fs.ValidPath(name) || strings.Contains(name, "..") {
		s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
		return
	}
	data, err := fs.ReadFile(s.assets, name)
	if err != nil {
		s.renderError(w, r, requestID, http.StatusNotFound, core.Principal{}, "")
		return
	}
	ext := path.Ext(name)
	contentType := mime.TypeByExtension(ext)
	switch ext {
	case ".css":
		contentType = "text/css; charset=utf-8"
	case ".js":
		contentType = "text/javascript; charset=utf-8"
	case ".svg":
		contentType = "image/svg+xml"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	etag := `"` + s.assetVersion + "-" + name + `"`
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if match := r.Header.Get("If-None-Match"); match == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func newRequestID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(buf)
}

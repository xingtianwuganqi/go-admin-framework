package web

import (
	"context"
	"net/http"

	"github.com/xingtianwuganqi/go-admin-framework/core"
	"github.com/xingtianwuganqi/go-admin-framework/internal/registry"
	"github.com/xingtianwuganqi/go-admin-framework/internal/security"
	"github.com/xingtianwuganqi/go-admin-framework/internal/validate"
	"github.com/xingtianwuganqi/go-admin-framework/internal/viewmodel"
	"github.com/xingtianwuganqi/go-admin-framework/ui/pages"
)

func (s *Server) handleActionGet(w http.ResponseWriter, r *http.Request, requestID string, d *registry.Descriptor, id, actionName string) {
	a, ok := s.requireAuth(w, r, requestID)
	if !ok {
		return
	}
	action, ok := d.Action(actionName)
	if !ok {
		s.renderError(w, r, requestID, http.StatusNotFound, a.principal, "")
		return
	}
	if !d.Allows(core.OpRead) {
		s.renderError(w, r, requestID, http.StatusForbidden, a.principal, "")
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{
		Resource: d.Name(), Operation: core.OpAction, Action: action.Name, RecordID: id,
	}) {
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{
		Resource: d.Name(), Operation: core.OpRead, RecordID: id,
	}) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.QueryTimeout)
	defer cancel()
	rec, err := d.Provider().Get(ctx, id, nil)
	if err != nil {
		s.renderProviderError(w, r, requestID, a.principal, err)
		return
	}
	intent, err := s.issueActionToken(a.principal, d, rec.ID, action.Name)
	if err != nil {
		s.renderError(w, r, requestID, http.StatusInternalServerError, a.principal, "")
		return
	}
	s.renderActionPage(w, r, requestID, a, d, rec.ID, action, intent, nil, nil, http.StatusOK, "")
}

func (s *Server) handleActionPost(w http.ResponseWriter, r *http.Request, requestID string, d *registry.Descriptor, id, actionName string) {
	a, ok := s.requireAuth(w, r, requestID)
	if !ok {
		return
	}
	action, ok := d.Action(actionName)
	if !ok {
		s.renderError(w, r, requestID, http.StatusNotFound, a.principal, "")
		return
	}
	if !d.Allows(core.OpRead) {
		s.renderError(w, r, requestID, http.StatusForbidden, a.principal, "")
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{
		Resource: d.Name(), Operation: core.OpAction, Action: action.Name, RecordID: id,
	}) {
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{
		Resource: d.Name(), Operation: core.OpRead, RecordID: id,
	}) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.QueryTimeout)
	defer cancel()
	rec, err := d.Provider().Get(ctx, id, nil)
	if err != nil {
		s.renderProviderError(w, r, requestID, a.principal, err)
		return
	}
	token := r.PostForm.Get("_intent")
	used, valid := s.actionTokens.Consume(token, security.ActionClaim{
		ActorID: a.principal.ID, Resource: d.Name(), RecordID: rec.ID, Action: action.Name,
	})
	if used {
		_ = s.appendAudit(r, core.AuditEvent{
			Time: s.now(), RequestID: requestID, ActorID: a.principal.ID, Resource: d.Name(),
			RecordID: rec.ID, Operation: core.OpAction, Action: action.Name, Outcome: "duplicate",
			ErrorCode: "replayed",
		})
		s.renderError(w, r, requestID, http.StatusConflict, a.principal,
			"This confirmation was already used. Open the action again to submit a new request.")
		return
	}
	if !valid {
		s.renderError(w, r, requestID, http.StatusForbidden, a.principal,
			"The confirmation expired or is invalid. Open the action again.")
		return
	}
	fields := action.Fields
	parsed, err := validate.ParseForm(r.PostForm, fields, validate.ModeAction)
	if err != nil {
		newToken, tokErr := s.issueActionToken(a.principal, d, rec.ID, action.Name)
		if tokErr != nil {
			s.renderError(w, r, requestID, http.StatusInternalServerError, a.principal, "")
			return
		}
		s.renderActionPage(w, r, requestID, a, d, rec.ID, action, newToken, nil, nil, http.StatusBadRequest, "The request contained unsupported fields.")
		return
	}
	if len(parsed.Errors) > 0 {
		newToken, tokErr := s.issueActionToken(a.principal, d, rec.ID, action.Name)
		if tokErr != nil {
			s.renderError(w, r, requestID, http.StatusInternalServerError, a.principal, "")
			return
		}
		s.renderActionPage(w, r, requestID, a, d, rec.ID, action, newToken, parsed.Raw, parsed.Errors, http.StatusUnprocessableEntity, "")
		return
	}
	reason := ""
	if v, ok := parsed.Values["reason"].(string); ok {
		reason = sanitizeReason(v)
	}
	if err := s.appendAudit(r, core.AuditEvent{
		Time: s.now(), RequestID: requestID, ActorID: a.principal.ID, Resource: d.Name(),
		RecordID: rec.ID, Operation: core.OpAction, Action: action.Name, Outcome: "intent",
		Reason: reason,
	}); err != nil {
		s.renderError(w, r, requestID, http.StatusServiceUnavailable, a.principal, "")
		return
	}
	values := make(map[string]any, len(parsed.Values))
	for k, v := range parsed.Values {
		values[k] = v
	}
	result, err := action.Handler(ctx, core.ActionInput{
		Actor: a.principal, RecordID: rec.ID, Values: values, IdempotencyKey: token,
	})
	if err != nil {
		_ = s.appendAudit(r, core.AuditEvent{
			Time: s.now(), RequestID: requestID, ActorID: a.principal.ID, Resource: d.Name(),
			RecordID: rec.ID, Operation: core.OpAction, Action: action.Name, Outcome: "failure",
			ErrorCode: core.ErrorCode(err), Reason: reason,
		})
		if isValidation(err) || isConflict(err) {
			newToken, tokErr := s.issueActionToken(a.principal, d, rec.ID, action.Name)
			if tokErr != nil {
				s.renderError(w, r, requestID, http.StatusInternalServerError, a.principal, "")
				return
			}
			fe := core.FieldErrors(err)
			msg := "The action was rejected. Review the values and try again."
			if isConflict(err) {
				msg = "The record is no longer in a state that allows this action."
			}
			s.renderActionPage(w, r, requestID, a, d, rec.ID, action, newToken, parsed.Raw, fe, statusForError(err), msg)
			return
		}
		s.renderProviderError(w, r, requestID, a.principal, err)
		return
	}
	if err := s.appendAudit(r, core.AuditEvent{
		Time: s.now(), RequestID: requestID, ActorID: a.principal.ID, Resource: d.Name(),
		RecordID: rec.ID, Operation: core.OpAction, Action: action.Name, Outcome: "success",
		Reason: reason,
	}); err != nil {
		s.auditOutcomeWarning(w, r, requestID, a.principal)
		return
	}
	msg := result.Message
	if msg == "" {
		msg = "Action completed."
	}
	s.redirectWithFlash(w, r, recordURL(s, d, rec.ID), "success", msg)
}

func (s *Server) issueActionToken(actor core.Principal, d *registry.Descriptor, recordID, action string) (string, error) {
	return s.actionTokens.Issue(security.ActionClaim{
		ActorID: actor.ID, Resource: d.Name(), RecordID: recordID, Action: action,
	})
}

func (s *Server) renderActionPage(w http.ResponseWriter, r *http.Request, requestID string, a *authed, d *registry.Descriptor, recordID string, action core.Action, intent string, raw map[string]string, errs map[string]string, status int, message string) {
	detail := recordURL(s, d, recordID)
	vm := viewmodel.Action{
		Page:           s.basePage(r, a, action.Label, resourceBase(s, d)),
		ResourceName:   d.Name(),
		ResourceLabel:  d.Label(),
		Group:          d.Group(),
		RecordID:       recordID,
		ActionName:     action.Name,
		ActionLabel:    action.Label,
		ConfirmMessage: action.ConfirmMessage,
		Fields:         s.buildFormFields(action.Fields, raw, map[string]any{}, nil, errs),
		CSRF:           a.session.CSRFToken,
		Intent:         intent,
		FormAction:     detail + "/actions/" + action.Name,
		CancelURL:      detail,
		SubmitLabel:    "Confirm " + action.Label,
		Error:          message,
	}
	if isHTMX(r) {
		s.render(w, r, status, pages.ActionFragment(vm))
		return
	}
	s.render(w, r, status, pages.Action(vm))
}

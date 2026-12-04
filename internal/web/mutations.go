package web

import (
	"context"
	"net/http"
	"sort"

	"github.com/xingtianwuganqi/go-admin-framework/core"
	"github.com/xingtianwuganqi/go-admin-framework/internal/registry"
	"github.com/xingtianwuganqi/go-admin-framework/internal/validate"
	"github.com/xingtianwuganqi/go-admin-framework/internal/viewmodel"
	"github.com/xingtianwuganqi/go-admin-framework/ui/pages"
)

func (s *Server) handleNewForm(w http.ResponseWriter, r *http.Request, requestID string, d *registry.Descriptor) {
	a, ok := s.requireAuth(w, r, requestID)
	if !ok {
		return
	}
	if !d.Allows(core.OpCreate) {
		s.renderError(w, r, requestID, http.StatusForbidden, a.principal, "")
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpCreate}) {
		return
	}
	base := resourceBase(s, d)
	fields := d.FieldsFor(registry.ViewCreate)
	vm := viewmodel.Form{
		Page:          s.basePage(r, a, "New "+d.Label(), base),
		Title:         "New " + d.Label(),
		ResourceName:  d.Name(),
		ResourceLabel: d.Label(),
		Group:         d.Group(),
		FormAction:    base,
		CancelURL:     base,
		Method:        http.MethodPost,
		Fields:        s.buildFormFields(fields, nil, map[string]any{}, nil, nil),
		CSRF:          a.session.CSRFToken,
		SubmitLabel:   "Create",
	}
	s.render(w, r, http.StatusOK, pages.Form(vm))
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request, requestID string, d *registry.Descriptor) {
	a, ok := s.requireAuth(w, r, requestID)
	if !ok {
		return
	}
	if !d.Allows(core.OpCreate) {
		s.renderError(w, r, requestID, http.StatusForbidden, a.principal, "")
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpCreate}) {
		return
	}
	fields := d.FieldsFor(registry.ViewCreate)
	parsed, err := validate.ParseForm(r.PostForm, fields, validate.ModeCreate)
	if err != nil {
		s.renderError(w, r, requestID, http.StatusBadRequest, a.principal, "")
		return
	}
	if len(parsed.Errors) > 0 {
		s.renderMutationForm(w, r, requestID, a, d, http.StatusUnprocessableEntity, "New "+d.Label(),
			resourceBase(s, d), resourceBase(s, d), "Create", "", fields, parsed)
		return
	}
	changed := sortedKeys(parsed.Values)
	if err := s.auditMutation(r, a.principal, d, "", core.OpCreate, "intent", "", changed); err != nil {
		s.renderError(w, r, requestID, http.StatusServiceUnavailable, a.principal, "")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.QueryTimeout)
	defer cancel()
	rec, err := d.Provider().Create(ctx, core.Mutation{Values: parsed.Values, ReturnFields: d.NamesFor(registry.ViewDetail)})
	if err != nil {
		s.auditMutation(r, a.principal, d, "", core.OpCreate, "failure", core.ErrorCode(err), changed)
		if fe := core.FieldErrors(err); fe != nil {
			for k, v := range fe {
				parsed.Errors[k] = v
			}
			s.renderMutationForm(w, r, requestID, a, d, http.StatusUnprocessableEntity, "New "+d.Label(),
				resourceBase(s, d), resourceBase(s, d), "Create", "", fields, parsed)
			return
		}
		if isConflict(err) {
			parsed.Errors["_form"] = "A record with these values already exists."
			s.renderMutationForm(w, r, requestID, a, d, http.StatusConflict, "New "+d.Label(),
				resourceBase(s, d), resourceBase(s, d), "Create", "", fields, parsed)
			return
		}
		s.renderProviderError(w, r, requestID, a.principal, err)
		return
	}
	if rec.ID == "" {
		s.auditMutation(r, a.principal, d, "", core.OpCreate, "failure", "internal", changed)
		s.renderError(w, r, requestID, http.StatusInternalServerError, a.principal, "")
		return
	}
	if err := s.auditMutation(r, a.principal, d, rec.ID, core.OpCreate, "success", "", changed); err != nil {
		s.auditOutcomeWarning(w, r, requestID, a.principal)
		return
	}
	s.redirectWithFlash(w, r, recordURL(s, d, rec.ID), "success", "Record created.")
}

func (s *Server) handleEditForm(w http.ResponseWriter, r *http.Request, requestID string, d *registry.Descriptor, id string) {
	a, ok := s.requireAuth(w, r, requestID)
	if !ok {
		return
	}
	if !d.Allows(core.OpUpdate) {
		s.renderError(w, r, requestID, http.StatusForbidden, a.principal, "")
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpUpdate, RecordID: id}) {
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpRead, RecordID: id}) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.QueryTimeout)
	defer cancel()
	rec, err := d.Provider().Get(ctx, id, d.NamesFor(registry.ViewDetail))
	if err != nil {
		s.renderProviderError(w, r, requestID, a.principal, err)
		return
	}
	base := resourceBase(s, d)
	detail := recordURL(s, d, id)
	fields := d.FieldsFor(registry.ViewUpdate)
	vm := viewmodel.Form{
		Page:          s.basePage(r, a, "Edit "+d.Label(), base),
		Title:         "Edit " + d.Label(),
		ResourceName:  d.Name(),
		ResourceLabel: d.Label(),
		Group:         d.Group(),
		FormAction:    detail,
		CancelURL:     detail,
		Method:        http.MethodPost,
		Fields:        s.buildFormFields(fields, nil, rec.Values, nil, nil),
		CSRF:          a.session.CSRFToken,
		Version:       rec.Version,
		SubmitLabel:   "Save changes",
	}
	s.render(w, r, http.StatusOK, pages.Form(vm))
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request, requestID string, d *registry.Descriptor, id string) {
	a, ok := s.requireAuth(w, r, requestID)
	if !ok {
		return
	}
	if !d.Allows(core.OpUpdate) {
		s.renderError(w, r, requestID, http.StatusForbidden, a.principal, "")
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpUpdate, RecordID: id}) {
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpRead, RecordID: id}) {
		return
	}
	fields := d.FieldsFor(registry.ViewUpdate)
	parsed, err := validate.ParseForm(r.PostForm, fields, validate.ModeUpdate)
	if err != nil {
		s.renderError(w, r, requestID, http.StatusBadRequest, a.principal, "")
		return
	}
	version := r.PostForm.Get("_version")
	detail := recordURL(s, d, id)
	if len(parsed.Errors) > 0 {
		s.renderMutationForm(w, r, requestID, a, d, http.StatusUnprocessableEntity, "Edit "+d.Label(),
			detail, detail, "Save changes", version, fields, parsed)
		return
	}
	if len(parsed.Values) == 0 {
		parsed.Errors["_form"] = "No fields were submitted."
		s.renderMutationForm(w, r, requestID, a, d, http.StatusUnprocessableEntity, "Edit "+d.Label(),
			detail, detail, "Save changes", version, fields, parsed)
		return
	}
	changed := sortedKeys(parsed.Values)
	if err := s.auditMutation(r, a.principal, d, id, core.OpUpdate, "intent", "", changed); err != nil {
		s.renderError(w, r, requestID, http.StatusServiceUnavailable, a.principal, "")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.QueryTimeout)
	defer cancel()
	_, err = d.Provider().Update(ctx, id, core.Mutation{
		Values: parsed.Values, ReturnFields: d.NamesFor(registry.ViewDetail), Version: version,
	})
	if err != nil {
		s.auditMutation(r, a.principal, d, id, core.OpUpdate, "failure", core.ErrorCode(err), changed)
		if fe := core.FieldErrors(err); fe != nil {
			for k, v := range fe {
				parsed.Errors[k] = v
			}
			s.renderMutationForm(w, r, requestID, a, d, http.StatusUnprocessableEntity, "Edit "+d.Label(),
				detail, detail, "Save changes", version, fields, parsed)
			return
		}
		if isConflict(err) {
			parsed.Errors["_form"] = "This record changed while you were editing it. Reload the page and apply your changes again."
			s.renderMutationForm(w, r, requestID, a, d, http.StatusConflict, "Edit "+d.Label(),
				detail, detail, "Save changes", version, fields, parsed)
			return
		}
		s.renderProviderError(w, r, requestID, a.principal, err)
		return
	}
	if err := s.auditMutation(r, a.principal, d, id, core.OpUpdate, "success", "", changed); err != nil {
		s.auditOutcomeWarning(w, r, requestID, a.principal)
		return
	}
	s.redirectWithFlash(w, r, detail, "success", "Changes saved.")
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request, requestID string, d *registry.Descriptor, id string) {
	a, ok := s.requireAuth(w, r, requestID)
	if !ok {
		return
	}
	if !d.Allows(core.OpDelete) {
		s.renderError(w, r, requestID, http.StatusForbidden, a.principal, "")
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpDelete, RecordID: id}) {
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpRead, RecordID: id}) {
		return
	}
	if err := s.auditMutation(r, a.principal, d, id, core.OpDelete, "intent", "", nil); err != nil {
		s.renderError(w, r, requestID, http.StatusServiceUnavailable, a.principal, "")
		return
	}
	version := r.PostForm.Get("_version")
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.QueryTimeout)
	defer cancel()
	if err := d.Provider().Delete(ctx, id, version); err != nil {
		s.auditMutation(r, a.principal, d, id, core.OpDelete, "failure", core.ErrorCode(err), nil)
		s.renderProviderError(w, r, requestID, a.principal, err)
		return
	}
	if err := s.auditMutation(r, a.principal, d, id, core.OpDelete, "success", "", nil); err != nil {
		s.auditOutcomeWarning(w, r, requestID, a.principal)
		return
	}
	s.redirectWithFlash(w, r, resourceBase(s, d), "success", "Record deleted.")
}

func (s *Server) renderMutationForm(w http.ResponseWriter, r *http.Request, requestID string, a *authed, d *registry.Descriptor, status int, title, action, cancel, submit, version string, fields []core.Field, parsed validate.ParsedForm) {
	message := parsed.Errors["_form"]
	delete(parsed.Errors, "_form")
	vm := viewmodel.Form{
		Page:          s.basePage(r, a, title, resourceBase(s, d)),
		Title:         title,
		ResourceName:  d.Name(),
		ResourceLabel: d.Label(),
		Group:         d.Group(),
		FormAction:    action,
		CancelURL:     cancel,
		Method:        http.MethodPost,
		Fields:        s.buildFormFields(fields, parsed.Raw, nil, parsed.Nulls, parsed.Errors),
		CSRF:          a.session.CSRFToken,
		Version:       version,
		SubmitLabel:   submit,
		Error:         message,
	}
	if isHTMX(r) {
		s.render(w, r, status, pages.FormFragment(vm))
		return
	}
	s.render(w, r, status, pages.Form(vm))
}

func (s *Server) auditMutation(r *http.Request, actor core.Principal, d *registry.Descriptor, recordID string, op core.Operation, outcome, code string, changed []string) error {
	return s.appendAudit(r, core.AuditEvent{
		Time: s.now(), RequestID: r.Header.Get("X-Request-ID"), ActorID: actor.ID,
		Resource: d.Name(), RecordID: recordID, Operation: op, Outcome: outcome,
		ErrorCode: code, ChangedFields: changed,
	})
}

func (s *Server) auditOutcomeWarning(w http.ResponseWriter, r *http.Request, requestID string, actor core.Principal) {
	s.logger.Error("admin: audit outcome append failed after mutation", "request_id", requestID, "actor", actor.ID)
	s.renderError(w, r, requestID, http.StatusInternalServerError, actor,
		"The operation may have completed, but its audit result could not be recorded. Verify the record before retrying.")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

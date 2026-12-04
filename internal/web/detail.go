package web

import (
	"context"
	"net/http"
	"strings"
	"unicode"

	"github.com/xingtianwuganqi/go-admin-framework/core"
	"github.com/xingtianwuganqi/go-admin-framework/internal/registry"
	"github.com/xingtianwuganqi/go-admin-framework/internal/viewmodel"
	"github.com/xingtianwuganqi/go-admin-framework/ui/pages"
)

func (s *Server) handleDetail(w http.ResponseWriter, r *http.Request, requestID string, d *registry.Descriptor, id string) {
	a, ok := s.requireAuth(w, r, requestID)
	if !ok {
		return
	}
	if !d.Allows(core.OpRead) {
		s.renderError(w, r, requestID, http.StatusForbidden, a.principal, "")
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
	fields := make([]viewmodel.DetailField, 0)
	for _, f := range d.FieldsFor(registry.ViewDetail) {
		value := formatDetail(f, rec.Values[f.Name])
		fields = append(fields, viewmodel.DetailField{Name: f.Name, Label: f.Label, Kind: string(f.Kind), Value: value})
	}
	base := resourceBase(s, d)
	detail := recordURL(s, d, rec.ID)

	canEdit, canDelete := false, false
	if d.Allows(core.OpUpdate) {
		allowed, err := s.authorize(r.Context(), a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpUpdate, RecordID: rec.ID})
		if err != nil {
			s.logger.Error("admin: authorization error", "request_id", requestID, "error", err)
		}
		canEdit = allowed
	}
	if d.Allows(core.OpDelete) {
		allowed, err := s.authorize(r.Context(), a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpDelete, RecordID: rec.ID})
		if err != nil {
			s.logger.Error("admin: authorization error", "request_id", requestID, "error", err)
		}
		canDelete = allowed
	}
	actions := make([]viewmodel.ActionButton, 0)
	for _, action := range d.Actions() {
		allowed, err := s.authorize(r.Context(), a.principal, core.AccessRequest{
			Resource: d.Name(), Operation: core.OpAction, Action: action.Name, RecordID: rec.ID,
		})
		if err != nil || !allowed {
			continue
		}
		actions = append(actions, viewmodel.ActionButton{
			Name: action.Name, Label: action.Label,
			Href: detail + "/actions/" + action.Name,
		})
	}
	vm := viewmodel.Detail{
		Page:          s.basePage(r, a, d.Label(), base),
		ResourceName:  d.Name(),
		ResourceLabel: d.Label(),
		Group:         d.Group(),
		RecordID:      rec.ID,
		Fields:        fields,
		Actions:       actions,
		EditURL:       detail + "/edit",
		DeleteURL:     detail + "/delete",
		ListURL:       base,
		CanEdit:       canEdit,
		CanDelete:     canDelete,
		Version:       rec.Version,
	}
	s.render(w, r, http.StatusOK, pages.Detail(vm))
}

func formatDetail(f core.Field, value any) string {
	if value == nil {
		return "—"
	}
	switch f.Kind {
	case core.KindBool:
		if b, ok := value.(bool); ok {
			if b {
				return "Yes"
			}
			return "No"
		}
	case core.KindDatetime:
		if t, ok := asTime(value); ok {
			return t.UTC().Format("2006-01-02 15:04:05 UTC")
		}
	case core.KindEnum:
		raw := formatScalar(value)
		for _, opt := range f.Options {
			if opt.Value == raw {
				return opt.Label
			}
		}
		return raw
	}
	text := formatScalar(value)
	if text == "" {
		return "—"
	}
	return text
}

func sanitizeReason(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	count := 0
	for _, r := range raw {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= 500 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

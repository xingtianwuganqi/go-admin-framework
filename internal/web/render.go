package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/xingtianwuganqi/go-admin-framework/core"
	"github.com/xingtianwuganqi/go-admin-framework/internal/registry"
	"github.com/xingtianwuganqi/go-admin-framework/internal/security"
	"github.com/xingtianwuganqi/go-admin-framework/internal/viewmodel"
)

func (s *Server) basePage(r *http.Request, a *authed, title, activePath string) viewmodel.Page {
	page := viewmodel.Page{
		Title:      title,
		AdminTitle: s.cfg.Title,
		BasePath:   s.cfg.BasePath,
		RequestID:  r.Header.Get("X-Request-ID"),
		Actor:      a.principal,
		ActivePath: activePath,
		Assets:     s.assetPaths(),
		CSRF:       a.session.CSRFToken,
	}
	page.Nav = s.navigation(r, a.principal, activePath)
	if id := r.URL.Query().Get("flash"); id != "" {
		if f, ok := s.flash.Take(id); ok {
			page.Flash = &viewmodel.Flash{Kind: f.Kind, Message: f.Message}
		}
	}
	return page
}

func (s *Server) navigation(r *http.Request, actor core.Principal, activePath string) []viewmodel.NavGroup {
	descs := s.reg.List()
	groups := make([]viewmodel.NavGroup, 0, 4)
	index := make(map[string]int)
	for _, d := range descs {
		if !d.Allows(core.OpList) {
			continue
		}
		ok, err := s.authorize(r.Context(), actor, core.AccessRequest{Resource: d.Name(), Operation: core.OpList})
		if err != nil || !ok {
			continue
		}
		href := s.cfg.BasePath + "/r/" + d.Name()
		active := activePath == href || strings.HasPrefix(activePath, href+"/")
		group := d.Group()
		gi, exists := index[group]
		if !exists {
			gi = len(groups)
			index[group] = gi
			groups = append(groups, viewmodel.NavGroup{Label: group})
		}
		groups[gi].Items = append(groups[gi].Items, viewmodel.NavItem{Label: d.Label(), Href: href, Active: active})
	}
	return groups
}

func (s *Server) redirectWithFlash(w http.ResponseWriter, r *http.Request, to, kind, message string) {
	target := to
	if id, err := s.flash.Put(security.Flash{Kind: kind, Message: message}); err == nil {
		sep := "?"
		if strings.Contains(target, "?") {
			sep = "&"
		}
		target += sep + "flash=" + url.QueryEscape(id)
	}
	if !strings.HasPrefix(target, s.cfg.BasePath+"/") || strings.Contains(target, "://") {
		target = s.cfg.BasePath + "/"
	}
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusOK)
		return
	}
	w.Header().Set("Location", target)
	w.WriteHeader(http.StatusSeeOther)
}

func statusForError(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case core.FieldErrors(err) != nil || isValidation(err):
		return http.StatusUnprocessableEntity
	case isNotFound(err):
		return http.StatusNotFound
	case isForbidden(err):
		return http.StatusForbidden
	case isConflict(err):
		return http.StatusConflict
	case isUnsupported(err):
		return http.StatusBadRequest
	case isUnavailable(err):
		return http.StatusServiceUnavailable
	case isContextTimeout(err):
		return http.StatusGatewayTimeout
	case isCanceled(err):
		return http.StatusRequestTimeout
	default:
		return http.StatusInternalServerError
	}
}

func isValidation(err error) bool  { return errors.Is(err, core.ErrValidation) }
func isNotFound(err error) bool    { return errors.Is(err, core.ErrNotFound) }
func isForbidden(err error) bool   { return errors.Is(err, core.ErrForbidden) }
func isConflict(err error) bool    { return errors.Is(err, core.ErrConflict) }
func isUnsupported(err error) bool { return errors.Is(err, core.ErrUnsupported) }
func isUnavailable(err error) bool { return errors.Is(err, core.ErrUnavailable) }
func isCanceled(err error) bool    { return errors.Is(err, context.Canceled) }

func (s *Server) renderProviderError(w http.ResponseWriter, r *http.Request, requestID string, actor core.Principal, err error) {
	status := statusForError(err)
	if status >= 500 {
		s.logger.Error("admin: provider error", "request_id", requestID, "status", status, "error", err)
	}
	s.renderError(w, r, requestID, status, actor, "")
}

func formatCell(f core.Field, value any) viewmodel.Cell {
	if value == nil {
		return viewmodel.Cell{Text: "—", Kind: "muted"}
	}
	switch f.Kind {
	case core.KindBool:
		if b, ok := value.(bool); ok {
			if b {
				return viewmodel.Cell{Text: "Yes", Kind: "bool", Badge: "success"}
			}
			return viewmodel.Cell{Text: "No", Kind: "bool", Badge: "neutral"}
		}
	case core.KindDatetime:
		if t, ok := asTime(value); ok {
			return viewmodel.Cell{Text: t.UTC().Format("2006-01-02 15:04:05 UTC"), Kind: "date"}
		}
	case core.KindEnum:
		raw := formatScalar(value)
		label := raw
		for _, opt := range f.Options {
			if opt.Value == raw {
				label = opt.Label
				break
			}
		}
		return viewmodel.Cell{Text: label, Kind: "badge", Badge: badgeFor(raw)}
	case core.KindString, core.KindText, core.KindUUID:
		text := formatScalar(value)
		if text == "" {
			return viewmodel.Cell{Text: "—", Kind: "muted"}
		}
		return viewmodel.Cell{Text: text}
	}
	text := formatScalar(value)
	if text == "" {
		return viewmodel.Cell{Text: "—", Kind: "muted"}
	}
	return viewmodel.Cell{Text: text}
}

func formatScalar(value any) string {
	if value != nil {
		rv := reflect.ValueOf(value)
		for rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				return ""
			}
			rv = rv.Elem()
		}
		value = rv.Interface()
	}
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case time.Time:
		return v.UTC().Format(time.RFC3339)
	case fmt.Stringer:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}

func asTime(value any) (time.Time, bool) {
	if value != nil {
		rv := reflect.ValueOf(value)
		for rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				return time.Time{}, false
			}
			rv = rv.Elem()
		}
		value = rv.Interface()
	}
	switch v := value.(type) {
	case time.Time:
		return v, true
	case string:
		t, err := time.Parse(time.RFC3339, v)
		return t, err == nil
	default:
		return time.Time{}, false
	}
}

func badgeFor(value string) string {
	switch strings.ToLower(value) {
	case "active", "enabled", "paid", "succeeded", "success", "completed", "valid", "ok", "approved":
		return "success"
	case "disabled", "blocked", "failed", "failure", "revoked", "cancelled", "canceled", "expired", "error", "denied":
		return "danger"
	case "pending", "retrying", "processing", "unpaid", "queued", "review":
		return "warning"
	default:
		return "neutral"
	}
}

func (s *Server) fieldValueForForm(f core.Field, value any) string {
	if value == nil {
		return ""
	}
	if f.Kind == core.KindDatetime {
		if t, ok := asTime(value); ok {
			return t.UTC().Format("2006-01-02T15:04:05")
		}
	}
	return formatScalar(value)
}

func (s *Server) buildFormFields(fields []core.Field, raw map[string]string, values map[string]any, nulls map[string]bool, errs map[string]string) []viewmodel.FormField {
	out := make([]viewmodel.FormField, 0, len(fields))
	for i, f := range fields {
		value := ""
		checkedNull := false
		if raw != nil {
			if v, ok := raw[f.Name]; ok {
				value = v
			}
			checkedNull = nulls[f.Name]
		} else if values != nil {
			value = s.fieldValueForForm(f, values[f.Name])
		}
		ff := viewmodel.FormField{
			Name:        f.Name,
			Label:       f.Label,
			Kind:        string(f.Kind),
			InputType:   inputType(f.Kind),
			Value:       value,
			Error:       errs[f.Name],
			Required:    f.Required,
			Nullable:    f.Nullable,
			CheckedNull: checkedNull,
			Options:     append([]core.Option(nil), f.Options...),
			Autofocus:   i == 0,
			Rows:        6,
		}
		switch f.Kind {
		case core.KindInt:
			ff.Step = "1"
		case core.KindDecimal:
			ff.Help = "Decimal value only (no exponent)."
		case core.KindDatetime:
			ff.Help = "UTC. Example: 2026-12-04T16:45:00"
		case core.KindUUID:
			ff.Help = "Canonical UUID, for example 550e8400-e29b-41d4-a716-446655440000."
		case core.KindText:
			ff.Rows = 6
		}
		if f.MaxLength > 0 {
			ff.Help = strings.TrimSpace(ff.Help + " Max " + strconv.Itoa(f.MaxLength) + " characters.")
		}
		out = append(out, ff)
	}
	return out
}

func inputType(kind core.FieldKind) string {
	switch kind {
	case core.KindInt:
		return "number"
	case core.KindDatetime:
		return "datetime-local"
	case core.KindEnum, core.KindBool:
		return "select"
	default:
		return "text"
	}
}

func listURL(base string, params listParams, page, size int, sort core.Sort) string {
	vals := url.Values{}
	if page > 1 {
		vals.Set("page", strconv.Itoa(page))
	}
	if size > 0 {
		vals.Set("size", strconv.Itoa(size))
	}
	if params.Search != "" {
		vals.Set("q", params.Search)
	}
	if sort.Field != "" {
		vals.Set("sort", sort.Field)
		if sort.Desc {
			vals.Set("dir", "desc")
		}
	}
	for _, f := range params.Filters {
		key := "f." + f.Field + "." + f.Operator
		vals.Set(key, formatFilterValue(f.Value))
	}
	if enc := vals.Encode(); enc != "" {
		return base + "?" + enc
	}
	return base
}

type listParams struct {
	Page    int
	Size    int
	Search  string
	Sort    core.Sort
	Filters []core.Filter
}

func formatFilterValue(v any) string {
	if t, ok := v.(time.Time); ok {
		return t.UTC().Format(time.RFC3339)
	}
	return formatScalar(v)
}

func resourceBase(s *Server, d *registry.Descriptor) string {
	return s.cfg.BasePath + "/r/" + d.Name()
}

func recordURL(s *Server, d *registry.Descriptor, id string) string {
	return resourceBase(s, d) + "/records/" + url.PathEscape(id)
}

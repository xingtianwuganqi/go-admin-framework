// Package validate implements typed query and form parsing. It only accepts
// fields already whitelisted by the registry.
package validate

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xingtianwuganqi/go-admin-framework/core"
)

// ParamError is a safe client-facing request error (HTTP 400).
type ParamError struct {
	Message string
}

func (e *ParamError) Error() string { return e.Message }

func badf(format string, args ...any) error {
	return &ParamError{Message: fmt.Sprintf(format, args...)}
}

// ListParams is the validated list state.
type ListParams struct {
	Page    int
	Size    int
	Search  string
	Sort    core.Sort
	Filters []core.Filter
}

const (
	maxSearchRunes = 128
	maxFilterRunes = 512
	maxPageNumber  = 10000
)

var (
	decimalRe = regexp.MustCompile(`^-?(?:0|[1-9][0-9]{0,29})(?:\.[0-9]{1,18})?$`)
	uuidRe    = regexp.MustCompile(`^(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// ParseList validates list query parameters. Unknown, repeated and unsupported
// parameters are rejected rather than ignored.
func ParseList(values url.Values, fields []core.Field, defaultSort core.Sort, defaultSize, maxSize int) (ListParams, error) {
	byName := make(map[string]core.Field, len(fields))
	for _, f := range fields {
		byName[f.Name] = f
	}
	if err := rejectDuplicates(values); err != nil {
		return ListParams{}, err
	}

	p := ListParams{Page: 1, Size: defaultSize}
	for key := range values {
		if !isQueryKey(key) {
			return ListParams{}, badf("unsupported query parameter %q", key)
		}
	}
	if raw := values.Get("page"); raw != "" {
		n, err := parsePositiveInt(raw)
		if err != nil || n < 1 || n > maxPageNumber {
			return ListParams{}, badf("page must be an integer between 1 and %d", maxPageNumber)
		}
		p.Page = n
	}
	if raw := values.Get("size"); raw != "" {
		n, err := parsePositiveInt(raw)
		if err != nil || n < 1 || n > maxSize {
			return ListParams{}, badf("size must be an integer between 1 and %d", maxSize)
		}
		p.Size = n
	}
	if raw := values.Get("q"); raw != "" {
		raw = strings.TrimSpace(raw)
		if utf8.RuneCountInString(raw) > maxSearchRunes {
			return ListParams{}, badf("search query must be at most %d characters", maxSearchRunes)
		}
		p.Search = raw
	}

	sortRaw := values.Get("sort")
	dirRaw := values.Get("dir")
	if dirRaw != "" && sortRaw == "" {
		return ListParams{}, badf("dir requires sort")
	}
	if sortRaw != "" {
		f, ok := byName[sortRaw]
		if !ok {
			return ListParams{}, badf("unknown sort field")
		}
		if !f.Sortable {
			return ListParams{}, badf("field is not sortable")
		}
		desc := false
		switch dirRaw {
		case "", "asc":
		case "desc":
			desc = true
		default:
			return ListParams{}, badf("dir must be asc or desc")
		}
		p.Sort = core.Sort{Field: f.Name, Desc: desc}
	} else if defaultSort.Field != "" {
		p.Sort = defaultSort
	}

	for key, vals := range values {
		if !strings.HasPrefix(key, "f.") {
			continue
		}
		parts := strings.Split(key, ".")
		if len(parts) != 3 || parts[0] != "f" || parts[1] == "" || parts[2] == "" {
			return ListParams{}, badf("filter must use f.<field>.<operator>")
		}
		f, ok := byName[parts[1]]
		if !ok || !f.Filterable {
			return ListParams{}, badf("unknown or non-filterable field")
		}
		op := parts[2]
		raw := vals[0]
		if raw == "" {
			// An empty control means "any"; it is not sent to the provider.
			continue
		}
		if utf8.RuneCountInString(raw) > maxFilterRunes {
			return ListParams{}, badf("filter value is too long")
		}
		if !operatorAllowed(f.Kind, op) {
			return ListParams{}, badf("operator %q is not supported for this field", op)
		}
		value, err := ParseValue(f, raw)
		if err != nil {
			return ListParams{}, badf("invalid value for filter %s", f.Name)
		}
		p.Filters = append(p.Filters, core.Filter{Field: f.Name, Operator: op, Value: value})
	}
	return p, nil
}

func isQueryKey(key string) bool {
	switch key {
	case "page", "size", "q", "sort", "dir":
		return true
	}
	return strings.HasPrefix(key, "f.")
}

func operatorAllowed(kind core.FieldKind, op string) bool {
	switch op {
	case "eq":
		return true
	case "contains":
		return kind == core.KindString || kind == core.KindText
	case "gte", "lte":
		return kind == core.KindInt || kind == core.KindDecimal || kind == core.KindDatetime
	default:
		return false
	}
}

func rejectDuplicates(values url.Values) error {
	for key, vals := range values {
		if len(vals) > 1 {
			return badf("duplicate parameter %q", key)
		}
	}
	return nil
}

func parsePositiveInt(raw string) (int, error) {
	if len(raw) > 10 {
		return 0, strconv.ErrRange
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, err
	}
	if n < 0 {
		return 0, strconv.ErrSyntax
	}
	return n, nil
}

// ParseValue converts one raw form/query value according to the field kind.
func ParseValue(f core.Field, raw string) (any, error) {
	switch f.Kind {
	case core.KindString, core.KindText:
		if f.MaxLength > 0 && utf8.RuneCountInString(raw) > f.MaxLength {
			return nil, fmt.Errorf("value exceeds maximum length")
		}
		return raw, nil
	case core.KindInt:
		raw = strings.TrimSpace(raw)
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("must be an integer")
		}
		return n, nil
	case core.KindDecimal:
		raw = strings.TrimSpace(raw)
		if !decimalRe.MatchString(raw) {
			return nil, fmt.Errorf("must be a decimal number")
		}
		return raw, nil
	case core.KindBool:
		switch raw {
		case "true":
			return true, nil
		case "false":
			return false, nil
		default:
			return nil, fmt.Errorf("must be true or false")
		}
	case core.KindEnum:
		for _, opt := range f.Options {
			if opt.Value == raw {
				return raw, nil
			}
		}
		return nil, fmt.Errorf("is not an allowed value")
	case core.KindDatetime:
		return parseDatetime(raw)
	case core.KindUUID:
		raw = strings.TrimSpace(raw)
		if !uuidRe.MatchString(raw) {
			return nil, fmt.Errorf("must be a UUID")
		}
		return strings.ToLower(raw), nil
	default:
		return nil, fmt.Errorf("unsupported field kind")
	}
}

func parseDatetime(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, fmt.Errorf("must be a date and time")
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, raw, time.UTC); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("must be an RFC3339 date and time")
}

// FormMode selects create, update or action validation semantics.
type FormMode int

const (
	ModeCreate FormMode = iota
	ModeUpdate
	ModeAction
)

// ParsedForm is the result of typed form parsing. Raw preserves submitted
// strings for safe re-rendering after validation errors.
type ParsedForm struct {
	Values map[string]any
	Raw    map[string]string
	Nulls  map[string]bool
	Errors map[string]string
}

// ParseForm parses application/x-www-form-urlencoded values against the
// explicit field whitelist. Unknown or repeated fields are rejected with a
// ParamError (HTTP 400); field-level problems are returned in Errors (422).
func ParseForm(values url.Values, fields []core.Field, mode FormMode) (ParsedForm, error) {
	out := ParsedForm{
		Values: make(map[string]any, len(fields)),
		Raw:    make(map[string]string, len(fields)),
		Nulls:  make(map[string]bool, len(fields)),
		Errors: make(map[string]string),
	}
	allowed := make(map[string]core.Field, len(fields))
	for _, f := range fields {
		allowed[f.Name] = f
	}
	if err := rejectDuplicates(values); err != nil {
		return out, err
	}
	nulls := make(map[string]bool)
	for key := range values {
		switch {
		case key == "_csrf" || key == "_version" || key == "_intent":
			continue
		case strings.HasPrefix(key, "_null."):
			name := strings.TrimPrefix(key, "_null.")
			f, ok := allowed[name]
			if !ok {
				return out, badf("unknown field %q", name)
			}
			if !f.Nullable {
				return out, badf("field %q is not nullable", name)
			}
			v := values.Get(key)
			if v != "" && v != "1" && v != "true" && v != "on" {
				return out, badf("invalid null marker for field %q", name)
			}
			nulls[name] = true
		default:
			if _, ok := allowed[key]; !ok {
				return out, badf("unknown field %q", key)
			}
		}
	}

	for _, f := range fields {
		if nulls[f.Name] {
			if values.Has(f.Name) {
				return out, badf("field %q cannot be both null and set", f.Name)
			}
			out.Values[f.Name] = nil
			out.Nulls[f.Name] = true
			continue
		}
		submitted := values.Has(f.Name)
		if !submitted {
			if (mode == ModeCreate || mode == ModeAction) && f.Required {
				out.Errors[f.Name] = "This field is required."
			}
			continue
		}
		raw := values.Get(f.Name)
		out.Raw[f.Name] = raw
		if raw == "" {
			switch f.Kind {
			case core.KindString, core.KindText:
				if f.Required {
					out.Errors[f.Name] = "This field is required."
					continue
				}
				out.Values[f.Name] = ""
			default:
				if f.Nullable {
					out.Values[f.Name] = nil
					out.Nulls[f.Name] = true
				} else if f.Required {
					out.Errors[f.Name] = "This field is required."
				}
				// Optional empty non-string values are treated as omitted.
			}
			continue
		}
		value, err := ParseValue(f, raw)
		if err != nil {
			out.Errors[f.Name] = "Invalid value."
			continue
		}
		out.Values[f.Name] = value
	}
	if mode == ModeUpdate {
		for name := range out.Errors {
			if _, ok := out.Values[name]; !ok && !values.Has(name) {
				delete(out.Errors, name)
			}
		}
	}
	return out, nil
}

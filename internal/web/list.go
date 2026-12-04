package web

import (
	"context"
	"math"
	"net/http"
	"strings"

	"github.com/xingtianwuganqi/go-admin-framework/core"
	"github.com/xingtianwuganqi/go-admin-framework/internal/registry"
	"github.com/xingtianwuganqi/go-admin-framework/internal/validate"
	"github.com/xingtianwuganqi/go-admin-framework/internal/viewmodel"
	"github.com/xingtianwuganqi/go-admin-framework/ui/pages"
)

func (s *Server) handleList(w http.ResponseWriter, r *http.Request, requestID string, d *registry.Descriptor) {
	a, ok := s.requireAuth(w, r, requestID)
	if !ok {
		return
	}
	if !d.Allows(core.OpList) {
		s.renderError(w, r, requestID, http.StatusForbidden, a.principal, "")
		return
	}
	if !s.requireAccess(w, r, requestID, a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpList}) {
		return
	}
	fields := d.Fields()
	parsed, err := validate.ParseList(r.URL.Query(), fields, d.DefaultSort(), s.cfg.DefaultPageSize, s.cfg.MaxPageSize)
	if err != nil {
		s.renderError(w, r, requestID, http.StatusBadRequest, a.principal, "")
		return
	}
	params := listParams{Page: parsed.Page, Size: parsed.Size, Search: parsed.Search, Sort: parsed.Sort, Filters: parsed.Filters}
	searchFields := make([]string, 0)
	for _, f := range fields {
		if f.Searchable {
			searchFields = append(searchFields, f.Name)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.QueryTimeout)
	defer cancel()
	result, err := d.Provider().List(ctx, core.ListQuery{
		Page:         parsed.Page,
		PageSize:     parsed.Size,
		SelectFields: d.NamesFor(registry.ViewList),
		SearchFields: searchFields,
		Search:       parsed.Search,
		Sort:         parsed.Sort,
		Filters:      parsed.Filters,
	})
	if err != nil {
		s.renderProviderError(w, r, requestID, a.principal, err)
		return
	}

	base := resourceBase(s, d)
	columns := make([]viewmodel.Column, 0)
	for _, f := range d.FieldsFor(registry.ViewList) {
		col := viewmodel.Column{Name: f.Name, Label: f.Label, Sortable: f.Sortable}
		if f.Sortable {
			next := core.Sort{Field: f.Name}
			if parsed.Sort.Field == f.Name && !parsed.Sort.Desc {
				next.Desc = true
			}
			col.SortURL = listURL(base, params, 1, parsed.Size, next)
			if parsed.Sort.Field == f.Name {
				col.Sorted = true
				if parsed.Sort.Desc {
					col.SortDir = "desc"
					col.AriaSort = "descending"
				} else {
					col.SortDir = "asc"
					col.AriaSort = "ascending"
				}
			}
		}
		columns = append(columns, col)
	}
	rows := make([]viewmodel.Row, 0, len(result.Rows))
	for _, rec := range result.Rows {
		cells := make([]viewmodel.Cell, 0, len(columns))
		for _, col := range columns {
			f, _ := d.Field(col.Name)
			cells = append(cells, formatCell(f, rec.Values[col.Name]))
		}
		rows = append(rows, viewmodel.Row{ID: rec.ID, Cells: cells, DetailURL: recordURL(s, d, rec.ID)})
	}

	pagination := s.pagination(base, params, result.Total, len(rows))

	canRead := false
	if d.Allows(core.OpRead) {
		allowed, err := s.authorize(r.Context(), a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpRead})
		if err != nil {
			s.logger.Error("admin: authorization error", "request_id", requestID, "error", err)
		}
		canRead = allowed
	}
	canCreate := false
	if d.Allows(core.OpCreate) {
		allowed, err := s.authorize(r.Context(), a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpCreate})
		if err != nil {
			s.logger.Error("admin: authorization error", "request_id", requestID, "error", err)
		}
		canCreate = allowed
	}
	vm := viewmodel.List{
		Page:          s.basePage(r, a, d.Label(), base),
		ResourceName:  d.Name(),
		ResourceLabel: d.Label(),
		Group:         d.Group(),
		Description:   d.Description(),
		Columns:       columns,
		Rows:          rows,
		Pagination:    pagination,
		Toolbar:       s.toolbar(r, d, base, params, fields),
		CreateURL:     base + "/new",
		CanCreate:     canCreate,
		CanRead:       canRead,
		Total:         result.Total,
	}
	if isHTMX(r) {
		s.render(w, r, http.StatusOK, pages.ListFragment(vm))
		return
	}
	s.render(w, r, http.StatusOK, pages.List(vm))
}

func (s *Server) toolbar(r *http.Request, d *registry.Descriptor, base string, params listParams, fields []core.Field) viewmodel.QueryToolbar {
	query := r.URL.Query()
	tb := viewmodel.QueryToolbar{
		Action:    base,
		Search:    params.Search,
		Size:      params.Size,
		SortField: params.Sort.Field,
		SortDir:   map[bool]string{true: "desc", false: "asc"}[params.Sort.Desc],
		ClearURL:  base,
	}
	searchLabels := make([]string, 0)
	for _, f := range fields {
		if f.Searchable {
			searchLabels = append(searchLabels, f.Label)
		}
	}
	if len(searchLabels) > 0 {
		tb.SearchHint = "Search " + strings.Join(searchLabels, ", ")
	}
	for _, f := range fields {
		if !f.Filterable {
			continue
		}
		key := "f." + f.Name + ".eq"
		tb.Filters = append(tb.Filters, viewmodel.FilterControl{
			Name: f.Name, Label: f.Label, Kind: string(f.Kind), Operator: "eq",
			Value: query.Get(key), Options: append([]core.Option(nil), f.Options...),
		})
	}
	tb.HasQuery = query.Get("q") != "" || query.Get("sort") != "" || query.Get("dir") != "" ||
		params.Page > 1 || params.Size != s.cfg.DefaultPageSize || len(params.Filters) > 0
	return tb
}

func (s *Server) pagination(base string, params listParams, total int64, rowCount int) viewmodel.Pagination {
	p := viewmodel.Pagination{Page: params.Page, Size: params.Size, Total: total}
	if total <= 0 {
		return p
	}
	pages := int(math.Ceil(float64(total) / float64(params.Size)))
	if pages < 1 {
		pages = 1
	}
	p.Pages = pages
	if rowCount > 0 {
		p.From = int64(params.Page-1)*int64(params.Size) + 1
		p.To = p.From + int64(rowCount) - 1
		if p.To > total {
			p.To = total
		}
	}
	if params.Page > 1 {
		p.HasPrev = true
		p.PrevURL = listURL(base, params, params.Page-1, params.Size, params.Sort)
	}
	if params.Page < pages {
		p.HasNext = true
		p.NextURL = listURL(base, params, params.Page+1, params.Size, params.Sort)
	}
	links := pageWindow(params.Page, pages)
	for _, n := range links {
		p.Links = append(p.Links, viewmodel.PageLink{
			Page: n, URL: listURL(base, params, n, params.Size, params.Sort), Current: n == params.Page,
		})
	}
	return p
}

func pageWindow(current, pages int) []int {
	if pages <= 7 {
		out := make([]int, 0, pages)
		for i := 1; i <= pages; i++ {
			out = append(out, i)
		}
		return out
	}
	set := map[int]bool{1: true, pages: true}
	for i := current - 1; i <= current+1; i++ {
		if i > 1 && i < pages {
			set[i] = true
		}
	}
	out := make([]int, 0, len(set))
	for i := 1; i <= pages; i++ {
		if set[i] {
			out = append(out, i)
		}
	}
	return out
}

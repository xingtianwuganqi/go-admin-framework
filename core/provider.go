package core

import "context"

// Record is a provider-neutral row. Values contains only fields requested by
// the core according to the resource's registered whitelist.
type Record struct {
	ID      string
	Values  map[string]any
	Version string
}

// ListQuery is constructed by the core from the registry and the validated
// request. Clients never choose columns or SQL.
type ListQuery struct {
	Page, PageSize int
	SelectFields   []string
	SearchFields   []string
	Search         string
	Sort           Sort
	Filters        []Filter
}

// Filter is a validated field filter.
type Filter struct {
	Field    string
	Operator string
	Value    any
}

// ListResult is one page plus the total row count.
type ListResult struct {
	Rows  []Record
	Total int64
}

// Mutation carries whitelisted values. NewValue semantics preserve false, 0
// and the empty string.
type Mutation struct {
	Values       map[string]any
	ReturnFields []string
	Version      string
}

// DataProvider executes normalized data access for exactly one resource.
// Implementations must be safe for concurrent use and must respect ctx.
type DataProvider interface {
	Capabilities() []Operation
	List(ctx context.Context, q ListQuery) (ListResult, error)
	Get(ctx context.Context, id string, selectFields []string) (Record, error)
	Create(ctx context.Context, m Mutation) (Record, error)
	Update(ctx context.Context, id string, m Mutation) (Record, error)
	Delete(ctx context.Context, id, version string) error
}

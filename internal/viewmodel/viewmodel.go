// Package viewmodel defines safe, pre-projected structures passed to templ.
// Templates never query data or receive raw records.
package viewmodel

import "github.com/xingtianwuganqi/go-admin-framework/core"

// Assets holds versioned asset URLs.
type Assets struct {
	CSS  string
	JS   string
	HTMX string
}

// Flash is a one-time user notification.
type Flash struct {
	Kind    string
	Message string
}

// NavItem is one resource link in the sidebar.
type NavItem struct {
	Label  string
	Href   string
	Active bool
}

// NavGroup groups sidebar links.
type NavGroup struct {
	Label string
	Items []NavItem
}

// Page is shared shell data.
type Page struct {
	Title      string
	AdminTitle string
	BasePath   string
	RequestID  string
	Actor      core.Principal
	Nav        []NavGroup
	ActivePath string
	Flash      *Flash
	Assets     Assets
	CSRF       string
}

// Login is the sign-in page.
type Login struct {
	Page
	CSRF     string
	Username string
	Error    string
}

// Card is a dashboard statistic.
type Card struct {
	Label       string
	Value       string
	Description string
}

// ResourceLink is a dashboard shortcut.
type ResourceLink struct {
	Label       string
	Description string
	Href        string
}

// Dashboard is the landing page.
type Dashboard struct {
	Page
	Cards            []Card
	CardsUnavailable bool
	Resources        []ResourceLink
}

// Column is a table header.
type Column struct {
	Name     string
	Label    string
	SortURL  string
	Sortable bool
	Sorted   bool
	SortDir  string
	AriaSort string
}

// Cell is a projected table cell. Text is always escaped by templ.
type Cell struct {
	Text  string
	Kind  string // text, muted, badge, bool, date
	Badge string // optional fixed badge style key
}

// Row is a table row.
type Row struct {
	ID        string
	Cells     []Cell
	DetailURL string
}

// FilterControl is one filter input in the toolbar.
type FilterControl struct {
	Name     string
	Label    string
	Kind     string
	Operator string
	Value    string
	Options  []core.Option
}

// QueryToolbar is the search/filter form.
type QueryToolbar struct {
	Action     string
	Search     string
	Size       int
	SortField  string
	SortDir    string
	Filters    []FilterControl
	ClearURL   string
	HasQuery   bool
	SearchHint string
}

// PageLink is one pagination link.
type PageLink struct {
	Page    int
	URL     string
	Current bool
}

// Pagination is the paging footer.
type Pagination struct {
	Page    int
	Pages   int
	Total   int64
	Size    int
	From    int64
	To      int64
	PrevURL string
	NextURL string
	Links   []PageLink
	HasPrev bool
	HasNext bool
}

// List is the resource table page.
type List struct {
	Page
	ResourceName  string
	ResourceLabel string
	Group         string
	Description   string
	Columns       []Column
	Rows          []Row
	Pagination    Pagination
	Toolbar       QueryToolbar
	CreateURL     string
	CanCreate     bool
	CanRead       bool
	Total         int64
}

// DetailField is a projected detail value.
type DetailField struct {
	Name  string
	Label string
	Kind  string
	Value string
	Empty string
}

// ActionButton is an available action on a detail page.
type ActionButton struct {
	Name  string
	Label string
	Href  string
}

// Detail is the record detail page.
type Detail struct {
	Page
	ResourceName  string
	ResourceLabel string
	Group         string
	RecordID      string
	Fields        []DetailField
	Actions       []ActionButton
	EditURL       string
	DeleteURL     string
	ListURL       string
	CanEdit       bool
	CanDelete     bool
	Version       string
}

// FormField is one rendered form control.
type FormField struct {
	Name        string
	Label       string
	Kind        string
	InputType   string
	Value       string
	Placeholder string
	Error       string
	Help        string
	Required    bool
	Nullable    bool
	CheckedNull bool
	Options     []core.Option
	Rows        int
	Step        string
	Autofocus   bool
}

// Form is the create/update form page.
type Form struct {
	Page
	Title         string
	ResourceName  string
	ResourceLabel string
	Group         string
	FormAction    string
	CancelURL     string
	Method        string
	Fields        []FormField
	CSRF          string
	Version       string
	SubmitLabel   string
	Error         string
}

// Action is the action confirmation page.
type Action struct {
	Page
	ResourceName   string
	ResourceLabel  string
	Group          string
	RecordID       string
	ActionName     string
	ActionLabel    string
	ConfirmMessage string
	Fields         []FormField
	CSRF           string
	Intent         string
	FormAction     string
	CancelURL      string
	SubmitLabel    string
	Error          string
}

// Error is the safe error page.
type Error struct {
	Page
	Status    int
	Title     string
	Message   string
	LoginURL  string
	ShowLogin bool
}

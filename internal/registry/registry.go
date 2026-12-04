// Package registry stores frozen resource descriptors.
package registry

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/xingtianwuganqi/go-admin-framework/core"
)

var (
	ErrFrozen        = errors.New("registry: already frozen")
	ErrDuplicate     = errors.New("registry: duplicate registration")
	resourceNameRe   = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	fieldNameRe      = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	reservedResource = map[string]bool{"login": true, "logout": true, "assets": true, "dashboard": true}
	reservedFields   = map[string]bool{"id": true, "_csrf": true, "_version": true, "_intent": true}
	validOps         = map[core.Operation]bool{
		core.OpList: true, core.OpRead: true, core.OpCreate: true,
		core.OpUpdate: true, core.OpDelete: true, core.OpAction: true,
	}
	validKinds = map[core.FieldKind]bool{
		core.KindString: true, core.KindText: true, core.KindInt: true,
		core.KindDecimal: true, core.KindBool: true, core.KindEnum: true,
		core.KindDatetime: true, core.KindUUID: true,
	}
)

// Descriptor is an immutable, validated resource description. Slices are
// never mutated after registration; accessors return copies.
type Descriptor struct {
	resource    core.Resource
	fields      map[string]core.Field
	fieldOrder  []string
	operations  map[core.Operation]bool
	actions     map[string]core.Action
	actionOrder []string
}

// Lookup returns a field by logical name.
func (d *Descriptor) Field(name string) (core.Field, bool) {
	f, ok := d.fields[name]
	return f, ok
}

// Fields returns fields in declaration order.
func (d *Descriptor) Fields() []core.Field {
	out := make([]core.Field, 0, len(d.fieldOrder))
	for _, name := range d.fieldOrder {
		out = append(out, cloneField(d.fields[name]))
	}
	return out
}

// FieldNames returns logical field names in declaration order.
func (d *Descriptor) FieldNames() []string {
	return append([]string(nil), d.fieldOrder...)
}

// FieldsFor returns fields whose visibility flag is set, in declaration order.
func (d *Descriptor) FieldsFor(kind ViewKind) []core.Field {
	out := make([]core.Field, 0, len(d.fieldOrder))
	for _, name := range d.fieldOrder {
		f := d.fields[name]
		if kind.visible(f) {
			out = append(out, cloneField(f))
		}
	}
	return out
}

type ViewKind int

const (
	ViewList ViewKind = iota
	ViewDetail
	ViewCreate
	ViewUpdate
)

func (v ViewKind) visible(f core.Field) bool {
	switch v {
	case ViewList:
		return f.List
	case ViewDetail:
		return f.Detail
	case ViewCreate:
		return f.Create
	case ViewUpdate:
		return f.Update
	default:
		return false
	}
}

// NamesFor returns the names of fields visible in a view.
func (d *Descriptor) NamesFor(kind ViewKind) []string {
	out := make([]string, 0, len(d.fieldOrder))
	for _, name := range d.fieldOrder {
		if kind.visible(d.fields[name]) {
			out = append(out, name)
		}
	}
	return out
}

// Action returns an action by name.
func (d *Descriptor) Action(name string) (core.Action, bool) {
	a, ok := d.actions[name]
	return cloneAction(a), ok
}

// Actions returns actions in declaration order.
func (d *Descriptor) Actions() []core.Action {
	out := make([]core.Action, 0, len(d.actionOrder))
	for _, name := range d.actionOrder {
		out = append(out, cloneAction(d.actions[name]))
	}
	return out
}

// Resource returns a deep copy of the registered resource (without re-cloning
// the provider implementation).
func (d *Descriptor) Resource() core.Resource {
	r := d.resource
	r.Fields = d.Fields()
	r.Operations = append([]core.Operation(nil), d.resource.Operations...)
	r.Actions = d.Actions()
	if r.Actions == nil {
		r.Actions = []core.Action{}
	}
	if r.Operations == nil {
		r.Operations = []core.Operation{}
	}
	return r
}

// Name is the resource slug.
func (d *Descriptor) Name() string { return d.resource.Name }

// Label is the human label.
func (d *Descriptor) Label() string { return d.resource.Label }

// Group is the menu group.
func (d *Descriptor) Group() string { return d.resource.Group }

// Description is the optional description.
func (d *Descriptor) Description() string { return d.resource.Description }

// Provider returns the data provider bound to this resource.
func (d *Descriptor) Provider() core.DataProvider { return d.resource.Provider }

// DefaultSort returns the registered default sort.
func (d *Descriptor) DefaultSort() core.Sort { return d.resource.DefaultSort }

// Allows reports whether an operation is enabled.
func (d *Descriptor) Allows(op core.Operation) bool { return d.operations[op] }

// Operations returns a copy of the enabled operations in canonical order.
func (d *Descriptor) Operations() []core.Operation {
	order := []core.Operation{core.OpList, core.OpRead, core.OpCreate, core.OpUpdate, core.OpDelete, core.OpAction}
	out := make([]core.Operation, 0, len(d.operations))
	for _, op := range order {
		if d.operations[op] {
			out = append(out, op)
		}
	}
	return out
}

// Registry holds registered resources and the optional dashboard.
type Registry struct {
	mu        sync.RWMutex
	frozen    bool
	resources map[string]*Descriptor
	order     []string
	dashboard *core.Dashboard
}

// New creates an empty registry.
func New() *Registry {
	return &Registry{resources: make(map[string]*Descriptor)}
}

// Register validates and stores a deep copy of the resource.
func (r *Registry) Register(res core.Resource) error {
	r.mu.RLock()
	frozen := r.frozen
	r.mu.RUnlock()
	if frozen {
		return ErrFrozen
	}
	desc, err := buildDescriptor(res)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return ErrFrozen
	}
	if _, exists := r.resources[desc.Name()]; exists {
		return fmt.Errorf("%w: resource %q", ErrDuplicate, desc.Name())
	}
	r.resources[desc.Name()] = desc
	r.order = append(r.order, desc.Name())
	return nil
}

// RegisterDashboard sets the optional dashboard. It may be called once.
func (r *Registry) RegisterDashboard(d core.Dashboard) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return ErrFrozen
	}
	if r.dashboard != nil {
		return fmt.Errorf("%w: dashboard", ErrDuplicate)
	}
	if d.Cards == nil {
		return fmt.Errorf("registry: dashboard cards function is required")
	}
	cp := d
	r.dashboard = &cp
	return nil
}

// Freeze makes the registry read-only. Further registrations fail.
func (r *Registry) Freeze() {
	r.mu.Lock()
	r.frozen = true
	r.mu.Unlock()
}

// Frozen reports whether the registry is frozen.
func (r *Registry) Frozen() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.frozen
}

// Lookup returns a registered descriptor by name.
func (r *Registry) Lookup(name string) (*Descriptor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.resources[name]
	return d, ok
}

// List returns descriptors sorted by group, label and name.
func (r *Registry) List() []*Descriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Descriptor, 0, len(r.order))
	for _, name := range r.order {
		out = append(out, r.resources[name])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Group() != out[j].Group() {
			return out[i].Group() < out[j].Group()
		}
		if out[i].Label() != out[j].Label() {
			return out[i].Label() < out[j].Label()
		}
		return out[i].Name() < out[j].Name()
	})
	return out
}

// Dashboard returns the dashboard registration, if any.
func (r *Registry) Dashboard() (core.Dashboard, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.dashboard == nil {
		return core.Dashboard{}, false
	}
	return *r.dashboard, true
}

// Count returns the number of registered resources.
func (r *Registry) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.resources)
}

func buildDescriptor(res core.Resource) (*Descriptor, error) {
	name := strings.TrimSpace(res.Name)
	if len(name) < 1 || len(name) > 64 || !resourceNameRe.MatchString(name) {
		return nil, fmt.Errorf("registry: resource name %q must be lowercase kebab-case, 1-64 characters", res.Name)
	}
	if reservedResource[name] {
		return nil, fmt.Errorf("registry: resource name %q is reserved", name)
	}
	if res.Provider == nil {
		return nil, fmt.Errorf("registry: resource %q requires a data provider", name)
	}
	label := strings.TrimSpace(res.Label)
	if label == "" {
		label = name
	}
	group := strings.TrimSpace(res.Group)
	if group == "" {
		group = "General"
	}
	desc := &Descriptor{
		fields:     make(map[string]core.Field, len(res.Fields)),
		operations: make(map[core.Operation]bool, len(res.Operations)),
		actions:    make(map[string]core.Action, len(res.Actions)),
	}
	desc.resource = res
	desc.resource.Name = name
	desc.resource.Label = label
	desc.resource.Group = group
	desc.resource.Description = strings.TrimSpace(res.Description)
	desc.resource.Fields = make([]core.Field, 0, len(res.Fields))
	desc.resource.Operations = make([]core.Operation, 0, len(res.Operations))
	desc.resource.Actions = make([]core.Action, 0, len(res.Actions))

	if len(res.Fields) == 0 {
		return nil, fmt.Errorf("registry: resource %q must declare at least one field", name)
	}
	for _, raw := range res.Fields {
		f, err := normalizeField(raw)
		if err != nil {
			return nil, fmt.Errorf("registry: resource %q: %w", name, err)
		}
		if _, exists := desc.fields[f.Name]; exists {
			return nil, fmt.Errorf("registry: resource %q: duplicate field %q", name, f.Name)
		}
		desc.fields[f.Name] = f
		desc.fieldOrder = append(desc.fieldOrder, f.Name)
		desc.resource.Fields = append(desc.resource.Fields, cloneField(f))
	}

	if len(res.Operations) == 0 {
		return nil, fmt.Errorf("registry: resource %q must enable at least list or read", name)
	}
	for _, op := range res.Operations {
		if !validOps[op] {
			return nil, fmt.Errorf("registry: resource %q: unknown operation %q", name, op)
		}
		if desc.operations[op] {
			return nil, fmt.Errorf("registry: resource %q: duplicate operation %q", name, op)
		}
		desc.operations[op] = true
		desc.resource.Operations = append(desc.resource.Operations, op)
	}
	if !desc.operations[core.OpList] && !desc.operations[core.OpRead] {
		return nil, fmt.Errorf("registry: resource %q must enable list or read", name)
	}
	if desc.operations[core.OpList] && len(desc.NamesFor(ViewList)) == 0 {
		return nil, fmt.Errorf("registry: resource %q enables list but has no list fields", name)
	}
	if (desc.operations[core.OpUpdate] || desc.operations[core.OpDelete] || desc.operations[core.OpAction]) && !desc.operations[core.OpRead] {
		return nil, fmt.Errorf("registry: resource %q: update, delete and actions require read", name)
	}
	if desc.operations[core.OpCreate] && len(desc.NamesFor(ViewCreate)) == 0 {
		return nil, fmt.Errorf("registry: resource %q enables create but has no create fields", name)
	}

	caps := make(map[core.Operation]bool)
	for _, op := range res.Provider.Capabilities() {
		caps[op] = true
	}
	for _, op := range []core.Operation{core.OpList, core.OpRead, core.OpCreate, core.OpUpdate, core.OpDelete} {
		if desc.operations[op] && !caps[op] {
			return nil, fmt.Errorf("registry: resource %q: provider does not support %s", name, op)
		}
	}

	if v, ok := res.Provider.(core.FieldValidator); ok {
		if err := v.ValidateFields(desc.Fields()); err != nil {
			return nil, fmt.Errorf("registry: resource %q: provider field mapping: %w", name, err)
		}
	}

	for _, raw := range res.Actions {
		a, err := normalizeAction(raw)
		if err != nil {
			return nil, fmt.Errorf("registry: resource %q: %w", name, err)
		}
		if _, exists := desc.actions[a.Name]; exists {
			return nil, fmt.Errorf("registry: resource %q: duplicate action %q", name, a.Name)
		}
		desc.actions[a.Name] = a
		desc.actionOrder = append(desc.actionOrder, a.Name)
		desc.resource.Actions = append(desc.resource.Actions, cloneAction(a))
	}
	if len(desc.actions) > 0 && !desc.operations[core.OpRead] {
		return nil, fmt.Errorf("registry: resource %q: actions require read", name)
	}

	if res.DefaultSort.Field != "" {
		f, ok := desc.fields[res.DefaultSort.Field]
		if !ok {
			return nil, fmt.Errorf("registry: resource %q: default sort field %q is not registered", name, res.DefaultSort.Field)
		}
		if !f.Sortable {
			return nil, fmt.Errorf("registry: resource %q: default sort field %q is not sortable", name, res.DefaultSort.Field)
		}
	}
	desc.resource.DefaultSort = res.DefaultSort
	return desc, nil
}

func normalizeField(f core.Field) (core.Field, error) {
	name := strings.TrimSpace(f.Name)
	if len(name) < 1 || len(name) > 64 || !fieldNameRe.MatchString(name) {
		return f, fmt.Errorf("field name %q must be ASCII snake_case, 1-64 characters", f.Name)
	}
	if reservedFields[name] {
		return f, fmt.Errorf("field name %q is reserved", name)
	}
	if !validKinds[f.Kind] {
		return f, fmt.Errorf("field %q has unknown kind %q", name, f.Kind)
	}
	label := strings.TrimSpace(f.Label)
	if label == "" {
		label = name
	}
	if len(label) > 120 {
		return f, fmt.Errorf("field %q label is too long", name)
	}
	if f.Required && f.Nullable {
		return f, fmt.Errorf("field %q cannot be both required and nullable", name)
	}
	if (f.Searchable || f.Sortable || f.Filterable) && !f.List {
		return f, fmt.Errorf("field %q: searchable, sortable and filterable require list visibility", name)
	}
	if f.Update && !f.Detail {
		return f, fmt.Errorf("field %q: update visibility requires detail visibility", name)
	}
	if f.MaxLength < 0 || f.MaxLength > 1<<20 {
		return f, fmt.Errorf("field %q has an invalid max length", name)
	}
	if f.Kind == core.KindEnum {
		if len(f.Options) == 0 {
			return f, fmt.Errorf("enum field %q requires options", name)
		}
	} else if len(f.Options) > 0 {
		return f, fmt.Errorf("field %q: options are only valid for enum fields", name)
	}
	seen := make(map[string]bool, len(f.Options))
	options := make([]core.Option, 0, len(f.Options))
	for _, opt := range f.Options {
		if opt.Value == "" || len(opt.Value) > 128 {
			return f, fmt.Errorf("field %q has an invalid enum option", name)
		}
		if seen[opt.Value] {
			return f, fmt.Errorf("field %q has duplicate enum option %q", name, opt.Value)
		}
		seen[opt.Value] = true
		l := strings.TrimSpace(opt.Label)
		if l == "" {
			l = opt.Value
		}
		options = append(options, core.Option{Value: opt.Value, Label: l})
	}
	return core.Field{
		Name: name, Label: label, Kind: f.Kind,
		List: f.List, Detail: f.Detail, Create: f.Create, Update: f.Update,
		Searchable: f.Searchable, Sortable: f.Sortable, Filterable: f.Filterable,
		Required: f.Required, Nullable: f.Nullable, MaxLength: f.MaxLength,
		Options: options,
	}, nil
}

func normalizeAction(a core.Action) (core.Action, error) {
	name := strings.TrimSpace(a.Name)
	if len(name) < 1 || len(name) > 64 || !resourceNameRe.MatchString(name) {
		return a, fmt.Errorf("action name %q must be lowercase kebab-case, 1-64 characters", a.Name)
	}
	if a.Handler == nil {
		return a, fmt.Errorf("action %q requires a handler", name)
	}
	label := strings.TrimSpace(a.Label)
	if label == "" {
		label = name
	}
	msg := strings.TrimSpace(a.ConfirmMessage)
	if len(msg) > 500 {
		return a, fmt.Errorf("action %q confirmation message is too long", name)
	}
	fields := make([]core.Field, 0, len(a.Fields))
	seen := make(map[string]bool, len(a.Fields))
	for _, raw := range a.Fields {
		// Action inputs use Create visibility as their input marker.
		raw.Create = true
		f, err := normalizeField(raw)
		if err != nil {
			return a, fmt.Errorf("action %q: %w", name, err)
		}
		if seen[f.Name] {
			return a, fmt.Errorf("action %q: duplicate field %q", name, f.Name)
		}
		seen[f.Name] = true
		fields = append(fields, f)
	}
	return core.Action{Name: name, Label: label, ConfirmMessage: msg, Fields: fields, Handler: a.Handler}, nil
}

func cloneField(f core.Field) core.Field {
	cp := f
	if f.Options != nil {
		cp.Options = append([]core.Option(nil), f.Options...)
	}
	return cp
}

func cloneAction(a core.Action) core.Action {
	cp := a
	if a.Fields != nil {
		cp.Fields = make([]core.Field, 0, len(a.Fields))
		for _, f := range a.Fields {
			cp.Fields = append(cp.Fields, cloneField(f))
		}
	}
	return cp
}

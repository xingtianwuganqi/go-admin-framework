package core

// Operation identifies an operation a resource supports.
type Operation string

const (
	OpList   Operation = "list"
	OpRead   Operation = "read"
	OpCreate Operation = "create"
	OpUpdate Operation = "update"
	OpDelete Operation = "delete"
	OpAction Operation = "action"
)

// FieldKind describes the logical type of a field. It is deliberately smaller
// than the set of database column types.
type FieldKind string

const (
	KindString   FieldKind = "string"
	KindText     FieldKind = "text"
	KindInt      FieldKind = "int"
	KindDecimal  FieldKind = "decimal"
	KindBool     FieldKind = "bool"
	KindEnum     FieldKind = "enum"
	KindDatetime FieldKind = "datetime"
	KindUUID     FieldKind = "uuid"
)

// Option is one value of an enum field.
type Option struct {
	Value string
	Label string
}

// Field is an explicit, opt-in description of one logical field.
type Field struct {
	Name  string
	Label string
	Kind  FieldKind

	List   bool
	Detail bool
	Create bool
	Update bool

	Searchable bool
	Sortable   bool
	Filterable bool

	Required  bool
	Nullable  bool
	MaxLength int

	Options []Option
}

// Sort is a field/direction pair.
type Sort struct {
	Field string
	Desc  bool
}

// Resource is the public registration contract. The registry stores a deep
// copy and never mutates the caller's value.
type Resource struct {
	Name        string
	Label       string
	Group       string
	Description string

	Fields     []Field
	Operations []Operation
	Provider   DataProvider
	Actions    []Action

	DefaultSort Sort
}

// FieldValidator is optionally implemented by data providers. The registry
// calls it with every logical field so mapping/type mismatches fail at startup.
type FieldValidator interface {
	ValidateFields(fields []Field) error
}

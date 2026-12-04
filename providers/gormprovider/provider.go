// Package gormprovider implements a GORM v2 DataProvider with a fixed,
// trusted schema mapping. It never accepts table or column names from a
// request, never uses SELECT *, never preloads associations and never performs
// hard deletes.
package gormprovider

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/xingtianwuganqi/go-admin-framework/core"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

var (
	identRe        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	logicalRe      = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	errNoSuchField = errors.New("gormprovider: field is not mapped")
)

// Mapping binds a resource to one trusted Go model. PrimaryKey, Fields and
// VersionField use Go struct field names, never SQL strings from requests.
type Mapping struct {
	Model              any
	PrimaryKey         string
	Fields             map[string]string // logical field -> struct field name
	VersionField       string            // optional integer optimistic-concurrency column
	WritableOperations []core.Operation
	AllowSoftDelete    bool
}

// Provider is a concurrency-safe GORM-backed DataProvider for one model.
type Provider struct {
	db        *gorm.DB
	model     any
	modelType reflect.Type
	table     string

	pk         *schema.Field
	version    *schema.Field
	deletedAt  *schema.Field
	fields     map[string]*schema.Field
	fieldOrder []string
	columns    map[string]string // logical -> DB column

	caps map[core.Operation]bool
}

// New validates the mapping against GORM schema metadata and creates a
// provider. The mapping is fixed for the lifetime of the provider.
func New(db *gorm.DB, mapping Mapping) (*Provider, error) {
	if db == nil {
		return nil, fmt.Errorf("gormprovider: database handle is required")
	}
	if mapping.Model == nil {
		return nil, fmt.Errorf("gormprovider: model is required")
	}
	t := reflect.TypeOf(mapping.Model)
	if t.Kind() != reflect.Pointer || t.Elem().Kind() != reflect.Struct {
		return nil, fmt.Errorf("gormprovider: model must be a pointer to a struct")
	}
	if t.Elem().NumField() == 0 {
		return nil, fmt.Errorf("gormprovider: model has no fields")
	}

	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(mapping.Model); err != nil {
		return nil, fmt.Errorf("gormprovider: parse model: %w", err)
	}
	if stmt.Schema == nil || stmt.Schema.PrioritizedPrimaryField == nil {
		return nil, fmt.Errorf("gormprovider: model requires a primary key")
	}
	sch := stmt.Schema
	if len(sch.PrimaryFields) > 1 {
		return nil, fmt.Errorf("gormprovider: composite primary keys are not supported")
	}
	p := &Provider{
		db:        db,
		model:     mapping.Model,
		modelType: t.Elem(),
		table:     stmt.Table,
		pk:        sch.PrioritizedPrimaryField,
		fields:    make(map[string]*schema.Field, len(mapping.Fields)),
		columns:   make(map[string]string, len(mapping.Fields)),
		caps:      map[core.Operation]bool{core.OpList: true, core.OpRead: true},
	}
	if !identRe.MatchString(p.table) {
		return nil, fmt.Errorf("gormprovider: unsafe table name %q", p.table)
	}
	if err := validatePrimaryKey(p.pk); err != nil {
		return nil, err
	}
	if mapping.PrimaryKey != "" && mapping.PrimaryKey != p.pk.Name {
		return nil, fmt.Errorf("gormprovider: primary key %q does not match model primary key %q", mapping.PrimaryKey, p.pk.Name)
	}

	if mapping.VersionField != "" {
		sf := sch.LookUpField(mapping.VersionField)
		if sf == nil {
			return nil, fmt.Errorf("gormprovider: version field %q not found", mapping.VersionField)
		}
		if sf == p.pk || sf.FieldType == reflect.TypeOf(gorm.DeletedAt{}) {
			return nil, fmt.Errorf("gormprovider: version field cannot be the primary key or delete marker")
		}
		if !isIntegerKind(sf.FieldType.Kind()) || sf.Serializer != nil {
			return nil, fmt.Errorf("gormprovider: version field %q must be an integer", mapping.VersionField)
		}
		if !identRe.MatchString(sf.DBName) {
			return nil, fmt.Errorf("gormprovider: unsafe version column")
		}
		p.version = sf
	}
	for _, sf := range sch.Fields {
		if sf.FieldType == reflect.TypeOf(gorm.DeletedAt{}) {
			p.deletedAt = sf
			break
		}
	}
	if mapping.AllowSoftDelete && p.deletedAt == nil {
		return nil, fmt.Errorf("gormprovider: soft delete enabled but model has no gorm.DeletedAt field")
	}

	if len(mapping.Fields) == 0 {
		return nil, fmt.Errorf("gormprovider: at least one field mapping is required")
	}
	targets := make(map[string]string, len(mapping.Fields))
	for logical, structName := range mapping.Fields {
		if len(logical) < 1 || len(logical) > 64 || !logicalRe.MatchString(logical) {
			return nil, fmt.Errorf("gormprovider: logical field %q must be ASCII snake_case", logical)
		}
		if _, dup := p.fields[logical]; dup {
			return nil, fmt.Errorf("gormprovider: duplicate logical field %q", logical)
		}
		sf := sch.LookUpField(structName)
		if sf == nil {
			return nil, fmt.Errorf("gormprovider: struct field %q not found", structName)
		}
		if sf == p.pk || sf == p.version || sf == p.deletedAt {
			return nil, fmt.Errorf("gormprovider: struct field %q is reserved for provider bookkeeping", structName)
		}
		if prev, dup := targets[structName]; dup {
			return nil, fmt.Errorf("gormprovider: struct field %q mapped from both %q and %q", structName, prev, logical)
		}
		if err := validateMappedField(sf); err != nil {
			return nil, fmt.Errorf("gormprovider: field %q: %w", logical, err)
		}
		targets[structName] = logical
		p.fields[logical] = sf
		p.columns[logical] = sf.DBName
		p.fieldOrder = append(p.fieldOrder, logical)
	}

	for _, op := range mapping.WritableOperations {
		switch op {
		case core.OpCreate, core.OpUpdate:
			p.caps[op] = true
		case core.OpDelete:
			if !mapping.AllowSoftDelete {
				return nil, fmt.Errorf("gormprovider: delete requires AllowSoftDelete")
			}
			p.caps[op] = true
		case core.OpList, core.OpRead:
			// Always available.
		default:
			return nil, fmt.Errorf("gormprovider: unsupported writable operation %q", op)
		}
	}
	if p.caps[core.OpDelete] && p.deletedAt == nil {
		return nil, fmt.Errorf("gormprovider: delete requires a gorm.DeletedAt field")
	}
	return p, nil
}

func validatePrimaryKey(pk *schema.Field) error {
	if !identRe.MatchString(pk.DBName) {
		return fmt.Errorf("gormprovider: unsafe primary key column")
	}
	if pk.Serializer != nil {
		return fmt.Errorf("gormprovider: primary key serializers are not supported")
	}
	switch pk.FieldType.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return nil
	case reflect.String:
		return nil
	default:
		return fmt.Errorf("gormprovider: primary key must be an integer or string")
	}
}

func validateMappedField(sf *schema.Field) error {
	if !identRe.MatchString(sf.DBName) {
		return fmt.Errorf("unsafe column name")
	}
	if sf.Serializer != nil {
		return fmt.Errorf("serializers are not supported")
	}
	if sf.AutoIncrement {
		return fmt.Errorf("auto-increment fields cannot be mapped")
	}
	if !supportedType(sf.FieldType) {
		return fmt.Errorf("unsupported Go type %s", sf.FieldType)
	}
	return nil
}

func supportedType(t reflect.Type) bool {
	if t == reflect.TypeOf(time.Time{}) {
		return true
	}
	if t.Kind() == reflect.Pointer {
		return supportedType(t.Elem())
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	default:
		return false
	}
}

// Capabilities implements core.DataProvider.
func (p *Provider) Capabilities() []core.Operation {
	order := []core.Operation{core.OpList, core.OpRead, core.OpCreate, core.OpUpdate, core.OpDelete}
	out := make([]core.Operation, 0, len(order))
	for _, op := range order {
		if p.caps[op] {
			out = append(out, op)
		}
	}
	return out
}

// ValidateFields implements core.FieldValidator and rejects kind/type mismatches
// at resource registration time.
func (p *Provider) ValidateFields(fields []core.Field) error {
	for _, f := range fields {
		sf, ok := p.fields[f.Name]
		if !ok {
			return fmt.Errorf("field %q is not mapped", f.Name)
		}
		if !kindMatches(f.Kind, sf.FieldType) {
			return fmt.Errorf("field %q: kind %q is incompatible with Go type %s", f.Name, f.Kind, sf.FieldType)
		}
		if f.Nullable && sf.FieldType.Kind() != reflect.Pointer {
			return fmt.Errorf("field %q: nullable fields require a pointer Go field (for example *string)", f.Name)
		}
	}
	return nil
}

func kindMatches(kind core.FieldKind, t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeOf(time.Time{}) {
		return kind == core.KindDatetime
	}
	switch kind {
	case core.KindString, core.KindText, core.KindEnum, core.KindUUID:
		return t.Kind() == reflect.String
	case core.KindBool:
		return t.Kind() == reflect.Bool
	case core.KindInt:
		return isIntegerKind(t.Kind())
	case core.KindDecimal:
		switch t.Kind() {
		case reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return true
		}
		return false
	case core.KindDatetime:
		return false
	default:
		return false
	}
}

func isIntegerKind(k reflect.Kind) bool {
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	default:
		return false
	}
}

// List implements core.DataProvider.
func (p *Provider) List(ctx context.Context, q core.ListQuery) (core.ListResult, error) {
	if err := ctx.Err(); err != nil {
		return core.ListResult{}, err
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	if q.Page > 10000 || q.PageSize > 1000 {
		return core.ListResult{}, core.ErrValidation
	}
	if err := p.validateListQuery(q); err != nil {
		return core.ListResult{}, err
	}
	selectCols, logicalByColumn, err := p.selectColumns(q.SelectFields)
	if err != nil {
		return core.ListResult{}, err
	}
	total, err := p.count(ctx, q)
	if err != nil {
		return core.ListResult{}, err
	}
	db := p.applyFilters(p.db.WithContext(ctx).Model(p.model), q)
	db = db.Select(selectCols)
	db, err = applyOrder(db, q, p.columns, p.pk.DBName)
	if err != nil {
		return core.ListResult{}, err
	}
	offset := int64(q.Page-1) * int64(q.PageSize)
	var raw []map[string]any
	if err := db.Offset(int(offset)).Limit(q.PageSize).Find(&raw).Error; err != nil {
		return core.ListResult{}, mapDBError(err)
	}
	rows := make([]core.Record, 0, len(raw))
	for _, m := range raw {
		rec, err := p.recordFromMap(m, logicalByColumn)
		if err != nil {
			return core.ListResult{}, err
		}
		rows = append(rows, rec)
	}
	return core.ListResult{Rows: rows, Total: total}, nil
}

func (p *Provider) validateListQuery(q core.ListQuery) error {
	for _, f := range q.Filters {
		sf, ok := p.fields[f.Field]
		if !ok {
			return fmt.Errorf("gormprovider: unknown filter field")
		}
		switch f.Operator {
		case "eq":
		case "contains":
			if sf.FieldType.Kind() != reflect.String {
				return fmt.Errorf("gormprovider: contains requires a string field")
			}
		case "gte", "lte":
			switch sf.FieldType.Kind() {
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
				reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
				reflect.Float32, reflect.Float64:
			default:
				if sf.FieldType != reflect.TypeOf(time.Time{}) {
					return fmt.Errorf("gormprovider: range operator requires an ordered field")
				}
			}
		default:
			return fmt.Errorf("gormprovider: unsupported filter operator")
		}
		if _, err := convertValue(f.Value, sf.FieldType); err != nil {
			return core.NewValidationError(map[string]string{f.Field: "Invalid filter value."})
		}
	}
	for _, name := range q.SearchFields {
		sf, ok := p.fields[name]
		if !ok {
			return fmt.Errorf("gormprovider: unknown search field")
		}
		if sf.FieldType.Kind() != reflect.String {
			return core.NewValidationError(map[string]string{name: "Search requires a string field."})
		}
	}
	return nil
}

func (p *Provider) count(ctx context.Context, q core.ListQuery) (int64, error) {
	db := p.applyFilters(p.db.WithContext(ctx).Model(p.model), q)
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return 0, mapDBError(err)
	}
	return total, nil
}

func (p *Provider) applyFilters(db *gorm.DB, q core.ListQuery) *gorm.DB {
	for _, f := range q.Filters {
		sf, ok := p.fields[f.Field]
		if !ok {
			continue
		}
		col := sf.DBName
		switch f.Operator {
		case "eq":
			db = db.Where(col+" = ?", normalizeDBValue(f.Value, sf.FieldType))
		case "contains":
			pattern := "%" + escapeLike(fmt.Sprint(f.Value)) + "%"
			db = db.Where(col+" LIKE ? ESCAPE '!'", pattern)
		case "gte":
			db = db.Where(col+" >= ?", normalizeDBValue(f.Value, sf.FieldType))
		case "lte":
			db = db.Where(col+" <= ?", normalizeDBValue(f.Value, sf.FieldType))
		}
	}
	if q.Search != "" && len(q.SearchFields) > 0 {
		pattern := "%" + escapeLike(q.Search) + "%"
		conds := make([]string, 0, len(q.SearchFields))
		args := make([]any, 0, len(q.SearchFields))
		for _, name := range q.SearchFields {
			sf, ok := p.fields[name]
			if !ok {
				continue
			}
			if sf.FieldType.Kind() != reflect.String {
				continue
			}
			conds = append(conds, sf.DBName+" LIKE ? ESCAPE '!'")
			args = append(args, pattern)
		}
		if len(conds) > 0 {
			db = db.Where("("+strings.Join(conds, " OR ")+")", args...)
		}
	}
	return db
}

func applyOrder(db *gorm.DB, q core.ListQuery, columns map[string]string, pkColumn string) (*gorm.DB, error) {
	cols := make([]clause.OrderByColumn, 0, 2)
	if q.Sort.Field != "" {
		col, ok := columns[q.Sort.Field]
		if !ok {
			return nil, fmt.Errorf("gormprovider: invalid sort column")
		}
		cols = append(cols, clause.OrderByColumn{Column: clause.Column{Name: col}, Desc: q.Sort.Desc})
	}
	// Always add a stable primary-key tie-breaker.
	cols = append(cols, clause.OrderByColumn{Column: clause.Column{Name: pkColumn}, Desc: false})
	return db.Order(clause.OrderBy{Columns: cols}), nil
}

// Get implements core.DataProvider.
func (p *Provider) Get(ctx context.Context, id string, selectFields []string) (core.Record, error) {
	if err := ctx.Err(); err != nil {
		return core.Record{}, err
	}
	idVal, err := p.idToDB(id)
	if err != nil {
		return core.Record{}, core.ErrNotFound
	}
	selectCols, logicalByColumn, err := p.selectColumns(selectFields)
	if err != nil {
		return core.Record{}, err
	}
	var raw []map[string]any
	err = p.db.WithContext(ctx).Model(p.model).Select(selectCols).
		Where(p.pk.DBName+" = ?", idVal).Limit(1).Find(&raw).Error
	if err != nil {
		return core.Record{}, mapDBError(err)
	}
	if len(raw) == 0 {
		return core.Record{}, core.ErrNotFound
	}
	return p.recordFromMap(raw[0], logicalByColumn)
}

// Create implements core.DataProvider.
func (p *Provider) Create(ctx context.Context, m core.Mutation) (core.Record, error) {
	if err := ctx.Err(); err != nil {
		return core.Record{}, err
	}
	if len(m.Values) == 0 {
		return core.Record{}, core.NewValidationError(map[string]string{"_form": "No fields submitted."})
	}
	instance := reflect.New(p.modelType).Elem()
	columns := make([]string, 0, len(m.Values))
	for logical, value := range m.Values {
		sf, ok := p.fields[logical]
		if !ok {
			return core.Record{}, core.NewValidationError(map[string]string{logical: "Unknown field."})
		}
		converted, err := convertValue(value, sf.FieldType)
		if err != nil {
			return core.Record{}, core.NewValidationError(map[string]string{logical: "Invalid value."})
		}
		instance.FieldByIndex(sf.StructField.Index).Set(converted)
		columns = append(columns, sf.DBName)
	}
	if p.version != nil {
		// Initialise the optimistic-concurrency column explicitly; otherwise
		// providers that insert only selected columns would leave it NULL.
		columns = append(columns, p.version.DBName)
	}
	ptr := instance.Addr().Interface()
	if err := p.db.WithContext(ctx).Model(p.model).Select(columns).Create(ptr).Error; err != nil {
		return core.Record{}, mapDBError(err)
	}
	idVal := instance.FieldByIndex(p.pk.StructField.Index).Interface()
	id, err := formatID(idVal)
	if err != nil {
		return core.Record{}, err
	}
	returnFields := append([]string(nil), m.ReturnFields...)
	if len(returnFields) == 0 {
		returnFields = p.fieldOrder
	}
	rec, err := p.Get(ctx, id, returnFields)
	if err != nil {
		return core.Record{ID: id}, err
	}
	rec.ID = id
	return rec, nil
}

// Update implements core.DataProvider. When a version field is configured, the
// update is conditional on id+version and increments version atomically.
func (p *Provider) Update(ctx context.Context, id string, m core.Mutation) (core.Record, error) {
	if err := ctx.Err(); err != nil {
		return core.Record{}, err
	}
	if len(m.Values) == 0 {
		return core.Record{}, core.NewValidationError(map[string]string{"_form": "No fields submitted."})
	}
	idVal, err := p.idToDB(id)
	if err != nil {
		return core.Record{}, core.ErrNotFound
	}
	updates := make(map[string]any, len(m.Values)+1)
	for logical, value := range m.Values {
		sf, ok := p.fields[logical]
		if !ok {
			return core.Record{}, core.NewValidationError(map[string]string{logical: "Unknown field."})
		}
		converted, err := convertValue(value, sf.FieldType)
		if err != nil {
			return core.Record{}, core.NewValidationError(map[string]string{logical: "Invalid value."})
		}
		updates[sf.DBName] = unwrapAny(converted.Interface())
	}
	db := p.db.WithContext(ctx).Model(p.model).Where(p.pk.DBName+" = ?", idVal)
	if p.version != nil {
		if m.Version == "" {
			return core.Record{}, core.ErrConflict
		}
		verVal, err := convertVersion(m.Version, p.version.FieldType)
		if err != nil {
			return core.Record{}, core.ErrConflict
		}
		db = db.Where(p.version.DBName+" = ?", verVal)
		updates[p.version.DBName] = gorm.Expr(p.version.DBName + " + 1")
	}
	res := db.Updates(updates)
	if res.Error != nil {
		return core.Record{}, mapDBError(res.Error)
	}
	if res.RowsAffected == 0 {
		exists, err := p.exists(ctx, idVal)
		if err != nil {
			return core.Record{}, err
		}
		if !exists {
			return core.Record{}, core.ErrNotFound
		}
		if p.version == nil {
			// MySQL reports 0 affected rows for a no-op update.
			// Last-write-wins without a version column: fall through to read.
		} else {
			matches, err := p.versionMatches(ctx, idVal, m.Version)
			if err != nil {
				return core.Record{}, err
			}
			if !matches {
				return core.Record{}, core.ErrConflict
			}
		}
	}
	returnFields := append([]string(nil), m.ReturnFields...)
	if len(returnFields) == 0 {
		returnFields = p.fieldOrder
	}
	rec, err := p.Get(ctx, id, returnFields)
	if err != nil {
		return core.Record{}, err
	}
	rec.ID = id
	return rec, nil
}

// Delete implements soft delete only. Hard delete is never available.
func (p *Provider) Delete(ctx context.Context, id, version string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.caps[core.OpDelete] || p.deletedAt == nil {
		return core.ErrUnsupported
	}
	idVal, err := p.idToDB(id)
	if err != nil {
		return core.ErrNotFound
	}
	db := p.db.WithContext(ctx).Where(p.pk.DBName+" = ?", idVal)
	if p.version != nil {
		if version == "" {
			return core.ErrConflict
		}
		verVal, err := convertVersion(version, p.version.FieldType)
		if err != nil {
			return core.ErrConflict
		}
		db = db.Where(p.version.DBName+" = ?", verVal)
	}
	res := db.Delete(p.model)
	if res.Error != nil {
		return mapDBError(res.Error)
	}
	if res.RowsAffected == 0 {
		exists, err := p.exists(ctx, idVal)
		if err != nil {
			return err
		}
		if !exists {
			return core.ErrNotFound
		}
		return core.ErrConflict
	}
	return nil
}

func (p *Provider) versionMatches(ctx context.Context, idVal any, version string) (bool, error) {
	if p.version == nil || version == "" {
		return false, nil
	}
	verVal, err := convertVersion(version, p.version.FieldType)
	if err != nil {
		return false, nil
	}
	var n int64
	if err := p.db.WithContext(ctx).Model(p.model).
		Where(p.pk.DBName+" = ?", idVal).
		Where(p.version.DBName+" = ?", verVal).Count(&n).Error; err != nil {
		return false, mapDBError(err)
	}
	return n > 0, nil
}

func (p *Provider) exists(ctx context.Context, idVal any) (bool, error) {
	db := p.db.WithContext(ctx).Model(p.model).Where(p.pk.DBName+" = ?", idVal)
	var n int64
	if err := db.Count(&n).Error; err != nil {
		return false, mapDBError(err)
	}
	return n > 0, nil
}

func (p *Provider) selectColumns(logical []string) ([]string, map[string]string, error) {
	cols := make([]string, 0, len(logical)+2)
	seen := make(map[string]bool, len(logical)+2)
	byColumn := make(map[string]string, len(logical))
	add := func(col string) {
		if !seen[col] {
			seen[col] = true
			cols = append(cols, col)
		}
	}
	for _, name := range logical {
		sf, ok := p.fields[name]
		if !ok {
			return nil, nil, fmt.Errorf("gormprovider: %w: %s", errNoSuchField, name)
		}
		add(sf.DBName)
		byColumn[sf.DBName] = name
	}
	add(p.pk.DBName)
	if p.version != nil {
		add(p.version.DBName)
	}
	if len(cols) == 0 {
		return nil, nil, fmt.Errorf("gormprovider: no select columns")
	}
	return cols, byColumn, nil
}

func (p *Provider) recordFromMap(m map[string]any, logicalByColumn map[string]string) (core.Record, error) {
	rec := core.Record{Values: make(map[string]any, len(logicalByColumn))}
	for col, value := range m {
		if col == p.pk.DBName {
			id, err := formatID(value)
			if err != nil {
				return core.Record{}, err
			}
			rec.ID = id
			continue
		}
		if p.version != nil && col == p.version.DBName {
			rec.Version = formatScalar(value)
			continue
		}
		if name, ok := logicalByColumn[col]; ok {
			rec.Values[name] = unwrapAny(value)
		}
	}
	if rec.ID == "" {
		return core.Record{}, fmt.Errorf("gormprovider: primary key was not selected")
	}
	return rec, nil
}

func (p *Provider) idToDB(id string) (any, error) {
	if id == "" || len(id) > 128 {
		return nil, core.ErrNotFound
	}
	switch p.pk.FieldType.Kind() {
	case reflect.String:
		return id, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return nil, err
		}
		v := reflect.New(p.pk.FieldType).Elem()
		if v.OverflowInt(n) {
			return nil, strconv.ErrRange
		}
		v.SetInt(n)
		return v.Interface(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(id, 10, 64)
		if err != nil {
			return nil, err
		}
		v := reflect.New(p.pk.FieldType).Elem()
		if v.OverflowUint(n) {
			return nil, strconv.ErrRange
		}
		v.SetUint(n)
		return v.Interface(), nil
	default:
		return nil, core.ErrNotFound
	}
}

func formatID(v any) (string, error) {
	s := formatScalar(v)
	if s == "" || s == "<nil>" || len(s) > 128 {
		return "", fmt.Errorf("gormprovider: invalid primary key value")
	}
	return s, nil
}

func formatScalar(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []byte:
		return string(x)
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	default:
		return fmt.Sprint(x)
	}
}

func convertValue(value any, t reflect.Type) (reflect.Value, error) {
	out := reflect.New(t).Elem()
	if t.Kind() == reflect.Pointer {
		if value == nil {
			return reflect.Zero(t), nil
		}
		elem := reflect.New(t.Elem()).Elem()
		converted, err := convertValue(value, t.Elem())
		if err != nil {
			return out, err
		}
		elem.Set(converted)
		out.Set(elem.Addr())
		return out, nil
	}
	if value == nil {
		return out, fmt.Errorf("null requires a nullable pointer field")
	}
	if t == reflect.TypeOf(time.Time{}) {
		switch v := value.(type) {
		case time.Time:
			out.Set(reflect.ValueOf(v.UTC()))
			return out, nil
		case string:
			parsed, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return out, err
			}
			out.Set(reflect.ValueOf(parsed.UTC()))
			return out, nil
		default:
			return out, fmt.Errorf("expected time")
		}
	}
	rv := reflect.ValueOf(value)
	if rv.Type().AssignableTo(t) {
		out.Set(rv)
		return out, nil
	}
	switch t.Kind() {
	case reflect.String:
		switch v := value.(type) {
		case string:
			out.SetString(v)
			return out, nil
		case fmt.Stringer:
			out.SetString(v.String())
			return out, nil
		default:
			return out, fmt.Errorf("expected string")
		}
	case reflect.Bool:
		v, ok := value.(bool)
		if !ok {
			return out, fmt.Errorf("expected bool")
		}
		out.SetBool(v)
		return out, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := toInt64(value)
		if err != nil || out.OverflowInt(n) {
			return out, fmt.Errorf("integer out of range")
		}
		out.SetInt(n)
		return out, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := toUint64(value)
		if err != nil || out.OverflowUint(n) {
			return out, fmt.Errorf("unsigned integer out of range")
		}
		out.SetUint(n)
		return out, nil
	case reflect.Float32, reflect.Float64:
		f, err := toFloat64(value)
		if err != nil || out.OverflowFloat(f) {
			return out, fmt.Errorf("float out of range")
		}
		out.SetFloat(f)
		return out, nil
	default:
		return out, fmt.Errorf("unsupported target type")
	}
}

func toInt64(value any) (int64, error) {
	switch v := value.(type) {
	case int:
		return int64(v), nil
	case int64:
		return v, nil
	case int32:
		return int64(v), nil
	case uint:
		if uint64(v) > 1<<63-1 {
			return 0, fmt.Errorf("overflow")
		}
		return int64(v), nil
	case uint64:
		if v > 1<<63-1 {
			return 0, fmt.Errorf("overflow")
		}
		return int64(v), nil
	case float64:
		if v != float64(int64(v)) {
			return 0, fmt.Errorf("not an integer")
		}
		return int64(v), nil
	case string:
		return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	default:
		return 0, fmt.Errorf("not an integer")
	}
}

func toUint64(value any) (uint64, error) {
	switch v := value.(type) {
	case int64:
		if v < 0 {
			return 0, fmt.Errorf("negative")
		}
		return uint64(v), nil
	case uint64:
		return v, nil
	case int:
		if v < 0 {
			return 0, fmt.Errorf("negative")
		}
		return uint64(v), nil
	case string:
		return strconv.ParseUint(strings.TrimSpace(v), 10, 64)
	default:
		return 0, fmt.Errorf("not an unsigned integer")
	}
}

func toFloat64(value any) (float64, error) {
	switch v := value.(type) {
	case float64:
		return v, nil
	case float32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case string:
		return strconv.ParseFloat(strings.TrimSpace(v), 64)
	default:
		return 0, fmt.Errorf("not a number")
	}
}

func convertVersion(raw string, t reflect.Type) (any, error) {
	converted, err := convertValue(raw, t)
	if err != nil {
		return nil, err
	}
	return converted.Interface(), nil
}

func normalizeDBValue(value any, t reflect.Type) any {
	if v, err := convertValue(value, t); err == nil {
		return unwrapAny(v.Interface())
	}
	return value
}

func unwrapAny(v any) any {
	if v == nil {
		return nil
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	return rv.Interface()
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, "!", "!!")
	s = strings.ReplaceAll(s, "%", "!%")
	s = strings.ReplaceAll(s, "_", "!_")
	return s
}

func mapDBError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return core.ErrNotFound
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return core.ErrConflict
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "unique constraint") || strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "duplicate key") || strings.Contains(msg, "constraint failed: unique") {
		return core.ErrConflict
	}
	return fmt.Errorf("gormprovider: query failed: %w", err)
}

package datadashboard

import (
	"context"
	"fmt"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

const explicitCreateSetting = "lattice:data-dashboard:explicit-fields"
const explicitCreateCallbackName = "lattice:data-dashboard:explicit-create"

func installExplicitCreateCallback(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("data dashboard database unavailable")
	}
	callbacks := db.Callback().Create()
	if callbacks.Get(explicitCreateCallbackName) != nil {
		return nil
	}
	return callbacks.After("gorm:before_create").Before("gorm:create").Register(explicitCreateCallbackName, applyExplicitCreateFields)
}
func applyExplicitCreateFields(db *gorm.DB) {
	if db == nil || db.Statement == nil || db.Statement.Schema == nil {
		return
	}
	raw, ok := db.Get(explicitCreateSetting)
	if !ok {
		return
	}
	columns, ok := raw.(map[string]struct{})
	if !ok || len(columns) == 0 {
		return
	}
	schemaCopy := cloneSchemaForExplicit(db.Statement.Schema, columns)
	if schemaCopy != nil {
		db.Statement.Schema = schemaCopy
	}
}
func cloneSchemaForExplicit(source *schema.Schema, columns map[string]struct{}) *schema.Schema {
	if source == nil || len(columns) == 0 {
		return nil
	}
	copySchema := cloneSchema(source)
	fieldCopies := map[*schema.Field]*schema.Field{}
	for _, f := range source.Fields {
		if f == nil {
			continue
		}
		if _, explicit := columns[f.DBName]; !explicit {
			continue
		}
		copyField := *f
		copyField.BindNames = append([]string(nil), f.BindNames...)
		copyField.EmbeddedBindNames = append([]string(nil), f.EmbeddedBindNames...)
		copyField.TagSettings = cloneTagSettings(f.TagSettings)
		original := f.ValueOf
		copyField.ValueOf = func(ctx context.Context, value reflect.Value) (any, bool) {
			v, zero := original(ctx, value)
			if _, ok := columns[f.DBName]; ok {
				return v, false
			}
			return v, zero
		}
		fieldCopies[f] = &copyField
	}
	if len(fieldCopies) == 0 {
		return nil
	}
	replace := func(f *schema.Field) *schema.Field {
		if cloned := fieldCopies[f]; cloned != nil {
			return cloned
		}
		return f
	}
	copySchema.Fields = append([]*schema.Field(nil), source.Fields...)
	for i, f := range copySchema.Fields {
		copySchema.Fields[i] = replace(f)
	}
	copySchema.PrimaryFields = append([]*schema.Field(nil), source.PrimaryFields...)
	for i, f := range copySchema.PrimaryFields {
		copySchema.PrimaryFields[i] = replace(f)
	}
	copySchema.FieldsWithDefaultDBValue = append([]*schema.Field(nil), source.FieldsWithDefaultDBValue...)
	for i, f := range copySchema.FieldsWithDefaultDBValue {
		copySchema.FieldsWithDefaultDBValue[i] = replace(f)
	}
	copySchema.FieldsByName = cloneFieldMap(source.FieldsByName, replace)
	copySchema.FieldsByBindName = cloneFieldMap(source.FieldsByBindName, replace)
	copySchema.FieldsByDBName = cloneFieldMap(source.FieldsByDBName, replace)
	copySchema.DBNames = append([]string(nil), source.DBNames...)
	copySchema.PrimaryFieldDBNames = append([]string(nil), source.PrimaryFieldDBNames...)
	copySchema.PrioritizedPrimaryField = replace(source.PrioritizedPrimaryField)
	for _, f := range fieldCopies {
		f.Schema = copySchema
	}
	return copySchema
}

func cloneSchema(source *schema.Schema) *schema.Schema {
	source.Relationships.Mux.RLock()
	hasOne := append([]*schema.Relationship(nil), source.Relationships.HasOne...)
	belongsTo := append([]*schema.Relationship(nil), source.Relationships.BelongsTo...)
	hasMany := append([]*schema.Relationship(nil), source.Relationships.HasMany...)
	many2many := append([]*schema.Relationship(nil), source.Relationships.Many2Many...)
	relations := make(map[string]*schema.Relationship, len(source.Relationships.Relations))
	for k, v := range source.Relationships.Relations {
		relations[k] = v
	}
	embedded := make(map[string]*schema.Relationships, len(source.Relationships.EmbeddedRelations))
	for k, v := range source.Relationships.EmbeddedRelations {
		embedded[k] = v
	}
	source.Relationships.Mux.RUnlock()
	return &schema.Schema{Name: source.Name, ModelType: source.ModelType, Table: source.Table, PrioritizedPrimaryField: source.PrioritizedPrimaryField, DBNames: append([]string(nil), source.DBNames...), PrimaryFields: append([]*schema.Field(nil), source.PrimaryFields...), PrimaryFieldDBNames: append([]string(nil), source.PrimaryFieldDBNames...), Fields: append([]*schema.Field(nil), source.Fields...), FieldsByName: source.FieldsByName, FieldsByBindName: source.FieldsByBindName, FieldsByDBName: source.FieldsByDBName, FieldsWithDefaultDBValue: append([]*schema.Field(nil), source.FieldsWithDefaultDBValue...), Relationships: schema.Relationships{HasOne: hasOne, BelongsTo: belongsTo, HasMany: hasMany, Many2Many: many2many, Relations: relations, EmbeddedRelations: embedded}, CreateClauses: append([]clause.Interface(nil), source.CreateClauses...), QueryClauses: append([]clause.Interface(nil), source.QueryClauses...), UpdateClauses: append([]clause.Interface(nil), source.UpdateClauses...), DeleteClauses: append([]clause.Interface(nil), source.DeleteClauses...), BeforeCreate: source.BeforeCreate, AfterCreate: source.AfterCreate, BeforeUpdate: source.BeforeUpdate, AfterUpdate: source.AfterUpdate, BeforeDelete: source.BeforeDelete, AfterDelete: source.AfterDelete, BeforeSave: source.BeforeSave, AfterSave: source.AfterSave, AfterFind: source.AfterFind}
}

func cloneFieldMap(source map[string]*schema.Field, replace func(*schema.Field) *schema.Field) map[string]*schema.Field {
	out := make(map[string]*schema.Field, len(source))
	for key, value := range source {
		out[key] = replace(value)
	}
	return out
}
func cloneTagSettings(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	out := make(map[string]string, len(source))
	for k, v := range source {
		out[k] = v
	}
	return out
}

const explicitUpdateSetting = "lattice:data-dashboard:explicit-update-fields"
const explicitUpdateCallbackName = "lattice:data-dashboard:explicit-update-fields"

func installExplicitUpdateCallback(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("data dashboard database unavailable")
	}
	callbacks := db.Callback().Update()
	if callbacks.Get(explicitUpdateCallbackName) != nil {
		return nil
	}
	return callbacks.After("gorm:before_update").Before("gorm:update").Register(explicitUpdateCallbackName, copyHookedUpdateFields)
}
func copyHookedUpdateFields(db *gorm.DB) {
	if db == nil || db.Statement == nil || db.Statement.Schema == nil {
		return
	}
	raw, ok := db.Get(explicitUpdateSetting)
	if !ok {
		return
	}
	columns, ok := raw.(map[string]struct{})
	if !ok || len(columns) == 0 {
		return
	}
	source := reflect.ValueOf(db.Statement.Model)
	destination := reflect.ValueOf(db.Statement.Dest)
	if !source.IsValid() || !destination.IsValid() {
		return
	}
	for source.Kind() == reflect.Pointer {
		if source.IsNil() {
			return
		}
		source = source.Elem()
	}
	for destination.Kind() == reflect.Pointer {
		if destination.IsNil() {
			return
		}
		destination = destination.Elem()
	}
	if source.Kind() != reflect.Struct || destination.Kind() != reflect.Struct {
		return
	}
	for column := range columns {
		field := db.Statement.Schema.FieldsByDBName[column]
		if field == nil || field.PrimaryKey {
			continue
		}
		from := field.ReflectValueOf(db.Statement.Context, source)
		to := field.ReflectValueOf(db.Statement.Context, destination)
		if from.IsValid() && to.IsValid() && from.CanInterface() && to.CanSet() && from.Type().AssignableTo(to.Type()) {
			to.Set(from)
		}
	}
}

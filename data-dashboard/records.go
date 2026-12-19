package datadashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func createRecord(ctx context.Context, db *gorm.DB, p *modelPolicy, input recordInput) (any, error) {
	if db == nil || p == nil || p.Excluded || p.ConfigError != nil || !p.Operations.Read || !p.Operations.Create {
		return nil, &operationError{Status: 404, Code: "unavailable", Message: "This model cannot be created."}
	}
	if err := validateRecordInput(p, input, "create"); err != nil {
		return nil, err
	}
	record := p.Definition.New()
	if err := p.Definition.SetValues(record, input.Values); err != nil {
		return nil, bindingError("", "One or more fields are incompatible with the model.")
	}
	explicit := map[string]struct{}{}
	for _, column := range input.Columns {
		explicit[column] = struct{}{}
	}
	operation := db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx).Set(explicitCreateSetting, explicit).Omit(clause.Associations)
	if err := operation.Create(record).Error; err != nil {
		return nil, err
	}
	return record, nil
}
func updateRecord(ctx context.Context, db *gorm.DB, p *modelPolicy, key map[string]any, input recordInput) (any, error) {
	if db == nil || p == nil || p.Excluded || p.ConfigError != nil || !p.Operations.Read || !p.Operations.Update {
		return nil, &operationError{Status: 404, Code: "unavailable", Message: "This model cannot be updated."}
	}
	if err := validateRecordInput(p, input, "edit"); err != nil {
		return nil, err
	}
	if validateKeyTuple(p.Definition, key) != nil {
		return nil, &operationError{Status: 422, Code: "invalid_identity", Message: "A complete record identity is required."}
	}
	record, err := findRecord(ctx, db, p, key)
	if err != nil {
		return nil, err
	}
	if len(input.Columns) == 0 {
		return record, nil
	}
	if err := p.Definition.SetValues(record, input.Values); err != nil {
		return nil, bindingError("", "One or more fields are incompatible with the model.")
	}
	hookRecord := p.Definition.New()
	reflect.ValueOf(hookRecord).Elem().Set(reflect.ValueOf(record).Elem())
	for _, field := range p.Definition.Schema().PrimaryFields {
		_ = p.Definition.SetValue(hookRecord, field.Name, key[field.Name])
	}
	q := db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx).Model(hookRecord).Omit(clause.Associations).Set(explicitUpdateSetting, explicitColumnSet(input.Columns))
	for _, field := range p.Definition.Schema().PrimaryFields {
		value, ok := key[field.Name]
		if !ok {
			return nil, &operationError{Status: 422, Code: "invalid_identity", Message: "A complete record identity is required."}
		}
		q = q.Where(clause.Eq{Column: clause.Column{Table: clause.CurrentTable, Name: field.DBName}, Value: value})
	}
	updateDest := p.Definition.New()
	reflect.ValueOf(updateDest).Elem().Set(reflect.ValueOf(record).Elem())
	if err := q.Select(input.Columns).Updates(updateDest).Error; err != nil {
		return nil, err
	}
	return updateDest, nil
}
func deleteRecords(ctx context.Context, db *gorm.DB, p *modelPolicy, keys []map[string]any) error {
	if db == nil || p == nil || p.Excluded || p.ConfigError != nil || !p.Operations.Read || !p.Operations.Delete {
		return &operationError{Status: 404, Code: "unavailable", Message: "This model cannot be deleted."}
	}
	if len(keys) == 0 || len(keys) > 100 {
		return &operationError{Status: 422, Code: "invalid_selection", Message: "Select between 1 and 100 records."}
	}
	unique := make([]map[string]any, 0, len(keys))
	seen := map[string]bool{}
	for _, key := range keys {
		if err := validateKeyTuple(p.Definition, key); err != nil {
			return &operationError{Status: 422, Code: "invalid_identity", Message: "A complete record identity is required."}
		}
		signature, err := keySignature(p.Definition, key)
		if err != nil {
			return &operationError{Status: 422, Code: "invalid_identity", Message: "A complete record identity is required."}
		}
		if !seen[signature] {
			seen[signature] = true
			unique = append(unique, key)
		}
	}
	if len(unique) == 0 {
		return &operationError{Status: 422, Code: "invalid_selection", Message: "Select at least one record."}
	}
	silent := db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx)
	return silent.Transaction(func(tx *gorm.DB) error {
		for _, key := range unique {
			record, err := findRecord(ctx, tx, p, key)
			if err != nil {
				return err
			}
			if err := tx.Omit(clause.Associations).Delete(record).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
func explicitColumnSet(columns []string) map[string]struct{} {
	set := make(map[string]struct{}, len(columns))
	for _, column := range columns {
		set[column] = struct{}{}
	}
	return set
}

func validateRecordInput(p *modelPolicy, input recordInput, mode string) error {
	if len(input.Values) != len(input.Columns) {
		return bindingError("", "The submitted fields are inconsistent.")
	}
	allowed := map[string]bool{}
	for _, column := range input.Columns {
		if allowed[column] {
			return bindingError("", "The submitted fields are inconsistent.")
		}
		allowed[column] = true
	}
	for name, value := range input.Values {
		field := p.ByName[name]
		if field == nil || !fieldWritable(field, mode) || !allowed[field.SchemaField.DBName] || !assignableToField(field.Info.GoType, value) {
			return bindingError(name, "This field cannot be changed.")
		}
	}
	for column := range allowed {
		found := false
		for _, field := range p.Fields {
			if field.SchemaField.DBName == column {
				if _, ok := input.Values[field.Info.Name]; ok {
					found = true
				}
				break
			}
		}
		if !found {
			return bindingError("", "The submitted fields are inconsistent.")
		}
	}
	return nil
}
func validateKeyTuple(def *data.ModelDefinition, key map[string]any) error {
	fields := def.Schema().PrimaryFields
	if len(fields) == 0 || len(key) != len(fields) {
		return errNoPrimaryKey
	}
	for _, field := range fields {
		value, ok := key[field.Name]
		if !ok || !assignableToField(field.FieldType, value) {
			return fmt.Errorf("invalid key tuple")
		}
	}
	return nil
}
func keySignature(def *data.ModelDefinition, key map[string]any) (string, error) {
	parts := make([]keyPart, 0, len(def.Schema().PrimaryFields))
	for _, field := range def.Schema().PrimaryFields {
		part, err := encodeKeyPart(field, key[field.Name])
		if err != nil {
			return "", err
		}
		parts = append(parts, part)
	}
	encoded, err := json.Marshal(parts)
	return string(encoded), err
}

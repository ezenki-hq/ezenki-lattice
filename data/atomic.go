package data

import (
	"fmt"
	"reflect"
	"strings"

	"gorm.io/gorm"
)

// FindAndUpdate atomically updates at most limit rows matching query and scans
// the updated rows into destination. query must be a simple model scope with
// deterministic Order; destination must be a pointer to a slice of that model.
func FindAndUpdate(query *gorm.DB, destination any, updates map[string]any, limit int) (int64, error) {
	if query == nil || query.Statement == nil || query.Statement.Model == nil {
		return 0, fmt.Errorf("atomic update requires a model query")
	}
	if destination == nil || reflect.ValueOf(destination).Kind() != reflect.Pointer || reflect.ValueOf(destination).IsNil() || reflect.ValueOf(destination).Elem().Kind() != reflect.Slice {
		return 0, fmt.Errorf("atomic update destination must be a pointer to a model slice")
	}
	if limit < 0 {
		return 0, fmt.Errorf("atomic update limit cannot be negative")
	}
	rows := reflect.ValueOf(destination).Elem()
	rows.Set(reflect.MakeSlice(rows.Type(), 0, 0))
	if limit == 0 {
		return 0, nil
	}
	if len(updates) == 0 {
		return 0, fmt.Errorf("atomic update requires assignments")
	}
	modelType := rows.Type().Elem()
	if modelType.Kind() == reflect.Pointer {
		modelType = modelType.Elem()
	}
	if reflect.TypeOf(query.Statement.Model) != modelType && reflect.TypeOf(query.Statement.Model) != reflect.PointerTo(modelType) {
		return 0, fmt.Errorf("atomic update model and destination types differ")
	}
	if query.Dialector.Name() == "postgres" {
		return findAndUpdatePostgres(query, destination, updates, limit)
	}
	if query.Dialector.Name() != "sqlite" {
		return 0, fmt.Errorf("atomic update unsupported for database %q", query.Dialector.Name())
	}
	return findAndUpdateSQLite(query, destination, updates, limit)
}

func quotedColumn(db *gorm.DB, name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("empty update column")
	}
	schema := db.Statement.Schema
	if schema == nil {
		statement := &gorm.Statement{DB: db}
		if err := statement.Parse(db.Statement.Model); err != nil {
			return "", err
		}
		schema = statement.Schema
	}
	field := schema.LookUpField(name)
	if field == nil || field.DBName == "" {
		return "", fmt.Errorf("unknown mapped field %q", name)
	}
	var quoted strings.Builder
	db.Dialector.QuoteTo(&quoted, field.DBName)
	return quoted.String(), nil
}

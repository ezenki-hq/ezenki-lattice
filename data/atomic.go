package data

import (
	"fmt"
	"reflect"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
	if err := validateAtomicScope(query); err != nil {
		return 0, err
	}
	modelType := rows.Type().Elem()
	if modelType.Kind() == reflect.Pointer {
		modelType = modelType.Elem()
	}
	if reflect.TypeOf(query.Statement.Model) != modelType && reflect.TypeOf(query.Statement.Model) != reflect.PointerTo(modelType) {
		return 0, fmt.Errorf("atomic update model and destination types differ")
	}
	for key := range updates {
		if _, err := quotedColumn(query, key); err != nil {
			return 0, err
		}
	}
	if query.Dialector.Name() == "postgres" {
		return findAndUpdatePostgres(query, destination, updates, limit)
	}
	if query.Dialector.Name() != "sqlite" {
		return 0, fmt.Errorf("atomic update unsupported for database %q", query.Dialector.Name())
	}
	return findAndUpdateSQLite(query, destination, updates, limit)
}

func validateAtomicScope(query *gorm.DB) error {
	limit, hasLimit := query.Statement.Clauses["LIMIT"].Expression.(clause.Limit)
	if (hasLimit && limit.Offset > 0) || len(query.Statement.Joins) > 0 || len(query.Statement.Preloads) > 0 || query.Statement.Clauses["GROUP BY"].Name != "" || query.Statement.Clauses["HAVING"].Name != "" || query.Statement.SQL.Len() > 0 {
		return fmt.Errorf("atomic operation does not support offsets, joins, preloads, grouping, or raw SQL scopes")
	}
	stmt := &gorm.Statement{DB: query}
	if err := stmt.Parse(query.Statement.Model); err != nil {
		return err
	}
	if len(stmt.Schema.PrimaryFields) != 1 {
		return fmt.Errorf("atomic operation requires one primary key")
	}
	return nil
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

// DeleteBatch atomically deletes at most limit rows from an ordered model scope.
func DeleteBatch(query *gorm.DB, limit int) (int64, error) {
	if query == nil || query.Statement == nil || query.Statement.Model == nil {
		return 0, fmt.Errorf("batch delete requires a model query")
	}
	if limit < 0 {
		return 0, fmt.Errorf("batch delete limit cannot be negative")
	}
	if limit == 0 {
		return 0, nil
	}
	if err := validateAtomicScope(query); err != nil {
		return 0, err
	}
	stmt := &gorm.Statement{DB: query}
	if err := stmt.Parse(query.Statement.Model); err != nil {
		return 0, err
	}
	if len(stmt.Schema.PrimaryFields) != 1 {
		return 0, fmt.Errorf("batch delete requires one primary key")
	}
	if query.Statement.Clauses["ORDER BY"].Name == "" {
		return 0, fmt.Errorf("batch delete requires deterministic ordering")
	}
	pk := stmt.Schema.PrioritizedPrimaryField.DBName
	candidate := query.Session(&gorm.Session{}).Model(query.Statement.Model).Select(pk).Limit(limit)
	result := query.Session(&gorm.Session{}).Where(pk+" IN (?)", candidate).Delete(query.Statement.Model)
	return result.RowsAffected, result.Error
}

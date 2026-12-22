package data

import (
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func findAndUpdateSQLite(query *gorm.DB, destination any, updates map[string]any, limit int) (int64, error) {
	model := query.Statement.Model
	stmt := &gorm.Statement{DB: query}
	if err := stmt.Parse(model); err != nil {
		return 0, err
	}
	if len(stmt.Schema.PrimaryFields) != 1 {
		return 0, fmt.Errorf("atomic update requires one primary key")
	}
	if query.Statement.Clauses["ORDER BY"].Name == "" {
		return 0, fmt.Errorf("atomic update requires deterministic ordering")
	}
	pk := stmt.Schema.PrioritizedPrimaryField.DBName
	candidate := query.Session(&gorm.Session{NewDB: true}).Model(model).Select(pk).Limit(limit)
	result := query.Session(&gorm.Session{NewDB: true}).Model(destination).Table(stmt.Schema.Table).
		Where(pk+" IN (?)", candidate).Clauses(clause.Returning{}).Updates(updates)
	if result.Error != nil {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

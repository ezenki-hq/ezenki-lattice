package data

import (
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

func findAndUpdatePostgres(query *gorm.DB, destination any, updates map[string]any, limit int) (int64, error) {
	stmt := &gorm.Statement{DB: query}
	if err := stmt.Parse(query.Statement.Model); err != nil {
		return 0, err
	}
	if len(stmt.Schema.PrimaryFields) != 1 {
		return 0, fmt.Errorf("atomic update requires one primary key")
	}
	if query.Statement.Clauses["ORDER BY"].Name == "" {
		return 0, fmt.Errorf("atomic update requires deterministic ordering")
	}
	pk := stmt.Schema.PrioritizedPrimaryField.DBName
	candidateDB := query.Session(&gorm.Session{DryRun: true}).Select(pk).Limit(limit).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
	candidate := candidateDB.Find(reflect.New(stmt.Schema.ModelType).Interface())
	if candidate.Error != nil {
		return 0, candidate.Error
	}
	candidateSQL := regexp.MustCompile(`\$[0-9]+`).ReplaceAllString(candidate.Statement.SQL.String(), "?")
	if candidateSQL == "" {
		return 0, fmt.Errorf("could not build atomic candidate query")
	}
	var qt strings.Builder
	table := query.Statement.Table
	if table == "" {
		table = stmt.Schema.Table
	}
	query.Dialector.QuoteTo(&qt, table)
	cols := make([]string, 0, len(updates))
	for k := range updates {
		cols = append(cols, k)
	}
	sort.Strings(cols)
	args := append([]any(nil), candidate.Statement.Vars...)
	sets := make([]string, 0, len(cols))
	for _, k := range cols {
		f := stmt.Schema.LookUpField(k)
		if f == nil || f.DBName == "" {
			return 0, fmt.Errorf("unknown mapped field %q", k)
		}
		var qc strings.Builder
		query.Dialector.QuoteTo(&qc, f.DBName)
		v := updates[k]
		if ex, ok := v.(clause.Expr); ok {
			sets = append(sets, qc.String()+" = "+ex.SQL)
			args = append(args, ex.Vars...)
		} else {
			sets = append(sets, qc.String()+" = ?")
			args = append(args, v)
		}
	}
	var qpk strings.Builder
	query.Dialector.QuoteTo(&qpk, pk)
	sql := fmt.Sprintf("WITH candidates AS (%s), updated AS (UPDATE %s SET %s WHERE %s IN (SELECT %s FROM candidates) RETURNING *) SELECT * FROM updated", candidateSQL, qt.String(), strings.Join(sets, ", "), qpk.String(), qpk.String())
	result := query.Session(&gorm.Session{NewDB: true}).Raw(sql, args...).Scan(destination)
	if result.Error != nil {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

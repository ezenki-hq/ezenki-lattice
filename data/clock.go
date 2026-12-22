package data

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

// DatabaseNow returns an expression evaluated by the configured database clock.
func DatabaseNow(db *gorm.DB) (clause.Expression, error) {
	if db == nil || db.Dialector == nil {
		return nil, fmt.Errorf("database clock requires a configured database")
	}
	switch db.Dialector.Name() {
	case "postgres":
		return clause.Expr{SQL: "clock_timestamp()"}, nil
	case "sqlite":
		return clause.Expr{SQL: "strftime('%Y-%m-%d %H:%M:%f','now')"}, nil
	default:
		return nil, fmt.Errorf("database clock unsupported for database %q", db.Dialector.Name())
	}
}

// DatabaseTimeAfter returns a database-clock expression offset by duration.
func DatabaseTimeAfter(db *gorm.DB, offset time.Duration) (clause.Expression, error) {
	if offset < 0 {
		return nil, fmt.Errorf("database clock offset cannot be negative")
	}
	if db == nil || db.Dialector == nil {
		return nil, fmt.Errorf("database clock requires a configured database")
	}
	switch db.Dialector.Name() {
	case "postgres":
		return clause.Expr{SQL: "clock_timestamp() + (? * interval '1 microsecond')", Vars: []any{offset.Microseconds()}}, nil
	case "sqlite":
		return clause.Expr{SQL: "strftime('%Y-%m-%d %H:%M:%f','now', ?)", Vars: []any{fmt.Sprintf("+%.6f seconds", offset.Seconds())}}, nil
	default:
		return nil, fmt.Errorf("database clock unsupported for database %q", db.Dialector.Name())
	}
}

// DatabaseTime reads the configured database's current wall-clock timestamp.
func DatabaseTime(ctx context.Context, db *gorm.DB) (time.Time, error) {
	expr, err := DatabaseNow(db)
	if err != nil {
		return time.Time{}, err
	}
	if db.Dialector.Name() == "postgres" {
		var value time.Time
		err = db.WithContext(ctx).Raw("SELECT ?", expr).Scan(&value).Error
		return value, err
	}
	var value string
	if err = db.WithContext(ctx).Raw("SELECT ?", expr).Scan(&value).Error; err != nil {
		return time.Time{}, err
	}
	return parseDatabaseTime(value)
}
func parseDatabaseTime(value string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999Z07:00"} {
		if parsed, err := time.ParseInLocation(layout, value, time.UTC); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("parse database timestamp %q", value)
}

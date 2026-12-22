package data

import (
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

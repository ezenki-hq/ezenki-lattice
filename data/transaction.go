package data

import (
	"database/sql"
	"fmt"
	"gorm.io/gorm"
)

// ErrUnsupportedCapability reports a database operation unavailable for a driver.
var ErrUnsupportedCapability = fmt.Errorf("data capability is unsupported")

// RequireTransaction verifies tx is an active GORM transaction compatible with db.
// GORM does not expose transaction origin, so callers must derive tx from db.
func RequireTransaction(db, tx *gorm.DB) error {
	if db == nil || db.Dialector == nil || tx == nil || tx.Dialector == nil {
		return fmt.Errorf("configured database and transaction are required")
	}
	if db.Dialector.Name() != tx.Dialector.Name() {
		return fmt.Errorf("transaction database does not match Data database")
	}
	if tx.Statement == nil {
		return fmt.Errorf("transaction is not initialized")
	}
	if _, ok := tx.Statement.ConnPool.(*sql.Tx); !ok {
		return fmt.Errorf("a live database transaction is required")
	}
	if err := tx.Session(&gorm.Session{NewDB: true}).Exec("SELECT 1").Error; err != nil {
		return fmt.Errorf("transaction is not live: %w", err)
	}
	return nil
}

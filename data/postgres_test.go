package data_test

import (
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"os"
	"testing"
	"time"
)

func TestPostgresAtomicSkipLocked(t *testing.T) {
	dsn := os.Getenv("LATTICE_TASK_POSTGRES_URL")
	if dsn == "" {
		if os.Getenv("LATTICE_TASK_REQUIRE_POSTGRES") == "1" {
			t.Fatal("PostgreSQL required but LATTICE_TASK_POSTGRES_URL is unset")
		}
		t.Skip("set LATTICE_TASK_POSTGRES_URL to run PostgreSQL tests")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	table := "data_atomic_" + time.Now().Format("150405000000")
	if err = db.Table(table).AutoMigrate(&atomicRecord{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Table(table).Create(&[]atomicRecord{{State: "ready"}, {State: "ready"}}).Error; err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	var locked atomicRecord
	if err = tx.Table(table).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", 1).First(&locked).Error; err != nil {
		t.Fatal(err)
	}
	var claimed []atomicRecord
	n, err := data.FindAndUpdate(db.Table(table).Model(&atomicRecord{}).Where("state = ?", "ready").Order("id"), &claimed, map[string]any{"State": "claimed"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || claimed[0].ID != 2 {
		t.Fatalf("claimed=%+v n=%d", claimed, n)
	}
}

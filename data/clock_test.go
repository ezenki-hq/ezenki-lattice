package data_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresClockAdvancesInsideTransaction(t *testing.T) {
	dsn := os.Getenv("LATTICE_TASK_POSTGRES_URL")
	if dsn == "" {
		if os.Getenv("LATTICE_TASK_REQUIRE_POSTGRES") == "1" {
			t.Fatal("PostgreSQL required but URL missing")
		}
		t.Skip("PostgreSQL not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	before, err := data.DatabaseTime(context.Background(), tx)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(25 * time.Millisecond)
	after, err := data.DatabaseTime(context.Background(), tx)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := after.Sub(before); elapsed < 20*time.Millisecond {
		t.Fatalf("database clock did not advance in transaction: %s", elapsed)
	}
}

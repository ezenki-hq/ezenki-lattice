package data_test

import (
	"context"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func TestSQLiteNotificationsUsePolling(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := data.Notify(db, "lattice_test", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := data.Listen(context.Background(), db, "lattice_test"); err == nil {
		t.Fatal("SQLite listener unexpectedly available")
	}
}

func TestPostgresNotifyCommitAndRollback(t *testing.T) {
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
	topic := "task_notify_test"
	sub, err := data.Listen(context.Background(), db, topic)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	select {
	case <-sub.Notifications():
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not connect")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	if err := data.Notify(tx, topic, "rollback"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-sub.Notifications():
		t.Fatalf("rollback notification delivered: %+v", n)
	case <-time.After(150 * time.Millisecond):
	}
	tx = db.Begin()
	if err := data.Notify(tx, topic, "committed"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit().Error; err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-sub.Notifications():
		if n.Payload != "committed" {
			t.Fatalf("notification=%+v", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("committed notification not delivered")
	}
}

func TestPostgresListenerReconnectsAfterBackendTermination(t *testing.T) {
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
	topic := "task_reconnect_test"
	sub, err := data.Listen(context.Background(), db, topic)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	waitWake := func(reconnected bool) {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case n, ok := <-sub.Notifications():
				if !ok {
					t.Fatal("listener channel closed")
				}
				if n.Reconnected == reconnected {
					return
				}
			case <-timer.C:
				t.Fatal("listener wake timed out")
			}
		}
	}
	waitWake(true)
	var pid int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		err = db.Raw("SELECT pid FROM pg_stat_activity WHERE query = ? AND pid <> pg_backend_pid() ORDER BY pid DESC LIMIT 1", "LISTEN "+topic).Scan(&pid).Error
		if err == nil && pid > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("listener backend not found")
	}
	if err = db.Exec("SELECT pg_terminate_backend(?)", pid).Error; err != nil {
		t.Fatal(err)
	}
	waitWake(true)
	if err = data.Notify(db, topic, "after-reconnect"); err != nil {
		t.Fatal(err)
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case n := <-sub.Notifications():
		if n.Payload != "after-reconnect" {
			t.Fatalf("notification=%+v", n)
		}
	case <-timer.C:
		t.Fatal("notification after reconnect not delivered")
	}
}

package task

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func testStore(t *testing.T) (*taskStore, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/store.sqlite?_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&taskRecord{}); err != nil {
		t.Fatal(err)
	}
	cfg, err := normalizeConfig(Config{LeaseDuration: time.Second, HeartbeatInterval: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	s, err := newTaskStore(db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s, db
}
func TestNativeTaskStoreInsertAndClaimRouting(t *testing.T) {
	s, db := testStore(t)
	payload := json.RawMessage(`{"v":1}`)
	opts := TaskOptions{Priority: 1, MaxAttempts: 2, RetryDelays: []time.Duration{time.Millisecond}}
	id, err := s.insert(context.Background(), "orders", "send", payload, opts)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := s.insert(context.Background(), "billing", "bill", payload, opts)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.claim(context.Background(), []string{"orders"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 || claimed[0].ID != id || claimed[0].Attempts != 1 || claimed[0].RetryCount != 0 || claimed[0].ClaimToken == "" {
		t.Fatalf("claimed=%+v", claimed)
	}
	var other taskRecord
	if err = db.First(&other, id2).Error; err != nil {
		t.Fatal(err)
	}
	if other.Status != taskPending {
		t.Fatalf("foreign task status=%s", other.Status)
	}
}
func TestNativeTaskStoreTransactionalPublish(t *testing.T) {
	s, db := testStore(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	id, err := s.insertTx(context.Background(), tx, "orders", "send", json.RawMessage(`null`), TaskOptions{Priority: 1, RetryDelays: []time.Duration{time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err = db.Model(&taskRecord{}).Where("id = ?", id).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rolled-back task count=%d", count)
	}
	if err = data.RequireTransaction(db, db); err == nil {
		t.Fatal("root DB accepted")
	}
}

func TestNativeStoreFinishRetriesAndFences(t *testing.T) {
	s, db := testStore(t)
	id, err := s.insert(context.Background(), "orders", "send", json.RawMessage(`null`), TaskOptions{MaxAttempts: 2, Priority: 1, RetryDelays: []time.Duration{20 * time.Millisecond}})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	rec := claimed[0]
	changed, err := s.finish(context.Background(), rec, errors.New("temporary"))
	if err != nil || !changed {
		t.Fatalf("first finish changed=%v err=%v", changed, err)
	}
	var pending taskRecord
	if err = db.First(&pending, id).Error; err != nil {
		t.Fatal(err)
	}
	if pending.Status != taskPending || pending.RetryCount != 0 || pending.LastError != "temporary" || pending.ClaimToken != "" {
		t.Fatalf("retry state=%+v", pending)
	}
	if changed, err = s.finish(context.Background(), rec, nil); err != nil || changed {
		t.Fatalf("stale finish changed=%v err=%v", changed, err)
	}
	time.Sleep(25 * time.Millisecond)
	claimed, err = s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("retry claim=%+v err=%v", claimed, err)
	}
	if claimed[0].Attempts != 2 || claimed[0].RetryCount != 1 || claimed[0].ClaimToken == rec.ClaimToken {
		t.Fatalf("retry metadata=%+v", claimed[0])
	}
	changed, err = s.finish(context.Background(), claimed[0], errors.New("permanent"))
	if err != nil || !changed {
		t.Fatalf("terminal finish=%v err=%v", changed, err)
	}
	var failed taskRecord
	if err = db.First(&failed, id).Error; err != nil {
		t.Fatal(err)
	}
	if failed.Status != taskFailed || failed.FinishedAt == nil {
		t.Fatalf("terminal state=%+v", failed)
	}
}

func TestNativeStorePostgresClaim(t *testing.T) {
	dsn := os.Getenv("LATTICE_TASK_POSTGRES_URL")
	if dsn == "" {
		if os.Getenv("LATTICE_TASK_REQUIRE_POSTGRES") == "1" {
			t.Fatal("PostgreSQL required but URL is unset")
		}
		t.Skip("PostgreSQL not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err = db.AutoMigrate(&taskRecord{}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := normalizeConfig(Config{})
	s, _ := newTaskStore(db, cfg)
	id, err := s.insert(context.Background(), "orders", "send", json.RawMessage(`null`), TaskOptions{Priority: 1, RetryDelays: []time.Duration{time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(claimed) != 1 || claimed[0].ID != id {
		t.Fatalf("claimed=%+v err=%v", claimed, err)
	}
}

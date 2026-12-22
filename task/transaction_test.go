package task

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
)

func TestPublishTxCommitAndRollback(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/publish.sqlite?_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	if err = db.AutoMigrate(&taskRecord{}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := normalizeConfig(Config{})
	store, _ := newTaskStore(db, cfg)
	p := newTaskPublisher()
	p.txInsert = func(ctx context.Context, tx *gorm.DB, typ string, payload json.RawMessage, opts TaskOptions) (int64, error) {
		return store.insertTx(ctx, tx, "orders", typ, payload, opts)
	}
	p.markReady()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	id, err := p.PublishTx(context.Background(), tx, "created", map[string]string{"x": "y"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&taskRecord{}).Where("id = ?", id).Count(&count)
	if count != 0 {
		t.Fatalf("rollback left task count=%d", count)
	}
	tx = db.Begin()
	id, err = p.PublishTx(context.Background(), tx, "created", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	tx.Model(&taskRecord{}).Where("id = ?", id).Count(&count)
	if count != 1 {
		t.Fatal("task missing from caller transaction")
	}
	if err = tx.Commit().Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&taskRecord{}).Where("id = ?", id).Count(&count)
	if count != 1 {
		t.Fatalf("commit task count=%d", count)
	}
	p.stopAdmissions(ErrStopped)
}
func TestPublishTxRejectsInvalidAndStopped(t *testing.T) {
	var p *TaskPublisher
	if _, err := p.PublishTx(context.Background(), nil, "x", nil, nil); !errors.Is(err, ErrNotReady) {
		t.Fatalf("nil publisher: %v", err)
	}
	p = newTaskPublisher()
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	p.txInsert = func(_ context.Context, tx *gorm.DB, _ string, _ json.RawMessage, _ TaskOptions) (int64, error) {
		if err := data.RequireTransaction(db, tx); err != nil {
			return 0, err
		}
		return 1, nil
	}
	p.markReady()
	if _, err := p.PublishTx(context.Background(), db, "x", nil, nil); err == nil {
		t.Fatalf("nil tx: %v", err)
	}
	p.stopAdmissions(ErrStopped)
	tx := db.Begin()
	if _, err := p.PublishTx(context.Background(), tx, "x", nil, nil); !errors.Is(err, ErrStopped) {
		t.Fatalf("stopped: %v", err)
	}
	_ = tx.Rollback()
}

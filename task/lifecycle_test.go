package task

import (
	"context"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestInitializeOnly(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/migrate.sqlite?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	module, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"store": store, "task": module}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Raw("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='river_job'").Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("river_job table count=%d", count)
	}
}
func TestRunPublishOnly(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/publish.sqlite?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &setupProvider{}
	mod, _ := New(Config{Listen: false})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"store": store, "task": mod, "owner": provider})
	}()
	deadline := time.After(5 * time.Second)
	for provider.getPublisher() == nil {
		select {
		case <-deadline:
			t.Fatal("publisher not assigned")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	select {
	case <-time.After(10 * time.Millisecond):
	case <-deadline:
		t.Fatal("run did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}

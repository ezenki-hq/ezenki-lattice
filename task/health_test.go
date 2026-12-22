package task

import (
	"context"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestHealthCheckRequiresRuntimeAndReadableTaskTable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/task-health.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	mod, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": store, "task": mod}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if err := mod.(*module).HealthCheck(context.Background()); err == nil {
		t.Fatal("initialize-only Task reported healthy")
	}
	if err := db.AutoMigrate(&taskRecord{}); err != nil {
		t.Fatal(err)
	}
	mod.(*module).mu.Lock()
	mod.(*module).healthReady = true
	mod.(*module).mu.Unlock()
	if err := mod.(*module).HealthCheck(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := mod.(*module).HealthCheck(ctx); err == nil {
		t.Fatal("canceled check reported healthy")
	}
}

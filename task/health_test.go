package task

import (
	"context"
	"errors"
	"testing"
	"time"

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
	if err := mod.(*module).HealthCheck(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check error=%v", err)
	}
	var before int64
	if err := db.Model(&taskRecord{}).Count(&before).Error; err != nil {
		t.Fatal(err)
	}
	if err := mod.(*module).HealthCheck(context.Background()); err != nil {
		t.Fatal(err)
	}
	var after int64
	if err := db.Model(&taskRecord{}).Count(&after).Error; err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("health check changed task rows: before=%d after=%d", before, after)
	}
	if err := db.Migrator().DropTable(&taskRecord{}); err != nil {
		t.Fatal(err)
	}
	if err := mod.(*module).HealthCheck(context.Background()); err == nil {
		t.Fatal("missing task table reported healthy")
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	if err := mod.(*module).HealthCheck(context.Background()); err == nil {
		t.Fatal("closed task database reported healthy")
	}
}

func TestHealthCheckRuntimeReadinessInPublisherAndListeningModes(t *testing.T) {
	for _, listen := range []bool{false, true} {
		t.Run(map[bool]string{false: "publisher-only", true: "listening"}[listen], func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/task-health-mode.sqlite"), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			initialStore, _ := data.New(db)
			initialTask, _ := New(Config{Listen: listen})
			if err := core.RunLattice(context.Background(), map[string]core.Module{"data": initialStore, "task": initialTask}, core.InitializeOnlyStrategy); err != nil {
				t.Fatal(err)
			}
			store, _ := data.New(db)
			runtimeTask, _ := New(Config{Listen: listen})
			runtime := runtimeTask.(*module)
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() {
				done <- core.RunLattice(ctx, map[string]core.Module{"data": store, "task": runtimeTask}, core.RunOnlyStrategy)
			}()
			deadline := time.NewTimer(time.Second)
			ticker := time.NewTicker(time.Millisecond)
			defer ticker.Stop()
			for {
				if err := runtime.HealthCheck(context.Background()); err == nil {
					break
				}
				select {
				case err := <-done:
					cancel()
					t.Fatalf("Task exited before readiness: %v", err)
				case <-deadline.C:
					cancel()
					<-done
					t.Fatal("Task did not become healthy")
				case <-ticker.C:
				}
			}
			cancel()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if err := runtime.HealthCheck(context.Background()); err == nil {
				t.Fatal("Task remained healthy after Run returned")
			}
		})
	}
}

func TestHealthCheckBecomesUnhealthyBeforeTaskDrainCompletes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/task-health-drain.sqlite?_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	initialStore, _ := data.New(db)
	initialTask, _ := New(Config{Listen: true})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": initialStore, "task": initialTask}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	runtimeTask, _ := New(Config{Listen: true, ShutdownTimeout: time.Second, MaxConcurrentTasks: 1, PollInterval: 10 * time.Millisecond, HeartbeatInterval: 20 * time.Millisecond, LeaseDuration: 100 * time.Millisecond, RecoveryInterval: time.Second})
	runtime := runtimeTask.(*module)
	provider := &drainProvider{started: make(chan struct{}), release: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"data": store, "task": runtimeTask, "orders": provider}, core.RunOnlyStrategy)
	}()
	select {
	case <-provider.started:
	case <-time.After(time.Second):
		cancel()
		<-done
		t.Fatal("task handler did not start")
	}
	cancel()
	publisher := provider.publisher
	select {
	case <-publisher.stopping:
	case <-time.After(time.Second):
		close(provider.release)
		<-done
		t.Fatal("publisher admissions were not stopped")
	}
	if err := runtime.HealthCheck(context.Background()); err == nil {
		close(provider.release)
		<-done
		t.Fatal("Task remained healthy during shutdown drain")
	}
	close(provider.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Task did not finish graceful shutdown")
	}
}

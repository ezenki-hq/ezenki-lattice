package task

import (
	"context"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
	"time"
)

func TestInitializeOnlyMigratesDataRegisteredTaskModel(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/initialize.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	module, _ := New(Config{})
	if err = core.RunLattice(context.Background(), map[string]core.Module{"store": store, "task": module}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable(&taskRecord{}) {
		t.Fatal("Data did not migrate task model")
	}
}
func TestRunOnlyDoesNotMigrateTaskModel(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/runonly.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	module, _ := New(Config{})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	if err = core.RunLattice(ctx, map[string]core.Module{"store": store, "task": module}, core.RunOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&taskRecord{}) {
		t.Fatal("RunOnly migrated task table")
	}
}

type drainProvider struct {
	publisher *TaskPublisher
	started   chan struct{}
	release   chan struct{}
}

func (p *drainProvider) RegisterTasks(pub *TaskPublisher) { p.publisher = pub }
func (p *drainProvider) ProcessTask(ctx context.Context, _ Task) error {
	close(p.started)
	select {
	case <-p.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (p *drainProvider) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	if _, err := p.publisher.Publish(ctx, "drain", nil, nil); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}
func TestGracefulShutdownRenewsActiveLease(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/drain.sqlite?_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &drainProvider{started: make(chan struct{}), release: make(chan struct{})}
	module, _ := New(Config{Listen: true, ShutdownTimeout: time.Second, MaxConcurrentTasks: 1, PollInterval: 10 * time.Millisecond, LeaseDuration: 120 * time.Millisecond, HeartbeatInterval: 20 * time.Millisecond, RecoveryInterval: time.Second})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"data": store, "task": module, "orders": provider})
	}()
	select {
	case <-provider.started:
	case <-time.After(time.Second):
		t.Fatal("handler did not start")
	}
	cancel()
	time.Sleep(250 * time.Millisecond)
	var record taskRecord
	if err := db.Where("status = ?", taskRunning).First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.LeaseExpiresAt == nil || !record.LeaseExpiresAt.After(time.Now()) {
		t.Fatalf("lease not renewed during graceful drain: %v", record.LeaseExpiresAt)
	}
	close(provider.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("graceful shutdown did not finish")
	}
	if err := db.Where("id = ? AND status = ?", record.ID, taskCompleted).First(&record).Error; err != nil {
		t.Fatal(err)
	}
}

func TestShutdownDeadlineCancelsAndJoinsHandler(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/deadline.sqlite?_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &drainProvider{started: make(chan struct{}), release: make(chan struct{})}
	module, _ := New(Config{Listen: true, ShutdownTimeout: 100 * time.Millisecond, MaxConcurrentTasks: 1, PollInterval: 10 * time.Millisecond, LeaseDuration: 200 * time.Millisecond, HeartbeatInterval: 25 * time.Millisecond, RecoveryInterval: time.Second})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"data": store, "task": module, "orders": provider})
	}()
	select {
	case <-provider.started:
	case <-time.After(time.Second):
		t.Fatal("handler did not start")
	}
	cancel()
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown did not join cooperative handler after deadline cancellation")
	}
}

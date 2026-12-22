package task

import (
	"context"
	"encoding/json"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"sync"
	"testing"
	"time"
)

type nativeIntegrationProvider struct {
	mu        sync.Mutex
	publisher *TaskPublisher
	received  chan Task
	submit    bool
	cancel    context.CancelFunc
}

func (p *nativeIntegrationProvider) RegisterTasks(pub *TaskPublisher) {
	p.mu.Lock()
	p.publisher = pub
	p.mu.Unlock()
}
func (p *nativeIntegrationProvider) ProcessTask(_ context.Context, t Task) error {
	p.received <- t
	return nil
}
func (p *nativeIntegrationProvider) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	if p.submit {
		p.mu.Lock()
		pub := p.publisher
		p.mu.Unlock()
		if pub == nil {
			return context.Canceled
		}
		if _, err := pub.Publish(ctx, "send", map[string]int{"value": 7}, nil); err != nil {
			return err
		}
	}
	if p.cancel != nil {
		<-ctx.Done()
		return nil
	}
	return nil
}
func nativeDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/native.sqlite?_busy_timeout=5000&_journal_mode=WAL"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}
func TestNativeSingleServicePersistenceAndExecution(t *testing.T) {
	db := nativeDB(t)
	store, _ := data.New(db)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	provider := &nativeIntegrationProvider{received: make(chan Task, 1), submit: true}
	taskModule, err := New(Config{Listen: true, MaxConcurrentTasks: 1, PollInterval: 10 * time.Millisecond, HeartbeatInterval: 20 * time.Millisecond, LeaseDuration: 100 * time.Millisecond, RecoveryInterval: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"data": store, "task": taskModule, "orders": provider})
	}()
	select {
	case got := <-provider.received:
		if got.Module != "orders" || got.Type != "send" || got.Attempts != 1 || got.RetryCount != 0 || string(got.Payload) != `{"value":7}` {
			t.Fatalf("task=%+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("native task did not execute")
	}
	if err := taskModule.(*module).HealthCheck(context.Background()); err != nil {
		t.Fatalf("Task unhealthy after publisher/listener readiness: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	var completed int64
	for {
		if err := db.Model(&taskRecord{}).Where("status = ?", "completed").Count(&completed).Error; err != nil {
			t.Fatal(err)
		}
		if completed == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("completed=%d", completed)
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
func TestNativeTransactionalPublish(t *testing.T) {
	db := nativeDB(t)
	store, _ := data.New(db)
	provider := &nativeIntegrationProvider{received: make(chan Task, 1)}
	initModule, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": store, "task": initModule}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	store, _ = data.New(db)
	module, _ := New(Config{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"data": store, "task": module, "orders": provider}, core.RunOnlyStrategy)
	}()
	deadline := time.After(time.Second)
	for {
		provider.mu.Lock()
		p := provider.publisher
		provider.mu.Unlock()
		if p != nil {
			tx := db.Begin()
			id, err := p.PublishTx(context.Background(), tx, "tx", json.RawMessage(`null`), nil)
			if err != nil {
				t.Fatal(err)
			}
			if err = tx.Commit().Error; err != nil {
				t.Fatal(err)
			}
			if id == 0 {
				t.Fatal("task id is zero")
			}
			cancel()
			<-done
			return
		}
		select {
		case <-deadline:
			t.Fatal("publisher was not registered")
		case <-time.After(time.Millisecond):
		}
	}
}

type publisherOnlyProvider struct {
	publisher *TaskPublisher
	submitted chan struct{}
	executed  chan struct{}
}

func (p *publisherOnlyProvider) RegisterTasks(pub *TaskPublisher) { p.publisher = pub }
func (p *publisherOnlyProvider) ProcessTask(context.Context, Task) error {
	close(p.executed)
	return nil
}
func (p *publisherOnlyProvider) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	if _, err := p.publisher.Publish(ctx, "send", nil, nil); err != nil {
		return err
	}
	close(p.submitted)
	<-ctx.Done()
	return nil
}

func TestPublisherOnlyPersistsWithoutProcessing(t *testing.T) {
	db := nativeDB(t)
	initializer, _ := data.New(db)
	initTask, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": initializer, "task": initTask}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &publisherOnlyProvider{submitted: make(chan struct{}), executed: make(chan struct{})}
	module, _ := New(Config{Listen: false, PollInterval: 10 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"data": store, "task": module, "orders": provider}, core.RunOnlyStrategy)
	}()
	select {
	case <-provider.submitted:
	case <-time.After(time.Second):
		t.Fatal("publisher did not persist its task")
	}
	time.Sleep(50 * time.Millisecond)
	select {
	case <-provider.executed:
		t.Fatal("publisher-only service executed a task")
	default:
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var record taskRecord
	if err := db.Where("module = ?", "orders").First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.Status != taskPending {
		t.Fatalf("publisher-only task status=%s", record.Status)
	}
}

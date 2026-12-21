package task

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type setupProvider struct {
	mu        sync.Mutex
	publisher *TaskPublisher
	received  atomic.Int64
}

func (p *setupProvider) RegisterTasks(pub *TaskPublisher) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.publisher = pub
}
func (p *setupProvider) getPublisher() *TaskPublisher {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.publisher
}
func (p *setupProvider) ProcessTask(context.Context, Task) error { p.received.Add(1); return nil }
func TestSetupDiscovery(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/setup.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	one, two := &setupProvider{}, &setupProvider{}
	module, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	deps, err := runSetup(t, map[string]core.Module{"shared-store": store, "task-key": module, "orders": one, "billing": two})
	if err != nil {
		t.Fatal(err)
	}
	if len(deps) != 1 || deps[0] != "shared-store" {
		t.Fatalf("deps=%v", deps)
	}
	if one.getPublisher() == nil || two.getPublisher() == nil || one.getPublisher() == two.getPublisher() {
		t.Fatal("providers did not receive distinct publishers")
	}
}
func TestSetupValidation(t *testing.T) {
	module, _ := New(Config{})
	if _, err := runSetup(t, map[string]core.Module{"task": module}); err == nil {
		t.Fatal("missing Data accepted")
	}
	db, _ := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/dup.sqlite"), &gorm.Config{})
	store, _ := data.New(db)
	module, _ = New(Config{})
	if _, err := runSetup(t, map[string]core.Module{"d1": store, "d2": store, "task": module}); err == nil {
		t.Fatal("multiple Data registrations accepted")
	}
}
func TestSetupRejectsMultipleTaskInstances(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/tasks.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	one, two := &setupProvider{}, &setupProvider{}
	first, _ := New(Config{})
	second, _ := New(Config{})
	if _, err := runSetup(t, map[string]core.Module{"store": store, "task-one": first, "task-two": second, "owner": one}); err == nil {
		t.Fatal("distinct Task instances were accepted")
	}
	if one.getPublisher() != nil {
		t.Fatal("provider callback ran before duplicate validation")
	}
	if _, err := runSetup(t, map[string]core.Module{"store": store, "task-one": first, "task-two": first, "owner": two}); err == nil {
		t.Fatal("repeated Task instance was accepted")
	}
	if two.getPublisher() != nil {
		t.Fatal("provider callback ran before repeated-instance validation")
	}
}
func TestSetupRejectsClosedPool(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/closed.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &setupProvider{}
	module, _ := New(Config{})
	if _, err := runSetup(t, map[string]core.Module{"store": store, "task": module, "owner": provider}); err == nil {
		t.Fatal("closed pool was accepted")
	}
	if provider.getPublisher() != nil {
		t.Fatal("provider callback ran for unusable pool")
	}
}
func runSetup(t *testing.T, modules map[string]core.Module) ([]string, error) {
	t.Helper()
	var deps []string
	err := core.RunLattice(context.Background(), modules, func(ctx context.Context, m *core.ModuleManager) error {
		var taskModule Module
		for _, candidate := range m.GetModules() {
			if value, ok := candidate.(Module); ok {
				taskModule = value
				break
			}
		}
		if taskModule == nil {
			return errors.New("Task module missing")
		}
		v, err := taskModule.(core.SetupModule).Setup(ctx, m, "task")
		deps = v
		return err
	})
	return deps, err
}

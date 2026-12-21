package task

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type setupProvider struct {
	mu        sync.Mutex
	publisher *TaskPublisher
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
func (*setupProvider) ProcessTask(context.Context, Task) error { return nil }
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

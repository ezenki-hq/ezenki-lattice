package task

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/gorm"
)

// Module is the Task module's Lattice lifecycle contract.
type Module interface {
	core.SetupModule
	core.InitializeModule
	core.RunModule
}
type module struct {
	config      Config
	mu          sync.Mutex
	setup       bool
	run         bool
	healthReady bool
	db          *gorm.DB
	providers   map[string]TaskProvider
	publishers  map[string]*TaskPublisher
	native      *taskStore
	insert      insertTaskFunc
}

func New(config Config) (Module, error) {
	normalized, err := normalizeConfig(config)
	if err != nil {
		return nil, err
	}
	return &module{config: normalized}, nil
}

func (m *module) Setup(ctx context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.setup {
		return nil, fmt.Errorf("Task Setup was already called")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stores := manager.FindModules[data.Module]()
	if len(stores) != 1 {
		return nil, fmt.Errorf("task requires exactly one Data module (found %d)", len(stores))
	}
	var dataKey string
	var store data.Module
	for key, value := range stores {
		dataKey, store = key, value
	}
	providers := manager.FindModules[TaskProvider]()
	keys := make([]string, 0, len(providers))
	for key := range providers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	seen := make(map[string]string, len(keys))
	publishers := make(map[string]*TaskPublisher, len(keys))
	for _, key := range keys {
		queue := queueName(key)
		if prior, ok := seen[queue]; ok {
			return nil, fmt.Errorf("task queue collision for modules %q and %q", prior, key)
		}
		seen[queue] = key
		publishers[key] = newTaskPublisher()
	}
	taskCount := 0
	for _, other := range manager.GetModules() {
		if _, ok := other.(*module); ok {
			taskCount++
		}
	}
	if taskCount > 1 {
		return nil, fmt.Errorf("Task module instance is registered more than once")
	}
	if err := store.AddModels(map[string]any{"lattice.task.records": data.ModelRegistration{Model: taskRecord{}, DashboardExcluded: true}}); err != nil {
		return nil, fmt.Errorf("register task model: %w", err)
	}
	native, err := newTaskStore(store.GetDB(), m.config)
	if err != nil {
		return nil, err
	}
	m.db, m.providers, m.publishers, m.native = store.GetDB(), providers, publishers, native
	m.insert = native.insert
	for owner, publisher := range publishers {
		owner := owner
		publisher.txInsert = func(ctx context.Context, tx *gorm.DB, typ string, payload json.RawMessage, options TaskOptions) (int64, error) {
			return native.insertTx(ctx, tx, owner, typ, payload, options)
		}
	}

	m.setup = true
	for _, key := range keys {
		providers[key].RegisterTasks(publishers[key])
	}
	return []string{dataKey}, nil
}

var _ Module = (*module)(nil)

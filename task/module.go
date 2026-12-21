package task

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"sync"

	"database/sql"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivermigrate"
	"gorm.io/gorm"
)

// Module is the Task module's Lattice lifecycle contract.
type Module interface {
	core.SetupModule
	core.InitializeModule
	core.RunModule
}
type module struct {
	config     Config
	mu         sync.Mutex
	setup      bool
	run        bool
	db         *gorm.DB
	providers  map[string]TaskProvider
	publishers map[string]*TaskPublisher
	client     *river.Client[*sql.Tx]
	migrator   *rivermigrate.Migrator[*sql.Tx]
	insert     insertTaskFunc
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
		v := reflect.ValueOf(other)
		if v.Kind() == reflect.Pointer && v.Pointer() == reflect.ValueOf(m).Pointer() {
			taskCount++
		}
	}
	if taskCount > 1 {
		return nil, fmt.Errorf("Task module instance is registered more than once")
	}
	client, migrator, err := newRiverClient(store.GetDB(), providers, m.config)
	if err != nil {
		return nil, err
	}
	m.db, m.providers, m.publishers, m.client, m.migrator = store.GetDB(), providers, publishers, client, migrator
	m.insert = func(ctx context.Context, owner, typ string, payload json.RawMessage, options TaskOptions) (int64, error) {
		opts := &river.InsertOpts{Queue: queueName(owner), ScheduledAt: options.ScheduledAt, MaxAttempts: options.MaxAttempts, Priority: options.Priority}
		result, err := client.Insert(ctx, taskArgs{Module: owner, Type: typ, Payload: payload}, opts)
		if err != nil {
			return 0, err
		}
		return result.Job.ID, nil
	}
	m.setup = true
	for _, key := range keys {
		providers[key].RegisterTasks(publishers[key])
	}
	return []string{dataKey}, nil
}

var _ Module = (*module)(nil)

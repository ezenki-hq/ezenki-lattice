// Package data provides GORM model registration and discovery for Lattice.
package data

import (
	"context"
	"fmt"
	"reflect"
	"sync"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// Module exposes the configured database and registered model definitions.
type Module interface {
	core.Module
	AddModels(models map[string]any) error
	GetModel(key string) (*ModelDefinition, bool)
	GetModels() map[string]*ModelDefinition
	FindModelsByInterface(interfaceType reflect.Type) (map[string]*ModelDefinition, error)
	GetDB() *gorm.DB
}

type module struct {
	db      *gorm.DB
	parseMu sync.Mutex
	mu      sync.RWMutex
	models  map[string]*ModelDefinition
}

// New creates a Data module backed by a configured GORM database.
func New(db *gorm.DB) (Module, error) {
	if db == nil || db.Config == nil || db.Dialector == nil || db.Statement == nil {
		return nil, fmt.Errorf("data module requires a configured GORM database")
	}
	return &module{db: db, models: make(map[string]*ModelDefinition)}, nil
}

func (m *module) Run(_ context.Context, _ *core.ModuleManager, _ string) error { return nil }

// GetDB returns the configured GORM database instance.
func (m *module) GetDB() *gorm.DB { return m.db }

// AddModels registers all models atomically under their provided keys.
func (m *module) AddModels(models map[string]any) error {
	m.parseMu.Lock()
	defer m.parseMu.Unlock()
	prepared := make(map[string]*ModelDefinition, len(models))
	for key, model := range models {
		model, dashboardExcluded, err := unwrapModelRegistration(model)
		if err != nil {
			return fmt.Errorf("model %q: %w", key, err)
		}
		modelType, err := modelStructType(model)
		if err != nil {
			return fmt.Errorf("model %q: %w", key, err)
		}
		statement := &gorm.Statement{DB: m.db}
		if err := statement.Parse(reflect.New(modelType).Interface()); err != nil {
			return fmt.Errorf("model %q: parse GORM schema for %s: %w", key, modelType, err)
		}
		prepared[key] = &ModelDefinition{key: key, modelType: modelType, schema: statement.Schema, dashboardExcluded: dashboardExcluded}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	for key := range prepared {
		if _, exists := m.models[key]; exists {
			return fmt.Errorf("model key %q is already registered", key)
		}
	}
	for key, definition := range prepared {
		m.models[key] = definition
	}
	return nil
}

// GetModel returns the definition registered under key.
func (m *module) GetModel(key string) (*ModelDefinition, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	definition, ok := m.models[key]
	return definition, ok
}

// GetModels returns a copy of the model registry.
func (m *module) GetModels() map[string]*ModelDefinition {
	m.mu.RLock()
	defer m.mu.RUnlock()
	models := make(map[string]*ModelDefinition, len(m.models))
	for key, definition := range m.models {
		models[key] = definition
	}
	return models
}

// FindModelsByInterface returns definitions whose value or pointer type
// implements interfaceType.
func (m *module) FindModelsByInterface(interfaceType reflect.Type) (map[string]*ModelDefinition, error) {
	if interfaceType == nil || interfaceType.Kind() != reflect.Interface {
		return nil, fmt.Errorf("model discovery requires a non-nil interface type")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	matches := make(map[string]*ModelDefinition)
	for key, definition := range m.models {
		if reflect.PointerTo(definition.modelType).Implements(interfaceType) {
			matches[key] = definition
		}
	}
	return matches, nil
}

func modelStructType(model any) (reflect.Type, error) {
	if model == nil {
		return nil, fmt.Errorf("model definition is nil")
	}
	typeOf := reflect.TypeOf(model)
	if typeOf.Kind() == reflect.Pointer {
		if reflect.ValueOf(model).IsNil() {
			return nil, fmt.Errorf("model definition is a nil pointer")
		}
		typeOf = typeOf.Elem()
	}
	if typeOf.Kind() != reflect.Struct {
		return nil, fmt.Errorf("model definition must be a struct or pointer to struct, got %s", typeOf)
	}
	return typeOf, nil
}

// ModelDefinition describes a registered Go model and its GORM schema.
type ModelDefinition struct {
	key               string
	modelType         reflect.Type
	schema            *schema.Schema
	dashboardExcluded bool
}

// Key returns the model's registry key.
func (m *ModelDefinition) Key() string { return m.key }

// Type returns the model's underlying Go struct type.
func (m *ModelDefinition) Type() reflect.Type { return m.modelType }

// Schema returns GORM's parsed schema. Treat the shared schema as read-only.
func (m *ModelDefinition) Schema() *schema.Schema { return m.schema }

// DashboardExcluded reports whether this registration is unavailable to the
// optional data dashboard. The model remains registered and usable by Data.
func (m *ModelDefinition) DashboardExcluded() bool { return m.dashboardExcluded }

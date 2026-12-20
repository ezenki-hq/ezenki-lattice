// Package core runs Lattice modules and provides a read-only module registry.
package core

import (
	"context"
	"maps"
)

// Module is a component of a Lattice application. Lattice passes the module's
// registration key to Run so modules can identify their registered name.
type Module = any

// SetupModule is an optional lifecycle interface for configuring a module
// before any registered module enters Run. Lattice passes the module's
// registration key to Setup.
type SetupModule interface {
	Setup(ctx context.Context, manager *ModuleManager, key string) ([]string, error)
}

// InitializeModule optionally provisions persistent state after setup.
type InitializeModule interface {
	Initialize(ctx context.Context, manager *ModuleManager, key string) error
}

// RunModule optionally performs normal long-running module operations.
type RunModule interface {
	Run(ctx context.Context, manager *ModuleManager, key string) error
}

// ModuleManager provides concurrent access to the application's registrations.
type ModuleManager struct {
	modules map[string]Module
	cancel  context.CancelFunc
}

// GetModule returns the original module registered under key and whether it exists.
func (m *ModuleManager) GetModule(key string) (Module, bool) {
	module, ok := m.modules[key]
	return module, ok
}

// GetModules returns a shallow copy of the registry.
func (m *ModuleManager) GetModules() map[string]Module {
	modules := make(map[string]Module, len(m.modules))
	maps.Copy(modules, m.modules)
	return modules
}

// FindModules returns the registered modules that satisfy a type assertion to T.
// The result preserves their registration keys and original instances.
func (m *ModuleManager) FindModules[T any]() map[string]T {
	matches := make(map[string]T)
	for key, module := range m.modules {
		if match, ok := module.(T); ok {
			matches[key] = match
		}
	}
	return matches
}

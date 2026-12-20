package core

import (
	"context"
	"fmt"
	"maps"
	"reflect"
)

// RunLattice validates registrations and invokes the selected lifecycle strategy.
// With no strategy it uses StandardStrategy.
func RunLattice(ctx context.Context, modules map[string]Module, strategies ...RunStrategy) error {
	if len(strategies) > 1 {
		return errMultipleStrategies
	}
	strategy := StandardStrategy
	if len(strategies) == 1 {
		if strategies[0] == nil {
			return fmt.Errorf("RunLattice strategy is nil")
		}
		strategy = strategies[0]
	}
	for key, module := range modules {
		if isNilModule(module) {
			return fmt.Errorf("module %q is nil", key)
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ctx = context.WithValue(ctx, runCancelKey{}, cancel)
	manager := &ModuleManager{modules: maps.Clone(modules)}
	return strategy(ctx, manager)
}

func isNilModule(module Module) bool {
	if module == nil {
		return true
	}
	value := reflect.ValueOf(module)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

type runCancelKey struct{}

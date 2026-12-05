package core

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"sync"
)

// RunLattice runs each registered module concurrently with a shared context.
// It waits for cancellation or a module failure, then waits for all modules to exit.
// If a module initiates shutdown, the returned error wraps that module's failure.
func RunLattice(ctx context.Context, modules map[string]Module) error {
	for key, module := range modules {
		if isNilModule(module) {
			return fmt.Errorf("module %q is nil", key)
		}
	}

	manager := &ModuleManager{modules: maps.Clone(modules)}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var workers sync.WaitGroup
	var firstFailure sync.Once
	var failedKey string
	var failure error
	for key, module := range manager.modules {
		workers.Go(func() {
			err := module.Run(ctx, manager)
			if err == nil {
				return
			}
			firstFailure.Do(func() {
				if ctx.Err() == nil {
					failedKey, failure = key, err
					cancel()
				}
			})
		})
	}

	<-ctx.Done()
	workers.Wait()
	if failure != nil {
		return fmt.Errorf("module %q: %w", failedKey, failure)
	}
	return nil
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

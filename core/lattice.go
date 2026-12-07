package core

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"sync"
)

// RunLattice runs optional module setup sequentially before running all
// registered modules concurrently with a shared context. Setup order is
// unspecified. It waits for cancellation or a module failure, then waits for
// all running modules to exit. A setup or run failure is wrapped with its key.
func RunLattice(ctx context.Context, modules map[string]Module) error {
	for key, module := range modules {
		if isNilModule(module) {
			return fmt.Errorf("module %q is nil", key)
		}
	}

	manager := &ModuleManager{modules: maps.Clone(modules)}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	hasSetup := false
	for key, module := range manager.modules {
		setup, ok := module.(SetupModule)
		if !ok {
			continue
		}
		hasSetup = true
		if ctx.Err() != nil {
			return nil
		}
		if err := setup.Setup(ctx, manager, key); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("module %q setup: %w", key, err)
		}
		if ctx.Err() != nil {
			return nil
		}
	}
	if hasSetup && ctx.Err() != nil {
		return nil
	}

	var workers sync.WaitGroup
	var firstFailure sync.Once
	var failedKey string
	var failure error
	for key, module := range manager.modules {
		workers.Go(func() {
			err := module.Run(ctx, manager, key)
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

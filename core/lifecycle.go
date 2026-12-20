package core

import (
	"context"
	"fmt"
	"sync"
)

func setupModules(ctx context.Context, manager *ModuleManager) (map[string][]string, error) {
	dependencies := make(map[string][]string, len(manager.modules))
	for key, module := range manager.modules {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dependencies[key] = nil
		if setup, ok := module.(SetupModule); ok {
			required, err := setup.Setup(ctx, manager, key)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, fmt.Errorf("module %q setup: %w", key, err)
			}
			dependencies[key] = append([]string(nil), required...)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return dependencies, nil
}

func initializeModules(ctx context.Context, manager *ModuleManager, layers [][]string) error {
	for _, layer := range layers {
		if err := ctx.Err(); err != nil {
			return err
		}
		layerCtx, cancel := context.WithCancel(ctx)
		var wg sync.WaitGroup
		var once sync.Once
		var failure error
		for _, key := range layer {
			module := manager.modules[key]
			initializer, ok := module.(InitializeModule)
			if !ok {
				continue
			}
			wg.Go(func() {
				if err := initializer.Initialize(layerCtx, manager, key); err != nil {
					once.Do(func() { failure = fmt.Errorf("module %q initialize: %w", key, err); cancel() })
				}
			})
		}
		wg.Wait()
		cancel()
		if failure != nil {
			return failure
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return nil
}

func runModules(ctx context.Context, manager *ModuleManager) error {
	runCtx := ctx
	cancel, ok := ctx.Value(runCancelKey{}).(context.CancelFunc)
	if !ok {
		runCtx, cancel = context.WithCancel(ctx)
		defer cancel()
	}
	var wg sync.WaitGroup
	var once sync.Once
	var failure error
	for key, module := range manager.modules {
		runner, ok := module.(RunModule)
		if !ok {
			continue
		}
		wg.Go(func() {
			if err := runner.Run(runCtx, manager, key); err != nil {
				once.Do(func() {
					if ctx.Err() == nil {
						failure = fmt.Errorf("module %q run: %w", key, err)
						cancel()
					}
				})
			}
		})
	}
	<-runCtx.Done()
	wg.Wait()
	return failure
}

func dependenciesAndSetup(ctx context.Context, manager *ModuleManager) ([][]string, error) {
	dependencies, err := setupModules(ctx, manager)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return ResolveDependencies(dependencies)
}

package core

import (
	"context"
	"errors"
	"fmt"
)

// RunStrategy controls the lifecycle stages executed by RunLattice.
type RunStrategy func(context.Context, *ModuleManager) error

// StandardStrategy performs setup, dependency validation, initialization and run.
func StandardStrategy(ctx context.Context, manager *ModuleManager) error {
	layers, err := dependenciesAndSetup(ctx, manager)
	if err != nil {
		return normalShutdown(ctx, err)
	}
	if err := initializeModules(ctx, manager, layers); err != nil {
		return normalShutdown(ctx, err)
	}
	return runModules(ctx, manager)
}

// InitializeOnlyStrategy sets up and initializes modules, then returns.
func InitializeOnlyStrategy(ctx context.Context, manager *ModuleManager) error {
	layers, err := dependenciesAndSetup(ctx, manager)
	if err != nil {
		return err
	}
	return initializeModules(ctx, manager, layers)
}

// RunOnlyStrategy sets up and validates dependencies, then runs modules.
func RunOnlyStrategy(ctx context.Context, manager *ModuleManager) error {
	if _, err := dependenciesAndSetup(ctx, manager); err != nil {
		return normalShutdown(ctx, err)
	}
	return runModules(ctx, manager)
}

func normalShutdown(ctx context.Context, err error) error {
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return nil
	}
	return err
}

var errMultipleStrategies = fmt.Errorf("RunLattice accepts at most one strategy")

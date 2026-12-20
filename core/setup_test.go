package core

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

type setupFunc func(context.Context, *ModuleManager) error

func (setup setupFunc) Setup(ctx context.Context, manager *ModuleManager, _ string) ([]string, error) {
	return nil, setup(ctx, manager)
}

type keyedModule struct {
	keys chan string
}

func (m *keyedModule) Setup(_ context.Context, manager *ModuleManager, key string) ([]string, error) {
	if registered, ok := manager.GetModule(key); !ok || registered != m {
		return nil, errors.New("setup key did not resolve to module")
	}
	m.keys <- "setup:" + key
	return nil, nil
}

func (m *keyedModule) Run(ctx context.Context, manager *ModuleManager, key string) error {
	if registered, ok := manager.GetModule(key); !ok || registered != m {
		return errors.New("run key did not resolve to module")
	}
	m.keys <- "run:" + key
	<-ctx.Done()
	return nil
}

func TestRunLatticePassesRegistrationKeys(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	module := &keyedModule{keys: make(chan string, 4)}
	done := make(chan error, 1)
	go func() {
		done <- RunLattice(ctx, map[string]Module{"": module, "alias": module})
	}()
	seen := map[string]int{}
	for range 4 {
		seen[<-module.keys]++
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, callback := range []string{"setup:", "setup:alias", "run:", "run:alias"} {
		if seen[callback] != 1 {
			t.Errorf("callback %q ran %d times, want 1", callback, seen[callback])
		}
	}
}

func TestRunLatticeSetupBarrier(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancel(t.Context())
		defer cancel()
		gate := make(chan struct{})
		setupEntered := make(chan string, 2)
		var completed atomic.Int32
		var runEntered atomic.Int32
		var setupManager *ModuleManager
		var setupContext context.Context
		setup := func(ctx context.Context, manager *ModuleManager) error {
			for _, key := range []string{"first", "second", "run-only"} {
				if _, ok := manager.GetModule(key); !ok {
					t.Errorf("Setup could not discover module %q", key)
				}
			}
			if setupManager == nil {
				setupManager, setupContext = manager, ctx
			} else if manager != setupManager || ctx != setupContext {
				t.Error("Setup callbacks did not share manager and context")
			}
			setupEntered <- "setup"
			<-gate
			completed.Add(1)
			return nil
		}
		run := moduleFunc(func(ctx context.Context, manager *ModuleManager) error {
			if manager != setupManager || ctx != setupContext {
				t.Error("Run did not share manager and context with Setup")
			}
			if completed.Load() != 2 {
				t.Error("Run started before all Setup callbacks completed")
			}
			runEntered.Add(1)
			<-ctx.Done()
			return nil
		})
		pair := func() *modulePair {
			return &modulePair{setup: setup, run: func(ctx context.Context, manager *ModuleManager) error {
				return run.Run(ctx, manager, "run-only")
			}}
		}
		result := startLattice(parent, map[string]Module{
			"first":    pair(),
			"second":   pair(),
			"run-only": run,
		})
		synctest.Wait()
		if len(setupEntered) != 1 || runEntered.Load() != 0 {
			t.Fatalf("during setup: setup entered=%d, run entered=%d", len(setupEntered), runEntered.Load())
		}
		close(gate)
		synctest.Wait()
		if runEntered.Load() != 3 {
			t.Fatalf("Run callbacks entered %d times, want 3", runEntered.Load())
		}
		cancel()
		if err := <-result; err != nil {
			t.Fatalf("RunLattice() = %v after cancellation, want nil", err)
		}
	})
}

type modulePair struct {
	setup setupFunc
	run   moduleFunc
}

func (m *modulePair) Run(ctx context.Context, manager *ModuleManager, _ string) error {
	return m.run.Run(ctx, manager, "")
}

func (m *modulePair) Setup(ctx context.Context, manager *ModuleManager, _ string) ([]string, error) {
	return nil, m.setup(ctx, manager)
}

func TestRunLatticeSetupFailure(t *testing.T) {
	for _, sentinel := range []error{errors.New("setup failed"), context.Canceled} {
		t.Run(sentinel.Error(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				parent, cancel := context.WithCancel(t.Context())
				defer cancel()
				var runs atomic.Int32
				var setupContext context.Context
				bad := &setupModule{setup: func(ctx context.Context, _ *ModuleManager) error { setupContext = ctx; return sentinel }}
				good := &setupModule{setup: func(context.Context, *ModuleManager) error { return nil }}
				run := moduleFunc(func(context.Context, *ModuleManager) error {
					runs.Add(1)
					cancel()
					return nil
				})
				err := RunLattice(parent, map[string]Module{"broken": bad, "good": good, "run": run})
				if !errors.Is(err, sentinel) || !strings.Contains(err.Error(), `"broken"`) || !strings.Contains(err.Error(), "setup") {
					t.Fatalf("RunLattice() = %v, want setup error identifying broken module", err)
				}
				if runs.Load() != 0 {
					t.Fatalf("Run entered %d times after setup failure", runs.Load())
				}
				if setupContext == nil || setupContext.Err() != context.Canceled {
					t.Fatal("setup context was not cancelled on return")
				}
			})
		})
	}
}

type setupModule struct{ setup setupFunc }

func (m *setupModule) Run(_ context.Context, _ *ModuleManager, _ string) error { return nil }
func (m *setupModule) Setup(ctx context.Context, manager *ModuleManager, _ string) ([]string, error) {
	return nil, m.setup(ctx, manager)
}

func TestRunLatticeSetupCancellation(t *testing.T) {
	for _, setupErr := range []error{nil, errors.New("late setup error")} {
		t.Run(errorName(setupErr), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				parent, cancel := context.WithCancel(t.Context())
				defer cancel()
				entered := make(chan struct{})
				release := make(chan struct{})
				var runs atomic.Int32
				var setupCalls atomic.Int32
				first := &setupModule{setup: func(context.Context, *ModuleManager) error {
					setupCalls.Add(1)
					close(entered)
					<-release
					return setupErr
				}}
				result := startLattice(parent, map[string]Module{
					"first":  first,
					"second": first,
					"run": moduleFunc(func(context.Context, *ModuleManager) error {
						runs.Add(1)
						cancel()
						return nil
					}),
				})
				<-entered
				cancel()
				assertLatticeRunning(t, result)
				close(release)
				if err := <-result; err != nil {
					t.Fatalf("RunLattice() = %v after cancellation during Setup, want nil", err)
				}
				if runs.Load() != 0 {
					t.Fatalf("Run entered %d times after cancellation", runs.Load())
				}
				if setupCalls.Load() != 1 {
					t.Fatalf("Setup entered %d times after cancellation", setupCalls.Load())
				}
			})
		})
	}
}

func errorName(err error) string {
	if err == nil {
		return "nil"
	}
	return err.Error()
}

func TestRunLatticeSetupValidatesFirst(t *testing.T) {
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	var setups, runs atomic.Int32
	valid := &setupModule{setup: func(context.Context, *ModuleManager) error { setups.Add(1); return nil }}
	err := RunLattice(parent, map[string]Module{
		"valid":   valid,
		"invalid": (*setupModule)(nil),
		"run":     moduleFunc(func(context.Context, *ModuleManager) error { runs.Add(1); return nil }),
	})
	if err == nil || !strings.Contains(err.Error(), `"invalid"`) {
		t.Fatalf("RunLattice() = %v, want nil-module error", err)
	}
	if setups.Load() != 0 || runs.Load() != 0 {
		t.Fatalf("validation entered setup=%d or run=%d", setups.Load(), runs.Load())
	}
}

func TestRunLatticePreCanceledSetupSkipsRun(t *testing.T) {
	parent, cancel := context.WithCancel(t.Context())
	cancel()
	var setups, runs atomic.Int32
	setup := &setupModule{setup: func(context.Context, *ModuleManager) error { setups.Add(1); return nil }}
	err := RunLattice(parent, map[string]Module{
		"setup": setup,
		"run":   moduleFunc(func(context.Context, *ModuleManager) error { runs.Add(1); return nil }),
	})
	if err != nil {
		t.Fatalf("RunLattice() = %v, want nil", err)
	}
	if setups.Load() != 0 || runs.Load() != 0 {
		t.Fatalf("pre-cancelled callbacks: setup=%d, run=%d", setups.Load(), runs.Load())
	}
}

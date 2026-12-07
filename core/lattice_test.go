package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func startLattice(ctx context.Context, modules map[string]Module) <-chan error {
	result := make(chan error, 1)
	go func() { result <- RunLattice(ctx, modules) }()
	return result
}

func assertLatticeRunning(t *testing.T, result <-chan error) {
	t.Helper()
	synctest.Wait()
	select {
	case err := <-result:
		t.Fatalf("RunLattice finished early with %v", err)
	default:
	}
}

func TestRunLatticeConcurrentExecutionAndRegistry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type contextKey struct{}
		parent, cancel := context.WithCancel(context.WithValue(t.Context(), contextKey{}, "parent value"))
		defer cancel()

		type invocation struct {
			ctx     context.Context
			manager *ModuleManager
		}
		started := make(chan invocation, 2)
		run := func(ctx context.Context, manager *ModuleManager) error {
			started <- invocation{ctx, manager}
			<-ctx.Done()
			return nil
		}
		first, second := moduleFunc(run), moduleFunc(run)
		modules := map[string]Module{"": &first, "second": &second}
		result := startLattice(parent, modules)
		synctest.Wait()
		if len(started) != 2 {
			t.Fatalf("%d modules started while both should be running", len(started))
		}
		a, b := <-started, <-started
		if a.manager != b.manager || a.manager == nil || a.ctx != b.ctx {
			t.Fatal("modules did not receive the same context and manager")
		}
		if a.ctx == parent || a.ctx.Value(contextKey{}) != "parent value" {
			t.Fatal("modules did not receive a context derived from the parent")
		}

		delete(modules, "")
		modules["second"] = &first
		modules["added"] = &second
		snapshot := a.manager.GetModules()
		if len(snapshot) != 2 || snapshot[""] != &first || snapshot["second"] != &second {
			t.Errorf("registry changed when caller edited its map: %v", snapshot)
		}
		cancel()
		if err := <-result; err != nil {
			t.Fatalf("RunLattice() = %v after cancellation, want nil", err)
		}
	})
}

func TestRunLatticeCancellationWaitsForModules(t *testing.T) {
	for _, tc := range []struct {
		name       string
		contextErr error
		cleanupErr error
	}{
		{name: "wrapped cancellation", contextErr: context.Canceled},
		{name: "independent cleanup error", contextErr: context.Canceled, cleanupErr: errors.New("cleanup failed")},
		{name: "deadline", contextErr: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var parent context.Context
				var cancel context.CancelFunc
				if tc.contextErr == context.DeadlineExceeded {
					parent, cancel = context.WithTimeout(t.Context(), time.Second)
				} else {
					parent, cancel = context.WithCancel(t.Context())
				}
				defer cancel()
				cancelled := make(chan error, 1)
				cleanup := make(chan struct{})
				release := sync.OnceFunc(func() { close(cleanup) })
				defer release()

				worker := moduleFunc(func(ctx context.Context, _ *ModuleManager) error {
					<-ctx.Done()
					cancelled <- ctx.Err()
					<-cleanup
					if tc.cleanupErr != nil {
						return tc.cleanupErr
					}
					return fmt.Errorf("worker stopped: %w", ctx.Err())
				})
				result := startLattice(parent, map[string]Module{"worker": worker})
				assertLatticeRunning(t, result)
				if tc.contextErr == context.Canceled {
					cancel()
				}
				if got := <-cancelled; got != tc.contextErr {
					t.Errorf("module context error = %v, want %v", got, tc.contextErr)
				}
				assertLatticeRunning(t, result)
				release()
				if err := <-result; err != nil {
					t.Fatalf("RunLattice() = %v after parent cancellation, want nil", err)
				}
			})
		})
	}
}

func TestRunLatticeFirstFailure(t *testing.T) {
	for _, failure := range []error{errors.New("worker failed"), context.Canceled} {
		t.Run(failure.Error(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				parent, cancel := context.WithCancel(t.Context())
				defer cancel()
				fail := make(chan struct{})
				trigger := sync.OnceFunc(func() { close(fail) })
				defer trigger()
				ready := make(chan struct{})
				cancelled := make(chan error, 1)
				cleanup := make(chan struct{})
				release := sync.OnceFunc(func() { close(cleanup) })
				defer release()
				lateFailure := errors.New("peer cleanup failed")

				result := startLattice(parent, map[string]Module{
					"first": moduleFunc(func(context.Context, *ModuleManager) error {
						<-fail
						return failure
					}),
					"peer": moduleFunc(func(ctx context.Context, _ *ModuleManager) error {
						close(ready)
						<-ctx.Done()
						cancelled <- ctx.Err()
						<-cleanup
						return lateFailure
					}),
				})
				<-ready
				trigger()
				if got := <-cancelled; got != context.Canceled {
					t.Errorf("peer context error = %v, want context.Canceled", got)
				}
				assertLatticeRunning(t, result)
				release()
				err := <-result
				if !errors.Is(err, failure) || errors.Is(err, lateFailure) || !strings.Contains(err.Error(), `"first"`) {
					t.Fatalf("RunLattice() = %v, want the first error %q under its registration key", err, failure)
				}
			})
		})
	}
}

func TestRunLatticeNormalReturnsKeepRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancel(t.Context())
		defer cancel()
		firstDone := make(chan struct{})
		secondDone := make(chan struct{})
		finish := make(chan struct{})
		release := sync.OnceFunc(func() { close(finish) })
		defer release()
		result := startLattice(parent, map[string]Module{
			"first": moduleFunc(func(context.Context, *ModuleManager) error {
				defer close(firstDone)
				return nil
			}),
			"second": moduleFunc(func(ctx context.Context, _ *ModuleManager) error {
				defer close(secondDone)
				select {
				case <-finish:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}),
		})
		<-firstDone
		assertLatticeRunning(t, result)
		select {
		case <-secondDone:
			t.Fatal("the first normal return cancelled the second module")
		default:
		}
		release()
		<-secondDone
		assertLatticeRunning(t, result)
		cancel()
		if err := <-result; err != nil {
			t.Fatalf("RunLattice() = %v after cancellation, want nil", err)
		}
	})
}

type mapModule map[string]string
type sliceModule []string
type channelModule chan string

func (mapModule) Run(_ context.Context, _ *ModuleManager, _ string) error     { return nil }
func (sliceModule) Run(_ context.Context, _ *ModuleManager, _ string) error   { return nil }
func (channelModule) Run(_ context.Context, _ *ModuleManager, _ string) error { return nil }

func TestRunLatticeRejectsNilModules(t *testing.T) {
	for _, tc := range []struct {
		name   string
		module Module
	}{
		{name: "nil interface"},
		{name: "nil pointer", module: (*namedModule)(nil)},
		{name: "nil function", module: moduleFunc(nil)},
		{name: "nil map", module: mapModule(nil)},
		{name: "nil slice", module: sliceModule(nil)},
		{name: "nil channel", module: channelModule(nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				parent, cancel := context.WithCancel(t.Context())
				defer cancel()
				launched := make(chan struct{}, 1)
				valid := moduleFunc(func(context.Context, *ModuleManager) error {
					launched <- struct{}{}
					cancel()
					return nil
				})
				err := RunLattice(parent, map[string]Module{"valid": valid, "invalid": tc.module})
				if err == nil || !strings.Contains(err.Error(), `"invalid"`) {
					t.Errorf("RunLattice() = %v, want an error identifying the invalid registration", err)
				}
				synctest.Wait()
				if len(launched) != 0 {
					t.Error("a valid module started despite an invalid registration")
				}
			})
		})
	}
	t.Run("non-nil non-comparable module", func(t *testing.T) {
		parent, cancel := context.WithCancel(t.Context())
		cancel()
		if err := RunLattice(parent, map[string]Module{"slice": sliceModule{}}); err != nil {
			t.Fatalf("RunLattice() = %v for a non-nil slice module, want nil", err)
		}
	})
}

func TestRunLatticeEmptyRegistry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		modules map[string]Module
	}{
		{name: "allocated map", modules: map[string]Module{}},
		{name: "nil map"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				parent, cancel := context.WithCancel(t.Context())
				defer cancel()
				result := startLattice(parent, tc.modules)
				assertLatticeRunning(t, result)
				cancel()
				if err := <-result; err != nil {
					t.Fatalf("RunLattice() = %v for empty registry, want nil", err)
				}
			})
		})
	}
}

func TestRunLatticeWithAlreadyCanceledParent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancel(t.Context())
		cancel()
		started := make(chan error, 1)
		cleanup := make(chan struct{})
		release := sync.OnceFunc(func() { close(cleanup) })
		defer release()
		worker := moduleFunc(func(ctx context.Context, _ *ModuleManager) error {
			started <- ctx.Err()
			<-cleanup
			return errors.New("cleanup failed")
		})
		result := startLattice(parent, map[string]Module{"worker": worker})
		assertLatticeRunning(t, result)
		if len(started) != 1 || <-started != context.Canceled {
			t.Fatal("module did not receive the already-cancelled context")
		}
		release()
		if err := <-result; err != nil {
			t.Fatalf("RunLattice() = %v with pre-cancelled context, want nil", err)
		}
	})
}

package core

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

type dependencyModule struct {
	deps        []string
	initialized chan string
	release     <-chan struct{}
	runs        *atomic.Int32
	initErr     error
}

func (m *dependencyModule) Setup(context.Context, *ModuleManager, string) ([]string, error) {
	return m.deps, nil
}
func (m *dependencyModule) Initialize(ctx context.Context, _ *ModuleManager, key string) error {
	if m.initialized != nil {
		m.initialized <- key
	}
	if m.release != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.release:
		}
	}
	return m.initErr
}
func (m *dependencyModule) Run(context.Context, *ModuleManager, string) error {
	m.runs.Add(1)
	return nil
}

func TestInitializeLayersConcurrentAndOrdered(t *testing.T) {
	entered := make(chan string, 3)
	release := make(chan struct{})
	var runs atomic.Int32
	modules := map[string]Module{"a": &dependencyModule{initialized: entered, release: release, runs: &runs}, "b": &dependencyModule{initialized: entered, release: release, runs: &runs}, "c": &dependencyModule{deps: []string{"a", "b"}, initialized: entered, runs: &runs}}
	done := make(chan error, 1)
	go func() { done <- RunLattice(t.Context(), modules, InitializeOnlyStrategy) }()
	<-entered
	<-entered
	select {
	case key := <-entered:
		t.Fatalf("later layer %q started before first layer completed", key)
	default:
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if key := <-entered; key != "c" {
		t.Fatalf("next initialized module=%q, want c", key)
	}
	if runs.Load() != 0 {
		t.Fatalf("Run entered %d times in initialization-only mode", runs.Load())
	}
}

type cancelingInitializer struct {
	cancel   context.CancelFunc
	finished chan struct{}
}

func (m cancelingInitializer) Setup(context.Context, *ModuleManager, string) ([]string, error) {
	return nil, nil
}
func (m cancelingInitializer) Initialize(context.Context, *ModuleManager, string) error {
	m.cancel()
	return context.Canceled
}

type waitingInitializer struct{ finished chan struct{} }

func (m waitingInitializer) Setup(context.Context, *ModuleManager, string) ([]string, error) {
	return nil, nil
}
func (m waitingInitializer) Initialize(ctx context.Context, _ *ModuleManager, _ string) error {
	<-ctx.Done()
	close(m.finished)
	return ctx.Err()
}

func TestInitializeCancellationJoinsLayerAndReturnsError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	err := RunLattice(ctx, map[string]Module{"cancel": cancelingInitializer{cancel: cancel}, "peer": waitingInitializer{finished: finished}}, InitializeOnlyStrategy)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v, want context.Canceled", err)
	}
	select {
	case <-finished:
	default:
		t.Fatal("initialization returned before its peer exited")
	}
}

type noInitSetup struct{ deps []string }

func (m noInitSetup) Setup(context.Context, *ModuleManager, string) ([]string, error) {
	return m.deps, nil
}

type orderInitializer struct{ got chan string }

func (m orderInitializer) Setup(context.Context, *ModuleManager, string) ([]string, error) {
	return nil, nil
}
func (m orderInitializer) Initialize(_ context.Context, _ *ModuleManager, key string) error {
	m.got <- key
	return nil
}

type initializeAfter struct {
	deps []string
	got  chan string
}

func (m initializeAfter) Setup(context.Context, *ModuleManager, string) ([]string, error) {
	return m.deps, nil
}
func (m initializeAfter) Initialize(_ context.Context, _ *ModuleManager, key string) error {
	m.got <- key
	return nil
}

func TestNonInitializerPreservesTransitiveLayerOrder(t *testing.T) {
	got := make(chan string, 2)
	err := RunLattice(t.Context(), map[string]Module{
		"a": orderInitializer{got: got},
		"b": noInitSetup{deps: []string{"a"}},
		"c": initializeAfter{deps: []string{"b"}, got: got},
	}, InitializeOnlyStrategy)
	if err != nil {
		t.Fatal(err)
	}
	if first, second := <-got, <-got; first != "a" || second != "c" {
		t.Fatalf("initialization order %q then %q", first, second)
	}
}

func TestLifecycleFailureHasStageAndKey(t *testing.T) {
	want := errors.New("broken")
	for _, tc := range []struct {
		name     string
		module   Module
		strategy RunStrategy
		stage    string
	}{{"setup", setupErrorModule{want}, InitializeOnlyStrategy, "setup"}, {"initialize", &dependencyModule{initErr: want}, InitializeOnlyStrategy, "initialize"}, {"run", runErrorModule{want}, RunOnlyStrategy, "run"}} {
		t.Run(tc.name, func(t *testing.T) {
			err := RunLattice(t.Context(), map[string]Module{"broken-key": tc.module}, tc.strategy)
			if !errors.Is(err, want) || !strings.Contains(err.Error(), `"broken-key"`) || !strings.Contains(err.Error(), tc.stage) {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

type runErrorModule struct{ err error }

func (m runErrorModule) Run(context.Context, *ModuleManager, string) error { return m.err }

type setupErrorModule struct{ err error }

func (m setupErrorModule) Setup(context.Context, *ModuleManager, string) ([]string, error) {
	return nil, m.err
}

func TestAllStrategiesValidateDependencies(t *testing.T) {
	for _, strategy := range []RunStrategy{StandardStrategy, InitializeOnlyStrategy, RunOnlyStrategy} {
		for name, modules := range map[string]map[string]Module{
			"missing": {"a": &dependencyModule{deps: []string{"missing"}}},
			"self":    {"a": &dependencyModule{deps: []string{"a"}}},
			"cycle":   {"a": &dependencyModule{deps: []string{"b"}}, "b": &dependencyModule{deps: []string{"a"}}},
		} {
			err := RunLattice(t.Context(), modules, strategy)
			if err == nil || !strings.Contains(err.Error(), map[string]string{"missing": "missing", "self": "a", "cycle": "cycle"}[name]) {
				t.Fatalf("strategy %p case %s dependency error=%v", strategy, name, err)
			}
		}
	}
}

type setupCounter struct {
	count *atomic.Int32
	deps  []string
}

func (m setupCounter) Setup(context.Context, *ModuleManager, string) ([]string, error) {
	m.count.Add(1)
	return m.deps, nil
}

func TestAllSetupCompletesBeforeDependencyResolution(t *testing.T) {
	var calls atomic.Int32
	err := RunLattice(t.Context(), map[string]Module{
		"broken": setupCounter{count: &calls, deps: []string{"missing"}},
		"other":  setupCounter{count: &calls},
	}, InitializeOnlyStrategy)
	if err == nil || calls.Load() != 2 {
		t.Fatalf("error=%v setup calls=%d", err, calls.Load())
	}
}

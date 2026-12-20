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

func TestLifecycleFailureHasStageAndKey(t *testing.T) {
	want := errors.New("broken")
	for _, tc := range []struct {
		name     string
		module   Module
		strategy RunStrategy
		stage    string
	}{{"setup", setupErrorModule{want}, InitializeOnlyStrategy, "setup"}, {"initialize", &dependencyModule{initErr: want}, InitializeOnlyStrategy, "initialize"}} {
		t.Run(tc.name, func(t *testing.T) {
			err := RunLattice(t.Context(), map[string]Module{"broken-key": tc.module}, tc.strategy)
			if !errors.Is(err, want) || !strings.Contains(err.Error(), `"broken-key"`) || !strings.Contains(err.Error(), tc.stage) {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

type setupErrorModule struct{ err error }

func (m setupErrorModule) Setup(context.Context, *ModuleManager, string) ([]string, error) {
	return nil, m.err
}

func TestAllStrategiesValidateDependencies(t *testing.T) {
	for _, strategy := range []RunStrategy{StandardStrategy, InitializeOnlyStrategy, RunOnlyStrategy} {
		err := RunLattice(t.Context(), map[string]Module{"a": &dependencyModule{deps: []string{"missing"}}}, strategy)
		if err == nil || !strings.Contains(err.Error(), "missing") {
			t.Fatalf("strategy %p dependency error=%v", strategy, err)
		}
	}
}

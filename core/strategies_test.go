package core

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type lifecycleFixture struct{ trace chan string }

func (m *lifecycleFixture) Setup(_ context.Context, _ *ModuleManager, key string) ([]string, error) {
	m.trace <- "setup:" + key
	return nil, nil
}

func TestCustomStrategyReceivesSharedManagerAndPreservesError(t *testing.T) {
	want := errors.New("custom stop")
	var calls int
	var first *ModuleManager
	strategy := func(_ context.Context, manager *ModuleManager) error {
		calls++
		if first == nil {
			first = manager
		} else if manager != first {
			t.Fatal("manager identity changed")
		}
		if len(manager.GetModules()) != 2 {
			t.Fatalf("registry incomplete: %v", manager.GetModules())
		}
		return want
	}
	err := RunLattice(context.Background(), map[string]Module{"setup": &setupOnly{}, "metadata": struct{}{}}, strategy)
	if !errors.Is(err, want) || calls != 1 {
		t.Fatalf("error=%v calls=%d", err, calls)
	}
}

func TestRunLatticeStrategyValidation(t *testing.T) {
	var calls int
	strategy := func(context.Context, *ModuleManager) error { calls++; return nil }
	if err := RunLattice(context.Background(), nil, nil); err == nil {
		t.Fatal("nil strategy accepted")
	}
	if err := RunLattice(context.Background(), nil, strategy, strategy); err == nil {
		t.Fatal("multiple strategies accepted")
	}
	if calls != 0 {
		t.Fatalf("invalid strategy invoked callback %d times", calls)
	}
}

type setupOnly struct{}

func (*setupOnly) Setup(context.Context, *ModuleManager, string) ([]string, error) { return nil, nil }

type initOnly struct{}

func (*initOnly) Initialize(context.Context, *ModuleManager, string) error { return nil }

type runOnly struct{}

func (*runOnly) Run(context.Context, *ModuleManager, string) error { return nil }

type setupInit struct {
	setupOnly
	initOnly
}
type setupRun struct {
	setupOnly
	runOnly
}
type initRun struct {
	initOnly
	runOnly
}
type allStages struct {
	setupOnly
	initOnly
	runOnly
}

func TestLifecycleStagesAreIndependentlyOptional(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		module                 Module
		setup, initialize, run bool
	}{
		{"metadata", struct{}{}, false, false, false},
		{"setup", &setupOnly{}, true, false, false},
		{"initialize", &initOnly{}, false, true, false},
		{"run", &runOnly{}, false, false, true},
		{"setup initialize", &setupInit{}, true, true, false},
		{"setup run", &setupRun{}, true, false, true},
		{"initialize run", &initRun{}, false, true, true},
		{"all", &allStages{}, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, setup := tc.module.(SetupModule)
			_, initialize := tc.module.(InitializeModule)
			_, run := tc.module.(RunModule)
			if setup != tc.setup || initialize != tc.initialize || run != tc.run {
				t.Fatalf("interfaces: setup=%v initialize=%v run=%v", setup, initialize, run)
			}
		})
	}
}
func (m *lifecycleFixture) Initialize(_ context.Context, _ *ModuleManager, key string) error {
	m.trace <- "initialize:" + key
	return nil
}
func (m *lifecycleFixture) Run(ctx context.Context, _ *ModuleManager, key string) error {
	m.trace <- "run:" + key
	<-ctx.Done()
	return nil
}

func TestLifecycleStrategiesModes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		strategy RunStrategy
		want     []string
		waits    bool
	}{
		{"standard", StandardStrategy, []string{"setup:m", "initialize:m", "run:m"}, true},
		{"initialize only", InitializeOnlyStrategy, []string{"setup:m", "initialize:m"}, false},
		{"run only", RunOnlyStrategy, []string{"setup:m", "run:m"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := make(chan string, 4)
			ctx, cancel := context.WithCancel(t.Context())
			module := &lifecycleFixture{trace: trace}
			done := make(chan error, 1)
			go func() { done <- RunLattice(ctx, map[string]Module{"m": module}, tc.strategy) }()
			got := []string{<-trace}
			if tc.waits {
				for range len(tc.want) - 1 {
					got = append(got, <-trace)
				}
				cancel()
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if !tc.waits {
				got = append(got, <-trace)
			}
			cancel()
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("trace=%v want %v", got, tc.want)
			}
		})
	}
}

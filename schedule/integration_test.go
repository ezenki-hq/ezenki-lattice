package schedule

import (
	"context"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
)

type setupRegistrar struct {
	action ScheduledAction
	calls  chan struct{}
}

func (r *setupRegistrar) Setup(_ context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	m := manager.FindModules[Module]()
	for key, s := range m {
		if err := s.Register(r.action); err != nil {
			return nil, err
		}
		return []string{key}, nil
	}
	return nil, context.Canceled
}

type cancelAction struct {
	cancel context.CancelFunc
	calls  chan struct{}
	used   bool
}

func (a *cancelAction) Invoke() { a.calls <- struct{}{}; a.cancel() }
func (a *cancelAction) Next(after time.Time) *time.Time {
	if a.used {
		return nil
	}
	a.used = true
	return &after
}

func TestLatticeStrategies(t *testing.T) {
	for _, strategy := range []struct {
		name   string
		run    core.RunStrategy
		starts bool
	}{{"standard", core.StandardStrategy, true}, {"run only", core.RunOnlyStrategy, true}, {"initialize only", core.InitializeOnlyStrategy, false}} {
		t.Run(strategy.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := make(chan struct{}, 1)
			r := &setupRegistrar{action: &cancelAction{cancel: cancel, calls: calls}}
			err := core.RunLattice(ctx, map[string]core.Module{"clock": New(), "registrar": r}, strategy.run)
			if err != nil {
				t.Fatal(err)
			}
			if strategy.starts {
				select {
				case <-calls:
				case <-time.After(time.Second):
					t.Fatal("scheduled action did not run")
				}
			} else {
				select {
				case <-calls:
					t.Fatal("InitializeOnly started schedules")
				default:
				}
			}
		})
	}
}

func TestServicesExecuteIndependently(t *testing.T) {
	calls := make(chan struct{}, 2)
	for range 2 {
		m := New()
		if err := m.Register(&independentAction{calls: calls}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		<-calls
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

type independentAction struct {
	calls chan struct{}
	used  bool
}

func (a *independentAction) Invoke() { a.calls <- struct{}{} }
func (a *independentAction) Next(after time.Time) *time.Time {
	if a.used {
		return nil
	}
	a.used = true
	return &after
}

func TestSetupPreservesRegistration(t *testing.T) {
	m := New()
	var calls chan struct{} = make(chan struct{}, 1)
	a := &cancelAction{calls: calls}
	if err := m.Register(a); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Setup(context.Background(), nil, "schedule"); err != nil {
		t.Fatal(err)
	}
	if err := m.Initialize(context.Background(), nil, "schedule"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	done := make(chan error, 1)
	go func() { done <- m.Run(ctx, nil, "schedule") }()
	select {
	case <-calls:
	case <-time.After(time.Second):
		t.Fatal("Setup/Initialize cleared registration")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRegisteringModuleMustReturnScheduleDependency(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &setupRegistrar{action: &cancelAction{cancel: cancel, calls: make(chan struct{}, 1)}}
	err := core.RunLattice(ctx, map[string]core.Module{"schedules": New(), "registrar": r}, core.InitializeOnlyStrategy)
	if err != nil {
		t.Fatal(err)
	}
}

package schedule

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
)

// Module registers static schedules and runs them with a Lattice service.
// Registration is closed as soon as Run begins.
type Module interface {
	core.SetupModule
	core.InitializeModule
	core.RunModule
	// RegisterInterval schedules action after each positive duration.
	RegisterInterval(interval time.Duration, action Action) error
	// RegisterCron schedules action using a standard five-field UTC cron expression.
	RegisterCron(expression string, action Action) error
	// Register adds a custom schedule. Duplicate registrations are independent.
	Register(action ScheduledAction) error
}

type module struct {
	mu      sync.Mutex
	started bool
	actions []ScheduledAction
}

// New creates an empty Schedule module.
func New() Module { return &module{} }

func (m *module) Setup(context.Context, *core.ModuleManager, string) ([]string, error) {
	return nil, nil
}
func (m *module) Initialize(context.Context, *core.ModuleManager, string) error { return nil }

func (m *module) RegisterInterval(interval time.Duration, action Action) error {
	scheduled, err := newIntervalAction(interval, action)
	if err != nil {
		return err
	}
	return m.Register(scheduled)
}
func (m *module) RegisterCron(expression string, action Action) error {
	scheduled, err := newCronAction(expression, action)
	if err != nil {
		return err
	}
	return m.Register(scheduled)
}
func (m *module) Register(action ScheduledAction) error {
	if isNilAction(action) {
		return fmt.Errorf("scheduled action is nil")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started {
		return fmt.Errorf("schedule registration is closed after Run begins")
	}
	m.actions = append(m.actions, action)
	return nil
}

func isNilAction(action Action) bool {
	if action == nil {
		return true
	}
	value := reflect.ValueOf(action)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

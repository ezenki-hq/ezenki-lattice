package schedule_test

import (
	"context"
	"fmt"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/schedule"
)

type actionFunc func()

func (f actionFunc) Invoke() { f() }

func ExampleModule_RegisterInterval() {
	module := schedule.New()
	_ = module.RegisterInterval(time.Minute, actionFunc(func() { fmt.Println("publish a heartbeat") }))
	fmt.Println("registered")
	// Output: registered
}
func ExampleModule_RegisterCron() {
	module := schedule.New()
	_ = module.RegisterCron("0 9 * * MON-FRI", actionFunc(func() { fmt.Println("weekday report") }))
	fmt.Println("registered") // Output: registered
}

type customAction struct{ calls int }

func (a *customAction) Invoke()                         { a.calls++ }
func (a *customAction) Next(after time.Time) *time.Time { next := after.Add(time.Hour); return &next }
func ExampleModule_Register() {
	module := schedule.New()
	_ = module.Register(&customAction{})
	fmt.Println("registered custom schedule") // Output: registered custom schedule
}

type oneTimeAction struct{ done bool }

func (a *oneTimeAction) Invoke() { fmt.Println("run once") }
func (a *oneTimeAction) Next(after time.Time) *time.Time {
	if a.done {
		return nil
	}
	a.done = true
	return &after
}
func Example_oneTime() {
	a := &oneTimeAction{}
	next := a.Next(time.Now())
	fmt.Println(next != nil, a.Next(time.Now()) == nil) // Output: true true
}

type finiteAction struct{ remaining int }

func (a *finiteAction) Invoke() { fmt.Println("run") }
func (a *finiteAction) Next(after time.Time) *time.Time {
	if a.remaining == 0 {
		return nil
	}
	a.remaining--
	next := after.Add(time.Second)
	return &next
}
func Example_finite() {
	a := &finiteAction{remaining: 2}
	fmt.Println(a.Next(time.Now()) != nil, a.Next(time.Now()) != nil, a.Next(time.Now()) == nil) // Output: true true true
}

type immediateRecurring struct{ first bool }

func (a *immediateRecurring) Invoke() { fmt.Println("run") }
func (a *immediateRecurring) Next(after time.Time) *time.Time {
	if !a.first {
		a.first = true
		return &after
	}
	next := after.Add(time.Minute)
	return &next
}
func Example_immediateThenRecurring() {
	a := &immediateRecurring{}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	first := a.Next(start)
	second := a.Next(start)
	fmt.Println(first.Equal(start), second.Equal(start.Add(time.Minute)))
	// Output: true true
}

type setupRegistrar struct{}

func (setupRegistrar) Setup(_ context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	modules := manager.FindModules[schedule.Module]()
	for key, module := range modules {
		if err := module.RegisterInterval(time.Hour, actionFunc(func() {})); err != nil {
			return nil, err
		}
		return []string{key}, nil
	}
	return nil, fmt.Errorf("schedule module missing")
}
func Example_setupRegistration() {
	var _ core.SetupModule = setupRegistrar{}
	fmt.Println("register from Setup and return Schedule's module key as a dependency") // Output: register from Setup and return Schedule's module key as a dependency
}

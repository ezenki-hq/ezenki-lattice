package schedule

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testSchedule struct {
	calls atomic.Int32
	next  func(time.Time) *time.Time
}

func (a *testSchedule) Invoke() { a.calls.Add(1) }
func (a *testSchedule) Next(after time.Time) *time.Time {
	if a.next != nil {
		return a.next(after)
	}
	return nil
}

func TestRegistrationValidation(t *testing.T) {
	m := New()
	var nilAction *pointerAction
	if err := m.RegisterInterval(time.Second, nil); err == nil {
		t.Fatal("RegisterInterval accepted nil")
	}
	if err := m.RegisterInterval(time.Second, nilAction); err == nil {
		t.Fatal("RegisterInterval accepted typed nil")
	}
	if err := m.RegisterInterval(0, actionFunc(func() {})); err == nil {
		t.Fatal("RegisterInterval accepted zero interval")
	}
	if err := m.RegisterCron("bad", actionFunc(func() {})); err == nil {
		t.Fatal("RegisterCron accepted invalid cron")
	}
	if err := m.Register(nil); err == nil {
		t.Fatal("Register accepted nil")
	}
	if err := m.Register(&testSchedule{}); err != nil {
		t.Fatal(err)
	}
}

func TestRegistrationDuplicates(t *testing.T) {
	m := New()
	a := &testSchedule{}
	var nextCalls atomic.Int32
	a.next = func(after time.Time) *time.Time {
		if nextCalls.Add(1) > 2 {
			return nil
		}
		return &after
	}
	if err := m.Register(a); err != nil {
		t.Fatal(err)
	}
	if err := m.Register(a); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- m.Run(ctx, nil, "schedule") }()
	deadline := time.Now().Add(time.Second)
	for a.calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := a.calls.Load(); got != 2 {
		t.Fatalf("calls=%d, want 2", got)
	}
}

func TestRegistrationClosesAtRun(t *testing.T) {
	m := New()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- m.Run(ctx, nil, "schedule") }()
	deadline := time.Now().Add(time.Second)
	var err error
	for time.Now().Before(deadline) {
		err = m.Register(&testSchedule{})
		if err != nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err == nil {
		t.Fatal("registration remained open")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := m.Register(&testSchedule{}); err == nil {
		t.Fatal("registration accepted after Run")
	}
}

func TestRunCannotRepeat(t *testing.T) {
	m := New()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.Run(ctx, nil, "schedule"); err != nil {
		t.Fatal(err)
	}
	if err := m.Run(context.Background(), nil, "schedule"); err == nil {
		t.Fatal("second Run was accepted")
	}
}

func TestRegistrationRunRace(t *testing.T) {
	m := New()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	start := make(chan struct{})
	nexts := make(chan struct{}, 32)
	go func() { <-start; done <- m.Run(ctx, nil, "schedule") }()
	var workers sync.WaitGroup
	var accepted atomic.Int32
	for range 32 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			if err := m.Register(&signalSchedule{nexts: nexts}); err == nil {
				accepted.Add(1)
			}
		}()
	}
	close(start)
	workers.Wait()
	for range accepted.Load() {
		select {
		case <-nexts:
		case <-time.After(time.Second):
			cancel()
			<-done
			t.Fatal("successful registration was absent from Run snapshot")
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

type signalSchedule struct {
	nexts chan struct{}
	once  atomic.Bool
}

func (a *signalSchedule) Next(time.Time) *time.Time {
	if a.once.Swap(true) {
		return nil
	}
	a.nexts <- struct{}{}
	return nil
}
func (*signalSchedule) Invoke() {}

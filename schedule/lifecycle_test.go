package schedule

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestRunImmediateAndNil(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		var calls atomic.Int32
		var nexts atomic.Int32
		if err := m.Register(&testSchedule{next: func(time.Time) *time.Time {
			if nexts.Add(1) > 1 {
				return nil
			}
			past := time.Time{}
			return &past
		}}); err != nil {
			t.Fatal(err)
		}
		// Count invocation through a separate finite action.
		a := &countingSchedule{calls: &calls}
		if err := m.Register(a); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatalf("immediate calls=%d", calls.Load())
		}
		cancel()
		synctest.Wait()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

type countingSchedule struct {
	calls *atomic.Int32
	next  atomic.Int32
}

func (a *countingSchedule) Invoke() { a.calls.Add(1) }
func (a *countingSchedule) Next(after time.Time) *time.Time {
	if a.next.Add(1) > 1 {
		return nil
	}
	return &after
}

func TestRunFutureDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		var calls atomic.Int32
		a := &countingSchedule{calls: &calls}
		a.Next(time.Now())
		a.next.Store(0)
		aNext := time.Now().Add(time.Second)
		a2 := &futureSchedule{calls: &calls, when: aNext}
		if err := m.Register(a2); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		synctest.Wait()
		if calls.Load() != 0 {
			t.Fatal("invoked before deadline")
		}
		time.Sleep(time.Second - time.Nanosecond)
		synctest.Wait()
		if calls.Load() != 0 {
			t.Fatal("invoked early")
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatalf("calls=%d", calls.Load())
		}
		cancel()
		synctest.Wait()
		<-done
	})
}

type futureSchedule struct {
	calls *atomic.Int32
	when  time.Time
	next  atomic.Int32
}

func (a *futureSchedule) Invoke() { a.calls.Add(1) }
func (a *futureSchedule) Next(time.Time) *time.Time {
	if a.next.Add(1) > 1 {
		return nil
	}
	return &a.when
}

func TestOverlappingInvocations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		started := make(chan int, 2)
		release := make(chan struct{})
		var next atomic.Int32
		a := &overlapSchedule{started: started, release: release, next: &next}
		if err := m.Register(a); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		<-started
		synctest.Wait()
		if next.Load() < 2 {
			t.Fatalf("Next calls while Invoke blocked=%d", next.Load())
		}
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("second invocation did not overlap")
		}
		cancel()
		close(release)
		synctest.Wait()
		<-done
	})
}

type overlapSchedule struct {
	started chan int
	release chan struct{}
	next    *atomic.Int32
}

func (a *overlapSchedule) Next(after time.Time) *time.Time {
	if a.next.Add(1) > 2 {
		return nil
	}
	return &after
}
func (a *overlapSchedule) Invoke() { a.started <- 1; <-a.release }

func TestShutdownInterruptsTimerAndWaitsForInvocations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		started := make(chan struct{}, 2)
		release := make(chan struct{})
		var next atomic.Int32
		a := &gatedSchedule{started: started, release: release, next: &next}
		if err := m.Register(a); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		<-started
		<-started
		cancel()
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("Run returned before invocations finished")
		default:
		}
		close(release)
		synctest.Wait()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

type gatedSchedule struct {
	started chan struct{}
	release chan struct{}
	next    *atomic.Int32
}

func (a *gatedSchedule) Next(after time.Time) *time.Time {
	if a.next.Add(1) > 2 {
		return nil
	}
	return &after
}
func (a *gatedSchedule) Invoke() { a.started <- struct{}{}; <-a.release }

func TestRunStaysActiveWithNoSchedules(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		if err := m.Register(&testSchedule{}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("Run returned before cancellation")
		default:
		}
		cancel()
		synctest.Wait()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

func TestRunFreshCurrentTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		times := make(chan time.Time, 2)
		var calls atomic.Int32
		a := &freshTimeSchedule{times: times, calls: &calls}
		if err := m.Register(a); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		first := <-times
		synctest.Wait()
		time.Sleep(time.Second)
		synctest.Wait()
		second := <-times
		if !first.Equal(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)) || !second.After(first) {
			t.Fatalf("Next times %v then %v", first, second)
		}
		cancel()
		synctest.Wait()
		<-done
	})
}

type freshTimeSchedule struct {
	times chan time.Time
	calls *atomic.Int32
}

func (a *freshTimeSchedule) Next(after time.Time) *time.Time {
	a.times <- after
	if a.calls.Add(1) == 1 {
		next := after.Add(time.Second)
		return &next
	}
	return nil
}
func (*freshTimeSchedule) Invoke() {}

func TestRunPreCancelled(t *testing.T) {
	m := New()
	var calls atomic.Int32
	if err := m.Register(&countingSchedule{calls: &calls}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.Run(ctx, nil, "schedule"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 {
		t.Fatalf("pre-cancelled Run invoked %d times", calls.Load())
	}
	if err := m.Register(&testSchedule{}); err == nil {
		t.Fatal("pre-cancelled Run did not close registration")
	}
}

func TestShutdownInterruptsTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		var calls atomic.Int32
		when := time.Now().Add(24 * time.Hour)
		if err := m.Register(&futureSchedule{calls: &calls, when: when}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 0 {
			t.Fatal("timer fired after cancellation")
		}
	})
}
func TestCancellationDuringNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		entered := make(chan struct{})
		release := make(chan struct{})
		var calls atomic.Int32
		a := &blockingNext{entered: entered, release: release, calls: &calls}
		if err := m.Register(a); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		<-entered
		cancel()
		close(release)
		synctest.Wait()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 0 {
			t.Fatal("invoked after cancellation during Next")
		}
	})
}

type blockingNext struct {
	entered, release chan struct{}
	calls            *atomic.Int32
}

func (a *blockingNext) Next(after time.Time) *time.Time { close(a.entered); <-a.release; return &after }
func (a *blockingNext) Invoke()                         { a.calls.Add(1) }

func TestRunBuiltInSchedules(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		called := make(chan struct{}, 1)
		ctx, cancel := context.WithCancel(t.Context())
		if err := m.RegisterInterval(time.Second, actionFunc(func() { called <- struct{}{}; cancel() })); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		synctest.Wait()
		select {
		case <-called:
			t.Fatal("duration schedule fired early")
		default:
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		select {
		case <-called:
		default:
			t.Fatal("duration schedule did not fire")
		}
	})
	synctest.Test(t, func(t *testing.T) {
		m := New()
		called := make(chan struct{}, 1)
		ctx, cancel := context.WithCancel(t.Context())
		if err := m.RegisterCron("* * * * *", actionFunc(func() { called <- struct{}{}; cancel() })); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		synctest.Wait()
		select {
		case <-called:
			t.Fatal("cron schedule fired early")
		default:
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		select {
		case <-called:
		default:
			t.Fatal("cron schedule did not fire")
		}
	})
}

func TestDuplicateActionNextCallsAreIndependent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		entered := make(chan struct{}, 2)
		release := make(chan struct{})
		a := &concurrentNextAction{entered: entered, release: release}
		if err := m.Register(a); err != nil {
			t.Fatal(err)
		}
		if err := m.Register(a); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		<-entered
		<-entered
		close(release)
		synctest.Wait()
		cancel()
		synctest.Wait()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

type concurrentNextAction struct {
	entered chan struct{}
	release chan struct{}
}

func (a *concurrentNextAction) Next(time.Time) *time.Time {
	a.entered <- struct{}{}
	<-a.release
	return nil
}
func (*concurrentNextAction) Invoke() {}

func TestIndependentSchedulingLoops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		blocked := &blockingNext{entered: make(chan struct{}), release: make(chan struct{}), calls: new(atomic.Int32)}
		fired := make(chan struct{}, 1)
		fast := &cancelAfterNext{fired: fired}
		if err := m.Register(blocked); err != nil {
			t.Fatal(err)
		}
		if err := m.Register(fast); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		<-blocked.entered
		select {
		case <-fired:
		case <-time.After(time.Second):
			close(blocked.release)
			t.Fatal("other schedule stalled behind blocked Next")
		}
		cancel()
		close(blocked.release)
		synctest.Wait()
		<-done
	})
}

type cancelAfterNext struct {
	fired chan struct{}
	next  atomic.Bool
}

func (a *cancelAfterNext) Next(after time.Time) *time.Time {
	if a.next.Swap(true) {
		return nil
	}
	return &after
}
func (a *cancelAfterNext) Invoke() { a.fired <- struct{}{} }

func TestCancellationAtDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New()
		var calls atomic.Int32
		deadline := time.Now().Add(time.Second)
		if err := m.Register(&futureSchedule{calls: &calls, when: deadline}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithDeadline(t.Context(), deadline)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- m.Run(ctx, nil, "schedule") }()
		time.Sleep(time.Second)
		synctest.Wait()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 0 {
			t.Fatal("invoked when context and deadline became ready together")
		}
	})
}

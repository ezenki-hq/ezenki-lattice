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

package schedule

import (
	"testing"
	"time"
)

type actionFunc func()

func (f actionFunc) Invoke() { f() }

type mapAction map[string]int

func (mapAction) Invoke() {}

type sliceAction []int

func (sliceAction) Invoke() {}

type chanAction chan int

func (chanAction) Invoke() {}

type pointerAction struct{}

func (*pointerAction) Invoke() {}

func TestIntervalValidation(t *testing.T) {
	var nilPointer *pointerAction
	var nilFunc actionFunc
	var nilMap mapAction
	var nilSlice sliceAction
	var nilChannel chanAction
	for name, action := range map[string]Action{"nil": nil, "pointer": nilPointer, "func": nilFunc, "map": nilMap, "slice": nilSlice, "channel": nilChannel} {
		t.Run(name, func(t *testing.T) {
			if _, err := newIntervalAction(time.Second, action); err == nil {
				t.Fatal("accepted nil action")
			}
		})
	}
	for _, d := range []time.Duration{0, -time.Nanosecond} {
		if _, err := newIntervalAction(d, actionFunc(func() {})); err == nil {
			t.Errorf("accepted interval %s", d)
		}
	}
	for _, d := range []time.Duration{time.Nanosecond, time.Hour} {
		if _, err := newIntervalAction(d, actionFunc(func() {})); err != nil {
			t.Errorf("rejected interval %s: %v", d, err)
		}
	}
}

func TestIntervalNext(t *testing.T) {
	after := time.Date(2026, 1, 2, 3, 4, 5, 6, time.FixedZone("test", 3600))
	action, err := newIntervalAction(3*time.Second, actionFunc(func() {}))
	if err != nil {
		t.Fatal(err)
	}
	got := action.Next(after)
	want := after.Add(3 * time.Second).UTC()
	if got == nil || !got.Equal(want) || got.Location() != time.UTC {
		t.Fatalf("Next = %v, want UTC %v", got, want)
	}
	later := action.Next(after.Add(time.Hour))
	if later == nil || !later.Equal(want.Add(time.Hour)) {
		t.Fatalf("Next after later time = %v", later)
	}
}

func TestBuiltInInvoke(t *testing.T) {
	calls := 0
	action := actionFunc(func() { calls++ })
	interval, err := newIntervalAction(time.Second, action)
	if err != nil {
		t.Fatal(err)
	}
	interval.Invoke()
	cron, err := newCronAction("* * * * *", action)
	if err != nil {
		t.Fatal(err)
	}
	cron.Invoke()
	if calls != 2 {
		t.Fatalf("Invoke calls = %d, want 2", calls)
	}
}

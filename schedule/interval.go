package schedule

import (
	"fmt"
	"time"
)

type intervalAction struct {
	interval time.Duration
	action   Action
}

func newIntervalAction(interval time.Duration, action Action) (ScheduledAction, error) {
	if interval <= 0 {
		return nil, fmt.Errorf("schedule interval must be positive")
	}
	if isNilAction(action) {
		return nil, fmt.Errorf("schedule action is nil")
	}
	return intervalAction{interval: interval, action: action}, nil
}
func (a intervalAction) Invoke() { a.action.Invoke() }
func (a intervalAction) Next(after time.Time) *time.Time {
	next := after.UTC().Add(a.interval)
	return &next
}

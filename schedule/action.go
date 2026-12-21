// Package schedule provides static, in-process scheduling for Lattice services.
package schedule

import "time"

// Action is a scheduled operation. Invoke may be called concurrently and must
// eventually return for graceful shutdown to complete.
type Action interface{ Invoke() }

// Interval calculates the next invocation time after the supplied time. A nil
// result permanently terminates the schedule; a time at or before now is due
// immediately.
type Interval interface {
	Next(after time.Time) *time.Time
}

// ScheduledAction combines an operation and its next-occurrence calculation.
// Next and Invoke may run concurrently, so implementations must synchronize any
// shared state and should return promptly because Next cannot be cancelled.
type ScheduledAction interface {
	Action
	Interval
}

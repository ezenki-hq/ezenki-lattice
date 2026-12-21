// Package task provides persistent task publishing and execution for Lattice modules.
package task

import (
	"encoding/json"
	"time"
)

// Task is a persisted task routed to its owning Lattice module.
type Task struct {
	ID      int64
	Module  string
	Type    string
	Payload json.RawMessage
}

// TaskOptions overrides River's defaults for one task.
type TaskOptions struct {
	ScheduledAt time.Time
	MaxAttempts int
	Priority    int
}

// PublishResult reports the result of one publishing request.
type PublishResult struct {
	TaskID int64
	Error  error
}

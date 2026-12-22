// Package task provides persistent task publishing and execution for Lattice modules.
package task

import (
	"context"
	"encoding/json"
	"time"
)

// Task is a persisted task routed to its owning Lattice module.
type Task struct {
	ID              int64
	Module          string
	Type            string
	Payload         json.RawMessage
	Attempts        int
	RetryCount      int
	LastAttemptedAt time.Time
}

// TaskOptions configures a persisted task execution policy.
type TaskOptions struct {
	ScheduledAt time.Time
	MaxAttempts int
	Priority    int
	RetryDelays []time.Duration
}

// PublishResult reports the result of one publishing request.
type PublishResult struct {
	TaskID int64
	Error  error
}

// TaskProvider registers its publisher and processes tasks owned by its module.
type TaskProvider interface {
	RegisterTasks(publisher *TaskPublisher)
	ProcessTask(ctx context.Context, task Task) error
}

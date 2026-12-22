package task

import (
	"encoding/json"
	"time"
)

type taskRecord struct {
	ID              int64           `gorm:"primaryKey"`
	Module          string          `gorm:"not null;index:idx_lattice_task_ready,priority:2"`
	Type            string          `gorm:"not null"`
	Payload         json.RawMessage `gorm:"type:json;not null"`
	Status          string          `gorm:"not null;index:idx_lattice_task_ready,priority:1;index:idx_lattice_task_lease,priority:1;index:idx_lattice_task_finished,priority:1"`
	MaxAttempts     int             `gorm:"not null"`
	RetryDelays     []time.Duration `gorm:"serializer:json;type:text"`
	Priority        int             `gorm:"not null;index:idx_lattice_task_ready,priority:3"`
	Attempts        int             `gorm:"not null;default:0"`
	RetryCount      int             `gorm:"not null;default:0"`
	LastAttemptedAt *time.Time
	NextEligibleAt  time.Time  `gorm:"not null;index:idx_lattice_task_ready,priority:4"`
	ClaimToken      string     `gorm:"index:idx_lattice_task_lease,priority:2"`
	LeaseExpiresAt  *time.Time `gorm:"index:idx_lattice_task_lease,priority:3"`
	LastError       string     `gorm:"type:text"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
	FinishedAt      *time.Time `gorm:"index:idx_lattice_task_finished,priority:2"`
}

const (
	taskPending   = "pending"
	taskRunning   = "running"
	taskCompleted = "completed"
	taskFailed    = "failed"
)

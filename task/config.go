package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
)

var (
	ErrInvalidInput = errors.New("invalid task input")
	ErrNotReady     = errors.New("task publisher is not ready")
	ErrStopped      = errors.New("task publisher is stopped")
)

// Config controls task execution and shutdown behavior.
type Config struct {
	Listen             bool
	ShutdownTimeout    time.Duration
	MaxConcurrentTasks int
	LeaseDuration      time.Duration
	HeartbeatInterval  time.Duration
	RecoveryInterval   time.Duration
	PollInterval       time.Duration
	CompletedRetention time.Duration
	FailedRetention    time.Duration
}

func normalizeConfig(config Config) (Config, error) {
	if config.MaxConcurrentTasks < 0 || config.LeaseDuration < 0 || config.HeartbeatInterval < 0 || config.RecoveryInterval < 0 || config.PollInterval < 0 || config.CompletedRetention < 0 || config.FailedRetention < 0 {
		return Config{}, fmt.Errorf("%w: task limits and durations cannot be negative", ErrInvalidInput)
	}
	if config.MaxConcurrentTasks == 0 {
		config.MaxConcurrentTasks = runtime.GOMAXPROCS(0)
	}
	if config.LeaseDuration == 0 {
		config.LeaseDuration = 60 * time.Second
	}
	if config.HeartbeatInterval == 0 {
		config.HeartbeatInterval = 15 * time.Second
	}
	if config.RecoveryInterval == 0 {
		config.RecoveryInterval = 15 * time.Second
	}
	if config.PollInterval == 0 {
		config.PollInterval = time.Second
	}
	if config.HeartbeatInterval >= config.LeaseDuration {
		return Config{}, fmt.Errorf("%w: heartbeat interval must be less than lease duration", ErrInvalidInput)
	}
	if config.ShutdownTimeout < 0 {
		return Config{}, fmt.Errorf("%w: shutdown timeout cannot be negative", ErrInvalidInput)
	}
	if config.ShutdownTimeout == 0 {
		config.ShutdownTimeout = 30 * time.Second
	}
	return config, nil
}

func snapshotTask(taskType string, payload any, options *TaskOptions) (json.RawMessage, TaskOptions, error) {
	if strings.TrimSpace(taskType) == "" {
		return nil, TaskOptions{}, fmt.Errorf("%w: task type is blank", ErrInvalidInput)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, TaskOptions{}, fmt.Errorf("%w: encode payload: %v", ErrInvalidInput, err)
	}
	if !json.Valid(encoded) {
		return nil, TaskOptions{}, fmt.Errorf("%w: invalid JSON payload", ErrInvalidInput)
	}
	var copied TaskOptions
	if options != nil {
		copied = *options
	}
	if copied.MaxAttempts < 0 || copied.Priority < 0 || copied.Priority > 4 {
		return nil, TaskOptions{}, fmt.Errorf("%w: attempts cannot be negative and priority must be 0..4", ErrInvalidInput)
	}
	if copied.Priority == 0 {
		copied.Priority = 1
	}
	if len(copied.RetryDelays) == 0 {
		copied.RetryDelays = []time.Duration{30 * time.Second}
	} else {
		copied.RetryDelays = append([]time.Duration(nil), copied.RetryDelays...)
		for _, d := range copied.RetryDelays {
			if d <= 0 {
				return nil, TaskOptions{}, fmt.Errorf("%w: retry delays must be positive", ErrInvalidInput)
			}
		}
	}
	return append(json.RawMessage(nil), encoded...), copied, nil
}

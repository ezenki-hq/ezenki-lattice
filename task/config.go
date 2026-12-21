package task

import (
	"encoding/json"
	"errors"
	"fmt"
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
	Listen          bool
	ShutdownTimeout time.Duration
}

func normalizeConfig(config Config) (Config, error) {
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
	if copied.MaxAttempts < 0 || copied.MaxAttempts > 32767 || copied.Priority < 0 || copied.Priority > 4 {
		return nil, TaskOptions{}, fmt.Errorf("%w: attempts must be 0..32767 and priority 0..4", ErrInvalidInput)
	}
	return append(json.RawMessage(nil), encoded...), copied, nil
}

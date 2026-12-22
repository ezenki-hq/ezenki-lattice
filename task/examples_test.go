package task

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// These compile-checked examples keep the public publishing and configuration
// surface represented without starting a database or a Lattice service.
func examplePublishing(ctx context.Context, publisher *TaskPublisher, tx *gorm.DB) error {
	options := &TaskOptions{
		ScheduledAt: time.Now().Add(time.Minute),
		MaxAttempts: 5,
		RetryDelays: []time.Duration{10 * time.Second, time.Minute},
	}
	if _, err := publisher.Publish(ctx, "order.created", map[string]string{"order_id": "o-42"}, options); err != nil {
		return err
	}
	if err := publisher.PublishAsync(ctx, "order.created", map[string]string{"order_id": "o-43"}, options); err != nil {
		return err
	}
	_, err := publisher.PublishTx(ctx, tx, "order.created", map[string]string{"order_id": "o-44"}, options)
	return err
}

func exampleTaskConfig() Config {
	return Config{
		Listen: true, MaxConcurrentTasks: 8,
		LeaseDuration: 60 * time.Second, HeartbeatInterval: 15 * time.Second,
		RecoveryInterval: 15 * time.Second, PollInterval: time.Second,
		CompletedRetention: 24 * time.Hour, FailedRetention: 7 * 24 * time.Hour,
	}
}

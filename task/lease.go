package task

import (
	"context"
	"log"
	"time"
)

// runAttempt owns the lease until the handler returns. Renewal errors cancel the
// handler conservatively; a result is never written after ownership is lost.
func runAttempt(parent context.Context, store *taskStore, provider TaskProvider, record taskRecord) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		var err error
		func() {
			defer func() {
				if v := recover(); v != nil {
					err = panicError(v)
				}
			}()
			task := Task{ID: record.ID, Module: record.Module, Type: record.Type, Payload: append([]byte(nil), record.Payload...), Attempts: record.Attempts, RetryCount: record.RetryCount}
			if record.LastAttemptedAt != nil {
				task.LastAttemptedAt = *record.LastAttemptedAt
			}
			err = provider.ProcessTask(ctx, task)
		}()
		result <- err
	}()
	ticker := time.NewTicker(store.config.HeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case err := <-result:
			if ctx.Err() != nil {
				return
			}
			owned, saveErr := store.finish(context.Background(), record, err)
			if saveErr != nil {
				log.Printf("task result persistence failed: id=%d error=%v", record.ID, saveErr)
			} else if !owned {
				log.Printf("task result discarded after ownership loss: id=%d", record.ID)
			}
			return
		case <-ticker.C:
			owned, err := store.renew(ctx, record)
			if err != nil || !owned {
				if err != nil {
					log.Printf("task lease renewal failed: id=%d error=%v", record.ID, err)
				}
				cancel()
				<-result
				return
			}
		case <-ctx.Done(): // Parent cancellation is forced shutdown. Let recovery account for abandonment.
			<-result
			return
		}
	}
}

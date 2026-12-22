package task

import (
	"context"
	"log"
	"sync"
	"time"
)

type executor struct {
	store     *taskStore
	providers map[string]TaskProvider
	config    Config
}

func newExecutor(store *taskStore, providers map[string]TaskProvider, config Config) *executor {
	return &executor{store: store, providers: providers, config: config}
}
func (e *executor) run(claimCtx, executionCtx context.Context, wake <-chan struct{}) error {
	var active sync.WaitGroup
	completed := make(chan struct{}, e.config.MaxConcurrentTasks)
	used := 0
	poll := time.NewTicker(e.config.PollInterval)
	defer poll.Stop()
	claim := func() {
		free := e.config.MaxConcurrentTasks - used
		if free <= 0 {
			return
		}
		owners := make([]string, 0, len(e.providers))
		for owner := range e.providers {
			owners = append(owners, owner)
		}
		records, err := e.store.claim(claimCtx, owners, free)
		if err != nil {
			if claimCtx.Err() == nil {
				log.Printf("task claim failed: %v", err)
			}
			return
		}
		for _, record := range records {
			used++
			active.Add(1)
			go func(r taskRecord) { defer active.Done(); e.execute(executionCtx, r); completed <- struct{}{} }(record)
		}
	}
	claim()
	stopping := false
	for !stopping {
		select {
		case <-claimCtx.Done():
			stopping = true
		case <-wake:
			claim()
		case <-poll.C:
			claim()
		case <-completed:
			used--
			claim()
		}
	}
	// Claims already committed before cancellation are launched and joined above;
	// wait for every active handler while its lease heartbeat remains owned by runAttempt.
	active.Wait()
	return nil
}
func (e *executor) execute(ctx context.Context, record taskRecord) {
	provider, ok := e.providers[record.Module]
	if !ok {
		return
	}
	runAttempt(ctx, e.store, provider, record)
}
func panicError(value any) error { return &handlerPanic{value: value} }

type handlerPanic struct{ value any }

func (e *handlerPanic) Error() string { return "task handler panic" }

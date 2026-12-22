package task

import (
	"context"
	"fmt"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"log"
	"sync"
	"time"
)

func (m *module) Initialize(ctx context.Context, _ *core.ModuleManager, key string) error {
	m.mu.Lock()
	ready := m.setup
	m.mu.Unlock()
	if !ready {
		return fmt.Errorf("module %q: Task is not set up", key)
	}
	return ctx.Err()
}
func (m *module) Run(ctx context.Context, _ *core.ModuleManager, key string) error {
	m.mu.Lock()
	if !m.setup || m.run {
		m.mu.Unlock()
		return fmt.Errorf("module %q: Task is not ready or already ran", key)
	}
	m.run = true
	publishers := m.publishers
	insert := m.insert
	store := m.native
	providers := m.providers
	listen := m.config.Listen
	timeout := m.config.ShutdownTimeout
	m.mu.Unlock()
	publishCtx, cancelPublish := context.WithCancel(context.Background())
	var pubWG sync.WaitGroup
	pubErr := make(chan error, len(publishers))
	for owner, p := range publishers {
		owner, p := owner, p
		pubWG.Add(1)
		go func() { defer pubWG.Done(); pubErr <- runPublisher(publishCtx, owner, p, insert) }()
	}
	claimCtx, cancelClaim := context.WithCancel(context.Background())
	executionCtx, cancelExecution := context.WithCancel(context.Background())
	var execDone chan error
	var maintDone chan struct{}
	var sub data.Subscription
	if listen && len(providers) > 0 {
		wake := make(chan struct{}, 1)
		if subscription, err := data.Listen(claimCtx, m.db, "lattice_task_ready"); err != nil {
			log.Printf("task notifications unavailable; polling enabled: %v", err)
		} else {
			sub = subscription
			go func() {
				for n := range subscription.Notifications() {
					if n.Reconnected || containsOwner(providers, n.Payload) {
						select {
						case wake <- struct{}{}:
						default:
						}
					}
				}
			}()
		}
		executor := newExecutor(store, providers, m.config)
		execDone = make(chan error, 1)
		go func() { execDone <- executor.run(claimCtx, executionCtx, wake) }()
		maintDone = make(chan struct{})
		go m.maintain(claimCtx, store, providers, maintDone)
	}
	for _, p := range publishers {
		p.markReady()
	}
	m.mu.Lock()
	m.healthReady = true
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.healthReady = false; m.mu.Unlock() }()
	<-ctx.Done()
	m.mu.Lock()
	m.healthReady = false
	m.mu.Unlock()
	for _, p := range publishers {
		p.stopAdmissions(ErrStopped)
	}
	cancelClaim()
	if sub != nil {
		_ = sub.Close()
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), timeout)
	defer shutdownCancel()
	pubFinished := make(chan struct{})
	go func() { pubWG.Wait(); close(pubFinished) }()
	txFinished := make(chan struct{})
	go func() {
		for _, p := range publishers {
			p.txCalls.Wait()
		}
		close(txFinished)
	}()
	waitAll := func() bool {
		select {
		case <-pubFinished:
		case <-shutdownCtx.Done():
			return false
		}
		if execDone != nil {
			select {
			case <-execDone:
			case <-shutdownCtx.Done():
				return false
			}
		}
		if maintDone != nil {
			select {
			case <-maintDone:
			case <-shutdownCtx.Done():
				return false
			}
		}
		select {
		case <-txFinished:
		case <-shutdownCtx.Done():
			return false
		}
		return true
	}
	graceful := waitAll()
	if !graceful {
		cancelExecution()
		cancelPublish()
		for _, p := range publishers {
			p.cancelOperations()
		}
		<-pubFinished
		<-txFinished
		if execDone != nil {
			<-execDone
		}
		if maintDone != nil {
			<-maintDone
		}
	} else {
		cancelExecution()
		cancelPublish()
		for _, p := range publishers {
			p.cancelOperations()
		}
	}
	close(pubErr)
	for err := range pubErr {
		if err != nil && err != context.Canceled {
			log.Printf("task publisher loop stopped: %v", err)
		}
	}
	return nil
}
func (m *module) maintain(ctx context.Context, store *taskStore, providers map[string]TaskProvider, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(m.config.RecoveryInterval)
	defer ticker.Stop()
	owners := make([]string, 0, len(providers))
	for owner := range providers {
		owners = append(owners, owner)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := store.recoverExpired(ctx, owners, 100); err != nil {
				log.Printf("task lease recovery failed: %v", err)
			}
			if _, err := store.cleanup(ctx, 100); err != nil {
				log.Printf("task retention cleanup failed: %v", err)
			}
		}
	}
}
func containsOwner(providers map[string]TaskProvider, owner string) bool {
	_, ok := providers[owner]
	return ok
}

package task

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/riverqueue/river/rivermigrate"
)

func (m *module) Initialize(ctx context.Context, _ *core.ModuleManager, key string) error {
	m.mu.Lock()
	migrator := m.migrator
	ready := m.setup
	m.mu.Unlock()
	if !ready || migrator == nil {
		return fmt.Errorf("module %q: Task is not set up", key)
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("module %q migrate River: %w", key, err)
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
	publishCtx, cancelPublish := context.WithCancel(context.Background())
	publishers := m.publishers
	insert := m.insert
	client := m.client
	listen := m.config.Listen
	timeout := m.config.ShutdownTimeout
	m.mu.Unlock()
	var wg sync.WaitGroup
	done := make(chan error, len(publishers))
	for owner, p := range publishers {
		owner, p := owner, p
		wg.Go(func() { done <- runPublisher(publishCtx, owner, p, insert) })
	}
	if listen && len(publishers) > 0 {
		started := make(chan error, 1)
		go func() { started <- client.Start(context.Background()) }()
		select {
		case err := <-started:
			if err != nil {
				m.failStartup(publishers, cancelPublish, &wg)
				return fmt.Errorf("module %q start River: %w", key, err)
			}
		case <-time.After(10 * time.Second):
			m.failStartup(publishers, cancelPublish, &wg)
			return fmt.Errorf("module %q start River timed out", key)
		case <-ctx.Done():
			m.failStartup(publishers, cancelPublish, &wg)
			return nil
		}
	}
	for _, p := range publishers {
		p.markReady()
	}
	<-ctx.Done()
	for _, p := range publishers {
		p.stopAdmissions(ctx.Err())
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var stopErr error
	if listen && len(publishers) > 0 {
		stopErr = client.Stop(shutdownCtx)
		if stopErr != nil {
			_ = client.StopAndCancel(context.Background())
		}
	}
	cancelPublish()
	wg.Wait()
	close(done)
	for err := range done {
		if err != nil && err != context.Canceled {
			log.Printf("task publishing loop stopped: %v", err)
		}
	}
	if stopErr != nil {
		return fmt.Errorf("module %q stop River: %w", key, stopErr)
	}
	return nil
}
func (m *module) failStartup(publishers map[string]*TaskPublisher, cancel context.CancelFunc, wg *sync.WaitGroup) {
	for _, p := range publishers {
		p.stopAdmissions(ErrStopped)
	}
	cancel()
	wg.Wait()
}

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
	if err := ctx.Err(); err != nil {
		publishers := m.publishers
		m.mu.Unlock()
		for _, p := range publishers {
			p.stopAdmissions(ErrStopped)
		}
		return nil
	}
	publishCtx, cancelPublish := context.WithCancel(context.Background())
	publishers := m.publishers
	insert := m.insert
	client := m.client
	listen := m.config.Listen
	timeout := m.config.ShutdownTimeout
	m.mu.Unlock()
	startCtx, cancelStart := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	loopsDone := make(chan struct{})
	done := make(chan error, len(publishers))
	for owner, p := range publishers {
		owner, p := owner, p
		wg.Go(func() { done <- runPublisher(publishCtx, owner, p, insert) })
	}
	go func() { wg.Wait(); close(loopsDone) }()
	if listen && len(publishers) > 0 {
		started := make(chan error, 1)
		go func() { started <- client.Start(startCtx) }()
		select {
		case err := <-started:
			if err != nil {
				cancelStart()
				m.failStartup(publishers, err, cancelPublish, loopsDone, started, client, true)
				return fmt.Errorf("module %q start River: %w", key, err)
			}
		case <-time.After(10 * time.Second):
			cancelStart()
			m.failStartup(publishers, context.DeadlineExceeded, cancelPublish, loopsDone, started, client, false)
			return fmt.Errorf("module %q start River timed out", key)
		case <-ctx.Done():
			cancelStart()
			m.failStartup(publishers, ctx.Err(), cancelPublish, loopsDone, started, client, false)
			return nil
		}
	}
	for _, p := range publishers {
		p.markReady()
	}
	<-ctx.Done()
	for _, p := range publishers {
		p.stopAdmissions(ErrStopped)
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var stopErr error
	var stopDone chan error
	stopDoneReceived := false
	if listen && len(publishers) > 0 {
		stopDone = make(chan error, 1)
		go func() { stopDone <- client.Stop(shutdownCtx) }()
		select {
		case stopErr = <-stopDone:
			stopDoneReceived = true
		case <-loopsDone:
			select {
			case stopErr = <-stopDone:
				stopDoneReceived = true
			case <-shutdownCtx.Done():
				stopErr = shutdownCtx.Err()
			}
		case <-shutdownCtx.Done():
			stopErr = shutdownCtx.Err()
		}
	}
	select {
	case <-loopsDone:
	case <-shutdownCtx.Done():
		if stopErr == nil {
			stopErr = shutdownCtx.Err()
		}
	}
	if stopErr != nil {
		cancelStart()
		cancelPublish()
		if listen && len(publishers) > 0 {
			if err := client.StopAndCancel(context.Background()); err != nil {
				stopErr = fmt.Errorf("%w; force stop River: %v", stopErr, err)
			}
			if stopDone != nil && !stopDoneReceived {
				<-stopDone
				stopDoneReceived = true
			}
			if stopped := client.Stopped(); stopped != nil {
				<-stopped
			}
		}
	} else {
		cancelStart()
		cancelPublish()
	}
	<-loopsDone
	close(done)
	var drainErr error
	for err := range done {
		if err != nil && err != context.Canceled {
			log.Printf("task publishing loop stopped: %v", err)
			if drainErr == nil {
				drainErr = err
			}
		}
	}
	if drainErr != nil {
		log.Printf("task publishing drain failed: %v", drainErr)
		return fmt.Errorf("module %q drain task publishing: %w", key, drainErr)
	}
	if stopErr != nil {
		log.Printf("task River shutdown failed: %v", stopErr)
		return fmt.Errorf("module %q stop River: %w", key, stopErr)
	}
	return nil
}
func (m *module) failStartup(publishers map[string]*TaskPublisher, cause error, cancel context.CancelFunc, loopsDone <-chan struct{}, started <-chan error, client interface{ Stopped() <-chan struct{} }, startReturned bool) {
	for _, p := range publishers {
		p.stopAdmissions(cause)
	}
	cancel()
	if !startReturned {
		if err := <-started; err == nil {
			if stopped := client.Stopped(); stopped != nil {
				<-stopped
			}
		}
	}
	<-loopsDone
}

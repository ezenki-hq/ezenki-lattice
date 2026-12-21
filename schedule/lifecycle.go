package schedule

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
)

func (m *module) Run(ctx context.Context, _ *core.ModuleManager, key string) error {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return fmt.Errorf("module %q: Schedule Run already started", key)
	}
	m.started = true
	actions := append([]ScheduledAction(nil), m.actions...)
	m.mu.Unlock()

	var schedulers, invocations sync.WaitGroup
	for _, action := range actions {
		action := action
		schedulers.Add(1)
		go func() { defer schedulers.Done(); m.schedule(ctx, action, &invocations) }()
	}
	<-ctx.Done()
	schedulers.Wait()
	invocations.Wait()
	return nil
}

func (m *module) schedule(ctx context.Context, action ScheduledAction, invocations *sync.WaitGroup) {
	for {
		if contextStopped(ctx) {
			return
		}
		next := action.Next(time.Now().UTC())
		if contextStopped(ctx) || next == nil {
			return
		}
		if delay := time.Until(*next); delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				return
			}
		}
		if contextStopped(ctx) {
			return
		}
		invocations.Add(1)
		go func() {
			defer invocations.Done()
			if !contextStopped(ctx) {
				action.Invoke()
			}
		}()
	}
}

var _ Module = (*module)(nil)

func contextStopped(ctx context.Context) bool {
	if ctx.Err() != nil {
		return true
	}
	deadline, ok := ctx.Deadline()
	return ok && !time.Now().Before(deadline)
}

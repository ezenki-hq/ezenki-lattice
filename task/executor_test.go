package task

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"
)

type capacityProvider struct {
	active, max atomic.Int32
	entered     chan Task
	release     chan struct{}
}

func (p *capacityProvider) RegisterTasks(*TaskPublisher) {}
func (p *capacityProvider) ProcessTask(ctx context.Context, t Task) error {
	n := p.active.Add(1)
	for {
		old := p.max.Load()
		if n <= old || p.max.CompareAndSwap(old, n) {
			break
		}
	}
	p.entered <- t
	select {
	case <-p.release:
	case <-ctx.Done():
	}
	p.active.Add(-1)
	return nil
}
func TestExecutorCapacityAndRouting(t *testing.T) {
	s, db := testStore(t)
	p := &capacityProvider{entered: make(chan Task, 4), release: make(chan struct{}, 4)}
	for i := 0; i < 3; i++ {
		if _, err := s.insert(context.Background(), "orders", "wait", json.RawMessage(`null`), TaskOptions{Priority: 1, RetryDelays: []time.Duration{time.Second}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.insert(context.Background(), "billing", "foreign", json.RawMessage(`null`), TaskOptions{Priority: 1, RetryDelays: []time.Duration{time.Second}}); err != nil {
		t.Fatal(err)
	}
	cfg := s.config
	cfg.MaxConcurrentTasks = 2
	cfg.PollInterval = 10 * time.Millisecond
	e := newExecutor(s, map[string]TaskProvider{"orders": p}, cfg)
	claimCtx, cancelClaim := context.WithCancel(context.Background())
	execCtx, cancelExec := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.run(claimCtx, execCtx, nil) }()
	first, second := <-p.entered, <-p.entered
	if first.Module != "orders" || second.Module != "orders" || p.max.Load() != 2 {
		t.Fatalf("first=%+v second=%+v max=%d", first, second, p.max.Load())
	}
	var running, pending int64
	db.Model(&taskRecord{}).Where("status = ?", taskRunning).Count(&running)
	db.Model(&taskRecord{}).Where("module = ? AND status = ?", "billing", taskPending).Count(&pending)
	if running != 2 || pending != 1 {
		t.Fatalf("running=%d foreign pending=%d", running, pending)
	}
	p.release <- struct{}{}
	third := <-p.entered
	if third.Module != "orders" {
		t.Fatalf("third=%+v", third)
	}
	p.release <- struct{}{}
	p.release <- struct{}{}
	cancelClaim()
	cancelExec()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("executor did not stop")
	}
	if p.max.Load() > 2 {
		t.Fatalf("capacity exceeded: %d", p.max.Load())
	}
}

package task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPublisherInvalidReceiverAndInput(t *testing.T) {
	var zero *TaskPublisher
	if _, err := zero.Publish(context.Background(), "x", nil, nil); !errors.Is(err, ErrNotReady) {
		t.Fatalf("nil publisher error=%v", err)
	}
	p := newTaskPublisher()
	if err := p.PublishAsync(context.Background(), " ", nil, nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid input error=%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Publish(ctx, "x", nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error=%v", err)
	}
}
func TestPublishWaitsForInsertOnly(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	entered := make(chan struct{})
	release := make(chan struct{})
	go runPublisher(context.Background(), "orders", p, func(_ context.Context, owner, typ string, payload json.RawMessage, _ TaskOptions) (int64, error) {
		if owner != "orders" || typ != "send" || string(payload) != "null" {
			t.Errorf("insert args %q %q %s", owner, typ, payload)
		}
		close(entered)
		<-release
		return 42, nil
	})
	result := make(chan int64, 1)
	go func() {
		id, err := p.Publish(context.Background(), "send", nil, nil)
		if err != nil {
			t.Error(err)
		}
		result <- id
	}()
	<-entered
	select {
	case <-result:
		t.Fatal("Publish returned before insertion")
	default:
	}
	close(release)
	if id := <-result; id != 42 {
		t.Fatalf("id=%d", id)
	}
}
func TestPublishAsyncReturnsOnAcceptance(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	entered := make(chan struct{})
	release := make(chan struct{})
	inserted := make(chan struct{})
	go runPublisher(context.Background(), "owner", p, func(ctx context.Context, _, _ string, _ json.RawMessage, _ TaskOptions) (int64, error) {
		close(entered)
		<-release
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		close(inserted)
		return 1, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	if err := p.PublishAsync(ctx, "x", map[string]int{"x": 1}, nil); err != nil {
		t.Fatal(err)
	}
	cancel()
	<-entered
	close(release)
	<-inserted
}
func TestPublisherConcurrentResults(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	go runPublisher(context.Background(), "owner", p, func(_ context.Context, _, _ string, payload json.RawMessage, _ TaskOptions) (int64, error) {
		var id int64
		if _, err := fmt.Sscanf(string(payload), `{"id":%d}`, &id); err != nil {
			return 0, err
		}
		return id, nil
	})
	const n = 128
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 1; i <= n; i++ {
		i := i
		wg.Go(func() {
			id, err := p.Publish(context.Background(), "x", map[string]int{"id": i}, nil)
			if err != nil {
				errs <- err
			} else if id != int64(i) {
				errs <- fmt.Errorf("got id %d want %d", id, i)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestPublisherResponseChannels(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	for i := 0; i < 2; i++ {
		go func() { _, _ = p.Publish(context.Background(), "x", i, nil) }()
	}
	first, second := <-p.requests, <-p.requests
	if first.response == nil || second.response == nil || cap(first.response) != 1 || cap(second.response) != 1 || first.response == second.response {
		t.Fatal("confirmed responses must be distinct buffered channels")
	}
	first.response <- PublishResult{TaskID: 1}
	second.response <- PublishResult{TaskID: 2}
	async := make(chan error, 1)
	go func() { async <- p.PublishAsync(context.Background(), "x", nil, nil) }()
	req := <-p.requests
	if req.response != nil {
		t.Fatal("async response channel must be nil")
	}
	if err := <-async; err != nil {
		t.Fatal(err)
	}
}

func TestPublisherBackpressureCancellation(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	entered := make(chan struct{})
	release := make(chan struct{})
	go runPublisher(context.Background(), "owner", p, func(context.Context, string, string, json.RawMessage, TaskOptions) (int64, error) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
		return 1, nil
	})
	if err := p.PublishAsync(context.Background(), "x", nil, nil); err != nil {
		t.Fatal(err)
	}
	<-entered
	for i := 0; i < 64; i++ {
		if err := p.PublishAsync(context.Background(), "x", nil, nil); err != nil {
			t.Fatalf("enqueue %d: %v", i, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := p.PublishAsync(ctx, "x", nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("blocked send cancellation=%v", err)
	}
	close(release)
}

func TestPublisherStopAccountsForAdmittedSenders(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	var inserts atomic.Int64
	go runPublisher(context.Background(), "owner", p, func(context.Context, string, string, json.RawMessage, TaskOptions) (int64, error) {
		inserts.Add(1)
		return 1, nil
	})
	for i := 0; i < 128; i++ {
		if err := p.PublishAsync(context.Background(), "x", nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	p.stopAdmissions(ErrStopped)
	select {
	case <-p.drained:
	case <-time.After(time.Second):
		t.Fatal("admissions did not drain")
	}
	deadline := time.After(time.Second)
	for inserts.Load() != 128 {
		select {
		case <-deadline:
			t.Fatalf("inserted %d requests", inserts.Load())
		default:
			runtime.Gosched()
		}
	}
}

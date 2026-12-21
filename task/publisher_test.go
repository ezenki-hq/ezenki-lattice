package task

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func startPublisherLoop(t *testing.T, p *TaskPublisher, owner string, insert insertTaskFunc) <-chan struct{} {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = runPublisher(ctx, owner, p, insert) }()
	t.Cleanup(func() { p.stopAdmissions(ErrStopped); cancel(); <-done })
	return done
}

func TestPublisherInvalidReceiverAndInput(t *testing.T) {
	var zero *TaskPublisher
	if _, err := zero.Publish(context.Background(), "x", nil, nil); !errors.Is(err, ErrNotReady) {
		t.Fatalf("nil publisher error=%v", err)
	}
	var value TaskPublisher
	if _, err := value.Publish(context.Background(), "x", nil, nil); !errors.Is(err, ErrNotReady) {
		t.Fatalf("zero-value Publish error=%v", err)
	}
	if err := value.PublishAsync(context.Background(), "x", nil, nil); !errors.Is(err, ErrNotReady) {
		t.Fatalf("zero-value PublishAsync error=%v", err)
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
	if err := p.PublishAsync(ctx, "x", nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled pre-ready async error=%v", err)
	}
	p.stopAdmissions(ErrStopped)
	if err := p.PublishAsync(context.Background(), "x", nil, nil); !errors.Is(err, ErrStopped) {
		t.Fatalf("stopped async error=%v", err)
	}
}
func TestPublishWaitsForInsertOnly(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	entered := make(chan struct{})
	release := make(chan struct{})
	startPublisherLoop(t, p, "orders", func(_ context.Context, owner, typ string, payload json.RawMessage, _ TaskOptions) (int64, error) {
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
	startPublisherLoop(t, p, "owner", func(ctx context.Context, _, _ string, _ json.RawMessage, _ TaskOptions) (int64, error) {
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

func TestPublisherAsyncFailureLogAndContinuation(t *testing.T) {
	previous := log.Writer()
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })
	p := newTaskPublisher()
	p.markReady()
	want := errors.New("database unavailable")
	failed, next := make(chan struct{}), make(chan struct{})
	var calls atomic.Int64
	startPublisherLoop(t, p, "orders", func(context.Context, string, string, json.RawMessage, TaskOptions) (int64, error) {
		if calls.Add(1) == 1 {
			close(failed)
			return 0, want
		}
		close(next)
		return 2, nil
	})
	if err := p.PublishAsync(context.Background(), "send", map[string]string{"secret": "private-payload"}, nil); err != nil {
		t.Fatal(err)
	}
	<-failed
	if err := p.PublishAsync(context.Background(), "next", nil, nil); err != nil {
		t.Fatal(err)
	}
	<-next
	if got := logs.String(); !strings.Contains(got, `module="orders"`) || !strings.Contains(got, `type="send"`) || !strings.Contains(got, want.Error()) || strings.Contains(got, "private-payload") {
		t.Fatalf("unexpected async failure log %q", got)
	}
}

func TestPublisherConfirmedCommitCancellationIsNotRetried(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	committed, returnInsert := make(chan struct{}), make(chan struct{})
	var calls atomic.Int64
	startPublisherLoop(t, p, "orders", func(context.Context, string, string, json.RawMessage, TaskOptions) (int64, error) {
		if calls.Add(1) != 1 {
			return 0, errors.New("duplicate insertion")
		}
		close(committed)
		<-returnInsert
		return 99, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		id, err := p.Publish(ctx, "send", nil, nil)
		if err == nil && id != 99 {
			err = fmt.Errorf("unexpected task ID %d", id)
		}
		result <- err
	}()
	<-committed
	cancel()
	close(returnInsert)
	select {
	case err := <-result:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("confirmed publisher did not return")
	}
	if calls.Load() != 1 {
		t.Fatalf("insert calls=%d", calls.Load())
	}
}

func TestCancelledConfirmedRequestDoesNotFailDrain(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	entered := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- runPublisher(context.Background(), "orders", p, func(ctx context.Context, _, _ string, _ json.RawMessage, _ TaskOptions) (int64, error) {
			close(entered)
			<-ctx.Done()
			return 0, ctx.Err()
		})
	}()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { _, err := p.Publish(ctx, "send", nil, nil); result <- err }()
	<-entered
	p.stopAdmissions(ErrStopped)
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) && !errors.Is(err, ErrStopped) {
		t.Fatalf("Publish error=%v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("drain returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("publisher loop did not finish")
	}
}
func TestPublisherConcurrentResults(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	startPublisherLoop(t, p, "owner", func(_ context.Context, _, _ string, payload json.RawMessage, _ TaskOptions) (int64, error) {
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
	loopDone := startPublisherLoop(t, p, "owner", func(context.Context, string, string, json.RawMessage, TaskOptions) (int64, error) {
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
	p.stopAdmissions(ErrStopped)
	select {
	case <-loopDone:
	case <-time.After(time.Second):
		t.Fatal("loop did not exit")
	}
}

func TestPublisherStopAccountsForAdmittedSenders(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	var inserts atomic.Int64
	loopDone := startPublisherLoop(t, p, "owner", func(context.Context, string, string, json.RawMessage, TaskOptions) (int64, error) {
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
	select {
	case <-loopDone:
	case <-time.After(time.Second):
		t.Fatal("loop did not exit")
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

func TestPublisherStopRacesSaturatedSenders(t *testing.T) {
	p := newTaskPublisher()
	p.markReady()
	entered, release := make(chan struct{}), make(chan struct{})
	var inserts atomic.Int64
	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		_ = runPublisher(context.Background(), "owner", p, func(context.Context, string, string, json.RawMessage, TaskOptions) (int64, error) {
			if inserts.Add(1) == 1 {
				close(entered)
				<-release
			}
			return 1, nil
		})
	}()
	if err := p.PublishAsync(context.Background(), "x", nil, nil); err != nil {
		t.Fatal(err)
	}
	<-entered
	const n = 128
	results := make(chan error, n)
	started := make(chan struct{}, n)
	var senders sync.WaitGroup
	for i := 0; i < n; i++ {
		senders.Go(func() { started <- struct{}{}; results <- p.PublishAsync(context.Background(), "x", nil, nil) })
	}
	for i := 0; i < n; i++ {
		<-started
	}
	p.stopAdmissions(ErrStopped)
	close(release)
	senders.Wait()
	close(results)
	accepted := int64(1)
	for err := range results {
		if err == nil {
			accepted++
		} else if !errors.Is(err, ErrStopped) {
			t.Errorf("send error=%v", err)
		}
	}
	select {
	case <-loopDone:
	case <-time.After(time.Second):
		t.Fatal("publisher did not drain")
	}
	if got := inserts.Load(); got != accepted {
		t.Fatalf("inserted=%d accepted=%d", got, accepted)
	}
}

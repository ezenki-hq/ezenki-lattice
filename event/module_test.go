package event

import (
	"bytes"
	"context"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
)

type received struct {
	ctx   context.Context
	event Event
}

type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}
func (b *lockedBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.buffer.String() }

type testListener struct {
	sources     []string
	got         chan received
	gate        <-chan struct{}
	onEvent     func(context.Context, Event)
	sourceCalls atomic.Int32
}

func (l *testListener) GetEventSources() []string { l.sourceCalls.Add(1); return l.sources }
func (*testListener) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (l *testListener) HandleEvent(ctx context.Context, event Event) {
	if l.got != nil {
		l.got <- received{ctx: ctx, event: event}
	}
	if l.gate != nil {
		<-l.gate
	}
	if l.onEvent != nil {
		l.onEvent(ctx, event)
	}
}

type publisher struct {
	stop context.CancelFunc
	work func(context.Context, *core.ModuleManager, string) error
}

func (p *publisher) Run(ctx context.Context, manager *core.ModuleManager, key string) error {
	return p.work(ctx, manager, key)
}

func TestDiscoveryAndSourceSubscriptions(t *testing.T) {
	wildcard := &testListener{got: make(chan received, 4)}
	empty := &testListener{sources: []string{}, got: make(chan received, 4)}
	alpha := &testListener{sources: []string{"alpha"}, got: make(chan received, 4)}
	multipleSources := []string{"alpha", "beta", "alpha"}
	multiple := &testListener{sources: multipleSources, got: make(chan received, 4)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var provider EventProvider
	consumer := &publisher{stop: cancel}
	consumer.work = func(ctx context.Context, manager *core.ModuleManager, _ string) error {
		provider = manager.FindModules[EventProvider]()["events"]
		if provider == nil {
			return errMissingProvider
		}
		stamp := time.Now()
		provider.Publish(ctx, Event{Source: "alpha", Type: "one", Data: 1, Timestamp: stamp})
		<-alpha.got
		<-wildcard.got
		<-multiple.got
		multipleSources[0] = "changed"
		provider.Publish(ctx, Event{Source: "beta", Type: "two", Data: 2, Timestamp: stamp})
		<-multiple.got
		<-wildcard.got
		cancel()
		return nil
	}
	modules := map[string]core.Module{
		"events": eventModule(), "consumer": consumer,
		"wild": wildcard, "empty": empty, "alpha": alpha, "multiple": multiple,
	}
	if err := core.RunLattice(ctx, modules); err != nil {
		t.Fatal(err)
	}
	if len(empty.got) != 0 || len(alpha.got) != 0 || len(multiple.got) != 0 {
		t.Fatalf("unexpected deliveries: empty=%d alpha=%d multiple=%d", len(empty.got), len(alpha.got), len(multiple.got))
	}
	for name, listener := range map[string]*testListener{"wildcard": wildcard, "empty": empty, "alpha": alpha, "multiple": multiple} {
		if got := listener.sourceCalls.Load(); got != 1 {
			t.Errorf("%s subscription read %d times, want once", name, got)
		}
	}
}

var errMissingProvider = errors.New("event provider missing")

func eventModule() core.Module { return New() }

func TestPublishFanOutDoesNotWaitAndCarriesContext(t *testing.T) {
	gate := make(chan struct{})
	blocked := &testListener{sources: nil, got: make(chan received, 2), gate: gate}
	peer := &testListener{sources: []string{"source"}, got: make(chan received, 2)}
	ctx, cancel := context.WithCancel(context.WithValue(t.Context(), struct{}{}, "value"))
	defer cancel()
	publisherDone := make(chan struct{})
	publishedContext := make(chan context.Context, 1)
	consumer := &publisher{work: func(ctx context.Context, manager *core.ModuleManager, key string) error {
		provider := manager.FindModules[EventProvider]()["events"]
		if provider == nil {
			return errMissingProvider
		}
		provider.Publish(ctx, Event{Source: key, Type: "x"})
		publishedContext <- ctx
		close(publisherDone)
		<-ctx.Done()
		return nil
	}}
	go func() {
		_ = core.RunLattice(ctx, map[string]core.Module{"events": New(), "source": consumer, "blocked": blocked, "peer": peer})
	}()
	select {
	case <-publisherDone:
	case <-time.After(time.Second):
		t.Fatal("Publish blocked")
	}
	select {
	case got := <-peer.got:
		if got.ctx.Value(struct{}{}) != "value" {
			t.Fatal("context value was lost")
		}
	case <-time.After(time.Second):
		t.Fatal("peer listener was not invoked")
	}
	blockedEvent := <-blocked.got
	if blockedEvent.ctx != <-publishedContext {
		t.Fatal("original context identity was not preserved")
	}
	cancel()
	select {
	case <-blockedEvent.ctx.Done():
	default:
		t.Fatal("cancelled context was not propagated")
	}
	close(gate)
}

func TestConcurrentPublish(t *testing.T) {
	const count = 20
	var mu sync.Mutex
	seen := make(map[int]bool)
	ready := make(chan struct{}, count)
	release := make(chan struct{})
	listener := &testListener{sources: []string{"source"}, onEvent: func(_ context.Context, event Event) {
		id := event.Data.(int)
		mu.Lock()
		seen[id] = true
		mu.Unlock()
		ready <- struct{}{}
		<-release
	}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	consumer := &publisher{work: func(ctx context.Context, manager *core.ModuleManager, _ string) error {
		provider := manager.FindModules[EventProvider]()["events"]
		var publishers sync.WaitGroup
		for i := range count {
			publishers.Add(1)
			go func() { defer publishers.Done(); provider.Publish(ctx, Event{Source: "source", Data: i}) }()
		}
		for range count {
			<-ready
		}
		close(release)
		publishers.Wait()
		cancel()
		return nil
	}}
	if err := core.RunLattice(ctx, map[string]core.Module{"events": New(), "publisher": consumer, "listener": listener}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != count {
		t.Fatalf("received %d unique events, want %d", len(seen), count)
	}
}

func TestListenerPanicIsIsolated(t *testing.T) {
	var logs lockedBuffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })
	panicListener := &testListener{sources: []string{"source"}, onEvent: func(context.Context, Event) { panic("private payload") }}
	healthy := &testListener{sources: []string{"source"}, got: make(chan received, 2)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	consumer := &publisher{work: func(ctx context.Context, manager *core.ModuleManager, _ string) error {
		provider := manager.FindModules[EventProvider]()["events"]
		provider.Publish(ctx, Event{Source: "source", Type: "panic-type"})
		select {
		case <-healthy.got:
		case <-time.After(time.Second):
			return errors.New("healthy listener missed event")
		}
		deadline := time.After(time.Second)
		for !bytes.Contains([]byte(logs.String()), []byte(`listener="panic"`)) {
			select {
			case <-deadline:
				return errors.New("panic was not logged")
			default:
				time.Sleep(time.Millisecond)
			}
		}
		cancel()
		return nil
	}}
	if err := core.RunLattice(ctx, map[string]core.Module{"events": New(), "source": consumer, "panic": panicListener, "healthy": healthy}); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains([]byte(logs.String()), []byte("private payload")) || !bytes.Contains([]byte(logs.String()), []byte(`source="source" type="panic-type"`)) {
		t.Fatalf("unexpected panic log contents: %s", logs.String())
	}
}

func TestPublishWithoutMatchingListeners(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	consumer := &publisher{work: func(ctx context.Context, manager *core.ModuleManager, _ string) error {
		provider := manager.FindModules[EventProvider]()["events"]
		done := make(chan struct{})
		provider.Publish(ctx, Event{Source: "unmatched"})
		close(done)
		select {
		case <-done:
		case <-time.After(time.Second):
			return errors.New("Publish blocked")
		}
		cancel()
		return nil
	}}
	if err := core.RunLattice(ctx, map[string]core.Module{"events": New(), "consumer": consumer}); err != nil {
		t.Fatal(err)
	}
}

type selfPublishingListener struct {
	provider EventProvider
	got      chan Event
}

func (l *selfPublishingListener) GetEventSources() []string { return []string{"self"} }
func (l *selfPublishingListener) HandleEvent(ctx context.Context, e Event) {
	l.got <- e
	if e.Type == "first" {
		l.provider.Publish(ctx, Event{Source: "self", Type: "second"})
	}
}
func (l *selfPublishingListener) Run(ctx context.Context, manager *core.ModuleManager, key string) error {
	l.provider = manager.FindModules[EventProvider]()["events"]
	l.provider.Publish(ctx, Event{Source: key, Type: "first"})
	<-ctx.Done()
	return nil
}

func TestListenerReceivesOwnEventsAndRepublishes(t *testing.T) {
	listener := &selfPublishingListener{got: make(chan Event, 2)}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- core.RunLattice(ctx, map[string]core.Module{"events": New(), "self": listener}) }()
	first, second := <-listener.got, <-listener.got
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if first.Type != "first" || second.Type != "second" {
		t.Fatalf("received %q then %q", first.Type, second.Type)
	}
}

// Package event provides asynchronous in-process event delivery for Lattice modules.
package event

import (
	"context"
	"log"
	"sync/atomic"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
)

// Event is an immutable-after-publication event value. Data may contain any Go
// value. Publishers and listeners must not mutate payloads while they are shared.
type Event struct {
	Source    string
	Type      string
	Data      any
	Timestamp time.Time
}

// EventProvider publishes events asynchronously. Publish returns without
// waiting for dispatch or listeners, which may run concurrently.
type EventProvider interface {
	Publish(ctx context.Context, event Event)
}

// EventListener receives events from registered module keys. A nil source slice
// subscribes to all keys, an empty non-nil slice subscribes to none, and a
// populated slice subscribes to those keys. HandleEvent may be called
// concurrently, so implementations must synchronize their own shared state.
type EventListener interface {
	GetEventSources() []string
	HandleEvent(ctx context.Context, event Event)
}

type registration struct {
	key      string
	listener EventListener
}

type listenerRegistry struct {
	all     []registration
	sources map[string][]registration
}

type module struct {
	registry atomic.Pointer[listenerRegistry]
}

// New creates an Event module that discovers listeners during Setup.
func New() core.Module { return &module{} }

func (m *module) Setup(_ context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	listeners := manager.FindModules[EventListener]()
	registry := &listenerRegistry{sources: make(map[string][]registration)}
	for key, listener := range listeners {
		entry := registration{key: key, listener: listener}
		sources := listener.GetEventSources()
		if sources == nil {
			registry.all = append(registry.all, entry)
			continue
		}
		seen := make(map[string]struct{}, len(sources))
		for _, source := range sources {
			if _, exists := seen[source]; exists {
				continue
			}
			seen[source] = struct{}{}
			registry.sources[source] = append(registry.sources[source], entry)
		}
	}
	m.registry.Store(registry)
	return nil, nil
}

func (m *module) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

// Publish starts asynchronous dispatch and returns immediately. The original
// context and event value are passed to every matching listener.
func (m *module) Publish(ctx context.Context, event Event) {
	go m.dispatch(ctx, event)
}

func (m *module) dispatch(ctx context.Context, event Event) {
	registry := m.registry.Load()
	if registry == nil {
		return
	}
	listeners := registry.sources[event.Source]
	for _, listener := range registry.all {
		go invoke(ctx, event, listener)
	}
	for _, listener := range listeners {
		go invoke(ctx, event, listener)
	}
}

func invoke(ctx context.Context, event Event, listener registration) {
	defer func() {
		if recover() != nil {
			log.Printf("event listener panic: listener=%q source=%q type=%q", listener.key, event.Source, event.Type)
		}
	}()
	listener.listener.HandleEvent(ctx, event)
}

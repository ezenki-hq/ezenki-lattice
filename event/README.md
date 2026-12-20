# Lattice Event

Event is a lightweight in-process publisher for Lattice modules. It depends on Core and the Go standard library.

## Register, publish, and listen

Register the provider under a key. Modules discover it through `ModuleManager` and publish with their own registration key as `Source`.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/event"
)

type report struct{ Count int }

type publisher struct{}

func (*publisher) Run(ctx context.Context, manager *core.ModuleManager, key string) error {
	provider, ok := manager.FindModules[event.EventProvider]()["events"]
	if !ok {
		return errors.New("event provider is missing")
	}
	provider.Publish(ctx, event.Event{
		Source: key, Type: "report-ready", Data: report{Count: 3}, Timestamp: time.Now(),
	})
	return nil
}

type listener struct{ cancel context.CancelFunc }

func (*listener) GetEventSources() []string { return []string{"publisher"} }

func (l *listener) HandleEvent(_ context.Context, e event.Event) {
	if e.Type == "report-ready" {
		fmt.Println(e.Data.(report).Count)
		l.cancel()
	}
}

func (l *listener) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := core.RunLattice(ctx, map[string]core.Module{
		"events": event.New(), "publisher": &publisher{}, "listener": &listener{cancel: cancel},
	}); err != nil {
		log.Fatal(err)
	}
}
```

`Event` has `Source`, `Type`, `Data`, and `Timestamp` fields. `Data` accepts any Go value and is not serialized. Treat payloads as immutable after publication.

## Source subscriptions

Implement `EventListener` on a registered module. A nil `GetEventSources` result subscribes to every registered module key. An empty, non-nil slice subscribes to none. A populated slice subscribes to those keys, including the listener's own key. Event snapshots constructor-ready subscriptions during Setup. Event does not depend on its subscribers: all modules are registered before Setup starts, and Setup order is not dependency order. Event filters only by source. Listeners choose which event types to process. Delivery is process-local and events emitted by a one-shot initialization service are not replayed in runtime services.

## Context, concurrency, and delivery

Publish starts dispatch asynchronously and returns without waiting for listeners. Each matching listener runs in its own goroutine. Events may arrive concurrently and in any order. Event passes the original context unchanged, including its cancellation. The publisher chooses the context lifetime, and listeners should respect cancellation. Listeners are responsible for synchronizing their own state. Event does not wait for handlers during shutdown.

## Local development

Run `go test ./...` and `go test -race ./...` from this directory.

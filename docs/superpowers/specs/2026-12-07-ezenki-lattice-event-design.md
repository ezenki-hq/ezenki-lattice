# Ezenki Lattice Event design

Event gives modules a lightweight, in-process way to publish typed Go data to listeners registered in the same Lattice application. Delivery is asynchronous and depends only on the event's source key.

## Core lifecycle

`RunLattice` already creates the full registry before Setup and completes all Setup callbacks before Run. Both callback interfaces will take the registration key as a third argument, `Setup(ctx, manager, key)` and `Run(ctx, manager, key)`. The runner already has the map key at both call sites. Core, Data, and HTTP implementations, test fixtures, direct calls, and README examples will adopt the signatures. The Core API change also applies to modules implemented outside this repository. Core's registry and lifecycle behavior stay generic.

## Event module

`event/` will have its own Go 1.27 module with a sibling Core dependency, a README, and tests. `event.New() core.Module` follows HTTP's constructor convention. Consumers discover `EventProvider` through `manager.FindModules[event.EventProvider]()`. Event defines `Event`, `EventProvider`, and `EventListener` with the fields and signatures in the request.

## Registry approach

During Setup, Event calls `manager.FindModules[event.EventListener]()` and reads each listener's subscriptions once. The requested Setup-time discovery and source lookup call for a wildcard slice and a map from source key to listener registrations. A nil source slice adds the listener to the wildcard slice. An empty non-nil slice adds it nowhere. A per-listener set removes repeated source keys. Listeners declare their subscriptions using configuration available before Setup, so discovery works regardless of Setup order.

Setup publishes a complete immutable snapshot through an atomic pointer. This keeps discovery and dispatch safe even if another module obtains the provider while Setup is in progress. Applications begin publishing in Run, after the snapshot is ready. A dispatch that observes a missing snapshot has no listeners.

## Dispatch and lifecycle

Each Publish starts a dispatch goroutine, which looks up the source and wildcard groups and starts one goroutine per matching registration. Each handler receives the original context and Event value. The publisher owns the context lifetime, the payload is immutable after publication, and each listener owns synchronization for its state. A handler can receive its own events and publish more events. Event performs no serialization, event type filtering, ordering, or delivery coordination.

Recover inside each handler goroutine. Use the standard `log` package, consistent with the repository's logging examples, and report the listener key, source, and type. Leave both payloads and recovered values out of the log because a listener may panic with the payload itself. Run waits for cancellation and returns without joining event handlers.

## Verification

Test registration-key propagation across both lifecycle callbacks and discovery through the real Lattice runner. Cover subscription variants, duplicate keys, overlapping and recursive delivery, context identity and cancellation, panic isolation, and shutdown with an active handler. Use `testing/synctest` and channel barriers for deterministic asynchronous assertions. Run tests and the race detector in every project affected by the interface change.

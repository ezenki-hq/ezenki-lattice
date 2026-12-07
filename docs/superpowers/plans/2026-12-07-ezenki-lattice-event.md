# Ezenki Lattice Event Implementation Plan

> **For agentic workers.** In Luna, use `superpowers:executing-plans`, `superpowers:test-driven-development`, and `superpowers:verification-before-completion`. Track completed steps with the checkboxes and resume from the remaining steps after an interruption.

**Goal.** Deliver an independent in-process publish/subscribe Event module and give Lattice modules their registration keys during Setup and Run.

**Architecture.** Core passes through its existing registration keys. Event discovers listeners during Setup and atomically installs a read-only source index. Publish starts one dispatcher goroutine, which starts a separate goroutine for each matching listener.

**Tech stack.** Go 1.27.0 or later and the standard library plus Lattice Core. Go 1.27.3 is installed at `/usr/local/go/bin/go` in this environment.

**Spec.** [Ezenki Lattice Event design](../specs/2026-12-07-ezenki-lattice-event-design.md).

## Global constraints

- Use `github.com/ezenki-hq/ezenki-lattice/event`, `go 1.27.0`, `require github.com/ezenki-hq/ezenki-lattice/core v0.0.0`, and `replace github.com/ezenki-hq/ezenki-lattice/core => ../core`. Keep Core free of Event imports and event logic.
- Filter exclusively by `Event.Source`. Keep data opaque and pass the exact caller context. Preserve the requested fire-and-forget behavior with no queues, worker pools, persistence, retries, acknowledgments, ordering, or shutdown draining.
- Follow the Superpowers worktree workflow at execution and preserve the design, plan, and verified work in Git. Report the worktree merge status and offer the merge if work remains on the branch. Preserve the existing `.superpowers/` work.

## Review focus

- A callback receives its own registry key even if the same module instance has two registrations or a registration key is empty. Task 1 covers both.
- A listener's source configuration may be changed after Setup without changing delivery. Task 2 checks that dispatch uses a snapshot and does not call `GetEventSources` again.
- A dispatch concurrent with incomplete discovery sees no partially built registry. Task 2 holds discovery open and checks delivery before and after completion.
- A cancelled context still reaches each handler with its original identity and values. Task 2 covers cancellation before and after publication.
- Panicking with an event payload must leave the payload out of logs. Task 2 checks the diagnostic and a healthy listener's delivery, then publishes again to verify the module remains usable.

## Task 1 — Pass registered keys through the existing lifecycle

**Files.** Update `core/manager.go`, `core/lattice.go`, `core/setup_test.go`, `core/manager_test.go`, `core/lattice_test.go`, `core/README.md`, `data/module.go`, `data/module_test.go`, `data/integration_test.go`, `data/README.md`, `http/module.go`, `http/module_test.go`, `http/lifecycle_test.go`, and `http/README.md`.

**Public interfaces.** `Run(ctx context.Context, manager *ModuleManager, key string) error` and optional `Setup(ctx context.Context, manager *ModuleManager, key string) error`.

- [x] Write `TestRunLatticePassesRegistrationKeys` in `core/setup_test.go`. Use a fixture with the new signatures, registered under `""` and `"alias"` as the same instance. Assert that each callback receives both keys once and that the manager resolves each passed key to the fixture. Use channel synchronization or `testing/synctest` and preserve the existing lifecycle barrier assertions.
- [x] Run `(cd core && go test -count=1 -run '^TestRunLatticePassesRegistrationKeys$' ./...)`. The keyed fixture fails against the original `Module` interface as expected.
- [x] Add the third argument to the interfaces and pass the loop key at both call sites. Update production modules, all affected fixtures and direct calls, and existing README signatures. Explain the key in the Core README. Keep setup ordering, context, cancellation, errors, and HTTP and Data behavior as before.
- [x] Run `go test -count=1 ./...` from `core/`, `data/`, and `http/`. All pass.

## Task 2 — Implement Event through the real Lattice runner

**Files.** Create `event/go.mod`, `event/module.go`, and `event/module_test.go`.

**Public interfaces.** Define `Event{Source string, Type string, Data any, Timestamp time.Time}`, `EventProvider` with `Publish(ctx context.Context, event Event)`, and `EventListener` with `GetEventSources() []string` and `HandleEvent(ctx context.Context, event Event)`. Expose `New() core.Module`. The returned module satisfies `core.SetupModule` and `EventProvider`.

- [x] Create `event/go.mod`. Write behavior tests using `core.RunLattice` and channel barriers for discovery and lifecycle. Delivery assertions do not depend on callback order.
  - `TestDiscoveryAndSourceSubscriptions` discovers the provider under a custom key. Register a nil wildcard, a non-nil empty slice, a single-source listener, and a listener with `[]string{"alpha", "beta", "alpha"}`. Send `alpha`, `beta`, and `other` events, including two different types from `alpha`. Assert exact recipients, one copy per matching listener, original typed data and timestamp, subscriptions read once during Setup, and an unchanged registry after modifying the original subscription slice between publications. Include a listener whose own Setup has not completed when inspected, either by an explicit Event Setup with a captured real manager or by omitting the listener's optional Setup entirely and covering its late initialization in Run.
  - `TestPublishWithoutMatchingListeners` sends an event with no wildcard and no source match and verifies that Publish returns and no handler is called.
  - `TestPublishAndDispatchDoNotWait` blocks one handler and checks that the publisher returns, a peer listener completes, and Core can shut down while the handler is still blocked. Verify Event Run itself stays active until cancelled and returns nil. Release all gates before leaving the test bubble.
  - `TestConcurrentPublish` starts concurrent publishers with distinct event IDs and a shared listener. Hold at least two handler invocations open at once and assert all IDs arrive exactly once after releasing them.
  - `TestOriginalContextAndCancellation` checks identity, context values, and observable cancellation while a handler waits. Publish once more with an already-cancelled context and verify it is still delivered intact.
  - `TestListenerCanHandleOwnEventsAndRepublish` has a module publish under its Run key, subscribe to that key, and publish a second event from its handler. Assert receipt of both events by a second listener and the correct context on both deliveries. Gate republishing on the original event type to terminate the chain.
  - `TestListenerPanicIsIsolated` panics with a sentinel payload, verifies the log identifies the listener, source, and type without the sentinel, and checks delivery to a healthy listener during and after the panic. Restore the standard logger output in cleanup and do not run this test in parallel with tests that change it.
  - `TestPublishDuringSetupUsesCompleteSnapshot` captures the provider through the manager, holds a `GetEventSources` callback in Setup, and exercises Publish before and after releasing it. Assert the dispatch completes without partial delivery and that the next publication after Setup reaches the listener.
- [x] Run `(cd event && go test -count=1 ./...)`. The initial run fails on missing public symbols as expected.
- [x] Implement `New`, lifecycle methods, and dispatch in `event/module.go`. Setup discovers listeners and builds wildcard and source-key indexes, deduplicates each listener's source keys, and atomically stores an immutable snapshot. Publish starts asynchronous dispatch. Dispatch starts one goroutine per matching registration, recovers listener panics, and logs listener key, source, and type only. Run waits for context cancellation. Public Go doc describes subscription, immutable payload, and concurrency behavior.
- [x] Run Event tests and race tests. They pass, including 20 race-detector repetitions.

## Task 3 — Document usage and verify the full change

**Files.** Create `event/README.md`, update root `README.md`, and record completion in this plan.

- [x] Document registration, provider discovery, a runnable publisher and listener example, source subscriptions, context, immutability, concurrency, fire-and-forget delivery, and shutdown behavior. Link Event from the root README.
- [x] Build and run the README example in a temporary application module with local replacements. It prints the delivered typed payload and exits.
- [x] In all four modules, run tests, race tests, and vet. Event also passes `go mod tidy -diff` and 20 race-detector repetitions. Go formatting and `git diff --check` are clean. Core's dependency list contains no Event package.
- [x] Compare the implementation against the complete plan and original request. The whole-change review was performed by the implementer because multi-agent delegation is unavailable in this session. The feature worktree remains unmerged.

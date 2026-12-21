# Ezenki Lattice Schedule design

Status: approved by the user on 2026-12-21. Planning uses Sol; implementation starts after implementation-plan review and the user's switch to Luna.

## Intent and scope

Provide lightweight, in-process scheduling for statically registered application actions. Actions own all scheduled behavior, including publication, database access, and any interaction with other modules. Schedule has no dependencies on peer Lattice modules and no Task integration.

The module supports both single-service and multi-service architectures. A service includes Schedule only when needed. Identical schedules in multiple running services execute independently in every service. There is no distributed coordination.

## Architecture and approaches

Use one scheduling goroutine per registration and a separate goroutine per invocation. This directly implements the requested architecture and permits unlimited overlap. A centralized queue, polling loop, worker pool, or third-party cron runner would conflict with the required execution model. Use a third-party library solely to parse cron expressions and calculate their next occurrence.

Follow the repository's independent-project convention: `schedule/` has its own Go 1.27 module, README, and tests, with a local Core replacement. No changes to Core or peer module APIs are needed. Core makes every module visible before Setup, completes every Setup before Run, and starts Run callbacks concurrently. Dependency declarations do not establish Setup or Run ordering.

## Public API

```go
type Action interface {
    Invoke()
}

type Interval interface {
    Next(after time.Time) *time.Time
}

type ScheduledAction interface {
    Action
    Interval
}

type Module interface {
    core.SetupModule
    core.InitializeModule
    core.RunModule
    RegisterInterval(interval time.Duration, action Action) error
    RegisterCron(expression string, action Action) error
    Register(action ScheduledAction) error
}

func New() Module
```

Keep the concrete module and built-in scheduled-action wrappers private. No configuration or enable/disable setting is needed. `New` cannot fail.

## Registration and lifecycle

- Registration is static and allowed from construction until Run begins, typically during another module's Setup.
- A mutex protects registrations and the transition into Run. Mark the instance as having run and take its registration snapshot under the same lock. Registrations after startup or after shutdown fail. A second Run on the same instance also fails; construct a fresh instance for another service run.
- Reject nil actions, including interface values containing typed nils. Reject zero/negative durations and invalid cron expressions. Allow repeated registration of the same action; each successful registration creates an independent scheduling loop.
- `RegisterInterval` and `RegisterCron` construct private `ScheduledAction` wrappers and call `Register` for the common admission mechanism.
- Setup returns no dependencies and does not clear registrations. Initialize performs no work and does not clear registrations. Registration does not depend on whether Schedule's Setup has already run.
- A registering module discovers Schedule through `ModuleManager` and returns its actual registration key as a dependency.
- StandardStrategy and RunOnlyStrategy execute schedules. InitializeOnlyStrategy never starts scheduling goroutines.

## Built-in intervals and cron

The duration wrapper calculates `after.UTC().Add(interval)`. Its first invocation is one full interval after Run starts; it does not execute immediately by default. Each subsequent calculation uses fresh current time, not the previous deadline or invocation completion.

Use `github.com/robfig/cron/v3` v3.0.1 with `cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)`. Accept exactly five fields, rejecting descriptors, seconds/year fields, and `TZ=`/`CRON_TZ=` prefixes before parsing. Evaluate with UTC input; do not change `time.Local`. Use only the parsed schedule's Next method, never the library's scheduler. Convert a zero-time result from the cron library to nil, avoiding an immediate-execution loop when no occurrence can be found. Document the library's bounded search behavior for such schedules.

Parser source: https://github.com/robfig/cron/blob/v3.0.1/parser.go; occurrence calculation: https://github.com/robfig/cron/blob/v3.0.1/spec.go.

## Execution and concurrency

For each registration, launch an independent scheduling loop. At each iteration, check cancellation, call `Next(time.Now().UTC())`, and exit if it returns nil. Recheck cancellation after Next. If the returned timestamp is in the future, wait using a timer with a select on `ctx.Done()`; stop the timer when cancelling the wait. If it is due or past, proceed immediately. Recheck cancellation before launching a tracked invocation goroutine and again in that goroutine before calling Invoke. Then calculate the next occurrence without waiting for the invocation.

A non-nil zero timestamp from a custom action is a past timestamp and means immediate execution. Custom actions may intentionally return other past timestamps. They must advance their own scheduling state appropriately; repeatedly returning past timestamps deliberately schedules rapid overlapping invocations.

Next and Invoke may execute concurrently. Multiple registrations may also call Next concurrently on the same action. Custom implementations own synchronization of shared state. Next must return promptly because its interface has no context or cancellation mechanism. Follow ordinary Go panic behavior; no panic recovery or retry subsystem is added.

## Graceful shutdown

Cancellation stops timer waits and further dispatch. Already admitted invocation goroutines may be running and finish naturally. Use separate wait groups for scheduling loops and invocations: wait for all scheduling loops before waiting for invocations, ensuring no new invocation can be added while the final invocation join begins. Return nil for normal shutdown.

Run waits for context cancellation even with zero registrations or after every custom schedule has returned nil. A pre-cancelled Run starts no invocations and still closes registration. Invoke receives no context and has no scheduler-imposed timeout. Actions that never return can prevent graceful shutdown; blocked Next implementations can also prevent their scheduling goroutines from exiting.

## Documentation and verification

Document the public API, validation, UTC-only five-field cron, lifecycle, registration dependency declarations, concurrency ownership, no missed-execution replay, and shutdown guarantees/limitations. Include compile-checked examples for duration, cron, custom schedules, one-time and finite schedules, immediate-then-recurring behavior, and registration from another module during Setup. Explain service-local execution and all three Core lifecycle strategies.

Tests cover invalid/nil registrations, duplicate registrations, closed registration, UTC and occurrence calculations, future/equal/past timestamps, nil termination, independent loops and overlapping invocations, cancellation during Next/timer/dispatch boundaries, natural invocation joining, and Core lifecycle integration. Prefer `testing/synctest` and explicit channels to wall-clock sleeps. Run Schedule tests and race detection, vet, module-tidy checks, and Core regression checks before completion.

## Non-goals

No dynamic registration/deregistration, individual cancellation, action context, execution timeout, retry, concurrency limit, distributed lock, persistence, Task integration, HTTP endpoint, administrative interface, root Go module, or root workspace.

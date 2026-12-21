# Schedule

Schedule is a lightweight in-process scheduler for statically registered actions. It supports duration intervals, standard five-field cron expressions, and custom `ScheduledAction` implementations. Scheduled actions own their behavior: publishing tasks, database operations, and interaction with other modules belong in the action.

## Install

```sh
go get github.com/ezenki-hq/ezenki-lattice/schedule
```

Schedule depends only on Lattice Core and `github.com/robfig/cron/v3` for cron parsing and occurrence calculation. It does not use the cron library's scheduler and has no dependency on Task or any other Lattice module.

## Public API

```go
type Action interface { Invoke() }
type Interval interface { Next(after time.Time) *time.Time }
type ScheduledAction interface { Action; Interval }

type Module interface {
    core.SetupModule
    core.InitializeModule
    core.RunModule
    RegisterInterval(time.Duration, Action) error
    RegisterCron(string, Action) error
    Register(ScheduledAction) error
}
func New() Module
```

`Next` returns a future timestamp, a timestamp at or before now for immediate execution, or nil to permanently terminate that registration. A custom action may return a zero `time.Time`; because it is non-nil, that means immediate execution. If a custom schedule repeatedly returns a past time, it intentionally starts invocations as fast as possible.

`RegisterInterval` rejects zero or negative durations and nil actions. Its first invocation occurs one full interval after Run starts. `RegisterCron` accepts standard five-field expressions in minute, hour, day-of-month, month, day-of-week order. It rejects timezone prefixes (`TZ=` and `CRON_TZ=`), descriptors such as `@daily`, and expressions with any field count other than five. Cron is evaluated in UTC. The parser returns no next time when it cannot find an occurrence within its bounded search horizon; Schedule converts that result to nil and ends the registration.

`Register` accepts custom implementations. All registration functions share the same registration store. Typed nil actions are rejected. Registering the same action more than once is allowed and creates one independent scheduling loop for each registration.

## Examples

Duration scheduling:

```go
scheduleModule := schedule.New()
if err := scheduleModule.RegisterInterval(time.Minute, actionFunc(func() {
    publisher.PublishHeartbeat()
})); err != nil {
    return err
}
```

Cron scheduling:

```go
if err := scheduleModule.RegisterCron("0 9 * * MON-FRI", actionFunc(func() {
    reports.PublishDailySummary()
})); err != nil {
    return err
}
```

Custom schedule:

```go
type cleanup struct { runs int }
func (a *cleanup) Invoke() { performCleanup() }
func (a *cleanup) Next(after time.Time) *time.Time {
    if a.runs >= 3 { return nil }
    a.runs++
    next := after.Add(time.Hour)
    return &next
}
```

A one-time schedule returns its due time once and nil thereafter. A finite schedule tracks its remaining number of occurrences in `Next`. For immediate execution followed by recurring execution, return `&after` on the first `Next` call and a future timestamp on later calls. Advance state in `Next` before returning if `Next` and `Invoke` share state, because those methods may overlap. Full compile-checked examples are in `examples_test.go`.

## Lattice lifecycle

Create a fresh module per service and include it in that service's module map:

```go
modules := map[string]core.Module{
    "schedule": schedule.New(),
    "orders":  ordersModule,
}
return core.RunLattice(ctx, modules)
```

Modules registering actions during Setup should discover the Schedule module and return its actual module key as a dependency. Core makes all modules discoverable before Setup, so registration does not depend on Setup order. Schedule Setup and Initialize do no work and do not clear registrations.

StandardStrategy and RunOnlyStrategy start schedules during Run. InitializeOnlyStrategy does not call Run and therefore does not execute schedules. Services that do not need scheduling can omit the module. If identical schedules are included in multiple running services, each service executes them independently; Schedule provides no distributed coordination or locking.

## Concurrency and shutdown

Run starts one scheduling goroutine for each registration. Each loop calls `Next` with the current UTC time, waits on a cancellable timer for future deadlines, launches `Invoke` in a separate goroutine, and immediately calculates the next occurrence without waiting for the invocation. Missed duration or cron occurrences are not replayed: built-in schedules calculate from the current time.

Invocations may overlap. `Next` may run concurrently with `Invoke`, and multiple registrations of the same action may call `Next` concurrently. Custom actions must protect shared state and should return promptly from `Next`, which has no cancellation context. `Invoke` receives no context, timeout, or individual cancellation. Panics follow normal Go behavior; Schedule adds no recovery or retry.

When the Lattice Run context is cancelled, Schedule stops timer waits and prevents further dispatch, waits for all scheduling loops to exit, then waits for active invocations to finish naturally. Run stays active until cancellation even if no schedules are registered or all schedules return nil. An action that never returns, or a blocked custom `Next`, may prevent graceful shutdown.

## Testing

From this directory, run:

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
go mod tidy -diff
```

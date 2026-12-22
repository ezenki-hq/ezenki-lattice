# Lattice Task

Task persists module-owned tasks through the Data module and executes them in any listening service that registered the owning provider. PostgreSQL services share claims through `FOR UPDATE SKIP LOCKED` and wake listeners with transactional `LISTEN`/`NOTIFY`. SQLite uses atomic update-returning claims and periodic polling. Task never opens or closes the application's database pool.

## Registration and lifecycle

Create Data with the application's GORM database, register Data and Task in every role, and register providers under stable module keys:

```go
store, err := data.New(db)
if err != nil { return err }
tasks, err := task.New(task.Config{Listen: true})
if err != nil { return err }
err = core.RunLattice(ctx, map[string]core.Module{
    "data": store, "task": tasks, "orders": orders,
})
```

Task depends on exactly one Data module and registers its private task model during Setup. Data migrates it during Initialize. Use `core.InitializeOnlyStrategy` once before run-only services on first deploy and schema changes. Use `core.RunOnlyStrategy` for runtime publisher and executor services. A publisher-only process sets `Listen:false` (the default); an executor sets `Listen:true`. Each process registers only the provider keys it owns. Stable keys determine routing. A single service can use StandardStrategy and listen.

## Provider and publishing

Implement `task.TaskProvider`. Keep the publisher assigned to the owning provider and expose application methods so other modules cannot choose a destination:

```go
type ordersModule struct { publisher *task.TaskPublisher }
func (m *ordersModule) RegisterTasks(p *task.TaskPublisher) { m.publisher = p }
func (m *ordersModule) ProcessTask(ctx context.Context, t task.Task) error {
    var payload struct { OrderID string `json:"order_id"` }
    if err := json.Unmarshal(t.Payload, &payload); err != nil { return err }
    return sendOrder(ctx, payload.OrderID)
}
func (m *ordersModule) Submit(ctx context.Context, id string) error {
    _, err := m.publisher.Publish(ctx, "order.created", map[string]string{"order_id": id}, nil)
    return err
}
```

`Publish` waits for database insertion and returns the task ID; it does not wait for execution. `PublishAsync` returns when a snapshotted request enters the bounded in-memory channel; a later insert failure is logged. `PublishTx` inserts through a caller-owned live GORM transaction and returns before the caller commits. The caller owns commit or rollback; application data and its task become visible together only after commit. Do not wait for ordinary `Publish` while holding the only available database connection inside a transaction.

Handlers have at-least-once execution semantics. A handler can run again after returning an error, losing its service, or losing its lease. Make external effects idempotent using a task ID or business idempotency key, observe context cancellation, and return errors for failed work. A lease is renewed automatically and is not a task timeout. If the service loses ownership, Task cancels the handler and discards its result; cancellation is cooperative, so handlers must stop promptly.

## Options and configuration

```go
opts := &task.TaskOptions{
    ScheduledAt: time.Now().Add(time.Minute), // delayed first execution
    MaxAttempts: 5,                            // zero means unlimited
    RetryDelays: []time.Duration{10*time.Second, time.Minute},
}
id, err := orders.publisher.Publish(ctx, "order.created", payload, opts)
```

The initial execution is attempt 1 and is not a retry. `MaxAttempts:1` executes once. Empty retry delays use 30 seconds; after the configured list ends, Task repeats the last delay. Priority defaults to 1 (highest) and accepts 1 through 4.

`task.Config` supports Task-wide `MaxConcurrentTasks` (zero uses `runtime.GOMAXPROCS(0)`), `LeaseDuration` (60s), `HeartbeatInterval` (15s), `RecoveryInterval` (15s), `PollInterval` (1s), `ShutdownTimeout` (30s), and separate `CompletedRetention` and `FailedRetention`. Retention is disabled when unset, preserving task records indefinitely. No per-module concurrency limit is applied.

During graceful shutdown, Task stops claiming, drains accepted publications, and lets active handlers finish while renewing their leases. At the shutdown deadline it cancels handler contexts and leaves unfinished tasks for lease recovery. A Go handler that ignores cancellation can delay service shutdown.

## Database behavior

Data owns atomic updates, database timestamps, and notification transport. PostgreSQL uses a dedicated borrowed connection from the application's pool for LISTEN; allow pool capacity for that connection and regular work. PostgreSQL notifications are transaction-bound wake-up signals. Polling remains the source of truth and discovers delayed tasks, retries, reconnects, and missed notifications.

SQLite has no cross-process notification mechanism, so Task polls. For file-backed multi-process use, configure SQLite locking settings such as WAL and a busy timeout in the application DSN. Separate hosts need a shared database supported by the application and Data. Task does not change pool settings.

## Deployment example and tests

`examples/deployment` demonstrates `single`, `initialize`, `publisher`, and `executor` roles with SQLite or PostgreSQL. The application opens and closes the database.

```sh
go test ./...
go test -race ./...
go vet ./...
./scripts/test-postgres.sh -count=1
./scripts/test-postgres.sh -race -count=1
```

The PostgreSQL script runs Data and Task tests against a disposable PostgreSQL 18 container. `LATTICE_TASK_POSTGRES_URL` can target an existing test database; `LATTICE_TASK_REQUIRE_POSTGRES=1` fails when it is missing.

See [Lattice architecture](../docs/architectures.md) for lifecycle strategy guidance.

## Health check

The Task module implements the structural Lattice health interface. It reports healthy only while its Run lifecycle is active and its Data-managed task table is readable. Publisher-only services use the same signal; notification fallback to polling remains healthy. The probe performs a bounded read and does not publish, claim, execute, recover, clean up, or migrate tasks. Health checks are on demand through the separate Health module.

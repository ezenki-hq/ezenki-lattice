# Lattice Task

Task persists module-owned work with River and dispatches it to task providers registered in the current Lattice process. It is an independent Go project (`go 1.27`) depending on Core, Data, River v0.51.3, and River's matching database/sql and SQLite drivers.

## Installation and registration

From an application module, add Task and its Lattice dependencies. For a local checkout:

```go
require (
    github.com/ezenki-hq/ezenki-lattice/core v0.0.0
    github.com/ezenki-hq/ezenki-lattice/data v0.0.0
    github.com/ezenki-hq/ezenki-lattice/task v0.0.0
)
replace github.com/ezenki-hq/ezenki-lattice/core => ../ezenki-lattice/core
replace github.com/ezenki-hq/ezenki-lattice/data => ../ezenki-lattice/data
replace github.com/ezenki-hq/ezenki-lattice/task => ../ezenki-lattice/task
```

Create Data with the application's GORM database, create Task with listening configured per process, and register each under a stable key:

```go
store, _ := data.New(db)
tasks, _ := task.New(task.Config{Listen: true})
orders := newOrdersModule()
modules := map[string]core.Module{"data": store, "task": tasks, "orders": orders}
err := core.RunLattice(ctx, modules)
```

`Listen` defaults to false. Task requires exactly one Data module. It borrows Data's pool and never closes or reconfigures it. Setup discovers providers, assigns a dedicated publisher to each, and depends on Data. Initialize applies River migrations. Run starts publication loops and optionally task execution. Setup and Run do not migrate tables.

## Implement a provider

A provider registers its assigned publisher and handles tasks for the exact module key under which it was registered:

```go
type ordersModule struct { publisher *task.TaskPublisher }
func (m *ordersModule) RegisterTasks(p *task.TaskPublisher) { m.publisher = p }
func (m *ordersModule) ProcessTask(ctx context.Context, t task.Task) error {
    var args struct { OrderID string `json:"order_id"` }
    if err := json.Unmarshal(t.Payload, &args); err != nil { return err }
    return sendOrder(ctx, args.OrderID)
}
func (m *ordersModule) Submit(ctx context.Context, id string) error {
    _, err := m.publisher.Publish(ctx, "order.created", map[string]string{"order_id": id}, nil)
    return err
}
```

Implement `task.TaskProvider`. Keep the publisher received in `RegisterTasks` inside its owning module. Another module initiates work by calling a public function such as `orders.Submit`; it cannot select a different owner. Task types are case-sensitive and unique within that owner only. `Task` provides persisted ID, module key, type, and JSON payload.

Handlers can run repeatedly after failures or a process interruption. Make external effects idempotent, use the task ID or a business idempotency key, observe context cancellation, and return failures to River. River retries and records execution state; Task does not promise exactly-once execution.

## Publishing semantics and options

`Publish(ctx, type, payload, options)` validates and snapshots JSON, then waits for River to confirm database persistence. It returns the persisted ID or insertion error; it never waits for execution. A cancellation racing a database commit can return a context error even if the row was committed, so callers should not automatically retry uncertain confirmed inserts without application idempotency.

`PublishAsync` returns after its request is accepted into that module's internal bounded channel. It does not mean River persisted the task. After acceptance it no longer uses the request context. A later insertion failure is logged with module and type. Shutdown drains accepted requests within its configured grace period and logs async requests that cannot persist.

Every confirmed request has its own capacity-one response channel; asynchronous requests have none. Each provider has one publisher goroutine and a fixed 64-request channel. If full, publication waits for capacity or caller cancellation. Publishers wait for Task Run readiness when Lattice starts modules concurrently. Publish from Run or later request handling, not from Setup, Initialize, or `RegisterTasks`.

`TaskOptions` maps to River insertion options:

```go
opts := &task.TaskOptions{ScheduledAt: time.Now().Add(time.Minute), MaxAttempts: 5, Priority: 2}
id, err := orders.publisher.Publish(ctx, "order.created", payload, opts)
```

Zero values retain River defaults: immediate availability, 25 attempts, and priority 1. Maximum attempts accepts 1–32767; priority accepts 1–4 (1 is highest). Omitted or zero means River default. A past scheduled time can run immediately. Scheduling, retries, queue claiming, and execution are handled by River.

## Deployment

Single-service applications use StandardStrategy: Data and Task initialize, then the process publishes and executes. The [deployment example](examples/deployment) demonstrates `-role=single`.

For multiple services, run initialization once with `core.InitializeOnlyStrategy` and register Data and Task. A publisher process uses `core.RunOnlyStrategy`, `Listen:false`, and registers the owning provider under the same key as executors. An executor uses `core.RunOnlyStrategy`, `Listen:true`, and registers the modules it handles. Multiple services can publish to the same River database; an executor only consumes queues for locally registered providers. Stable module registration keys are part of queue routing. Renaming a key leaves old jobs on its former queue.

The example supports `-role=initialize|publisher|executor`, `-database=sqlite|postgres`, `-dsn=...`, and `-async`. Configure and close the application database outside Task. Run initialization successfully before runtime services and provide schema migration permissions there. Runtime processes need access to River tables.

PostgreSQL uses River's database/sql driver in polling mode, so cross-process pickup may wait for River's poll interval. SQLite is experimental upstream and requires SQLite 3.45 or newer for JSONB features. For a simple SQLite pool, configure WAL, foreign keys, and a busy timeout in the DSN and use one open connection; Task will not mutate shared pool settings. Use a file-backed database on a filesystem with SQLite locking for local multi-process deployments. It is not a network database for separate hosts. Do not wait on a confirmed publish while holding the only SQLite connection in a transaction.

## Tests

```sh
go test ./...
go test -race ./...
go vet ./...
./scripts/test-postgres.sh -count=1
./scripts/test-postgres.sh -race -count=1
```

PostgreSQL tests start a disposable PostgreSQL 18 container. The Go integration test can also use `LATTICE_TASK_POSTGRES_URL`; setting `LATTICE_TASK_REQUIRE_POSTGRES=1` makes a missing URL fail instead of skip.

## Inspecting Lattice with jCodeMunch

Developers and coding agents can inspect the framework version used by an application by checking out that Ezenki Lattice revision and indexing the local repository root. With jCodeMunch, discover the local repo ID from the `index_folder` result; do not assume the ID used in another session. For example, discover `index_folder` with `menu`/`route`, then dispatch it with its absolute checkout path and incremental mode (`allow_state_change: true` in the tool envelope). Use the returned repo ID with `route` to map a question to an action, `get_ranked_context` for architecture or symbol context, and `get_file_content` for source verification. Reindex incrementally after changing branches or source files; refresh stale index results against the checkout itself. Core and each module are independent projects, so inspect `core/manager.go`, lifecycle strategies, `data/module.go`, and the relevant module package together. Indexing does not download or install Go dependencies.

For River behavior, first resolve the dependency selected by this module with `go list -m -f '{{.Dir}}' github.com/riverqueue/river`, then index that resolved directory with jCodeMunch and use its returned repo ID. This keeps source investigation aligned with the actual pinned River version.

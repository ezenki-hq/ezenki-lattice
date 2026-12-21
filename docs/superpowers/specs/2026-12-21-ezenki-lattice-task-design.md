# Ezenki Lattice Task module

Status: approved by the user in Sol on 2026-12-21. Database approach and proposed defaults are approved. Implementation-plan review and the user's switch to Luna precede product implementation.

## Intent and scope

Add an isolated `task/` Go project that persists application tasks through River, receives them through module-specific queues, and dispatches them to registered Lattice modules. Application modules retain an assigned publisher and implement ordinary Go task handlers; River stays internal. Support PostgreSQL and SQLite, publishing-only processes, and the existing single-service and initialization/runtime deployment strategies.

Use Go 1.27, Core, Data, and River v0.51.3 with matching River driver versions. Follow sibling `go.mod` files with local replacements for Core and Data, a README, and unit/integration tests. Do not add a root Go module or workspace. Existing Core and Data public APIs need no changes.

No custom execution scheduler, concurrency manager, module-specific concurrency settings, task-type registry, cross-module publishing API, transaction/outbox API, cron functionality, or new database abstraction. River owns execution, retries, scheduled availability, priority, and job state. Async acceptance remains an in-memory operation; it is not a durability promise.

## Approaches and decisions

1. **Reuse Data's database, selected by the user.** Discover exactly one Data module and borrow its GORM database's underlying `*sql.DB`. Select River's `riverdatabasesql` driver for PostgreSQL and `riversqlite` for SQLite. PostgreSQL uses River's own polling support without a second pgx pool. This follows existing Lattice connection ownership and dependency conventions.
2. **Own independent Task connections, not selected.** Separate connection settings could permit a separate task database and PostgreSQL notification listener, but introduce configuration and pool ownership beyond the requested integration.

Use one private River job kind (`lattice_task`) carrying the owning module key, task type, and JSON payload. A single private River worker dispatches to discovered providers. Every provider has its own queue, publisher, and publishing goroutine. Separate per-provider River worker implementations would duplicate dispatch and expose unnecessary registration machinery.

The approved defaults are: listening is opt-in, request channels have a fixed capacity of 64, shutdown has a configurable 30-second default grace period, and River queues all receive the same fixed internal `MaxWorkers: 100`. River requires a positive explicit queue worker count and has no default for it. This is ordinary River configuration with no per-module knobs or additional execution goroutines.

## Public API

```go
type Config struct {
    Listen          bool
    ShutdownTimeout time.Duration // zero means 30 seconds; negative is invalid
}

type Module interface {
    core.SetupModule
    core.InitializeModule
    core.RunModule
}

func New(config Config) (Module, error)

type TaskProvider interface {
    RegisterTasks(publisher *TaskPublisher)
    ProcessTask(ctx context.Context, task Task) error
}

type Task struct {
    ID      int64
    Module  string
    Type    string
    Payload json.RawMessage
}

type TaskOptions struct {
    ScheduledAt time.Time
    MaxAttempts int
    Priority    int
}

type PublishResult struct {
    TaskID int64
    Error  error
}

type TaskPublisher struct { /* private fields only */ }

func (p *TaskPublisher) Publish(ctx context.Context, taskType string,
    payload any, options *TaskOptions) (int64, error)
func (p *TaskPublisher) PublishAsync(ctx context.Context, taskType string,
    payload any, options *TaskOptions) error
```

No public signature contains River types. Publishers are assigned only by Task Setup; there is no exported constructor or module selector. Zero-value publishers fail safely with `ErrNotReady`. A provider retains its pointer and must not copy its publisher or share it as a cross-module publishing capability. Other modules call that provider's public business methods, which publish through its retained publisher.

`RegisterTasks` only receives and stores the assigned publisher. No task types need pre-registration; a provider handles its own type strings in `ProcessTask`. Provider registration must be constructor-ready and cannot rely on its own Setup already having run. Providers may implement any additional lifecycle interfaces and manage their own synchronization for concurrent handlers.

Export focused sentinel errors for invalid input, unassigned/unprepared publishers, and stopped publishers, using sibling module error conventions. Wrap underlying failures with `%w`. A valid assigned publisher waits for Task runtime readiness using the calling context, allowing other modules' concurrent Run startup to publish immediately. Publishing belongs in Run or later request handling, not Setup/Initialize or `RegisterTasks`: those stages precede publishing goroutines. No publishing goroutine starts in Setup or Initialize.

## Setup and dependency graph

1. Validate the context and lifecycle state. Discover exactly one `data.Module`; reject missing/ambiguous Data providers, unsupported dialects, unusable pools, and multiple registrations of concrete Task module instances. Do not use the lifecycle-only public `Module` interface to identify Task instances, since other modules can satisfy it.
2. Obtain the borrowed pool through `GetDB().DB()`. Inspect GORM's dialect name (`postgres` or `sqlite`). Do not close the pool, reconfigure it, or install callbacks in the shared GORM instance. Database access remains the application's responsibility outside Task's lifecycle.
3. Prepare the chosen driver, client, migrator, worker, and provider map. No schema migration, execution service, or publishing goroutine starts here. Setup must succeed against a reachable empty database before River tables exist; verify this for the pinned release.
4. Discover providers using `manager.FindModules[TaskProvider]()`, sort keys for deterministic registration, and create one distinct publisher and channel per key. The goroutine, rather than request data, supplies the trusted owner key and queue on insertion. Register each provider once after integration validation has succeeded.
5. Return only the discovered Data registration key as Task's dependency. Providers are static registration contributors and do not create reverse initialization dependencies. An application provider that needs initialized Task storage can declare a dependency on Task in its own Setup. Setup order is unspecified, so publisher assignment cannot be assumed during another module's Setup.

Provider keys may include characters that River queue names reject. Derive a stable name as `task_` plus lowercase, unpadded base32 of the full SHA-256 digest of the exact UTF-8 module key (57 characters total). Preserve the original key in job args and `Task.Module`. This handles arbitrary keys without lossy sanitization or a key length limit. Detect duplicate derived queue names within discovery rather than silently aliasing them. Stable registration keys across services and deployments are required; renaming one leaves existing tasks on the old queue.

When listening is enabled, configure queues only for locally discovered providers. An instance with no providers remains an insert-only client and does not call River Start, since River requires queues/workers to execute. Never subscribe to the default queue or to another service's absent providers. Publishing-only instances also use insert-only clients, independently of the queues other processes listen on.

## Initialize

Use `rivermigrate.New` with the selected driver and apply River's official upward migrations. Do not register River tables as Data models or use GORM AutoMigrate for them. Task's Data dependency orders Data migrations before River migrations in the built-in strategies. Initialization works even with no task providers or with listening disabled.

Repeat initialization safely against an already migrated database, preserve tasks, and return migration failures. Setup and Run never apply migrations. `InitializeOnlyStrategy` prepares the shared database and returns without starting background work; `RunOnlyStrategy` uses existing tables. Deployment tooling runs the initialization service successfully before starting runtimes and coordinates schema upgrades. No custom migration locking or cross-service orchestration is introduced.

## Publishing and channel ownership

Each publisher owns a private buffered publishing request channel of capacity 64. Only Task's publishing loop receives from it; application code never obtains the channel. Each request contains a JSON snapshot, copied options, the relevant context, and an optional `chan PublishResult`. There is no shared response channel.

Validate context, nonblank task type, and options, and marshal payload into owned JSON bytes before acceptance. Payload may be any JSON value, including `null`; malformed/unmarshalable payloads fail synchronously for both APIs. Copy raw JSON and options so caller mutation after return cannot change accepted work. Callers must not mutate payload/options concurrently while the call snapshots them.

For `Publish`, allocate a fresh response channel of capacity one, enqueue respecting context cancellation, and wait for its result or cancellation. The publishing loop inserts through River and sends exactly one result without waiting for a consumer. The returned ID is River's persisted job ID and matches `Task.ID`. Successful publication says nothing about execution completion. Never close a response channel from the caller; a caller that stops waiting cannot block or panic the publishing loop.

For `PublishAsync`, leave the response channel nil. Return nil after the request has entered that publisher's channel, without waiting for an insert. Once accepted, its insert uses Task's runtime/drain context, detached from the caller's deadline and cancellation. Do not retain request-scoped contexts for async persistence. Log subsequent failures with `log.Printf`, including module key and task type, without logging payloads.

The original confirmed caller context continues to govern its insertion; link it to Task's publishing lifetime so shutdown can cancel in-flight operations. Skip a confirmed request whose context expired while queued. Context cancellation racing an insert may leave an already persisted task despite a returned cancellation error; document this ambiguity. Do not retry publishing internally, because a retry after an uncertain database result could duplicate tasks. A context already cancelled when the call begins is rejected before acceptance; cancellation racing channel acceptance may either prevent acceptance or allow the accepted request to proceed under its documented context semantics. Backpressure waits for channel space or cancellation; do not spawn a goroutine for each publishing call.

Use private readiness and stopping signals plus synchronized admission tracking. Do not close request channels while callers can send. An admitted sender must either enqueue or exit before shutdown finishes draining; prevent new admissions once stopping begins. A send already admitted when shutdown starts may still be accepted and must then be included in the drain. Never enqueue after its receiver has exited, and never strand a confirmed waiter. The exact lock/signal arrangement is left to implementation, with race tests proving these properties. Request channels can remain private and unclosed after shutdown; signaling completion does not require closing every channel.

## Routing and task options

The private worker reconstructs `Task` from the River job ID and decoded args, verifies that the job queue equals the queue derived from the args' module key, looks up that exact local provider, and invokes `ProcessTask(ctx, task)`. Unknown modules, queue mismatches, and invalid envelopes return errors rather than dispatch to a different provider. Module keys and types are case-sensitive; types are only scoped to their module. Return handler errors to River unchanged. Let River recover handler panics and manage retries/state rather than acknowledge a failed task as successful.

Map `ScheduledAt`, `MaxAttempts`, and `Priority` to River InsertOpts and always assign the private derived queue. A nil options pointer or zero fields preserve River defaults: immediate availability, 25 total attempts, and priority 1 in the pinned release. Accept priority 1–4 (1 highest), with 0 meaning default; reject negative attempts and priorities outside 0–4. Validate maximum attempts against River's persisted integer range rather than allow database-specific overflow (1–32767, with 0 meaning default). Past scheduled times retain River's behavior and are eligible immediately. Do not add scheduling timers, retry policies, or execution ordering guarantees beyond River.

Handlers tolerate repeated execution, synchronize shared state, observe cancellation, and return errors on failure. Use the persisted task ID or a business identifier for application idempotency. Do not claim exactly-once execution or atomicity between application writes and this separate channel-driven publication API.

## Run and graceful shutdown

Run is one-shot per module instance. Prepare private publishing lifetime contexts independently of normal run cancellation, start one publishing loop per provider, start River only if listening with at least one local provider, and signal publishing readiness only after successful startup. Other modules waiting to publish during concurrent startup unblock then. Startup failure marks publishers stopped, releases readiness waiters with a failure, and joins any loops already started.

On Run context cancellation:

1. Atomically stop new admissions and release callers waiting on readiness/channel space. Stop fetching new tasks through River's graceful stop mechanism.
2. Allow active handlers to finish and drain accepted publishing requests concurrently during the configured shutdown grace period. Async inserts retain the independent publishing lifetime during the drain; confirmed inserts also respect caller cancellation. The shared database remains open.
3. At the grace deadline, cancel in-flight publishing operations and ask River to cancel remaining handler contexts, using River's existing stop mechanisms. Resolve every remaining confirmed request with a shutdown error and log each failed/unpersisted async request. Do not silently discard queued work.
4. Join all publishing loops and River shutdown before returning. Use cancellation-aware operations; do not abandon goroutines. As with Core, a handler or driver that ignores cancellation can delay final joining; do not promise that Go can forcibly terminate it.

Calls after shutdown fail promptly with `ErrStopped`. A module still in setup/initialization cannot accept async work that would be stranded in an initialization-only process. Empty-provider and publishing-only services follow the same cancellation and joining behavior without starting River execution.

River soft-stop timeout uses the same configured grace period. Avoid accidentally cancelling publishing contexts at the start of the drain or waiting serially through two complete grace periods. Run returns nil on a successful normal shutdown; return startup/drain/stop errors when present, following Core's existing error handling. Core currently suppresses Run callback errors after parent cancellation, so log material shutdown failures inside Task too; do not change Core for this module.

## Database requirements

PostgreSQL: use the same GORM `postgres` Data pool through River's database/sql driver. River handles polling and cross-process claiming; no application polling loop is added. Keep polling defaults and document potential polling latency between publisher and executor processes. Migrations need schema modification privileges; runtime services need access to River tables.

SQLite: support the existing GORM SQLite adapter, including its mattn/go-sqlite3 dependency, and test with that actual driver. River's SQL requires modern SQLite JSONB functionality (SQLite 3.45+); check the compiled SQLite version and JSON functions in integration tests. Application connection setup enables WAL, foreign keys, and busy timeout on each connection and uses a single shared connection (`SetMaxOpenConns(1)`) as River recommends for a simple pool. Task does not silently change the shared pool. Document avoiding a confirmed publish while holding the pool's only connection in a transaction. Use file-backed databases for multi-process sharing. SQLite processes share a file on a filesystem providing SQLite's required locking; it is not a network database for separate-host services. PostgreSQL is the normal choice for independent-host deployments.

River documents SQLite as experimental. State that upstream limitation and the pinned version in Task documentation, without removing requested SQLite coverage.

## Tests and verification

Use behavioral tests with channel barriers and bounded contexts rather than sleeps to infer ordering. Keep fakes private and minimal; production should use the concrete River client rather than introduce a backend abstraction solely for tests. Test seams may replace a private insertion function to block inserts or inject errors.

- Discovery and registration: arbitrary keys, exactly one distinct publisher/channel per provider, zero providers, registration once, wrong/missing/multiple Data, unsupported dialect, duplicate Task instances, dependency key, Setup without River tables, registration independent of provider Setup order.
- Ownership and routing: two providers using the same type, automatic module/queue assignment, immutable payload/options after acceptance, stable queues with unusual/long/empty keys, absent-provider queue isolation across executor instances, mismatched/unknown envelopes, handler error identity and panic behavior.
- Publishing: persistence-confirmed ID without waiting for execution; async return before a deliberately blocked insertion; nil async response versus unique buffer-one confirmed responses; logged async failure; JSON/options validation; saturation and context cancellation; many concurrent calls returning their own IDs; caller cancellation after async acceptance; confirmed cancellation during insertion and response races.
- Options/retries: default and explicit values persisted correctly; invalid ranges rejected; future task not executed early; provider fails then succeeds under River retry; total attempt limit discards a permanently failing task. Use River test-time facilities internally where appropriate without altering production retry/scheduler behavior.
- Lifecycle/shutdown: all three Core strategies, initialization-only without background work, repeated initialization preserving tasks, run-only against previously initialized storage, startup publication race, publishing with listening disabled, no locally owned queues consumed when disabled, no migrations from Setup/Run, startup failure releases waiters, cancellation with full queues and concurrent senders, accepted async drain after caller cancellation, graceful handler completion, cancellation at grace deadline, pending requests accounted for, stopped publishers fail promptly, and borrowed pool still usable afterward.
- Run a shared real-database integration suite against file-backed SQLite via Data and a Docker PostgreSQL server with independent publisher and executor instances/pools. PostgreSQL must actually run during implementation verification, not only compile or skip. Separate opt-in external-DB configuration can be documented for repeatable developer runs, while SQLite runs in the normal suite.

Run `go test ./...`, `go test -race ./...`, and `go vet ./...` in Task and targeted regression suites in Core and Data. Compile/run the Task deployment example in single-service, initialization-only, publish-only runtime, and executor runtime roles. Check formatting, module tidiness, and README snippets. The Go binary is `/usr/local/go/bin/go` (1.27.5), absent from default PATH; Docker 28.5.2 is reachable. Core and Data baseline tests passed during Sol research on 2026-12-21.

## Documentation and examples

Add `task/README.md` matching sibling guides: installation/local replacements, Config/New registration, complete TaskProvider example, retaining its publisher, public business-method initiation across modules, JSON decoding in handlers, both publish semantics, context/backpressure/lifecycle restrictions, task options, retries/idempotency, shared database preparation, errors, and shutdown. Show an executable example under `task/examples/` using existing Core strategies and SQLite/PostgreSQL selection; keep examples focused on this API rather than add a separate application framework.

Show single-service default strategy and distinct multi-service initialization, publishing-only, and executor roles using identical owning-module keys and shared database settings. Explain that the publishing process must register the owner module even when it never executes tasks. Initializers need Data and Task to migrate River; they need not load every task provider just to create River tables. Application schema contributors still follow ordinary Lattice initialization rules. Runtime process registration determines locally consumed queues.

Add Task to root README and extend `docs/architectures.md` with focused Task role examples and links. Document jCodeMunch indexing for application developers and coding agents: clone/check out the Lattice version used by the application, index that local repository root with `index_folder` (or `order` with `allow_state_change: true`), use the returned repo ID rather than assume one, and use `route`, `get_ranked_context`, and source retrieval to inspect Core and independent module implementations. Reindex incrementally after checkout/source changes and verify stale-source warnings against real files. Dependency replacements/version alignment still belong in the application's Go module; indexing alone does not install modules. Include the equivalent pinned River source indexing workflow for agents investigating dependency behavior, and avoid relying on the temporary paths used during this session.

## Research and handoff

- Refreshed the stale Lattice jCodeMunch index, then checked actual Core registry/strategy/lifecycle, Data module/initialization, Event logging, sibling Go modules, and deployment docs. Setup returns dependencies and does not run in dependency order; Run starts all modules concurrently.
- Queried the Go proxy: latest River release is v0.51.3, tag commit `8c5872cab9e69f7832eac75f58e87ec551a51cd6`. Downloaded source archives for that release and its two database/sql drivers into `/tmp/lattice-task-research`, without changing repository dependencies. Indexed main River source as `local/river@v0.51.3-21ab4b40`. These temporary resources are research aids; implementation must pin and inspect its resolved Go dependencies.
- Inspected River client construction/start/stop, queue-name and MaxWorkers validation, InsertOpts/default mapping, migration APIs, and driver pool ownership/polling/SQLite JSONB code.
- Upstream references: [River v0.51.3 source](https://github.com/riverqueue/river/tree/v0.51.3), [database drivers](https://riverqueue.com/docs/database-drivers), [SQLite](https://riverqueue.com/docs/sqlite), [insert-only clients](https://riverqueue.com/docs/insert-only-clients), [migrations](https://riverqueue.com/docs/migrations), [shutdown](https://riverqueue.com/docs/graceful-shutdown). Prefer pinned source when current documentation differs.
- Planning uses Sol. After design approval, use Superpowers writing-plans to save a complete implementation plan and progress checklist. Tell the user when to switch to Luna; product implementation then follows the approved plan through every task and verification, with remaining work preserved across interruptions.
- No implementation worktree has been created. If Luna uses one, record branch/path and merged status and give the user the option to merge when verified. Before completion compare actual changes and evidence against the full approved plan and every user requirement.
- Superpowers builder-check review completed in a fresh agent on 2026-12-21: “nothing important left.” The user subsequently approved the full design. No product code was changed during design/planning.

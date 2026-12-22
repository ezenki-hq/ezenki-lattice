# Native persistent Task design

Status: approved by the user on 2026-12-22, including the mandatory Data architecture clarification. Implementation must run in Luna after the user switches models. Planning and design run in Sol.

## Intent and constraints

Replace River with native persistent processing of Data-managed task models. Keep Lattice registration, lifecycle strategies, public provider/publisher interfaces, module ownership, publisher-only services, and application ownership of the configured GORM database. No River schema migration or existing-job compatibility is needed. Task uses whatever database Data is configured with; Task must not select drivers, manage pools, branch on database dialects, or maintain separate SQL infrastructure.

The current Data module accepts an application-supplied GORM database, exposes GetDB, registers models through AddModels during Setup, and AutoMigrates them during Initialize. It has no atomic update or notification facilities today. Task currently builds River clients in Setup, migrates River in Initialize, and runs module-scoped publishing loops with optional execution in Run. Existing examples/tests cover PostgreSQL and SQLite. Core initializes by dependency order and runs modules concurrently with a shared cancellation context. Schedule has no direct Task dependency.

## Required architecture

Using the existing Data module is mandatory. Extend Data with the reusable atomic find/update, database time, notification, and other database operations required by Task. Task owns task policy and scheduling; Data owns database mechanics. Task uses Data's configured GORM database and does not impose an independent database choice.

## Approaches within that architecture

Expose the new operations as reusable helpers in the Data package accepting its configured GORM handle, including caller transactions. This preserves the existing data.Module interface while extending Data's functionality. Adding the operations directly to data.Module is also possible, but would require updating every implementation of that interface without improving the transaction integration. The helper approach is the design's implementation choice; using Data itself is a fixed requirement.

A separate Task database repository, a replacement database abstraction, and an external queue are outside the required architecture.

Data initially implements the required atomic guarantees for the existing PostgreSQL and SQLite paths. Other GORM drivers remain usable for existing Data operations; unsupported atomic capabilities return explicit Data errors rather than silently using unsafe claims. Additional driver support belongs in Data. Task never tests the dialect itself.

## Data responsibilities

Add exported package helpers accepting a configured *gorm.DB (including a transaction), rather than expanding the existing data.Module interface and breaking its implementers. Helpers use GORM schema metadata, naming strategy, quoting, context, and bound values. They must not hard-code Task tables or fields.

- Atomic find-and-update: accept a model/query scope, positive batch limit, deterministic ordering, update assignments, and a typed slice destination; return updated records, not pre-update snapshots. Validate a supported single primary key and destination. A zero limit returns no rows; negative limits are invalid. PostgreSQL uses a single atomic statement with a bounded ordered candidate selection locked FOR UPDATE SKIP LOCKED and UPDATE RETURNING. SQLite uses a single bounded UPDATE with a candidate subquery and RETURNING; its write serialization prevents duplicate claims across independent pools/processes. Keep predicates effective for the update and selection. No process-local mutex is an ownership guarantee. Busy/serialization errors must propagate for the caller to retry on a later poll; do not replay caller transactions behind their backs.
- Database-generated current-time and duration-offset expressions: provide current wall-clock time and offsets with sufficient precision for leases. PostgreSQL must use clock_timestamp(), not a transaction-start timestamp. SQLite uses its database clock with subsecond precision. Task must not construct vendor SQL for time arithmetic.
- Transaction-compatible notifications: enqueue a topic wake-up using the supplied DB/transaction. PostgreSQL NOTIFY participates in that transaction and is delivered only after commit. SQLite has no cross-process notification facility and uses polling. Expose a coalesced wake channel/subscription with cancellation/close, bounded resources, reconnect/backoff, and an initial/reconnect wake. A Data-owned PostgreSQL adapter borrows a dedicated connection from the existing pool and releases it on close; no DSN, replacement pool, or application connection reconfiguration is introduced. Support the existing GORM PostgreSQL driver. If a configured SQL driver cannot provide listening, log the degraded notification capability and continue polling. Database query/publish failures remain errors. Ordinary non-transactional publication wraps insertion and notification in the same transaction.

Do not force SQLite configuration changes onto a shared pool. Document application settings such as busy timeout/WAL and enough pool capacity for a PostgreSQL listener plus work. Keep Data's ordinary CRUD/model usage driver-agnostic.

## Registration and lifecycle

Task.Setup finds exactly one Data module, rejects duplicate Task registrations, registers its task model even with zero providers, discovers TaskProvider modules, assigns distinct publishers, and returns the Data dependency. Data migrates the model in Initialize. Retain Task's InitializeModule interface with validation only; do not migrate there. Registration works regardless of Setup iteration order. Exclude internal task records from the optional Data Dashboard using ModelRegistration.DashboardExcluded.

Run starts publishing loops and, only with Listen=true, execution/recovery/cleanup and notification listening. Only locally registered provider module keys are eligible for execution or recovery. Listen=false never claims, recovers, or executes tasks. Existing standard, initialize-only, and run-only strategies remain supported, including initialization without any provider registrations. Startup readiness must not depend on a notification connection being available: polling remains authoritative. Run-only never migrates.

## Public interfaces and publishing

Keep New(Config) (Module,error), TaskProvider.RegisterTasks(*TaskPublisher), ProcessTask(context.Context,Task) error, Task's ID/Module/Type/Payload fields, Publish, PublishAsync, and PublishResult. Add observable execution metadata to Task if needed without changing existing fields.

Keep module-scoped capabilities: neither ordinary nor transaction publishing accepts a destination module. Another module initiates work through the owner's application API. Preserve bounded 64-request per-provider channels, readiness gating, payload snapshots, cancellation behavior, async error logging, and shutdown draining. Deep-copy RetryDelays as well as payload/options.

Publish confirms persistence, never execution. PublishAsync confirms acceptance into memory, not persistence. Add PublishTx(ctx context.Context, tx *gorm.DB, taskType string, payload any, options *TaskOptions) (int64,error). It performs insertion and notification synchronously using that transaction, without a publisher goroutine (avoids transaction concurrency and connection starvation). It requires readiness and admissions checks, and shutdown waits for admitted calls within the grace period. Validate nil/unusable transactions, compatible Data database/transaction origin where reliably detectable, and context. Require a live transaction, not an arbitrary root DB handle. The caller must serialize transaction use and commit/rollback it. Success means insertion into the caller's transaction; only a successful outer commit establishes persistence. PublishTx must never commit the caller's transaction, use a separate connection for insertion, or notify early. The transaction can contain both application data and tasks. Rollback exposes neither task nor notification. On insertion/notification failure, return an error for the caller to abort its transaction. As with ordinary database writes, cancellation/commit races can leave an uncertain outcome; application idempotency keys address retries.

## Model and indexes

Use a private ordinary GORM taskRecord registered under a stable internal key. Let GORM determine the physical table name through its configured naming strategy. Include:

- ID int64 primary key; module, type, snapshotted JSON payload.
- Status: pending, running, completed, failed (permanently exhausted).
- MaxAttempts (zero means unlimited), RetryDelays (JSON serialized durations), Priority (preserve existing public option).
- Attempts (total executions claimed), RetryCount (max(Attempts-1,0)), LastAttemptedAt, NextEligibleAt.
- ClaimToken (new cryptographically random UUID/token per execution), LeaseExpiresAt.
- LastError (most recent failure), CreatedAt, UpdatedAt, FinishedAt for terminal retention.

Use portable JSON storage through GORM serializers or text so SQLite and PostgreSQL behave consistently. Index runnable selection by status/module/next eligibility, running lease expiry, and terminal finished time; use priority/eligibility/ID as deterministic claim ordering. Preserve Priority 1..4 (1 highest), with zero normalized to 1. Remove River's arbitrary 32767 attempt cap; reject negative attempt counts and invalid priorities.

## Task options and capacity

Retain ScheduledAt and MaxAttempts, add RetryDelays []time.Duration. ScheduledAt is the delayed initial eligibility timestamp; zero means immediate using database time. No separate delay option is necessary. MaxAttempts=0 is unlimited; 1 executes once without retries. Reject negative/nonpositive retry durations (empty slice means default), negative configuration durations/counts, and unsafe duration overflow. Empty RetryDelays defaults to [30s]; after exhaustion use the last delay.

Config adds MaxConcurrentTasks (zero defaults to runtime.GOMAXPROCS(0)), LeaseDuration (60s), HeartbeatInterval (15s), RecoveryInterval (15s), PollInterval (1s), CompletedRetention and FailedRetention (zero means retain indefinitely). Retain Listen and ShutdownTimeout (30s). Require HeartbeatInterval < LeaseDuration; permit short durations for tests. No per-module execution limit or worker queue is added. There is exactly one Task-wide available-capacity count, and each claim batch is bounded by its free slots. Reserve capacity before claiming; release unused slots and completed execution slots. Do not prefetch tasks into waiting execution goroutines. Never hold database locks/transactions while running handlers.

## State transitions and retry accounting

Atomic claim selects pending tasks whose NextEligibleAt <= database now AND module IN locally registered keys, up to free execution slots. An empty module set selects nothing. It changes status to running, increments Attempts, computes RetryCount=max(Attempts-1,0), sets LastAttemptedAt and lease expiry from database time, and gives every row its own new token (not a single batch token). A simple implementation may claim one row at a time up to the available batch bound to generate unique tokens without database-specific randomness in Task.

A nil handler error marks completed. A non-nil error or recovered handler panic records LastError and either returns the task to pending or marks failed when Attempts >= MaxAttempts and MaxAttempts > 0. After attempt 1 fails, use RetryDelays[0]; after attempt N fails, use index min(N-1,last). Set NextEligibleAt from database failure time plus that delay. Clear ownership fields when leaving running. Set FinishedAt only on terminal transitions. Retain the most recent failure after a later success; a successful first attempt has no error. The initial claim has RetryCount=0; the first retry claim has RetryCount=1. Attempts always includes the initial execution, including attempts abandoned through lease expiry.

Every renewal and execution-result update requires ID, status=running, matching ClaimToken, and LeaseExpiresAt > database now in the atomic update predicate. Zero returned rows means ownership lost; never overwrite a newer execution. A DB error is not proof of ownership: cancel the handler conservatively if renewal cannot establish continued ownership. Do not record an unfenced result. A failed final-result write leaves recovery to resolve the expiring lease, preserving at-least-once behavior.

## Leases and recovery

Handlers receive a per-attempt context independent of the shared shutdown context during graceful drain. A heartbeat renews the lease automatically while the handler executes, including during shutdown. Lease duration is not an execution timeout: healthy long-running handlers continue indefinitely while renewal succeeds.

Stop heartbeat/result races by joining renewal before finalizing, while keeping the completion update fenced. If renewal loses ownership or cannot safely establish it, cancel the handler context and discard its eventual result. Keep the local capacity slot occupied until that handler actually exits, even after lost ownership; context cancellation is cooperative. Document that idempotency is still required because a handler may keep producing effects after cancellation.

Recovery runs every RecoveryInterval in listening instances. For expired running records belonging to local provider keys, read candidate snapshots and apply the failure policy with a fenced atomic compare-and-update predicate: ID, status=running, old claim token, attempt count, and LeaseExpiresAt <= database now. The successful update alone owns the recovery transition; concurrent recovery or late heartbeat/completion cannot conflict. Set a clear lease-expired LastError, apply exactly the normal failure/retry timing, and clear ownership. A candidate read is only advisory. Recovery does not increment Attempts again, since claim already counted the abandoned execution. Recover in bounded pages independent of execution capacity; pending tasks are claimed only through normal available-capacity limits.

## Notifications, polling, retention

Use one stable notification topic for task wakeups, with destination module in payload and listener-side filtering; this avoids a persistent connection per module and PostgreSQL channel length/identifier issues. Task creates topic/payload values; Data handles LISTEN, NOTIFY, SQL, and transport. Payload contains only routing metadata. Coalesce wake-ups; never treat a notification as a task or guarantee delivery. On startup, notification, poll tick, or execution completion, attempt eligible claims within available capacity. PollInterval discovers delayed tasks/retries and covers lost notifications/reconnections. Result/recovery changes may also notify within their update transaction when making records eligible; fallback polling always remains sufficient.

Retention is opt-in per terminal status. Delete only completed/failed records with FinishedAt older than database now minus the configured retention. Never delete pending or running tasks. Run bounded cleanup on the recovery maintenance tick; multiple services can safely delete matching terminal rows concurrently. Publisher-only services do not run cleanup. No retention setting means indefinite preservation.

## Shutdown

On Run cancellation, stop claiming and maintenance, stop admitting publications, drain accepted publications, and let active handlers finish while heartbeats continue. A claim completing concurrently with shutdown must be accounted for, with no further claims admitted after the stop boundary. Already committed claims become active drain work; do not strand a claimed row locally.

Use the existing ShutdownTimeout to bound graceful draining. At its expiry cancel active handler contexts and publication DB operations, stop lease renewal for forced cancellation so recovery can resume abandoned tasks, and join cooperative goroutines before Run returns. Do not attempt to forcibly kill a Go goroutine. As in the existing shutdown contract, a handler that ignores cancellation can delay final return; document this limitation and test cooperative handler cleanup. Stop/release Data notification subscriptions. Never close the application pool.

## Removal, documentation, and validation

Delete River client/worker/migrator implementation and River-specific tests, direct/indirect module dependencies, and checksums. Rewrite existing tests around observable native behavior rather than River tables. Remove obsolete River guidance from current READMEs, architecture docs, deployment examples, and old River-specific design/plan/progress documents where superseded; preserve unrelated history. No migration tool, adapter, or River compatibility code remains.

Document configuration, retries with examples, database capabilities, transaction commit semantics, stable module keys, delayed work, at-least-once execution and idempotent handlers, lease cancellation, cooperative shutdown, notifications/polling, retention, lifecycle roles, and database ownership. Demonstrate both standalone and transactional publishing with Data's GORM transaction.

Test Data atomic operations and Task end-to-end on actual PostgreSQL and SQLite using independent pools (and subprocess tests for distributed ownership/crash scenarios). Cover atomic return values/limits/order/naming; transaction rollback and notification commit timing; multiple instances with overlapping/disjoint modules; publisher-only behavior; capacity; defaults and unlimited attempts; one attempt and exhausted retry delays; delayed execution; deep snapshots; lease renewal beyond original expiry; graceful renewal/drain and deadline cancellation; abrupt crashes; concurrent recovery; token mismatch/expired-token renewal and completion; retention enabled/disabled; reconnect/poll fallback; handler panic and cancellation; initialization roles. Prefer synchronization and bounded eventual assertions to fragile sleeps; short configurable intervals keep tests practical. Use a disposable PostgreSQL test database through the existing script with missing-DB-required mode, extended to Data tests. Run unit/integration/race/vet checks on affected modules and full repository module checks for API/dependency fallout.

Before completion compare implementation with every section of this design and the approved plan. Persist a task checklist and test evidence in the repository through context transitions. If an implementation worktree is used, report whether it has been merged and offer the user the choice to merge. Do not declare completion after only one phase.

## Builder discretion

Internal helper names, file splits, exact generic Data helper signatures, token encoding, test harness organization, and SQL construction details may be settled in the implementation plan. No custom queue broker, per-module concurrency, management UI, job deduplication API, exactly-once guarantee, or River compatibility is in scope.

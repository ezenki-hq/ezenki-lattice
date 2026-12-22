# Native Persistent Task Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking. The user requires Sol for planning and Luna for implementation and switches the model personally.

**Goal:** Replace River with distributed, persistent, Data-managed task processing while preserving module-scoped publishing and Lattice registration.

**Architecture:** Using Data is mandatory. Reusable atomic mutation, clock, transaction validation, and notification operations live in Data and use its configured GORM handle; Task contains task policy, publishing, execution, and lifecycle coordination. PostgreSQL and SQLite implementations stay inside Data; Task neither selects drivers nor manages SQL connections.

**Tech Stack:** Existing Go 1.27 independent modules, GORM v1.31.2, application-supplied database drivers, PostgreSQL, SQLite, standard Go concurrency. Reuse the existing pgx dependency version for Data's PostgreSQL notification adapter; no queue broker or separate pool.

**Spec:** [Approved design](../specs/2026-12-22-native-persistent-task-design.md), approved by the user after making Data mandatory.

## Global Constraints

- Preserve New(Config), Module lifecycle interfaces, TaskProvider, existing Task fields, Publish, PublishAsync, PublishResult, module-only ownership, Listen=false publisher-only operation, and existing 64-request publisher channels.
- Data owns model migration in Initialize. Setup/Run never migrate. Exactly one Data and one Task registration per service; local provider keys alone determine claim/recovery eligibility.
- Config defaults: MaxConcurrentTasks=runtime.GOMAXPROCS(0), LeaseDuration=60s, HeartbeatInterval=15s, RecoveryInterval=15s, PollInterval=1s, ShutdownTimeout=30s; retention omitted/zero means indefinite.
- MaxAttempts=0 means unlimited; MaxAttempts=1 means once; default RetryDelays=[30s]; reuse the final configured delay after exhaustion; initial execution is not a retry.
- Use a unique token for every claimed execution. Every renewal/result update requires a matching token AND unexpired lease using the database wall clock. Expired recovery is an atomic guarded failure transition.
- Never hold a database transaction while a handler runs; claim no more than free Task-wide execution slots. No per-module concurrency or prefetched waiting handlers.
- Graceful shutdown stops claims, drains publications and active handlers while renewing leases, then cancels cooperatively at the deadline. At-least-once semantics require idempotent handlers.
- No River schema compatibility, extra infrastructure, separate Task database abstraction, pool configuration, or connection lifetime ownership.
- Every implementation task must be implemented and verified before completion. Save progress/test evidence after each task and resume remaining work after interruptions or compaction.

## Review Focus

1. Custom GORM table naming and quoted identifiers must work in Data atomic SQL and Task migrations/queries (Tasks 1, 3, 7).
2. A caller transaction with one SQLite connection must publish without deadlock, preserve rollback, and never send an early notification (Tasks 2, 4).
3. A notification connection that disconnects, exhausts pool capacity, or returns to the pool must not block polling/startup or retain LISTEN session state (Tasks 2, 7).
4. Claim/stop, heartbeat/result, and recovery/late-result races must not strand capacity or let stale owners change state (Tasks 5–7).
5. An old handler that ignores ownership-loss cancellation must occupy its original local execution slot until it actually exits (Task 6).

## Execution and progress

Implement natively in Luna. Before product edits, read the approved design and this entire plan, inspect current Git state, use jcodemunch route/blast-radius checks, and follow the executing-plans and applicable worktree skills. If using a worktree, persist its absolute path/branch and base commit in the progress file; report whether it is merged at handoff and offer the merge option. No worktree has been created during planning.

Update `docs/superpowers/plans/2026-12-22-native-persistent-task-progress.md` with task completion, commits, commands/results, unresolved issues, and next action. Do not stop at a task boundary. Commit only task-related paths and avoid unrelated staged changes. Use `/usr/local/go/bin/go` if Go is absent from PATH. No product tests were run during planning; establish implementation baselines before editing.

## File responsibilities

| Files | Responsibility |
| --- | --- |
| `data/atomic.go`, `data/atomic_postgres.go`, `data/atomic_sqlite.go` | Generic atomic find/update returning updated models, bounded delete, dialect SQL |
| `data/clock.go`, `data/transaction.go` | Database clock expressions and transaction validation |
| `data/notifications.go`, `data/notifications_postgres.go` | Generic notification API, existing-pool PostgreSQL transport, reconnect/close |
| `data/atomic_test.go`, `data/clock_test.go`, `data/transaction_test.go`, `data/notifications_test.go`, `data/postgres_test.go` | Data contract and real-database tests |
| `task/record.go`, `task/store.go`, `task/store_test.go`, `task/retry.go`, `task/retry_test.go` | Registered model, task state operations and retry policy through Data |
| `task/task.go`, `task/config.go`, existing corresponding tests | Compatible public contracts, new options/configuration |
| `task/publisher.go`, `task/publishing.go`, `task/transaction.go`, `task/transaction_test.go` | Existing publishing loops plus synchronous transaction publication |
| `task/executor.go`, `task/executor_test.go`, `task/lease.go`, `task/lease_test.go`, `task/maintenance.go`, `task/maintenance_test.go` | Capacity, handlers, ownership heartbeats, recovery, retention |
| `task/module.go`, `task/lifecycle.go`, existing module/lifecycle/integration tests, `task/distributed_test.go` | Native wiring, lifecycle, process/instance integration |
| `task/river.go`, `task/river_test.go` | Remove after native integration replaces them |
| Data/Task READMEs and module files, root README, architecture docs, Task deployment example/script | Public guidance, dependency removal, executable examples and required PostgreSQL checks |

Keep files focused; do not add a generic repository interface or a second database layer inside Task. `taskStore` below is a private collection of task policy operations using Data helpers and GORM models, with no driver imports, dialect switches, SQL connection handling, or vendor SQL.

### Task 1: Reusable Data atomic mutation and database time

**Files:** Create Data atomic/clock/transaction source and tests listed above; modify `data/go.mod`, `data/go.sum` for PostgreSQL integration tests; extend `task/scripts/test-postgres.sh` to run Data and Task against the same disposable PostgreSQL server, using isolated tables/schemas per test.

**Interfaces produced (Data package functions; leave `data.Module` unchanged):**

```go
func FindAndUpdate(query *gorm.DB, destination any, updates map[string]any, limit int) (int64, error)
func DeleteBatch(query *gorm.DB, limit int) (int64, error)
func DatabaseNow(db *gorm.DB) (clause.Expression, error)
func DatabaseTimeAfter(db *gorm.DB, offset time.Duration) (clause.Expression, error)
func RequireTransaction(db, tx *gorm.DB) error
var ErrUnsupportedCapability error
```

`query` carries Model, Where and Order; destination is a pointer to a typed model slice. Update keys are mapped schema fields/columns; values may be bound scalars or GORM expressions. Limit zero clears the destination and changes nothing; negative limit fails. Validate matching model/destination, a single primary key, nonempty supported updates, and unsupported scopes (offset, joins, grouping, preloads, caller raw SQL) instead of silently ignoring them. Returned row ordering need not match candidate selection order. `DeleteBatch` consumes the same bounded model/where/order shape without returning rows. `RequireTransaction` validates a transaction-capable connection, configured database and compatible dialect, rejects a root DB, and checks origin only where reliably inspectable; caller remains responsible for supplying a transaction from Data's DB.

- [x] Write `TestFindAndUpdateReturnsUpdatedRows`, `TestFindAndUpdateBoundedOrderAndPredicates`, `TestFindAndUpdateConcurrentPools`, `TestFindAndUpdateCustomNamingAndBoundValues`, `TestFindAndUpdateValidation`, `TestFindAndUpdateRollback`, `TestDeleteBatchBounded`, `TestDatabaseClockAndOffsets`, `TestPostgresClockAdvancesInsideTransaction`, and `TestRequireTransaction`. Assert updated counters/state, no duplicate ownership, all eligible records eventually claimed, no ineligible mutation, zero/negative limits, missing/composite PK rejection, unsupported capability errors, and live/root/nil/closed transaction behavior. Use independent pools, not just goroutines on one connection. PostgreSQL clock must advance within one transaction; SQLite precision must support test leases below one second.
- [x] Run `/usr/local/go/bin/go test ./... -run 'Test(FindAndUpdate|DeleteBatch|DatabaseClock|PostgresClock|RequireTransaction)' -count=1` in `data`; confirm new contracts fail before implementation.
- [x] Implement helpers using GORM schema metadata, bound values, configured context and connection. PostgreSQL candidate selection uses `FOR UPDATE SKIP LOCKED` and atomic `UPDATE ... RETURNING`; SQLite uses one `UPDATE ... WHERE primary_key IN (bounded SELECT ...) RETURNING`. Build safely from GORM clauses; preserve update-side guards. Do not select records then perform unlocked per-record writes. Use database wall-clock expressions (`clock_timestamp()` in PostgreSQL) and bound duration offsets; leave application pool settings unchanged. Keep serialization/busy errors visible; no automatic replay of caller transactions.
- [x] Run Data tests, race tests, and `go vet ./...`; run the required PostgreSQL script for Data tests, including a PostgreSQL test proving a locked row is skipped while another eligible row is claimable. Expect pass with no skipped PostgreSQL suite in required mode.
- [x] Commit the scoped deliverable as `feat(data): add atomic returning mutations and database clocks`; update progress.

### Task 2: Data notifications tied to the caller's transaction

**Files:** Create Data notification source/tests; modify Data module files to own pgx adapter dependency and the PostgreSQL script as necessary.

**Consumes:** Data's supplied GORM handle and Task 1 capability errors.

**Produces:**

```go
type Notification struct { Topic, Payload string; Reconnected bool }
type Subscription interface {
    Notifications() <-chan Notification
    Close() error
}
func Notify(db *gorm.DB, topic, payload string) error
func Listen(ctx context.Context, db *gorm.DB, topic string) (Subscription, error)
```

SQLite `Notify` succeeds as a no-op; SQLite `Listen` returns `ErrUnsupportedCapability`, enabling caller polling. PostgreSQL `Notify` executes `pg_notify` through the supplied transaction/DB. `Listen` returns promptly and owns reconnect work. Connection-acquisition/network failure is transient, never a synchronous readiness dependency; unsupported SQL listener drivers return a capability error. Reconnect notices have `Reconnected=true` and empty payload and wake all interested consumers.

- [x] Write `TestNotifyCommitAndRollback`, `TestNotifyAutocommit`, `TestListenReconnect`, `TestListenCloseReleasesConnection`, `TestListenCancellationWhileWaitingForPool`, `TestListenNoResidualSessionState`, `TestNotificationValidation`, and `TestSQLitePollingCapability`. Assert no event before commit, an event after commit, none on rollback, safe topic quoting and payload-length validation, bounded/coalesced delivery, idempotent close, and no goroutine/connection leak. Use a real second PostgreSQL connection; explicitly terminate a listener backend to test reconnect.
- [x] Run focused Data notification tests and required PostgreSQL checks; confirm absent functionality fails.
- [x] Implement in Data using the current pool's `sql.Conn` and existing pgx stdlib driver's underlying connection. Bound reconnect backoff (100ms to 5s), cancel pool acquisition/wait on close, and clean up LISTEN session state before reusing a healthy connection; discard broken connections. Never create a new DSN/pool or close the application's pool. Coalesce wakeups without blocking the reader; document that consumers must poll.
- [x] Run Data unit/integration/race/vet checks, with PostgreSQL required. Confirm ordinary CRUD still works after subscription close and listener outages do not block unrelated operations when pool capacity is available.
- [x] Commit `feat(data): add transactional database notifications`; update progress.

### Task 3: Native task model, options, retry policy, and persistence operations

**Files:** Create Task record/store/retry source and tests; modify `task/task.go`, `task/config.go`, `task/config_test.go`; keep River wiring temporarily compiling until Task 7 removes it.

**Consumes:** Task 1 Data functions and existing Data model registry. Native store tests register the model with Data directly until lifecycle wiring is replaced.

**Produces:** Retain Task's existing fields and add `Attempts int`, `RetryCount int`, `LastAttemptedAt time.Time`. Retain `TaskOptions` fields and add `RetryDelays []time.Duration`. Config adds `MaxConcurrentTasks int` and `LeaseDuration`, `HeartbeatInterval`, `RecoveryInterval`, `PollInterval`, `CompletedRetention`, `FailedRetention` as `time.Duration`, retaining Listen and ShutdownTimeout.

Private interfaces:

```go
func newTaskStore(db *gorm.DB, config Config) (*taskStore, error)
func (s *taskStore) insert(ctx context.Context, owner, typ string, payload json.RawMessage, options TaskOptions) (int64, error)
func (s *taskStore) insertTx(ctx context.Context, tx *gorm.DB, owner, typ string, payload json.RawMessage, options TaskOptions) (int64, error)
func (s *taskStore) claim(ctx context.Context, owners []string, limit int) ([]taskRecord, error)
func (s *taskStore) finish(ctx context.Context, record taskRecord, result error) (bool, error)
func (s *taskStore) renew(ctx context.Context, record taskRecord) (bool, error)
func retryDelay(attempts int, delays []time.Duration) time.Duration
```

Use stable registry key `lattice.task.records`; derive the physical table name from GORM rather than defining `TableName`. Task record columns have explicit ordinary portable GORM mappings. Store the design's status/options/counters/timestamps/token/error fields; JSON payload/delays use portable GORM storage. `LastAttemptedAt`, `LeaseExpiresAt`, and `FinishedAt` are nullable until meaningful. Use DB-generated timing for immediate eligibility, claim, lease, result and retry scheduling. Build indexes for the design's claim/recovery/terminal lookups. `insert` runs `insertTx` inside a GORM transaction; insertion plus Notify("lattice_task_ready",owner) is atomic. PublishTx's outer transaction will use insertTx directly.

- [x] Write `TestNativeConfigDefaultsAndValidation`, `TestTaskOptionsSnapshotAndUnlimitedAttempts`, `TestRetryDelaySequence`, `TestNativeRecordDataMigration`, `TestStorePublishAndDelay`, `TestStoreRoutingAndUniqueClaimTokens`, `TestStoreRetryTransitions`, `TestStoreStaleOwnership`, and `TestStoreCustomNaming`. Pin all defaults in Global Constraints, attempts above 32767 accepted, invalid priorities/negative durations rejected, delay deep copy, initial RetryCount=0 then 1, MaxAttempts=1 permanent failure, unlimited retry, and delay sequence [10ms,20ms,20ms]. Change old comparable TaskOptions test assertions to field/deep equality because RetryDelays is a slice.
- [x] Run focused Task tests to confirm failures before implementation. Keep existing publisher tests compilable throughout incremental work.
- [x] Implement normalizers, private model, store, and retry policy. Normalize priority zero to 1; accept 1..4. Claim one row per atomic operation up to the requested capacity limit, generating a fresh `crypto/rand` token for each claimed attempt. Claim only pending, eligible local owners; increment total Attempts and set RetryCount to its prior Attempts. For `finish`/`renew`, guard ID/status/token/unexpired database lease through Data.FindAndUpdate. Retry indexing is min(Attempts-1,last); preserve LastError on eventual success; clear ownership outside running. Store DB errors propagate separately from zero-row ownership loss.
- [x] Run native model/store/config/retry tests on SQLite and PostgreSQL, existing publisher tests, and Task vet. Confirm insertion/notification rollback when either operation fails and distinct concurrent claim tokens.
- [x] Commit `feat(task): add Data-managed task state and retry policy`; update progress.

### Task 4: Preserve publishing and add transaction publication

**Files:** Modify `task/publisher.go`, `task/publishing.go`, `task/publisher_test.go`; create `task/transaction.go`, `task/transaction_test.go`. Keep the current ordinary publisher loop API/test seam while adding a private transaction insertion callback bound at Setup in Task 7.

**Consumes:** Existing `insertTaskFunc`, Task 3 insertTx and snapshots, Data.RequireTransaction.

**Produces:**

```go
func (p *TaskPublisher) PublishTx(ctx context.Context, tx *gorm.DB, taskType string, payload any, options *TaskOptions) (int64, error)
```

- [x] Write `TestPublishTxCommitAndRollback`, `TestPublishTxSingleConnection`, `TestPublishTxReadinessAndShutdown`, `TestPublishTxInvalidTransaction`, `TestPublishTxDoesNotCommitCaller`, and extend `TestPublishWaitsForInsertOnly`, async acceptance/backpressure/cancellation, snapshot and drain tests. Assert application row plus task commit together, neither survives rollback, no handler can see uncommitted work, successful return leaves commit ownership to the caller, and one SQLite connection does not deadlock. Test nil/zero receiver, nil/cancelled context, root/closed/foreign-dialect transaction and post-stop admission errors.
- [x] Run focused publishing tests to establish the new API/behavior fails.
- [x] Implement direct synchronous PublishTx using a private bound owner and insertTx callback. Share readiness, input validation, snapshot and admission rules with existing methods, without sending a transaction to a publisher goroutine. Bound admitted transaction DB operations by the publisher lifetime as well as caller context; cancellation registration must not hold admission mutexes. Keep admitted direct calls separately joinable without creating a sender-WaitGroup shutdown deadlock. Shutdown may cancel an operation but never commits/rolls back caller transactions on its own.
- [x] Run publishing/transaction tests and race checks on both databases. Confirmation means database persistence for ordinary Publish and insertion awaiting the caller's outer commit for PublishTx. Async remains acceptance-only and logs insertion failure.
- [x] Commit `feat(task): support module-scoped transactional publishing`; update progress.

### Task 5: Shared execution capacity and error-returning handlers

**Files:** Create `task/executor.go`, `task/executor_test.go`; extend Task store tests as needed. No lifecycle integration yet.

**Consumes:** Config, local provider map, taskStore.claim/finish/renew, typed Task metadata.

**Produces:**

```go
func newExecutor(store *taskStore, providers map[string]TaskProvider, config Config) *executor
func (e *executor) run(claimCtx, executionCtx context.Context, wake <-chan struct{}) error
```

`claimCtx` controls new admission/polling; `executionCtx` controls forced handler cancellation, remaining alive during graceful drain. `run` stops claims when claimCtx ends, then joins active execution/heartbeat goroutines before returning. `wake` is a coalesced channel of routing-filtered wake signals; periodic polling is inside the executor. Heartbeat execution is completed in Task 6.

- [x] Write `TestExecutorCapacity`, `TestExecutorDefaultCapacity`, `TestExecutorModuleRouting`, `TestExecutorInitialPollAndCompletionWake`, `TestExecutorErrorAndPanic`, and `TestExecutorClaimStopRace`. Block handlers with channels; assert handler concurrency and running-row count never exceed configured Task capacity, no per-owner restriction prevents one owner using all slots, foreign tasks remain pending, and claim limit equals free capacity. Use a controllable claim completion to prove an in-flight claim at shutdown is drained rather than stranded.
- [x] Run focused executor tests and establish expected failures.
- [x] Implement one coordinator with total free slots, startup/wake/poll/completion-triggered claims, and handler goroutines only for successfully claimed rows. Reserve slots before DB work; release unused reservations, preserve partially successful claims if a later claim errors, and launch/drain already committed rows during shutdown races. Check admission cancellation before each new claim operation. Recover panics as failed executions and continue processing. DB claim failures log and retry on later polling without crashing or tight spinning.
- [x] Run executor tests, including repeated race runs; verify no transaction is held during a blocked handler and delayed tasks are discovered without a new notification.
- [x] Commit `feat(task): execute tasks within shared capacity`; update progress.

### Task 6: Renewable leases, abandoned-attempt recovery, and retention

**Files:** Create Task lease/maintenance source and tests; modify executor integration.

**Consumes:** Task 3 fenced store operations and Task 5 executor.

**Produces:**

```go
func (s *taskStore) recoverExpired(ctx context.Context, owners []string, limit int) (int64, error)
func (s *taskStore) cleanup(ctx context.Context, limit int) (int64, error)
func runAttempt(ctx context.Context, store *taskStore, provider TaskProvider, record taskRecord) error
```

runAttempt obtains heartbeat settings from store.config, invokes the provider with the per-attempt context, joins heartbeat before the final fenced write, and returns only after handler/heartbeat exit. Normal handler failures are persisted, not fatal service errors. Ownership loss cancels the handler and suppresses its result; database failures are logged/returned to the executor without stopping other tasks.

- [x] Write `TestLeaseRenewsBeyondOriginalExpiry`, `TestLeaseLossCancelsHandler`, `TestRenewalFailureCancelsHandler`, `TestLostHandlerKeepsCapacityUntilExit`, `TestStaleAndExpiredTokensCannotRenewOrComplete`, `TestHeartbeatCompletionRace`, `TestRecoverExpiredOnceAcrossInstances`, `TestRecoveryUsesFailurePolicy`, and `TestRetentionOptionalAndBounded`. Assert valid-token and lease checks independently, expiry consumes the already-counted execution exactly once, MaxAttempts=1 becomes failed, unlimited becomes pending with the proper retry time, recovery never touches unregistered owners, and enabled cleanup deletes only sufficiently old terminal records in bounded batches. Disabled cleanup preserves everything.
- [x] Run focused lease/maintenance tests to confirm failures before implementation.
- [x] Implement automatic heartbeat and safe cancellation. Retry/recovery timing comes from database expressions. Recovery reads bounded advisory snapshots and uses atomic predicates including ID/status/old token/attempt count/expired lease before applying the normal failure policy. Do not increment Attempts during recovery. Maintain candidate pagination so recoverable tasks are not starved by a contested page. Maintenance runs independent of execution capacity at RecoveryInterval. Cleanup uses Data.DeleteBatch, separate completed/failed retention settings, and FinishedAt cutoff; multiple services may safely clean concurrently.
- [x] Run lease/recovery/retention tests on both databases and under race detection. Force renewal/recovery/result interleavings and assert only one valid state transition wins; use DB-clock changes/short intervals rather than application-clock assumptions.
- [x] Commit `feat(task): renew execution leases and recover abandoned attempts`; update progress.

### Task 7: Native lifecycle, distributed processing, notifications, and River removal

**Files:** Rewrite `task/module.go`, `task/lifecycle.go`, relevant module/lifecycle/integration tests; create `task/distributed_test.go`; remove `task/river.go`, `task/river_test.go`; tidy Data/Task module files.

**Consumes:** All preceding native interfaces. Keep Task.Module's Initialize lifecycle shape; remove River types/migrator/client fields and imports.

- [x] Write `TestNativeSetupRegistrationAndDependency`, `TestNativeInitializeWithoutProviders`, `TestNativeRunOnlyDoesNotMigrate`, `TestPublisherOnlyNeverProcessesOrMaintains`, `TestNativeLifecycleRoles`, `TestMultipleInstancesOverlappingAndDisjointOwners`, `TestCommittedNotificationWakesDestination`, `TestPollingDuringListenerOutage`, `TestGracefulShutdownRenewsLeases`, `TestShutdownDeadlineCancelsAndJoins`, `TestShutdownDrainsAsyncAndTransactions`, `TestProcessCrashRecovery`, and `TestProcessConcurrentClaiming`. Assert proper Data registry exclusion, repeated/duplicate registration errors before callbacks, Initialize-only migrates Data's task model, no listener required at startup, and root pool stays usable after Run. Use helper subprocesses for abrupt crash and separate-process claim tests on SQLite files and PostgreSQL; kill only the owned child after observing a running claim and heartbeat, then verify retry/recovery by another service.
- [x] Run focused lifecycle/integration tests, recording native failures before rewiring.
- [x] Wire Setup to register `data.ModelRegistration{Model: taskRecord{}, DashboardExcluded:true}` under `lattice.task.records`, create native store, and bind each publisher's ordinary and transaction callbacks to the fixed provider key. Initialize validates setup only. Run starts publisher loops, optional executor/maintenance, and a Data subscription filtered by locally registered owner payloads; reconnect wakes all local owners. Use independent lifetime contexts for claiming, publication, graceful handler execution, and forced cancellation. Listen errors degrade to periodic polling with logs; ordinary database failures remain visible.
- [x] Implement shutdown sequencing: stop admissions/claims/maintenance, allow accepted publications and active handlers/heartbeats to drain, force cancellation at ShutdownTimeout, join cooperative work and close subscriptions. Treat execution-context cancellation as abandonment if no safely fenced final result was recorded; do not invent successful outcomes. Ensure publisher startup/closed-pool errors unblock waiters and do not leak goroutines. No claim, recovery, or retention loop runs for Listen=false or empty providers.
- [x] Remove River implementation and all River module requirements; run `go mod tidy` in Data and Task. Retain pgx only where Data notifications or application/test driver imports need it. Replace River-table assertions/tests with native observable state tests; preserve existing API regression tests. Do not add migration/compatibility adapters.
- [x] Run Data/Task unit/integration/race/vet checks and the required PostgreSQL script. Verify PostgreSQL notification tests can use a long PollInterval and execute well before it, proving LISTEN/NOTIFY actually wakes work; separately disable notifications and prove fallback polling/delayed work. All distributed and shutdown tests must pass.
- [x] Commit `refactor(task): integrate native processing and remove River`; update progress.

### Task 8: Documentation, examples, and complete requirement verification

**Files:** Update `data/README.md`, `task/README.md`, root `README.md`, `docs/architectures.md`, `task/examples/deployment/main.go`, `task/examples/deployment/main_test.go`, `task/scripts/test-postgres.sh`; create `task/examples_test.go`; supersede obsolete Task design/plan/progress documents from 2026-12-21 without deleting unrelated history. Update current design status/progress and this plan's checkboxes.

- [x] Add compile-checked examples for confirmed/async publication, application-data-plus-task GORM transaction with caller commit, retry/delayed options, capacity/lease/retention config, and provider context cancellation/idempotency. Preserve initialize/publisher/executor/single deployment roles and application-owned database opening. Run example tests before editing examples to establish any missing behavior.
- [x] Rewrite public guidance for all design sections, explicitly distinguishing async acceptance, ordinary persistence confirmation, transaction insertion, and successful commit. Explain at-least-once external effects, lease expiry/cancellation, healthy tasks running beyond lease duration, cooperative forced shutdown, stable module keys, Data's capability boundary, SQLite polling and application settings, and PostgreSQL listener pool headroom. Remove River installation/defaults/migrations/queue explanations and resolved-River indexing instructions. Replace obsolete 2026-12-21 Task docs with short superseded links to the native design/plan/progress rather than preserving obsolete setup instructions.
- [x] Run `/usr/local/go/bin/go test ./... -count=1 -timeout=180s`, `/usr/local/go/bin/go test -race ./... -count=1 -timeout=300s`, and `/usr/local/go/bin/go vet ./...` in both `data` and `task`; run the PostgreSQL script normally and with `-race`, with required mode ensuring integration tests did not skip. Run `go test ./...` and `go vet ./...` in each of `core`, `http`, `event`, `admin`, `dashboard`, `data-dashboard`, `schedule` to catch dependency/API fallout. Run formatting checks, `git diff --check`, `go mod tidy -diff` in changed modules, and dependency scans for `github.com/riverqueue` (expect none). Historical explanatory references in the new design/plan are acceptable; active River code/config/dependencies/guidance are not.
- [x] Compare actual implementation to every approved-design section and every task in this plan. Record a requirement-to-source/test mapping and concrete test results in the progress file. Fix uncovered requirements and rerun only affected checks. A real external verification blocker must be reported explicitly rather than claiming full verification; environment/network/context limits are not permission to abandon remaining implementable tasks.
- [x] Commit `docs(task): document native persistence and verify complete replacement`. Report changed behavior, verification results and limitations, commit/branch, and worktree merge status if applicable. If a worktree was used and is unmerged, offer the option to merge. Do not claim implementation complete merely because this plan or an intermediate task is complete.

## Plan self-review

- Spec coverage: Data integration/atomicity/time/notifications → Tasks 1–2; models/options/retries → Task 3; publishing/transactions → Task 4; routing/capacity → Task 5; renewable ownership/recovery/retention → Task 6; lifecycle/multi-service/shutdown/River removal → Task 7; documentation and full verification → Task 8.
- Cross-task interfaces above use one set of names/signatures. Existing `data.Module` stays unchanged; added TaskOptions slice intentionally requires updating old comparability-based tests.
- Review-focus cases each have explicit tests in the owning tasks. The design's PostgreSQL and SQLite paths both receive real integration tests; PostgreSQL required mode prevents skipped tests from passing as verification.
- No product code was generated as part of this plan. Implementation must wait for the user to switch to Luna after reviewing this plan.

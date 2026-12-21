# Ezenki Lattice Task Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a persistent, module-scoped Task module with River-backed publication and execution on PostgreSQL and SQLite.

**Architecture:** Task borrows the one discovered Data module's database/sql pool. A dedicated channel and publishing loop per provider assign trusted owner keys; one private River worker routes jobs through module-specific queues. Existing Core strategies separate migrations from runtime execution, including publish-only services.

**Tech Stack:** Go 1.27, Core, Data/GORM, River v0.51.3, matching riverdatabasesql/riversqlite drivers, GORM SQLite and PostgreSQL adapters, standard library synchronization/logging, Docker PostgreSQL integration tests.

**Spec:** [Approved design](../specs/2026-12-21-ezenki-lattice-task-design.md). Read the entire design and this plan before implementation.

## Global Constraints

- Use Go 1.27, Core, Data, and River v0.51.3 with matching River driver versions.
- Do not add a root Go module or workspace. Existing Core and Data public APIs need no changes.
- No public signature contains River types.
- No custom execution scheduler, concurrency manager, module-specific concurrency settings, task-type registry, cross-module publishing API, transaction/outbox API, cron functionality, or new database abstraction.
- Listening is opt-in; request channels have a fixed capacity of 64; shutdown has a configurable 30-second default grace period; River queues all receive the same fixed internal `MaxWorkers: 100`.
- Use one private River job kind (`lattice_task`); return task handler errors to River unchanged.
- Queue names are `task_` plus lowercase, unpadded base32 of the full SHA-256 digest of the exact UTF-8 module key (57 characters total).
- TaskOptions use `ScheduledAt time.Time`, `MaxAttempts int`, `Priority int`; zero values preserve River defaults. Attempts: 0–32767; priority: 0–4, with 1 highest.
- Every confirmed request has its own capacity-one response channel; every async request has a nil response channel. Async acceptance is not persistence.
- Borrow Data's pool without closing or reconfiguring it. Only Initialize applies official River migrations; Run works without Initialize in the same process.
- Registration keys remain identical across processes publishing/executing the same module's tasks. Only local-provider queues are consumed.
- Publishing belongs in Run or later request handling. Before Run readiness, assigned publishers wait on caller context rather than accepting work.
- Preserve unfinished work and verification evidence in the progress file. Execute every approved task through verification; context transitions and milestones do not end implementation.
- Planning stays in Sol. Product implementation starts only after plan review and the user's switch to Luna. Do not switch models yourself.

## Review Focus

- A typed-nil or zero-value publisher and invalid JSON cannot panic or silently accept work: Task 2's `TestPublisherInvalidReceiverAndInput`.
- A provider starts publishing before Task.Run is scheduled: Task 4's `TestRunStartupPublicationWaitsForReadiness` must succeed without timing assumptions.
- Shutdown races a sender on a full channel: Task 2's `TestPublisherStopAccountsForAdmittedSenders` and Task 4's drain test account for every accepted request.
- SQLite's only pool connection is borrowed by a transaction: Task 5's `TestDatabaseIntegration/.../SingleConnectionCancellation` must cancel publication cleanly, and Task 6 documents the transaction restriction.
- A handler error occurs after doing work or a confirmed insert commits as cancellation occurs: Tasks 2 and 5 pin cancellation ambiguity, ID stability across retries, and repeated execution; Task 6 documents idempotency and no exactly-once promise.

## File map and boundaries

All paths below are relative to the repository root; module implementation uses package `task`.

| File | Responsibility |
| --- | --- |
| `task/go.mod`, `task/go.sum` | Independent project and pinned dependencies, local Core/Data replacements |
| `task/task.go` | Task, TaskOptions, PublishResult, and TaskProvider contracts |
| `task/config.go`, `task/config_test.go` | Config normalization, focused errors, input validation and snapshots |
| `task/publisher.go`, `task/publisher_test.go` | Caller-facing publisher methods and admission/readiness synchronization |
| `task/publishing.go`, `task/publishing_test.go` | Dedicated receiving/insertion loop, response delivery, async failure logging |
| `task/river.go`, `task/river_test.go` | Private queue/args/worker and concrete River client/migrator creation |
| `task/module.go`, `task/module_test.go` | Module/New, Setup discovery, assignment and dependencies |
| `task/lifecycle.go`, `task/lifecycle_test.go` | Initialize, Run startup, graceful stop/drain/join |
| `task/test_helpers_test.go` | Private provider fixtures, setup-only Core strategy, barriers, log capture |
| `task/integration_test.go`, `task/database_test.go` | Shared real-database suite and independent-pool fixtures |
| `task/scripts/test-postgres.sh` | Disposable PostgreSQL test runner, readiness and cleanup |
| `task/examples/deployment/main.go`, `task/examples/deployment/main_test.go` | Executable single/init/publisher/executor role example and role mapping tests |
| `task/README.md`, root `README.md`, `docs/architectures.md` | Module usage, deployment, database and jCodeMunch documentation |
| `docs/superpowers/plans/2026-12-21-ezenki-lattice-task-progress.md` | Persistent task state, evidence, remaining work and worktree/merge state |

Use focused files rather than a generic backend, lifecycle framework, or dependency-injection layer. Unit tests may use a private insertion function to create controlled barriers; production uses concrete River clients. New private names below define task boundaries, not a requirement to export them.

## Execution setup

- [ ] Read applicable AGENTS.md instructions and the required execution skill. Preserve the user's blocking-question rule: after asking any question, perform no more work until the response.
- [ ] Apply `superpowers:using-git-worktrees` at execution time. Detect an existing linked worktree/detached checkout first and discover native workspace tools before a manual worktree. Record path, branch, base commit and merged status; if staying in place, record that. If using a worktree, report its merge status and give the user a merge option at completion.
- [ ] Set the task command environment's PATH to include `/usr/local/go/bin`; do not repurpose HOME or CODEX_HOME. Baseline Go is 1.27.5. Run commands from each Go project.
- [ ] Use jCodeMunch `route`/source context to recheck the current Core lifecycle and Data API, refreshing a stale index when needed. Check real files before editing. Download pinned dependencies only once implementation is authorized, inspect resolved source, and index River's resolved module directory if useful. Do not base implementation on an unrelated current branch of River.
- [ ] Update progress after each task: completed steps, commit, tests/results, and exact remaining steps. Commit only task-owned paths, preserving unrelated staged changes.

### Task 1: Establish the isolated project and validated public task values

**Files:** Create `task/go.mod`, `task/go.sum`, `task/task.go`, `task/config.go`, `task/config_test.go`.

**Interfaces:**
- Produces `Config{Listen bool; ShutdownTimeout time.Duration}`, `Task{ID int64; Module string; Type string; Payload json.RawMessage}`, `TaskOptions{ScheduledAt time.Time; MaxAttempts int; Priority int}`, `PublishResult{TaskID int64; Error error}`.
- Produces `normalizeConfig(Config) (Config, error)` and `snapshotTask(taskType string, payload any, options *TaskOptions) (json.RawMessage, TaskOptions, error)`.
- Produces sentinel errors `ErrInvalidInput`, `ErrNotReady`, `ErrStopped`. TaskProvider and TaskPublisher are added together in Task 2; Module/New arrive in Task 4 so each intermediate commit compiles without placeholder lifecycle methods.

- [ ] **Write failing contract tests** named `TestNormalizeConfig`, `TestSnapshotTask`, and `TestSnapshotTaskRejectsInvalidInput`. Pin these assertions:

```go
// normalizeConfig(Config{}): Listen == false; ShutdownTimeout == 30*time.Second.
// Positive ShutdownTimeout is preserved; negative wraps ErrInvalidInput.
// snapshotTask("send", nil, nil): payload == "null"; options == (TaskOptions{}).
// Options boundaries: attempts 0, 1, 32767 and priorities 0, 1, 4 succeed.
// Attempts -1, 32768 and priorities -1, 5 wrap ErrInvalidInput.
// Empty/whitespace-only type, func payload, NaN, malformed RawMessage fail.
// Changing source RawMessage bytes or options after return leaves snapshot intact.
// Nonblank type is preserved verbatim; past ScheduledAt remains unchanged.
```

- [ ] **Run the new tests red.** Create the project manifest with Core/Data v0.0.0 replacements to `../core`/`../data`; pin River and both River drivers to v0.51.3, GORM/SQLite consistent with siblings, and a published PostgreSQL adapter compatible with the resolved GORM version. Run `(cd task && go test ./... -run 'Test(NormalizeConfig|SnapshotTask)' -count=1)`; expect missing contract/helper definitions. Install/tidy dependencies as code imports require, keeping matching River modules.
- [ ] **Implement the public values and helpers.** Use `json.Marshal`, an owned byte snapshot, copied options, the exact bounds above, and `%w` error wrapping. Do not add defaults that override River's zero options. No goroutines or DB work in these helpers.
- [ ] **Verify green and commit.** Run the targeted tests and `go test ./...` from `task`; expect PASS. Format and commit only Task 1 files as `feat(task): define validated task contracts`.

### Task 2: Implement publisher admission, per-request responses and publishing loops

**Files:** Create `task/publisher.go`, `task/publishing.go`, `task/publisher_test.go`, `task/publishing_test.go`; extend `task/task.go`; create reusable fixtures in `task/test_helpers_test.go`.

**Interfaces:**
- Consumes Task 1's values, snapshots and errors.
- Produces the exact public `TaskProvider` interface from the spec and `(*TaskPublisher).Publish(context.Context, string, any, *TaskOptions) (int64, error)` / `PublishAsync(context.Context, string, any, *TaskOptions) error`.
- Produces private `newTaskPublisher() *TaskPublisher`, `(*TaskPublisher).markReady()`, `(*TaskPublisher).stopAdmissions(cause error)`, and `runPublisher(ctx context.Context, owner string, publisher *TaskPublisher, insert insertTaskFunc) error`.
- `insertTaskFunc` is a private function type with signature `func(context.Context, string, string, json.RawMessage, TaskOptions) (int64, error)`; owner and type are its two strings. It is a narrow insertion seam, not a backend interface. Publisher fields contain no caller-changeable module key.
- `stopAdmissions` is idempotent, signals stopping, joins admitted send attempts, and then signals drain. `runPublisher` exits only once admissions are joined and every accepted request is resolved; cancellation causes remaining requests to fail, not disappear.

- [ ] **Write failing caller/loop tests** with explicit release channels in fake insertion functions:

```go
// TestPublisherInvalidReceiverAndInput: nil/zero receiver wraps ErrNotReady;
// invalid type/payload/options fail before enqueue; pre-cancelled context fails.
// TestPublisherResponseChannels: confirmed requests each have cap(response)==1,
// distinct response channels; async response == nil; no shared receiver.
// TestPublishWaitsForInsertOnly: block insert -> call pending; return ID 42 ->
// caller receives 42 even though no handler executes.
// TestPublishAsyncReturnsOnAcceptance: insertion gate closed; call returns nil;
// cancel caller; release gate; insert context remains active and insert succeeds.
// TestPublisherConcurrentResults: 128 unique payload markers -> exactly 128
// corresponding distinct IDs, each returned to its originating caller.
// TestPublisherSnapshots: mutate original data/options after async acceptance;
// insertion receives the original values and goroutine-supplied owner.
// TestPublisherBackpressureCancellation: blocked insert + 64 queued requests;
// next caller cannot enqueue; cancellation releases it with context error.
// TestPublisherConfirmedCancellation: cancel while queued/inserting/awaiting
// response; loop completes its one buffered send and handles the next request.
// TestPublisherCommitCancellationRace: insert records persistence then caller
// cancels; permit documented result/cancellation ambiguity, never retry insert.
// TestPublisherAsyncFailureLog: injected sentinel -> log contains owner/type,
// excludes payload; loop processes the next request.
// TestPublisherStopAccountsForAdmittedSenders: race 128 sends with stop on a
// saturated queue; every nil async return and accepted confirmed request has
// one insert/result or logged failure; no send after loop exit or panic.
```

- [ ] **Run red.** From Task: `go test ./... -run 'Test(Publish|Publisher)' -count=1`; expect undefined publisher/loop behavior or failed assertions.
- [ ] **Implement admission and public methods.** Allocate one request channel with capacity 64, private readiness/stopping/drain signals, and a mutex-guarded sender WaitGroup. Register senders under the same lock that gates stopping, preventing Add/Wait races. Wait for readiness/context/stopping; use cancellation-aware enqueue, defer sender Done, never hold a mutex during a blocking send, and never close request/response channels from callers. Methods are safe on nil/zero receivers.
- [ ] **Implement the loop.** Accept its trusted owner as a separate argument; insert serially for that publisher. Async requests retain only snapshotted data and use the publishing lifetime context. Confirmed requests use their caller context linked to publishing cancellation with `context.AfterFunc`/cleanup. Send exactly one buffered result, skip expired confirmed inserts, and log async insertion failures via `log.Printf`. On cancellation/drain, join admissions before accounting for the final queue. Return material drain failures to lifecycle while ordinary confirmed per-request failures remain request errors.
- [ ] **Verify green and commit.** Run targeted tests, then `go test -race ./...`; expect PASS with no goroutine blocked after cleanup. Use barriers or `testing/synctest` for ordering rather than short sleeps. Commit as `feat(task): add module-scoped task publishers`.

### Task 3: Add private River queues, dispatch and database integration

**Files:** Create `task/river.go`, `task/river_test.go`; extend `task/go.mod`/`task/go.sum` as imports require.

**Interfaces:**
- Consumes TaskProvider, TaskOptions and Config from earlier tasks.
- Produces `queueName(moduleKey string) string`, private `taskArgs{Module string; Type string; Payload json.RawMessage}` with `Kind() string == "lattice_task"`, and private `taskWorker.Work(context.Context, *river.Job[taskArgs]) error` embedding `river.WorkerDefaults[taskArgs]`.
- Produces `newRiverClient(db *gorm.DB, providers map[string]TaskProvider, config Config) (*river.Client[*sql.Tx], *rivermigrate.Migrator[*sql.Tx], error)`; all River types stay private. Worker provider maps are immutable once prepared.

- [ ] **Write failing queue/worker/client tests**:

```go
// TestQueueName: queueName("orders") ==
// "task_dqlivwya2ieoil4tgfcst4p2tqccp23dem6o3kk2lw2sw4asu4mq";
// length 57, regex ^task_[a-z2-7]{52}$; empty/Unicode/long keys succeed;
// "orders" != "Orders" and independent invocations agree.
// TestWorkerDispatch: job ID 42 reaches exact provider with Module/Type/Payload;
// two providers both accept type "send" without aliasing; sentinel error == want.
// TestWorkerRejectsInvalidEnvelope: unknown module, wrong queue, blank type,
// missing/malformed payload return errors without invoking any provider.
// TestRiverClientConfiguration: postgres selects riverdatabasesql, SQLite
// selects riversqlite; only local queues have MaxWorkers 100; soft-stop timeout
// matches Config; publish-only/zero-provider clients are not execution clients.
// TestRiverPreparationBeforeMigrations: empty reachable DB creates client and
// migrator without River tables or background execution; pool settings unchanged.
```

- [ ] **Run red.** `go test ./... -run 'Test(QueueName|Worker|River)' -count=1`; expect missing helpers/types or failed behavior.
- [ ] **Implement queue derivation and worker.** Use full SHA-256/base32, not lossy sanitization. Validate args before routing and compare job.Queue to the derived owner queue. Construct Task.ID from the job row. Return ProcessTask errors unchanged; leave panic recovery to River. Collision rejection belongs to provider discovery in Task 4.
- [ ] **Implement concrete client/migrator construction.** Borrow `db.DB()`, select dialect, reject unsupported/unusable pools, configure `PollOnly: true` for PostgreSQL, and add one worker privately. Only listening clients with providers get queues. Use the same driver for `river.NewClient` and `rivermigrate.New`; zero DB writes/goroutines in construction. Do not allocate a separate PostgreSQL listener pool or modify GORM callbacks/pool settings.
- [ ] **Verify green and commit.** Run targeted tests, `go test ./...`, `go vet ./...`; expect PASS. Commit as `feat(task): integrate private River workers and drivers`.

### Task 4: Wire discovery, migrations, runtime startup and graceful shutdown

**Files:** Create `task/module.go`, `task/lifecycle.go`, `task/module_test.go`, `task/lifecycle_test.go`; extend `task/test_helpers_test.go`.

**Interfaces:**
- Consumes Tasks 1–3. Produces `Module` embedding Core SetupModule/InitializeModule/RunModule, `New(Config) (Module, error)`, and the concrete module's lifecycle methods with Core's exact signatures.
- Setup returns `([]string, error)`, assigns publishers, stores concrete client/migrator/provider state, and creates the production `insertTaskFunc` adapter calling `client.Insert` with trusted owner args and mapped River InsertOpts. Later integration tests can replace only this private function for controlled failure/drain barriers.
- Initialize calls `migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)`. Run is one-shot, publishes readiness only after successful execution startup, and joins all owned services on stop.

- [ ] **Write failing discovery/initialization tests** using `core.RunLattice` with a local setup-only strategy to obtain the real manager; do not add Core registry constructors:

```go
// TestSetupDiscovery: exactly one distinct publisher/channel per provider,
// sorted one-time RegisterTasks calls; owner keys preserved; dependency ==
// []string{"shared-store"}, including arbitrary Data/Task registration names.
// TestSetupValidation: zero/two Data, wrong dialect, broken pool, duplicate
// concrete Task registrations return errors before any RegisterTasks call.
// TestSetupNoProviderDependencyCycle: provider depends on Task; Task depends
// only on Data; provider registration works before provider's own Setup.
// TestInitializeOnly: official River tables exist, no Run/insert/handler calls;
// zero providers and Listen false still migrate; cancelled migration errors.
// TestInitializeRepeatable: a second fresh Task instance migrates the same DB
// without removing a stored job; Task does not register River as Data models.
```

- [ ] **Run red**, then implement `New`, Setup, and Initialize. Validate config immediately in New. Reject repeated Setup/Run on the same instance safely; do not reassign retained publishers. Count concrete Task registrations rather than lifecycle-interface matches. Detect queue collisions before callbacks. Keep Core/Data unchanged. Add compile-time assertions for all lifecycle interfaces; implement Run in the next step of this same task before green verification.
- [ ] **Write failing runtime tests**:

```go
// TestRunStartupPublicationWaitsForReadiness: provider Run begins first;
// confirmed/async publication waits until successful Task runtime startup.
// TestRunOnlySkipsMigrations: initialized DB runs with a fresh Task; uninitialized
// DB yields startup/insert errors but no silently created River tables.
// TestRunPublishOnly: inserts persist with Listen false and never invoke handler.
// TestRunZeroProviders: Listen true with no queues waits/stops without River Start.
// TestRunStartupFailureReleasesWaiters: close/break DB after Setup; listeners
// cannot start; blocked publishers receive wrapped failure; loops all join.
// TestShutdownDrainsAcceptedRequests: block insert, fill channel, begin shutdown;
// reject new sends; release insert within grace; all accepted jobs accounted for.
// TestShutdownGraceDeadline: context-aware blocked insert/handler sees cancellation
// at grace expiry; pending confirmed calls return failure; async losses logged.
// TestShutdownHandlerCompletion: active handler released during grace finishes
// normally; no new tasks fetched after stop; no early handler-context cancellation.
// TestShutdownPoolOwnership: after Run joins, borrowed DB can still execute SELECT 1.
// TestStoppedAndRepeatedRun: calls return ErrStopped promptly, no second runtime
// or publisher reassignment is created; pre-cancelled Run starts no execution.
```

- [ ] **Implement Run/shutdown.** Create publishing lifetime detached from Run cancellation, start the provider loops, start River only with listening/local queues, then mark publishers ready. Ensure startup failures stop admissions/release waiters and join started loops. Stop admissions and River fetching at shutdown; drain publishers and wait for handlers concurrently under one grace deadline. Cancel inserts/handler contexts at the deadline with River Stop/StopAndCancel and join without abandoning goroutines. Choose River Start context semantics from pinned source so normal Core cancellation does not preempt grace. Return and log material drain/stop failures because Core suppresses Run errors after shared cancellation. Normal shutdown returns nil.
- [ ] **Verify green and commit.** From Task run `go test ./... -run 'Test(Setup|Initialize|Run|Shutdown|Stopped)' -count=1`, `go test -race ./...`, `go vet ./...`; expect PASS. Verify the startup/saturation tests do not rely on Run launch order. Commit as `feat(task): integrate Lattice lifecycle and graceful draining`.

### Task 5: Prove real PostgreSQL and SQLite execution semantics

**Files:** Create `task/database_test.go`, `task/integration_test.go`, `task/scripts/test-postgres.sh`; modify unit tests only for shared fixtures when necessary.

**Interfaces:**
- Consumes the complete public API and private River client for observations. Shared entry point `TestDatabaseIntegration` runs SQLite and PostgreSQL subtests. `LATTICE_TASK_POSTGRES_URL` supplies an external test DB; `LATTICE_TASK_REQUIRE_POSTGRES=1` makes missing PostgreSQL configuration fatal rather than skipped.
- Script runs disposable `postgres:18`, waits for `pg_isready`, exports test-only connection settings, runs `go test "$@" ./...` from Task, and removes its own container in a trap. It accepts flags such as `-race -count=1` and preserves the test exit status. Do not alter external DBs or delete unrelated containers.

- [ ] **Write the shared failing integration suite.** Each subtest gets fresh storage; SQLite uses a temp file, WAL/foreign keys/busy timeout and `SetMaxOpenConns(1)`. PostgreSQL uses a unique temporary schema and consistent search_path on every independent pool, cleaning only its owned schema. Check SQLite's compiled version is 3.45+ and JSONB functions actually work.

```go
// TestDatabaseIntegration/{sqlite,postgres}/Confirmed: Publish returns stored
// ID; job args owner == registration key; Type/Payload intact; blocked handler
// proves Publish does not wait for execution.
// .../Async: gate insert, observe return before persistence, cancel caller,
// release gate, observe stored row; injected async failure is logged.
// .../Options: defaults MaxAttempts==25/Priority==1; explicit attempts==3,
// priority==4, ScheduledAt honored; nil/zero opts use defaults; past time runs.
// .../Scheduled: handler's captured start time is not before ScheduledAt.
// .../Retry: first call returns sentinel, second succeeds; same persisted ID,
// Module/Type/Payload both attempts; River state completed and Attempt==2.
// .../Discard: always-failing handler with MaxAttempts==2 ends discarded at 2.
// .../Panic: handler panic is recorded as River failure rather than success.
// .../QueueIsolation: publisher owns A/B, executor has only A; A completes and
// B remains available; start B executor -> B completes on its local provider.
// .../MultiService: initialize via InitializeOnlyStrategy with Data+Task only;
// fresh independent publish-only RunOnlyStrategy stores tasks; separate executor
// RunOnlyStrategy processes its local queue without migration.
// .../Lifecycle: default strategy migrates and executes; repeat initialization
// preserves jobs; cancellation drains accepted requests; pool remains usable.
// .../SingleConnectionCancellation (SQLite): hold sole connection in a tx;
// confirmed Publish deadline expires; release tx; next publication succeeds.
```

- [ ] **Run the new suite red where behavior remains unproven**, using normal SQLite and the PostgreSQL script. Failures must expose actual missing behavior; do not disable tests to retain a prior green state. If behavior already passes, record that this task adds real-database coverage rather than manufacture a code change.
- [ ] **Complete only necessary production fixes.** Observe completion/retry/discard through River events or bounded DB state assertions. Use real River defaults; two total attempts keep retry tests bounded without a custom retry policy. Do not set production TestOnly, accelerate production polling/scheduler settings, or implement a scheduler in test helpers. Use bounded contexts sufficient for default cross-process polling; no sleeps as correctness evidence. Check IDs, queue state and provider calls, not only absence of errors.
- [ ] **Verify green and commit.** Run `go test ./... -count=1`, `./scripts/test-postgres.sh -count=1`, and `./scripts/test-postgres.sh -race -count=1` from Task. Require both database branches to execute; save the explicit PASS/failed summary in progress. Commit as `test(task): cover PostgreSQL and SQLite task lifecycle`.

### Task 6: Deliver executable deployment examples and module documentation

**Files:** Create `task/examples/deployment/main.go`, `task/examples/deployment/main_test.go`, `task/README.md`; modify root `README.md` and `docs/architectures.md`.

**Interfaces:**
- Example flags: `-role=single|initialize|publisher|executor`, `-database=sqlite|postgres`, `-dsn=...`, `-async` (publisher demonstration). A fixed owner key `orders` is used across roles. Invalid role/database fails before startup. No separate example Go module; it compiles within Task.
- Single uses default StandardStrategy/Listen true; initialize uses InitializeOnlyStrategy/Data+Task; publisher uses RunOnlyStrategy/Listen false; executor uses RunOnlyStrategy/Listen true. Runtime roles register the local owner module. Publisher calls the owner's public `Submit` method, never directly supplies module identity.

- [ ] **Write failing role tests** `TestRoleStrategyAndListening` and `TestInvalidRoleAndDatabase`. Assert exact strategy stage selections using a lifecycle trace (rather than comparing function values), listening booleans, stable owner key, and invalid flag errors. Keep tests focused on deployment behavior rather than mirroring CLI plumbing.
- [ ] **Implement the example and run tests green.** Provide JSON decoding in ProcessTask, error handling, signal context, and application-owned DB cleanup after Core returns. Configure SQLite DSN pragmas/pool in application code. Use standard log output for publication IDs and processing. Publisher can cancel its service after confirmed success or successful async drain; do not imply async acceptance is persistence.
- [ ] **Write README and deployment additions.** Include installation and Core/Data local replacements; exact public API; Config defaults; provider registration/retention; owner-only publishing via public module functions; both confirmation semantics; JSON snapshots; options/defaults/ranges; retries, cancellation ambiguity and idempotency; channels/backpressure and graceful shutdown; lifecycle restrictions; publisher-only operation; SQLite requirements/experimental status and transaction restriction; PostgreSQL polling latency; migration privileges and deployment ordering; shared keys and queue renames; test commands and PostgreSQL runner. Link from the root module list and add focused Task examples to architectures.md without rewriting unrelated modules.
- [ ] **Document jCodeMunch for developers and coding agents.** Show checkout of the application's matching Lattice revision, `order("index_folder", {path: absoluteCheckoutRoot, incremental: true})` with state-change opt-in in the tool envelope, use of returned repo ID with route/get_ranked_context/get_file_content, stale-index refresh, and Core/module navigation. Clarify tool JSON shape (`action`, `args`, `allow_state_change`) versus direct action arguments. Include pinned River dependency source discovery with `go list -m -f '{{.Dir}}' github.com/riverqueue/river` and indexing that directory after Go resolves it. Never hardcode this session's temporary repo ID/path or imply indexing installs Go dependencies.
- [ ] **Verify example behavior and commit.** Run `go test ./examples/...`, `go build ./examples/deployment`, and live single/init/publisher/executor role smoke runs against a temp SQLite file and PostgreSQL test storage. Observe accepted async work persisted during shutdown and executed by the matching owner. Test confirmed and async variants. Remove only generated binaries/test resources. Commit as `docs(task): explain publishing and deployment roles`.

### Task 7: Review the entire change, verify all requirements, and finish the branch

**Files:** Inspect every changed file; modify only issues found. Update progress and the plan's checkboxes. No unrelated refactors.

**Interfaces:** Consumes all tasks and the approved design. Produces a verified implementation, full requirement-to-evidence record, and explicit worktree/merge status.

- [ ] **Audit public surface and dependency isolation.** Confirm no exported River types, no way to supply/override owner identity, no task-type global uniqueness, no module-specific concurrency settings, no root go.mod/go.work, no shared response channels, and no pool ownership/config mutation. Inspect `go doc` and the module dependency list, plus searches for River imports outside Task's implementation/tests. Verify local replacement paths and matching River versions.
- [ ] **Run final checks.** `gofmt -l` reports no Go files; `go mod tidy -diff` in Task reports no changes; `git diff --check` succeeds. Run `go test ./...`, `go test -race ./...`, and `go vet ./...` separately in Task, Core, and Data. Require the real PostgreSQL suite to have passed against the final product code, repeating only if subsequent edits affect it. Run example checks if changed after Task 6.
- [ ] **Obtain whole-change review through the selected execution skill.** Focus on admission/stop races, bounded buffered replies, async context independence, initialization-only resource leaks, absent-provider queues, repeated IDs/retries, DB-driver behavior, and actual shutdown joining. Address material findings and rerun the relevant checks. Do not introduce a new approval checkpoint merely because one implementation phase has ended.
- [ ] **Compare against the entire approved plan and design.** Map discovery/registration to Task 4, owner scoping/publishing/context concurrency to Task 2, routing to Task 3, lifecycle/shutdown to Task 4, databases/retries/options/deployment isolation to Task 5, and documentation/examples/jCodeMunch to Task 6. Record every task complete or a genuine blocker with exact remaining steps. No partial milestone counts as implementation completion.
- [ ] **Finish with `superpowers:finishing-a-development-branch`.** Preserve verified work; avoid including unrelated changes in commits. Report what changed, key test evidence, real limitations, and branch/worktree location. If a worktree was used, state whether it has been merged and give the user the option to merge; do not silently merge or discard it. A user question blocks all further work until answered.

## Planning self-review

- Spec coverage: public API/validation → Tasks 1–2/4; provider discovery/keys → Task 4; River drivers/queues/routing → Task 3; publication semantics/context/shutdown → Tasks 2/4; migrations and deployment → Tasks 4–6; every requested test group → Tasks 2–5; module docs, examples and jCodeMunch → Task 6; whole-plan comparison → Task 7.
- Steps: each test group names assertions and its owning implementation; task interfaces pin all cross-task private names. Tests refer to Core's real registry through a custom setup-only strategy, without exposing new Core APIs. Each task ends with a compiling, independently testable deliverable.
- Type consistency: TaskProvider uses `Task` by value and `*TaskPublisher`; publication uses `*TaskOptions`; client/migrator transaction type is `*sql.Tx`; public constructors and lifecycle signatures match the approved design. Task 1 intentionally defers provider/publisher types to Task 2 and Module/New to Task 4.
- Review focus: all five identified failure classes have concrete tests in their owning tasks.
- Scope: no implementation or dependency installation occurred in Sol; this plan is comparable in size to the approved design. Database/script details are implementation choices within its scope. Execution approach remains for the user's plan review; Luna is the required implementation model.

# Ezenki Lattice Schedule Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Implement a standalone Schedule module for static duration, cron, and custom scheduled actions, with overlapping execution and graceful shutdown.

**Architecture:** Each registration owns a scheduling goroutine that calculates its next occurrence from current UTC time and waits with a cancellable timer. Each invocation runs in a separate tracked goroutine; shutdown joins scheduling loops before outstanding invocations. Registration freezes atomically when Run begins.

**Tech Stack:** Go 1.27, Core, `github.com/robfig/cron/v3` v3.0.1 (parser/Next only), standard-library synchronization and `testing/synctest`.

**Spec:** [Approved Schedule design](../specs/2026-12-21-ezenki-lattice-schedule-design.md). Read the complete design and plan before implementation.

## Global Constraints

- Use an independent `schedule/` Go module with module path `github.com/ezenki-hq/ezenki-lattice/schedule`, `go 1.27.0`, and a local Core replacement to `../core`.
- No dependencies on peer Lattice modules; Core is the lifecycle dependency. No Task integration or public cron-library types.
- Preserve the exact approved Action, Interval, ScheduledAction, Module, and New signatures.
- Registration is static and ends when Run begins; duplicate actions are allowed; nil and typed-nil actions are rejected.
- Support standard five-field cron expressions, use UTC exclusively, and reject timezone prefixes and descriptors.
- No centralized scheduling queue, polling mechanism, worker pool, concurrency limit, retry, timeout, persistence, distributed locking, or enable/disable setting.
- Run remains active until context cancellation, then joins scheduling goroutines before invocation goroutines. Invoke receives no context and finishes naturally.
- No root `go.mod` or `go.work`; no changes to existing Core/Task APIs or behavior.
- Planning stays in Sol. Product implementation starts after plan approval and the user's switch to Luna; do not switch the model yourself.
- Every user question blocks all work until the response. Once implementation begins, execute the entire plan through verification or a genuine blocker; preserve remaining work across interruptions in the progress file.

## Review Focus

- Typed nils of every nil-capable Go kind must fail without invoking user methods: Task 1/2 nil validation tests.
- Cron timezone prefixes, malformed field counts, and impossible calendar expressions must not panic, change timezone, or create an immediate busy loop: Task 1 cron tests.
- Cancellation inside Next or when a deadline becomes ready must suppress new dispatch: Task 3 cancellation-boundary tests.
- Multiple registrations of one stateful action may call Next concurrently; the scheduler must not deduplicate or serialize them globally: Task 3 independent-loop and duplicate-registration tests.
- Invocation accounting must remain valid while shutdown begins, including blocked invocation bodies: Task 3 natural-drain tests and race detection.

## File map

| Path | Responsibility |
| --- | --- |
| `schedule/go.mod`, `schedule/go.sum` | Independent project; Core replacement and pinned cron dependency |
| `schedule/action.go` | Public Action, Interval, ScheduledAction contracts |
| `schedule/interval.go`, `schedule/cron.go` | Private validated duration/cron wrappers |
| `schedule/module.go` | Module/New, registration state, nil validation, Setup/Initialize |
| `schedule/lifecycle.go` | Run, per-registration timers, invocation accounting and joins |
| `schedule/interval_test.go`, `schedule/cron_test.go` | Built-in scheduling and validation |
| `schedule/module_test.go`, `schedule/lifecycle_test.go` | Public registration, scheduling, cancellation, overlap, shutdown, Core integration |
| `schedule/examples_test.go` | Compile-checked public usage examples |
| `schedule/README.md` | API, semantics, examples, lifecycle, deployment and test commands |
| `README.md`, `docs/architectures.md` | Module discoverability and service-local scheduling guidance |
| `docs/superpowers/plans/2026-12-21-ezenki-lattice-schedule-progress.md` | Persistent execution state, checks, commits and worktree/merge status |

Keep the production implementation small. Private names below establish task boundaries, not additional exported APIs.

## Execution setup

- [x] Read the execution skill selected during plan review and applicable user/repository instructions. Native execution is recommended for this tightly connected, small module; no delegation has yet been selected.
- [x] Apply `superpowers:using-git-worktrees` at execution time, respecting existing worktree/detached-checkout detection and any native workspace tools. Record actual branch/path/base/merge status; do not assume prior modules' progress files describe the current checkout. If using a worktree, report merge status and provide the merge option at completion.
- [x] Add `/usr/local/go/bin` to the task command PATH; Go 1.27.5 is installed but absent from default PATH. Run Go commands from the relevant project directory.
- [x] Recheck clean/dirty status and current source. Use jCodeMunch `route` for lifecycle callers/impact and verify relevant actual files before editing; repo ID discovered during planning was `ezenki-hq/ezenki-lattice`.
- [x] Preserve task-owned changes only in commits. Update the progress file after each task with completed/remaining work, checks and results. Do not add approval checkpoints between implementation tasks.

### Task 1: Define action contracts and validated built-in schedules

**Files:** Create `schedule/go.mod`, `schedule/go.sum`, `schedule/action.go`, `schedule/interval.go`, `schedule/cron.go`, and their focused tests. Put shared nil validation in `schedule/module.go` if needed; the public Module arrives in Task 2.

**Interfaces:** Produce the exact public Action/Interval/ScheduledAction interfaces from the spec and private constructors `newIntervalAction(time.Duration, Action) (ScheduledAction, error)` and `newCronAction(string, Action) (ScheduledAction, error)`. Both wrappers forward Invoke to the original Action. Use a private `isNilAction(Action) bool` helper shared with Register; inspect reflect kinds before calling IsNil.

- [x] **Write failing built-in tests.** `TestIntervalValidation` rejects 0, `-time.Nanosecond`, nil and typed-nil actions; accepts positive nanosecond and hour intervals. `TestIntervalNext` asserts `Next(after).Equal(after.Add(duration))` and UTC output for fixed non-UTC inputs; a later after value produces a later current-time-based result. `TestBuiltInInvoke` asserts wrappers invoke the original action exactly once per direct call.
- [x] **Write failing cron tests.** `TestCronValidation` accepts `*/5 * * * *`, `0 9 * * MON-FRI`, lists/ranges and surrounding whitespace; rejects blank, four/six fields, seconds/year fields, invalid ranges/steps, `@daily`, `@every 1m`, `TZ=UTC`, `CRON_TZ=America/New_York`, and malformed prefix-only inputs without panic. `TestCronNextUTC` verifies `0 9 * * *` after `2026-12-21T08:59:30Z` gives `2026-12-21T09:00:00Z`, exact-boundary input gives the following day, non-UTC input yields the same instant, and later input skips missed occurrences. `TestCronNoOccurrence` asserts `0 0 31 2 *` yields nil. Test typed nils with pointer, function, map, slice and channel action fixtures.
- [x] **Run red.** From Schedule: `go test ./... -run 'Test(Interval|Cron|BuiltIn)' -count=1`; expect missing definitions before the implementation. Initial module metadata and test fixtures may be added to make the test command runnable.
- [x] **Implement wrappers and contracts.** Pin cron v3.0.1 when importing it. Validate exactly five whitespace-separated fields and reject timezone prefixes before invoking the parser. Configure only Minute/Hour/Dom/Month/Dow. Duration uses after.UTC().Add; cron calls parsed.Next(after.UTC()) and maps zero to nil. Do not instantiate cron.Cron or add parser/scheduler abstractions.
- [x] **Verify green and commit.** Run the focused tests and `go test ./... -count=1`; inspect resolved v3.0.1 parser/spec source to confirm UTC and zero-time behavior. Commit task-owned paths as `feat(schedule): define actions and built-in intervals`.

### Task 2: Implement public registration and the complete scheduling lifecycle

**Files:** Create/complete `schedule/module.go`, `schedule/lifecycle.go`, `schedule/module_test.go`, `schedule/lifecycle_test.go`.

**Interfaces:** Produce `Module` embedding Core's SetupModule/InitializeModule/RunModule and the three specified registration methods; `New() Module` returns a private module. Lifecycle signatures match Core, including manager/key arguments. Registration methods return error only. Setup returns `nil, nil`; Initialize returns nil. Do not require Schedule.Setup to run before another module registers actions.

- [x] **Write failing public registration tests.** `TestRegistrationValidation` exercises all three methods with nil/typed-nil actions, invalid durations/expressions, and valid registrations. Failed attempts leave no schedule behind. `TestRegistrationDuplicates` registers one action twice and observes two invocations. `TestRegistrationClosesAtRun` rejects registration through every method during Run and after shutdown. `TestRunCannotRepeat` rejects a second/concurrent Run. Use errors/non-errors as assertions without inventing public sentinel errors.
- [x] **Write failing scheduling tests.** Using `testing/synctest`, `TestRunFutureDeadline` proves no invocation before its deadline and invocation at the deadline; `TestRunImmediate` covers equal, past and non-nil zero timestamps. `TestRunBuiltInSchedules` exercises both RegisterInterval and RegisterCron through Run, verifying the initial duration delay and minute-boundary cron firing. `TestRunNilTerminatesSchedule` proves no invocation or subsequent Next call after nil. `TestRunStaysActive` covers an empty registry and all-terminated schedules. `TestRunFreshCurrentTime` verifies each Next receives fresh UTC current time rather than a previous scheduled deadline. `TestRunPreCancelled` starts no invocations and closes registration. Create contexts/channels inside each synctest bubble and place t.Run outside bubbles; use synctest.Wait after fake-time advancement before asserting.
- [x] **Run red.** From Schedule: `go test ./... -run 'Test(Registration|Run)' -count=1`; expect missing public/lifecycle behavior.
- [x] **Implement Module/New and registration.** Keep mutex, started flag, and action slice private. Register validates nil and appends under the mutex unless started. Wrapper registration methods construct the Task 1 wrappers and call Register. Run takes the same mutex to reject repeat runs, permanently set started, and snapshot registrations. Setup/Initialize neither reset state nor start goroutines.
- [x] **Implement Run and its private scheduling loop.** Start one scheduling goroutine per snapshot entry. Check cancellation before/after Next, wait only for future timestamps with timer/ctx select, stop timers on cancellation, and check cancellation before launch and inside each invocation goroutine. Use separate local scheduling/invocation wait groups. Invoke is never awaited by a scheduling loop; Run waits on ctx.Done(), then scheduling.Wait(), then invocation.Wait(), and returns nil. Calls to Next/Invoke occur outside the registration mutex. Do not add panic recovery, polling, sleeps, retry, or action contexts.
- [x] **Verify green and commit.** Run `go test ./... -count=1`, `go test -race ./... -count=1`, and `go vet ./...` from Schedule. Commit as `feat(schedule): register and run independent schedules`.

### Task 3: Prove independent execution, cancellation and Core integration

**Files:** Extend `schedule/lifecycle_test.go` and `schedule/module_test.go`; fix production files only where behavioral tests expose a defect.

**Interfaces:** Consume the public Schedule API and Core RunLattice/strategies. Test fixtures may implement ScheduledAction with callbacks; shared mutable state must use atomics/mutexes. Use actual Core registry access through a registering fixture's Setup rather than changing Core or constructing its private registry.

- [x] **Add overlap tests.** `TestOverlappingInvocations` blocks the first invocation, advances fake time, observes a second invocation before releasing the first, and proves Next proceeds while Invoke is blocked. `TestIndependentSchedulingLoops` blocks one custom Next behind a test gate while another registration still fires. `TestDuplicateActionConcurrentNext` registers the same concurrency-safe custom action twice and uses barriers to prove both Next calls enter independently.
- [x] **Add shutdown tests.** `TestShutdownInterruptsTimer` cancels a far-future wait and observes prompt return without invocation. `TestCancellationDuringNext` cancels before allowing a gated Next to return a past timestamp and observes no invocation. `TestCancellationAtDeadline` makes cancellation and timer readiness coincide and asserts no dispatch when cancellation is already observable. `TestShutdownWaitsForInvocations` starts multiple blocked invocations, cancels, proves no further Next/Invoke starts, verifies Run remains blocked, then releases each action and observes Run return only after all finish naturally. Always release test gates in cleanup so failures do not leak goroutines.
- [x] **Add lifecycle integration tests.** `TestLatticeStrategies` proves StandardStrategy and RunOnlyStrategy execute Setup-registered schedules while InitializeOnlyStrategy registers but never invokes/starts Next. A registrar discovers `schedule.Module`, registers in Setup and returns the discovered Schedule key; verify success with arbitrary keys and a missing dependency failure. `TestSetupPreservesRegistration` explicitly covers registrations before and after Schedule.Setup/Initialize. `TestServicesExecuteIndependently` creates two Schedule instances with identical schedules and proves both fire.
- [x] **Exercise registration/start concurrency.** `TestRegistrationRunRace` races admissions with startup and verifies every successful registration appears exactly once, rejected registrations never execute, and repeat Run never duplicates scheduling loops. Use barriers and bounded observation instead of depending on goroutine launch order.
- [x] **Verify and fix.** Run targeted new tests with `-count=1`, then `go test -race ./... -count=1 -timeout=120s`. Tests may already pass; record added behavioral coverage without manufacturing production changes. Commit as `test(schedule): cover concurrency and graceful shutdown`.

### Task 4: Document the API and deliver compile-checked examples

**Files:** Create `schedule/README.md`, `schedule/examples_test.go`; update root `README.md` and `docs/architectures.md`.

**Interfaces:** Examples use package `schedule_test`, only public APIs, and no new dependencies. Define a local function-backed Action adapter and custom schedule types in example code; do not expand the product API for example convenience.

- [x] **Write compile-checked examples.** Include `ExampleModule_RegisterInterval`, `ExampleModule_RegisterCron`, `ExampleModule_Register`, `Example_oneTime`, `Example_finite`, `Example_immediateThenRecurring`, and `Example_setupRegistration`. Use construction/registration and deterministic Next values without launching unbounded example services or waiting real cron minutes. A one-time action advances scheduling state in Next before returning its timestamp, then returns nil; a finite action counts scheduling decisions in Next; immediate-then-recurring returns after on its first Next and after.Add(interval) later. Explain invocation ordering is not guaranteed. Setup registration discovers exactly the intended module, checks registration errors, and returns its real key as a dependency.
- [x] **Write module documentation.** Cover public interfaces/methods; positive duration, five-field UTC cron and nil validation; registration closure/duplicates; no missed-execution replay; first-duration delay; custom past/zero timestamps and nil termination; Next/Invoke concurrency and repeated-registration concurrency; timer cancellation and ordered natural drain; no context/timeout for Invoke; prompt-return requirement for Next; no panic recovery; Run persistence with no actions; fresh module per Run. Note the cron library returns zero when no match is found within its bounded search horizon, which terminates that registration.
- [x] **Document integration/deployment.** Explain Setup order independence and dependency keys, no-op Initialize, Standard/RunOnly/InitializeOnly behavior, no peer module dependencies, and service-local module maps. Explicitly state identical schedules in multiple running services execute independently and there is no distributed coordination. Link Schedule in the root module list and add a focused scheduling section to architectures.md without changing unrelated guidance.
- [x] **Verify and commit.** Run `go test ./... -count=1` (including example compilation), inspect `go doc .` and `go doc Module`, and check documentation against all seven requested example categories. Commit as `docs(schedule): explain scheduling and service lifecycle`.

### Task 5: Audit the entire approved scope and finish verification

**Files:** Inspect all task-owned changes; update plan checkboxes and progress evidence. Fix material defects only.

**Interfaces:** Produce the fully verified implementation and explicit branch/worktree state. Completion is measured against the entire design and plan, not a phase boundary.

- [x] **Audit requirements.** Map interfaces/wrappers/UTC to Task 1; registration/no-op stages/per-action loops to Task 2; overlap/termination/shutdown/Core strategies to Task 3; every documentation/example/deployment requirement to Task 4. Confirm all out-of-scope features remain absent, dependencies are only Core/cron/stdlib, and no peer module or Core API changes were introduced.
- [x] **Review the complete change using the selected execution skill.** Focus on timer/cancellation races, invocation admission checks, WaitGroup Add/Wait ordering, typed nils, cron zero-time results, blocked custom methods, and clean test shutdown. Address findings and rerun affected checks. Delegation/reviewer model follows the approved execution method; no alternate implementation model replaces Luna.
- [x] **Run final Schedule checks.** From Schedule with `/usr/local/go/bin` on PATH: `go test ./... -count=1 -timeout=120s`; `go test -race ./... -count=1 -timeout=120s`; `go vet ./...`; `go mod tidy -diff`; `go list -m all`; and `gofmt -l .`. Expect tests/vet/tidy success, dependency isolation, and no gofmt output. Run checks on the final product code and repeat only if relevant edits or findings justify it.
- [x] **Run Core regression checks.** From Core: `go test ./... -count=1 -timeout=120s` and `go test -race ./... -count=1 -timeout=120s`. From repository root: `git diff --check`. Record exact results and any genuine blockers; tests in unrelated DB-backed modules are unnecessary unless the implementation unexpectedly changes them.
- [x] **Compare actual implementation against every approved task.** Mark complete only when all tasks and required verification are satisfied. Preserve precise remaining steps for any genuine blocker. Use `superpowers:verification-before-completion` and the execution skill's branch-finishing workflow.
- [x] **Finish and report.** Commit only task-owned changes, report key behavior and test evidence, and state actual branch/path and merge status. If a worktree was used, explicitly offer the user the option to merge; do not silently merge or discard it. Asking that question stops all work pending the response.

## Planning self-review

- Spec coverage: exact API, duration/cron semantics and validation → Tasks 1–2; static registration/common mechanism → Task 2; per-action loops, immediate behavior, nil and persistent Run → Tasks 2–3; independent overlap and ordered shutdown → Tasks 2–3; all lifecycle/deployment modes → Tasks 3–4; documentation and every requested example → Task 4; race detection and whole-plan audit → Task 5.
- Type consistency: New returns Module without error; Action.Invoke has no parameters/results; Interval.Next accepts time.Time and returns *time.Time; registration returns error; lifecycle signatures use context.Context, *core.ModuleManager, string.
- Review focus: each of the five listed failure classes has named owning tests. Custom time.Time{} means immediate; only cron library's internal zero result maps to nil.
- Scope/proportion: tasks stay within the lightweight scheduler; no executable CLI, persistence, clock abstraction, or worker framework is introduced. Example compilation and synctest avoid slow wall-clock scheduling tests.
- Handoff: design is approved, implementation plan is awaiting review, native execution is recommended, and the user must switch from Sol to Luna before product implementation. No product code or dependencies have been added during planning.

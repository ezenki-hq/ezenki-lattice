# Lattice Initialization Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Support independent module lifecycle stages, function-based execution strategies, dependency-ordered initialization, and both single-service and initialization-job/runtime deployments.

**Architecture:** RunLattice validates and snapshots registrations, then invokes an ordinary strategy function with the shared ModuleManager. StandardStrategy, InitializeOnlyStrategy and RunOnlyStrategy compose private lifecycle helpers; developers implement other stage sequences themselves. A pure layered Kahn resolver validates all registered nodes before built-in strategies initialize or run modules.

**Tech Stack:** Go 1.27, standard library in Core, existing GORM/SQLite/Chi/Huma modules and testing/synctest.

**Spec:** `docs/superpowers/specs/2026-12-20-lattice-initialization-design.md` (user approved; StandardStrategy naming correction included).

## Global Constraints

- Use Go 1.27 and the standard library in Core.
- No graph library, distributed coordination or locking, readiness protocol, dependency versions, dependency injection framework, or separate dependency module.
- External infrastructure orders services.
- Setup, Initialize and Run are independent optional module interfaces.
- RunLattice accepts zero or one strategy function; omission means StandardStrategy.
- Do not add exported stage executors, a public lifecycle/session object, or registry state guards.
- All setup callbacks finish before dependency resolution; setup cannot assume another module completed setup.
- Every registered module is a graph node; dependency layers order initialization only. All implemented Run callbacks start concurrently.
- Built-in strategies validate dependencies in all three modes. Custom strategy orchestration belongs to the developer.
- Keep existing APIs except the approved Setup return change, optional Run, and function-based RunLattice extension. Do not silently support legacy Setup.
- Work in Luna after handoff. Use the user-supplied execution method: implement in this session using executing-plans. Continue through all tasks and verification without milestone pauses; stop only for a genuine blocker or a user question, which is blocking.
- Track task completion and evidence in `docs/superpowers/plans/2026-12-20-lattice-initialization-progress.md`. Before declaring completion compare the actual result against this entire plan and all nine user requirement sections.

## Review Focus

1. A cycle with downstream blocked nodes must name a real closed cycle, not incorrectly call every blocked node cyclic (Task 1).
2. Metadata-only modules, typed nils, empty keys and aliased instances must remain valid registry cases with correct per-key callbacks (Task 2).
3. Cancellation during a failing initialization must join peers without hiding the module failure; cancellation of an initialization job must not report success (Task 2).
4. Repeated initialization followed by runtime with a smaller registration set must preserve credentials and previously provisioned permissions without persistent startup writes (Task 3).
5. Dynamic discovery with custom registration keys and constructor-ready contributors must resolve without invented reverse dependencies or setup-order assumptions (Task 4).

## File map and execution conventions

- `core/dependencies.go`: pure graph validation and layered ordering; `core/dependencies_test.go`: graph cases.
- `core/manager.go`: registration alias, optional interfaces, existing discovery; `core/lattice.go`: validation and strategy dispatch; new `core/strategies.go`: exported strategy compositions; new `core/lifecycle.go`: private setup/initialize/run execution.
- `core/strategies_test.go`, `core/initialize_test.go`, existing Core tests: lifecycle guarantees and custom strategies.
- `data/initialization.go` and `admin/initialization.go`: migration and persistent provisioning extracted from local setup.
- Existing module files, fixtures and READMEs: Setup signature, actual dependency declarations, lifecycle documentation.
- Both `examples/server/main.go` files and new example tests: strategy selection and initialization ownership; new `data-dashboard/examples/server/initialization.go`: transactional example seed initialization.
- `docs/architectures.md`: deployment guide and Mermaid diagrams; root README links to it.

Set `PATH=/usr/local/go/bin:$PATH` for Go commands; the installed binary is Go 1.27.5. Each of the seven projects has its own go.mod; run commands from that directory. No workspace-wide root `go test ./...` command. Keep existing go.mod replacements. Baseline `go test ./...` passed in all seven projects before changes.

Use rg for current source searches and jCodeMunch for symbol impact. The existing jCodeMunch index is stale (at least 54 files); its RunLattice hierarchy identified 45 callers but is not an exhaustive current inventory. Check current source directly; refresh the index if useful. Before editing RunLattice/Setup, inspect their callers rather than assuming changing the production modules is enough.

At execution start read applicable AGENTS.md and relevant execution/TDD/verification skills. Detect whether already in a managed worktree before creating one. If creating an isolated worktree, follow using-git-worktrees, record its branch/path and baseline revision, and ensure planning artifacts are available there. Do not merge it automatically: at completion state whether merged and give the user the option to merge. Do not disturb pre-existing worktrees or unrelated user changes.

Each task follows red/green verification and a scoped commit. Preserve existing features while updating stale tests that explicitly encode superseded lifecycle behavior. Tiny context deadlines in Admin setup tests should be replaced by bounded tests using InitializeOnlyStrategy where initialization completion is the actual assertion; do not mask initialization races by increasing arbitrary sleeps.

---

### Task 1: Pure layered dependency resolver

**Files:** Create `core/dependencies.go`, `core/dependencies_test.go`.

**Interfaces:** Produce `func ResolveDependencies(dependencies map[string][]string) ([][]string, error)`. Keys enumerate all nodes; values name their prerequisites. No module instances or lifecycle callbacks enter this function.

- [ ] **Step 1: Add table-driven failing resolver tests.** Assert these exact ordered layers (within-layer keys sorted):

  | Input | Expected |
  | --- | --- |
  | nil / empty map | no layers, nil error |
  | `a: nil, b: [a], c: [b]` | `[[a], [b], [c]]` |
  | `a: nil, b: [a], c: [a], d: [b,c]` | `[[a], [b,c], [d]]` |
  | `a: nil, b: [a,a], z: nil` | `[[a,z], [b]]` |
  | `a: [missing]` | error containing `a` and `missing` |
  | `a: [a]` | error identifying self dependency and `a` |
  | `a: [b], b: [a], c: [b]` | error showing `a -> b -> a` (or equivalent closed path), not identifying c as cyclic |
  | `"": nil, b: [""]` | `[[""], [b]]` |

  Add TestResolveDependenciesPreservesInput and TestResolveDependenciesDeterministic with repeated resolution. Compare nested layers with reflect.DeepEqual and maps/slices before and after; accept nil or empty outer slice for an empty graph.
- [ ] **Step 2: Run** `go test -run TestResolveDependencies ./...` in core; expect failure because ResolveDependencies is undefined.
- [ ] **Step 3: Implement** ResolveDependencies using deduplicated prerequisites, reverse adjacency lists, indegrees and sorted frontiers. Validate missing/self edges before Kahn traversal; if nodes remain, DFS the residual graph to report a concrete cycle. Return no partial successful ordering on error.
- [ ] **Step 4: Run** `go test ./...` in core; expect PASS.
- [ ] **Step 5: Commit** only the resolver and its tests: `feat(core): resolve module dependencies in ordered layers`. Update the progress log.

### Task 2: Optional stages and composable strategy functions

**Files:** Modify `core/manager.go`, `core/lattice.go`, `core/manager_test.go`, `core/setup_test.go`, `core/lattice_test.go`; create `core/strategies.go`, `core/lifecycle.go`, `core/strategies_test.go`, `core/initialize_test.go`. Mechanically update Setup signatures in `admin/module.go`, `dashboard/module.go`, `data-dashboard/module.go`, `event/module.go`, `data-dashboard/examples/models/models.go`, `data/integration_test.go`, `http/lifecycle_test.go`, `admin/module_test.go`, and affected direct-call tests in `data-dashboard/integration_test.go`. Update static Run calls in `data/module_test.go` and `http/lifecycle_test.go` for the now-optional interface.

**Interfaces:** Consume Task 1 resolver. Produce the exact public signatures in the approved design: `Module = any`; `SetupModule.Setup(...) ([]string,error)`; `InitializeModule.Initialize(...) error`; `RunModule.Run(...) error`; `RunStrategy func(context.Context,*ModuleManager) error`; `RunLattice(ctx context.Context, modules map[string]Module, strategies ...RunStrategy) error`; `StandardStrategy`, `InitializeOnlyStrategy`, `RunOnlyStrategy`, each `func(context.Context,*ModuleManager) error`. No exported lifecycle helpers.

- [ ] **Step 1: Add failing strategy/optional-interface tests.** TestRunLatticeStrategies asserts omitted and explicit StandardStrategy record setup→initialize→run, InitializeOnlyStrategy records setup→initialize then returns, RunOnlyStrategy records setup→run. Use distinct concrete fixture types for all eight subsets of optional stages (including a metadata-only registration); a fixture implementing every method with nil fields does not prove optional interfaces. TestCustomStrategy verifies one invocation, full registry visibility, unchanged manager identity across developer-owned stage calls, pure resolver use, return without cancellation, and errors.Is preservation. TestRunLatticeStrategyValidation covers explicitly nil and multiple functions without callback invocation. Extend registry tests for metadata-only discovery, empty keys, aliases and typed nil values.
- [ ] **Step 2: Add failing initialization/cancellation tests.** Use testing/synctest and channels: TestInitializeLayerConcurrency requires two same-layer callbacks both enter before release; TestInitializeLayerBarrier blocks the next layer until both finish; TestInitializeThroughNonInitializer proves a non-initializing node preserves transitive ordering. TestLifecycleFailureStages checks key, stage and errors.Is for setup/initialize/run. TestInitializeFailureJoinsPeers requires a canceled sibling to exit before return and forbids later layers/Run. TestStrategiesValidateDependencies table-tests missing/circular/self edges under all three strategies and confirms every Setup completed before resolution. TestLifecycleCancellation covers before setup, in setup/initialize, between layers, before Run and during Run; initialize-only returns context.Canceled/DeadlineExceeded and normal Standard/RunOnly shutdown returns nil. A callback returning context.Canceled with active parent remains a module failure. Preserve first-failure precedence and error suppression after parent-initiated shutdown.
- [ ] **Step 3: Run** `go test ./...` in core; expect new API/test failures.
- [ ] **Step 4: Implement the interfaces, runner and private helpers.** RunLattice validates nils and strategy arity, snapshots modules and creates the shared manager/context, invokes the function and returns its error. StandardStrategy composes setup→resolve→initialize→run; InitializeOnlyStrategy composes setup→resolve→initialize; RunOnlyStrategy composes setup→resolve→run. All use the same private helpers; no enum, function-identity checks, mode dispatcher, lifecycle object or exported stage executor. Copy dependency slices during setup and include every registration. Initialize each layer concurrently, cancel/join peers on failure, then gate the next layer. Keep Run concurrent across all dependencies and wait until cancellation even for zero RunModule registrations. All active work must be joined. Keep the standalone resolver independent of contexts and callbacks; check cancellation around it.
- [ ] **Step 5: Migrate existing fixtures and signatures.** Change each Setup return to `([]string,error)` and return `nil, err` / `nil, nil` initially; actual module dependencies are assigned in Tasks 3–4. Update direct calls to receive both values. Keep existing module Run methods for compatibility, using explicit RunModule assertions for static callers if needed. Revise TestRunLatticeWithAlreadyCanceledParent to require no callback invocation; preserve existing empty-registry/default-mode waiting, alias per-key callback, concurrent registry and worker cleanup tests. Do not remove superseded tests without replacement assertions.
- [ ] **Step 6: Run** `go test ./...` in core, data, event, http, admin, dashboard and data-dashboard; expect PASS. Existing module behavior is otherwise unchanged at this point. Run `go test -race ./...` in core for new concurrency code.
- [ ] **Step 7: Commit** this API migration and lifecycle implementation: `feat(core): add independent lifecycle stages and function strategies`. Record actual passing checks in the progress log.

### Task 3: Data migration and Admin persistent initialization

**Files:** Modify `data/module.go`, `data/integration_test.go`, `data/module_test.go`, `admin/module.go`, `admin/module_test.go`, `admin/permissions_test.go`, `admin/events_test.go`, `admin/pipeline_setup_test.go`; create `data/initialization.go`, `data/initialization_test.go`, `admin/initialization.go`, `admin/initialization_test.go`. Update other Admin fixtures only where their lifecycle assumptions change; isolated CRUD tests may keep their explicit migration fixture.

**Interfaces:** Consume InitializeModule and the strategy functions from Task 2. Both concrete Data and Admin modules implement `Initialize(context.Context,*core.ModuleManager,string) error`. Keep the existing public provider interfaces' capabilities; add compile-time assertions to verify the concrete optional interfaces. Private state holds selected DB/providers, prepared permissions and queued bootstrap events.

- [ ] **Step 1: Add failing Data integration tests.** TestDataInitializeRegisteredSchemas uses a fresh SQLite file and a Setup-only registrar returning its discovered Data key; assert no tables after setup alone and all tables after InitializeOnlyStrategy. TestDataInitializationRepeatable asserts a second initialization does not lose rows. TestRunOnlyDoesNotMigrate asserts no table creation on a fresh DB when no runtime DB operation is performed. Cover zero registered models, context cancellation, and a migration failure by precreating a SQLite view with the model's explicit TableName (`initialization_articles`), causing its table creation to fail; error must contain Data key and `initialize`. Remove the pre-run migration from TestCoreDataGORMIntegration to prove normal operations follow framework migration.
- [ ] **Step 2: Add failing Admin tests.** TestAdminSetupHasNoPersistentWrites uses a developer setup-only strategy and a fresh DB; assert schema registration/local provider state without tables or persistent records. TestAdminInitializationLifecycle asserts fresh initialization migrates all six tables before permissions/role/account creation; no Run is entered. Repeat with newly constructed modules against the same DB and assert unchanged administrator ID/password hash, protected role count of one, permission metadata updates and retention. TestAdminRuntimeDoesNotInitialize starts fresh module instances with RunOnlyStrategy against that initialized DB, omits a previous permission contributor and supplies different bootstrap credentials; intercept DDL and startup INSERT/UPDATE to assert none occur, verify original records remain and normal login/CRUD works. Run callback CRUD and periodic expired-attempt cleanup remain legitimate runtime writes and must not be confused with startup provisioning.
- [ ] **Step 3: Add failure/dependency assertions.** Preserve bootstrap conflict rollback, existing role-name conflict behavior and queued event delivery in StandardStrategy. Setup missing/ambiguous Data, ambiguous Event, invalid authentication steps and schema collisions still fail. TestAdminDependencyKeys records Setup results with nonstandard Data/Event/authentication registration keys and asserts exactly the service dependencies; static permission contributors do not add reverse edges. Replace TestMissingApplicationMigrationFailsSetup with a fresh-database initialization success test and a separate initialization-failure assertion.
- [ ] **Step 4: Run** focused new tests in data/admin; expect behavior failures before implementation (not test fixture mistakes).
- [ ] **Step 5: Implement Data Initialize and split Admin Setup/Initialize.** Data snapshots all registered definitions in sorted-key order, migrates their concrete model values via a context-bound GORM session and is a no-op for no schemas. Keep connection ownership with the application. Admin Setup registers excluded models and prepares permissions/pipeline/fingerprint/providers without querying for table presence or writing rows; return actual selected Data, optional Event and authentication-step keys. Move the existing permission/protected-role/bootstrap transaction into Initialize after migration. Preserve bootstrap account/password semantics and transaction rollback; propagate previously unhandled database query errors. Retain Run's queued event emission and periodic cleanup, without inventing cross-process bootstrap event replay.
- [ ] **Step 6: Run** `go test ./...` in data and admin, then dashboard and data-dashboard; expect PASS. Run `go test -race ./...` in data and admin, with deterministic lifecycle fixtures replacing setup timeout assumptions.
- [ ] **Step 7: Commit** `feat(data,admin): initialize schemas and administrator state through lifecycle`. Update progress and list any existing fixture migrations intentionally retained for isolated tests.

### Task 4: Declare discovered service dependencies and preserve setup independence

**Files:** Modify `http/module.go`, `http/module_test.go`, `http/lifecycle_test.go`, `event/module.go`, `event/module_test.go`, `dashboard/module.go`, `dashboard/module_test.go`, `data-dashboard/module.go`, `data-dashboard/integration_test.go`, `data-dashboard/examples/models/models.go`, `data/integration_test.go`; create `data-dashboard/lifecycle_test.go` for full composition coverage. Adjust other provider fixtures only as needed.

**Interfaces:** Setup returns actual locally registered service keys via the approved signature. HTTP's existing resolveListeners keeps its signature. Data Dashboard's key must still equal PermissionNamespace; custom-key tests must set that configuration consistently.

- [ ] **Step 1: Add failing dependency/discovery tests.** Capture Setup return values using a developer strategy and validate them with ResolveDependencies. Dashboard depends on the selected Admin key; Data Dashboard depends on its selected Data and unique Dashboard keys; HTTP depends on consumed route-provider keys, not remote endpoint identifiers. Include explicitly selected providers among multiple Data/Admin registrations and unique interface discovery with arbitrary keys. Metadata contributors and Event subscription targets do not add reverse dependency edges merely by registration.
- [ ] **Step 2: Add full-composition tests.** TestApplicationInitializationComposition registers real Data/Admin/Dashboard/Data Dashboard/HTTP/Event plus Setup-only schemas and metadata-only permission/renderer/component contributors, with nonstandard keys and a matching Data Dashboard PermissionNamespace. Use InitializeOnlyStrategy against a fresh SQLite file; assert schemas and permissions exist, no HTTP routes were registered on a listener and the configured address can still be bound. Exercise discovery while the contributing modules have not finished setup, using constructor-ready getters. Run with StandardStrategy and RunOnlyStrategy and verify normal routes after initialization. Missing required local providers must fail setup/validation rather than silently omit dependencies.
- [ ] **Step 3: Run** focused tests in http, event, dashboard and data-dashboard; expect dependency assertions to fail.
- [ ] **Step 4: Implement dependencies.** Dashboard returns its actual selected Admin key; Data Dashboard returns selected Data and Dashboard keys. Static components/permissions/renderers remain setup-safe contributions. HTTP adds Setup for provider discovery and configuration validation without socket binding or calling RegisterRoutes; return consumed provider module keys. Preserve existing Run route registration and listener serving after the global setup barrier; resolving immutable listener metadata again in Run is acceptable to preserve direct Run callers, without adding a lifecycle state machine. Event Setup returns nil dependencies and retains constructor-ready listener subscriptions. Example schema registrars return selected Data keys; all registrars complete before Data migration regardless of their own initialization layer.
- [ ] **Step 5: Run** `go test ./...` in http, event, dashboard and data-dashboard; expect PASS. Run race tests in the same projects. Assert existing HTTP bind-failure cleanup, active-request shutdown and event fanout continue to work.
- [ ] **Step 6: Commit** `feat(modules): declare local dependencies discovered during setup`. Update progress.

### Task 5: Runnable examples use initialization and strategy functions

**Files:** Modify `dashboard/examples/server/main.go`, `data-dashboard/examples/server/main.go`, `data-dashboard/examples/models/models.go`; create `dashboard/examples/server/main_test.go`, `data-dashboard/examples/server/main_test.go`, `data-dashboard/examples/server/initialization.go`, `data-dashboard/examples/server/initialization_test.go`. Keep example provider behavior and embedded resources intact.

**Interfaces:** Both commands accept `-mode standard|initialize-only|run-only`, default `standard`, and map these strings directly to `core.StandardStrategy`, `core.InitializeOnlyStrategy`, `core.RunOnlyStrategy`. Small private `selectStrategy(string) (core.RunStrategy,error)` functions in each independent example command are sufficient; no shared configuration package or enum. An example seed module implements Setup for Data dependency/state discovery and Initialize for persistent seed creation.

- [ ] **Step 1: Add failing example tests.** TestSelectStrategy invokes each returned function against a recording module map (do not compare function identity); assert standard/init-only/run-only callback traces and invalid string errors. TestSeedInitializationRepeatable creates schemas through Data Initialize, invokes the seed Initialize via Lattice twice and asserts stable seed counts and retained user edits. Inject a seed write failure and assert no partial records remain. TestSeedSkippedAtRuntime uses run-only and verifies seed tables are untouched before ordinary runtime operations.
- [ ] **Step 2: Run** `go test ./examples/...` in dashboard and data-dashboard; expect failures for missing strategy selection/seed lifecycle implementation.
- [ ] **Step 3: Implement the example migration.** Remove pre-RunLattice AutoMigrate calls and the standalone dashboard migrate helper. Register example schemas in Setup. Move Data Dashboard seed writes to the seed module's context-bound transaction in Initialize, returning Data as its dependency and relying on the all-setup barrier for the complete schema registry. Preserve demo seed contents and existing repeat behavior; transaction rollback must make retries safe. Both commands pass the selected strategy to RunLattice. Require initial-admin email/password only as a complete optional pair for bootstrap; allow runtime to omit them. Preserve JWT/CSRF/record-key configuration requirements and existing listener flags. Report returned errors directly so initialization-job cancellation cannot disappear behind `ctx.Err() == nil` filtering.
- [ ] **Step 4: Run** `go test ./examples/...` and `go build ./examples/server` in both projects; expect PASS. Remove any generated server binaries from the working tree after build.
- [ ] **Step 5: Commit** `refactor(examples): provision shared state during initialization`. Update progress.

### Task 6: Deployment architecture and lifecycle documentation

**Files:** Create `docs/architectures.md`; modify `README.md`, `core/README.md`, `data/README.md`, `admin/README.md`, `http/README.md`, `event/README.md`, `dashboard/README.md`, `data-dashboard/README.md`; add public API examples in `core/example_test.go` and deployment/example tests in `data-dashboard/lifecycle_test.go` as necessary.

**Interfaces:** Use actual approved API names, including StandardStrategy everywhere. Built-in usage: `core.RunLattice(ctx, modules)`, `core.RunLattice(ctx, modules, core.InitializeOnlyStrategy)`, `core.RunLattice(ctx, modules, core.RunOnlyStrategy)`. A custom strategy has `func(context.Context,*core.ModuleManager) error`, and directly invokes optional interfaces; stage helpers remain private.

- [ ] **Step 1: Update executable examples/tests to compile the documentation's module sets.** Include a single-service composition and initialization then reduced runtime composition using the same constructors and shared resource settings, and a setup-only developer strategy that returns successfully. Example custom code wraps module/stage failures, retains its dependency graph locally, and uses the public resolver; do not promise exported lifecycle executors. Modules without Initialize and without Run must appear in these examples. Run the new focused examples before and after changes, expecting PASS once snippets are valid.
- [ ] **Step 2: Write docs/architectures.md.** Cover lifecycle responsibilities; all three built-in strategies and custom strategies; single-service registration and execution; one-shot initialization services and per-responsibility runtime services; required schema/permission contributors and local dependencies; shared DB/resources; initial deployment and schema updates; idempotence limitations; initialization failure/retry and job cancellation; externally coordinated startup; dependency declaration/dynamic discovery and layered validation. Include one deployment diagram and one lifecycle flow for each architecture using Mermaid. State that dependency keys reference current local registrations, layers order initialization only, and setup cannot rely on another setup having run. Explain metadata discovery versus actual dependencies using the real acyclic Dashboard composition.
- [ ] **Step 3: Update root/module guides.** Root README links to the architecture document. Core documents optional interfaces, strategies, signatures, key/stage errors and cancellation. Data/Admin guides replace pre-setup migration instructions with lifecycle provisioning and run-only behavior. HTTP/Event guides explain their discovery/dependency behavior. Dashboard guides and command instructions use `-mode` and describe shared initialization; remove stale claims requiring application migration before Core Setup. Explain initialization-only never calls Run, bootstrap events are not replayed between processes, and no distributed locking/orchestration/readiness is provided.
- [ ] **Step 4: Verify documentation and consumers.** Run `go test ./...` in core and data-dashboard, then `bash dashboard/scripts/verify-go-only.sh` and `bash data-dashboard/scripts/verify-go-only.sh` from the repository root. Review snippets against real constructor validation and module key/PermissionNamespace constraints. Search active source/guides for obsolete Setup signatures, enum API, DefaultStrategy and pre-run migration instructions; historical specs/plans are not product docs and need not be rewritten.
- [ ] **Step 5: Commit** `docs: explain lifecycle strategies and supported deployment architectures`. Update progress.

### Task 7: Full verification and approved-plan reconciliation

**Files:** All affected Go projects; `docs/superpowers/plans/2026-12-20-lattice-initialization-progress.md`. This task is complete only after the actual implementation is compared with the entire plan.

- [ ] **Step 1: Review the full diff.** Check nil/interface handling, initialization goroutine joins, error precedence, graph diagnostics, selected registration keys, idempotence, no persistent startup writes in run-only, and unchanged normal HTTP/Admin/Event behavior. Fix any discovered defect with a regression test, then rerun its owning project checks.
- [ ] **Step 2: Format and run the complete verification matrix.** Run gofmt on changed Go files and `git diff --check`. For each of core, data, event, http, admin, dashboard and data-dashboard run `go test ./...`, `go test -race ./...`, and `go vet ./...` from that project directory. Record the command, project and actual outcome; verify all example packages are included. Run both Go-only consumer scripts again only if their code or inputs changed after Task 6 checks.
- [ ] **Step 3: Reconcile every requirement.** In progress notes map original user sections 1–9 to implementation/tests/docs and mark every plan checkbox from evidence. Confirm no approved task remains unimplemented, including custom strategies, optional Run, example flags, all-module migration, diagrams and runtime composition. Mark any genuine blocker explicitly; do not call a phase boundary, context limit or partial verification completion.
- [ ] **Step 4: Preserve the final state.** Commit any final fixes and verification/progress notes by path. Report worktree branch/path and whether merged; if unmerged, offer the user the option to merge. Do not auto-merge or alter unrelated worktrees.
- [ ] **Step 5: Report completion concisely.** Summarize implemented behavior, verification results and material limits (custom strategies own orchestration; deployment tooling orders separate services). Include the architecture document link and any real outstanding blocker. Do not claim completion unless Steps 1–4 and every previous task are done.

## Plan self-review

- Sections 1–2 and 6 (stages, strategies, lifecycle guarantees): Task 2.
- Sections 4–5 (Setup dependencies, standalone resolver): Tasks 1–2 and 4.
- Section 7 (all existing modules/consumers): Tasks 2–5; source search covers stale index gaps.
- Sections 3 and 8 (deployment architectures/documentation): Tasks 5–6.
- Section 9 (tests and compilation): task-level red/green checks and Task 7's seven-project matrix.
- Later user decisions: StandardStrategy replaces DefaultStrategy, ordinary function strategies and developer-owned stage composition in Tasks 2 and 6; all module stages optional in Task 2.
- The five Review Focus items have explicit tests in their owning tasks. Public type and function names match the approved spec. No product implementation has been performed during planning.

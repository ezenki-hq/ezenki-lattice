# Lattice Health Checks Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task in Luna after the user's manual model switch. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Deliver three independent health modules, useful native checks for existing modules, protected dashboard actions, tests, and documentation.

**Architecture:** Health discovers structural check implementations during Setup and executes them on demand. Health HTTP supplies two GET routes; Health Dashboard supplies a permission-protected component. Native probes use their existing resources and lifecycle state without importing Health or widening existing Module interfaces.

**Tech Stack:** Go 1.27.0+, standard-library context/time/synchronization/slog, existing Core, Chi v5.5.0, Huma v2.41.0, GORM v1.31.2, SQLite integration fixtures, and Dashboard's embedded Tailwind/HTMX/Alpine assets.

**Spec:** `docs/superpowers/specs/2026-12-22-lattice-health-check-design.md` (approved 2026-12-22).

## Global Constraints

- Create independent `health/`, `health-http/`, and `health-dashboard/` projects with their own go.mod, README, and tests; use `go 1.27.0`, existing dependency versions, and sibling replacements.
- Checks are local to one Lattice registration map, static after Setup, and executed only on demand.
- The core health project neither logs results nor exposes endpoints.
- There is no cross-service aggregation, polling, cache, schedule, history, new infrastructure, or automatic execution on dashboard page load.
- Preserve HTTP's existing dependency direction: HTTP depends on its route provider; Health HTTP returns only Health's key. Core is a library, not a fictitious registered dependency.
- Health Dashboard returns Health and Dashboard keys. Neither integration depends on the other.
- Zero Timeout means no added deadline; negative Timeout is a configuration error.
- EnableModuleEndpoint defaults to false and is snapshotted by New; there is no runtime toggle.
- Every dashboard execution POST requires both `<namespace>.read` and `<namespace>.run`, authenticated administrator access, and existing CSRF protection.
- Add native methods without widening existing exported Module interfaces, changing existing constructor signatures, or importing Health in existing modules.
- Implement native checks for Data, Task, HTTP, Admin, Dashboard only. Do not add nominal checks to Core, Event, Schedule, or Data Dashboard.
- Use `/usr/local/go/bin` on PATH (installed Go 1.27.5). Run Go commands in each independent project.
- Preserve unfinished work and exact verification evidence in `2026-12-22-lattice-health-check-progress.md`; resume remaining tasks after interruptions. Do not stop at a completed phase.
- If a worktree is used, report its merge status and offer the user the option to merge. Do not silently merge.

## Review Focus

1. Setup order is unspecified: component identity must exist before provider Setup; callbacks must defer service use until requests (Tasks 1, 6, 7, 8).
2. Cancellation racing with a nil provider result must remain unhealthy; a context-ignoring provider must not hold the caller or write to returned maps later (Task 1).
3. Shutdown may drain for seconds: HTTP/Task must become unhealthy at shutdown entry, without deadlocks or lock-held database calls (Tasks 4, 5).
4. Registered names can contain percent signs, spaces, Unicode, or encoded slashes: route to the exact key once; dashboard forms must escape names and errors (Tasks 6, 7).
5. Hidden buttons do not authorize actions: direct requests, revoked permissions, and invalid CSRF must execute zero checks (Task 7).

## File map and execution setup

- `health/module.go`: public types, constructor, static discovery; `health/checks.go`: execution; associated module/checks/examples tests and README.
- `data/health.go`, `admin/health.go`, `dashboard/health.go`, `task/health.go`, `http/health.go`: native probes, with one matching test file each.
- `task/module.go`, `task/lifecycle.go`: synchronized runtime readiness; `http/module.go`, `http/lifecycle.go`: listener readiness transitions.
- `health-http/config.go`, `module.go`, `handler.go`: configuration, discovery/routes, responses/logging; matching tests, examples, README.
- `health-dashboard/config.go`, `module.go`, `component.go`, `handlers.go`, `templates/health.gohtml`: configuration, discovery, permissions, resources, UI/actions; matching tests and README.
- `health-dashboard/composition_test.go`: combined application and isolated services; this project may carry test-only Task and Health HTTP dependencies without production imports between integrations.
- `README.md`, `docs/architectures.md`, and affected module READMEs: module index, dependencies, deployment and probe contracts.

At execution start read the spec, this plan, and progress file; load executing-plans and relevant Superpowers implementation/verification skills. Inspect git status/branch/worktree before writing. Follow using-git-worktrees if applicable; keep the user's checkout changes intact. Use jCodeMunch route/blast-radius queries before changing existing lifecycle symbols, then inspect current source because the index may predate these additions. Execute natively in Luna; this plan does not require parallel implementers. Update progress and commit each completed task with only its files.

For each task below, write its named behavioral tests first, run the focused tests and confirm the expected failure, implement, rerun to pass, then commit. Use channel barriers or testing/synctest rather than elapsed-time guesses for synchronization. All newly introduced fake blocking checks must be released in cleanup.

### Task 1: Health discovery and concurrent execution

**Files:** Create `health/go.mod`, `health/module.go`, `health/checks.go`, `health/module_test.go`, `health/checks_test.go`, `health/examples_test.go`, `health/README.md`.

**Interfaces:** Produce the exact spec types `HealthCheckable`, `HealthCheckResult`, `HealthCheckProvider`, and `Module`; `New(Config) (Module, error)`; `Config{Timeout time.Duration}`; `ErrUnknownModule`. Methods: `CheckAll(context.Context) map[string]HealthCheckResult`, `Check(context.Context, string) (HealthCheckResult, error)`, `List() []string`.

- [x] Write discovery/configuration tests: `TestSetupDiscoversRegisteredKeysWithoutChecking`, `TestListReturnsSortedOwnedSlice`, `TestRegistryIsInstanceLocal`, `TestNegativeTimeoutRejected`. Register a healthy fake, unhealthy fake, and non-checkable module through RunLattice with InitializeOnlyStrategy. Assert exact original keys, zero calls at setup, no false dependencies, and independent returned slices/maps.
- [x] Write result tests: `TestCheckPreservesProviderErrorAndDuration`, `TestCheckUnknownModule`, `TestCheckAllEmptyRegistry`, `TestCheckAllStartsEveryProviderConcurrently`, `TestConcurrentRequests`. Assert `errors.Is(result.Error, sentinel)` and nil lookup error for unhealthy providers, `errors.Is(err, ErrUnknownModule)` for unknown names, no provider calls for unknown names, all durations >= 0, and empty results healthy. A barrier test must observe every provider entering before releasing any, proving real parallel execution. Exercise List, Check, CheckAll simultaneously with request-local results.
- [x] Write context tests: `TestPerCheckTimeout`, `TestCallerDeadlineWins`, `TestNoConfiguredTimeoutPropagatesContext`, `TestAlreadyCanceledSkipsProviders`, `TestCancellationCompletesAllResults`, `TestIgnoringContextDoesNotBlockCaller`, `TestNilAfterCancellationIsUnhealthy`. Verify context values and deadlines reach providers; timeout independently fails only the slow check; canceling the request produces an entry for every name. Release the ignoring fake after the caller returns and verify no returned-map mutation/race. With no timeout, a healthy long-running check continues until its supplied context completes.

  Representative assertions after setup with a provider named `broken` returning `sentinel`:
  ```go
  result, err := checks.Check(context.Background(), "broken")
  if err != nil || !errors.Is(result.Error, sentinel) || result.Duration < 0 {
      t.Fatalf("result=%+v lookup error=%v", result, err)
  }
  if _, err := checks.Check(context.Background(), "missing"); !errors.Is(err, health.ErrUnknownModule) {
      t.Fatalf("unknown module error=%v", err)
  }
  ```

- [x] Run `go test ./...` from health; expect the new API to be missing until implemented (create its minimal go.mod first to allow test execution). Implement constructor validation, instance-owned immutable discovery snapshot, sorted defensive List, and fresh per-request result maps. Return no registry dependencies from Setup.
- [x] Implement an execution helper taking a provider and context: reject an already-canceled context, derive/cancel an independent timeout child if configured, measure monotonic elapsed time, invoke the provider through a buffered result channel, and select against context completion. Recheck context error before accepting nil results. Aggregate workers deliver results to caller-owned collection code; late provider returns never mutate maps. Keep unknown lookup failures distinct from check failures.
- [x] Add README and a compiling Go example showing registration, interface implementation, post-setup List/Check/CheckAll, error handling, optional timeout, and provider cancellation/concurrency obligations. Explain that Go cannot kill a provider that ignores cancellation.
- [x] Run `go test ./...`, `go test -race ./...`, `go vet ./...` in health; expect all to pass. Commit `feat(health): discover and execute local module health checks` and update progress.

### Task 2: Data database probe

**Files:** Create `data/health.go`, `data/health_test.go`; modify `data/README.md`.

**Interfaces:** Produce `func (m *module) HealthCheck(ctx context.Context) error` structurally; preserve `data.Module` and `data.New`.

- [x] Write `TestHealthCheckPingsConfiguredDatabase`, `TestHealthCheckClosedDatabase`, `TestHealthCheckCanceledContext`, `TestHealthCheckDoesNotChangeDatabase`. Use existing SQLite fixtures, assert healthy open pool, non-nil error after closing the same pool, `errors.Is(err, context.Canceled)` for a canceled context, and unchanged application rows/schema. Assert compatibility with a local structural interface without adding a Health dependency.
- [x] Run `go test -run HealthCheck ./...` in data; expect the structural assertion/method to fail before implementation.
- [x] Implement the method in `data/health.go`: check caller context, obtain the existing GORM sql.DB, call PingContext, preserve errors. Do not open/close/reconfigure a pool, migrate, query application models, or log results.
- [x] Document its connectivity-only meaning and direct structural assertion example. Run `go test ./...`, `go test -race ./...`, `go vet ./...` in data; commit `feat(data): expose database health probe` and update progress.

### Task 3: Admin storage probe and Dashboard setup probe

**Files:** Create `admin/health.go`, `admin/health_test.go`, `dashboard/health.go`, `dashboard/health_test.go`; modify their READMEs.

**Interfaces:** Each concrete module produces `HealthCheck(context.Context) error`; leave their exported Module interfaces and constructors unchanged. Admin consumes existing `ready(ctx)`, GORM, `AdminRole`, `SuperAdminRoleID`; Dashboard consumes its mutex-protected ready/handler/admin fields.

- [x] Write `TestHealthCheckAdminLifecycleAndRole`: before setup unhealthy; after initialized setup with the protected Super Admin role healthy; missing schema, missing role, and closed database unhealthy. Add `TestHealthCheckAdminCanceledAndReadOnly`: canceled context preserved, role/permissions/admin counts and values unchanged, no bootstrap events emitted by a check. Use existing real Admin/Data fixtures.
- [x] Write `TestHealthCheckDashboardSetupReadiness` and `TestHealthCheckDashboardCanceledAndConcurrent`: before setup unhealthy; after successful setup healthy; canceled context preserved; concurrent checks safely read readiness. Verify no provider checks, login attempt, page render, or dependency aggregation occurs.
- [x] Run `go test -run HealthCheck ./...` separately in admin and dashboard; expect absent health methods. Implement Admin's bounded primary-key read of the protected role through its existing Data/GORM handle and Dashboard's synchronized setup-readiness check. Do not hold lifecycle locks over queries. Never mutate roles, authenticate an administrator, or recursively invoke another HealthCheck.
- [x] Document Admin's schema/protected-role signal and Dashboard's limited setup-readiness signal. Run `go test ./...`, `go test -race ./...`, `go vet ./...` in each project; commit `feat(admin): add admin and dashboard readiness probes` and update progress.

### Task 4: Task runtime and storage probe

**Files:** Create `task/health.go`, `task/health_test.go`; modify `task/module.go`, `task/lifecycle.go`, `task/README.md`.

**Interfaces:** Produce concrete `HealthCheck(context.Context) error`, preserving `task.Module`, publisher APIs, Run semantics and Data dependency. Add private readiness state separate from `run`.

- [x] Write `TestHealthCheckTaskLifecycle` for publisher-only and listening modes: unhealthy before Setup/Run; healthy only after publisher admissions become ready; unhealthy as shutdown starts even while a handler/publish operation is draining; unhealthy after Run returns. Include zero providers with an initialized empty task table.
- [x] Write `TestHealthCheckTaskStorageAndContext`: bounded query succeeds on empty schema, missing table/closed pool fail, canceled context preserved, and query is read-only. Include `TestHealthCheckTaskPollingFallbackHealthy` and `TestHealthCheckTaskConcurrentShutdown` to verify supported notification fallback and synchronized state transitions. No publish/process/recover/cleanup/migration may be triggered by the probe.
- [x] Run `go test -run HealthCheck ./...` in task; expect absent method/readiness behavior. Implement readiness under existing mutex, set it after all publishers are ready, and clear it on shutdown entry and Run cleanup. Retain `run` as the existing restart guard. Snapshot readiness and DB under lock, release the lock, then perform `WithContext(ctx).Model(&taskRecord{}).Select("id").Limit(1)` into a small slice; empty rows are healthy and the query must use GORM naming.
- [x] Document runtime and storage conditions, publisher-only parity, and polling fallback. Run `go test ./...`, `go test -race ./...`, `go vet ./...` in task; commit `feat(task): expose runtime and storage health probe` and update progress.

### Task 5: HTTP listener lifecycle probe

**Files:** Create `http/health.go`, `http/health_test.go`; modify `http/module.go`, `http/lifecycle.go`, `http/README.md`.

**Interfaces:** Produce concrete `HealthCheck(context.Context) error`; preserve `http.New(Config) core.Module`, HTTPRouteProvider, existing routes and listener behavior. The private runServers helper may accept optional lifecycle callbacks or delegate to a new private coordinator; existing callers/tests must remain supported or be updated without changing the public API.

- [x] Write `TestHealthCheckHTTPListenerLifecycle`: unhealthy before Run and while binding; healthy after all listeners bind; zero configured listeners unhealthy. Test multiple listeners so partial binding is never healthy. `TestHealthCheckHTTPBindAndServeFailure` asserts failure clears readiness and closes peer listeners.
- [x] Write `TestHealthCheckHTTPShutdownBeforeDrain`: keep an active request blocked, cancel Run, assert health becomes unhealthy before releasing the request; then verify existing graceful drain completes. Add `TestHealthCheckHTTPCanceledAndConcurrent` to exercise context error and concurrent lifecycle reads under race testing.
- [x] Run `go test -run HealthCheck ./...` in http; expect missing probe/state. Add synchronized readiness owned by the module. Mark active after all listeners bind, clear it on coordinator shutdown/failure entry and deferred Run exit. The coordinator must notify the transition before waiting for graceful shutdown, including zero listeners and pre-canceled context paths. No loopback request or new polling goroutine.
- [x] Keep existing serve-result accounting, shutdown timeouts, error propagation, binding rollback and route registration behavior correct; if a touched path exposes a result-consumption error, fix it within that coordinator and retain its regression test. Do not broaden the public lifecycle contract.
- [x] Document the local listener signal and its external reachability limitation. Run `go test ./...`, `go test -race ./...`, `go vet ./...` in http; commit `feat(http): expose listener lifecycle health probe` and update progress.

### Task 6: HTTP health routes, configuration and logging

**Files:** Create `health-http/go.mod`, `go.sum`, `config.go`, `module.go`, `handler.go`, `module_test.go`, `handler_test.go`, `examples_test.go`, `README.md`.

**Interfaces:** Consume Task 1's `health.HealthCheckProvider` and `http.HTTPRouteProvider`. Produce `New(Config) (Module, error)` where Module embeds core.SetupModule and latticehttp.HTTPRouteProvider. Config fields: HealthModuleKey string, EndpointKeys []string, EnableModuleEndpoint bool, Logger *slog.Logger.

- [x] Write `TestSetupSelectsHealthProvider` for configured key, automatic unique discovery, missing/wrong-type/ambiguous providers, nonstandard registered names and any Setup ordering. Assert only the selected health key is returned. `TestEndpointKeysAreOwnedAndValidated` checks snapshots, blank/duplicate rejection and default/mapped listener routing for both endpoints.
- [x] Write `TestAggregateGETHealth` table cases: all healthy => 200 `healthy`; any error/timeout/cancellation => 503 `unhealthy`; empty => 200 `healthy`. Assert text/plain, no-store, no names/errors in bodies. Capture an injected slog handler at debug level and assert one result log per module, exact debug/error levels, duration and module attributes, and error attributes on failures.
- [x] Write `TestIndividualGETHealth` table cases: enabled healthy/unhealthy => 200/503 safe bodies, unknown => 404 `not found`, unexpected lookup error => 500 `unhealthy`; only named provider invoked. `TestIndividualRouteDisabledAtStartup` verifies default/explicit false => route absent/404 and zero calls, while mutating the caller's config after New has no effect. `TestHealthRoutesOnlyExecuteOnGET` checks POST makes no calls.
- [x] Write `TestIndividualModuleNameEncoding` using real Chi and exact keys containing spaces, Unicode, percent sequences and a slash encoded into one segment; distinguish `%2F` as literal text from `/` to detect double decoding. Follow Chi's RawPath/URLParam behavior rather than blindly applying PathUnescape. Include request context propagation and both routes under explicit EndpointKeys.

  Representative response assertions for an unhealthy request, including a distinctive provider error kept out of the body:
  ```go
  if response.Code != http.StatusServiceUnavailable || response.Body.String() != "unhealthy" {
      t.Fatalf("status=%d body=%q", response.Code, response.Body.String())
  }
  if response.Header().Get("Cache-Control") != "no-store" {
      t.Fatal("health response must not be cached")
  }
  ```

- [x] Create the independent module manifest using existing sibling replacements and pinned HTTP dependencies, run focused tests to observe missing API/behavior, then implement constructor snapshots/validation, setup discovery, conditional route registration and handlers. Default Logger to slog.Default; keep all result logging in this integration. Use standard Chi handlers, not Huma JSON wrappers. Register no POST health routes and no individual route when disabled.
- [x] Add README and compiling startup examples including both curl requests, EnableModuleEndpoint false/true, URL encoding, exact response codes/bodies, per-check timeout configuration through Health, endpoint mapping and the accepted dependency direction.
- [x] Run `go mod tidy`, `go test ./...`, `go test -race ./...`, `go vet ./...` in health-http; commit `feat(health-http): add aggregate and optional module GET probes` and update progress.

### Task 7: Administrator health dashboard

**Files:** Create `health-dashboard/go.mod`, `go.sum`, `config.go`, `module.go`, `component.go`, `handlers.go`, `templates/health.gohtml`, `module_test.go`, `handlers_test.go`, `integration_test.go`, `render_test.go`, `README.md`.

**Interfaces:** Consume HealthCheckProvider and existing Dashboard/Admin APIs. Produce `New(Config) (Module, error)`; Module embeds core.SetupModule, dashboard.ComponentProvider, admin.AdminPermissionProvider. Config fields: HealthModuleKey string, PermissionNamespace string (default `health-dashboard`). Component ID `health`; permissions `<namespace>.read` and `<namespace>.run`.

- [x] Write `TestConfigurationAndSetup` for default/invalid namespace, registered-key mismatch, missing/wrong/ambiguous Health, and missing/ambiguous Dashboard. Assert actual selected Health/Dashboard dependencies, stable component identity immediately after New, and two permission definitions available before Setup. Use Data Dashboard's namespace pattern and Admin's provider-key rules.
- [x] Build a SQLite-backed real Data/Admin/Dashboard test fixture following `data-dashboard/integration_test.go`, `render_test.go`, and Dashboard auth/CSRF fixtures. Give ordinary test administrators read only, run only, both, or neither; do not rely solely on the implicit Super Admin role. Set up through normal Core strategies and use authenticated HTTP clients/cookies/CSRF tokens.
- [x] Write `TestDashboardAuthorizationPreventsChecks`: unauthenticated GET/POST redirected to login, no read => 403; read only sees list but no Run buttons and direct POST => 403; run only cannot view/execute; both permissions allow actions. Missing/invalid CSRF => 403 and zero calls. Revoke run permission after page load, submit directly with valid CSRF, and assert 403/zero calls. No result/error is exposed on denied responses.
- [x] Write `TestDashboardExplicitActions`: GET/nav => zero calls and Not checked rows; POST /check-all executes every registered name; POST /check uses form field `module` and invokes only that exact name; unknown => 404 and zero calls. Ensure other rows remain Not checked after individual actions and no aggregate healthy claim covers unchecked rows. Empty list explains absence, while explicit empty aggregate reports healthy. All actions propagate request context.
- [x] Write `TestDashboardRenderingAndHTMX`: full page and HX-Request response use existing shell/workspace conventions, healthy/unhealthy/duration/error output appears only for executed checks, errors and unusual names are escaped, forms contain CSRF, and results are request-local (subsequent GET clears them). Assert no load/interval triggers or automatic check scripts. Use form encoding for slash/space/percent/HTML-like keys.

  Representative assertion after submitting a valid-CSRF direct action as a read-only administrator; `calls` is the fixture's atomic check counter:
  ```go
  if response.StatusCode != http.StatusForbidden || calls.Load() != 0 {
      t.Fatalf("denied action: status=%d checks=%d", response.StatusCode, calls.Load())
  }
  ```

- [x] Create module manifest from Dashboard's existing replacements/dependencies; run focused tests to observe missing API/behavior. Implement constructor/resource identity, setup discovery, permission definitions and middleware before handlers. GET `/` calls only List; POST `/check-all` and `/check` require both permissions. Build component-scoped action URLs through ComponentContext.URL and render through ComponentContext.Render. Use escaped html/template values, existing CSS classes, CSRF fields, normal forms with HTMX enhancement targeting `#dashboard-workspace`, and pending/disabled submission state. No new JS/CSS bundles should be needed.
- [x] Document installation, namespace/key agreement, permissions/grants, component URL, on-demand action semantics, default Not checked state, and integration independently of Health HTTP. Run `go mod tidy`, `go test ./...`, `go test -race ./...`, `go vet ./...`; commit `feat(health-dashboard): add authorized on-demand health actions` and update progress.

### Task 8: Composition, service isolation and usage documentation

**Files:** Create `health-dashboard/composition_test.go`; modify its test manifest/sums as needed, `README.md`, `docs/architectures.md`, and new module READMEs/examples if composition reveals gaps.

**Interfaces:** Consume all delivered constructors unchanged. New composition tests may import both optional integrations; their production packages must remain independent.

- [x] Write `TestHealthCompositionInitializeOnly`: register real Data/Admin/Dashboard/Task/HTTP, Health and both integrations under nondefault keys (dashboard permission namespace must match). Initialize through Core; verify native discovery contains exactly the five native module keys, custom checks have zero calls, permission definitions exist, no HTTP port is bound, and no Task runtime starts. This also proves graph resolution without an HTTP reverse edge and component registration without Setup-order assumptions.
- [x] Write `TestHealthCompositionStandardAndRunOnly`: initialize persistent state once; use fresh module instances against that state for runtime-only and standard compositions. Wait for HTTP/Task readiness through barriers, execute both HTTP probes and dashboard actions, and verify meaningful native results without incidental automatic checks. Shutdown and join all workers/servers. Preserve initialized storage and never migrate in RunOnly.
- [x] Write `TestIndependentServicesHaveLocalRegistries`: two fresh Lattice registration maps with distinct custom module names, only Health HTTP in one and only Health Dashboard in another. Assert List/results never include the other's names and no lookup invokes another instance. Neither production integration package imports the other. A third programmatic-only health registration works with Core and no HTTP/Dashboard.
- [x] Run the composition tests and confirm failure for any missing composition behavior; fix only gaps within the approved architecture. Avoid initializing health from inside another module's Setup or adding dependency edges to checkable modules.
- [x] Update root module list and architecture guide with dependency direction, single-service usage, separated API/admin/worker registrations, initialization permission synchronization, runtime-only schemas, and all five native probe meanings/limits. Include API examples using real constructor signatures and plain interface implementation. No cross-service aggregation examples.
- [x] Run `go test ./...`, `go test -race ./...`, `go vet ./...` in health-dashboard including composition; commit `test(health): verify deployment composition and document usage` and update progress.

### Task 9: Whole-plan verification and handoff

**Files:** Update `docs/superpowers/plans/2026-12-22-lattice-health-check-progress.md` and this plan's checkboxes with evidence; only fix product files when a failed check demonstrates a gap.

**Interfaces:** No new product interfaces. Consume the complete approved design and all task deliverables.

- [x] Check formatting with gofmt on new/modified Go files. Run `go mod tidy -diff` in each new module; expect no manifest changes. Confirm existing Module interfaces/constructor signatures have not widened, no new Health imports exist in existing modules, and integrations have no production dependency on each other.
- [x] Run `go test ./...`, `go test -race ./...`, and `go vet ./...` independently in all twelve projects: core, data, http, event, admin, dashboard, data-dashboard, task, schedule, health, health-http, health-dashboard. Include their example packages. Earlier task checks establish focused behavior; this pass verifies repository-wide compatibility once after final composition changes. Record real PostgreSQL-dependent skips/environment limits and use available existing PostgreSQL setup if required by repository fixtures; do not claim skipped checks passed.
- [x] Run existing `dashboard/scripts/verify-go-only.sh` and `data-dashboard/scripts/verify-go-only.sh` from their expected module directories. Expect consumer builds to succeed with embedded assets. No frontend build is needed unless assets were changed; if they were, run the relevant pinned build and asset checks.
- [x] Visually verify the health page in the existing shell, explicit single/all actions, permission-dependent controls, and HTMX pending/result transitions with available browser tooling. Reuse the repository browser setup or an ephemeral test host; do not add a production demo server solely for testing. Record any actual tooling blocker and do not replace server-side authorization tests with screenshots.
- [x] Compare implementation against every requirement in the user request, approved spec (including two GET routes and startup toggle), native-probe extension, Review Focus, and all Tasks 1–8. Inspect tests and docs, not only green command exits. Resolve missing behavior before completion and record remaining work if a genuine blocker exists.
- [x] Run `git diff --check`, inspect final git status/diff, record exact verification outcomes, commit only relevant completed files, and report what changed, tests, limitations, and worktree merge status/option if applicable. Completion requires every task implemented and verified; context limits or phase boundaries do not waive remaining work.

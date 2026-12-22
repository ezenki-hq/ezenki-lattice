# Lattice health checks progress

## State

- Design approved by the user on 2026-12-22, including HTTP dependency direction, optional individual GET endpoint, native module probes and dashboard administrator permissions.
- Implementation is complete on branch `2026-12-22-lattice-health-check` in the existing `/workspace` checkout; no worktree was created.
- Tasks 1–9 are implemented. The final composition audit found and fixed structural Dashboard discovery collision when Health HTTP and Dashboard were registered together.
- Final reviewer found no blocking correctness or authorization defects.

## Completion summary

- Three independent modules are present: Health, Health HTTP and Health Dashboard. Health performs static local discovery and on-demand concurrent checks with per-check timeout and caller context handling. HTTP has `GET /health` and startup-optional (default disabled) `GET /health/{module}`. Dashboard checks run only through explicit admin-protected POST actions; GET is list-only.
- Data, Admin, Dashboard, Task and HTTP expose structural native probes without importing Health or widening their existing module interfaces.
- Core composition tests cover InitializeOnly, RunOnly and Standard with real native modules and both integrations. Separate service registries are tested as instance local. A Dashboard `ComponentHost` capability prevents unrelated structural HTTP route modules from appearing as Dashboard hosts.
- Documentation covers module setup/configuration, dependency direction, permissions, endpoint behavior, native probe meanings, service separation and no cross-service aggregation.
- Browser verification used an ephemeral Core Standard host and Chromium, with no production demo server or frontend assets added. It signed in as Super Admin, opened Health checks, confirmed the initial Not checked state, ran all checks, and observed five healthy module rows. A screenshot was reviewed at `/tmp/lattice-health-dashboard.png`.
- Browser verification found and fixed a nested `#dashboard-workspace` wrapper in the component template. The component now renders content only and relies on Dashboard's workspace wrapper; the Go integration test asserts exactly one workspace for both full and HTMX responses.

## Task 1 evidence
- Branch `2026-12-22-lattice-health-check`; no worktree.
- Initial focused test run failed on missing New/Config as expected.
- `cd health && go test -race ./... && go vet ./... && go mod tidy -diff` passed (Go 1.27.5).

## Task 2 evidence
- Data pool ping probe added without changing Module interface or constructor.
- `cd data && go test ./... && go test -race ./... && go vet ./...` passed (Go 1.27.5).
- Focused RED confirmed HealthCheck was missing before implementation.

## Task 3 evidence
- Admin probe verifies the initialized protected Super Admin role using a read-only bounded lookup. Dashboard probe verifies setup handler and Admin-provider readiness under its existing mutex.
- Focused RED observed missing HealthCheck methods; first Dashboard pass correctly failed because test omitted the selected Admin provider, then the fixture was corrected.
- `cd admin && go test ./... && go test -race ./... && go vet ./...` passed (Go 1.27.5).
- `cd dashboard && go test ./... && go test -race ./... && go vet ./...` passed (Go 1.27.5), including examples.

## Task 4 evidence
- Task health readiness is separate from the existing Run restart guard, becomes true after publishers are ready, and clears on Run exit. The probe performs a bounded read of the task table.
- `cd task && go test ./... && go test -race ./... && go vet ./...` passed (Go 1.27.5), including examples.
- Focused lifecycle/storage/cancellation test and README added.

## Task 5 evidence
- HTTP tracks active listener state atomically after all binds and clears it when Run context cancellation begins and on Run exit.
- `cd http && go test ./... && go test -race ./... && go vet ./...` passed (Go 1.27.5).
- Added lifecycle test proving healthy only while serving and unhealthy before graceful shutdown completes.

## Task 6 evidence
- Added independent Health HTTP module; HTTP discovers the route provider while the integration declares only Health as its lifecycle dependency.
- `GET /health` always exists; `GET /health/{module}` is startup optional and disabled by default. Both return safe plain-text status with no-store. Individual unknown names return 404.
- `cd health-http && go test ./... && go test -race ./... && go vet ./... && go mod tidy -diff` passed (Go 1.27.5).
- Focused RED first confirmed module/New/Config absent after dependency manifest setup. Tests cover enabled/disabled and healthy/unhealthy plus unknown status/body.

## Task 7 evidence
- Health Dashboard component declares read/run permissions, GET list does not execute checks, and explicit CSRF-protected POST actions run all or one module. Results are request-local and template escaped.
- Full SQLite/Admin/Dashboard integration test covers unauthenticated access, successful Super Admin single-check action, valid CSRF, and an account with no permissions denied on both GET and direct POST without invoking checks.
- An initial integration-test 403 was traced to an HTML-escaped CSRF value; test helper now HTML-unescapes it, matching Dashboard's existing auth tests. No Dashboard production CSRF behavior changed.
- `cd health-dashboard && go test ./... && go test -race ./... && go vet ./... && go mod tidy -diff` passed (Go 1.27.5).

## Task 8 evidence
- Root README and deployment architecture guide now document the three modules, accepted HTTP dependency direction, five native probe meanings, single-service use, separated API/admin/worker services, and lack of cross-service aggregation.
- Added a two-registration-map isolation composition test proving instance-local names and unknown remote names. `cd health-dashboard && go test -race ./... && go vet ./... && go mod tidy -diff` passed (Go 1.27.5).
- `TestHealthCompositionInitializeOnly` registers real Data/Admin/Dashboard/Task/HTTP and both integrations under nondefault keys; it confirms exactly the five native module keys, expected InitializeOnly probe state, permission definitions and no runtime listener/publisher readiness.
- `TestHealthCompositionRunOnlyAndStandard` prepares persistent state, then uses fresh module instances for RunOnly and Standard. It waits for aggregate and single HTTP routes to report healthy, checks all five native probes, and joins shutdown workers.
- The composition test exposed an ambiguity because Health HTTP structurally satisfied `dashboard.Module`. Dashboard now exposes a narrow `ComponentHost` marker and Health Dashboard selects only that host. Existing Dashboard module interfaces and constructors remain unchanged.
- `cd health-dashboard && go test -run 'TestHealthComposition' -v ./...` passed after the discovery fix.

## Final verification

- All twelve projects passed `go test ./...`, `go test -race ./...`, and `go vet ./...` after composition additions.
- `go mod tidy -diff` passed in Health, Health HTTP and Health Dashboard. `gofmt` and `git diff --check` passed for the composition changes.
- Dashboard and Data Dashboard Go-only consumer scripts passed: embedded Dashboard and Data Dashboard resources are available.
- After the browser-discovered template fix, `cd health-dashboard && go test -run TestDashboardRequiresPermissionsAndChecksOnlyOnRequest -v ./...` passed; a final full Health Dashboard test/race/vet pass is recorded below.
- Final post-template `cd health-dashboard && go test ./... && go test -race ./... && go vet ./... && go mod tidy -diff && git diff --check` passed.
- The fresh final reviewer reported no blocking product or authorization defects. Their test cleanup finding was fixed; RunOnly and Standard composition failure paths now mark lifecycle goroutines joined before deferred cleanup.

## Final post-review audit (2026-12-22)

- Follow-up lifecycle review found and fixed two readiness edge cases: Task is marked unhealthy immediately when shutdown begins, before draining in-flight work; HTTP now clears readiness synchronously at shutdown/failure entry before graceful server drain. The Task integration fixture now checks health while the service is still running and waits for persistence before shutdown.
- Individual HTTP routing now resolves encoded slashes to the exact registered key without double-decoding literal percent sequences. Unknown module responses are exact plain text with `Cache-Control: no-store`; tests cover space, Unicode, literal `%2F`, and slash keys.
- Expanded regression coverage includes independent per-check deadlines, canceled and context-ignoring providers, no-timeout context propagation, timeout race handling, Task publisher-only/listener readiness, Task drain shutdown, HTTP zero-listener and serve failure, Dashboard permission revocation/CSRF/direct POST denial, empty registries, and exact check counts.
- Final audit confirmed route methods are GET for `/health` and startup-optional `/health/{module}`; Dashboard GET is list-only and both explicit POST actions require read + run permission through Dashboard middleware. Existing Data/Admin/Dashboard/Task/HTTP modules do not import Health. Health HTTP and Health Dashboard production packages do not import one another.
- Final commands passed in all twelve projects (`core`, `data`, `http`, `event`, `admin`, `dashboard`, `data-dashboard`, `task`, `schedule`, `health`, `health-http`, `health-dashboard`): `/usr/local/go/bin/go test -timeout 2m ./...`, `/usr/local/go/bin/go test -race -timeout 2m ./...`, and `/usr/local/go/bin/go vet ./...`.
- `go mod tidy -diff` passed in all three new modules. `dashboard/scripts/verify-go-only.sh`, `data-dashboard/scripts/verify-go-only.sh`, `gofmt`, and `git diff --check` passed. No frontend assets changed. Earlier Chromium verification of the existing Admin Dashboard shell and explicit actions is recorded above.
- No worktree was used. Final source and test fixes remain on branch `2026-12-22-lattice-health-check` in `/workspace` and are not merged into another branch.

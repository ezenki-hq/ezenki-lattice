# Lattice health checks progress

## State

- Design approved by the user on 2026-12-22, including HTTP dependency direction, optional individual GET endpoint, native module probes and dashboard administrator permissions.
- Implementation plan written in Sol and awaiting user review and manual switch to Luna.
- No product code has been implemented or tested for this feature.
- Planning documents were written in the existing `/workspace` checkout; no worktree was created.
- Plan self-review completed: requirements mapped to Tasks 1–9; interfaces checked across tasks; all five Review Focus cases have explicit tests; native probes, optional HTTP route, dashboard permissions/CSRF and deployment isolation are covered. Documentation-only diff validation passed; no product test results are claimed.

## Remaining implementation

- [ ] Task 1: Health discovery and execution.
- [ ] Task 2: Data probe.
- [ ] Task 3: Admin and Dashboard probes.
- [ ] Task 4: Task probe and runtime readiness.
- [ ] Task 5: HTTP listener probe and readiness.
- [ ] Task 6: HTTP aggregate and optional individual GET routes.
- [ ] Task 7: Administrator health dashboard and authorization.
- [ ] Task 8: Composition, service isolation and documentation.
- [ ] Task 9: Whole-plan verification and handoff.

## Resume instructions

Read the approved design and implementation plan with this file. After the user approves the plan and switches to Luna, use Superpowers executing-plans, inspect current checkout state, and implement all remaining tasks. Record completed steps, exact verification evidence, commits, and genuine blockers here. Resume unfinished tasks after interruptions; do not treat a phase or context boundary as completion.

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
- Full Core Standard/RunOnly/InitializeOnly composition remains for Task 9 audit; see plan coverage before completion.

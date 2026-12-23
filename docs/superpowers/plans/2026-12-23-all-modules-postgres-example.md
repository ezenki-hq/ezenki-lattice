# All-modules PostgreSQL Example Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship an example using all twelve Lattice modules that starts with `docker compose up --build`, uses PostgreSQL, and has working administrator credentials supplied in Compose.

**Architecture:** One independent example Go module composes existing framework modules through Core's standard lifecycle. One PostgreSQL service stores administrator state, Notes, and persistent tasks; Schedule drives Task execution and Event completion logging. Existing dashboard components supply the UI.

**Tech Stack:** Go 1.27, GORM PostgreSQL, existing Lattice modules, Docker Compose, embedded dashboard assets.

**Spec:** `docs/superpowers/specs/2026-12-23-all-modules-example-design.md`

## Global Constraints

- Planning stays in Sol; wait for user plan approval and switch to Luna before implementation.
- Keep all twelve existing modules represented; Core counts as the runner.
- Use PostgreSQL 18 (`postgres:18-bookworm`), one app service, and one named database volume mounted at `/var/lib/postgresql`.
- Start with `docker compose up --build` at the root; no prerequisite `.env`, Node build, or initialization command.
- Use the exact six environment values in the spec; login is `admin@example.test` / `admin12345` at `/admin/`.
- Map all route providers to `web` at `0.0.0.0:8080`; publish `127.0.0.1:8080:8080`.
- Preserve the existing modules' APIs and `docker-compose.codex.yml`.
- Schedule every ten seconds; bound publication to five seconds; SQL pool has ten open connections; Task has two concurrent handlers and ten-second shutdown; Compose has thirty-second stop grace.
- Continue through every task and verification, record outstanding work in this file, and compare actual implementation with the entire plan before declaring completion.

## Review Focus

- Empty PostgreSQL database: migration, permission synchronization, seed creation, and bootstrap admin must complete before serving usable pages (Task 2 smoke test).
- Plain-HTTP authentication: real CSRF login, cookie persistence, and protected component mutations must work with the supplied credentials (Task 2 smoke test).
- Existing database: startup, restart, and container recreation preserve edited Notes and administrator passwords without duplicate seeds (Task 2 smoke test).
- Repeated execution or shutdown during publication: one TaskRun per task ID and prompt cancellation (Task 1 tests).
- Compose build context and PostgreSQL 18 volume layout: local replacements resolve, assets are embedded, and recreated containers still find database state (Task 2 build and recreation checks).

## File map

- Create `examples/all-modules/go.mod` and `go.sum`: independent application with `../../<module>` replacements for all twelve modules and pinned driver dependencies matching the repo.
- Create `examples/all-modules/main.go`: construct signal context, run application, and report errors.
- Create `examples/all-modules/app.go`: open PostgreSQL, own pool shutdown, construct modules, configure local HTTP Dashboard and Health, and invoke Core.
- Create `examples/all-modules/demo.go`: Note/TaskRun models, Setup/Initialize, scheduled publication, task processing, root redirect, event listener.
- Create `examples/all-modules/demo_test.go`: focused provider and PostgreSQL integration tests.
- Create `examples/all-modules/Dockerfile` and root `.dockerignore`: build the Go app from the checkout without unrelated caches and frontend dependencies.
- Create root `compose.yaml`: app, healthy PostgreSQL dependency, inline testing values, health checks, persistent database.
- Create `examples/all-modules/test-compose.sh`: repeatable isolated Compose smoke test using container-local curl and PostgreSQL tools.
- Create `examples/all-modules/README.md`; update root `README.md`: startup, credentials, module coverage, logs, verification, and reset instructions.

## Task 1: Runnable application and observable background workflow

**Files:** Example module files, `main.go`, `app.go`, `demo.go`, `demo_test.go`.

**Interfaces:**
- `run(ctx context.Context) error` in `app.go` reads the six required environment values, owns SQL resources, and runs the complete module map.
- `newDemo(ctx context.Context) *demoModule` captures the application lifetime context. `demoModule` implements `core.SetupModule`, `core.InitializeModule`, `task.TaskProvider`, and `http.HTTPRouteProvider`.
- `(*demoModule).Setup(ctx context.Context, manager *core.ModuleManager, key string) ([]string, error)` discovers Data/Schedule/Event, registers schemas/action, and returns dependencies. `Initialize` seeds a Note after Data migration.
- `(*demoModule).RegisterTasks(publisher *task.TaskPublisher)` stores the capability. `(*demoModule).ProcessTask(ctx context.Context, work task.Task) error` handles only `demo.tick` with JSON `{ "message": "Scheduled task completed" }`, inserts a uniquely task-keyed TaskRun, and emits `demo.completed` after success.
- `(*demoModule).publishTick()` publishes with the captured lifetime context and a five-second child timeout; implement a small `actionFunc` adapter with `Invoke()` for Schedule.
- `completionListener` implements `event.EventListener`; subscribe to the stable `demo` source key and log `demo.completed` with task ID.
- `Note`: standard integer primary key, nullable `SeedKey *string` with a unique index, editable message, creation timestamp. Only the welcome Note has a non-nil seed key; mark SeedKey read-only so ordinary CRUD Notes use NULL without uniqueness collisions. `TaskRun`: task ID primary key, message, creation timestamp; Data Dashboard metadata permits reads only. Both implement optional metadata only where necessary for these policies.

- [ ] **1.1 Establish the module and behavioral tests.** Add local replacements for all twelve modules, borrowing versions from existing `go.mod` files. Tests use `LATTICE_EXAMPLE_POSTGRES_URL` for a disposable PostgreSQL database; skip DB tests explicitly when unset, and require them to run during Task 2. `TestProcessTask` asserts malformed/unknown work is rejected, a valid task ID creates one TaskRun and one completion event, and replay creates no duplicate row/event. `TestPublishTickCancellation` asserts a cancelled lifetime context returns promptly even when its assigned publisher has not entered Run. `TestSeedPreservesEdits` initializes, edits the welcome Note, initializes again, and asserts one welcome record with its edited message. Run the focused tests and confirm failures are from missing implementation.
- [ ] **1.2 Implement provider behavior.** Use the discovered Data module's `AddModels` method during Setup and let Data migrate. Use GORM `ON CONFLICT DO NOTHING` on task ID for processing and on seed key for initialization. Return database/payload errors, observe handler cancellation, and publish immutable completion data only after a successful new insert. TaskRun remains read-only in Data Explorer; Notes support existing explorer CRUD. Log scheduled publication failures without crashing Schedule. Keep Event logging free of database ownership and subscription initialization races.
- [ ] **1.3 Compose the application.** Open GORM PostgreSQL with ten available SQL connections; configure Task listening with two handlers, Schedule, Event, Admin `InitialSuperAdmin`, Dashboard `/admin` with `web` endpoint and insecure cookies, Data Dashboard's stable key, Health with a two-second check timeout, Health HTTP with individual checks enabled, and Health Dashboard. Exact module keys: `data`, `http`, `task`, `schedule`, `event`, `admin`, `dashboard`, `data-dashboard`, `health`, `health-http`, `health-dashboard`, `demo`, `demo-events`. Core runs `StandardStrategy`. The demo route provider redirects `/` to `/admin/`. Listen on `0.0.0.0:8080`; set HTTP header and shutdown timeouts to five and ten seconds. Validate required environment by passing keys/credentials through existing constructors and give a clear error for missing values. Never log the database URL or secrets. Close SQL only after Core shutdown.
- [ ] **1.4 Verify the application.** From `examples/all-modules`, run `go mod tidy`, `go test ./...`, `go vet ./...`, and `go build -o /tmp/lattice-all-modules-example .` with `/usr/local/go/bin` on PATH if needed. Check `go mod tidy -diff` is clean. Run PostgreSQL tests against a disposable database in Task 2, including `-race`; do not count skipped database tests as verification.
- [ ] **1.5 Commit the independently buildable application** by explicit paths. Record unresolved verification in this plan before any interruption.

## Task 2: One-command Compose startup, smoke verification, and documentation

**Files:** `examples/all-modules/Dockerfile`, `.dockerignore`, `compose.yaml`, `examples/all-modules/test-compose.sh`, example/root READMEs, this plan's checkboxes.

**Interfaces:**
- Compose services are `app` and `postgres`; internal DSN uses hostname `postgres`; the volume key is `example-postgres` with normal Compose project scoping (no global `name:` override).
- The image builds from repository root with `examples/all-modules/Dockerfile`, preserving the module replacement layout. Use `golang:1.27-bookworm` as builder and `debian:bookworm-slim` with CA certificates/curl as runtime, and copy a Go-built binary only. `CGO_ENABLED=0` is suitable for the PostgreSQL application. Run the binary directly so it receives shutdown signals.
- `test-compose.sh` runs from any working directory, resolves the repo root, and uses an isolated `docker compose -p lattice-example-test-<pid>` project. Only it owns and cleans that project's containers/volumes. It must never delete the user's normal example volume. Requests run through `docker compose exec -T app curl` against `http://127.0.0.1:8080`, avoiding Docker-in-Docker host-routing assumptions. SQL assertions use the isolated `postgres` service's `psql`.

- [ ] **2.1 Add a smoke test that exposes the missing stack.** The script runs `docker compose config --quiet`, starts an isolated stack with `up -d --build --wait --wait-timeout 180`, and registers cleanup with failure logs. Assert `GET /` redirects to `/admin/`, `GET /health` and `/health/data` are healthy, unauthenticated Data Explorer redirects to login, then perform real form login with a cookie jar and parsed CSRF field using the exact credentials. Require authenticated overview, Data Explorer, and Health Checks pages to contain expected content (HTTP 200 alone is insufficient). Initially fail because Compose/image are absent.
- [ ] **2.2 Implement the image and Compose.** Use root build context and all local replacements; omit `.git`, `.superpowers`, `node_modules`, test caches, and database artifacts from context. Define literal environment values from the spec. Add PostgreSQL's `pg_isready` check, app `depends_on: condition: service_healthy`, and app curl health check against `/health`. Use the correct PostgreSQL 18 volume mount. Publish app loopback port 8080 only, and set thirty-second app stop grace. Do not add secrets scripts, mandatory shell exports, a migration service, or host source mounts.
- [ ] **2.3 Complete smoke behavior assertions.** Through real CSRF-protected dashboard forms create, update, and delete a Note; explicitly execute Health Checks. Wait up to forty-five seconds for a TaskRun row and the listener's task-ID completion log. Assert exactly one welcome seed. Change the administrator password using its normal authenticated form to a test-only replacement; edit the seed Note. Restart app, log in using the replacement password, verify the edit and no duplicated admin/seed, and verify another scheduled task executes. Then `down` without `-v`, recreate the isolated stack, and repeat login, edited seed, existing TaskRun, and health checks. This proves the mount survives container recreation as well as restart. Clean only the test project's data on exit.
- [ ] **2.4 Run required PostgreSQL tests and checks.** Start the isolated PostgreSQL service, run Task 1's DB tests with `LATTICE_EXAMPLE_POSTGRES_URL` pointing to a dedicated disposable test database, and run `go test -race ./...`. Keep integration test data separate from smoke data. If executing Go from the builder container is simpler than publishing PostgreSQL, use an ephemeral builder-stage image on the Compose network; do not add a permanent service solely for tests. Run `bash -n examples/all-modules/test-compose.sh`, then execute that script to completion. Build with a clean module graph and confirm no Node tool is invoked. If an actual environment limitation blocks Docker, preserve implementation and report the precise blocker; do not claim Compose passed.
- [ ] **2.5 Document the exact working flow.** Root README links to this example. Example README gives `docker compose up --build`, `http://localhost:8080/admin/`, `admin@example.test` / `admin12345`, `curl http://localhost:8080/health`, logs, stop, explicit destructive reset, and the smoke command. Include a compact twelve-module coverage table mapping Core to lifecycle, Data to records, HTTP to listener, Task/Schedule/Event to workflow, Admin/Dashboard to login/management, Data Dashboard to records UI, and the three Health modules to checks/endpoints/UI. Note these credentials/secrets are local testing defaults and persistent accounts are not reset by changing Compose credentials.
- [ ] **2.6 Review and finish.** Review the actual diff against every spec section and plan item. Mark steps only with observed evidence; record commands/results and remaining blockers below. Run `git diff --check`. Confirm only intended files changed. Commit by explicit paths. If a worktree was used, report whether it is merged and offer to merge; do not silently merge or imply unmerged changes are in the main checkout.

## Progress and evidence

- Planning: inspected all twelve module READMEs and relevant provider/lifecycle implementations with filesystem reads and jcodemunch. Existing module contracts support this composition without API changes.
- Planning: local Go is `go1.27.5`; official image metadata confirms `golang:1.27-bookworm` and PostgreSQL 18's `/var/lib/postgresql` volume layout (sources linked in spec).
- Planning: no implementation files or new worktree created. The current checkout is `/workspace`, branch `main`.
- Pending: user review/approval of this PostgreSQL plan and switch to Luna.
- Implementation and runtime verification: not started.

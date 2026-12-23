# All-modules PostgreSQL example

## Intent and scope

Provide the smallest useful example application that demonstrates every Lattice module and starts from a checkout with `docker compose up --build`. The user requested PostgreSQL and initial administrator credentials directly in Compose environment variables. Planning happens in Sol; implementation waits for the user to switch to Luna and approve the implementation plan.

## Approach

Use one Go application and one PostgreSQL service. Both run in a new root `compose.yaml`; the existing `docker-compose.codex.yml` remains the development environment. SQLite was initially proposed and the user selected PostgreSQL instead. Separate initialization, API, and worker containers would add deployment concepts without helping this example, so initialization and execution share Core's standard lifecycle.

Keep the application in `examples/all-modules/` as an independent Go module with local replacements for all twelve framework modules. Reuse the existing module APIs and embedded dashboard assets. Do not introduce another frontend, Node build, message broker, production deployment mode, or framework API changes.

## User experience

- Run `docker compose up --build` at the repository root.
- Open `http://localhost:8080/admin/` and sign in with `admin@example.test` / `admin12345`.
- Use the existing administrator/role management, Data Explorer, and Health Checks pages.
- Data Explorer contains a small seeded `Note` model and read-only `TaskRun` records created by background work.
- Every ten seconds Schedule publishes a Task. Task persists one `TaskRun` per task ID, then publishes an Event. A separate listener logs the completion. Logs include the task ID, and TaskRun rows provide durable evidence of execution.
- `GET /` redirects to `/admin/`; `GET /health` performs real aggregate checks. Enable the existing individual module health endpoint too.
- Restarting or recreating the app keeps database records and existing administrator credentials. Seed insertion is idempotent and never resets edited records. `docker compose down` preserves data; `docker compose down -v` explicitly resets this example.

## Composition and lifecycle

Register `data`, `http`, `task`, `schedule`, `event`, `admin`, `dashboard`, `data-dashboard`, `health`, `health-http`, and `health-dashboard`; Core runs them through `core.RunLattice`. Include a small application provider and event listener. Use exact default permission namespaces for both dashboard extensions. Map all HTTP route providers to the same `web` listener at `0.0.0.0:8080`.

Application Setup discovers Data, Schedule, and Event, registers models and the ten-second action, and returns their actual dependency keys. Task supplies its publisher through `RegisterTasks`. Initialize seeds a uniquely identified welcome Note after Data migrates every registered schema. The listener's source subscription is available before Setup and filters application completion events.

Use PostgreSQL through GORM's established driver. The SQL pool must have room for Task's dedicated LISTEN connection and normal application work; use ten open connections. Task listens in the same process, with two concurrent handlers. Bound every scheduled publication to five seconds using the application lifetime context. A cancelled application context stops publications promptly; Schedule's context-free `Invoke` must not block shutdown indefinitely. Task processing observes cancellation and uses a unique task ID plus `ON CONFLICT DO NOTHING` to prevent duplicate records under at-least-once execution. Publish completion after the insert succeeds, only for newly inserted rows. Event delivery remains best effort and process-local.

Use signal cancellation for SIGINT/SIGTERM, allow Core to finish shutdown, and then close the application's SQL pool. Configure Task shutdown to ten seconds and Compose stop grace to thirty seconds.

## Compose and environment

Use PostgreSQL 18 (`postgres:18-bookworm`) with `POSTGRES_USER=lattice`, `POSTGRES_PASSWORD=lattice`, and `POSTGRES_DB=lattice`. Persist it in a named volume mounted at `/var/lib/postgresql`, matching the [official PostgreSQL 18 image](https://raw.githubusercontent.com/docker-library/postgres/master/18/bookworm/Dockerfile). Keep its database port internal to Compose. App startup depends on a successful `pg_isready` health check.

The app service supplies these literal values; no `.env`, generated secret, or manual bootstrap step is required:

| Variable | Value |
| --- | --- |
| `LATTICE_DATABASE_URL` | `postgres://lattice:lattice@postgres:5432/lattice?sslmode=disable` |
| `LATTICE_ADMIN_EMAIL` | `admin@example.test` |
| `LATTICE_ADMIN_PASSWORD` | `admin12345` |
| `LATTICE_JWT_SECRET` | `local-example-jwt-signing-secret-32` |
| `LATTICE_CSRF_KEY` | `0123456789abcdef0123456789abcdef` |
| `LATTICE_DATA_DASHBOARD_KEY` | `fedcba9876543210fedcba9876543210` |

Enable Dashboard's existing insecure-cookie option for this local plain-HTTP example. State once in the README that these credentials and secrets are local testing defaults. Bind the published application port to `127.0.0.1:8080`. Use a Go 1.27 multistage image with a Go-only build, embedded assets, and a small Debian runtime containing CA certificates and curl. The [official Go image manifest](https://raw.githubusercontent.com/docker-library/official-images/master/library/golang) lists `1.27-bookworm`.

## Acceptance and implementation latitude

Verify a fresh Compose build and database bootstrap, CSRF-protected login, authenticated dashboard extensions, a Note CRUD operation, aggregate and individual health endpoints, scheduled TaskRun creation and event logging, and persistence across app restart and stack recreation without volume deletion. Verify duplicate task handling, cancellation, and invalid payloads with focused Go tests. Keep tests around integration behavior rather than duplicating library test suites.

The implementation plan chooses helper signatures, test structure, and file layout. Implementation must complete and verify every plan item, preserve progress in the repository, and compare the result against the entire plan before reporting completion. No implementation worktree has been created during planning; if implementation uses one, report its merge status and offer merging it when finished.

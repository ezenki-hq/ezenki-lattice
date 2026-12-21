# Task module implementation progress

Updated: 2026-12-21, Sol planning handoff.

## Approved scope and current state

- User approved the full [design](../specs/2026-12-21-ezenki-lattice-task-design.md), including reuse of Data's database and the proposed defaults.
- [Implementation plan](2026-12-21-ezenki-lattice-task.md) is written and self-reviewed; awaiting user review and switch from Sol to Luna.
- No product code, Go dependency installation, or new Task project exists yet. Only planning documents have changed.
- Planning checkout: `/workspace`, branch `main`. No implementation worktree created. Worktree merge status: not applicable. Implementation must record its chosen checkout and merge status here.
- Execution approach: awaiting user selection (native or subagent-driven). User requires Sol for planning and Luna for implementation and controls the model switch.

## Checklist

- [x] Inspect current Lattice architecture through jCodeMunch and actual source.
- [x] Inspect River v0.51.3 source/documentation and both database/sql drivers.
- [x] Resolve database ownership choice: borrow Data's shared pool.
- [x] Write design; independent Superpowers builder-check: “nothing important left.”
- [x] Obtain user design approval.
- [x] Write implementation plan and self-review against approved scope.
- [ ] Obtain plan review/execution approach; user switches to Luna.
- [ ] Execution setup: skill/worktree/baseline/dependency source checks.
- [ ] Task 1: isolated project and validated task values.
- [ ] Task 2: publishers, channels, responses, contexts, loops.
- [ ] Task 3: River queues, worker dispatch, database integration.
- [ ] Task 4: discovery, migrations, Run and graceful shutdown.
- [ ] Task 5: actual PostgreSQL and SQLite integration suites.
- [ ] Task 6: deployment example, module docs and jCodeMunch guide.
- [ ] Task 7: full review, verification, requirement comparison and branch finish.

## Evidence available before implementation

- `/usr/local/go/bin/go version`: go1.27.5 linux/amd64; Go is absent from default PATH.
- `go test ./...` passed in Core and Data during design research.
- Docker daemon reported version 28.5.2 and is reachable.
- River's Go proxy release v0.51.3 corresponds to tag commit `8c5872cab9e69f7832eac75f58e87ec551a51cd6`.
- Temporary research source lives under `/tmp/lattice-task-research/github.com/riverqueue/`; it is not a repository dependency or a substitute for checking resolved implementation dependencies.
- Lattice jCodeMunch repo ID: `ezenki-hq/ezenki-lattice`, refreshed during design research. Pinned River research ID: `local/river@v0.51.3-21ab4b40`. Future sessions should discover actual IDs and refresh stale indexes.

## Resume rules

Read user instructions, design, plan, and this progress file. Resume from unchecked steps; do not treat interruptions, context transitions, or completion of one task as completion of the feature. Update this file with tests, commits and remaining steps after each task. Once implementation is authorized and the user has switched to Luna, continue until every task is implemented and verified or a genuine blocker prevents progress.

Whenever asking the user a question, stop immediately and wait for the response before any further commands, edits or investigation. If a worktree is used, report whether it has been merged and give the user the option to merge it.

Implementation has started on branch `2026-12-21-ezenki-lattice-task` in `/workspace` (in-place branch, no linked worktree). Starting commit `665f625`.

- [x] Execution setup, baseline, interface preflight. Core and Data `go test ./...` passed.
- [x] Task 1: RED tests failed on missing contract/helper definitions; GREEN targeted and full Task tests passed; `go vet ./...` passed. Commit `80e0ab1` (`feat(task): define validated task contracts`).
- [ ] Tasks 2–7 remain.

Ruling: defer River module pins until Task 3 introduces actual imports — `go mod tidy` removes unused direct requirements, while Task 1's compilation-ready isolated project has no River implementation yet; dependency versions will be pinned in the first task that imports them and locked by go.sum — cost if wrong: dependency pin appears later than the plan's Task 1 boundary, with no runtime or compatibility effect.
- [x] Task 2: added TaskProvider and per-provider publisher channels with unique capacity-one confirmed response channels, async nil responses, snapshots, context-aware admission, cancellation-linked confirmed inserts, detached async inserts, and async failure logging. Targeted/full tests, race tests and vet passed. Commit recorded in Git.
- [ ] Tasks 3–7 remain.
- [x] Task 3: pinned River v0.51.3 and matching database/sql, SQLite drivers; added stable SHA-256/base32 queues, private job/worker validation and dispatch, concrete client/migrator setup over the borrowed GORM pool, PostgreSQL polling mode, local queues only, fixed MaxWorkers 100, no setup migrations. Queue/routing/pre-migration tests, full Task tests and vet passed. Commit recorded in Git.
- [ ] Tasks 4–7 remain.
- [x] Task 4: Setup discovers exactly one Data module and TaskProviders, assigns distinct stable-key publishers, detects duplicate queue keys and Task instances, returns Data dependency; Initialize applies River migrations; Run supports publish-only/listening modes, readiness, and publisher/River shutdown. Setup and SQLite migration/publisher-only lifecycle tests, full Task tests, race and vet passed. Commit recorded in Git.
- [ ] Tasks 5–7 remain. Integration suites and docs/examples are not complete.
- [x] Task 5: real SQLite and PostgreSQL River lifecycle integration verifies persisted ID/routing, processing, a fail-once retry, max attempts/priority/future scheduling, SQLite JSONB availability, and shutdown. `scripts/test-postgres.sh -count=1 -timeout=90s` and its `-race -count=1 -timeout=120s` run both passed with Postgres 18. Commit recorded in Git.
- [ ] Tasks 6–7 remain.
- [x] Task 6: added runnable deployment example and role tests, Task README covering API, semantics, options, retries, lifecycle, both DBs and deployment, root module link, architecture examples and jCodeMunch instructions for Lattice and resolved River source. `go test ./examples/...`, build, full Task tests/vet passed. SQLite single-service confirmed publish+execute and multi-service init+async publisher+separate executor smoke runs passed. Commit recorded in Git.
- [ ] Task 7: final code review, full branch verification and requirement audit.

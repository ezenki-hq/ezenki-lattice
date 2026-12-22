# Native persistent Task progress

Updated: 2026-12-22. Luna implementation started; Data Task 1 is in progress.

## Authorization and handoff

The user approved the native persistent Task design after explicitly requiring the existing Data module. Database operations required by Task must be added to Data. The user requires Sol for planning and Luna for implementation and switches the model personally. The implementation plan is ready for review; wait for the user's response/model switch before product edits.

- Design: `docs/superpowers/specs/2026-12-22-native-persistent-task-design.md`.
- Plan: `docs/superpowers/plans/2026-12-22-native-persistent-task.md`.
- Planning checkout: `/workspace`, branch `main`.
- Implementation branch: `native-persistent-task` at `/workspace`, based on `d2f82f81e3409f30e1aefd6109498cd067b8972c`. It is a branch in the shared checkout, not a linked worktree; it has not been merged.
- Product edits are now underway in Data atomic helper files. No River removal or Task lifecycle changes have started.

## Completed planning

- [x] Read the superpowers using/brainstorming/writing-plans skills.
- [x] Review existing Task/Data code, tests, examples, lifecycle strategies, and current documentation.
- [x] Use jcodemunch route, ranked context, and TaskPublisher/TaskOptions blast-radius analysis; cross-check indexed findings against the checkout.
- [x] Write and commit the design; required independent builder check reported nothing important left.
- [x] Correct the design to make Data mandatory and record user approval.
- [x] Write/self-review a complete implementation plan with fixed interfaces, ordered testable tasks, full requirement coverage, and a final implementation audit.

## Implementation checklist

- [x] Baseline and implementation branch setup: `/workspace`, branch `native-persistent-task`, base `d2f82f8`; `go test ./... -count=1` passed in Data and Task before edits.
- [ ] Task 1: Data atomic mutation, bounded delete, database clock, transaction validation.
- [ ] Task 2: Data transactional notifications and PostgreSQL listener lifecycle.
- [ ] Task 3: Task model, native store, options/config, retry policy.
- [ ] Task 4: Existing publishing preserved; synchronous PublishTx.
- [ ] Task 5: Shared execution capacity, handlers, routing and polling.
- [ ] Task 6: Heartbeats, fenced results, recovery and retention.
- [ ] Task 7: Native module/lifecycle integration, distributed/crash tests, River code/dependency removal.
- [ ] Task 8: Public documentation/examples, complete verification and requirement mapping.
- [ ] Final report including worktree merge state and merge option if applicable.

## Evidence and remaining work

Planning documents pass `git diff --check`. No product tests have been run during planning. Establish baselines during implementation and record exact commands/results here; PostgreSQL tests must run in required mode and cannot be counted as verified when skipped. Go may need `/usr/local/go/bin` added to PATH.

Current next action: finish Data Task 1. Added and committed the Data atomic API, SQLite UPDATE RETURNING path, PostgreSQL CTE with `FOR UPDATE SKIP LOCKED`, and database clock expressions (commits `9d98873`, `abaeec6`). `TestFindAndUpdateReturnsUpdatedRows` was observed failing before SQLite implementation, then passed after it. Current `go test ./...` in Data passes. Added bounded deletion, basic transaction validation, and a SQLite predicate/delete/transaction test (`a70d660`). Data full tests and `go vet ./...` pass. Added independent SQLite pool claiming and database clock offset tests. `go test ./... -count=1`, ten repeated concurrency/clock runs, `go test -race ./...`, and `go vet ./...` passed in Data. Added a required PostgreSQL SKIP LOCKED integration test and PostgreSQL/GORM dependencies. The PostgreSQL test initially exposed wrong table selection and bind ordering; both were fixed. With Docker host `dind`, required PostgreSQL TestPostgresAtomicSkipLocked passes. Full Data tests and race tests pass with `LATTICE_TASK_REQUIRE_POSTGRES=1`, and `go vet ./...` passes. The disposable PostgreSQL container was removed. Added SQLite zero/negative limit, ordering, unknown-field, custom-table and predicate tests; extended `task/scripts/test-postgres.sh` to run Data and Task. The shared PostgreSQL script passed both modules with PostgreSQL required, and Data race/vet checks remain green. Task 1 still needs review for unsupported scopes/composite-key validation and final commit/task checklist audit. Task 2 now has Data Notify/Listen APIs, transactional PostgreSQL NOTIFY, a borrowed-pool pgx listener with reconnect/backoff/coalesced wakes and explicit cancellation/UNLISTEN, plus SQLite polling fallback. PostgreSQL commit/rollback notification tests pass through the shared disposable script; Data race tests and vet pass. Task 2 still needs reconnect/resource-leak tests. Task 3 now has a private GORM task record, native store insertion/transactional notification, routed atomic claims with unique tokens, fenced renewal/result writes, retry delay policy, and the configured defaults. SQLite tests cover routing, transaction rollback and retry exhaustion; the required PostgreSQL script now verifies native task claiming too. Task tests, race tests, vet and the shared PostgreSQL script passed before commit `2b678f5`. Task 3 still needs delayed/retry boundary coverage and Data-owned migration wiring. Task 4 now adds synchronous `TaskPublisher.PublishTx`, with lifecycle cancellation and admission joining, and tests prove caller-owned commit/rollback. Task and Data test/race/vet runs pass. One implementation caveat remains for lifecycle wiring: each publisher must receive its native transaction callback from Task.Setup. Task 5 now has a shared-capacity coordinator, registration-scoped claiming, polling/wake support, handler panic capture, and a capacity/routing test proving concurrency stays at two while an unregistered module remains pending. Full Task tests, race tests and vet pass. Task 5 still needs claim-stop race and cancellation/recovery integration coverage. Task 6 now renews leases during handler execution, cancels on renewal loss, fences final results, recovers expired executions with retry/exhaustion policy, and supports bounded terminal retention cleanup. Tests cover renewal beyond original expiry, loss cancellation, stale result rejection, recovery, and cleanup. Full Task tests, race tests, and vet pass. Task 6 still needs concurrent recovery and shutdown integration tests. Task 7 wires Data model registration/migration, native store callbacks, publisher-only and listening roles, notification filtering with polling fallback, shared-capacity execution, maintenance, graceful lease-renewing shutdown, and removes River implementation/tests/dependencies. Native single-service and transactional lifecycle tests plus graceful-shutdown lease renewal pass. The shared required PostgreSQL script passes Task and Data; Task race tests and vet passed. Active River references remain in Task README, root README and architecture docs, so Task 8 must remove/update them. Listener reconnect and cross-process crash/concurrency tests, broader Task 1 validation, Task 2 listener reconnect/resource tests, and Task 6 concurrent recovery tests remain. Task 8 remains. After a shell command uses PATH=/usr/local/go/bin, gofmt must also use that PATH (gofmt was initially unavailable in default PATH). The worktree is clean no more: inspect current diff before continuing. Continue all tasks to completion; user authorized implementation and tests.

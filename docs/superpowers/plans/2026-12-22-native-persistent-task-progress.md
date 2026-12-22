# Native persistent Task implementation progress

Updated: 2026-12-22. All eight implementation tasks are complete; the current verification pass is recorded below.

## Authorization and checkout

- The user approved the design and implementation plan, required Data as the database module, and authorized implementation plus tests.
- The implementation is on branch `native-persistent-task` in `/workspace`, based on `d2f82f81e3409f30e1aefd6109498cd067b8972c`.
- This is the shared checkout, not a linked worktree. The branch has not been merged.
- No River schema or record migration is provided, as authorized.

## Implementation summary

1. **Data atomic operations and time:** added `FindAndUpdate`, `DeleteBatch`, PostgreSQL `FOR UPDATE SKIP LOCKED`/`UPDATE RETURNING`, SQLite bounded `UPDATE RETURNING`, scope/model validation, database wall clock expressions, and live transaction validation.
2. **Data notifications:** added transaction-scoped PostgreSQL Notify and a borrowed-pool LISTEN subscription with reconnect/backoff/coalescing/cancellation. SQLite reports listener capability unavailable and uses polling.
3. **Task state and retries:** added a Data-registered GORM task record, routed atomic claims with per-attempt tokens, retry scheduling and metadata, and normalized defaults/options.
4. **Publishing:** kept confirmed and asynchronous publisher APIs, added synchronous caller-transaction `PublishTx`, and retained owner-scoped publishers.
5. **Execution:** added Task-wide capacity accounting, registered-owner routing, polling/wake/completion claiming, error-returning handlers, and panic handling.
6. **Leases and retention:** added heartbeat renewal, fenced completion/retry, expired-attempt recovery, ownership-loss cancellation, and bounded opt-in terminal cleanup.
7. **Lifecycle and removal:** wired model registration through Data and Lattice lifecycle strategies; added publisher-only and listening roles, graceful drain/renewal, process-crash recovery coverage, PostgreSQL multi-pool claiming/recovery/notification tests, and removed River implementation/tests/dependencies.
8. **Documentation and examples:** updated Data/Task/root/architecture guidance and deployment examples. Added compile-checked examples for confirmed, asynchronous, transactional, retry/delay, and configuration use.

## Requirement-to-source/test map

| Approved behavior | Implementation | Verification |
| --- | --- | --- |
| Data-owned atomic claim/update, safe scopes, bounded delete, DB time and live transaction | `data/atomic*.go`, `data/clock.go`, `data/transaction.go` | `data/atomic_test.go`, `data/clock_test.go`, `data/postgres_test.go` |
| Transactional notify, reconnect, cancellation, connection cleanup, SQLite fallback | `data/notifications*.go` | `data/notifications_test.go` |
| Persistent task fields, attempts/retries/delay, claim routing and tokens | `task/record.go`, `task/store.go`, `task/retry.go`, `task/config.go` | `task/store_test.go`, `task/retry_test.go`, `task/config_test.go` |
| Confirmation, fire-and-forget, caller-owned transactions, module-only publishing, and bounded transaction shutdown | `task/publisher.go`, `task/publishing.go`, `task/module.go`, `task/lifecycle.go`, `task/store.go` | `task/publisher_test.go`, `task/transaction_test.go` (including graceful drain and deadline cancellation), `task/integration_test.go` |
| Task-wide capacity and only local provider claims | `task/executor.go` | `task/executor_test.go`, PostgreSQL concurrent service test in `task/store_test.go` |
| Renewable lease, lost-owner cancellation, fenced result, retry recovery and retention | `task/lease.go`, `task/maintenance.go`, `task/store.go` | `task/lease_test.go`, including optional and bounded cleanup for both terminal states; `task/crash_test.go`, PostgreSQL concurrent recovery test |
| Initialize-only, run-only, single service, publisher-only, graceful and forced shutdown | `task/module.go`, `task/lifecycle.go` | `task/lifecycle_test.go`, `task/integration_test.go` |
| PostgreSQL committed destination wake-up before fallback poll | `data/notifications_postgres.go`, `task/lifecycle.go` | `TestPostgresNotificationWakesTaskBeforePolling` in `task/store_test.go` |
| Public guidance and executable API examples | Data/Task READMEs, root README, `docs/architectures.md`, deployment example | `task/examples_test.go`, `task/examples/deployment/main_test.go` |

Task handlers have at-least-once execution semantics. The Task guide documents idempotency, cancellation, stable module keys, leases, polling, retention, transaction commit semantics, and pool ownership/capacity requirements.

## Verification evidence

Commands use `/usr/local/go/bin` on PATH. PostgreSQL script sets `LATTICE_TASK_REQUIRE_POSTGRES=1`; it runs both Task and Data against a disposable PostgreSQL 18 container, so PostgreSQL checks were not skipped.

- `bash task/scripts/test-postgres.sh -count=1 -timeout=180s` — Task, deployment example, and Data passed, including real PostgreSQL atomic claims, concurrent independent stores, recovery contention, listener reconnect/cleanup, transactional notifications, database clock progression inside a transaction, and notification wake-up before a five-second poll.
- `bash task/scripts/test-postgres.sh -race -count=1 -timeout=300s` — same suites passed under the race detector. The listener-close test checks `pg_listening_channels()` on the reused one-connection pool and confirms `UNLISTEN` state does not leak.
- `task/lease_test.go` verifies no retention when disabled, cleanup of completed and failed records when enabled, total batch bounds, and preservation of pending records.
- `TestPublishTxGracefulDrainThenDeadlineCancellation` proves admission shutdown returns while an admitted transaction call receives grace, and deadline cancellation joins it without taking transaction ownership.
- `runAttempt` panic handling, failed-attempt-to-success error retention, and claimed-attempt timestamp metadata have explicit Task tests. The transaction context now flows through Data insertion and notification on the same caller transaction.
- `(cd task && go test ./... -count=1 -timeout=180s)` — passed, including subprocess crash recovery, publisher-only behavior, delayed eligibility, shutdown deadline, and compile-checked examples.
- All seven downstream modules (`core`, `http`, `event`, `admin`, `dashboard`, `data-dashboard`, `schedule`) passed `go test ./... -count=1 -timeout=180s` and `go vet ./...`.
- `go vet ./...` passed in Data and Task.
- `go mod tidy` and `go mod tidy -diff` passed in Data and Task.
- `gofmt` was applied to changed Go files; `git diff --check` passed.
- `git grep -n 'github.com/riverqueue'` found no River dependency references. Active Task documentation and implementation no longer include River guidance; superseded historical planning links remain intentionally.

## Review notes

- The PostgreSQL notification connection is borrowed from Data's existing GORM pool. Operators must leave pool capacity for it and ordinary work; Task does not tune the pool.
- `RequireTransaction` can verify a live transaction and matching dialect. GORM does not expose transaction origin, so callers must derive it from the Data database and retain commit/rollback ownership.
- A process-crash integration test uses a child test process and SQLite file, then waits for natural lease expiry. PostgreSQL separately verifies cross-instance claim and recovery fencing with independent pools.
- The design/plan do not guarantee exactly-once side effects. Handlers must remain idempotent.

## Completion

- All eight approved plan tasks and their design requirements were audited against the source/test map above.
- Final PostgreSQL-required normal and race runs passed after the last source changes. Formatting, Data/Task vet and tidy checks, downstream tests/vet, dependency scan, and diff checks passed.
- Final verification additions are committed as `edd6460 test(task): complete native persistence verification`, `3176415 test(data): verify listener cleanup releases session state`, `d1f9275 test(task): cover optional terminal retention`, `7c8f75c fix(task): bound transaction publisher shutdown`, and `f7f6276 fix(task): propagate shutdown context through publish transaction`; the earlier implementation commits remain on the same branch.
- Final review tests cover listener session cleanup, complete retention behavior, transaction publication shutdown grace/cancellation, handler panic/error metadata, and successful retry state. The final required PostgreSQL normal/race run passed after the transaction-context changes.
- The branch is not merged. It is in the shared `/workspace` checkout rather than a worktree.

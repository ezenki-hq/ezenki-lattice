# Data Dashboard implementation progress

- Execution: native Luna implementation in `/home/codex/.codex/worktrees/06c4/workspace`.
- Branch: `2026-12-19-ezenki-lattice-data-dashboard`, based on `9b0257b03f7b7aac2e267692261efd29c143932c`.
- Merge status: not merged.
- Design and ten-task plan were approved before implementation. `docs/mockups/data-dashboard-mockup/` remains unchanged.

## Tasks

- [x] 1. Data registration-time dashboard exclusion descriptor — `1f4ab78`.
- [x] 2. Exclude all six Admin-owned models — `4425bd6`.
- [x] 3. Optional authenticated portal component and module lifecycle — `e8a0d55`.
- [x] 4. Model metadata, alias-safe policy, renderer discovery and sensitive presentation boundary — current task commit.
- [x] 5. Opaque typed record keys and bounded server-side queries — current task commit.
- [x] 6. Field conversion, defaults/null handling and typed CRUD — current task commit.
- [x] 7. Relationship discovery, selectors and transactional association policy — pending commit.
- [ ] 8. Authenticated URL state, handlers and operation enforcement.
- [ ] 9. Mockup-based HTMX workspace, drawers and component assets.
- [ ] 10. Samples, browser acceptance, documentation and complete verification.

## Verification record

- Task 1: Data tests, race tests and vet passed.
- Task 2: Admin tests, race tests and vet passed.
- Task 3: Data Dashboard tests and vet passed; existing Dashboard tests passed.
- Task 4: `/usr/local/go/bin/go test ./... -run 'Test(Metadata|Policy|SensitiveProjection|Renderer)'`, `/usr/local/go/bin/go test -race ./...`, and `/usr/local/go/bin/go vet ./...` passed in `data-dashboard/`.
- Task 5: `/usr/local/go/bin/go test ./... -run 'Test(RecordKeys|RecordQueries|Query)'`, full module tests, race tests and vet passed. Coverage includes complete composite keys, valuer key round trips, model-bound tokens, masked PK tokens, literal LIKE escaping, typed/null filters, sensitive field rejection/omission, page clamping and database LIMIT.

- Task 6: focused Task 6 tests, full module tests, `go test -race ./...`, `go vet ./...`, and `git diff --check` passed. Tests cover typed CRUD, callbacks, model/database defaults, zero/NULL preservation, sensitive replacements, custom parsing, JSON/time/null fields, hooks, soft deletes, transactional bulk rollback and safe error mapping.

- Task 7: focused relationship tests, full module tests, `go test -race ./...`, `go vet ./...`, and `git diff --check` passed. Coverage includes reference discovery, self and composite relationships, candidate/member pagination, masked sensitive target fields, target-read enforcement, paginated membership patching, join-only many-to-many updates and transaction rollback.

## Next action

Commit the completed Task 7 files, then start Task 8 by mapping the approved URL state and handler contracts to the existing admin HTTP/router APIs.

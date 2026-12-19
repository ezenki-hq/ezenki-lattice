# Dashboard implementation progress

## State

- Model phase: Sol planning; waiting for plan review and the user's switch to Luna.
- Approved design: `docs/superpowers/specs/2026-12-19-ezenki-lattice-dashboard-design.md` (approved 2026-12-19).
- Plan: `docs/superpowers/plans/2026-12-19-ezenki-lattice-dashboard.md`.
- Execution: native via superpowers:executing-plans in Luna; Tasks 1–9 complete, Task 10 active.
- Checkout: `/workspace`, branch `2026-12-19-ezenki-lattice-dashboard`. No linked worktree was created; no merge is pending.
- Preserve modified `codex-exec.sh` and untracked `docs/mockups/`.

## Planning evidence

- Reviewed Core lifecycle/registry, HTTP routes/listener keys, AdminProvider/JWT/pipelines/RBAC, tests/READMEs and actual mockup.
- Used superpowers and jcodemunch; indexed repo as `ezenki-hq/ezenki-lattice`.
- User selected additive optional Admin search instead of scanning account pages.
- Fresh design reviewer reported "nothing important left"; user approved the design.
- Core, HTTP, Admin, Data and Event passed `/usr/local/go/bin/go test ./...` before implementation.
- Installed Go: 1.27.5 at `/usr/local/go/bin/go`, initially absent from shell PATH. Node/npm exist for maintainer builds.

## Implementation status

- Task 1: complete; commit `f5b02c4`. Search API and tests are
  implemented. RED: focused test compile failed because SearchAdmins was absent.
  GREEN: `/usr/local/go/bin/go test -run '^TestSearchAdmins' -count=1 ./...`
  passed after implementation; `/usr/local/go/bin/go test ./...` passed in
  `admin/`. `gofmt -l` and `git diff --check` were clean. Literal SQL LIKE
  metacharacters and SQL-looking input are tested. Files: admin/search.go,
  search_test.go, provider.go, module.go, README.md, and plan checkbox.
- Task 2: complete; commit `03bdf9e`. Config/URL tests
  observed missing-API failures and an encoded-path assertion failure before
  fixes. `/usr/local/go/bin/go test ./...`, `go mod tidy`, and `go vet ./...`
  passed in dashboard. BasePath/defaults/CSRF key/listener snapshot and safe
  relative URL checks are implemented. Registered-route landing validation moves
  to Task 5 because routes are not assembled yet.
- Task 3: complete; commit `fff2483`. Core Setup discovers
  module component providers, selects Admin and optional search provider, checks
  IDs/navigation/widgets, records Chi routes and rejects duplicate patterns,
  then publishes one prepared namespaced handler. Focused setup/router/namespace
  tests, full tests, race, vet and formatting passed. `go mod tidy` completed.
- Task 4: complete; commit `feat(dashboard): embed compiled local frontend resources` plus `d7f1c7a` branding asset isolation coverage. Resource/template isolation, path validation, embedded assets, local pinned dependencies, build script, and notices are in `dashboard/`. `npm ci` passed; two `npm run build` runs produced identical `static/dist` SHA-256 manifests; `/usr/local/go/bin/go test -count=1 ./...`, `go vet ./...`, and `git diff --check` passed. Log: `.superpowers/sdd/2026-12-19-ezenki-lattice-dashboard/task-4-tests.log`.
- Task 5: complete; shared mockup shell, helper templates, grouped navigation, safe full/fragment/history rendering, widgets/fallbacks, shared routes and base-path landing validation are implemented. `/usr/local/go/bin/go test -run 'Test(Rendering|Navigation|Overview)' -count=1 ./...`, full dashboard suite, and `go vet ./...` passed. Frontend was rebuilt twice with matching SHA-256 manifests.
- Task 6: complete; Admin JWT login/logout, current-admin/claims context, dynamic Admin permissions, return-path validation, HTTP and HTMX auth expiry behavior, CSRF protection, challenge-action rendering, and bounded request bodies are implemented. The real SQLite fixture covers account deactivation, permission updates, Admin outage, cross-origin and cookie-mismatched CSRF, unsafe HTMX expiry, single-use challenge continuation, and logout/login CSRF rotation. `/usr/local/go/bin/go test -run 'Test(Login|Authentication|HTMXAuthentication|CSRF)' -count=1 ./...`, `/usr/local/go/bin/go test -count=1 ./...`, `/usr/local/go/bin/go test -race -count=1 ./...`, `go vet ./...`, and `git diff --check` pass. Log: `.superpowers/sdd/2026-12-19-ezenki-lattice-dashboard/task-6-tests.log`.
- Task 7: complete; added the built-in `admins` component through the same namespace and rendering pipeline as extensions. It supports search/paginated account listing, create/read/edit/deactivate/reactivate/delete, administrator password reset, and current-user profile/password change. Existing Admin error contracts, fields, and role storage are reused. Authenticated account permissions are enforced per route and read/write UI controls; profile operations use the current identity only. `/usr/local/go/bin/go test -run 'Test(Administrator|AccountEndpoint|Profile|Pagination)' -count=1 ./...`, the complete dashboard suite, `go test -race -count=1 ./...`, `go vet ./...`, `git diff --check`, and `npm run build` pass. Log: `.superpowers/sdd/2026-12-19-ezenki-lattice-dashboard/task-7-tests.log`.
- Task 8: complete; added role lifecycle/detail pages, account role assignment/removal, permission definition and assignment pages, and effective permission inspection through existing Admin methods. All collections and assignment choices use lookahead pagination. Route guards apply all-of permissions, role read alone does not expose permission definitions, and protected Super Admin errors remain Admin-owned. Tests cover role lifecycle, multiple role union, inactive identities, every route across grant combinations, protected-operation state, and 55 roles/definitions with later-page assignment. `/usr/local/go/bin/go test -run 'Test(Role|ProtectedAdministration|LargeRole)' -count=1 ./...`, full Dashboard tests, race tests, `go vet ./...`, Admin tests, `git diff --check`, and `npm run build` pass. Log: `.superpowers/sdd/2026-12-19-ezenki-lattice-dashboard/task-8-tests.log`.
- - Task 9: complete (implementation staged for commit). Added two independently namespaced example components with same-basename templates/assets, protected nested routes, permission-aware navigation/widgets, an external-package SQLite integration test, prefixed/no-preflight Tailwind output, a loopback-first Go sample server, and configuration/component/build/auth documentation. `npm run build:example` twice produced identical CSS SHA-256; `/usr/local/go/bin/go test -count=1 ./examples/...` passed; `/usr/local/go/bin/go build -o /tmp/lattice-dashboard-example ./examples/server` passed. Root README and upstream third-party references updated. Evidence: task-9-tests.log.

## Current implementation handoff

The active Luna executor is on branch `2026-12-19-ezenki-lattice-dashboard`
in `/workspace`. It is not a separate worktree and has not been merged. Tasks
1–8 are complete. Continue with public-API examples and full configuration,
security, extension, and build documentation in Task 9, then browser/HTTP
verification, the Go-only consumer build, and the whole-plan audit in Task 10.
Preserve `codex-exec.sh` and `docs/mockups/`.

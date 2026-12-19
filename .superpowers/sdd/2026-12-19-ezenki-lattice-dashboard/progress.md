# SDD ledger — plan: docs/superpowers/plans/2026-12-19-ezenki-lattice-dashboard.md

Branch: `2026-12-19-ezenki-lattice-dashboard`, based on approved plan commit `eaed633`. Work is in `/workspace` on a feature branch, not a linked worktree; no merge is pending. Preserve pre-existing `codex-exec.sh` modification and `docs/mockups/`.

Pre-flight: Task 1 produces optional `admin.AdminSearchProvider.SearchAdmins(context.Context, string, Page) ([]Admin, int64, error)`; Task 3 consumes it for built-in component setup; interfaces align with approved design. Task 2 defines Resources and AuthenticationActionUI consumed by Tasks 3, 4, 6; declarations can be staged early, behavior remains in owning tasks. Task 3 ComponentContext is extended by Tasks 4–6; avoid breaking prior contracts. Task 5 Page/Render/navigation/widget interfaces consumed by Tasks 6–9; Task 6 provides auth services used by Tasks 7–8. No other cross-task public interface conflicts found.

Task 1: complete (commits eaed633..f5b02c4, tests: /usr/local/go/bin/go test -count=1 ./... → exit 0 — ok  	github.com/ezenki-hq/ezenki-lattice/admin	10.890s (log: task-1-tests.log))
Task 3: complete (commits 03bdf9e..fff2483, tests: /usr/local/go/bin/go test -count=1 ./... → exit 0 — ok  	github.com/ezenki-hq/ezenki-lattice/dashboard	0.152s (log: task-3-tests.log))

Task 4: complete (base fff2483; commit feat(dashboard): embed compiled local frontend resources). RED: focused Test(Resources|Assets) compile failed for absent resource/asset APIs. GREEN: /usr/local/go/bin/go test -run 'Test(Resources|Assets|Embedded)' ./...; full /usr/local/go/bin/go test -count=1 ./...; /usr/local/go/bin/go vet ./...; git diff --check — all pass. npm ci passed; npm run build twice with identical SHA-256 output manifests. Evidence: task-4-tests.log.

Task 5: RED observed: focused rendering/navigation/overview tests initially failed to compile on absent public APIs. GREEN: focused and full tests pass; tests cover document/fragment/history response selection, no-store/Vary merging, escaped data, precommit template errors, safe status errors, deterministic/all-of navigation, unknown icon fallback, owner-template widget isolation, unauthorized widget suppression, failures/cancellation, empty fallback, shared overview/assets, nested base path routing, component scripts/styles loaded once, and invalid landing routes. `go vet ./...` and `git diff --check` clean; frontend rebuild output is deterministic. Task 4 follow-up commit d7f1c7a adds branding override isolation; Task 5 commit: feat(dashboard): render the shared shell and component widgets.
Task 5: complete (commits 35c3876..7670d52, tests: bash -c 'cd /workspace/dashboard && /usr/local/go/bin/go test -count=1 ./...' → exit 0 — ok  	github.com/ezenki-hq/ezenki-lattice/dashboard	0.151s (log: task-5-tests.log))
Task 6: complete (commits 0af03aa..90f66d4, tests: /usr/local/go/bin/go test -run 'Test(Login|Authentication|HTMXAuthentication|CSRF)' -count=1 ./... → exit 0 — ok  	github.com/ezenki-hq/ezenki-lattice/dashboard	3.613s (log: task-6-tests.log))
Task 7: complete (commits 90f66d4..77ec65d, tests: bash -c 'cd /workspace/dashboard && /usr/local/go/bin/go test -run "Test(Administrator|AccountEndpoint|Profile|Pagination)" -count=1 ./...' → exit 0 — ok  	github.com/ezenki-hq/ezenki-lattice/dashboard	4.196s (log: task-7-tests.log))
Task 8: complete (commits f509142..dc41e4a, tests: bash -c 'cd /workspace/dashboard && /usr/local/go/bin/go test -run "Test(Role|ProtectedAdministration|LargeRole)" -count=1 ./...' → exit 0 — ok  	github.com/ezenki-hq/ezenki-lattice/dashboard	4.917s (log: task-8-tests.log))
Task 9: complete (commits 186a706..e1167f7, tests: bash -c 'cd dashboard && /usr/local/go/bin/go test -count=1 ./examples/...' → exit 0 — ?   	github.com/ezenki-hq/ezenki-lattice/dashboard/examples/server	[no test files] (log: task-9-tests.log))
Task 10: complete (commits fd0d4e5..4ad213f, tests: bash .superpowers/sdd/2026-12-19-ezenki-lattice-dashboard/task-10-verify.sh → exit 0 — ok  	github.com/ezenki-hq/ezenki-lattice/event	0.004s (log: task-10-tests.log))

Final review: independent fresh-context whole-branch read-only review of eaed633999fc33a1441334b030b71614b7728450..ea92fe5. No Critical findings; nine Important and two Minor findings. Full review, declined-to-judge items and resolutions: final-review.md. Review package: review-eaed633..ea92fe5.diff.

Final: fixed overview component assets — TestSharedOverviewAndEmbeddedAssetRoutes RED→GREEN and browser login→overview→Tools dialog; final Dashboard suite pass.
Final: fixed route recorder wrapper/wildcard conflicts — TestSetupRejectsConflictingRoutesAndInvalidNavigation RED→GREEN, including returned Group/Route, Handle ordering, nested/root mounts; TestSetupAllowsMethodSpecificRoutesOnSamePath passes.
Final: fixed fragment/swap contract — TestRenderingEscapesAndBuffersFailures RED→GREEN, Admin outage wrapper assertion, TestAdminHTMXWorkspaceTargetsUseOuterSwap, browser 422 with exactly one workspace; final Dashboard suite pass.
Final: fixed protected-operation 409 swapping — Playwright protected last-Super-Admin delete now displays the explanation with one workspace; browser suite 4/4.
Final: fixed auth transition for history cache misses — Playwright Back after cookie loss reaches the login page; browser suite 4/4.
Final: fixed widget ID scope — TestOverviewWidgetsAndFallback and TestSetupScopesWidgetIDsToTheirComponent RED→GREEN; same component duplicates still fail.
Final: fixed query-bearing auth/asset landing exclusions — TestConfigRejectsUnsafePaths RED→GREEN for login/logout/assets with query strings.
Final: implemented documented AssetURL API — test initially failed to compile because the method was absent; TestComponentAssetURLValidatesDeclaredAsset and external example component build pass.
Final: fixed short viewport sidebar controls — Playwright performs a real My profile link click at 1280×720; browser suite 4/4.
Final: fixed absent asset filesystem panic — TestAssetsWithoutFilesystemReturnNotFound RED→GREEN.
Final: fixed stale HTMX breadcrumbs — browser checks out-of-band breadcrumb update; browser suite 4/4.

Final: Ruling: JWT revocation after logout/password changes remains Admin-owned per the approved design; each Dashboard request checks the existing Admin JWT and current account state — a token may remain usable until Admin expiry/deactivation/permission checks take effect.
Final: Ruling: deliberately insecure handlers in trusted compiled Go components remain the component author's responsibility under the approved extension trust model — a module that omits permission checks could expose its own data.

Final verification: `bash .superpowers/sdd/2026-12-19-ezenki-lattice-dashboard/task-10-verify.sh` exited 0 after the review fixes. Full log: final-review-tests.log. It ran Dashboard and example tests, race, vet, deterministic shared/example asset builds, Go-only consumer build/run, 4/4 Playwright browser tests, changed Admin tests/race/vet, Core/HTTP/Data/Event tests, HTTP race, formatting/tidy and diff checks.

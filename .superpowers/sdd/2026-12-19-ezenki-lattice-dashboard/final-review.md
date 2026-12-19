# Final whole-branch review

Review range: `eaed633999fc33a1441334b030b71614b7728450..ea92fe5`

Reviewer: fresh read-only review against the approved design, implementation plan and all five Review Focus conditions. The reviewer found no Critical issues and concluded “Not ready to merge” pending fixes. All findings below were addressed and verified in the final review fix pass.

## Findings and resolution

| Severity | Finding | Resolution and regression evidence |
| --- | --- | --- |
| Important | Overview omitted component CSS/JS, so widgets and normal navigation from overview lacked component behavior. | Overview includes all component entry resources. Go overview resource test and Playwright login → overview → Tools dialog pass. |
| Important | Returned Chi `Group`/`Route` routers bypassed route recording; `Handle` conflicts depended on registration order. | Return the wrapped routers; compare method/path and mount-subtree overlaps symmetrically. Tests cover returned wrappers, Handle before/after a method route, nested/root mounts, parameter aliases, and allowed GET/POST sharing. |
| Important | HTMX component errors returned a bare section, while full workspace fragments were swapped inconsistently; validation could nest duplicate workspace IDs. | Error fragments return the workspace wrapper and built-in workspace forms use `outerHTML`. Tests cover component/Admin-outage fragments, rendered template swap consistency, 422 forms, and exactly one workspace in browser. |
| Important | HTMX did not swap 409 responses, leaving protected-operation explanations invisible. | 409 is an allowed error swap; browser submits last-Super-Admin delete and sees the explanation with one workspace. |
| Important | HTMX history cache misses with lost authentication could show login at an authenticated URL. | History snapshots remain disabled and HTMX refreshes on history cache miss, producing a full browser request and login redirect. Browser Back after cookie loss reaches login. |
| Important | Widget IDs were incorrectly global. | Duplicate identity is keyed by component ID plus local widget ID. Setup and overview tests verify equal local IDs across components are allowed and duplicates within one component fail. |
| Important | Query strings bypassed reserved landing destinations (`login?return=overview`). | Validate the parsed landing path; tests reject query-bearing auth/asset paths. |
| Important | Documented `ComponentContext.AssetURL` API was missing. | Implemented validated namespaced API and used it in the public external example component; resource tests cover available, absent and unsafe paths. |
| Important | Fixed sidebar made navigation/account controls unreachable at 1280×720. | Sidebar navigation scrolls independently and account controls remain fixed. Browser performs a real My profile click at 1280×720. |
| Minor | Missing component asset filesystem caused an asset request panic. | Nil filesystem returns 404; regression test passes. |
| Minor | Breadcrumbs remained stale after HTMX navigation. | Breadcrumb region updates out of band; browser asserts the new Tools breadcrumb. |

## Declined to judge and rulings

- JWT revocation after logout/password changes is Admin-owned behavior, explicitly retained by the design. Dashboard revalidates token and current account state on each request. Cost if this boundary is wrong: a token may remain usable until Admin expiry, account deactivation or permission state invalidates access.
- Deliberately insecure route handlers inside trusted Go components are outside Dashboard's extension sandbox guarantee. Dashboard provides authentication/CSRF and permission middleware, while the component owns its authorization. Cost if this trust boundary is wrong: a trusted module could expose data or mutate state without the intended permission checks.

## Verification after fixes

`bash .superpowers/sdd/2026-12-19-ezenki-lattice-dashboard/task-10-verify.sh` exited 0. Full output is `final-review-tests.log`. It includes uncached Dashboard and example tests, race, vet, Admin tests/race/vet, Core/HTTP/Data/Event regression tests and HTTP race, deterministic frontend builds, the Go-only consumer, and 4/4 Playwright tests. Desktop/mobile screenshot hashes are recorded in the progress report.

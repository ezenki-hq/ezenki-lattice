# Ezenki Lattice Admin Dashboard Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. The user specified Sol for planning and Luna for implementation; wait for their model switch before executing.

**Goal:** Deliver an extensible, separate Go Admin Dashboard that follows the supplied mockup and reuses Lattice Core, HTTP, and Admin.

**Architecture:** Discover component providers during Core Setup, construct one immutable handler, and mount it through HTTPRouteProvider on configured listeners. Components own namespaced Chi routes, isolated template sets, embedded precompiled assets, and optional widgets. Authentication and data operations use AdminProvider; an additive optional AdminSearchProvider provides database search without changing AdminProvider.

**Tech Stack:** Go 1.27.0+, html/template, go:embed, existing Chi v5.5.0 and Huma v2.41.0, Admin/GORM, gorilla/csrf, Tailwind CLI, HTMX, Alpine.js with its focus plugin, esbuild for the maintainer build, SQLite integration tests, and Playwright verification.

**Spec:** [Approved design](../specs/2026-12-19-ezenki-lattice-dashboard-design.md). Read both documents completely before execution. Visual reference: `docs/mockups/lattice-admin-dashboard.html`.

## Global Constraints

- Project: `dashboard/`, module `github.com/ezenki-hq/ezenki-lattice/dashboard`, package `dashboard`, `go 1.27.0`. Use sibling replacements for Core, HTTP, Admin, Data, and Event; replacements are not transitive.
- Core and HTTP require no implementation changes. Admin changes are the additive search API, tests and docs. Do not expand AdminProvider or change ListAdmins.
- Reuse Admin JWTs, accounts, passwords, pipelines, permissions, and protected-role rules. No new authentication/session/account/permission storage or invented mockup fields.
- Embed templates and compiled assets. Go build/test/run never invokes Node/npm/npx or asset generation. Commit dependency locks and generated assets. Node is maintainer-only.
- Serve dependencies locally. Custom JavaScript, JSON data if any, CSS, and images live in separate files. Use named Alpine components/bindings from external JS, without inline executable handlers/script data.
- Discover definitions during Setup without invoking initialized Admin operations. HTTP serves after the Setup barrier. Component registration runs once, including on multiple listeners.
- Routes: `<base>/components/<id>/`; assets: `<base>/assets/components/<id>/`. Reserve separate dashboard, branding and auth-action asset namespaces.
- Required permissions use all-of semantics. Visibility is supplementary; every endpoint checks permissions.
- Cookies: host-only, HttpOnly, Secure by default, SameSite=Lax, Path=BasePath; JWT expiry bounds their lifetime. CSRF protects every unsafe method, including login/logout/continuation.
- Normal navigation renders full documents, HTMX renders workspace fragments, history restores render full documents. Send no-store and the specified Vary headers; disable localStorage history snapshots.
- Preserve unrelated modified `codex-exec.sh` and untracked `docs/mockups/`. Stage only explicit task paths.
- Use `/usr/local/go/bin/go` or add its directory to PATH. All existing modules passed `go test ./...` during planning.
- Every question to the user blocks work immediately. After implementation is approved and Luna is active, continue through every task/check or a genuine blocker. A milestone or compaction is not completion.

## Review Focus

1. Nested BasePath, malicious return URLs and similarly prefixed sibling paths must never escape Dashboard (Tasks 2, 6, 10).
2. HTMX expiry/deactivation must trigger login; an Admin outage must show an outage without silently logging out or swapping a login document into content (Tasks 6, 10).
3. Partial management grants and forged mutations must neither reveal adjacent data nor perform unauthorized operations (Tasks 7, 8).
4. Cross-component navigation/history must preserve independently compiled styles/scripts, current navigation, title and interactions (Tasks 4, 5, 9, 10).
5. Literal search characters, duplicate Chi routes behind wrappers, and collections beyond Admin's default 50 rows must respectively search literally, fail startup, and remain reachable (Tasks 1, 3, 8).

## File structure and execution

| Paths | Responsibility |
| --- | --- |
| `admin/search.go`, `search_test.go`; `provider.go`, `module.go`, `README.md` | Optional search API and integration |
| `dashboard/go.mod`, `go.sum`, `config.go`, `module.go`, `urls.go` | Project, config, lifecycle/HTTP and URL boundaries |
| `dashboard/component.go`, `registry.go`, `router.go` | Extension contracts, discovery and checked scoped routing |
| `dashboard/resources.go`, `assets.go`, `embed.go` | Isolated templates/filesystems and embedded files |
| `dashboard/render.go`, `views.go`, `navigation.go`, `overview.go` | Shell, typed helpers, fragments/history and widgets |
| `dashboard/context.go`, `auth.go`, `csrf.go`, `auth_actions.go` | Identity, permissions, cookies and login pipeline |
| `dashboard/administration.go`, `admins_handlers.go`, `roles_handlers.go`, `permissions_handlers.go`, `profile_handlers.go`, `forms.go`, `pagination.go` | Built-in component and Admin operations |
| `dashboard/templates/{shell,auth,helpers,admins}/*.gohtml` | Shared/auth/optional helper/built-in templates |
| `dashboard/frontend/{app.css,dashboard.js,runtime.js,brand/*.svg}` | Separate frontend source files |
| `dashboard/static/dist/*`, `package.json`, `package-lock.json`, `scripts/build.mjs`, `.gitignore`, `THIRD_PARTY_NOTICES.md` | Compiled output and reproducible maintainer tooling |
| `dashboard/*_test.go`, `testdata/*` | Behavior tests and fixtures |
| `dashboard/examples/components/*`, `examples/server/main.go` | Public-API multi-component example and Go server |
| `dashboard/browser/*`, `scripts/verify-go-only.sh`, `integration_test.go` | Browser, consumer-build and HTTP integration verification |
| `dashboard/README.md`, root `README.md` | User/developer documentation |
| `docs/superpowers/plans/2026-12-19-ezenki-lattice-dashboard-progress.md` | Durable task status, evidence, blockers and merge state |

Keep built-in administration in package dashboard to avoid Dashboard importing an internal component that imports Dashboard. External examples import the public package normally.

Execute natively in Luna using executing-plans. Before product edits, inspect checkout/worktree state; apply using-git-worktrees if isolation is needed. Record workspace path/base branch/merge state. If a worktree is created, tell the user before writing there. No dashboard worktree exists during planning.

Each task owns one red/green cycle and a commit. Missing-symbol build failures count as initial red for new APIs. Already-satisfied behavior should be tested and recorded, not artificially broken. Update this plan and progress after every task; commit only the listed files. Do not leave failing tests or placeholder production pages in a supposedly finished task.

Signature blocks omit imports. `http` means net/http; alias Lattice HTTP as `latticehttp`. Later tasks consume the exact public signatures established by earlier tasks; internal helpers may vary.

### Task 1: Add database-backed administrator search

**Files:** Create `admin/search.go`, `admin/search_test.go`; modify `admin/provider.go`, `admin/module.go`, `admin/README.md`.

**Interfaces:**

```go
type AdminSearchProvider interface {
    SearchAdmins(context.Context, string, Page) ([]Admin, int64, error)
}
func (m *module) SearchAdmins(ctx context.Context, query string, page Page) ([]Admin, int64, error)
```

Embed AdminSearchProvider in admin.Module so New exposes it. Leave AdminProvider unchanged. Reuse `ready`, `pageLimit`, `adminRecord` and existing errors.

Core pagination assertion after preparing two matching accounts with known stable order:

```go
rows, total, err := m.SearchAdmins(ctx, " ALI ", Page{Limit: 1, Offset: 1})
if err != nil || total != 2 || len(rows) != 1 || rows[0].ID != second.ID {
    t.Fatalf("rows=%v total=%d err=%v", rows, total, err)
}
```

- [x] Write `TestSearchAdminsNameEmailAndPagination`: Alice/Alicia/unrelated fixtures, trimmed mixed-case name/email match; `Page{Limit:1,Offset:1}` returns the second stable result and total 2. Blank query matches ListAdmins order; absent query results total 0; public values contain no hashes.
- [x] Write `TestSearchAdminsLiteralPatterns`: `%`, `_`, `!` and backslash are literal; `"' OR 1=1 --"` does not return all accounts. Escape LIKE's `!`, `%`, `_` with `!` as explicit escape; use bound parameters and LOWER(name)/LOWER(email). Document database collation behavior for non-ASCII text.
- [x] Write `TestSearchAdminsInvalidAndFailedRequests`: negative pagination, trimmed query longer than 320 bytes => ErrInvalidInput; uninitialized DB => ErrNotReady; canceled context/missing table returns an error without successful results. Default limit remains 50.
- [x] Run in admin: `go test -run '^TestSearchAdmins' -count=1 ./...`; observed missing SearchAdmins compile errors before implementation and pass after.
- [x] Implement filtered count/results using same filter, stable `created_at, id` order, existing pagination; no schema change or account scan/materialization. Document optional interface discovery and totals.
- [x] Run focused checks and `go test ./...`; PASS. Commit listed paths: `feat(admin): add optional administrator search provider`.

### Task 2: Establish configuration and safe URLs

**Files:** Create `dashboard/go.mod`, `go.sum`, `config.go`, `urls.go`, `config_test.go`, `urls_test.go`, and the progress file.

**Interfaces:** Declare Resources/AuthenticationActionUI types here if required for a compiling config; their behavior belongs to Tasks 4 and 6.

```go
type Branding struct { FS fs.FS; Logo, Favicon string }
type Config struct {
    BasePath string
    EndpointKeys []string
    ApplicationName string
    Branding Branding
    DefaultLandingPage string
    AdminModuleKey string
    CookieNamePrefix string
    InsecureCookies bool
    CSRFKey []byte
    AuthenticationActions map[string]AuthenticationActionUI
}
func normalizeConfig(Config) (Config, error)
func resolveURL(basePath, relativeURL string) (string, error)
```

- [ ] Add module metadata using existing sibling versions/replacements; write failing config/URL tests. Defaults: `/admin`, `Ezenki Lattice`, `overview`; normalize trailing slash. CSRFKey is exactly 32 bytes. Endpoint keys must be nonblank/unique; nil/empty preserves HTTP's documented mapped-mode skip behavior.
- [ ] `TestConfigRejectsUnsafePaths`: reject `/`, relative base, double slash, dot segments, backslash, controls, percent-encoded base segments, query/fragment, Chi braces/wildcards. Accept `/ops/lattice`. Landing is dashboard-relative; reject scheme/host/leading slash/traversal/encoded path ambiguities/fragment; allow `components/admins/accounts?q=alice`.
- [ ] Reject landing pages targeting login/logout/continuation/assets or the base redirect itself: only overview and registered authenticated component GET pages are valid. Add `TestLandingCannotCreateRedirectLoop`; also exercise unknown GET destinations after full routing is available in Task 5.
- [ ] `TestConfigSnapshot`: source slice/secret/action map/Resources slices/FuncMap mutations do not change snapshots. Filesystems/callback objects remain shared trusted dependencies. Validate branding paths/files and cookie names; reject typed-nil required FS/adapters and reserved cookie prefixes incompatible with Path/Secure flags.
- [ ] `TestDashboardURLBoundaries`: resolved URLs stay below `/ops/lattice/`; reject `//evil.test`, `https://evil.test`, `/ops/lattice-other/`, CRLF and encoded traversal. Return targets accept only canonical same-dashboard path/query; HX-Current-URL never establishes trust.
- [ ] Run `go test -run 'Test(Config|DashboardURL)' ./...`; expect red. Implement snapshotting and URL boundaries. Derive default cookie name prefix from a reversible URL-safe BasePath encoding so paths have distinct names. Validate default embedded branding in Task 4.
- [ ] Run focused tests and `go mod tidy`; expect PASS. Commit: `feat(dashboard): add configuration and safe URL handling`.

### Task 3: Discover components and register isolated routes

**Files:** Create `dashboard/component.go`, `registry.go`, `router.go`, `module.go`, `module_test.go`, `registry_test.go`, `router_test.go`, `test_helpers_test.go`; add resource/view declarations where required for compiling interfaces.

**Interfaces:**

```go
type Module interface { core.Module; core.SetupModule; latticehttp.HTTPRouteProvider }
func New(Config) (Module, error)
type ComponentProvider interface { GetDashboardComponents() []Component }
type Component interface {
    ID() string
    Navigation() []NavigationEntry
    RegisterRoutes(chi.Router, *ComponentContext) error
}
type NavigationEntry struct {
    ID, Label, Icon, Group, Path string
    GroupOrder, Order int
    RequiredPermissions []string
}
type Resources struct {
    Templates fs.FS
    TemplatePatterns []string
    Funcs template.FuncMap
    Assets fs.FS
    Stylesheets, Scripts []string
}
type ResourceProvider interface { DashboardResources() Resources }
type WidgetProvider interface { DashboardWidgets() []Widget }
type Widget struct {
    ID, Label string
    Order int
    RequiredPermissions []string
    Load func(context.Context) (WidgetContent, error)
}
type WidgetContent struct { Template string; Data any }
```

ComponentContext privately owns Admin/search providers, identity/URLs, resources and shared services. Component IDs match `^[a-z][a-z0-9-]{0,62}$`; built-in `admins` is reserved. Navigation Path is component-relative (`accounts`, `roles`, or empty for the component root); Chi registration paths begin with `/` on the scoped router. Snapshot definitions during Setup.

- [ ] `TestSetupDiscoversMultipleComponents`: a Core module returns two components; order is deterministic, original objects retained, errors identify provider/module. Setup probes assert no Admin DB/login/permission call before Setup barrier.
- [ ] `TestSetupRejectsInvalidProviders`: missing/ambiguous Admin, wrong explicit key, missing AdminSearchProvider, nil/typed-nil components, duplicate/reserved/invalid IDs, duplicate nav/widget IDs, blank labels, nil widget callbacks, registration errors. Explicit key selects among several providers.
- [ ] `TestScopedRouterRejectsConflicts`: repeated GET directly and via With/Group/Route, structurally identical parameter patterns (`/{id}` vs `/{name}`), Handle/method overlap at the same pattern, duplicate mounts and malformed patterns fail Setup. Different methods at one pattern remain valid. Opaque http.Handler mounts reserve an exclusive prefix; do not claim child routes can be inspected.
- [ ] `TestNamespaceCannotEscape`: all routes remain beneath the component prefix; malformed/traversing patterns fail; shared auth/assets cannot be overwritten. Navigation links must Match a concrete registered GET with a fresh Chi context, including nested pages and concrete parameter values; opaque mounts cannot validate nav targets. Complete landing-route validation in Task 5, once real shared routes exist.
- [ ] Run `go test -run 'Test(Setup|ScopedRouter|Namespace)' ./...`; expect red. Implement a checked chi.Router wrapper that records registrations before overwrite, propagates records through With/Group/Route, and walks inspectable mounts. Post-registration chi.Walk alone cannot detect overwritten handlers. Convert registration panics to component-qualified Setup errors. Component registration cannot remove outer middleware.
- [ ] Implement lifecycle/HTTP integration: New validates config, Setup builds/publishes handler only on success, Run waits for cancellation, GetEndpointKeys returns a copy, RegisterRoutes mounts prepared handler. Before successful Setup mount a safe 503 handler, never an unprotected fallback. Do not invent HTTP-host detection for its private implementation.
- [ ] `TestDashboardRegistersOnMultipleListeners`: mount on two host routers, registration count stays 1, independent requests work, cancellation exits, missing Setup gives 503. Use real finalized handlers as later tasks land; do not expose placeholder pages as completed features.
- [ ] Run full dashboard and focused race tests; expect PASS. Commit: `feat(dashboard): discover and namespace dashboard components`.

### Task 4: Embed local frontend resources and isolate templates/assets

**Files:** Create/complete `dashboard/resources.go`, `assets.go`, `embed.go`, `resources_test.go`, `assets_test.go`, `package.json`, `package-lock.json`, `.gitignore`, `scripts/build.mjs`, `frontend/app.css`, `frontend/dashboard.js`, `frontend/runtime.js`, `frontend/brand/logo.svg`, `frontend/brand/favicon.svg`, `static/dist/*`, `THIRD_PARTY_NOTICES.md`, and initial shell/auth/helper templates.

**Interfaces:** Task 3 Resources; internal `prepareResources(componentID string, resources Resources) (*template.Template,error)`. Public methods:

```go
func (c *ComponentContext) AssetURL(name string) (string,error)
func (c *ComponentContext) URL(relativeURL string) (string,error)
func (c *ComponentContext) DashboardURL(relativeURL string) (string,error)
func (c *ComponentContext) BasePath() string
```

- [ ] `TestResourcesTemplateIsolation`: two components define `content` and differing funcs without collision; redefining `dashboard.*` templates/reserved shared funcs fails. Template func names use valid identifiers (`dashboardURL`, not dotted names). Reject unmatched template globs, bad syntax, nil funcs and missing declared files.
- [ ] `TestAssetsNamespaces`: identical `app.js` names serve different component bodies; nested files work. Directory requests/dotfiles/traversal/encoded traversal expose nothing; template files are not assets. Reject invalid entry paths/extensions; set Content-Type/nosniff. Branding overrides defaults under `/assets/branding/`, serving only configured logo/favicon, not arbitrary files from Branding.FS. Shared/login/branding are public; Task 6 protects component assets.
- [ ] Run `go test -run 'Test(Resources|Assets)' ./...`; expect red. Implement isolated template sets containing optional shared helpers and strict fs.ValidPath/fs.Sub file serving without listings. Validate resource entry files at Setup.
- [ ] Select compatible maintained releases of Tailwind CSS/CLI, HTMX, Alpine, @alpinejs/focus, esbuild and maintainer Playwright, inspect current release/security metadata, and pin exact versions plus package-lock. Reuse sibling Go versions; Task 6 pins a maintained gorilla/csrf with PlaintextHTTPRequest support. Record actual versions/licenses; this plan does not prescribe unverified version numbers.
- [ ] Implement `npm run build`: explicit Tailwind source paths for templates/JS, reproducible minified CSS, separate dashboard.js, runtime.js bundling HTMX/Alpine/focus, copied SVGs. Expose documented HTMX/Alpine globals. No timestamps/absolute build paths. Load component entry scripts once before runtime initialization so they can register Alpine listeners/components; custom code remains in separate JS files.
- [ ] Embed templates and compiled output. `TestEmbeddedResourcesComplete` fetches nonempty shared CSS/JS/default branding and rejects CDN/remote-font/image dependencies or inline script data/build hooks. No Go command invokes npm.
- [ ] Run `npm ci`, `npm run build` twice and compare dist hashes; run focused/full Go tests; expect PASS. Commit: `feat(dashboard): embed compiled local frontend resources`.

### Task 5: Render the mockup shell, helpers, navigation, and widgets

**Files:** Create/complete `dashboard/render.go`, `views.go`, `navigation.go`, `overview.go`, `render_test.go`, `navigation_test.go`, `overview_test.go`; shell/helper/auth templates and frontend source/output.

**Interfaces:**

```go
type Breadcrumb struct { Label, URL string }
type Page struct {
    Template, Title, NavigationID string
    Breadcrumbs []Breadcrumb
    Data any
    Status int // zero means 200
}
type PageView struct {
    ApplicationName, Title, BasePath, ComponentID, ComponentPath, AssetPath string
    ActiveNavigation, CSRFToken string
    Administrator admin.Admin
    CSRFField template.HTML // only from trusted CSRF middleware
    Breadcrumbs []Breadcrumb
    Navigation []NavigationItem
    Data any
}
type NavigationItem struct { ComponentID, ProviderKey string; NavigationEntry; URL string; Active bool }
func (c *ComponentContext) Render(http.ResponseWriter, *http.Request, Page) error
func (c *ComponentContext) Error(http.ResponseWriter, *http.Request, int, string)
func (c *ComponentContext) Redirect(http.ResponseWriter, *http.Request, string)
```

Render buffers trusted component templates, then wraps content in a private shell view. Public PageView never accepts arbitrary trusted HTML content. Render errors return before committing response headers. Redirect validates a resolved dashboard-local destination: normal mutations get 303; HTMX mutations get 200 plus HX-Location JSON selecting `#dashboard-workspace` with outerHTML. Task 6 uses HX-Redirect for auth transitions/full initialization.

- [ ] `TestRenderingFullFragmentAndHistory`: normal response has one document/sidebar/header/workspace; HX-Request returns workspace/title and OOB sidebar, without document nesting. HX-History-Restore-Request returns a full document with or without HX-Request. Title/breadcrumbs/current nav stay correct. Assert no-store and Vary merges HX-Request and HX-History-Restore-Request without dropping existing values.
- [ ] `TestRenderingEscapesAndBuffersFailures`: malicious title/name/data escaped; unsafe URL fields cannot create javascript links; broken template returns error with no partial success response. Safe 403/404/405/422/500 full/fragment errors work and do not echo provider/SQL errors.
- [ ] `TestNavigationStableAndAuthorized`: all-of visibility, generic unknown-icon fallback, deterministic group/entry/provider/component/id order, startup link validation; permission backend errors fail closed. Use test identity/permission callbacks until real Task 6 wiring exists.
- [ ] `TestOverviewWidgetsAndFallback`: deterministic order, owner template isolation, duplicate IDs rejected, unauthorized Load never called, request cancellation propagated; a failed widget leaves a safe placeholder and other widgets. No visible widgets => authorized links; no links => empty state/profile link. No built-in fabricated metrics.
- [ ] Run `go test -run 'Test(Rendering|Navigation|Overview)' ./...`; expect red. Implement shell matching the mockup: 244px desktop sidebar, 66px header, navy `#182337`, indigo `#4e56d8`, background `#f5f6f9`, white panels/rounded controls/compact table typography; off-canvas sidebar near 800px. Use real links, application branding and current-user data; no fake Content/Settings routes.
- [ ] Provide optional named helpers `dashboard.header`, `.table`, `.pagination`, `.form`, `.field`, `.button`, `.dialog`, `.dropdown`, `.notification`, `.status`, `.error`. Define corresponding typed view structs in views.go: HeaderView, TableView/TableColumn/TableRow, PaginationView, FormView/FieldView, ButtonView, DialogView, DropdownView/DropdownItem, NotificationView, StatusView, ErrorView. Use escaped strings for labels/cells/messages, safe URL helpers for actions; components can use arbitrary own content templates.
- [ ] Implement external named Alpine data/bindings for sidebar/dialog/dropdown, focus trapping/return, Escape/outside dismissal and labels. Set `hx-history="false"` in shell/auth views. HTMX events add CSRF headers, allow deliberate validation/error fragment swaps, reset sidebar/focus, and update title/navigation only for dashboard-local targets. Load all declared component styles/scripts once per full authenticated document, in registry/entry order, to support cross-component HTMX swaps.
- [ ] Register real overview route and complete shared-route/landing validation. Rebuild assets; run focused/full Go tests; expect PASS. Commit: `feat(dashboard): render the shared shell and component widgets`.

### Task 6: Integrate Admin authentication, permission checks, and CSRF

**Files:** Create `dashboard/context.go`, `auth.go`, `csrf.go`, `auth_actions.go`, `auth_test.go`, `csrf_test.go`, `auth_actions_test.go`; complete auth templates and outer middleware; update dependency metadata/notices and frontend output as needed.

**Interfaces:**

```go
func Administrator(context.Context) (admin.Admin, bool)
func Claims(context.Context) (admin.TokenClaims, bool)
func (c *ComponentContext) HasPermissions(*http.Request, ...string) (bool,error)
func (c *ComponentContext) RequirePermissions(...string) func(http.Handler) http.Handler
type AuthenticationActionUI struct {
    Resources Resources
    Template string
    Data func(context.Context, json.RawMessage) (any,error) // optional; nil means no display data
    Parse func(*http.Request) (any,error) // required; no auth/storage side effects
}
```

Dashboard owns GET/POST `/login`, POST `/login/continue`, POST `/logout`, GET `/overview`, and authenticated base-root redirect, all under BasePath. No GET mutates credentials/accounts. Auth action assets use `/assets/auth/<key>/`; keys allow ASCII letters/digits/dot/underscore/hyphen, excluding slash/blank/dot-segments. Action template data is wrapped with safe CSRF and continuation fields, not embedded script data.

- [ ] Build a real Admin/Data/SQLite fixture with migrations via core.RunLattice, a probe mounting Dashboard after Setup, httptest clients and cookie jars. Wrap a real/fake provider to inject backend/permission/token errors without accessing Admin private fields.
- [ ] `TestLoginCookieAndLogout`: success validates returned JWT with Admin, sets correct cookie flags/scope/expiry; access JWT absent from HTML/URLs/body/storage. Invalid credentials produce generic failure, rate limit 429, expired/tampered JWT denied. Logout requires POST/CSRF and clears exact scope; no new revocation/refresh/session store.
- [ ] `TestAuthenticationCurrentState`: delete/deactivate account after token issuance denies next request; role/permission changes take effect immediately; Admin outage gives safe 500/503 without clearing a valid cookie. Typed context accessors return safe current Admin/claims. Component files and all component routes share authentication.
- [ ] `TestHTMXAuthenticationExpiry`: expiry/invalid auth => HX-Redirect to login, no login-document workspace swap; ordinary requests get 303. Validate nested return paths, external/protocol-relative URLs, encoded traversal, CRLF and lookalike prefixes. Login cannot redirect outside Dashboard.
- [ ] Test that saved return targets resolve to registered authenticated GET pages, excluding auth/assets/base redirects. Expired auth on an unsafe HTMX request redirects to login even if its CSRF state is stale; valid auth with an invalid CSRF token still receives 403.
- [ ] `TestCSRFCoversEveryUnsafeRoute`: valid field/header succeeds; missing/malformed/cookie-mismatched tokens fail login/continuation/logout/external POST/PUT/PATCH/DELETE. Cross-origin Origin/Referer fails even with token. Local development HTTP still requires tokens; GET renders without mutation. Test CSRF state rotation on login/logout and a fresh next GET.
- [ ] `TestAuthenticationActions`: initial challenge gives no access cookie; adapter sees safe Data; correct single-use continuation issues final access cookie; expired/replayed/invalid token and unknown actions fail closed. A second action rotates continuation. Posted action key cannot change Admin's stored step; arbitrary Action.Path is not followed. GET refresh restarts login; only selected adapter resources load.
- [ ] Run `go test -run 'Test(Login|Authentication|HTMXAuthentication|CSRF)' ./...`; expect red. Pin a maintained gorilla/csrf; configure copied 32-byte key, host-only cookie Path/HttpOnly/Secure/SameSite, `csrf_token` field, `X-CSRF-Token` header and safe error renderer. Use PlaintextHTTPRequest only for explicit InsecureCookies, never UnsafeSkipCheck. Preserve strict production origin behavior and document original Host/TLS proxy expectations; do not automatically trust forwarded headers.
- [ ] Implement Admin Login/ContinueAuthentication/ValidateToken/GetAdmin/HasPermission integration and typed context. Distinguish invalid/inactive/missing accounts from infrastructure errors. Cap submitted auth/management bodies with http.MaxBytesReader at 1 MiB before parsing; malformed/oversized bodies fail safely. Never redisplay/log passwords or tokens. No dashboard JWT signing.
- [ ] Build middleware chains explicitly: cap unsafe bodies before parsing; public login/continuation receive CSRF directly; protected pages/component routes/logout authenticate before CSRF validation, then dispatch/authorize. This preserves expiry redirects without bypassing CSRF for authenticated mutations. Error renderers must also work before a CSRF token or authenticated context exists.
- [ ] Login success/logout clears the exact-scope CSRF cookie and redirects to a fresh GET that issues fresh state; HX-Redirect forces a complete document. Do not extend token expiry or leave stale rendered forms. Keep opaque existing continuation tokens in hidden POST fields only, never URLs/browser storage.
- [ ] Run full dashboard tests, auth race tests and vet; expect PASS. Commit: `feat(dashboard): integrate Admin login permissions and CSRF`.

### Task 7: Implement built-in administrator and profile management

**Files:** Create `dashboard/administration.go`, `admins_handlers.go`, `profile_handlers.go`, `forms.go`, `pagination.go`, `admins_handlers_test.go`, `profile_handlers_test.go`, `pagination_test.go`, and `templates/admins/{accounts,account,account_form,account_delete,account_password,profile}.gohtml`; attach built-in registry entry and rebuild CSS.

**Interfaces:** Internal `newAdministration(admin.AdminProvider,admin.AdminSearchProvider) Component` uses the same Component/ResourceProvider API as external modules. `readPage(*http.Request) (admin.Page,error)` reads `page`/`per_page`, defaults page 1/25 rows, max 100, rejects negatives/nonintegers/overflow/conflicting duplicate values. `makePagination(*http.Request,admin.Page,int64) PaginationView` preserves validated search/query/path.

Relative routes under `components/admins`; permission suffixes below mean the existing `admin.*` keys:

| Method/path | Permission / operation |
| --- | --- |
| GET `/` | redirect to accounts |
| GET `/accounts` | admins.read; SearchAdmins with q/page/per_page |
| GET `/accounts/new`; POST `/accounts` | admins.write; create form/CreateAdmin |
| GET `/accounts/{adminID}` | admins.read; detail, edit form only with write |
| POST `/accounts/{adminID}/edit` | admins.write; UpdateAdmin name/email/active |
| GET/POST `/accounts/{adminID}/delete` | admins.write; confirmation/DeleteAdmin |
| GET/POST `/accounts/{adminID}/password` | admins.write; confirmed ResetPassword |
| GET `/profile`; POST `/profile/password` | authenticated current identity; ChangePassword |

- [ ] `TestAdministratorManagementFlow`: real login/list/search/create/read/edit/deactivate/reactivate/reset/delete; assert provider state, new-password login, normal PRG and HTMX redirect. Search/pagination/empty/no-match/status views survive refresh and maintain URL state.
- [ ] `TestAdministratorInputAndPagination`: invalid email/name/password confirmation produce field errors, safe values retained, passwords blank; malformed/oversized form fails; bad pagination => 400; missing record => 404. ErrInvalidInput => 422; ErrLastSuperAdmin/ErrProtectedRole => useful 409; unexpected/duplicate DB errors => safe failure without SQL details. Do not change Admin's existing error contract just for UI classification.
- [ ] Table-driven `TestAccountEndpointAuthorization`: every listed route with no/partial/all grants, including forged writes/reset/delete. Read-only cannot mutate; write-only can create without acquiring read permission. Basic accounts.read listing never enriches roles/permissions without their read grants. Hide unavailable controls and choose overview after write-only success if the normal destination is unreadable.
- [ ] `TestProfileCannotTargetAnotherAdmin`: posted target IDs cannot select another user; wrong current password fails, correct password succeeds, no management grant required, existing JWT naturally expires per Admin. The profile link works for an active user with no grants.
- [ ] Run `go test -run 'Test(Administrator|AccountEndpoint|Profile|Pagination)' ./...`; expect red. Implement exclusively through providers/search/ComponentContext; no Dashboard GORM/storage logic. Use genuine fields and multiple-role support; never last-login/invitation/new permission fields.
- [ ] Register built-in ID admins through the registry. Add account navigation and profile link; add roles/permission navigation only with real Task 8 handlers so startup validation remains accurate. Account and role assignments are separate operations rather than misleading atomic composite saves.
- [ ] Rebuild assets; run focused/full Dashboard tests; expect PASS. Commit: `feat(dashboard): manage administrator accounts and own profile`.

### Task 8: Implement roles, assignments and permission inspection

**Files:** Create `dashboard/roles_handlers.go`, `permissions_handlers.go`, `roles_handlers_test.go`, `permissions_handlers_test.go`, `templates/admins/{roles,role,role_form,role_delete,permissions,account_roles,effective_permissions}.gohtml`; update administration/navigation/detail helpers and CSS output.

**Interfaces:** Consume existing AdminProvider methods, Task 7 form/pagination and Task 6 middleware. Paginate every displayed collection/choice list; use lookahead when APIs have no count. A single Page{} result never means all rows.

| Relative route | Existing required permissions |
| --- | --- |
| GET `/roles`; GET `/roles/{roleID}` | admin.roles.read; permissions enrichment also admin.permissions.read |
| GET `/roles/new`; POST `/roles`; POST `/roles/{roleID}/edit`; GET/POST `/roles/{roleID}/delete` | admin.roles.write |
| GET `/accounts/{adminID}/roles` | admin.admins.read + admin.roles.read |
| POST `/accounts/{adminID}/roles/assign`; POST `/accounts/{adminID}/roles/{roleID}/remove` | admin.admins.write + admin.roles.write |
| GET `/permissions` | admin.permissions.read |
| GET `/roles/{roleID}/permissions` | admin.roles.read + admin.permissions.read |
| GET `/accounts/{adminID}/permissions` | admin.admins.read + admin.permissions.read |
| POST `/roles/{roleID}/permissions/assign`; POST `/roles/{roleID}/permissions/remove` | admin.permissions.assign + admin.roles.read |

- [ ] `TestRoleManagementFlow`: create/read/update/delete, account role assign/remove, multiple roles, effective permission union, inactive-account behavior. Definitions read-only; ordinary and HTMX forms use canonical redirects.
- [ ] Table-driven `TestRolePermissionEndpointAuthorization`: test every route with none/partial/all permissions; missing any all-of grant => 403 without mutation. Role-read alone never exposes definitions through enrichment; direct links/forged POSTs remain protected.
- [ ] `TestProtectedAdministrationErrors`: last active Super Admin delete/deactivate/role removal, protected-role rename/delete/explicit permission assignment preserve state and display safe Admin 409 errors. Reuse the provider's transactions/protections rather than reproducing them.
- [ ] `TestLargeRolePermissionCollections`: at least 55 roles/definitions; later-page role and permission selection/assignment work; account roles/effective permissions beyond row 50 remain reachable. Use a test module's namespaced AdminPermissionProvider and cheap role fixtures, avoiding dozens of expensive password hashes.
- [ ] Run `go test -run 'Test(Role|ProtectedAdministration|LargeRole)' ./...`; expect red. Implement provider-only handlers, lookahead/pagination and explicit assignment actions. Distinguish success/failure per operation without claiming rollback across independent Admin calls.
- [ ] Add real roles/permissions nav and action visibility, empty/validation states/protected-role explanations. Rebuild CSS; run full Dashboard and Admin tests; expect PASS. Commit: `feat(dashboard): manage roles and existing permission assignments`.

### Task 9: Add public-API examples and documentation

**Files:** Create `dashboard/examples/components/{module.go,module_test.go,embed.go,templates/*.gohtml,assets/*.css,assets/*.js,frontend/example.css,frontend/example.js,frontend/build.mjs}`, `examples/server/main.go`, `dashboard/README.md`; modify root README, maintainer build scripts and notices.

**Interfaces:** Example is a core.Module implementing ComponentProvider and returning `example-reports` and `example-tools`. One component has multiple navigation entries and one supplies a widget. Both use public APIs, embedded templates/assets, existing permission-provider conventions and clearly labelled demo data.

- [ ] `TestExampleComponentsUseOnlyPublicAPI`: external-package test compiles/starts provider with Lattice. Identical local template/asset names do not collide; nested pages route; declared CSS/JS load once in deterministic order; nav/widget obey permissions. No private shell imports or template assumptions.
- [ ] Compile the example Tailwind stylesheet separately with a component prefix, no preflight, explicit sources and a utility absent from Dashboard sources. Commit resulting example CSS/JS. Scope custom selectors to its root; use public URL/AssetURL/Render helpers and idempotent Alpine/HTMX lifecycle or delegated events.
- [ ] Implement sample Go server with SQLite/admin.Models migrations, Data/Admin/HTTP/Dashboard/example modules and listener keys; loopback binding by default, explicit development HTTP flag. Read bootstrap credentials and JWT/CSRF keys from sample inputs; do not ship fixed production credentials. Dashboard never owns migrations. A sample readiness endpoint supports browser tests.
- [ ] Run `go test ./examples/...` and `go build -o <temporary-output> ./examples/server`; expect PASS without Node execution. Build example frontend separately and verify repeatable hashes.
- [ ] Document all config fields/defaults/errors, CSRF key persistence/multiple instances, cookie/proxy behavior, lack of JWT revocation, lifecycle/selection/listener mapping, exact interfaces/routes, server permissions, full/fragment/history/errors, optional helpers, widgets, entry loading and resource ownership. Include compiling external/action-adapter examples and Admin search docs.
- [ ] Document Tailwind source discovery/literal classes/safelists/prefix/preflight and why runtime registration cannot extend shared compiled CSS. Separate maintainer npm/build/browser commands from Go-only consumer commands. Include third-party versions/licenses/references and root module link.
- [ ] Run examples/tests and frontend builds; expect PASS. Commit: `docs(dashboard): add extensibility examples and build guidance`.

### Task 10: Verify browser behavior, Go-only consumption and whole-plan completion

**Files:** Create `dashboard/browser/dashboard.spec.mjs`, `browser/playwright.config.mjs`, `scripts/verify-go-only.sh`, `integration_test.go`; update package scripts/docs/progress and implementation only as failures require.

**Interfaces:** Task 9 Go server, public APIs and existing HTTP listeners. Browser tests start a Go-built binary, not a Node application server.

- [ ] `TestNestedDashboardHTTPIntegration`: actual HTTP module on distinct loopback listener keys, BasePath `/ops/lattice`, branding/name/default-landing query overrides, multiple components; direct requests, protected assets, redirects/404/405/logout/cancellation work; hook count stays 1. Follow existing listener tests to avoid port-reservation races.
- [ ] Add Playwright smoke cases for login, direct bookmarks/refresh, HTMX URLs/title/sidebar, search/pagination, back/forward cache misses, cross-component CSS/JS after repeated swaps, create/edit validation, role operations, dialog/dropdown Escape/focus return, profile password, logout, and expiry/deactivation during HTMX navigation. Use genuinely short Admin token lifetime for expiry, not handcrafted JWT changes.
- [ ] Capture/inspect desktop 1440x1000 and mobile 390x844 screenshots against the HTML mockup. Assert sidebar/header, off-canvas navigation, no body overflow and labelled controls; do not require the mockup's illustrative data. Fail on uncaught browser errors or external dependency requests. Include disabled-JavaScript login/navigation/form checks for progressive enhancement.
- [ ] Implement/run verify-go-only.sh: temporary consumer with explicit sibling replacements imports Dashboard/example, builds via absolute Go path with PATH containing Go/C tool symlinks but no node/npm/npx; assert Node is absent and embedded resource fetches succeed. Never rename/remove installed programs. No Go generation step runs.
- [ ] Run `npm ci`, `npm run build`, example build twice with hash comparison, and documented browser command. Install Playwright browser if necessary; record exact commands/results/screenshots. A download/tool failure is not a pass: attempt reasonable alternatives, record genuine blocker, and complete independent checks.
- [ ] In Dashboard and changed Admin, ensure `gofmt -l .` empty, `go mod tidy` introduces no unintended diff, `go test -count=1 ./...`, `go test -race -count=1 ./...`, `go vet ./...` pass. Run uncached regression tests in Core/HTTP/Data/Event and HTTP race checks for shared mounting. Browser/Node checks remain explicit maintainer steps outside ordinary Go tests.
- [ ] Apply verification-before-completion; audit actual code against the user request, approved design, every checkbox and the coverage table below. Confirm final assets match source and no placeholders/unfinished features remain. Obtain whole-change review through the executing-plans workflow, resolve findings and rerun affected checks; do not spawn implementation agents merely because review is available.
- [ ] Record verified results/remaining blockers, commit explicit paths (`test(dashboard): verify complete browser and Go-only integration`), and report changes/tests/limitations. Report actual worktree merge state; if used and unmerged, explicitly offer to merge. A phase/milestone/compaction is not grounds to stop before all tasks are implemented and verified.

## Final coverage audit

Compare this table with actual code/tests and record evidence in progress before claiming completion.

| Approved requirement | Tasks |
| --- | --- |
| Review/reuse Core/HTTP/Admin; independent project/conventions | planning, 1–3, 9–10 |
| Mockup layout, responsive styling, SSR/Tailwind/HTMX/Alpine | 4–5, 7–8, 10 |
| Separate files/local dependencies/compiled embedded assets/Go-only consumer | 4, 9–10 |
| Multiple components/module, IDs/nav/icons/grouping/order/discovery | 3, 5, 9 |
| Namespaced routes/templates/assets/shared resources | 3–5, 9–10 |
| External Tailwind discovery/prefix/compilation contract | 4, 9–10 |
| Full/fragment rendering, refresh/bookmarks/history/title/current nav | 5–6, 10 |
| Optional headers/tables/pagination/forms/buttons/dialogs/dropdowns/notices/status/errors | 5, 7–8, 10 |
| Admin JWT login/logout/cookies/context/current account state | 6, 10 |
| All unsafe methods protected; expiry/invalid auth including HTMX | 6, 10 |
| Existing authentication pipeline without new session store | 6, 9 |
| Built-in search/CRUD/password/activation using actual Admin model | 1, 7 |
| Existing roles/permissions/assignments/protected Super Admin | 7–8 |
| Widgets, authorized navigation fallback, empty/error states | 5, 9–10 |
| Config base/listeners/name/logo/favicon/default landing | 2–4, 10 |
| Configuration/component/rendering/widgets/assets docs and compiling example | 9 |
| Auth/discovery/routing/rendering/management/config tests | 1–8, 10 |
| Whole-plan comparison, durable progress, Luna/worktree handoff | all, 10 |

## Primary implementation references checked during planning

Pin actual dependency releases during implementation and preserve the lock thereafter.

- [Tailwind CLI](https://tailwindcss.com/docs/installation/tailwind-cli), [source discovery/safelisting](https://tailwindcss.com/docs/detecting-classes-in-source-files), [preflight/prefixed imports](https://tailwindcss.com/docs/preflight).
- [HTMX history snapshots](https://htmx.org/attributes/hx-history/) and [HX-Location target/history](https://htmx.org/headers/hx-location/).
- [Alpine package installation/initialization](https://alpinejs.dev/essentials/installation).
- [gorilla/csrf API and cookie/form/header options](https://pkg.go.dev/github.com/gorilla/csrf).

## Self-review and handoff

- [x] Every approved design section maps to implementation and verification tasks in the coverage table.
- [x] Public type/method names match across tasks; root-package built-in code avoids import cycles.
- [x] All five Review Focus conditions have explicit tests in owning tasks.
- [x] Steps name concrete files, commands, behavior and provider APIs; dependency versions left to the builder are explicit choices.
- [x] No product scaffolding, dependency installation or implementation occurred in Sol.
- [ ] User reviewed the plan and switched to Luna; native execution may begin.

# Ezenki Lattice Admin Dashboard design

Status: approved by the user on 2026-12-19; implementation pending the plan and
the user-controlled switch from Sol to Luna.

Builder check: a fresh Go reviewer reported "nothing important left" after
reviewing this design against the repository. No implementation has started.

## Intent and scope

Add `dashboard/` as an independent Go project with module path
`github.com/ezenki-hq/ezenki-lattice/dashboard` and package `dashboard`. It gives
administrators a shared browser interface and lets other Lattice modules supply
their own pages and overview widgets. Reuse Core for discovery/lifecycle, HTTP for
listeners/routing, and Admin for accounts, authentication, passwords, and RBAC.

Use `docs/mockups/lattice-admin-dashboard.html` as the visual reference (the actual
repository path corresponding to the request's `docs/mockup`). Preserve its dark
navy sidebar, indigo accents, light header and background, white panels, compact
tables, status badges, rounded controls, and mobile navigation. Replace its sample
data and hash-based JavaScript pages with real server-rendered routes. Content,
Settings, activity logs, last-login fields, invitations, and invented account
fields are out of scope. The real Admin model supports multiple roles, rather
than the mockup's single role selector.

Success means importing applications build and run using Go alone; normal links,
refreshes, and HTMX navigation all work; every exposed operation enforces existing
permissions; and an external module can contribute several isolated components
without changes to Dashboard, Core, or HTTP.

## Approaches

The user selected a separate dashboard plus an additive database-search API in
Admin. Keeping Admin entirely unchanged and scanning its paginated account lists
would preserve the current API but make every search traverse accounts. Search
belongs beside the existing Admin database operations. Add an optional interface
without expanding the existing `AdminProvider` interface, so existing provider
implementations continue to compile.

Use independently compiled component CSS. An application-wide Tailwind build
would allow one combined stylesheet, but would couple independently developed
modules to an application's frontend build and undermine the Go-only consumer
contract. Runtime Tailwind compilation is unnecessary and excluded.

The implementation decisions below were proposed from the existing code and
accepted in the user's design approval.

## Existing architecture and integration

Core's `Setup` callbacks execute in unspecified order, before any `Run` callback.
Dashboard must discover dependencies during Setup without invoking Admin methods
that require Admin's own Setup to have finished. Discover `admin.AdminProvider`
and dashboard component providers through `ModuleManager.FindModules`. Component
definitions must be available at construction time, like HTTP route definitions.
Their handlers and widget callbacks can use initialized dependencies at request
time, after the Setup barrier.

Expose `New(Config) (Module, error)`. `Module` embeds `core.Module`,
`core.SetupModule`, and the existing `http.HTTPRouteProvider`. Setup constructs
and validates an immutable dashboard router, component registry, and templates.
Run waits for cancellation. `GetEndpointKeys` returns a copied configuration
slice. `RegisterRoutes` mounts the prepared router on the configured base path;
it does not rediscover components or call their registration hooks. The same
prepared handler can be mounted on multiple HTTP listeners concurrently. No new
HTTP server, port resolver, lifecycle protocol, or global default mux is added.

Setup requires one selected Admin provider. With an explicit Admin module key,
resolve that key and check its interface; otherwise require exactly one matching
provider. Document that the application must register the HTTP host module:
its private implementation has no exported host-discovery interface, so Dashboard
does not attempt a runtime host-count check or change HTTP's public API for one.
Calling RegisterRoutes before successful Setup
must fail clearly and never expose an unprotected fallback handler.

## Configuration

Configuration uses Go struct values only, following the other modules. Proposed
fields and behavior:

- `BasePath`: defaults to `/admin`; accept a canonical absolute path, reject `/`,
  query/fragment, wildcard/parameter segments, traversal, and ambiguous encodings.
  A trailing slash may be normalized. Redirect the base root consistently.
- `EndpointKeys`: logical keys passed unchanged to HTTP's listener resolution.
- `ApplicationName`: defaults to `Ezenki Lattice`.
- `Branding`: optional `fs.FS` with logo and favicon file paths, served locally
  under the shared branding namespace. Supply embedded SVG defaults; reject
  invalid filesystem paths and missing files. No external image URL is required.
- `DefaultLandingPage`: empty means overview; otherwise a validated
  dashboard-relative local URL (such as `components/admins/`). Validate that its
  path matches a registered GET route at startup. Apply only to base-root and
  successful-login redirects; keep `/overview` explicitly accessible. Ordinary
  authorization still applies to the configured destination.
- `AdminModuleKey`: optional selection when several providers are registered.
- Cookie name prefix and `InsecureCookies`: host-only, Secure cookies by default;
  an explicit development-only opt-out permits local HTTP. Cookie paths are the
  dashboard base path, with unique names per dashboard/base-path deployment.
- `CSRFKey`: caller-supplied 32-byte secret for established CSRF middleware,
  separate from Admin's JWT secret. It protects CSRF cookies, not authentication
  sessions. Document persistence and multi-instance consistency.
- `AuthenticationActions`: optional action-key-to-UI adapters for Admin's existing
  authentication pipeline, described below.

Copy mutable slices, maps, and secret bytes. Filesystems and callback/provider
objects remain caller-owned trusted dependencies and must be safe for concurrent
reads after startup. Validate configuration in New and discovered dependencies,
component definitions, routes, resources, and landing destination in Setup.

## Component contract and registration

Publish a small required interface and optional resource/widget interfaces. The
plan will settle exact Go signatures around this shape:

```go
type ComponentProvider interface {
    GetDashboardComponents() []Component
}

type Component interface {
    ID() string
    Navigation() []NavigationEntry
    RegisterRoutes(router chi.Router, dashboard *ComponentContext) error
}
```

A module returns several components from one provider. Dashboard adds its own
built-in administration component through the same registry and registration
path. Component IDs are globally unique within one dashboard; restrict them to
safe lowercase ASCII URL segments, reserve built-in IDs, and reject nil/typed-nil
components and duplicates with the provider's module key in the error.

Every component gets `<base>/components/<id>/` and
`<base>/assets/components/<id>/`. Shared files use `<base>/assets/dashboard/`;
branding gets its own reserved prefix. Components register only relative routes
on their own Chi subrouter; they do not receive the host router or own listener
keys. Reject conflicting route registrations rather than allowing Chi's normal
silent replacement. This validation must cover method/path duplicates, reserved
asset routes, and registration failures. Registration happens once during Setup.

Navigation entries include a component-local stable ID, label, icon name, group,
group order, entry order, relative GET URL, and optional required permissions.
Required permission lists use all-of semantics. Allow multiple entries and nested
page URLs. Validate links against registered
GET routes. Sort deterministically by group order/name, entry order, provider
key, component ID, and entry ID. An icon is a name resolved through a controlled
embedded SVG set; no raw user HTML is treated as an icon. Offer a generic fallback
for unknown names.

Navigation permissions affect visibility. The handler remains authoritative:
`ComponentContext` provides `RequirePermissions` middleware, permission checks,
current administrator access, base/component/asset URL builders, rendering,
CSRF fields, and safe redirect helpers. Every component route automatically
receives authentication and CSRF middleware; component-specific authorization is
explicitly registered and documented. Trusted Go components could deliberately
write insecure handlers, as with the current HTTP extension interface, but
ordinary component registration cannot accidentally omit dashboard middleware.

## Templates, resources, and rendering

An optional resources interface supplies a template `fs.FS`, template patterns,
local `template.FuncMap`, asset `fs.FS`, and lists of stylesheet/script entry files.
Validate file paths using `fs.ValidPath`; disallow traversal, directory indexes,
and serving non-assets from template filesystems. Each component gets an isolated
template set with the shared optional helpers. Component template names and
function names cannot overwrite reserved `dashboard.*` definitions. Two
components may otherwise use the same local names.

Dashboard always renders the outer application shell itself. Component rendering
chooses a content template and data, with page metadata (title, breadcrumbs,
active navigation). `PageView` wraps component data together with current
administrator, CSRF token, URL helpers, and application metadata. Render into a
buffer before committing headers so template errors can produce a clean error
response. Go `html/template` escapes ordinary content; do not convert strings
from requests or database rows into trusted HTML/JS/CSS.

Normal requests render a complete HTML document. `HX-Request: true` renders the
replaceable workspace fragment containing the header and main content, plus the
title and navigation state needed to keep the persistent sidebar current. Use a
stable workspace target and an out-of-band sidebar update or equivalent tested
mechanism. Honor `HX-History-Restore-Request` by returning the complete page on a
history cache miss, even when HTMX headers are present. Set
`Vary: HX-Request, HX-History-Restore-Request` and `Cache-Control: no-store` for
authenticated and login/challenge responses. Disable HTMX's local history
snapshot cache so account pages and CSRF values are not persisted in localStorage.

Use real GET links and standard form actions, enhanced by HTMX. Navigation and
search/pagination update the browser URL; state is represented in path/query
parameters. POST success uses Post/Redirect/Get for ordinary requests and an
HTMX-supported location redirect to the canonical GET URL for HTMX requests.
Keep destinations inside the dashboard and never trust arbitrary `next` URLs or
`HX-Current-URL`. A small external JS file handles CSRF headers, HTMX error
fragment swapping, focus, document title/navigation updates, and session-expiry
redirects as needed. Avoid inline executable JavaScript and inline JSON data;
normal HTML data attributes and form fields may hold nonsecret scalar metadata.

Provide optional named templates and typed view helpers for page headers,
tables/pagination, forms/field validation, buttons, accessible dialogs, dropdowns,
notifications, status indicators, and error pages. Components may render any
other content template. Alpine handles local sidebar, dropdown, and dialog state;
registered code lives in separate files. Verify Escape dismissal, labels,
keyboard focus and return, and small-screen behavior. No production links point
to unimplemented mockup sections.

## Frontend build and external components

Use Go `html/template`, Tailwind CSS, HTMX, and Alpine. Package-lock and pin the
frontend build dependencies, and keep reproducible build scripts plus third-party
license notices. Build Tailwind from dashboard templates and separate JS source;
copy/bundle HTMX and Alpine locally into the committed output directory. Keep
custom JavaScript, JSON data files if any, images, and CSS in separate source
files. Use `go:embed` for templates and compiled assets. No go build/test/run path
invokes npm, npx, downloads, or generation; Go consumers use checked-in outputs.
Node is needed only by dashboard/component maintainers regenerating those assets.

Tailwind cannot discover classes from components registered at Go runtime. State
this explicitly. The shared CSS guarantees the documented dashboard helper
classes and fixed shared utilities only. External modules compile additional
classes ahead of time, embed their resulting CSS, and declare its entry file.
Document source scanning, literal class names/safelists, a prefix for utilities,
and disabling additional global preflight so component styles coexist with the
shell. Scope custom selectors to a component root. Offer a concrete external
component build example that uses classes absent from Dashboard's source.

Load all registered component stylesheet and script entry files once in a full
authenticated document, in deterministic component/entry order. This keeps
cross-component HTMX navigation working without dynamic head injection. Scripts
must be idempotent and use event delegation, Alpine registration, or documented
HTMX lifecycle events for newly swapped content. Components may also link local
images and lazy assets via their namespaced URLs. Authentication pages load only
shared login resources and the explicitly configured action adapter's assets.

## Authentication and CSRF

Use `AdminProvider.Login`, `ContinueAuthentication`, and `ValidateToken`; never
implement JWT signing, password checks, administrator storage, refresh tokens, or
an authentication session store. On successful authentication, validate the
returned token through Admin and set it in an HttpOnly, host-only cookie with
SameSite=Lax, Secure by default, dashboard Path, and expiry/MaxAge no later than
the token's existing expiration. Do not put access tokens in HTML, URLs,
JavaScript, localStorage, or response bodies. Logout is a CSRF-protected POST that
clears cookies using the exact original scope. Admin's existing stateless JWT
semantics remain: logout removes the browser credential, and there is no new
revocation list or refresh mechanism.

Authentication middleware validates the cookie and loads the current Admin by
the claims subject for each request. Reject missing/deleted/inactive accounts,
and obtain permissions from current Admin state rather than JWT payloads. Store
the safe `admin.Admin` value and claims in a private typed request-context key;
export accessors. Missing, expired, or invalid credentials clear the auth cookie
and redirect normal requests to login with a validated local return URL. HTMX
responses carry `HX-Redirect` to login, so the login document never swaps into a
component panel. Distinguish backend failures from bad credentials and return a
safe 500/503 rather than hiding outages as logouts. Permission failures are 403.

Use established CSRF middleware with masked form tokens and cookie protection.
Cover login, challenge continuation, logout, and all component unsafe methods;
GET/HEAD must not mutate state. Ordinary forms include hidden tokens and HTMX
submits the same token/header. SameSite alone is insufficient. Include secure
origin/provenance checks using the middleware's supported facilities, document
TLS-terminating proxy expectations without trusting arbitrary forwarded headers,
and test missing/incorrect tokens and cross-origin requests. CSRF failures return
usable 403 error pages/fragments. Rotate relevant CSRF state on successful login
and logout, and send the fresh form token with the next rendered document.

Admin may return an `AuthenticationAction` instead of an access token. An
optional configured action UI adapter keyed by `Action.Key` renders its challenge
template and converts submitted fields to the input expected by Admin. Dashboard
owns a narrow CSRF-protected continuation endpoint and passes the opaque token
to `ContinueAuthentication`. Keep continuation tokens in hidden POST fields
only (never URLs or browser storage); they are existing single-use Admin tokens,
not access tokens or a new session system. Do not trust a posted action key as
authorization; Admin still selects and verifies the stored pipeline step. UI
adapters only parse input and render safe views. Unknown actions fail closed with
a clear restart-login message, not an access cookie. Action `Path` is not followed
as an arbitrary redirect. Challenge responses are no-store; GET/reload returns
the login page to restart an interrupted challenge. Include a documented adapter
example and end-to-end test covering continuation and final cookie issuance.

## Admin database search addition

Add exported `AdminSearchProvider` with `SearchAdmins(ctx, query, page)` returning
an administrator result slice, filtered total, and error. Make the built-in Admin
`Module` expose it while leaving `AdminProvider` and `ListAdmins` unchanged.
Trim the query and search literal case-insensitive substrings of name/email.
Escape SQL LIKE wildcard characters, use bound parameters, preserve stable
`created_at, id` ordering, and reuse pagination validation. Limit overly long
queries with `ErrInvalidInput`. Counts use the same filters as the result query;
normal database concurrency may change totals between requests. No new account
model or tables are needed.

The dashboard built-in component requires this optional interface from the
selected provider and reports a clear Setup error when missing. This is a new
dashboard integration requirement, not a breaking change to other Admin users.
Search must not use direct dashboard GORM queries or scan every account.

## Built-in administration component

Register one built-in `admins` component with several navigation entries/pages:
administrators, roles, and permissions. Use the same public route, rendering,
resource, navigation, and optional-widget APIs offered to external modules.

Account pages support search by name/email, paginated listing, details/edit,
create, delete confirmation, activation/deactivation, role assignment/removal,
and effective permission inspection. Display only actual Admin fields and real
role assignments. Use the search API for filtered totals and pagination. Role
and permission collections use the existing paginated APIs without silently
truncating at the default limit. Privileged password reset calls ResetPassword;
the profile password form uses ChangePassword with the current password.
Never redisplay submitted passwords.

Role pages support list/create/edit/delete and permission assignment/removal.
Permission pages list definitions and descriptions read-only; permission
definitions continue to come from existing AdminPermissionProvider modules.
Protected-role and last-active-Super-Admin errors come from Admin and receive
clear UI messages. Mutations remain individual existing Admin operations; do not
invent misleading atomic multi-operation guarantees. Prefer explicit assignment
actions over partially successful account-plus-roles composite saves.

Enforce existing keys on the server and hide corresponding unavailable actions:

| Operation | Existing permission(s) |
| --- | --- |
| List, search, read accounts | `admin.admins.read` |
| Create, edit, activate, delete, reset another account's password | `admin.admins.write` |
| Read roles and account-role assignments | `admin.roles.read` plus `admin.admins.read` for another account |
| Create, update, delete roles | `admin.roles.write` |
| Assign/remove an account role | `admin.admins.write` and `admin.roles.write` |
| List definitions or inspect effective permissions | `admin.permissions.read` plus the relevant account/role read permission |
| Assign/remove a role permission | `admin.permissions.assign` and `admin.roles.read` |
| Change own password and view own profile | authenticated identity; target fixed to current administrator |

Check permissions on every endpoint, including forged POSTs and direct links.
Do not require role/permission read permissions just to render the basic accounts
list: omit enrichment the viewer cannot read. Do not introduce dashboard-specific
permissions or a new role system. An active authenticated account with no
management grants can still see its profile and the overview.

## Overview and widgets

Expose a stable overview GET route. Optional component widget providers return
local widget IDs, labels, order, required permissions, and render callbacks using
the owning component's templates and context. Reject duplicate local IDs; global
identity is component ID plus widget ID. Call widgets only for authorized viewers
and propagate request context. Render in deterministic order within the shared
overview grid. One widget failure displays a safe widget error without leaking
backend details or breaking other widgets; authorization/backend failures must
not expose protected content. With no visible widgets, show available authorized
component navigation links. With no visible links either, show an honest empty
state and the profile link. No fabricated metrics or production activity feed.

## Documentation and verification

Add dashboard README covering construction, config defaults/errors, listener
keys, lifecycle/discovery, component interfaces, route registration,
authorization, rendering/HTMX history, widgets, shared helper templates, asset
namespaces, Tailwind external compilation, regeneration, and Go-only consumers.
Add a compiling external example module that returns at least two components,
with its own embedded templates, precompiled CSS/JS, and one optional widget.
Update the root README and Admin search documentation.

Behavior tests cover configuration validation/snapshotting, Setup-order
independence, provider selection and missing search, deterministic component
discovery, duplicate IDs/routes, isolated templates/assets, multi-listener reuse,
full vs fragment rendering/history restores, XSS escaping, navigation/landing
URLs, widgets/fallback/errors, CSRF and auth expiry/error behavior, action
continuation, and authorization for every built-in mutation. Exercise real Admin
with SQLite and existing migrations for administrator/role/password flows and
protected-Super-Admin failures. Test search pagination/counts and literal wildcard
and SQL-like input in Admin itself. Test more than 50 related rows so role and
permission views cannot accidentally truncate.

Verify frontend rebuild reproducibility and local dependency URLs. Use a browser
smoke test for desktop/mobile layout against the mockup, HTMX navigation/back and
forward/refresh, search/pagination, dialogs/dropdowns, validation, and logout or
expiry during an HTMX request. Confirm `go build` of a consuming example succeeds
with Node/npm absent from PATH and embedded assets present.

Run focused tests during implementation, then full uncached tests, race tests,
vet, formatting and tidy checks for Dashboard and changed Admin, plus regression
tests for Core, HTTP, Data, and Event. Use `/usr/local/go/bin/go` or explicitly add
that directory to PATH: the installed Go 1.27.5 exists but is not on the initial
shell PATH. npm and Node are installed for maintainers' frontend builds.

## Execution and decisions left to the builder

After approval, write a durable task-by-task implementation plan before asking
the user to switch from Sol to Luna. Implementation must continue through every
approved task and verification check, or stop only for a genuine blocker. Keep
progress in the repository, and compare the final result against the entire plan
before claiming completion. Preserve the unrelated modified `codex-exec.sh` and
the user's untracked mockup. If implementation uses a worktree, report its path,
whether it has been merged, and offer the merge option.

The builder chooses internal file decomposition, exact interface/view type names,
compatible pinned frontend/CSRF dependency versions, test fixtures, and browser
automation tooling. These choices must preserve the contracts above. Core and
HTTP require no implementation changes. Any change to scope or to Admin's
existing authentication/storage semantics requires revisiting the design.

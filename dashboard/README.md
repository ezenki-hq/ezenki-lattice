# Lattice Admin Dashboard

The Dashboard is a separate Go module that composes Core, HTTP and Admin. It renders HTML with `html/template`, serves embedded CSS/JavaScript locally, and uses Chi, HTMX and Alpine.js. Importing it does not require Node.js, npm, an asset build step, or migrations.

## Configuration

Construct `dashboard.New(dashboard.Config{...})` and register its returned module with Core. `CSRFKey` must be exactly 32 stable random bytes and must be shared by all replicas that accept the same cookies. Keep it in a secret manager or environment configuration. Rotating it invalidates existing CSRF cookies. JWT signature/expiry and current account status continue to be checked by Admin. A blank application name, invalid base path/listener key/cookie prefix, wrong CSRF key length, unavailable branding file, or unsafe/default landing route fails configuration or Setup with an error.

| Field | Default | Notes |
| --- | --- | --- |
| `BasePath` | `/admin` | Absolute path without a trailing slash. Encoded paths, wildcards, traversal and query/fragment syntax are rejected. |
| `EndpointKeys` | empty | HTTP listener keys. Empty preserves HTTP's mapped-mode provider skip behavior. |
| `ApplicationName` | `Ezenki Lattice` | Escaped document and navigation branding. |
| `Branding` | embedded logo/favicon | Optional `fs.FS` and the exact `Logo` and `Favicon` files to expose under `/assets/branding/`. Other files in the FS are not served. |
| `DefaultLandingPage` | `overview` | Dashboard-relative path/query; must match a registered authenticated GET route and cannot target auth/assets. |
| `AdminModuleKey` | inferred | Selects the Admin module when there is more than one provider. |
| `CookieNamePrefix` | derived from `BasePath` | Set a valid non-reserved cookie prefix when needed. |
| `InsecureCookies` | `false` | Set only for explicitly local plain-HTTP development. Production cookies are Secure, HttpOnly, host-only, SameSite=Lax, scoped to `BasePath`, and expire with the JWT. |
| `CSRFKey` | required | Stable 32-byte secret, shared across instances. |
| `AuthenticationActions` | empty | UI adapters for authentication actions already supplied by Admin pipeline modules. |

Example registration:

```go
key := []byte(os.Getenv("LATTICE_CSRF_KEY")) // exactly 32 bytes
ui, err := dashboard.New(dashboard.Config{
    BasePath: "/ops/lattice",
    EndpointKeys: []string{"admin-ui"},
    ApplicationName: "Operations",
    CSRFKey: key,
})
if err != nil { return err }
modules["dashboard"] = ui
```

`nil` or empty `EndpointKeys` intentionally follows HTTP mapped-mode skip behavior; otherwise every key must be nonblank and unique and map to a listener in `http.Config.Endpoints`. HTTP maps listener keys to addresses. Use loopback binding for local development; configure TLS or a trusted reverse proxy in production. Forwarded headers must be set only by that proxy. The dashboard does not infer a public scheme from arbitrary forwarded headers. `InsecureCookies` exists for local HTTP only. Admin schema migration belongs to the Initialize stage; use the deployment patterns in [architectures](../docs/architectures.md). JWT logout clears the browser cookie; JWTs are otherwise valid until expiry because the existing Admin API has no token revocation store.

## Components

During Core Setup, Dashboard discovers every registered module implementing `dashboard.ComponentProvider`. One module can return multiple components. IDs are stable lowercase route namespaces. A component provides any number of navigation entries and may implement `ResourceProvider` and `WidgetProvider`:

```go
type Reports struct{}
func (Reports) ID() string { return "reports" }
func (Reports) Navigation() []dashboard.NavigationEntry {
    return []dashboard.NavigationEntry{{
        ID: "index", Label: "Reports", Icon: "chart", Group: "Operations",
        GroupOrder: 20, Order: 10, Path: "", RequiredPermissions: []string{"reports.read"},
    }}
}
func (Reports) RegisterRoutes(r chi.Router, c *dashboard.ComponentContext) error {
    r.Use(c.RequirePermissions("reports.read"))
    r.Get("/", func(w http.ResponseWriter, r *http.Request) {
        if err := c.Render(w, r, dashboard.Page{Template:"reports/index.gohtml", Title:"Reports", NavigationID:"index"}); err != nil {
            c.Error(w, r, http.StatusInternalServerError, "Unable to render reports")
        }
    })
    return nil
}
```

Register the containing module normally with Core and expose the component list:

```go
func (*module) GetDashboardComponents() []dashboard.Component {
    return []dashboard.Component{Reports{}, Exports{}}
}
```

The full working example is in [`examples/components`](examples/components/module.go), with a runnable SQLite application in [`examples/server`](examples/server/main.go). `ComponentProvider` and `Component` are the discovery/route contracts; `ResourceProvider` and `WidgetProvider` are optional. One provider may return multiple components, and route registration runs once at Setup in deterministic module-key order. Dashboard selects a unique Admin provider (or the configured `AdminModuleKey`) and requires its additive `admin.AdminSearchProvider` capability for account search; it does not expand or replace `AdminProvider`. `SearchAdmins` performs database-backed literal substring search and returns page rows plus the filtered total; see the [Admin search documentation](../admin/README.md#provider-usage). Components can declare Admin permission definitions through `admin.AdminPermissionProvider`; permission keys must use the registering module key as their namespace. Navigation visibility is only a convenience. Every protected route and mutation must enforce permissions on the server. Permission checks fail closed. Super Admin behavior is supplied by Admin.

Routes are registered on a conflict-checked Chi router beneath `/components/<id>/`. A route declaration must match every navigation `Path` as a GET route. `ComponentContext.URL("nested/detail")` resolves within that component; `DashboardURL("overview")` targets the dashboard; `AssetURL("images/chart.svg")` returns a URL only for a regular file in that component's asset filesystem. Do not construct links from untrusted request headers. Direct links, reloads and bookmarks are regular GET routes. Normal requests receive a full document; HTMX receives workspace fragments that replace `#dashboard-workspace` with `outerHTML`, including an out-of-band navigation, breadcrumb and title update. History snapshots are disabled and a cache miss performs a full browser load so expired authentication follows the normal login redirect.

The Dashboard owns the sidebar, header, content shell, authentication, CSRF and error boundaries. Components may use the shared templates and typed helpers, or render their own content freely. Available helpers are `dashboard.header`, `dashboard.table`, `dashboard.pagination`, `dashboard.form`, `dashboard.field`, `dashboard.button`, `dashboard.dialog`, `dashboard.dropdown`, `dashboard.notification`, `dashboard.status`, and `dashboard.error`. Their view types are in `views.go`. Strings are escaped and actions must be same-dashboard paths. `ComponentContext.URL` creates a URL beneath the current component, `DashboardURL` creates a dashboard-relative URL, and `AssetURL` resolves a declared asset. `Render` buffers component output before writing a full page or fragment; `Redirect` validates local destinations; `Error` renders safe full or fragment errors. HTMX links and forms that target `#dashboard-workspace` should use `hx-swap="outerHTML"`, because `Render` and `Error` return a complete workspace element and must preserve its ID.

### Templates, assets and widgets

A component implementing `dashboard.ResourceProvider` returns `dashboard.Resources`: its own `fs.FS`, `TemplatePatterns`, template functions, asset FS, and stylesheet/script paths. Templates are parsed into a component-specific template set, so identically named templates and functions in separate components do not overwrite each other. `dashboard.*` names are reserved. Asset URLs are `/assets/components/<id>/<path>` and component route URLs are `/components/<id>/...`; shared frontend files live at `/assets/dashboard/`, branding under `/assets/branding/`. Component assets are authenticated. Filesystems are caller-owned and must be safe for concurrent reads after Setup. Embed templates and generated output in the component module with `go:embed`.

A widget provider returns IDs unique within its component, order, optional required permissions and a request-context loader returning an owner-template name and data. Global widget identity is the component ID plus the local widget ID. The dashboard executes the widget against its owning component template set. The overview loads each registered component's declared style and script entries so widget behavior is present on direct visits too. Unauthorized widgets are neither loaded nor shown. When no visible widgets exist, the overview presents authorized component navigation links; if none are visible it presents an empty state.

### Tailwind build contract for component authors

Tailwind scans source files at build time; it cannot see classes assembled dynamically at runtime. Keep complete class tokens as literals in scanned templates/JS and list every source directory with `@source`. For classes assembled from runtime data, provide literal tokens in the source or a safelist. Build an independent stylesheet for the component, prefix its Tailwind utilities, omit preflight so it cannot reset the shared shell, and scope custom selectors to a component root. Serve that CSS from the component resource FS. Dashboard cannot discover source from arbitrary Go modules at runtime, so the component author owns this compilation step and commits/embeds the generated CSS. See `examples/components/frontend/example.css` and its build script.

The example uses `ex:`-prefixed utility classes and only scans its own reports/tools template and asset directories. Its scripts are separate files and register Alpine behavior by name. Dashboard's bundled HTMX/Alpine runtime is shared; components should not bundle another copy.

## Authentication, requests and CSRF

Dashboard calls the configured existing Admin provider for authentication, token validation, current active administrator lookup, account management, roles and permissions. It does not add session storage or administrator fields. Administrator and token claims can be read with `dashboard.Administrator(r.Context())` and `dashboard.Claims(r.Context())` after authentication middleware. Unsafe HTTP methods, including login, logout and action continuation, require CSRF. Rendered forms include the field and HTMX requests receive the token header through the shared runtime. Keep the CSRF key stable across restarts and replicas.

Expired, invalid and deactivated credentials are rejected. HTMX receives a login transition header so an expired request navigates to the login view rather than swapping a login document into workspace content. Admin/provider outages remain service errors; they do not clear authentication cookies. A reverse proxy must preserve the request's secure transport semantics and must not let untrusted clients spoof forwarded headers. Authentication action adapters are keyed by the action key and keep parsing and display mapping explicit:

```go
import (
    "context"
    "encoding/json"
    "net/http"
    "testing/fstest"

    "github.com/ezenki-hq/ezenki-lattice/dashboard"
)

action := dashboard.AuthenticationActionUI{
    Resources: dashboard.Resources{
        Templates: fstest.MapFS{"challenge.gohtml": &fstest.MapFile{Data: []byte(`{{define "challenge"}}Enter code{{end}}`)}},
        TemplatePatterns: []string{"*.gohtml"},
    },
    Template: "challenge",
    Data: func(_ context.Context, raw json.RawMessage) (any, error) {
        var view struct { Prompt string `json:"prompt"` }
        err := json.Unmarshal(raw, &view)
        return view, err
    },
    Parse: func(r *http.Request) (any, error) {
        if err := r.ParseForm(); err != nil { return nil, err }
        return map[string]string{"code": r.PostForm.Get("code")}, nil
    },
}
cfg.AuthenticationActions = map[string]dashboard.AuthenticationActionUI{"verify.code": action}
```

The configured Admin pipeline step still validates and consumes the challenge through Admin's continuation operation. Dashboard only provides the display adapter and CSRF-protected form.

## Example server

From the repository root, set the required local values and run the Go sample:

```sh
export LATTICE_ADMIN_EMAIL=admin@example.test
export LATTICE_ADMIN_PASSWORD='change this local password'
export LATTICE_JWT_SECRET='at least thirty two bytes of random secret material'
export LATTICE_CSRF_KEY='12345678901234567890123456789012'
cd dashboard
go run ./examples/server
```

The example uses SQLite, listens on `127.0.0.1:8080`, provides `/healthz`, and mounts the dashboard at `/ops/lattice`. `-listen` changes the address. `-mode` accepts `standard`, `initialize-only`, or `run-only`; run-only skips schema migration and administrator provisioning. `-dev-http` explicitly enables non-Secure cookies for local HTTP. `LATTICE_ACCESS_TOKEN_LIFETIME` can override the default 30-minute token lifetime for test deployments. Initialization modes require paired `LATTICE_ADMIN_EMAIL` and `LATTICE_ADMIN_PASSWORD`; run-only can omit them. No sample production credentials are included. A Go-only consumer can build the example with `go build ./examples/server`; the embedded templates and component assets need no Node installation.

## Maintainer frontend build

Node is needed only to maintain and rebuild assets. From `dashboard/`:

```sh
npm ci
npm run build
npm run build:example
```

`npm run build` compiles Tailwind from explicit dashboard template/JS sources, bundles local HTMX, Alpine and focus plugin into `static/dist/runtime.js`, and copies local branding. `build:example` compiles the example's separately prefixed CSS using its explicit source list. Both generated outputs are embedded by Go. Commit generated assets with source changes. Ordinary `go test`, `go build` and application runs do not execute Node or generate assets. Direct dependency versions and license identifiers are in [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md); inspect transitive package notices from the pinned `package-lock.json` before redistributing rebuilt bundles.

## Verification

```sh
cd dashboard
go test ./...
go test -race ./...
go vet ./...
go test ./examples/...
go build -o /tmp/lattice-dashboard-example ./examples/server
```

Maintainer browser verification starts the Go-built sample server, runs desktop/mobile flows in local Chromium, and saves screenshots under `browser/screenshots/`:

```sh
cd dashboard
npm ci
npm run test:browser
```

`@sparticuz/chromium` supplies a local Chromium binary and its Linux libraries for restricted development containers. The suite checks login, full and HTMX navigation, browser history, account/role operations, password/profile flows, dialog/dropdown/sidebar focus behavior, expiry/deactivation, external requests and browser errors. Run `./scripts/verify-go-only.sh` separately to build and run a temporary consumer with Node tools absent from PATH.

## Health check

Dashboard implements the structural Lattice health interface and reports whether Setup built an active request handler with an Admin provider. This is a local setup-readiness signal; it does not test logins or aggregate component checks.

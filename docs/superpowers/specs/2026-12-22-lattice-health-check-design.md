# Lattice health checks design

Status: approved by the user on 2026-12-22, including the optional individual GET endpoint, native module checks, and administrator permissions on dashboard routes. Sol performs design and planning; implementation starts only after the user approves the implementation plan and switches to Luna.

Builder review completed on 2026-12-22: no important unanswered questions identified. The subsequent user-requested HTTP amendment adds GET /health/{module}, configurable at startup; its routing, response, test, and documentation requirements are included below.

## Intent and scope

Add three independent projects: `health/` (package `health`), `health-http/` (package `healthhttp`), and `health-dashboard/` (package `healthdashboard`). Follow the repository's independent Go modules, Go 1.27.0 floor, sibling replacements, interface discovery, and optional Core lifecycle contracts. Add useful native checks to existing Data, Task, HTTP, Admin, and Dashboard implementations.

Checks are local to one Lattice registration map, static after Setup, and executed only on demand. There is no cross-service aggregation, polling, cache, schedule, history, new infrastructure, or automatic execution on dashboard page load. The core health project neither logs results nor exposes endpoints.

## Approaches and architectural decisions

Use a dedicated health provider and two optional integrations. The user's three-module separation rules out putting endpoints or dashboard code in the health provider. Existing modules implement the check method directly using structural typing; adapters would introduce additional registrations and report adapter identities rather than the original module keys.

The user approved preserving HTTP's existing dependency direction on 2026-12-22. HTTP already returns route-provider keys from Setup; adding the reverse edge would create a cycle. Therefore Health HTTP imports HTTP through go.mod, implements HTTPRouteProvider, and returns only the selected Health dependency from Setup. HTTP discovers it and returns the route provider's key. HTTP presence is not a prerequisite for standalone route-provider setup, consistent with existing providers.

Health imports Core, but Core is a library/runner, not a registered module: Health returns no fictitious Core key. Health Dashboard returns selected Health and Dashboard keys. Dashboard currently depends only on Admin, so this creates no reverse edge. Both integrations remain independent: neither imports, discovers, or depends on the other.

Alternatives involving changes to Core's graph or HTTP's provider lifecycle would expand scope and violate existing architecture. No existing module needs a Go dependency on Health to satisfy its interface.

## Health public contract

```go
type HealthCheckable interface {
    HealthCheck(ctx context.Context) error
}

type HealthCheckResult struct {
    Error error
    Duration time.Duration
}

type HealthCheckProvider interface {
    CheckAll(ctx context.Context) map[string]HealthCheckResult
    Check(ctx context.Context, name string) (HealthCheckResult, error)
    List() []string
}

type Module interface {
    core.SetupModule
    HealthCheckProvider
}

type Config struct { Timeout time.Duration }

func New(Config) (Module, error)
var ErrUnknownModule error // sentinel suitable for errors.Is
```

Zero Timeout means no added deadline; negative Timeout is a configuration error. Methods are intended for use after successful Lattice Setup, just as other discovered providers are. No Health Run or Initialize callback is needed.

Setup calls `manager.FindModules[HealthCheckable]()` and stores an immutable registry keyed by the actual registration names. It does not execute checks or depend on the discovered modules, so modules may depend on Health without a graph cycle. Setup must not assume any other Setup has run. Keep the registry instance-owned; safely publish it and return fresh results and sorted name slices. Setup registration is static; do not add runtime registration APIs.

Check reports unknown names through the second error, wrapping ErrUnknownModule. For a registered module it returns the check's error inside HealthCheckResult and a nil lookup error. CheckAll returns one result for every registered name, concurrently executing all checks. A nonempty result map is healthy only if every Error is nil; an empty map is healthy. Preserve provider errors for errors.Is. Duration measures elapsed execution as observed by the caller, including waiting until cancellation/timeout, using Go's monotonic time.

Each invocation receives the supplied context, or its own context.WithTimeout child when Timeout is positive. Each check's timeout starts independently when that check begins. An earlier caller deadline wins. Already-canceled requests do not call providers. Cancellation/deadline completion produces an unhealthy result using the context error, including if a provider returns nil after the deadline. CheckAll still includes results for all registered names after cancellation.

Enforce prompt return on cancellation or timeout even when a provider ignores context: invoke the provider with a buffered single-result channel and select against context completion. The returning worker must not write into the caller's result map. Providers must honor cancellation and support simultaneous calls; Go cannot terminate a provider that ignores cancellation, and its goroutine can outlive the request. Document this limitation explicitly. There is no concurrency limiter, deduplication, or retained result state. No added panic policy is required.

## HTTP integration

`healthhttp.New(Config) (Module, error)` returns a module embedding core.SetupModule and latticehttp.HTTPRouteProvider. Config contains `HealthModuleKey string`, `EndpointKeys []string`, `EnableModuleEndpoint bool`, and `Logger *slog.Logger`. EnableModuleEndpoint defaults to false and is snapshotted by New; there is no runtime toggle.

Setup selects the configured HealthCheckProvider key or requires exactly one discovered provider; missing, wrong-type, or ambiguous selection fails with a clear error. Save the provider for request-time use. EndpointKeys use the existing HTTP mechanism, are copied on construction/read, and reject blank or duplicate keys consistently with Dashboard. Nil/empty EndpointKeys preserves existing HTTP semantics: included on the default listener, not selected in explicit endpoint mapping mode unless configured.

Register standard Chi GET handlers through RegisterRoutes:

- `GET /health` is always registered. It calls CheckAll with the request context, logs every result and duration, then returns plain text `healthy` with 200 or `unhealthy` with 503. Empty results return 200.
- `GET /health/{module}` is registered only when EnableModuleEndpoint is true. It calls Check with the request context for that exact registered name and logs that check's result and duration. A successful check returns 200 with `healthy`; an unsuccessful check, including timeout or cancellation, returns 503 with `unhealthy`. An unknown name returns 404 with a generic `not found` response and does not execute any check. An unexpected provider lookup error returns 500 with a generic `unhealthy` body. When disabled, the route is absent and returns the router's normal 404, without invoking Health. Resolve the module name according to Chi's path-parameter encoding conventions; preserve the exact registered key and avoid double decoding. Document how callers URL-escape names into a path segment and verify unusual names in routing tests.

Use exact healthy/unhealthy bodies without individual result details or internal errors, content type text/plain, and Cache-Control: no-store on responses produced by these handlers. Register no POST health endpoints. Both GET routes use the same EndpointKeys/listener selection. Success logs at debug and failure at error, with module name, duration, and failure error as structured fields. Use an injected slog logger or slog.Default. Current repository logging uses standard-library log.Printf and has no level-aware logger contract; slog supplies the required levels without a new dependency or framework.

No authentication requirement is added to either HTTP health endpoint. Existing listener middleware and endpoint-key selection govern exposure. These two HTTP endpoints are separate from dashboard component routes: dashboard execution forms remain authorized, CSRF-protected POST actions.

## Dashboard integration

`healthdashboard.New(Config) (Module, error)` implements core.SetupModule, dashboard.ComponentProvider, and admin.AdminPermissionProvider. Config contains `HealthModuleKey string` and `PermissionNamespace string` (default `health-dashboard`). Validate the namespace like Data Dashboard and require its registered module key to equal that namespace, because Admin requires permission definitions to use the provider's registration key.

Select Health using the same configured-key/exactly-one rule as the HTTP integration. Require exactly one dashboard.Module and return its actual registered key along with Health's. No additional direct runtime Admin dependency is needed: Dashboard owns the authenticated administrator context and permission enforcement. All resource and component identities are available immediately after New; route closures access the selected Health provider only at request time, so any Setup order is supported.

Provide one component with stable ID `health`, navigation label `Health checks`, and permission definitions `<namespace>.read` and `<namespace>.run`. Navigation and GET require read. Every execution POST requires both read and run. Explicitly reject unauthorized requests before any provider call. Reuse Dashboard's authentication, authorization, CSRF, template isolation, shell, component-scoped URLs, and locally embedded HTMX/Alpine assets.

Routes beneath the component:

- `GET /`: list names with `Not checked` and no results, without executing anything.
- `POST /check-all`: execute every check and render all results.
- `POST /check`: accept the exact registered module name as a form field, execute only that check, and render the list with only that module's result. Unknown names return 404 without executing another check. Using a form field supports names containing slashes, spaces, or URL metacharacters without treating them as path fragments.

The workspace displays a module-name column, status (`Not checked`, `Healthy`, `Unhealthy`), duration, escaped error text, and a per-module `Run check` button. A `Run all checks` button sits above the list. Read-only users see the list but no execution controls. Empty registries show `No health-checkable modules registered`; an explicitly requested empty aggregate is healthy. Individual execution leaves other rows `Not checked`; results are request-local and disappear on navigation/reload. A request that executes all checks can display an aggregate status; an individual request must not imply an aggregate healthy status for unchecked rows.

Use normal POST forms with CSRF fields and HTMX enhancement targeting the dashboard workspace; retain usable full-page responses without HTMX. No hx-trigger load, interval, automatic Alpine action, or dashboard overview widget executes checks. Show pending state/disable submitted controls using existing HTMX conventions. Use existing dashboard Tailwind-built styles (panel, table, button, status, status-inactive, notification) without adding another frontend bundle unless implementation demonstrates it is necessary. Alpine is already present and need not be added where plain forms/HTMX suffice.

Expected layout inside the existing shell:

```text
Health checks                       [Run all checks]
Module       Status          Duration     Error       Action
database     Not checked     —            —           Run check
tasks        Unhealthy       2.4 ms       ...         Run check
```

## Native checks for existing modules

Add `HealthCheck(context.Context) error` methods to concrete module implementations, without widening existing exported Module interfaces or changing constructor signatures. This preserves external implementations/mocks while allowing discovery of constructor-returned dynamic values. No existing module imports Health. Use current synchronization, honor the check context, and perform no mutations or recursive health aggregation.

| Module | Probe and healthy condition | Unhealthy condition |
| --- | --- | --- |
| Data | Obtain its configured sql.DB from GORM and call PingContext | Cannot obtain/ping the configured pool, closed database, or canceled context |
| Task | Setup complete; publishing admissions ready in an active Run; perform a bounded read of its task model through its configured Data/GORM handle | Not ready, shutting down/stopped, missing task schema, failed query, or canceled context |
| HTTP | All configured listeners have bound and server operation is active | Before Run, binding/serving failure, shutdown has begun, stopped, or canceled context |
| Admin | Setup has supplied its database; bounded read verifies the protected Super Admin role established by initialization | Not set up, missing schema/protected role, failed query, or canceled context |
| Dashboard | Successful Setup has built a usable handler and selected its Admin provider | Before successful Setup or canceled context |

Task reads must not scan/count an entire queue or require any task records to exist; an empty initialized table is healthy. Both publisher-only and listening Task configurations are healthy under the same local readiness rules. Notification fallback to polling is supported behavior and is not itself unhealthy. Add a dedicated synchronized runtime readiness flag if needed; do not repurpose Task's existing `run` flag, which guards against restarting. Set readiness after publishers become ready, clear it when shutdown starts, and ensure cleanup on Run exit. Probe storage via the existing Data handle; do not add a separate pool, driver, task execution, publish, recovery, or schema migration.

HTTP readiness is a local lifecycle signal, not a loopback request or an external reachability guarantee. Publish it safely after all listeners bind, and clear it before shutdown or on any server failure. Modify the internal server coordination only as needed to mark the shutdown transition without waiting for graceful shutdown to finish. Preserve listener error handling and shutdown behavior. A zero-listener configuration has no active HTTP service and is unhealthy. Dashboard's check reports setup readiness only, not administrator login success or the health of all components. Admin's check does not create records, test passwords, or modify roles/permissions.

Do not add checks to Core, Event, Schedule, or Data Dashboard in this scope. Core is not a registered service. Event has no independent resource probe; executing an event as a check would have side effects. Schedule has no external resource, and invoking an action would cause side effects. Data Dashboard would only duplicate its already-checked dependencies or offer a nominal setup flag. Document these limits; do not invent queue, latency, freshness, or failure thresholds.

## Dependencies and deployment

Each new project gets its own go.mod, README, and tests. Depend only on required existing packages and the standard library; copy sibling replacement patterns because replacements are not transitive. The Health project's go.mod requires Core only. Health HTTP requires Core, Health, HTTP, Chi, and Huma as appropriate for its public route-provider methods. Health Dashboard requires Core, Health, Dashboard, Admin, Chi, and the transitive existing Lattice package replacements needed by Dashboard. Test-only SQLite dependencies follow current dashboard integration tests.

Each Lattice instance discovers only its own registrations. Register fresh module instances per application run/service. A single service may use both integrations; an API process may use only Health HTTP; an admin process may use Health Dashboard without Health HTTP; a worker may use Health programmatically. Initialization-only runs discover and register permissions but execute no checks, bind no listeners, and start no Task runtime. Runtime-only services use existing initialized schemas. No check traverses remote service registrations.

## Validation and documentation

Tests must cover interface filtering, exact registration keys, static discovery without invoking checks, individual and aggregate results, error identity, nonnegative durations, deterministic name lists and returned collection ownership, true parallel start using channel barriers, independent timeouts, earlier caller deadlines, context value propagation, already/mid-flight cancellation, uncooperative check return bounded by context, unknown names, empty registries, and simultaneous requests under the race detector. Release blocked fake checks during cleanup to avoid test goroutine leaks.

HTTP tests cover real Chi routing for both GET endpoints: aggregate and individual 200/503 and exact safe bodies, aggregate empty registry, individual unknown-name 404, generic unexpected lookup failure, and request cancellation. Verify the individual route is absent by default and when explicitly disabled, enabled only by startup configuration, and never executes a check when disabled. Verify an individual request runs only the named module, names follow path-segment encoding without double decoding, POST does not execute checks, handler responses are not cached, and neither endpoint exposes errors or individual details. Cover endpoint-key snapshots/selection for both routes, invalid/ambiguous dependency selection, and debug/error logs with names, durations, and errors. Composition tests prove the accepted dependency graph resolves without a cycle.

Dashboard tests exercise the real dashboard authentication/permission/CSRF boundary: unauthenticated access, missing read permission, read-only users, direct execution denial without run permission, valid/invalid CSRF on POST, explicit single/all actions, unknown module names, no checks on GET or navigation, full-page and HTMX rendering, escaped module/error content, unusual registered names, duration/status output, empty registry, and absence of polling triggers. Use the existing SQLite-backed Admin/Dashboard test patterns, not only isolated handler tests.

Native checks get successful/failing/canceled tests, lifecycle-state checks, concurrent check/lifecycle access, missing-schema and closed-database tests where applicable, and read-only behavior checks. Composition tests discover all five native implementations under their actual keys and demonstrate two independent Lattice registries do not leak checks. Standard, initialize-only, and run-only compositions retain valid dependency graphs; initialization performs no checks. Task publisher-only and listening modes both remain supported.

Each new README covers installation, configuration/defaults, dependencies and actual graph direction, interface implementation, error/duration semantics, concurrent provider obligations, timeout limitations, programmatic calls, endpoint behavior/configuration, dashboard permissions/actions, and runnable usage examples appropriate to that module. The Health HTTP README includes curl examples for GET /health and GET /health/{module}, EnableModuleEndpoint's disabled default and startup-only behavior, URL encoding of module names, 200/503/404 responses, safe response bodies, and endpoint-key selection. Update the five affected module READMEs, root README module list, and docs/architectures.md with native probe meanings and single/multi-service examples. Examples must retain the current `New` return signatures for existing modules.

Verify with `/usr/local/go/bin` prepended to PATH. Run gofmt, go test ./..., go test -race ./..., and go vet ./... per new/affected Go module. Include existing consumers of modified modules in regression validation, including examples. Run go mod tidy checks in new modules. If no frontend assets change, no Node build is required; visually verify the dashboard using the repository's available browser tooling when practical. Record exact checks and any real environment limitations in repository progress notes.

Before declaring completion compare implementation, tests, docs, and verification evidence against every original requirement, the native-check extension, this design, and the approved plan. Persist unfinished tasks and resume after interruptions. If implementation uses a worktree, report its merge status and give the user an option to merge; do not silently merge it.

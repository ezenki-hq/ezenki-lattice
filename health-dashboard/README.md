# Lattice Health Dashboard

This independent module adds a Health Checks component to the existing authenticated Admin Dashboard. It depends on Health and Dashboard (and their existing Admin/Core dependencies); it does not depend on Health HTTP.

## Installation

Add `github.com/ezenki-hq/ezenki-lattice/health-dashboard` to the application module alongside Core, Health, Dashboard, and Admin. For workspace development, add the same sibling `replace` entries used by the other independent Lattice modules.

## Configure and register

```go
checks, _ := health.New(health.Config{})
portal, err := dashboard.New(dashboard.Config{CSRFKey: stable32ByteKey, InsecureCookies: localDevelopment})
healthUI, err := healthdashboard.New(healthdashboard.Config{})
modules["health"] = checks
modules["dashboard"] = portal
modules["health-dashboard"] = healthUI
```

HealthModuleKey selects one Health provider when multiple instances are registered. Otherwise exactly one is required. PermissionNamespace defaults to `health-dashboard`; the Lattice module key must equal this namespace so Admin can register its permission definitions. Health Dashboard declares Health and Dashboard as dependencies. Dashboard uses its configured Admin provider and normal authentication and CSRF middleware.

## Permissions and actions

Grant `health-dashboard.read` to administrators who can open the Health checks page. Grant `health-dashboard.run` as well to allow execution; actions require both permissions. The page lists registered modules without running checks. Administrators explicitly choose **Run all checks** or a module's **Run check** action. Results show healthy/unhealthy status, duration, and an escaped error for failed checks. Other rows remain Not checked after an individual action. A reload clears request-local results. Empty registries are described without starting checks.

The component appears at `/admin/components/health/` when Dashboard uses its default base path.

Execution uses CSRF-protected POST forms, with HTMX enhancement and normal form fallback. Unauthorized direct requests are rejected before any provider executes. There is no automatic polling, page-load check, or Health HTTP dependency.

`ExampleNew` in [`examples_test.go`](examples_test.go) shows the component identity and permissions available for the selected namespace.

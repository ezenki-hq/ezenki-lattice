# Ezenki Lattice

Ezenki Lattice is a modular application framework for Go. The core runs modules together, coordinates shutdown, and lets modules discover one another through interfaces defined by the application or its modules.

This repository contains independent projects. Each project has its own `go.mod`, README, and tests. Run Go commands from the project directory.

See [supported deployment architectures](docs/architectures.md) for module lifecycle stages, strategy functions, dependency resolution, and single-service or multi-service deployment examples.

For a runnable composition of every module with PostgreSQL and Docker Compose, see the [all-modules example](examples/all-modules/README.md).

- [`core/`](core/README.md) contains the module interface, registry, and application runner. It requires Go 1.27 or newer and uses the standard library.
- [`data/`](data/README.md) provides GORM database access, model registration, schema discovery, and dynamic model helpers. It depends on Core and GORM.
- [`http/`](http/README.md) hosts Chi and Huma routes from discovered modules on one or more HTTP listeners. It depends on Core, Chi, and Huma.

- [`task/`](task/README.md) persists Data-managed module-owned tasks with PostgreSQL or SQLite and can run as a publisher or executor.
- [`schedule/`](schedule/README.md) provides static, in-process duration, UTC cron, and custom action scheduling with graceful shutdown.
- [`event/`](event/README.md) provides asynchronous in-process event publishing and source-key subscriptions. It depends on Core.
- [`admin/`](admin/README.md) provides administrator authentication, role-based access control, and event integration. It depends on Core and Data, and optionally uses Event.
- [`dashboard/`](dashboard/README.md) is an independent server-rendered Admin Dashboard with discoverable components, local embedded frontend assets, and an example application. It reuses Core, HTTP, and Admin.
- [`data-dashboard/`](data-dashboard/README.md) is an optional Data Explorer component for the existing Admin Dashboard. It discovers Data module models, builds schema-driven record management, and uses the existing Admin permissions.

- [health/](health/README.md) provides instance-local, on-demand module checks. [health-http/](health-http/README.md) exposes aggregate and optional individual GET endpoints; [health-dashboard/](health-dashboard/README.md) adds permission-protected actions to Admin Dashboard.

# Lattice deployment architectures

Lattice supports a single long-running service and a multi-service deployment with a one-shot initialization service. Both use the same module implementations. Persistent setup is separated from normal runtime work through the module lifecycle and a strategy function.

## Module lifecycle and strategies

Modules may independently implement any of the optional Core interfaces:

1. **Setup** discovers registered providers, registers schemas, prepares connections, and builds local state. Every module is registered in `ModuleManager` before any Setup callback starts. Setup callbacks finish before Lattice validates their dependency keys; a callback must not assume another callback has already run.
2. **Initialize** performs persistent, repeatable work such as database migrations, initial records, permission synchronization, and shared resource provisioning.
3. **Run** starts normal long-running service operations.

The built-in strategy functions compose these stages:

| Function | Stages | Return behavior |
| --- | --- | --- |
| `core.StandardStrategy` (default) | Setup → dependency validation → Initialize → Run | Waits for shutdown or a runtime failure |
| `core.InitializeOnlyStrategy` | Setup → dependency validation → Initialize | Returns after initialization, or returns an error |
| `core.RunOnlyStrategy` | Setup → dependency validation → Run | Skips persistent initialization |

Pass no strategy to select standard mode, or pass one function to `RunLattice`:

```go
core.RunLattice(ctx, modules) // standard
core.RunLattice(ctx, modules, core.InitializeOnlyStrategy)
core.RunLattice(ctx, modules, core.RunOnlyStrategy)
```

An application can define a different sequence by passing a `core.RunStrategy` function. It receives the shared `*core.ModuleManager` and calls optional Setup, Initialize, and Run interfaces itself. Core's stage helpers are private, so custom strategies own their orchestration, dependency handling, cancellation, and error wrapping.

## Dependencies

Each Setup returns the keys of registered local module instances it requires: `([]string, error)`. Keys do not refer to Go packages, remote services, or external infrastructure. A module with no dependencies returns `nil, nil`. Dependencies can be discovered through `ModuleManager.FindModules[T]()` during Setup.

Core runs every Setup callback before calling `core.ResolveDependencies`. The resolver deduplicates repeated keys, reports missing, self, and circular dependencies, and returns deterministic Kahn layers. Every registration is included, even modules that only contribute metadata or implement neither Initialize nor Run. Initialization runs concurrently within a layer and waits before moving to the next layer. Dependency layers do not order Run: all Run implementations start concurrently. Built-in strategies validate dependencies in every mode.

For example, Dashboard depends on the selected Admin provider. A static permission contributor can be discovered by Admin without depending on Admin; the dependency points from the service that consumes a provider to that provider. All providers are already visible during Setup, so this graph does not impose Setup order.

## Single-service architecture

A single service registers all modules and uses standard mode. It performs setup, validates dependencies, initializes persistent state in layers, and starts all normal operations. A process supervisor or the service's context controls shutdown.

```mermaid
flowchart LR
  app[One application service] --> db[(Shared database/resources)]
  app --> registration[Register every module]
  registration --> setup[Setup all modules]
  setup --> resolve[Resolve and validate local dependencies]
  resolve --> initialize[Initialize dependency layers]
  initialize --> run[Run modules concurrently]
  run --> stop[Shutdown on context cancellation]
```

```go
modules := map[string]core.Module{
    "data": dataModule,
    "admin": adminModule,
    "dashboard": dashboardModule,
    "http": httpModule,
    "workers": workerModule,
}
return core.RunLattice(ctx, modules) // StandardStrategy
```

Persistent initialization and normal application operations happen in the same service. This suits monoliths, smaller deployments, and applications that do not need independently scalable services.

## Multi-service architecture

Deploy one initialization service and any number of runtime services. The initialization service registers every module that contributes schemas, permissions, or other persistent initialization information, plus their local dependencies. It invokes InitializeOnlyStrategy, which never invokes Run and returns when initialization is complete.

Each runtime service registers only the modules it needs and their local dependencies. It invokes RunOnlyStrategy, which still runs Setup and validates dependencies but skips all Initialize methods. All services connect to the appropriate shared database or resources using compatible configuration. Runtime services read the state established by the initialization service.

```mermaid
flowchart TB
  deploy[External deployment system]
  deploy --> job[One-shot initialization service]
  job -->|InitializeOnlyStrategy| shared[(Shared persistent resources)]
  deploy -->|after successful job| api[API runtime: RunOnlyStrategy]
  deploy -->|after successful job| admin[Admin runtime: RunOnlyStrategy]
  deploy -->|after successful job| worker[Worker runtime: RunOnlyStrategy]
  api --> shared
  admin --> shared
  worker --> shared
```

```mermaid
sequenceDiagram
  participant I as Initialization service
  participant D as Shared database
  participant R as Runtime service
  I->>I: Register initialization modules
  I->>I: Setup all modules
  I->>I: Resolve local dependencies
  I->>D: Initialize layers (migrations and persistent defaults)
  I-->>I: Exit successfully; no Run callbacks
  R->>R: Register runtime modules and local dependencies
  R->>R: Setup all modules and validate dependencies
  R->>D: Access initialized shared state
  R->>R: Start Run callbacks concurrently
```

Example initialization and runtime maps can use the same constructors and resource settings while registering different modules:

```go
// Initialization job: include schema and metadata contributors.
initModules := map[string]core.Module{
    "data": dataModule,
    "models": modelRegistrar,
    "admin": adminModule,
    "permission-catalog": permissionContributor,
}
err := core.RunLattice(ctx, initModules, core.InitializeOnlyStrategy)

// API service: register the local providers and application operations it uses.
apiModules := map[string]core.Module{
    "data": apiDataModule,
    "admin": apiAdminModule,
    "api-routes": apiRoutes,
    "http": apiHTTP,
}
err = core.RunLattice(ctx, apiModules, core.RunOnlyStrategy)
```

The initialization registration must include all modules needed to contribute persistent state. Runtime registrations must include every local dependency they consume. No separate implementation of a module is needed for the two roles.

Run initialization on first deployment and again for application updates that require schema or persistent-state changes. Make initialization operations idempotent where possible. Repeating a migration or default-record step should preserve operator changes and existing credentials. Idempotence is application-specific; Lattice does not provide distributed locking or transactions across independent modules.

If initialization fails, the service returns an error and the deployment system should keep dependent runtime services from starting. Retry or rollback is coordinated by deployment tooling. Kubernetes Jobs, one-shot containers, and equivalent mechanisms can run this service. Lattice does not orchestrate services, enforce cross-process startup order, signal distributed readiness, or lock shared resources. The deployment system must wait for successful completion before starting or updating corresponding runtime services.

An initialization context cancellation is an error, and initialization-only mode returns rather than waiting for shutdown. Setup or initialization failure prevents later lifecycle stages. Event delivery is in-process; queued bootstrap events are not replayed between the initialization process and runtime processes.


## Persistent tasks

Register Data and Task in each process. Task registers its internal model during Setup; Data migrates it during Initialize. Use InitializeOnlyStrategy for the one-shot initialization service and RunOnlyStrategy for publisher and executor services. Publishers register the owner provider under its stable module key even when `Listen` is false. Executors claim only locally registered module keys from the shared Data database. A single service uses StandardStrategy with listening enabled.

```go
// Initialize Data-managed task records once before run-only services.
core.RunLattice(ctx, map[string]core.Module{"data": store, "task": taskModule}, core.InitializeOnlyStrategy)

// Publisher and executor keep the same stable provider key.
core.RunLattice(ctx, map[string]core.Module{"data": store, "task": publishTasks, "orders": orders}, core.RunOnlyStrategy)
core.RunLattice(ctx, map[string]core.Module{"data": store, "task": executeTasks, "orders": orders}, core.RunOnlyStrategy)
```

Task uses Data's atomic update, database clock, and notification operations. PostgreSQL services use transactional LISTEN/NOTIFY wake-ups with polling fallback; SQLite uses polling. Claims are capacity-limited per Task instance and protected across services by the database. Execution is at least once, so handlers must be idempotent and honor cancellation. See the [Task guide](../task/README.md) for transactional publishing, retries, leases, retention, and database configuration.


## In-process schedules

A service that needs scheduled behavior includes the Schedule module in its module map. Register actions statically during Setup; the registering module discovers Schedule and returns its actual key as a dependency. StandardStrategy and RunOnlyStrategy execute schedules. InitializeOnlyStrategy performs no scheduling because it does not enter Run. Each service runs its own copy of its registered schedules independently, so identical schedules in multiple services execute once per service without distributed coordination. See the [Schedule guide](../schedule/README.md) for duration, cron, custom action, concurrency, and shutdown examples.

## On-demand health checks

A Health module discovers local modules implementing HealthCheckable during Setup and stores their Lattice registration keys. CheckAll runs concurrently; Check runs one named module; List performs no checks. Checks receive the caller context and may receive an independent timeout. Empty registries are healthy. Each process discovers only its own registration map, so deployments do not aggregate remote services.

```go
checks, err := health.New(health.Config{Timeout: 2 * time.Second})
if err != nil { return err }
modules := map[string]core.Module{
    "database": store,
    "workers": worker,
    "health": checks,
}
if err := core.RunLattice(ctx, modules, core.RunOnlyStrategy); err != nil { return err }
results := checks.CheckAll(ctx)
```

Data pings its configured SQL pool. Task checks active runtime readiness and reads its Data-managed task table. HTTP reports local listener lifecycle state. Admin checks the initialized protected Super Admin role. Dashboard checks that setup built its handler and selected Admin. These checks do not migrate, mutate state, authenticate users, or recursively invoke other checks. Event and Schedule expose no independent read-only resource probe.

Health HTTP depends on Health and implements HTTP's route provider interface. HTTP discovers that provider and declares the provider dependency; Health HTTP does not declare HTTP as a lifecycle dependency. GET /health always checks all local modules. GET /health/{module} is disabled by default and can be enabled at startup. Both return only healthy or unhealthy; unknown individual names return 404.

Health Dashboard independently depends on Health and Dashboard. Its GET page lists module names without executing checks. Authenticated administrators with health-dashboard.read can view it; explicitly submitted POST actions require both health-dashboard.read and health-dashboard.run, plus Dashboard's CSRF check. No dashboard page-load polling is performed.

In a single service, register Health with whichever local modules should be checked. Add Health HTTP and Health Dashboard independently when their surfaces are needed. In a multi-service deployment, register only local modules in each process: an API can host Health HTTP, an administrator service can host Health Dashboard, and a worker can call Health programmatically. No process reaches across services. Initialization-only strategy may register the dashboard permission definitions but does not run checks, bind HTTP, or start Task.

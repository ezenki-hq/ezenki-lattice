# Ezenki Lattice Core Design

The repository will contain a single independent Go 1.27 module at `core/`, using `github.com/ezenki-hq/ezenki-lattice/core`. The root README describes the multi-project structure. Core uses the standard library and contains a registry and a runner.

## Registry

`RunLattice` checks every registration for nil before launching any goroutines, then takes a shallow snapshot. Nil-able dynamic module values such as pointers, functions, and maps are checked with reflection during validation. Every string is a valid key. `ModuleManager` holds the snapshot privately and provides concurrent reads through `GetModule`, `GetModules`, and `FindModules[T]`. Maps returned to consumers are writable copies containing the original instances. Discovery uses a generic type assertion and supports arbitrary interfaces and concrete types.

## Execution and shutdown

The runner creates a shared `context.WithCancel` context and starts one goroutine per registration. A `sync.WaitGroup` tracks completion. A `sync.Once` gate lets the first non-nil result observed while the shared context is live store its key and error and trigger cancellation. After cancellation, the runner waits for every goroutine and wraps the recorded failure with its key and `%w`. Parent cancellation, including a deadline, returns nil when it comes first. A module's successful exit leaves Lattice running. The same rule covers an empty registry and a nil input map. A pre-cancelled context is passed to every registration, and the runner waits for each callback to finish.

An error emitted by a module while the shared context is live is a failure even if its value is `context.Canceled`. This lets a failure from a module's own operation reach the caller. Once the shared context is cancelled, later module results leave the shutdown outcome intact. Recording the failure separately from the shared context preserves the meaning of the caller's context cause and keeps registry reads independent of shutdown coordination.

## Documentation and tests

The core README describes discovery, lifecycle, readiness, and ownership. Its runnable example pairs an immutable capability provider with a consumer that discovers and calls it. Unit tests exercise the registry and snapshots. Integration tests cover the public runner, validation and shutdown order, including cleanup delays and late errors. Both normal and race-enabled test suites run from `core/`.

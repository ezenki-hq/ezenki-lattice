# Lattice initialization and deployment architectures

Status: approved by the user in Sol on 2026-12-20, with StandardStrategy as the default strategy name. Implementation begins in Luna after implementation-plan review.

## Intent and scope

Support the same module implementations in a single service and in separate initialization/runtime services. Separate local preparation from persistent writes, validate dependencies locally, and order initialization without ordering long-running Run calls. Preserve existing module features and concurrent runtime shutdown behavior.

Use Go 1.27 and the standard library in Core. No graph library, distributed coordination or locking, readiness protocol, dependency versions, dependency injection framework, or separate dependency module. External infrastructure orders services. Initialization is repeatable but does not promise safe concurrent initialization by separate processes.

## Existing implementation and approach

Core currently validates and snapshots all registrations, invokes optional Setup sequentially, and launches every Run concurrently. RunLattice has two arguments and no configuration object. Data exposes an already configured GORM connection and model registry. Admin Setup registers schemas, requires tables to exist, and writes permissions, the protected role, and initial administrator. Example applications migrate before RunLattice. Dashboard and Data Dashboard discover static providers during setup.

Use ordinary strategy functions, as requested in design review, with an optional strategy argument preserving two-argument callers. Developers implement their own strategy function when they need to invoke stages separately or use a different sequence. Do not add an enum, strategy registry, lifecycle execution object, or a stateful stage-orchestration framework. Keep schema migration in Data initialization, where the complete schema registry is available; making each schema contributor migrate independently risks concurrent migrations on the same database.

## Public API

In package core:

```go
// Registrations may implement any subset of the lifecycle interfaces,
// or only application-specific discovery interfaces.
type Module = any

type SetupModule interface {
    Setup(context.Context, *ModuleManager, string) ([]string, error)
}
type InitializeModule interface {
    Initialize(context.Context, *ModuleManager, string) error
}
type RunModule interface {
    Run(context.Context, *ModuleManager, string) error
}

type RunStrategy func(context.Context, *ModuleManager) error

func RunLattice(ctx context.Context, modules map[string]Module, strategies ...RunStrategy) error
func StandardStrategy(ctx context.Context, manager *ModuleManager) error
func InitializeOnlyStrategy(ctx context.Context, manager *ModuleManager) error
func RunOnlyStrategy(ctx context.Context, manager *ModuleManager) error

func ResolveDependencies(dependencies map[string][]string) ([][]string, error)
```

Setup, Initialize and Run are independent optional module interfaces. A schema contributor may implement only Setup, a provisioner may implement only Initialize, and a worker may implement only Run. Metadata-only registrations are also valid dependency nodes. ModuleManager's GetModule/GetModules/FindModules signatures remain unchanged; their Module values now have no required lifecycle methods. Update internal calls to use the relevant optional interface assertion. Updating Setup's return signature is an intentional breaking change; update implementations, fixtures, and snippets together. Do not silently support the old Setup signature.

RunLattice accepts zero or one strategy function; omission means StandardStrategy. Reject an explicitly nil strategy or multiple strategies before callbacks. There is no execution-mode enum or Config. The built-in strategies are normal exported functions with the same signature as a developer's function. They compose private stage helpers directly; they do not dispatch by identity or select an internal mode.

The built-in setup helper creates one dependency-map entry for every registration, including modules without Setup, and copies returned slices. ResolveDependencies is pure. The initialization helper processes resolved layers; the run helper starts only RunModule registrations. These helpers stay private; do not add exported stage executors, a public lifecycle/session object, or registry state guards. Developers implement separate stage invocation themselves using the optional module interfaces and existing registry discovery methods, retaining the same manager and graph in their own local variables.

For example, a developer can implement setup/validation alone:

```go
func prepare(ctx context.Context, manager *core.ModuleManager) error {
    dependencies := make(map[string][]string)
    for key, module := range manager.GetModules() {
        if err := ctx.Err(); err != nil {
            return err
        }
        dependencies[key] = nil
        if setup, ok := module.(core.SetupModule); ok {
            required, err := setup.Setup(ctx, manager, key)
            if err != nil {
                return fmt.Errorf("module %q setup: %w", key, err)
            }
            dependencies[key] = append([]string(nil), required...)
        }
    }
    if err := ctx.Err(); err != nil {
        return err
    }
    _, err := core.ResolveDependencies(dependencies)
    return err
}
// The developer decides the sequence and when it returns.
err := core.RunLattice(ctx, modules, prepare)
```

A developer can likewise invoke InitializeModule or RunModule separately inside their strategy, retaining the same manager and local resolved layers. The developer owns stage prerequisites, ordering/concurrency, cancellation, callback error wrapping and joining in custom strategies; the three built-in strategies provide all specified guarantees. RunLattice validates registrations, creates the manager and shared context, invokes the selected function once, and returns its result without adding a cancellation wait afterward.

Resolver map keys are the complete registration set; a nil dependency slice denotes a module without dependencies. Empty registration keys retain their current validity. Custom strategies must avoid overlapping or repeating stages on the same module instances unless those implementations explicitly support it. No mutable lifecycle bookkeeping or guards are added to the registry.

## Lifecycle and errors

1. RunLattice validates the strategy argument and module instances, clones registrations, and constructs the complete manager before invoking the selected strategy. The built-in strategy functions perform the following stages.
2. Execute Setup sequentially in unspecified order, capturing and copying dependency slices. No setup callback may rely on another callback having completed. Discovery methods used here must expose constructor-ready metadata or interfaces, rather than require setup completion.
3. Resolve and validate all captured dependencies in every mode after all successful setup callbacks return.
4. Unless using RunOnlyStrategy, initialize layers in order. Launch optional Initialize callbacks concurrently within a layer and wait for the whole layer. Non-initializing modules count as completed nodes. On failure, cancel peers, join active callbacks, and return the first recorded failure without starting another layer or Run.
5. InitializeOnlyStrategy returns immediately after successful initialization, including for an empty registry. It never calls Run or waits for cancellation.
6. StandardStrategy and RunOnlyStrategy start all implemented Run callbacks concurrently, irrespective of dependency layers. Preserve waiting for cancellation even if every Run returns nil, and join all active callbacks before returning.

Wrap callback failures with registered module key and stage (`setup`, `initialize`, `run`) and preserve errors.Is via %w. Resolver errors name missing keys and their dependents, self references, or a concrete cycle path. Cancellation caused by a callback failure must not hide that failure.

Check cancellation before callbacks and between stages/layers, and pass the shared derived context to callbacks. Wait for active callbacks to cooperate and return; never abandon goroutines. Private setup and initialization helpers return ctx.Err() on parent cancellation. InitializeOnlyStrategy propagates it, so an interrupted deployment job cannot report successful initialization. StandardStrategy and RunOnlyStrategy translate parent cancellation to nil for normal shutdown, preserving existing behavior; callback failures take precedence. The private run helper returns nil for normal parent cancellation and otherwise propagates its first callback failure. Standardize pre-cancelled execution to skip callbacks in all modes; update the legacy no-Setup test that currently requires Run to be entered with a cancelled context. A callback returning context.Canceled while its parent is active is a callback failure, not successful shutdown.

## Standalone dependency resolver

Implement layered Kahn traversal in core/dependencies.go using indegrees, reverse adjacency lists, and a sorted ready frontier. Deduplicate each dependency list before incrementing indegrees. Validate missing/self edges first, then process each entire frontier before constructing the next layer. Sort each layer for deterministic results and diagnostics; concurrent execution order within a layer is unspecified. Include disconnected nodes and nodes without initialization. Empty maps return zero layers without error. Do not mutate input maps or slices.

If traversal leaves nodes, use a small DFS over the residual graph to report an actual closed cycle path, rather than mislabel every blocked descendant as cyclic. Kahn remains the ordering algorithm. No lifecycle callback or module instance belongs in this resolver.

## Module changes and dependency meaning

A dependency expresses that a registered module requires another registered module's service or initialized state. Merely contributing static metadata to a collector does not impose reverse lifecycle ordering: all setup finishes before initialization, so schema contributors need not precede Data initialization via graph edges.

- **Data:** keep configured connection ownership and AddModels behavior. Add optional Initialize on the concrete module, migrating all registered model definitions using a context-bound GORM session and deterministic model-key order. Zero registered models is a no-op. Data has no outgoing dependencies. All schemas registered during Setup are included. Callers still own closing the supplied connection. AutoMigrate is repeatable and additive within GORM's limits; custom destructive/versioned migrations remain application Initialize responsibilities.
- **Admin:** Setup selects Data and optional Event providers, registers excluded schemas, validates authentication steps and static permission definitions, and stores local DB/configuration state. Remove setup's preexisting-table requirement and all persistent writes. Return the actual selected Data key, optional Event key, and authentication step keys. Initialize performs existing permission synchronization, protected-role validation/creation, and optional super-admin creation in a transaction after Data migration. Preserve existing records, rollback on conflicts, and repeated-initialization semantics. Keep bootstrap event queuing and Run-time emission for default mode; initialization-only does not call Run and does not replay these in-process events into separate services. Permission providers are constructor-ready metadata contributors, not ordering dependencies merely because Admin collects their declarations.
- **Dashboard:** return its selected Admin provider key. Component providers expose constructor-ready components, navigation, assets and route-registration behavior; they are not ordering dependencies merely because Dashboard hosts their static contributions. Setup must continue to work before providers finish setup and must not execute application handlers.
- **Data Dashboard:** return the actual selected Data key and discovered Dashboard key. Field renderer discovery returns constructor-ready renderer definitions; metadata discovery alone does not add ordering edges. Keep local GORM callback installation in Setup. Normal data access remains in request handling.
- **HTTP:** add Setup to discover route-provider keys and validate listener configuration without binding sockets or calling routes that need completed setup. Return consumed route-provider registration keys (omit self when applicable). Keep route registration, socket binding, serving and shutdown in Run, after the global setup barrier. Avoid requiring other providers to have completed setup while collecting endpoint metadata.
- **Event:** update Setup signature; return no dependencies. Listener discovery is subscription registration, not a dependency on listener initialization. Runtime listeners may themselves depend on Event without introducing a reverse cycle.
- **Examples and test modules:** declare service dependencies using actual keys, including dynamically selected keys. Move external migrations into the lifecycle; use Data's complete registered schemas and application Initialize callbacks for persistent seeds. Update direct Setup invocations and fixtures to handle two return values. Audit every Go project and README, not just exported modules.

Add regression coverage for a real Data + Admin + Dashboard + Data Dashboard + HTTP composition. Its graph must remain acyclic with arbitrary registration names. Test permission, schema, renderer, component and event discovery before contributing modules finish setup. Metadata getters must not require another module's setup completion; a module genuinely requiring another module's initialized state must declare that dependency even if it was found dynamically.

## Deployment documentation and executable examples

Create docs/architectures.md and link it from README.md and affected module guides. Show lifecycle stage responsibilities and all three modes, the two deployment strategies, module selection, shared DB/resource configuration, repeatability during initial deployment and updates, failure handling and externally enforced startup sequencing. Include Mermaid deployment and lifecycle diagrams for both strategies.

Show compilable examples using the implemented API. Default service registers all local modules and invokes RunLattice(ctx, modules). Initialization service invokes RunLattice(ctx, completeInitializationModules, core.InitializeOnlyStrategy). Each runtime service invokes RunLattice(ctx, itsLocalModules, core.RunOnlyStrategy). The initialization set includes schema and permission contributors and their locally required dependencies, even if they are normally runtime-facing modules; their Run methods are never invoked. Runtime sets include all required local service dependencies but may omit irrelevant contributors. Use the same constructors/implementations and shared resource connection settings in both architectures.

Extend existing runnable dashboard and data-dashboard examples with a validated execution-mode flag mapping strings directly to the corresponding strategy functions, and remove pre-run migration calls. Runtime mode must not invoke migrations or synchronize persistent bootstrap records. Initial-admin configuration is optional in runtime services. Example error handling must report initialization-only cancellation as failure rather than discard errors because the context was cancelled.

Clarify that initialization success does not mean service readiness, initialization has no cross-service event replay, and Lattice neither starts other services nor coordinates concurrent initializers. Deployment tooling runs the job to success before corresponding runtimes, and blocks rollout on failure. Re-run initialization when schema/default declarations change; do not overwrite administrator changes or reset credentials.

## Verification and completion

Use the existing per-project test conventions and testing/synctest for Core concurrency. Use channel barriers rather than elapsed-time assumptions to prove within-layer concurrency and between-layer ordering.

Resolver tests: empty/nil graph, chain, diamond and wide layers, disconnected graphs, missing dependencies, self references, duplicate edges, cycles with blocked descendants, deterministic output, unchanged input, and nodes without Initialize.

Lifecycle tests: three built-in strategies including omitted/explicit StandardStrategy, nil or multiple strategy arguments, a developer-defined setup/validation-only strategy returning successfully, developer-owned stage invocation retaining the same manager and resolved layers, all subsets of optional lifecycle interfaces and metadata-only nodes, full registration visibility, setup barrier, dynamically returned dependencies, initialization barrier/concurrency, setup/resolver/initialize/run errors with errors.Is and key/stage, peer cancellation and joining, cancellation before/during/between stages, initializer returning context.Canceled without parent cancellation, empty initialization-only success, no Run in initialization-only, no initialization in run-only, and concurrent dependent Run starts.

Module integration tests: fresh DB default and initialization-only migrate before bootstrap; a second initialization preserves accounts/passwords and updates declared permissions; run-only on the initialized shared DB performs normal operations without migration/default writes; failed initialization rolls back; all schemas registered in setup are migrated; arbitrary selected registration keys and full discovery composition resolve without cycles. Runtime services with missing dependencies fail locally.

Run go test ./..., go test -race ./..., and go vet ./... separately in core, data, event, http, admin, dashboard, and data-dashboard, including examples. Run both existing Go-only consumer scripts. The Go binary is /usr/local/go/bin/go (Go 1.27.5), absent from the default PATH; prepend /usr/local/go/bin during verification. Before completion compare code, documentation, and test results against every numbered user requirement and the approved implementation plan, and record remaining work in repository progress notes.

Implementation execution stays with Luna as requested. If an isolated worktree is used, record its branch/path and merged status, and give the user the option to merge it when implementation and verification finish.

## Sol review evidence

- Reviewed current lifecycle, registry, module discovery, Admin transaction/bootstrap events, both runnable servers, module documentation and consumer scripts before proposing changes.
- jCodeMunch confirmed Admin Setup references and warned that package-granularity imports make its file-level impact graph incomplete; direct repository searches covered the remaining modules and consumers. The index predates current HEAD, so checked source files directly.
- Baseline `/usr/local/go/bin/go test ./...` passed in all seven Go projects on 2026-12-20, including both example trees.
- The initial Superpowers builder-check found no material unanswered questions. Revised after user feedback: replace execution enums with ordinary strategy functions; developers implement independent stage invocation themselves, with no exported stage execution API. All module stages are optional. A fresh builder-check reviewer also found no material blockers in the revised design.
- User approved the design, requesting StandardStrategy in place of DefaultStrategy. Planning artifacts are the only changes so far; product code is unchanged. No worktree was created for planning.

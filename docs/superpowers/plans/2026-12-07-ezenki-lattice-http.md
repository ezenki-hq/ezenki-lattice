# Ezenki Lattice HTTP Module Implementation Plan

> **For agentic workers.** Use `superpowers:executing-plans`, `superpowers:test-driven-development`, and `superpowers:verification-before-completion` to implement this plan inline in Luna. Track progress with the checkboxes and resume from the remaining work after an interruption.

**Goal.** Ship a standalone Lattice HTTP module that discovers route providers and serves their routes on configured listeners.

**Architecture.** Resolve logical keys to unique address strings, then construct an independent server, Chi router, and Huma API per address. Bind all sockets before serving and supervise startup, serving, and cleanup inside `Run`.

**Tech stack.** Go 1.27.0 or newer, `net/http`, Chi `v5.5.0`, Huma `v2.41.0`. The checkout has Go 1.27.3 at `/usr/local/go/bin`; add that directory to `PATH` for Go commands.

**Spec.** [HTTP module design](../specs/2026-12-07-ezenki-lattice-http-design.md).

## Global constraints

- Use module path `github.com/ezenki-hq/ezenki-lattice/http`, `go 1.27.0`, and `require github.com/ezenki-hq/ezenki-lattice/core v0.0.0` with `replace github.com/ezenki-hq/ezenki-lattice/core => ../core`. Core and Data source and dependencies stay intact. Use separate project commands.
- Use Core's existing `Run` and `ModuleManager` discovery. Keep server state local to each run. Keep authentication, authorization, automatic certificate management, and dynamic route registration outside this project.
- Use the Superpowers worktree workflow at execution. Preserve the design and plan with the implementation. Record verified checkpoints when Git identity is available and report worktree merge status at handoff.

## Review focus

- An invalid key anywhere must fail before any `RegisterRoutes` callback, even if other providers have valid keys. An empty map with a named key also fails. Task 1 covers both.
- A configured address with no provider still serves its own documentation routes. Task 2 covers the unused address.
- Concurrent first OpenAPI requests must be race-free. Task 2 exercises the stock JSON and YAML endpoints under `-race`.
- After a later bind fails, an earlier socket can be rebound. Task 3 checks rollback and Core's wrapped error.
- Cancellation lets active requests finish, but a stuck connection cannot hold shutdown past its configured deadline. Task 3 covers both outcomes and checks unexpected serving failure on a peer.

## Task 1 — Module API, discovery, and endpoint resolution

**Files.** Create `http/go.mod`, `http/go.sum`, `http/module.go`, and `http/module_test.go`.

**Public interface.** `New(config Config) core.Module`; `HTTPRouteProvider` with `GetEndpointKeys() []string` and `RegisterRoutes(huma.API, chi.Router)`. `Config` contains `DefaultHost string`, `DefaultPort int`, `Endpoints map[string]string`, and `Listeners map[string]ListenerConfig`. `ListenerConfig` contains `ReadTimeout`, `ReadHeaderTimeout`, `WriteTimeout`, `IdleTimeout`, and `ShutdownTimeout` as `time.Duration`, `MaxHeaderBytes int`, `Middleware []func(http.Handler) http.Handler`, and `ConfigureHuma func(*huma.Config)`.

**Internal interface.** `resolveListeners(config Config, providers map[string]HTTPRouteProvider) ([]listenerPlan, error)`, where `listenerPlan` holds the address, listener config, and ordered providers.

- [x] Create the independent `go.mod`. Add resolution tests before production code. `TestResolveListeners` covers nil map (including any provider with an unknown or absent key), default `:8080`, explicit `DefaultPort: 9000` yielding `:9000`, explicit IPv6 host `::1` yielding `[::1]:9000`, two keys for one listener, repeated keys, a provider mapped to two distinct listeners, a configured unused listener, a skipped provider with no keys, and an empty map with zero listeners. Verify `GetEndpointKeys` is never called in default mode, full-address listener settings apply to the computed address, and mapped mode ignores the default host and port. `TestInvalidListenerConfiguration` checks default ports below zero and above 65535, an unknown key with its Core provider key, an unknown key with an empty non-nil map, empty mapped addresses, and a negative shutdown timeout on a selected listener.
- [x] Run `go test -count=1 -run '^(TestResolveListeners|TestInvalidListenerConfiguration)$' ./...` and observe failures for the absent API.
- [x] Implement the public types and resolution. Snapshot the constructor's maps and middleware slices, preserving a nil endpoint map. In default mode, validate the port, use `8080` when zero, and form the address with `net.JoinHostPort`. Reuse `manager.FindModules[HTTPRouteProvider]()` inside `Run`. Resolve and validate all routes before any Huma or provider registration. Order listener addresses and provider registration keys for reproducible behavior. Add public Go doc comments.
- [x] Rerun the focused tests and record the module and resolution checkpoint.

## Task 2 — Listener construction, Chi routing, and Huma isolation

**Files.** Create `http/listener.go` and `http/listener_test.go`. Update `http/module.go` to use listener construction.

**Internal interface.** `newServer(plan listenerPlan) *http.Server`. It constructs the single Chi/Huma pair for the plan, registers its providers, and returns the server with the resulting router as its handler.

- [x] Write `TestListenerRoutesAndOpenAPI` using in-process `httptest` requests. Assert that each listener serves its expected Chi and typed routes, cross-listener paths return 404, aliases register once, shared providers register on both, plain routes are absent from both specs, and the two specs have different operation sets and schema names. Assert that middleware covers Chi, Huma, and OpenAPI in configured order, and another listener sees only its own middleware. Check an unused listener returns a valid spec without provider operations.
- [x] Write `TestListenerHumaSettings` for API title/version changes, renamed docs and spec, default and disabled docs/spec/schema routes, and independent config state when the same customization callback is used twice. Verify configured `http.Server` fields in `TestListenerServerSettings`. Add `TestConcurrentOpenAPIRequests` with concurrent first requests for both supported OpenAPI versions in JSON and YAML.
- [x] Run `go test -count=1 -race -run '^(TestListener|TestConcurrentOpenAPIRequests)' ./...` and observe the missing server behavior.
- [x] Implement `newServer`. Apply Chi middleware before registering routes. Start with fresh Huma defaults and clone their formats map before calling `ConfigureHuma`. Use `humachi` for registration and keep Huma's built-in route handlers. Protect the published Huma release's first-use response caches during concurrent requests, limiting the guard to Huma's built-in routes. Finish provider registration before accepting requests.
- [x] Rerun the focused race tests and record the routing checkpoint.

## Task 3 — Bind, supervise, and shut down servers through Core

**Files.** Update `http/module.go` and `http/listener.go`. Create `http/lifecycle_test.go`.

**Internal interface.** `runServers(ctx context.Context, listeners []boundListener) error`; it accepts bound `net.Listener` values paired with their servers and per-listener shutdown deadlines. `Run` owns discovery, configuration, registration, and binding before handing the sockets to this function.

- [x] Write `TestRunDiscoversProviders` through `core.RunLattice` with a real loopback request, a route provider, and a Core-only module. Check nil-map key behavior and normal cancellation. Write `TestRunMappedConfiguration` for valid discovery, no-key skipping, and unknown-key failure before any registration, including an unknown key alongside valid keys. Check a non-nil empty map can run without binding an occupied default address.
- [x] Write `TestRunBindFailure` holding a real loopback socket open. Assert the error includes the Core registration key and failed address, retains an underlying `*net.OpError`, triggers cancellation of a peer Core module, and releases a successfully bound earlier socket.
- [x] Write `TestRunGracefulShutdown`, starting an active request on each of two real listeners, cancelling and releasing the requests, and asserting both responses finish before `Run` exits and the sockets stop accepting. Write `TestRunShutdownTimeout` with a blocked handler and a short configured deadline and assert force-close. Write `TestRunUnexpectedServerError` with a test listener whose `Accept` returns a sentinel after serving begins. Assert the peer socket is shut down and the error wraps the sentinel. Also exercise an already-cancelled `Run` with an occupied address to verify it skips startup. Use bounded waits and channel synchronization for lifecycle assertions.
- [x] Run `go test -count=1 -race -run '^TestRun' ./...` and observe failure for the absent server lifecycle.
- [x] Implement `Run` and `runServers`. Bind every configured address with context-aware TCP listening and close any already bound sockets on failure. Run `http.Server.Serve` concurrently, collect unexpected errors without blocking worker exits, and treat `http.ErrServerClosed` as normal. On failure or cancellation, call `Shutdown` concurrently with fresh per-listener deadlines, then use `Close` if necessary. Leave request contexts active while the server drains. Wait for all workers before returning the original server error and any cleanup details.
- [x] Rerun the focused race tests and record the server lifecycle checkpoint.

## Task 4 — Documentation and final verification

**Files.** Create `http/README.md`. Update root `README.md` and this plan's progress.

- [x] Document construction and local Go module replacements, default/mapped/empty behavior, default port and host configuration, endpoint aliases, timeout and middleware settings, Huma configuration ownership, and docs/spec/schema paths. Include a complete Go example with both `huma.Get` and `chi.Router.Get` and a mapped multi-listener configuration showing middleware and different documentation policies. Link the HTTP README from the root project list.
- [x] Build and run the README example in a temporary application module with local replacements. Check its documented HTTP routes and signal-driven shutdown.
- [x] From `http/`, run `gofmt -l .`, `go mod tidy -diff`, `go test -count=1 ./...`, `go test -count=1 -race ./...`, and `go vet ./...`. Expect empty formatting and tidy output and successful test and vet exits. Repeat the test suites in `core/` and `data/`. Check `git diff --check` and review the scope of changed files.
- [x] Inspect the finished package and Core dependency boundary with jcodemunch and `go list`. Use Superpowers code review to compare the complete change with every approved plan task and test requirement, fix any gaps, rerun the affected checks, and record the final result and worktree merge status.

# Ezenki Lattice HTTP Module Design

Add `http/` as an independent Go module. Lattice applications install it alongside modules that implement `HTTPRouteProvider`. Providers select logical endpoint keys and register typed Huma operations and ordinary Chi routes. Application configuration owns the listener addresses. Core's existing registry and lifecycle are sufficient.

## Approach

Resolve endpoint keys to addresses before registering routes. Build one `http.Server`, Chi router, and Huma API per address. This gives aliases one shared set of routes and gives distinct listeners independent OpenAPI documents and schema registries. A shared router with request-time dispatch would need a second mechanism to isolate the OpenAPI documents. A router per key would duplicate registration for aliases and complicate serving them at the same address.

Bind every configured address before any server starts accepting requests. An address that fails to bind can then be reported immediately, with every previously opened socket closed. Once bound, all servers serve concurrently and are supervised together by `Run`.

## Configuration and route registration

Use `http.New(http.Config{...})` to construct a `core.Module`. Set `Config.DefaultPort` to choose the TCP port in default mode, and set `Config.DefaultHost` to bind to a particular interface. A zero port selects `8080`. An empty host binds to all interfaces. Accept explicit ports from 1 through 65535. Build the listener address with `net.JoinHostPort`. For example, `DefaultPort: 9000` listens on `:9000`. `Config.Endpoints` (`map[string]string`) maps endpoint keys to full listener addresses, and `Config.Listeners` (`map[string]ListenerConfig`) is keyed by the full listener address in either mode. Mapped addresses must be nonempty. Timeout and header fields use the corresponding `net/http.Server` semantics. `ShutdownTimeout` defaults to five seconds per listener and rejects negative values. Listener middleware uses Chi's standard `func(http.Handler) http.Handler` signature.

- A nil endpoint map selects default mode. Every provider registers once and `GetEndpointKeys` is ignored.
- A non-nil map selects mapped mode. Create exactly one listener for every distinct configured address, including addresses with no providers. A provider with no keys is skipped. Deduplicate addresses within each provider's list. Mapped mode ignores `DefaultHost` and `DefaultPort`.
- An empty map creates zero listeners. It still validates provider keys, so a provider naming any key receives an unknown-key error. With zero listeners and no error, `Run` returns nil and Core follows its normal lifecycle.
- An unknown key fails configuration validation before any route registration or socket binding. Include the provider's Core registration key and the unknown endpoint key in the error.

The interface is `GetEndpointKeys() []string` and `RegisterRoutes(api huma.API, router chi.Router)`. Core registration determines which modules can be discovered. Providers must be ready to register when their `Run` begins concurrently with HTTP's `Run`. They can rely on dependencies prepared during Core's existing Setup phase or earlier. Registration completes before serving. There is no dynamic registration.

## Huma and middleware

Start each listener with a fresh `huma.DefaultConfig("Ezenki Lattice", "1.0.0")` and an independent copy of its formats map. Expose `ListenerConfig.ConfigureHuma func(*huma.Config)` so callers can edit metadata, renderer settings, and endpoint paths before Huma constructs the API. A callback that supplies its own mutable values gives each listener separately allocated values. Blank `DocsPath`, `OpenAPIPath`, or `SchemasPath` disables the corresponding Huma route family. The built-in docs UI needs a served OpenAPI spec to render operations.

Install listener middleware before Huma and provider routes so it covers standard HTTP routes, typed operations, and documentation. Use the Huma Chi adapter and Huma's stock documentation handlers. Guard Huma v2.41.0's lazy OpenAPI response caches against concurrent first requests. Build the spec and schema registry through Huma registration on each listener. Standard Chi routes do not populate OpenAPI.

## Failure and shutdown

`Run` discovers modules, validates mappings, initializes and registers routes, binds sockets, and serves. It shuts all active servers down concurrently when its context is cancelled or any server fails unexpectedly. Each shutdown has a fresh deadline so in-flight requests can finish even after Core cancels its context. Close remaining connections if shutdown exceeds the deadline. Wait for server and shutdown goroutines before returning. Preserve the underlying server failure in an address-qualified error, which Core wraps with the module key. Normal cancellation with successful cleanup returns nil. Core keeps its existing behavior for errors reported during cancellation.

Use the checkout's Go 1.27.0 floor and local Core module replacement. Keep authentication, authorization, automated TLS, and dynamic route or module registration outside this project.

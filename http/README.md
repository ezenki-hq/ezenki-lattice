# Lattice HTTP

The HTTP project is an independent Go module that discovers `HTTPRouteProvider` implementations from Core's `ModuleManager`. It creates one standard-library HTTP server, Chi router, and Huma API for each unique listener address. Install it alongside Core and the modules that provide routes.

## Checkout dependency

In this checkout the HTTP project replaces Core locally:

```go
replace github.com/ezenki-hq/ezenki-lattice/core => ../core
replace github.com/ezenki-hq/ezenki-lattice/http => ../http
```

Applications using published modules need a resolvable Core release.

HTTP implements Setup to resolve configured endpoints and report dependencies on the route providers it will consume. This validates endpoint configuration without binding sockets. HTTP Run binds listeners only after all modules have completed Setup and dependency validation.

## Configuration

`http.New(http.Config{...})` returns a `core.Module`. With `Endpoints == nil`, the module registers all discovered providers on one listener. `DefaultPort` sets its port, defaulting to `8080`, and `DefaultHost` optionally selects the interface. The address is formatted with `net.JoinHostPort`, so IPv6 hosts work.

A non-nil endpoint map selects mapped mode. Each map value is a full listener address. Every distinct configured address gets its own server, including addresses with no providers. `DefaultHost` and `DefaultPort` are ignored in this mode. An empty map creates no listeners. Providers with no endpoint keys are skipped. Unknown keys fail module startup. Multiple keys that map to the same address register a provider only once on that listener.

`Listeners` is keyed by the full listener address in either mode. Configure per-server read, header, write, and idle timeouts with the `net/http.Server` fields. A zero `ShutdownTimeout` uses five seconds. `Middleware` accepts ordinary Chi middleware and applies to standard routes, Huma operations, and Huma documentation routes. Middleware runs in slice order.

Set `ConfigureHuma` on a listener to customize its API metadata and docs. Huma defaults serve `/openapi.json`, `/openapi.yaml`, `/openapi-3.0.json`, `/openapi-3.0.yaml`, `/docs`, and `/schemas/{schema}`. Set `OpenAPIPath`, `DocsPath`, or `SchemasPath` to an empty string to disable that endpoint family. Each listener gets its own API and schema registry.

## Route providers

Implement both provider methods on any Core module. The provider does not need to know listener addresses. Its endpoint keys are resolved by HTTP configuration.

```go
type Catalog struct{}

func (*Catalog) GetEndpointKeys() []string { return []string{"catalog"} }

func (*Catalog) RegisterRoutes(api huma.API, router chi.Router) {
    huma.Get(api, "/items/{id}", func(_ context.Context, input *struct {
        ID string `path:"id"`
    }) (*struct {
        ID string `json:"id"`
    }, error) {
        return &struct { ID string `json:"id"` }{ID: input.ID}, nil
    })

    router.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
        w.WriteHeader(http.StatusNoContent)
    })
}

func (*Catalog) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
    <-ctx.Done()
    return nil
}
```

Huma operations appear in that listener's OpenAPI specification. Direct Chi routes work alongside them and are not described in OpenAPI. A provider can select several endpoint keys and is registered on each distinct matching listener.

## Multiple listeners

This example sends the catalog to both public and internal listeners, and assigns different docs settings and middleware per listener.

```go
ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer cancel()

httpModule := latticehttp.New(latticehttp.Config{
    Endpoints: map[string]string{
        "public":   "127.0.0.1:8080",
        "internal": "127.0.0.1:8081",
    },
    Listeners: map[string]latticehttp.ListenerConfig{
        "127.0.0.1:8080": {
            Middleware: []func(http.Handler) http.Handler{requestLog},
            ConfigureHuma: func(config *huma.Config) {
                config.Info.Title = "Public Catalog"
            },
        },
        "127.0.0.1:8081": {
            Middleware: []func(http.Handler) http.Handler{internalHeader},
            ConfigureHuma: func(config *huma.Config) {
                config.Info.Title = "Internal Catalog"
                config.DocsPath = ""
            },
        },
    },
})

if err := core.RunLattice(ctx, map[string]core.Module{
    "http": httpModule,
    "catalog": &Catalog{},
}); err != nil {
    log.Fatal(err)
}
```

The provider's `GetEndpointKeys` would return `[]string{"public", "internal"}`. Core cancellation triggers graceful shutdown of both listeners.

## Tests

Run from this directory:

```sh
gofmt -w .
go mod tidy
go test ./...
go test -race ./...
go vet ./...
```

The following complete application illustrates both route types and independent listener settings:

```go
package main

import (
    "context"
    "log"
    "net/http"
    "os"
    "os/signal"
    "syscall"

    "github.com/danielgtaylor/huma/v2"
    "github.com/ezenki-hq/ezenki-lattice/core"
    latticehttp "github.com/ezenki-hq/ezenki-lattice/http"
    "github.com/go-chi/chi/v5"
)

type Catalog struct{}

func (*Catalog) GetEndpointKeys() []string { return []string{"public", "internal"} }

func (*Catalog) RegisterRoutes(api huma.API, router chi.Router) {
    huma.Get(api, "/items/{id}", func(_ context.Context, input *struct {
        ID string `path:"id"`
    }) (*struct {
        ID string `json:"id"`
    }, error) {
        return &struct { ID string `json:"id"` }{ID: input.ID}, nil
    })
    router.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
        w.WriteHeader(http.StatusNoContent)
    })
}

func (*Catalog) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
    <-ctx.Done()
    return nil
}

func requestLog(next http.Handler) http.Handler { return next }
func internalHeader(next http.Handler) http.Handler { return next }

func main() {
    ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
    defer stop()
    server := latticehttp.New(latticehttp.Config{
        Endpoints: map[string]string{
            "public": "127.0.0.1:8080", "internal": "127.0.0.1:8081",
        },
        Listeners: map[string]latticehttp.ListenerConfig{
            "127.0.0.1:8080": {
                Middleware: []func(http.Handler) http.Handler{requestLog},
                ConfigureHuma: func(config *huma.Config) { config.Info.Title = "Public Catalog" },
            },
            "127.0.0.1:8081": {
                Middleware: []func(http.Handler) http.Handler{internalHeader},
                ConfigureHuma: func(config *huma.Config) {
                    config.Info.Title = "Internal Catalog"
                    config.DocsPath = ""
                },
            },
        },
    })
    if err := core.RunLattice(ctx, map[string]core.Module{
        "http": server, "catalog": &Catalog{},
    }); err != nil {
        log.Fatal(err)
    }
}
```

## Health check

HTTP implements the structural Lattice health interface. It reports healthy after every configured listener has bound and while the server is active. It becomes unhealthy as soon as the Run context is canceled, before graceful shutdown finishes. A setup-only HTTP module or configuration with no bound listeners is unhealthy. This is a local listener lifecycle signal, not a loopback request or external reachability guarantee. HTTP health endpoints are provided separately by the Health HTTP integration.

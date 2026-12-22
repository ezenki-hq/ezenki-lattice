# Lattice Health HTTP

This optional module exposes on-demand health checks through the existing Lattice HTTP server. It depends on Health and HTTP. HTTP discovers it as an HTTPRouteProvider, so HTTP's lifecycle dependency points to this provider; Health HTTP returns only its selected Health module key.

## Setup

```go
healthModule, _ := health.New(health.Config{Timeout: 2 * time.Second})
healthRoutes, _ := healthhttp.New(healthhttp.Config{
    EndpointKeys: []string{"public"},
    EnableModuleEndpoint: true,
})
modules := map[string]core.Module{
    "health": healthModule,
    "health-http": healthRoutes,
    "http": latticehttp.New(latticehttp.Config{
        Endpoints: map[string]string{"public": "127.0.0.1:8080"},
    }),
}
```

Endpoint keys are copied at construction. With no keys, HTTP includes both routes on its default listener; in explicit endpoint mapping mode, list the key in both HTTP configuration and Health HTTP's EndpointKeys. Health provider selection is automatic when exactly one is registered; set HealthModuleKey when several Health modules exist.

## Routes

`GET /health` checks every locally discovered health-checkable module. `GET /health/{module}` checks one registered module and is disabled by default; set EnableModuleEndpoint at startup to enable it. The setting is copied at construction and has no runtime toggle.

```sh
curl -i http://127.0.0.1:8080/health
curl -i http://127.0.0.1:8080/health/database
```

Success returns HTTP 200 with the plain-text body `healthy`. A failed check returns 503 and `unhealthy`. Unknown module names on the enabled specific route return 404 and `not found`. Responses use Cache-Control: no-store and do not expose module errors or individual results. Each result is logged at debug (healthy) or error (unhealthy) with its module name and duration.

Module keys are URL path segments. URL-escape a key before placing it in the segment; slashes require encoded slash handling from the HTTP client and intermediaries. Health HTTP passes Chi's decoded route parameter as the exact key and does not decode it a second time. Applications can instead use the Health API for keys that cannot safely traverse their proxy's path rules.

Both routes receive the request context and execute only when called. They have no administrator requirement; listener middleware and endpoint mapping govern exposure. See [Health](../health/README.md) and [Health Dashboard](../health-dashboard/README.md).

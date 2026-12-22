# Lattice Health

Health discovers registered modules that implement `HealthCheckable` during Lattice Setup. Each Health instance sees only modules in its own registration map. Checks run only when `Check` or `CheckAll` is called; the module does not poll or log.

## Install and configure

```go
require github.com/ezenki-hq/ezenki-lattice/health v0.0.0
```

Use your workspace's normal module replacement/version strategy. Health depends on Core. A zero timeout adds no per-check deadline; a positive timeout is independently applied to each provider, and a negative timeout is rejected.

```go
checks, err := health.New(health.Config{Timeout: 2 * time.Second})
if err != nil { return err }
modules := map[string]core.Module{"database": store, "health": checks}
```

A module can implement the interface without importing Health:

```go
type Worker struct{}
func (Worker) HealthCheck(ctx context.Context) error { return ctx.Err() }
```

## Execute checks

After successful Setup, `List` returns sorted registered names without executing checks. `Check` returns provider failures in `HealthCheckResult.Error`; its separate error reports an unknown name and matches `health.ErrUnknownModule`. `CheckAll` executes all discovered checks concurrently and returns one result per module. An empty result map is healthy.

```go
names := checks.List()
result, err := checks.Check(ctx, names[0])
if errors.Is(err, health.ErrUnknownModule) { /* registration changed or name is wrong */ }
all := checks.CheckAll(ctx)
```

Durations include time through completion or cancellation. Provider errors retain their identity. Checks receive the caller context; with a configured timeout they receive a child context. Providers must honor cancellation and support concurrent calls. A provider that ignores cancellation cannot be forcibly stopped by Go and may continue in its own goroutine after the caller receives a timeout result.

Health only discovers modules in its own Lattice instance. It has no HTTP endpoint, logging, cache, or background polling. See the [HTTP integration](../health-http/README.md) and [dashboard integration](../health-dashboard/README.md).

`ExampleNew` in [`examples_test.go`](examples_test.go) compiles the complete registration and execution flow.

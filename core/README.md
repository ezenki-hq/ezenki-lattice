# Lattice Core

Lattice Core runs application modules concurrently and gives them a shared registry. It requires Go 1.27 or newer and uses the standard library.

## Modules and discovery

A module implements one method.

```go
type Module interface {
    Run(ctx context.Context, manager *ModuleManager) error
}
```

`RunLattice(ctx, modules)` is the application entry point. Pass a map from registration keys to module instances. Lattice checks every instance for nil, including typed nils, before launching any module. It takes a shallow snapshot of the map and gives every module the same manager and derived context. Keep the input map stable during validation and snapshotting. Once a module starts, the caller can change the input map independently of the registry.

- `manager.GetModule(key)` returns the original instance and a boolean indicating whether the key exists.
- `manager.GetModules()` returns a writable shallow copy of all registrations.
- `manager.FindModules[T]()` returns a writable map of matches keyed by registration key. `T` can be an application-defined interface or a concrete type. The result is empty when there are no matches.

Concurrent registry reads are safe. Both map-returning methods preserve the original instances, so concurrent use of an instance follows that module's own concurrency contract.

## Lifecycle

Every registered module runs in its own goroutine. A module can discover its peers as soon as it runs. Modules initialize resources and coordinate readiness themselves. They also own synchronization, resource management, and graceful shutdown. Observe `ctx.Done()` and return once cleanup is complete.

A module can return `nil` while Lattice continues running. This also applies when every module returns `nil` or the registry is empty. Cancel the parent context to end a normal run. A parent deadline has the same effect. `RunLattice` waits for every module to finish and returns `nil` when parent cancellation initiates shutdown, even if cleanup reports an error.

The first module error observed while the shared context is active cancels that context. After all modules finish, `RunLattice` returns an error containing the failing module's registration key and wrapping its original error for `errors.Is` and `errors.As`. Errors reported after shared cancellation leave the shutdown result intact.

## Example

The client discovers a `Greeter` by interface and calls it using its registration key. The provider's greeting is set before launch, so the client can call it as soon as it discovers it. The client cancels the application after printing the greeting.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/ezenki-hq/ezenki-lattice/core"
)

type Greeter interface {
	Greeting() string
}

type greeting struct{ message string }

func (g *greeting) Greeting() string { return g.message }

func (g *greeting) Run(ctx context.Context, _ *core.ModuleManager) error {
	<-ctx.Done()
	return nil
}

type client struct{ stop context.CancelFunc }

func (c *client) Run(_ context.Context, manager *core.ModuleManager) error {
	greeter, ok := manager.FindModules[Greeter]()["greeting"]
	if !ok {
		return errors.New("greeting module is missing")
	}
	fmt.Println(greeter.Greeting())
	c.stop()
	return nil
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := core.RunLattice(ctx, map[string]core.Module{
		"greeting": &greeting{message: "Hello from Lattice!"},
		"client":   &client{stop: cancel},
	}); err != nil {
		log.Fatal(err)
	}
}
```

## Tests

From the `core/` directory, run the following commands.

```sh
go test ./...
go test -race ./...
```

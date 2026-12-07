# Lattice Core

Lattice Core runs application modules concurrently and gives them a shared registry. It requires Go 1.27 or newer and uses the standard library.

## Modules and discovery

A module implements `Run` and can optionally implement `Setup`.

```go
type Module interface {
    Run(ctx context.Context, manager *ModuleManager, key string) error
}

type SetupModule interface {
    Setup(ctx context.Context, manager *ModuleManager, key string) error
}
```

`RunLattice(ctx, modules)` is the application entry point. Pass a map from registration keys to module instances. Lattice checks every instance for nil, including typed nils, before launching any module. It takes a shallow snapshot of the map and gives every module the same manager and derived context. Keep the input map stable during validation and snapshotting. Once a module starts, the caller can change the input map independently of the registry.

- `manager.GetModule(key)` returns the original instance and a boolean indicating whether the key exists.
- `manager.GetModules()` returns a writable shallow copy of all registrations.
- `manager.FindModules[T]()` returns a writable map of matches keyed by registration key. `T` can be an application-defined interface or a concrete type. The result is empty when there are no matches.

Concurrent registry reads are safe. Both map-returning methods preserve the original instances, so concurrent use of an instance follows that module's own concurrency contract.

## Lifecycle

`RunLattice` validates all registrations and creates the shared registry before calling any `Setup` method. Setup methods run sequentially in unspecified order, and can discover every registered module. Modules must not depend on setup order. Use Setup to register models, handlers, and other configuration.

Lattice passes each callback the registration key associated with that module instance. A module registered under multiple keys receives a callback for each key.

If Setup returns an error while the shared context is active, startup stops and the returned error identifies the module and wraps the original error. If the parent context is cancelled before or during Setup, no Run method starts. Lattice waits for an active Setup method to return. Applications with no Setup methods retain the existing behavior of receiving an already-cancelled context in Run.

After every Setup method succeeds, every registered module runs in its own goroutine. Modules can discover resources registered during Setup. Modules own synchronization, resource management, and graceful shutdown. Observe `ctx.Done()` and return once cleanup is complete.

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

func (g *greeting) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

type client struct{ stop context.CancelFunc }

func (c *client) Run(_ context.Context, manager *core.ModuleManager, _ string) error {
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

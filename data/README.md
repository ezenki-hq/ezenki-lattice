# Lattice Data

The Data module gives Lattice modules access to a configured GORM database and a registry of model definitions. Models are ordinary GORM-compatible Go structs. Register them during `Setup`; Data migrates all registered models in `Initialize`. Runtime modules use the shared database during `Run`.

## Installation and checkout development

This repository keeps Core and Data as independent Go modules. In this checkout, `data/go.mod` replaces the Core module with `../core`. An application that uses these checkout modules can add matching replacements in its own `go.mod`:

```go
replace github.com/ezenki-hq/ezenki-lattice/core => ../ezenki-lattice/core
replace github.com/ezenki-hq/ezenki-lattice/data => ../ezenki-lattice/data
```

Published application dependencies need a published, resolvable Core version. Data does not choose a database driver. The application opens GORM with its chosen driver and owns connection lifetime and provisioning. Use initialization-only deployments for shared migrations and run-only deployments for services that must not migrate.

## Model definitions

`data.New(db)` validates and retains a configured `*gorm.DB`. The returned `data.Module` implements Core's `Run` interface and can be discovered by its public interface. It initializes an empty model registry at construction so other modules can register definitions in Setup, independent of Setup order.

`AddModels` takes a map of unique registration keys to struct values or non-nil pointers to structs. A value may instead be `data.ModelRegistration{Model: MyModel{}, DashboardExcluded: true}` (or a non-nil pointer to one) to attach registration-time policy for the optional Data Dashboard. Ordinary model values and descriptor zero values are included by default. Exclusion only controls dashboard discovery/access; the model stays registered and available through Data and GORM. Descriptors cannot be nested, and their model must still be a valid struct or non-nil pointer. It parses each type through GORM using the configured database's naming strategy. Duplicate keys, unsupported model values, and schema errors return descriptive errors. A failed batch does not add any models. Use `GetModel` for one definition, `GetModels` for a copy of the registry, and `FindModelsByInterface` to discover models by a consumer-defined interface. Interface discovery considers both value and pointer receiver methods. Returned maps are independent copies.

`ModelDefinition` exposes its key, underlying Go struct type, GORM schema, and immutable `DashboardExcluded` flag. GORM and custom tags remain available in schema field reflection metadata. The schema pointer is shared metadata and should be treated as read-only.

Each definition can create a fresh `*T` with `New` and a `*[]T` query destination with `NewSlice`. `GetValue`, `SetValue`, `GetValues`, and `SetValues` address fields by Go field names. Reads accept values or non-nil pointers. Writes require a non-nil pointer. Helpers include mapped embedded fields, including pointer embeds, and preserve the underlying model type and hooks. They expose raw Go values. GORM applies its configured serializers and field permissions when executing database operations. Invalid instances, unknown fields, and incompatible values return errors. `SetValues` validates the full input before it changes the model.

## Atomic mutations, database time, and notifications

Data provides reusable database operations for modules that coordinate persistent state. `data.FindAndUpdate(query, destination, assignments, limit)` atomically selects and updates a bounded ordered model scope and returns the updated rows. PostgreSQL uses `FOR UPDATE SKIP LOCKED` in an update-returning statement; SQLite uses a bounded `UPDATE ... RETURNING` statement. Queries need an explicit deterministic order and a single primary key. Update assignments use mapped Go field names and bound values or GORM expressions. Unsupported dialects and query shapes return errors. `data.DeleteBatch` removes a bounded ordered model scope.

`data.DatabaseNow` and `data.DatabaseTimeAfter` return expressions evaluated by the database. `data.DatabaseTime(ctx, db)` reads the database's current wall clock as a Go time value. PostgreSQL uses `clock_timestamp()` so a long transaction does not reuse its transaction-start timestamp.

`data.Notify(db, topic, payload)` sends a PostgreSQL wake-up through the supplied GORM handle, so notification delivery follows the surrounding transaction's commit. SQLite treats notifications as a no-op and relies on polling. `data.Listen(ctx, db, topic)` returns a coalescing subscription backed by a borrowed connection from the configured GORM pool. Closing the subscription releases its listener connection; it never closes or reconfigures the application's pool. Listener reconnects include a wake signal so consumers can recheck authoritative database state. Keep polling enabled because notifications are wake-ups rather than durable events.

These operations use the database and naming configuration of the supplied GORM handle, including a caller transaction. `data.RequireTransaction` checks that a live transaction is supplied; callers must derive it from the Data database and own its commit or rollback. Data does not silently retry transaction operations.

## Example

This example opens SQLite in application code. The registrar discovers Data during Setup and adds a standard Go struct. Data migrates the registered model during Initialize; the client discovers the same Data module during Run and performs both typed and dynamic GORM operations.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type Article struct {
	ID    uint
	Title string `gorm:"uniqueIndex" admin:"label=Title"`
}

type articleRegistrar struct{}

func (*articleRegistrar) Setup(_ context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	for key, module := range manager.FindModules[data.Module]() {
		if err := module.AddModels(map[string]any{"articles": Article{}}); err != nil { return nil, err }
		return []string{key}, nil
	}
	return nil, errors.New("data module is missing")
}

type client struct{ cancel context.CancelFunc }

func (c *client) Run(_ context.Context, manager *core.ModuleManager, _ string) error {
	var module data.Module
	for _, found := range manager.FindModules[data.Module]() {
		module = found
		break
	}
	if module == nil {
		return errors.New("data module is missing")
	}
	db := module.GetDB()
	if err := db.Create(&Article{Title: "typed"}).Error; err != nil {
		return err
	}
	definition, ok := module.GetModel("articles")
	if !ok {
		return errors.New("article model is missing")
	}
	article := definition.New().(*Article)
	if err := definition.SetValues(article, map[string]any{"Title": "dynamic"}); err != nil {
		return err
	}
	if err := db.Create(article).Error; err != nil {
		return err
	}
	rows := definition.NewSlice().(*[]Article)
	if err := db.Find(rows).Error; err != nil {
		return err
	}
	for _, article := range *rows {
		fmt.Println(article.Title)
	}
	c.cancel()
	return nil
}

func main() {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		log.Fatal(err)
	}
	dataModule, err := data.New(db)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := core.RunLattice(ctx, map[string]core.Module{
		"data": dataModule, "registrar": &articleRegistrar{}, "client": &client{cancel: cancel},
	}); err != nil {
		log.Fatal(err)
	}
}
```

The example prints the typed and dynamic titles, one per line.

## Tests

From this directory, run:

```sh
gofmt -w .
go test ./...
go test -race ./...
go vet ./...
```

## Health check

Data implements the structural Lattice health interface. Its on-demand check pings the configured SQL pool using the supplied context; it does not open a new pool or change schema/data. A closed or unreachable pool is unhealthy. Register the Data module in the same service as a Health module to discover it under Data's Lattice registration key.

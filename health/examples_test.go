package health_test

import (
	"context"
	"fmt"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/health"
)

type databaseProbe struct{}

func (databaseProbe) HealthCheck(ctx context.Context) error { return ctx.Err() }

func ExampleNew() {
	checks, err := health.New(health.Config{Timeout: 250 * time.Millisecond})
	if err != nil {
		panic(err)
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{
		"database": databaseProbe{},
		"health":   checks,
	}, core.InitializeOnlyStrategy); err != nil {
		panic(err)
	}

	ctx := context.Background()
	names := checks.List()
	result, lookupErr := checks.Check(ctx, names[0])
	all := checks.CheckAll(ctx)
	fmt.Println(names)
	fmt.Println(lookupErr == nil, result.Error == nil, len(all))

	// Output:
	// [database]
	// true true 1
}

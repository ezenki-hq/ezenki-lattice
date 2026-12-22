package healthhttp_test

import (
	"context"
	"fmt"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/health"
	healthhttp "github.com/ezenki-hq/ezenki-lattice/health-http"
	latticehttp "github.com/ezenki-hq/ezenki-lattice/http"
)

type applicationProbe struct{}

func (applicationProbe) HealthCheck(context.Context) error { return nil }

func ExampleNew() {
	checks, _ := health.New(health.Config{})
	routes, _ := healthhttp.New(healthhttp.Config{
		EndpointKeys:         []string{"public"},
		EnableModuleEndpoint: true,
	})
	server := latticehttp.New(latticehttp.Config{
		Endpoints: map[string]string{"public": "127.0.0.1:8080"},
	})
	err := core.RunLattice(context.Background(), map[string]core.Module{
		"database":    applicationProbe{},
		"health":      checks,
		"health-http": routes,
		"http":        server,
	}, core.InitializeOnlyStrategy)
	fmt.Println(err == nil, routes.GetEndpointKeys())
	// Output:
	// true [public]
}

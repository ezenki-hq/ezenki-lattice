package healthdashboard

import (
	"context"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/health"
	"testing"
)

func TestHealthInstancesStayLocal(t *testing.T) {
	first, _ := health.New(health.Config{})
	second, _ := health.New(health.Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"health": first, "only-first": healthyProbe{}}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{"health": second, "only-second": healthyProbe{}}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if got := first.List(); len(got) != 1 || got[0] != "only-first" {
		t.Fatalf("first=%v", got)
	}
	if got := second.List(); len(got) != 1 || got[0] != "only-second" {
		t.Fatalf("second=%v", got)
	}
	if _, err := first.Check(context.Background(), "only-second"); err == nil {
		t.Fatal("first service found remote module")
	}
}

type healthyProbe struct{}

func (healthyProbe) HealthCheck(context.Context) error { return nil }

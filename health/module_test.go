package health

import (
	"context"
	"errors"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"sync/atomic"
	"testing"
)

type probe struct {
	calls atomic.Int32
	err   error
}

func (p *probe) HealthCheck(context.Context) error { p.calls.Add(1); return p.err }

type plain struct{}

func TestSetupDiscoversRegisteredKeysWithoutChecking(t *testing.T) {
	wantErr := errors.New("down")
	good, bad := &probe{}, &probe{err: wantErr}
	checks, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]core.Module{"z-good": good, "a-bad": bad, "plain": plain{}, "health": checks}
	if err := core.RunLattice(context.Background(), modules, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	names := checks.List()
	if len(names) != 2 || names[0] != "a-bad" || names[1] != "z-good" {
		t.Fatalf("names=%v", names)
	}
	if good.calls.Load()+bad.calls.Load() != 0 {
		t.Fatal("setup executed a check")
	}
}

func TestNegativeTimeoutRejected(t *testing.T) {
	if _, err := New(Config{Timeout: -1}); err == nil {
		t.Fatal("expected negative timeout error")
	}
}

func TestListReturnsSortedOwnedSliceAndCheckAllReturnsOwnedMap(t *testing.T) {
	checks, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"z": &probe{}, "a": &probe{}, "health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	names := checks.List()
	if len(names) != 2 || names[0] != "a" || names[1] != "z" {
		t.Fatalf("names=%v", names)
	}
	names[0] = "changed"
	if got := checks.List(); got[0] != "a" {
		t.Fatalf("caller mutation changed registry: %v", got)
	}
	results := checks.CheckAll(context.Background())
	delete(results, "a")
	results["unexpected"] = HealthCheckResult{Error: errors.New("caller value")}
	next := checks.CheckAll(context.Background())
	if len(next) != 2 || next["a"].Error != nil || next["z"].Error != nil {
		t.Fatalf("caller mutation changed registry/results: %v", next)
	}
}

func TestCheckAllEmptyRegistry(t *testing.T) {
	checks, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if got := checks.CheckAll(context.Background()); len(got) != 0 {
		t.Fatalf("results=%v", got)
	}
}

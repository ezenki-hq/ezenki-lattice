package http

import (
	"context"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
)

func TestHealthCheckHTTPListenerLifecycle(t *testing.T) {
	m := New(Config{DefaultHost: "127.0.0.1", DefaultPort: 0}).(*module)
	if err := m.HealthCheck(context.Background()); err == nil {
		t.Fatal("before Run reported healthy")
	}
	// Port zero is not a valid configured port; use an explicit free address.
	address := freeAddress(t)
	m = New(Config{Endpoints: map[string]string{"health": address}}).(*module)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- core.RunLattice(ctx, map[string]core.Module{"http": m}, core.RunOnlyStrategy) }()
	waitFor(t, func() bool { return m.healthy.Load() })
	if err := m.HealthCheck(context.Background()); err != nil {
		t.Fatal(err)
	}
	cancel()
	deadline := time.Now().Add(time.Second)
	for m.healthy.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if err := m.HealthCheck(context.Background()); err == nil {
		t.Fatal("shutdown reported healthy")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("HTTP did not stop")
	}
}

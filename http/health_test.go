package http

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/go-chi/chi/v5"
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

func TestHealthCheckHTTPZeroListenersIsUnhealthy(t *testing.T) {
	m := New(Config{Endpoints: map[string]string{}}).(*module)
	if err := m.Run(context.Background(), &core.ModuleManager{}, "http"); err != nil {
		t.Fatal(err)
	}
	if err := m.HealthCheck(context.Background()); err == nil {
		t.Fatal("zero-listener HTTP reported healthy")
	}
}

type blockingHealthRoutes struct {
	entered chan struct{}
	release chan struct{}
}

func (*blockingHealthRoutes) GetEndpointKeys() []string { return []string{"health-test"} }
func (p *blockingHealthRoutes) RegisterRoutes(_ huma.API, router chi.Router) {
	router.Get("/blocked", func(w http.ResponseWriter, _ *http.Request) {
		close(p.entered)
		<-p.release
		w.WriteHeader(http.StatusNoContent)
	})
}

func TestHealthCheckTurnsUnhealthyBeforeHTTPDrainCompletes(t *testing.T) {
	address := freeAddress(t)
	module := New(Config{Endpoints: map[string]string{"health-test": address}}).(*module)
	routes := &blockingHealthRoutes{entered: make(chan struct{}), release: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"http": module, "routes": routes}, core.RunOnlyStrategy)
	}()
	waitFor(t, func() bool { return module.healthy.Load() })
	requestDone := make(chan error, 1)
	go func() {
		response, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + address + "/blocked")
		if err == nil {
			_ = response.Body.Close()
		}
		requestDone <- err
	}()
	select {
	case <-routes.entered:
	case <-time.After(time.Second):
		cancel()
		close(routes.release)
		<-done
		t.Fatal("HTTP handler did not start")
	}
	cancel()
	waitFor(t, func() bool { return !module.healthy.Load() })
	if err := module.HealthCheck(context.Background()); err == nil {
		close(routes.release)
		<-done
		t.Fatal("HTTP remained healthy during graceful drain")
	}
	select {
	case err := <-done:
		close(routes.release)
		t.Fatalf("HTTP stopped before active request was released: %v", err)
	default:
	}
	close(routes.release)
	select {
	case err := <-requestDone:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("request error=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("active request did not finish")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("HTTP did not finish shutdown")
	}
}

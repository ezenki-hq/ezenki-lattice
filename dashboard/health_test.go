package dashboard

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"time"
)

func TestHealthCheckDashboardSetupReadiness(t *testing.T) {
	m := &module{}
	if err := m.HealthCheck(context.Background()); err == nil {
		t.Fatal("uninitialized dashboard reported healthy")
	}
	provider, err := admin.New(admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "health-test", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.admin = provider
	m.ready = true
	m.handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	m.mu.Unlock()
	if err := m.HealthCheck(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.HealthCheck(ctx); err == nil {
		t.Fatal("canceled check reported healthy")
	}
}

func TestHealthCheckDashboardCanceledAndConcurrent(t *testing.T) {
	m := &module{ready: true, handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.HealthCheck(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled health check error=%v", err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 200 {
				_ = m.HealthCheck(context.Background())
			}
		})
	}
	wg.Go(func() {
		for range 200 {
			m.mu.Lock()
			m.ready = !m.ready
			m.mu.Unlock()
		}
	})
	wg.Wait()
}

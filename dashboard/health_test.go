package dashboard

import (
	"context"
	"net/http"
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

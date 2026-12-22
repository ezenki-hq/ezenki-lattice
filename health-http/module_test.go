package healthhttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/health"
	"github.com/go-chi/chi/v5"
)

type fakeCheck struct{ err error }

func (f fakeCheck) HealthCheck(context.Context) error { return f.err }

func setup(t *testing.T, enable bool, err error) (*module, *health.Module) {
	t.Helper()
	h, _ := health.New(health.Config{})
	route, e := New(Config{EnableModuleEndpoint: enable})
	if e != nil {
		t.Fatal(e)
	}
	if e := core.RunLattice(context.Background(), map[string]core.Module{"health": h, "http-health": route, "probe": fakeCheck{err}}, core.InitializeOnlyStrategy); e != nil {
		t.Fatal(e)
	}
	return route.(*module), &h
}
func TestIndividualRouteDisabledAtStartup(t *testing.T) {
	m, _ := setup(t, false, nil)
	r := chi.NewRouter()
	m.RegisterRoutes(nil, r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health/probe", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("status=%d", w.Code)
	}
}
func TestAggregateAndIndividualGET(t *testing.T) {
	m, _ := setup(t, true, nil)
	r := chi.NewRouter()
	m.RegisterRoutes(nil, r)
	for _, path := range []string{"/health", "/health/probe"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK || w.Body.String() != "healthy" {
			t.Fatalf("%s: %d %q", path, w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health/missing", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown status=%d", w.Code)
	}
}

func TestUnhealthyResponsesHideErrors(t *testing.T) {
	secret := errors.New("database password leaked")
	for _, path := range []string{"/health", "/health/probe"} {
		m, _ := setup(t, true, secret)
		r := chi.NewRouter()
		m.RegisterRoutes(nil, r)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusServiceUnavailable || w.Body.String() != "unhealthy" {
			t.Fatalf("%s: status=%d body=%q", path, w.Code, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing no-store header")
		}
		if w.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Fatalf("content type=%q", w.Header().Get("Content-Type"))
		}
		if strings.Contains(w.Body.String(), secret.Error()) {
			t.Fatal("internal error leaked")
		}
	}
}

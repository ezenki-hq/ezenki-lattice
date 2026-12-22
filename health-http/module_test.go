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

func TestConfigSnapshotAndEndpointKeyValidation(t *testing.T) {
	keys := []string{"public"}
	config := Config{EndpointKeys: keys}
	routes, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	keys[0] = "mutated"
	config.EnableModuleEndpoint = true
	config.EndpointKeys[0] = "also-mutated"
	first := routes.GetEndpointKeys()
	if len(first) != 1 || first[0] != "public" {
		t.Fatalf("endpoint key snapshot=%v", first)
	}
	first[0] = "caller-mutated"
	if got := routes.GetEndpointKeys(); len(got) != 1 || got[0] != "public" {
		t.Fatalf("endpoint getter leaked slice: %v", got)
	}
	for _, invalid := range [][]string{{""}, {"  "}, {"same", "same"}} {
		if _, err := New(Config{EndpointKeys: invalid}); err == nil {
			t.Errorf("EndpointKeys %q accepted", invalid)
		}
	}
	m, _ := routes.(*module)
	router := chi.NewRouter()
	m.RegisterRoutes(nil, router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health/module", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("mutating input config enabled route: status=%d", response.Code)
	}
}

func TestSetupSelectsConfiguredHealthProviderAndRejectsAmbiguity(t *testing.T) {
	first, _ := health.New(health.Config{})
	second, _ := health.New(health.Config{})
	routes, _ := New(Config{HealthModuleKey: "health-second"})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"health-first": first, "health-second": second, "health-http": routes}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if routes.(*module).checks != second {
		t.Fatal("configured Health provider was not selected")
	}
	for _, test := range []struct {
		name    string
		modules map[string]core.Module
		config  Config
	}{
		{name: "ambiguous", modules: map[string]core.Module{"one": first, "two": second}},
		{name: "missing configured", modules: map[string]core.Module{"one": first}, config: Config{HealthModuleKey: "missing"}},
		{name: "wrong type", modules: map[string]core.Module{"plain": plainModule{}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate, err := New(test.config)
			if err != nil {
				t.Fatal(err)
			}
			test.modules["health-http"] = candidate
			if err := core.RunLattice(context.Background(), test.modules, core.InitializeOnlyStrategy); err == nil {
				t.Fatal("invalid Health provider selection succeeded")
			}
		})
	}
}

type plainModule struct{}

func (plainModule) Setup(context.Context, *core.ModuleManager, string) ([]string, error) {
	return nil, nil
}
func (plainModule) Run(context.Context, *core.ModuleManager, string) error { return nil }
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
	if w.Code != http.StatusNotFound || w.Body.String() != "not found" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unknown status=%d body=%q cache=%q", w.Code, w.Body.String(), w.Header().Get("Cache-Control"))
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

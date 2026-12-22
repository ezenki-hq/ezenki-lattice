package healthhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/health"
	"github.com/go-chi/chi/v5"
)

type countedCheck struct {
	calls int
	err   error
}

func (p *countedCheck) HealthCheck(context.Context) error {
	p.calls++
	return p.err
}

func TestAggregateEmptyRegistryAndGETOnly(t *testing.T) {
	checks, _ := health.New(health.Config{})
	routes, _ := New(Config{EnableModuleEndpoint: true})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"health": checks, "health-http": routes}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	routes.RegisterRoutes(nil, router)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(method, "/health", nil))
		if method == http.MethodGet {
			if response.Code != http.StatusOK || response.Body.String() != "healthy" {
				t.Fatalf("GET empty aggregate status=%d body=%q", response.Code, response.Body.String())
			}
		} else if response.Code != http.StatusMethodNotAllowed {
			t.Fatalf("POST /health status=%d", response.Code)
		}
	}
}

func TestIndividualRouteUsesExactEncodedChiModuleName(t *testing.T) {
	names := []string{"space name", "café", "literal%2F", "slash/name"}
	probes := make(map[string]*countedCheck, len(names))
	modules := map[string]core.Module{}
	for _, name := range names {
		probe := &countedCheck{}
		probes[name] = probe
		modules[name] = probe
	}
	checks, _ := health.New(health.Config{})
	routes, _ := New(Config{EnableModuleEndpoint: true})
	modules["health"] = checks
	modules["health-http"] = routes
	if err := core.RunLattice(context.Background(), modules, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	routes.RegisterRoutes(nil, router)
	for _, name := range names {
		before := make(map[string]int, len(probes))
		for key, probe := range probes {
			before[key] = probe.calls
		}
		path := "/health/" + url.PathEscape(name)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || response.Body.String() != "healthy" {
			t.Fatalf("name %q path %q status=%d body=%q", name, path, response.Code, response.Body.String())
		}
		for key, probe := range probes {
			want := before[key]
			if key == name {
				want++
			}
			if probe.calls != want {
				t.Fatalf("request for %q called %q %d times, want %d", name, key, probe.calls, want)
			}
		}
	}
}

func TestAggregateLogsEachResultWithLevelAndFields(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug}))
	checks, _ := health.New(health.Config{})
	good := &countedCheck{}
	bad := &countedCheck{err: errors.New("sensitive failure")}
	routes, _ := New(Config{Logger: logger})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"health": checks, "health-http": routes, "good": good, "bad": bad}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	routes.RegisterRoutes(nil, router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%q", response.Code, response.Body.String())
	}
	decoder := json.NewDecoder(strings.NewReader(output.String()))
	seen := make(map[string]map[string]any)
	for {
		var record map[string]any
		if err := decoder.Decode(&record); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		seen[record["module"].(string)] = record
	}
	if len(seen) != 2 {
		t.Fatalf("logged records=%v", seen)
	}
	if record := seen["good"]; record["level"] != "DEBUG" || record["duration"] == nil || record["error"] != nil {
		t.Fatalf("success log=%v", record)
	}
	if record := seen["bad"]; record["level"] != "ERROR" || record["duration"] == nil || record["error"] != "sensitive failure" {
		t.Fatalf("failure log=%v", record)
	}
}

type failingLookup struct{ health.HealthCheckProvider }

func (f failingLookup) Check(context.Context, string) (health.HealthCheckResult, error) {
	return health.HealthCheckResult{}, errors.New("internal lookup failure")
}

func TestUnexpectedIndividualLookupErrorIsGeneric(t *testing.T) {
	routes, _ := New(Config{EnableModuleEndpoint: true})
	configured := routes.(*module)
	configured.checks = failingLookup{}
	router := chi.NewRouter()
	configured.RegisterRoutes(nil, router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health/anything", nil))
	if response.Code != http.StatusInternalServerError || response.Body.String() != "unhealthy" {
		t.Fatalf("status=%d body=%q", response.Code, response.Body.String())
	}
}

type requestContextKey struct{}

type contextCapture struct{ got chan any }

func (p *contextCapture) HealthCheck(ctx context.Context) error {
	p.got <- ctx.Value(requestContextKey{})
	return nil
}

func TestHealthRoutesPropagateRequestContext(t *testing.T) {
	probe := &contextCapture{got: make(chan any, 2)}
	checks, _ := health.New(health.Config{})
	routes, _ := New(Config{EnableModuleEndpoint: true})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"health": checks, "health-http": routes, "probe": probe}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	routes.RegisterRoutes(nil, router)
	for _, path := range []string{"/health", "/health/probe"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request = request.WithContext(context.WithValue(request.Context(), requestContextKey{}, "request-local"))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s status=%d", path, response.Code)
		}
		if got := <-probe.got; got != "request-local" {
			t.Fatalf("%s context value=%v", path, got)
		}
	}
}

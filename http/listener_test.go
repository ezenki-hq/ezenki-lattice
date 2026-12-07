package http

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
)

type apiInput struct{}
type apiOutput struct {
	Body apiBody `body:""`
}
type apiBody struct {
	Value string `json:"value"`
}
type alphaOutput struct {
	Body alphaBody `body:""`
}
type alphaBody struct {
	Value string `json:"value"`
}
type betaOutput struct {
	Body betaBody `body:""`
}
type betaBody struct {
	Value string `json:"value"`
}

type routes struct {
	key   string
	calls int
}

func (p *routes) GetEndpointKeys() []string { return []string{p.key} }
func (p *routes) RegisterRoutes(api huma.API, router chi.Router) {
	p.calls++
	if p.key == "alpha" {
		huma.Get(api, "/"+p.key, func(context.Context, *apiInput) (*alphaOutput, error) {
			return &alphaOutput{Body: alphaBody{Value: p.key}}, nil
		})
	} else if p.key == "beta" {
		huma.Get(api, "/"+p.key, func(context.Context, *apiInput) (*betaOutput, error) {
			return &betaOutput{Body: betaBody{Value: p.key}}, nil
		})
	} else {
		huma.Get(api, "/"+p.key, func(context.Context, *apiInput) (*apiOutput, error) {
			return &apiOutput{Body: apiBody{Value: p.key}}, nil
		})
	}
	router.Get("/plain-"+p.key, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, p.key) })
}

func response(t *testing.T, server *http.Server, path string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	server.Handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	return recorder
}

func TestListenerRoutesAndOpenAPI(t *testing.T) {
	a := &routes{key: "alpha"}
	b := &routes{key: "beta"}
	first := newServer(listenerPlan{address: "one", providers: []providerRegistration{{key: "a", provider: a}}})
	second := newServer(listenerPlan{address: "two", providers: []providerRegistration{{key: "b", provider: b}}})
	if a.calls != 1 || b.calls != 1 {
		t.Fatalf("register calls = %d, %d", a.calls, b.calls)
	}
	if got := response(t, first, "/alpha"); got.Code >= 400 {
		t.Fatalf("first typed route: %d %s", got.Code, got.Body)
	}
	if got := response(t, first, "/plain-alpha"); got.Code != http.StatusOK {
		t.Fatalf("first chi route: %d", got.Code)
	}
	if got := response(t, first, "/beta"); got.Code != http.StatusNotFound {
		t.Fatalf("cross route: %d", got.Code)
	}
	if got := response(t, second, "/alpha"); got.Code != http.StatusNotFound {
		t.Fatalf("cross route: %d", got.Code)
	}
	var firstSpec, secondSpec map[string]any
	if err := json.Unmarshal(response(t, first, "/openapi.json").Body.Bytes(), &firstSpec); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(response(t, second, "/openapi.json").Body.Bytes(), &secondSpec); err != nil {
		t.Fatal(err)
	}
	firstPaths := firstSpec["paths"].(map[string]any)
	secondPaths := secondSpec["paths"].(map[string]any)
	if firstPaths["/alpha"] == nil || firstPaths["/beta"] != nil || firstPaths["/plain-alpha"] != nil {
		t.Fatalf("first paths: %v", firstPaths)
	}
	if secondPaths["/beta"] == nil || secondPaths["/alpha"] != nil {
		t.Fatalf("second paths: %v", secondPaths)
	}
	firstSchemas := firstSpec["components"].(map[string]any)["schemas"].(map[string]any)
	secondSchemas := secondSpec["components"].(map[string]any)["schemas"].(map[string]any)
	if firstSchemas["AlphaBody"] == nil || firstSchemas["BetaBody"] != nil || secondSchemas["BetaBody"] == nil || secondSchemas["AlphaBody"] != nil {
		t.Fatalf("schema isolation: %v %v", firstSchemas, secondSchemas)
	}
	unused := newServer(listenerPlan{address: "unused"})
	var unusedSpec map[string]any
	if err := json.Unmarshal(response(t, unused, "/openapi.json").Body.Bytes(), &unusedSpec); err != nil {
		t.Fatal(err)
	}
	if paths, ok := unusedSpec["paths"].(map[string]any); ok && len(paths) != 0 {
		t.Fatalf("unused listener paths %v", paths)
	}
}

func TestListenerHumaSettings(t *testing.T) {
	server := newServer(listenerPlan{address: "one", config: ListenerConfig{ConfigureHuma: func(config *huma.Config) {
		config.Info.Title = "Custom API"
		config.Info.Version = "2"
		config.OpenAPIPath = "/spec"
		config.DocsPath = "/reference"
		config.SchemasPath = "/json-schemas"
	}}})
	var spec map[string]any
	if err := json.Unmarshal(response(t, server, "/spec.json").Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	if spec["info"].(map[string]any)["title"] != "Custom API" || spec["info"].(map[string]any)["version"] != "2" {
		t.Fatalf("info %v", spec["info"])
	}
	if response(t, server, "/reference").Code != 200 || response(t, server, "/json-schemas/Unknown").Code != 200 || response(t, server, "/openapi.json").Code != 404 || response(t, server, "/docs").Code != 404 {
		t.Fatal("configured documentation paths were not respected")
	}
	defaultSchema := newServer(listenerPlan{address: "default", providers: []providerRegistration{{provider: &routes{key: "alpha"}}}})
	if response(t, defaultSchema, "/schemas/AlphaBody.json").Code != 200 {
		t.Fatal("default schema route was not served")
	}
	calls := 0
	customize := func(config *huma.Config) { calls++; config.Info.Title = fmt.Sprintf("Listener %d", calls) }
	first := newServer(listenerPlan{address: "first", config: ListenerConfig{ConfigureHuma: customize}})
	second := newServer(listenerPlan{address: "second", config: ListenerConfig{ConfigureHuma: customize}})
	var firstCustom, secondCustom map[string]any
	_ = json.Unmarshal(response(t, first, "/openapi.json").Body.Bytes(), &firstCustom)
	_ = json.Unmarshal(response(t, second, "/openapi.json").Body.Bytes(), &secondCustom)
	if calls != 2 || firstCustom["info"].(map[string]any)["title"] == secondCustom["info"].(map[string]any)["title"] {
		t.Fatal("Huma config was shared across listeners")
	}

	disabled := newServer(listenerPlan{address: "disabled", config: ListenerConfig{ConfigureHuma: func(config *huma.Config) { config.OpenAPIPath = ""; config.DocsPath = ""; config.SchemasPath = "" }}})
	for _, path := range []string{"/openapi.json", "/docs", "/schemas/Anything"} {
		if response(t, disabled, path).Code != 404 {
			t.Fatalf("%s should be disabled", path)
		}
	}
}

func TestListenerServerSettings(t *testing.T) {
	config := ListenerConfig{ReadTimeout: time.Second, ReadHeaderTimeout: 2 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 4 * time.Second, MaxHeaderBytes: 1234}
	server := newServer(listenerPlan{address: "test", config: config})
	if server.ReadTimeout != config.ReadTimeout || server.ReadHeaderTimeout != config.ReadHeaderTimeout || server.WriteTimeout != config.WriteTimeout || server.IdleTimeout != config.IdleTimeout || server.MaxHeaderBytes != config.MaxHeaderBytes {
		t.Fatalf("server settings: %+v", server)
	}
}

func TestListenerMiddleware(t *testing.T) {
	var mu sync.Mutex
	var order []string
	middleware := func(name string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				order = append(order, name)
				mu.Unlock()
				next.ServeHTTP(w, r)
			})
		}
	}
	p := &routes{key: "alpha"}
	server := newServer(listenerPlan{address: "one", config: ListenerConfig{Middleware: []func(http.Handler) http.Handler{middleware("first"), middleware("second")}}, providers: []providerRegistration{{provider: p}}})
	for _, path := range []string{"/plain-alpha", "/alpha", "/openapi.json", "/docs"} {
		response(t, server, path)
	}
	want := "first,second,first,second,first,second,first,second"
	if strings.Join(order, ",") != want {
		t.Fatalf("middleware order %v", order)
	}
	other := newServer(listenerPlan{address: "other", config: ListenerConfig{Middleware: []func(http.Handler) http.Handler{middleware("other")}}})
	response(t, other, "/plain-alpha")
	if order[len(order)-1] != "other" {
		t.Fatalf("middleware leaked across listeners: %v", order)
	}
}

func TestProviderRegistrationAcrossListeners(t *testing.T) {
	provider := &multiEndpointProvider{routes: &routes{key: "shared"}, keys: []string{"first", "alias", "second"}}
	plans, err := resolveListeners(Config{Endpoints: map[string]string{"first": ":1", "alias": ":1", "second": ":2"}}, map[string]HTTPRouteProvider{"shared": provider})
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 2 {
		t.Fatalf("plans %d", len(plans))
	}
	first, second := newServer(plans[0]), newServer(plans[1])
	if provider.routes.calls != 2 {
		t.Fatalf("registered %d times", provider.routes.calls)
	}
	if response(t, first, "/shared").Code >= 400 || response(t, second, "/shared").Code >= 400 {
		t.Fatal("shared routes missing")
	}
	var firstSpec, secondSpec map[string]any
	_ = json.Unmarshal(response(t, first, "/openapi.json").Body.Bytes(), &firstSpec)
	_ = json.Unmarshal(response(t, second, "/openapi.json").Body.Bytes(), &secondSpec)
	firstSchemas := firstSpec["components"].(map[string]any)["schemas"].(map[string]any)
	secondSchemas := secondSpec["components"].(map[string]any)["schemas"].(map[string]any)
	if len(firstSchemas) == 0 || len(secondSchemas) == 0 {
		t.Fatalf("missing schemas %v %v", firstSchemas, secondSchemas)
	}
}

type multiEndpointProvider struct {
	routes *routes
	keys   []string
}

func (p *multiEndpointProvider) GetEndpointKeys() []string { return p.keys }
func (p *multiEndpointProvider) RegisterRoutes(api huma.API, router chi.Router) {
	p.routes.RegisterRoutes(api, router)
}

func TestConcurrentOpenAPIRequests(t *testing.T) {
	server := newServer(listenerPlan{address: "one", providers: []providerRegistration{{provider: &routes{key: "alpha"}}}})
	var workers sync.WaitGroup
	for i := 0; i < 24; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for _, path := range []string{"/openapi.json", "/openapi.yaml", "/openapi-3.0.json", "/openapi-3.0.yaml"} {
				if got := response(t, server, path); got.Code != 200 {
					t.Errorf("%s: %d", path, got.Code)
				}
			}
		}()
	}
	workers.Wait()
}

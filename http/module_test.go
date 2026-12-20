package http

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/go-chi/chi/v5"
)

type testProvider struct {
	keys          []string
	calls         int
	registerCalls int
}

func (p *testProvider) GetEndpointKeys() []string {
	p.calls++
	return p.keys
}

func (p *testProvider) RegisterRoutes(_ huma.API, _ chi.Router) { p.registerCalls++ }
func (*testProvider) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

func TestResolveListeners(t *testing.T) {
	provider := &testProvider{keys: []string{"one", "alias", "two"}}
	plans, err := resolveListeners(Config{DefaultPort: 0}, map[string]HTTPRouteProvider{"provider": provider})
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0].address != ":8080" || provider.calls != 0 {
		t.Fatalf("plans=%+v calls=%d", plans, provider.calls)
	}

	plans, err = resolveListeners(Config{DefaultHost: "::1", DefaultPort: 9000, Listeners: map[string]ListenerConfig{"[::1]:9000": {ReadTimeout: time.Second}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0].address != "[::1]:9000" || plans[0].config.ReadTimeout != time.Second {
		t.Fatalf("plans=%+v", plans)
	}

	one := &testProvider{keys: []string{"one", "alias", "one"}}
	two := &testProvider{keys: []string{"two"}}
	empty := &testProvider{}
	config := Config{DefaultPort: 99, DefaultHost: "ignored", Endpoints: map[string]string{"one": ":0", "alias": ":0", "two": ":1"}}
	plans, err = resolveListeners(config, map[string]HTTPRouteProvider{"one-provider": one, "two-provider": two, "empty": empty})
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 2 {
		t.Fatalf("got %d plans", len(plans))
	}
	if got := providerNames(plans[0]); !reflect.DeepEqual(got, []string{"one-provider"}) {
		t.Fatalf("first providers=%v", got)
	}
	if got := providerNames(plans[1]); !reflect.DeepEqual(got, []string{"two-provider"}) {
		t.Fatalf("second providers=%v", got)
	}

	plans, err = resolveListeners(Config{Endpoints: map[string]string{}}, nil)
	if err != nil || len(plans) != 0 {
		t.Fatalf("plans=%v err=%v", plans, err)
	}
}

func TestResolveListenerDependenciesUsesRegisteredProviderKeys(t *testing.T) {
	provider := &testProvider{keys: []string{"public-api"}}
	deps, err := resolveListenerDependencies(Config{Endpoints: map[string]string{"public-api": "127.0.0.1:0"}}, map[string]HTTPRouteProvider{"custom-routes": provider})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(deps, []string{"custom-routes"}) {
		t.Fatalf("dependencies=%v", deps)
	}
	if provider.registerCalls != 0 {
		t.Fatal("Setup registered routes before Run")
	}
	if _, err := resolveListenerDependencies(Config{Endpoints: map[string]string{"missing": "127.0.0.1:0"}}, map[string]HTTPRouteProvider{"custom-routes": provider}); err == nil {
		t.Fatal("unknown endpoint accepted")
	}
}

func TestInvalidListenerConfiguration(t *testing.T) {
	for _, port := range []int{-1, 65536} {
		if _, err := resolveListeners(Config{DefaultPort: port}, nil); err == nil {
			t.Errorf("port %d accepted", port)
		}
	}
	for _, tc := range []struct {
		name      string
		config    Config
		providers map[string]HTTPRouteProvider
	}{
		{"unknown", Config{Endpoints: map[string]string{"known": ":1"}}, map[string]HTTPRouteProvider{"route-key": &testProvider{keys: []string{"bad"}}}},
		{"unknown-empty-map", Config{Endpoints: map[string]string{}}, map[string]HTTPRouteProvider{"route-key": &testProvider{keys: []string{"bad"}}}},
		{"empty-address", Config{Endpoints: map[string]string{"bad": ""}}, map[string]HTTPRouteProvider{"route-key": &testProvider{keys: []string{"bad"}}}},
		{"negative-shutdown", Config{Endpoints: map[string]string{"bad": ":1"}, Listeners: map[string]ListenerConfig{":1": {ShutdownTimeout: -time.Second}}}, map[string]HTTPRouteProvider{"route-key": &testProvider{keys: []string{"bad"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := resolveListeners(tc.config, tc.providers); err == nil {
				t.Fatal("expected configuration error")
			}
		})
	}
}

func providerNames(plan listenerPlan) []string {
	keys := make([]string, len(plan.providers))
	for index, provider := range plan.providers {
		keys[index] = provider.key
	}
	return keys
}

func TestNewCopiesConfiguration(t *testing.T) {
	middleware := func(next http.Handler) http.Handler { return next }
	endpoints := map[string]string{"api": "127.0.0.1:9000"}
	listeners := map[string]ListenerConfig{"127.0.0.1:9000": {Middleware: []func(http.Handler) http.Handler{middleware}}}
	module := New(Config{Endpoints: endpoints, Listeners: listeners}).(*module)
	endpoints["api"] = "changed"
	listeners["127.0.0.1:9000"] = ListenerConfig{}
	listenerConfig := listeners["127.0.0.1:9000"]
	listenerConfig.Middleware = append(listenerConfig.Middleware, middleware)
	listeners["127.0.0.1:9000"] = listenerConfig
	if module.config.Endpoints["api"] != "127.0.0.1:9000" || len(module.config.Listeners["127.0.0.1:9000"].Middleware) != 1 {
		t.Fatal("constructor retained caller-owned maps or slices")
	}
}

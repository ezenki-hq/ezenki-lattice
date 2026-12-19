package dashboard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/go-chi/chi/v5"
)

type stubAdmin struct {
	admin.AdminProvider
	admin.AdminSearchProvider
}

func (stubAdmin) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

type missingSearchAdmin struct{ admin.AdminProvider }

func (missingSearchAdmin) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

type componentModule struct{ components []Component }

func (m componentModule) GetDashboardComponents() []Component { return m.components }
func (componentModule) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

type testComponent struct {
	id       string
	nav      []NavigationEntry
	route    func()
	register func(chi.Router)
}

func (c *testComponent) ID() string                    { return c.id }
func (c *testComponent) Navigation() []NavigationEntry { return c.nav }
func (c *testComponent) RegisterRoutes(router chi.Router, _ *ComponentContext) error {
	if c.route != nil {
		c.route()
	}
	if c.register != nil {
		c.register(router)
	}
	return nil
}

func dashboardModules(dashboard Module, adminModule any, provider componentModule) map[string]core.Module {
	return map[string]core.Module{"dashboard": dashboard, "admin": adminModule.(core.Module), "provider": provider}
}

func TestSetupDiscoversMultipleComponents(t *testing.T) {
	first, second := &testComponent{id: "reports"}, &testComponent{id: "tools"}
	called := 0
	first.route = func() { called++ }
	second.route = func() { called++ }
	m, err := New(Config{CSRFKey: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	if err := core.RunLattice(ctx, dashboardModules(m, stubAdmin{}, componentModule{components: []Component{first, second}})); err != nil {
		t.Fatal(err)
	}
	if called != 2 {
		t.Fatalf("component route registrations=%d, want 2", called)
	}
}

func TestDashboardRegistersPreparedRoutesOnMultipleHosts(t *testing.T) {
	registered := 0
	component := &testComponent{id: "reports", nav: []NavigationEntry{{ID: "items", Label: "Items", Path: "items"}}, register: func(r chi.Router) {
		registered++
		r.Get("/items", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	}}
	m, err := New(Config{BasePath: "/ops/lattice", EndpointKeys: []string{"public", "internal"}, CSRFKey: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond*5)
	defer cancel()
	if err := core.RunLattice(ctx, dashboardModules(m, stubAdmin{}, componentModule{components: []Component{component}})); err != nil {
		t.Fatal(err)
	}
	if registered != 1 {
		t.Fatalf("component registered %d times", registered)
	}
	for _, host := range []*chi.Mux{chi.NewRouter(), chi.NewRouter()} {
		m.RegisterRoutes(nil, host)
		response := httptest.NewRecorder()
		host.ServeHTTP(response, httptest.NewRequest("GET", "/ops/lattice/components/reports/items", nil))
		if response.Code != http.StatusNoContent {
			t.Fatalf("host route status=%d body=%s", response.Code, response.Body.String())
		}
	}
}

func TestSetupRejectsMissingOrDuplicateComponents(t *testing.T) {
	for _, tc := range []struct {
		name       string
		components []Component
		admin      any
	}{
		{name: "missing admin", components: []Component{&testComponent{id: "reports"}}},
		{name: "duplicate id", admin: stubAdmin{}, components: []Component{&testComponent{id: "reports"}, &testComponent{id: "reports"}}},
		{name: "reserved id", admin: stubAdmin{}, components: []Component{&testComponent{id: "admins"}}},
		{name: "invalid id", admin: stubAdmin{}, components: []Component{&testComponent{id: "../reports"}}},
		{name: "missing search", admin: missingSearchAdmin{}, components: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := New(Config{CSRFKey: make([]byte, 32)})
			if err != nil {
				t.Fatal(err)
			}
			modules := map[string]core.Module{"dashboard": m, "provider": componentModule{tc.components}}
			if tc.admin != nil {
				modules["admin"] = tc.admin.(core.Module)
			}
			err = core.RunLattice(context.Background(), modules)
			if err == nil {
				t.Fatal("invalid component setup succeeded")
			}
		})
	}
}

func TestSetupSelectsAdminProvider(t *testing.T) {
	first := stubAdmin{}
	second := stubAdmin{}
	for _, tc := range []struct {
		name    string
		config  Config
		admins  map[string]core.Module
		wantErr bool
	}{
		{name: "ambiguous requires key", admins: map[string]core.Module{"admin-one": first, "admin-two": second}, wantErr: true},
		{name: "explicit key selects", config: Config{AdminModuleKey: "admin-two"}, admins: map[string]core.Module{"admin-one": first, "admin-two": second}},
		{name: "unknown configured key", config: Config{AdminModuleKey: "missing"}, admins: map[string]core.Module{"admin-one": first}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := tc.config
			cfg.CSRFKey = make([]byte, 32)
			m, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			modules := map[string]core.Module{"dashboard": m, "provider": componentModule{}}
			for key, value := range tc.admins {
				modules[key] = value
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
			defer cancel()
			err = core.RunLattice(ctx, modules)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error=%v wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestSetupRejectsConflictingRoutesAndInvalidNavigation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		component *testComponent
	}{
		{name: "duplicate route", component: &testComponent{id: "reports", register: func(r chi.Router) {
			r.Get("/items", func(http.ResponseWriter, *http.Request) {})
			r.Get("/items", func(http.ResponseWriter, *http.Request) {})
		}}},
		{name: "equivalent params", component: &testComponent{id: "reports", register: func(r chi.Router) {
			r.Get("/{id}", func(http.ResponseWriter, *http.Request) {})
			r.Get("/{name}", func(http.ResponseWriter, *http.Request) {})
		}}},
		{name: "navigation missing", component: &testComponent{id: "reports", nav: []NavigationEntry{{ID: "home", Label: "Home", Path: "missing"}}}},
		{name: "duplicate nav", component: &testComponent{id: "reports", nav: []NavigationEntry{{ID: "home", Label: "Home"}, {ID: "home", Label: "Again"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := New(Config{CSRFKey: make([]byte, 32)})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
			defer cancel()
			err = core.RunLattice(ctx, dashboardModules(m, stubAdmin{}, componentModule{components: []Component{tc.component}}))
			if err == nil {
				t.Fatal("invalid route or navigation accepted")
			}
		})
	}
}

func TestRegisterRoutesBeforeSetupIsUnavailable(t *testing.T) {
	m, err := New(Config{CSRFKey: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	m.RegisterRoutes(nil, router)
	r := httptest.NewRecorder()
	router.ServeHTTP(r, httptest.NewRequest("GET", "/admin/overview", nil))
	if r.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d", r.Code)
	}
}

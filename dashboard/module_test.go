package dashboard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"testing/fstest"
)

type stubAdmin struct {
	admin.AdminProvider
	admin.AdminSearchProvider
}

func runModuleSetup(modules map[string]core.Module) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	modules["test-stop"] = stopAfterSetup{cancel: cancel}
	return core.RunLattice(ctx, modules)
}

func (stubAdmin) ValidateToken(_ context.Context, token string) (admin.TokenClaims, error) {
	if token != "valid" {
		return admin.TokenClaims{}, admin.ErrInvalidToken
	}
	return admin.TokenClaims{RegisteredClaims: jwt.RegisteredClaims{Subject: "test-admin", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}, nil
}
func (stubAdmin) GetAdmin(context.Context, string) (admin.Admin, error) {
	return admin.Admin{ID: "test-admin", Name: "Test Admin", Email: "test@example.com", Active: true}, nil
}
func (stubAdmin) HasPermission(context.Context, string, string) (bool, error) { return true, nil }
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

type widgetTestComponent struct {
	*testComponent
	widgets []Widget
}

func (c *widgetTestComponent) DashboardWidgets() []Widget { return c.widgets }

type testComponent struct {
	id              string
	nav             []NavigationEntry
	route           func()
	register        func(chi.Router)
	registerContext func(chi.Router, *ComponentContext)
	resources       *Resources
	context         *ComponentContext
}

func (c *testComponent) ID() string                    { return c.id }
func (c *testComponent) Navigation() []NavigationEntry { return c.nav }
func (c *testComponent) DashboardResources() Resources {
	if c.resources == nil {
		return Resources{}
	}
	return *c.resources
}
func (c *testComponent) RegisterRoutes(router chi.Router, ctx *ComponentContext) error {
	c.context = ctx
	if c.route != nil {
		c.route()
	}
	if c.register != nil {
		c.register(router)
	}
	if c.registerContext != nil {
		c.registerContext(router, ctx)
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
	if err := runModuleSetup(dashboardModules(m, stubAdmin{}, componentModule{components: []Component{first, second}})); err != nil {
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
	if err := runModuleSetup(dashboardModules(m, stubAdmin{}, componentModule{components: []Component{component}})); err != nil {
		t.Fatal(err)
	}
	if registered != 1 {
		t.Fatalf("component registered %d times", registered)
	}
	for _, host := range []*chi.Mux{chi.NewRouter(), chi.NewRouter()} {
		m.RegisterRoutes(nil, host)
		response := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/ops/lattice/components/reports/items", nil)
		req.AddCookie(m.(*module).newAuthCookie("valid", time.Now().Add(time.Hour)))
		host.ServeHTTP(response, req)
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
			err = runModuleSetup(modules)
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
		{name: "duplicate route through returned group", component: &testComponent{id: "reports", register: func(r chi.Router) {
			group := r.Group(func(chi.Router) {})
			group.Get("/{id}", func(http.ResponseWriter, *http.Request) {})
			group.Get("/{name}", func(http.ResponseWriter, *http.Request) {})
		}}},
		{name: "duplicate route through returned route", component: &testComponent{id: "reports", register: func(r chi.Router) {
			nested := r.Route("/nested", func(chi.Router) {})
			nested.Get("/{id}", func(http.ResponseWriter, *http.Request) {})
			nested.Get("/{name}", func(http.ResponseWriter, *http.Request) {})
		}}},
		{name: "Handle before method route", component: &testComponent{id: "reports", register: func(r chi.Router) {
			r.Handle("/items", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			r.Get("/items", func(http.ResponseWriter, *http.Request) {})
		}}},
		{name: "Handle after method route", component: &testComponent{id: "reports", register: func(r chi.Router) {
			r.Get("/items", func(http.ResponseWriter, *http.Request) {})
			r.Handle("/items", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		}}},
		{name: "mounted subtree overlaps child", component: &testComponent{id: "reports", register: func(r chi.Router) {
			r.Mount("/nested", http.NotFoundHandler())
			r.Get("/nested/items", func(http.ResponseWriter, *http.Request) {})
		}}},
		{name: "root mount overlaps child", component: &testComponent{id: "reports", register: func(r chi.Router) {
			r.Mount("/", http.NotFoundHandler())
			r.Get("/items", func(http.ResponseWriter, *http.Request) {})
		}}},
		{name: "navigation missing", component: &testComponent{id: "reports", nav: []NavigationEntry{{ID: "home", Label: "Home", Path: "missing"}}}},
		{name: "duplicate nav", component: &testComponent{id: "reports", nav: []NavigationEntry{{ID: "home", Label: "Home"}, {ID: "home", Label: "Again"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := New(Config{CSRFKey: make([]byte, 32)})
			if err != nil {
				t.Fatal(err)
			}
			err = runModuleSetup(dashboardModules(m, stubAdmin{}, componentModule{components: []Component{tc.component}}))
			if err == nil {
				t.Fatal("invalid route or navigation accepted")
			}
		})
	}
}

func TestSetupAllowsMethodSpecificRoutesOnSamePath(t *testing.T) {
	component := &testComponent{id: "reports", register: func(r chi.Router) {
		r.Get("/items", func(http.ResponseWriter, *http.Request) {})
		r.Post("/items", func(http.ResponseWriter, *http.Request) {})
	}}
	m, err := New(Config{CSRFKey: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	if err := runModuleSetup(dashboardModules(m, stubAdmin{}, componentModule{components: []Component{component}})); err != nil {
		t.Fatalf("method-specific routes should coexist: %v", err)
	}
}

func TestSetupScopesWidgetIDsToTheirComponent(t *testing.T) {
	loader := func(context.Context) (WidgetContent, error) { return WidgetContent{}, nil }
	components := []Component{
		&widgetTestComponent{testComponent: &testComponent{id: "first"}, widgets: []Widget{{ID: "summary", Label: "First", Load: loader}}},
		&widgetTestComponent{testComponent: &testComponent{id: "second"}, widgets: []Widget{{ID: "summary", Label: "Second", Load: loader}}},
	}
	m, err := New(Config{CSRFKey: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	if err := runModuleSetup(dashboardModules(m, stubAdmin{}, componentModule{components: components})); err != nil {
		t.Fatalf("component-local widget IDs must coexist: %v", err)
	}
	invalid, err := New(Config{CSRFKey: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	duplicate := &widgetTestComponent{testComponent: &testComponent{id: "duplicate"}, widgets: []Widget{{ID: "same", Label: "First", Load: loader}, {ID: "same", Label: "Second", Load: loader}}}
	if err := runModuleSetup(dashboardModules(invalid, stubAdmin{}, componentModule{components: []Component{duplicate}})); err == nil {
		t.Fatal("duplicate widget IDs within one component were accepted")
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

func TestSharedOverviewAndEmbeddedAssetRoutes(t *testing.T) {
	resources := Resources{Templates: fstest.MapFS{"page.gohtml": {Data: []byte(`{{define "page"}}<article><h1>{{.Title}}</h1><p>reports content</p></article>{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}, Assets: fstest.MapFS{"app.css": {Data: []byte(".reports{}")}, "app.js": {Data: []byte("window.reports=true")}}, Stylesheets: []string{"app.css"}, Scripts: []string{"app.js"}}
	component := &testComponent{id: "reports", resources: &resources, nav: []NavigationEntry{{ID: "home", Label: "Reports", Icon: "chart"}}, registerContext: func(r chi.Router, c *ComponentContext) {
		r.Get("/", func(w http.ResponseWriter, req *http.Request) {
			if err := c.Render(w, req, Page{Template: "page", Title: "Reports", NavigationID: "home"}); err != nil {
				c.Error(w, req, 500, "failed")
			}
		})
	}}
	m, err := New(Config{BasePath: "/nested/admin", ApplicationName: "Lattice Test", CSRFKey: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	if err := runModuleSetup(dashboardModules(m, stubAdmin{}, componentModule{components: []Component{component}})); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	m.RegisterRoutes(nil, router)
	for _, tc := range []struct {
		path     string
		status   int
		contains string
		hx       bool
	}{{"/nested/admin/overview", 200, "Available components", false}, {"/nested/admin/assets/dashboard/dashboard.css", 200, "dashboard-sidebar", false}, {"/nested/admin/assets/branding/logo.svg", 200, "<svg", false}, {"/nested/admin/", 303, "/nested/admin/overview", false}, {"/nested/admin/components/reports/", 200, "<!doctype html>", false}, {"/nested/admin/components/reports/", 200, "hx-swap-oob", true}} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.AddCookie(m.(*module).newAuthCookie("valid", time.Now().Add(time.Hour)))
		if tc.hx {
			req.Header.Set("HX-Request", "true")
		}
		router.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("%s status=%d body=%q", tc.path, rec.Code, rec.Body.String())
		}
		if tc.contains != "" && !strings.Contains(rec.Body.String(), tc.contains) {
			t.Errorf("%s lacks %q", tc.path, tc.contains)
		}
		if tc.path == "/nested/admin/overview" {
			for _, asset := range []string{"/nested/admin/assets/components/reports/app.css", "/nested/admin/assets/components/reports/app.js"} {
				if strings.Count(rec.Body.String(), asset) != 1 {
					t.Errorf("overview omitted component resource %s: %s", asset, rec.Body.String())
				}
			}
		}
	}
}

func TestFullDocumentsLoadNamespacedComponentAssetsOnce(t *testing.T) {
	first := Resources{Templates: fstest.MapFS{"page.gohtml": {Data: []byte(`{{define "page"}}content{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}, Assets: fstest.MapFS{"app.css": {Data: []byte(".first{}")}, "app.js": {Data: []byte("window.first=true")}}, Stylesheets: []string{"app.css"}, Scripts: []string{"app.js"}}
	second := Resources{Templates: fstest.MapFS{"page.gohtml": {Data: []byte(`{{define "page"}}content{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}, Assets: fstest.MapFS{"app.css": {Data: []byte(".second{}")}, "app.js": {Data: []byte("window.second=true")}}, Stylesheets: []string{"app.css"}, Scripts: []string{"app.js"}}
	a, b := &testComponent{id: "first", resources: &first, register: func(r chi.Router) { r.Get("/", func(http.ResponseWriter, *http.Request) {}) }}, &testComponent{id: "second", resources: &second, register: func(r chi.Router) { r.Get("/", func(http.ResponseWriter, *http.Request) {}) }}
	m, err := New(Config{CSRFKey: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	if err := runModuleSetup(dashboardModules(m, stubAdmin{}, componentModule{components: []Component{a, b}})); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*testComponent{a, b} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), identityContextKey{}, admin.Admin{ID: "test-admin", Name: "Test Admin", Active: true}))
		if err := c.context.Render(w, r, Page{Template: "page"}); err != nil {
			t.Fatal(err)
		}
		for _, asset := range []string{a.context.componentStyles[0], a.context.componentStyles[1], a.context.componentScripts[0], a.context.componentScripts[1]} {
			if strings.Count(w.Body.String(), asset) != 1 {
				t.Errorf("asset %s appears %d times", asset, strings.Count(w.Body.String(), asset))
			}
		}
	}
	if len(a.context.componentStyles) != 2 || len(a.context.componentScripts) != 2 || a.context.componentStyles[0] == a.context.componentStyles[1] {
		t.Fatalf("component styles/scripts: %#v %#v", a.context.componentStyles, a.context.componentScripts)
	}
}

func TestSetupRequiresRegisteredLandingRoute(t *testing.T) {
	m, err := New(Config{DefaultLandingPage: "components/reports/missing", CSRFKey: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	err = runModuleSetup(dashboardModules(m, stubAdmin{}, componentModule{components: []Component{&testComponent{id: "reports", register: func(r chi.Router) { r.Get("/ok", func(http.ResponseWriter, *http.Request) {}) }}}}))
	if err == nil {
		t.Fatal("unregistered landing route accepted")
	}
}

package datadashboard_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/data"
	datadashboard "github.com/ezenki-hq/ezenki-lattice/data-dashboard"
	latticehttp "github.com/ezenki-hq/ezenki-lattice/http"
	"github.com/go-chi/chi/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stopAfterSetup struct{ cancel context.CancelFunc }

func (s stopAfterSetup) Run(context.Context, *core.ModuleManager, string) error {
	s.cancel()
	return nil
}

func TestOptionalModuleIntegration(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/dashboard.sqlite?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(admin.Models()...); err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	adminModule, err := admin.New(admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "module-test", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute, InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: "root@example.test", Name: "Root", Password: "correct horse battery staple"}})
	if err != nil {
		t.Fatal(err)
	}
	portal, err := dashboard.New(dashboard.Config{BasePath: "/ops/lattice", CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	dataModule, err := datadashboard.New(datadashboard.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	modules := map[string]core.Module{"data": store, "admin": adminModule, "dashboard": portal, "data-dashboard": dataModule}
	modules["stop"] = stopAfterSetup{cancel: cancel}
	if err := core.RunLattice(ctx, modules); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	portal.RegisterRoutes(nil, router)
	for _, request := range []struct{ method, path string }{{http.MethodGet, "/ops/lattice/components/data/"}, {http.MethodGet, "/ops/lattice/components/data/?model=products"}, {http.MethodPost, "/ops/lattice/components/data/records/create"}, {http.MethodPost, "/ops/lattice/components/data/records/update"}, {http.MethodPost, "/ops/lattice/components/data/records/delete"}, {http.MethodPost, "/ops/lattice/components/data/records/delete-selected"}, {http.MethodGet, "/ops/lattice/components/data/relationships/options?model=products&relation=Category&drawer=edit"}, {http.MethodGet, "/ops/lattice/components/data/relationships/records?model=products&relation=Category&record=x"}} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(request.method, request.path, nil))
		if response.Code != http.StatusSeeOther || !strings.Contains(response.Header().Get("Location"), "/ops/lattice/login") {
			t.Fatalf("unauthenticated component route %s %s status=%d location=%q", request.method, request.path, response.Code, response.Header().Get("Location"))
		}
	}
	login := httptest.NewRecorder()
	router.ServeHTTP(login, httptest.NewRequest(http.MethodGet, "/ops/lattice/login", nil))
	if login.Code != http.StatusOK || !strings.Contains(login.Body.String(), "csrf_token") {
		t.Fatalf("portal login/CSRF unavailable: %d", login.Code)
	}
	if _, ok := any(dataModule).(latticehttp.HTTPRouteProvider); ok {
		t.Fatal("data dashboard unexpectedly owns a listener")
	}
	if _, ok := any(dataModule).(dashboard.ComponentProvider); !ok {
		t.Fatal("data dashboard is not registered as portal component provider")
	}
	if len(dataModule.GetAdminPermissionDefinitions()) != 4 {
		t.Fatal("Admin did not receive all CRUD permissions")
	}
}

func TestSetupRejectsMissingOrAmbiguousDependencies(t *testing.T) {
	module, err := datadashboard.New(datadashboard.Config{DataModuleKey: "missing"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := module.Setup(ctx, &core.ModuleManager{}, "data-dashboard"); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing dependencies error=%v", err)
	}
	wrongKey, _ := datadashboard.New(datadashboard.Config{})
	if err := wrongKey.Setup(ctx, &core.ModuleManager{}, "other"); err == nil || !strings.Contains(err.Error(), "PermissionNamespace") {
		t.Fatalf("wrong module key error=%v", err)
	}
}

type dummyPortal struct{}

func (dummyPortal) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (dummyPortal) Setup(context.Context, *core.ModuleManager, string) error { return nil }
func (dummyPortal) GetEndpointKeys() []string                                { return nil }
func (dummyPortal) RegisterRoutes(huma.API, chi.Router)                      {}

func TestSetupRejectsAmbiguousProviders(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/ambiguous.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	one, _ := data.New(db)
	two, _ := data.New(db)
	module, _ := datadashboard.New(datadashboard.Config{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	withDuplicateData := map[string]core.Module{"data-one": one, "data-two": two, "data-dashboard": module, "dashboard": dummyPortal{}}
	if err := core.RunLattice(ctx, withDuplicateData); err == nil || !strings.Contains(err.Error(), "exactly one Data") {
		t.Fatalf("ambiguous Data providers error=%v", err)
	}
	withDuplicatePortal := map[string]core.Module{"data": one, "data-dashboard": module, "dashboard-one": dummyPortal{}, "dashboard-two": dummyPortal{}}
	if err := core.RunLattice(ctx, withDuplicatePortal); err == nil || !strings.Contains(err.Error(), "exactly one Dashboard") {
		t.Fatalf("ambiguous Dashboard providers error=%v", err)
	}
}

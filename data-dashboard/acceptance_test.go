package datadashboard_test

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/data"
	datadashboard "github.com/ezenki-hq/ezenki-lattice/data-dashboard"
	examplemodels "github.com/ezenki-hq/ezenki-lattice/data-dashboard/examples/models"
	"github.com/go-chi/chi/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCompleteDashboardAcceptance(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/acceptance.sqlite?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(append(admin.Models(), examplemodels.Models()...)...); err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	admins, err := admin.New(admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "data-dashboard-acceptance", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute, InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: "root@example.test", Name: "Root", Password: "correct horse battery staple"}})
	if err != nil {
		t.Fatal(err)
	}
	portal, err := dashboard.New(dashboard.Config{BasePath: "/ops/lattice", CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	mod, err := datadashboard.New(datadashboard.Config{DataModuleKey: "data", RecordKeySecret: []byte("0123456789abcdef0123456789abcdef")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	modules := map[string]core.Module{"data": store, "admin": admins, "dashboard": portal, "data-dashboard": mod, "examples": examplemodels.NewModule(), "example-renderers": examplemodels.NewRendererModule(), "stop": acceptanceStop{cancel: cancel}}
	if err := core.RunLattice(ctx, modules); err != nil {
		t.Fatal(err)
	}
	definitions := store.GetModels()
	for _, key := range []string{"example.categories", "example.products", "example.orders", "example.pages", "example.api-connections", "example.audit-events", "example.regional-codes", "example.excluded"} {
		if definitions[key] == nil {
			t.Fatalf("model %q was not registered", key)
		}
	}
	if !definitions["example.excluded"].DashboardExcluded() {
		t.Fatal("registration-time exclusion was not retained")
	}
	category := examplemodels.Category{Name: "Acceptance category"}
	if err := db.Create(&category).Error; err != nil {
		t.Fatal(err)
	}
	product := examplemodels.Product{Name: "Acceptance before", SKU: "ACCEPT-1", PriceCents: 1800, Active: true, CategoryID: &category.ID}
	if err := db.Create(&product).Error; err != nil {
		t.Fatal(err)
	}
	secret := "ACCEPTANCE_SERVER_ONLY_TOKEN_4a781d"
	connection := examplemodels.APIConnection{Name: "Acceptance connection", Endpoint: "https://service.example.test", Token: secret, Enabled: true, CreatedAt: "2026-12-01"}
	if err := db.Create(&connection).Error; err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	portal.RegisterRoutes(nil, router)
	server := httptest.NewServer(router)
	defer server.Close()
	rootList, err := admins.ListAdmins(context.Background(), admin.Page{})
	if err != nil || len(rootList) != 1 {
		t.Fatalf("root admin: %v, %v", rootList, err)
	}
	root, err := admins.GenerateToken(context.Background(), rootList[0].ID, admin.TokenOptions{ExpiresIn: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	client := acceptanceClient(t, server.URL, root)
	page, err := client.Get(server.URL + "/ops/lattice/components/data/?model=example.products")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	if page.StatusCode != http.StatusOK || !strings.Contains(string(body), "Products") || !strings.Contains(string(body), "$18.00") || strings.Contains(string(body), "Excluded") {
		t.Fatalf("registered product workspace status=%d body=%s", page.StatusCode, body)
	}
	connections, err := client.Get(server.URL + "/ops/lattice/components/data/?model=example.api-connections")
	if err != nil {
		t.Fatal(err)
	}
	connectionBody, _ := io.ReadAll(connections.Body)
	connections.Body.Close()
	if strings.Contains(string(connectionBody), secret) || !strings.Contains(string(connectionBody), "••••••••") {
		t.Fatalf("sensitive response boundary failed: %s", connectionBody)
	}
	response, err := client.Get(server.URL + "/ops/lattice/components/data/?model=example.excluded")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("excluded model status=%d, want 404", response.StatusCode)
	}
}

type acceptanceStop struct{ cancel context.CancelFunc }

func (s acceptanceStop) Run(context.Context, *core.ModuleManager, string) error {
	s.cancel()
	return nil
}

func acceptanceClient(t *testing.T, base, token string) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	parsed, _ := url.Parse(base)
	jar.SetCookies(parsed, []*http.Cookie{{Name: "lattice_ops_lattice_auth", Value: token, Path: "/ops/lattice"}})
	response, err := client.Get(base + "/ops/lattice/components/data/?model=example.products")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	match := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("dashboard token missing: status=%d body=%s", response.StatusCode, body)
	}
	if html.UnescapeString(string(match[1])) == "" {
		t.Fatal("empty CSRF token")
	}
	return client
}

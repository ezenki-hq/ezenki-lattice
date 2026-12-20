package datadashboard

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
	"github.com/go-chi/chi/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type httpDashboardItem struct {
	ID     uint `gorm:"primaryKey"`
	Name   string
	Secret string `admin:"sensitive"`
}

func (httpDashboardItem) TableName() string { return "http_dashboard_items" }

type httpDashboardCategory struct {
	ID     uint `gorm:"primaryKey"`
	Name   string
	Secret string `admin:"sensitive"`
}

func (httpDashboardCategory) TableName() string { return "http_dashboard_categories" }

type httpDashboardProduct struct {
	ID         uint `gorm:"primaryKey"`
	Name       string
	CategoryID *uint
	Category   *httpDashboardCategory `gorm:"foreignKey:CategoryID;references:ID"`
}

func (httpDashboardProduct) TableName() string { return "http_dashboard_products" }

func TestDashboardHTTPCRUD(t *testing.T) {
	db, store, admins, portal, module, root := dashboardHTTPFixture(t)
	item := httpDashboardItem{Name: "Before", Secret: "SENSITIVE_SENTINEL_71fd"}
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	portal.RegisterRoutes(nil, router)
	server := httptest.NewServer(router)
	defer server.Close()
	client, csrf := dashboardClientFor(t, server.URL, root)
	page := dashboardRequest(t, client, http.MethodGet, server.URL+"/ops/lattice/components/data/?model=items", nil, "")
	pageBody, _ := io.ReadAll(page.Body)
	page.Body.Close()
	if page.StatusCode != 200 || strings.Contains(string(pageBody), item.Secret) {
		t.Fatalf("workspace status=%d leakedSensitive=%v body=%s", page.StatusCode, strings.Contains(string(pageBody), item.Secret), pageBody)
	}
	key, _ := module.keys.Encode(store.GetModels()["items"], &item)
	post := func(path string, form url.Values) *http.Response {
		return dashboardHTTPPost(t, client, server.URL+path, form, csrf)
	}
	edit := url.Values{"target_model": {"items"}, "record": {key}, "field.Name": {"After"}, "field.Secret": {""}, "csrf_token": {csrf}}
	response := post("/ops/lattice/components/data/records/update", edit)
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("update status=%d body=%s", response.StatusCode, body)
	}
	var stored httpDashboardItem
	if err := db.First(&stored, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Name != "After" || stored.Secret != item.Secret {
		t.Fatalf("update=%+v", stored)
	}
	create := url.Values{"target_model": {"items"}, "field.Name": {"Created"}, "field.Secret": {"secret input"}, "csrf_token": {csrf}}
	response = post("/ops/lattice/components/data/records/create", create)
	response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("create status=%d", response.StatusCode)
	}
	var created httpDashboardItem
	if err := db.Where("name = ?", "Created").First(&created).Error; err != nil {
		t.Fatal(err)
	}
	if created.Secret != "secret input" {
		t.Fatalf("sensitive create value was not saved: %+v", created)
	}
	response = post("/ops/lattice/components/data/records/delete", url.Values{"target_model": {"items"}, "record": {key}, "csrf_token": {csrf}})
	response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("delete status=%d", response.StatusCode)
	}
	if err := db.First(&httpDashboardItem{}, item.ID).Error; err == nil {
		t.Fatal("record remained after deletion")
	}
	_ = admins
}

func TestAllEndpointsRequireAdminAndPermissions(t *testing.T) {
	db, _, admins, portal, _, root := dashboardHTTPFixture(t)
	router := chi.NewRouter()
	portal.RegisterRoutes(nil, router)
	server := httptest.NewServer(router)
	defer server.Close()
	anonymousClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	anonymous := dashboardRequest(t, anonymousClient, http.MethodPost, server.URL+"/ops/lattice/components/data/records/create", url.Values{}, "")
	if anonymous.StatusCode != http.StatusSeeOther {
		anonymous.Body.Close()
		t.Fatalf("anonymous write status=%d", anonymous.StatusCode)
	}
	account, err := admins.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: "reader@example.test", Name: "Reader", Password: "reader password"})
	if err != nil {
		t.Fatal(err)
	}
	noGrant, err := admins.GenerateToken(context.Background(), account.ID, admin.TokenOptions{ExpiresIn: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	parsed, _ := url.Parse(server.URL)
	jar.SetCookies(parsed, []*http.Cookie{{Name: "lattice_ops_lattice_auth", Value: noGrant, Path: "/ops/lattice"}})
	r := dashboardRequest(t, client, http.MethodGet, server.URL+"/ops/lattice/components/data/", nil, "")
	if r.StatusCode != http.StatusForbidden {
		r.Body.Close()
		t.Fatalf("ungranted read status=%d", r.StatusCode)
	}
	r.Body.Close()
	rootClient, rootCSRF := dashboardClientFor(t, server.URL, root)
	blocked := dashboardHTTPPost(t, rootClient, server.URL+"/ops/lattice/components/data/records/create", url.Values{"target_model": {"items"}, "field.Name": {"blocked"}}, "")
	blocked.Body.Close()
	if blocked.StatusCode != http.StatusForbidden {
		t.Fatalf("missing CSRF write status=%d", blocked.StatusCode)
	}
	var count int64
	if err := db.Model(&httpDashboardItem{}).Where("name = ?", "blocked").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("CSRF failure wrote a record: count=%d err=%v", count, err)
	}
	_ = rootCSRF
}

func TestSensitiveResponses(t *testing.T) {
	db, _, _, portal, _, root := dashboardHTTPFixture(t)
	sentinel := "SENSITIVE_SENTINEL_92ae"
	db.Create(&httpDashboardItem{Name: "Visible", Secret: sentinel})
	router := chi.NewRouter()
	portal.RegisterRoutes(nil, router)
	server := httptest.NewServer(router)
	defer server.Close()
	client, _ := dashboardClientFor(t, server.URL, root)
	for _, path := range []string{"/ops/lattice/components/data/?model=items", "/ops/lattice/components/data/?model=items&tab=schema", "/ops/lattice/components/data/?model=items&drawer=create", "/ops/lattice/components/data/?model=items&filter.Secret.eq=" + url.QueryEscape(sentinel)} {
		r := dashboardRequest(t, client, http.MethodGet, server.URL+path, nil, "")
		body, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if strings.Contains(string(body), sentinel) || strings.Contains(r.Header.Get("Location"), sentinel) || strings.Contains(r.Header.Get("HX-Location"), sentinel) {
			t.Fatalf("sensitive value in %s response", path)
		}
	}
}

func TestRelationshipEndpoints(t *testing.T) {
	db, store, _, portal, module, root := dashboardHTTPFixture(t)
	category := httpDashboardCategory{Name: "Catalog", Secret: "RELATION_SENTINEL"}
	if err := db.Create(&category).Error; err != nil {
		t.Fatal(err)
	}
	product := httpDashboardProduct{Name: "Lamp", CategoryID: &category.ID}
	if err := db.Create(&product).Error; err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	portal.RegisterRoutes(nil, router)
	server := httptest.NewServer(router)
	defer server.Close()
	client, _ := dashboardClientFor(t, server.URL, root)
	target := server.URL + "/ops/lattice/components/data/relationships/options?model=products&drawer=create&relation=Category&relation_page=1&relation_per_page=8"
	req, _ := http.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Target", "#relationship-options")
	response := dashboardDo(t, client, req)
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != 200 || !strings.Contains(string(body), "Catalog") || strings.Contains(string(body), category.Secret) {
		t.Fatalf("options status=%d body=%s", response.StatusCode, body)
	}
	token, err := module.keys.Encode(store.GetModels()["products"], &product)
	if err != nil {
		t.Fatal(err)
	}
	target = server.URL + "/ops/lattice/components/data/relationships/records?model=products&relation=Category&record=" + url.QueryEscape(token) + "&relation_page=1&relation_per_page=8"
	req, _ = http.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Target", "#relationship-records")
	response = dashboardDo(t, client, req)
	body, _ = io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != 200 || strings.Contains(string(body), category.Secret) {
		t.Fatalf("records status=%d body=%s", response.StatusCode, body)
	}
}

func dashboardHTTPFixture(t *testing.T) (*gorm.DB, data.Module, admin.Module, dashboard.Module, *module, string) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/http.sqlite?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(append(admin.Models(), &httpDashboardItem{}, &httpDashboardCategory{}, &httpDashboardProduct{})...); err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.AddModels(map[string]any{"items": httpDashboardItem{}, "categories": httpDashboardCategory{}, "products": httpDashboardProduct{}}); err != nil {
		t.Fatal(err)
	}
	adminModule, err := admin.New(admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "dashboard-http-test", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute, InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: "root@example.test", Name: "Root", Password: "correct horse battery staple"}})
	if err != nil {
		t.Fatal(err)
	}
	portal, err := dashboard.New(dashboard.Config{BasePath: "/ops/lattice", CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	mod, err := New(Config{RecordKeySecret: []byte("0123456789abcdef0123456789abcdef")})
	if err != nil {
		t.Fatal(err)
	}
	module := mod.(*module)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mods := map[string]core.Module{"data": store, "admin": adminModule, "dashboard": portal, "data-dashboard": mod, "stop": dashboardStop{cancel: cancel}}
	if err = core.RunLattice(ctx, mods); err != nil {
		t.Fatal(err)
	}
	root, err := adminModule.ListAdmins(context.Background(), admin.Page{})
	if err != nil || len(root) != 1 {
		t.Fatalf("root admin: %v err=%v", root, err)
	}
	token, err := adminModule.GenerateToken(context.Background(), root[0].ID, admin.TokenOptions{ExpiresIn: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	return db, store, adminModule, portal, module, token
}

func dashboardClientFor(t *testing.T, base, token string) (*http.Client, string) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	parsed, _ := url.Parse(base)
	jar.SetCookies(parsed, []*http.Cookie{{Name: "lattice_ops_lattice_auth", Value: token, Path: "/ops/lattice"}})
	resp, err := client.Get(base + "/ops/lattice/components/data/?model=items")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	re := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`)
	match := re.FindStringSubmatch(string(body))
	if len(match) != 2 {
		t.Fatalf("CSRF token missing: status=%d body=%s", resp.StatusCode, body)
	}
	return client, html.UnescapeString(match[1])
}
func dashboardRequest(t *testing.T, client *http.Client, method, target string, form url.Values, csrf string) *http.Response {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if method == http.MethodPost {
		req.Header.Set("Origin", strings.TrimRight(target, "/"))
		if i := strings.Index(target, "/ops/lattice/"); i >= 0 {
			req.Header.Set("Origin", target[:i])
			req.Header.Set("Referer", target[:i]+"/ops/lattice/components/data/")
		}
	}
	return dashboardDo(t, client, req)
}
func dashboardHTTPPost(t *testing.T, client *http.Client, target string, form url.Values, csrf string) *http.Response {
	t.Helper()
	return dashboardRequest(t, client, http.MethodPost, target, form, csrf)
}
func dashboardDo(t *testing.T, client *http.Client, req *http.Request) *http.Response {
	t.Helper()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

type dashboardStop struct{ cancel context.CancelFunc }

func (s dashboardStop) Run(context.Context, *core.ModuleManager, string) error {
	s.cancel()
	return nil
}

package healthdashboard

import (
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/ezenki-hq/ezenki-lattice/health"
	"github.com/go-chi/chi/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type countedProbe struct{ calls atomic.Int32 }

func (p *countedProbe) HealthCheck(context.Context) error {
	p.calls.Add(1)
	return errors.New("<secret>")
}
func csrfFrom(t *testing.T, body string) string {
	t.Helper()
	m := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindStringSubmatch(body)
	if len(m) != 2 {
		t.Fatalf("CSRF field missing: %s", body)
	}
	return html.UnescapeString(m[1])
}
func doForm(t *testing.T, c *http.Client, method, target string, values url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, target, strings.NewReader(values.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", strings.TrimRight(target[:strings.Index(target, "/admin")], "/"))
	req.Header.Set("Referer", strings.TrimRight(target[:strings.Index(target, "/admin")], "/")+"/admin/login")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestDashboardRequiresPermissionsAndChecksOnlyOnRequest(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/health-ui.sqlite?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	identity, err := admin.New(admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "health-ui-test", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute, InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: "root@example.test", Name: "Root", Password: "correct horse battery staple"}})
	if err != nil {
		t.Fatal(err)
	}
	checks, _ := health.New(health.Config{})
	probe := &countedProbe{}
	otherProbe := &countedProbe{}
	unsafeProbe := &countedProbe{}
	portal, err := dashboard.New(dashboard.Config{BasePath: "/admin", CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	component, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": store, "admin": identity, "health": checks, "dashboard": portal, "health-dashboard": component, "probe": probe, "other": otherProbe, "<script>": unsafeProbe}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	portal.RegisterRoutes(nil, router)
	server := httptest.NewServer(router)
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(server.URL + "/admin/components/health/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || probe.calls.Load() != 0 {
		t.Fatalf("unauthenticated status=%d calls=%d", resp.StatusCode, probe.calls.Load())
	}
	resp, err = client.Get(server.URL + "/admin/login")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	token := csrfFrom(t, string(body))
	resp = doForm(t, client, http.MethodPost, server.URL+"/admin/login", url.Values{"email": {"root@example.test"}, "password": {"correct horse battery staple"}, "return": {"overview"}, "csrf_token": {token}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login=%d", resp.StatusCode)
	}
	resp, err = client.Get(server.URL + "/admin/components/health/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || probe.calls.Load() != 0 || !strings.Contains(string(body), "Run all checks") || !strings.Contains(string(body), `name="csrf_token"`) || strings.Contains(string(body), "hx-trigger") || !strings.Contains(string(body), "&lt;script&gt;") || strings.Contains(string(body), "<script>") || strings.Count(string(body), `id="dashboard-workspace"`) != 1 {
		t.Fatalf("page status=%d calls=%d", resp.StatusCode, probe.calls.Load())
	}
	fragmentRequest, err := http.NewRequest(http.MethodGet, server.URL+"/admin/components/health/", nil)
	if err != nil {
		t.Fatal(err)
	}
	fragmentRequest.Header.Set("HX-Request", "true")
	fragmentResponse, err := client.Do(fragmentRequest)
	if err != nil {
		t.Fatal(err)
	}
	fragmentBody, _ := io.ReadAll(fragmentResponse.Body)
	fragmentResponse.Body.Close()
	if fragmentResponse.StatusCode != http.StatusOK || strings.Count(string(fragmentBody), `id="dashboard-workspace"`) != 1 {
		t.Fatalf("HTMX fragment status=%d body=%s", fragmentResponse.StatusCode, fragmentBody)
	}
	resp, err = client.Get(server.URL + "/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	token = csrfFrom(t, string(body))
	resp = doForm(t, client, http.MethodPost, server.URL+"/admin/components/health/check", url.Values{"module": {"probe"}, "csrf_token": {token}})
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || probe.calls.Load() != 1 || otherProbe.calls.Load() != 0 || !strings.Contains(string(body), "Unhealthy") || !strings.Contains(string(body), "Not checked") || !strings.Contains(string(body), "&lt;secret&gt;") || strings.Count(string(body), `id="dashboard-workspace"`) != 1 {
		t.Fatalf("action status=%d calls=%d body=%s", resp.StatusCode, probe.calls.Load(), body)
	}
	resp = doForm(t, client, http.MethodPost, server.URL+"/admin/components/health/check", url.Values{"module": {"<script>"}, "csrf_token": {token}})
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || unsafeProbe.calls.Load() != 1 || probe.calls.Load() != 1 || otherProbe.calls.Load() != 0 || !strings.Contains(string(body), "&lt;script&gt;") || !strings.Contains(string(body), "Not checked") {
		t.Fatalf("unusual module action status=%d calls=%d/%d/%d body=%s", resp.StatusCode, probe.calls.Load(), otherProbe.calls.Load(), unsafeProbe.calls.Load(), body)
	}
	resp = doForm(t, client, http.MethodPost, server.URL+"/admin/components/health/check-all", url.Values{"csrf_token": {token}})
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || probe.calls.Load() != 2 || otherProbe.calls.Load() != 1 || unsafeProbe.calls.Load() != 2 || !strings.Contains(string(body), "All checks: Unhealthy") {
		t.Fatalf("aggregate action status=%d probe=%d other=%d unusual=%d body=%s", resp.StatusCode, probe.calls.Load(), otherProbe.calls.Load(), unsafeProbe.calls.Load(), body)
	}
	resp = doForm(t, client, http.MethodPost, server.URL+"/admin/components/health/check", url.Values{"module": {"missing"}, "csrf_token": {token}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || probe.calls.Load() != 2 || otherProbe.calls.Load() != 1 || unsafeProbe.calls.Load() != 2 {
		t.Fatalf("unknown module status=%d calls=%d/%d/%d", resp.StatusCode, probe.calls.Load(), otherProbe.calls.Load(), unsafeProbe.calls.Load())
	}
	resp, err = client.Get(server.URL + "/admin/components/health/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Not checked") || strings.Contains(string(body), "&lt;secret&gt;") || probe.calls.Load() != 2 || otherProbe.calls.Load() != 1 || unsafeProbe.calls.Load() != 2 {
		t.Fatalf("subsequent GET status=%d probe=%d other=%d unusual=%d body=%s", resp.StatusCode, probe.calls.Load(), otherProbe.calls.Load(), unsafeProbe.calls.Load(), body)
	}
	account, err := identity.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: "limited@example.test", Name: "Limited", Password: "limited password"})
	if err != nil {
		t.Fatal(err)
	}
	limitedJar, _ := cookiejar.New(nil)
	limited := &http.Client{Jar: limitedJar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	loginPage, err := limited.Get(server.URL + "/admin/login")
	if err != nil {
		t.Fatal(err)
	}
	loginBody, _ := io.ReadAll(loginPage.Body)
	loginPage.Body.Close()
	limitedToken := csrfFrom(t, string(loginBody))
	loginResponse := doForm(t, limited, http.MethodPost, server.URL+"/admin/login", url.Values{"email": {account.Email}, "password": {"limited password"}, "return": {"overview"}, "csrf_token": {limitedToken}})
	loginResponse.Body.Close()
	denied, err := limited.Get(server.URL + "/admin/components/health/")
	if err != nil {
		t.Fatal(err)
	}
	denied.Body.Close()
	if denied.StatusCode != http.StatusForbidden {
		t.Fatalf("read without permission status=%d", denied.StatusCode)
	}
	denied = doForm(t, limited, http.MethodPost, server.URL+"/admin/components/health/check-all", url.Values{"csrf_token": {limitedToken}})
	denied.Body.Close()
	if denied.StatusCode != http.StatusForbidden || probe.calls.Load() != 2 || otherProbe.calls.Load() != 1 || unsafeProbe.calls.Load() != 2 {
		t.Fatalf("run without permission status=%d calls=%d/%d/%d", denied.StatusCode, probe.calls.Load(), otherProbe.calls.Load(), unsafeProbe.calls.Load())
	}
}

func TestDashboardPermissionMatrixAndCSRF(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/health-permissions.sqlite?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := admin.New(admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "health-permissions", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute, InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: "root@example.test", Name: "Root", Password: "correct horse battery staple"}})
	if err != nil {
		t.Fatal(err)
	}
	checks, _ := health.New(health.Config{})
	probe := &countedProbe{}
	portal, err := dashboard.New(dashboard.Config{BasePath: "/admin", CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	component, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": store, "admin": identity, "health": checks, "dashboard": portal, "health-dashboard": component, "probe": probe}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	portal.RegisterRoutes(nil, router)
	server := httptest.NewServer(router)
	defer server.Close()
	type accountSession struct {
		client *http.Client
		token  string
		roleID string
	}
	sessions := make(map[string]accountSession)
	permissions := [][]string{{}, {"health-dashboard.read"}, {"health-dashboard.run"}, {"health-dashboard.read", "health-dashboard.run"}}
	labels := []string{"neither", "read-only", "run-only", "both"}
	for i, label := range labels {
		account, err := identity.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: label + "@example.test", Name: label, Password: "test account password"})
		if err != nil {
			t.Fatal(err)
		}
		role, err := identity.CreateRole(context.Background(), admin.CreateRoleInput{Name: label + " health role"})
		if err != nil {
			t.Fatal(err)
		}
		if err := identity.AssignRole(context.Background(), account.ID, role.ID); err != nil {
			t.Fatal(err)
		}
		for _, permission := range permissions[i] {
			if err := identity.AssignPermission(context.Background(), role.ID, permission); err != nil {
				t.Fatal(err)
			}
		}
		client, token := loginDashboardClient(t, server.URL, account.Email, "test account password")
		sessions[label] = accountSession{client: client, token: token, roleID: role.ID}
	}
	getPage := func(session accountSession) *http.Response {
		response, err := session.client.Get(server.URL + "/admin/components/health/")
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	postAll := func(session accountSession, token string) *http.Response {
		return doForm(t, session.client, http.MethodPost, server.URL+"/admin/components/health/check-all", url.Values{"csrf_token": {token}})
	}
	for _, label := range []string{"neither", "run-only"} {
		response := getPage(sessions[label])
		response.Body.Close()
		if response.StatusCode != http.StatusForbidden {
			t.Errorf("%s GET status=%d, want forbidden", label, response.StatusCode)
		}
		response = postAll(sessions[label], sessions[label].token)
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusForbidden || probe.calls.Load() != 0 || strings.Contains(string(body), "<secret>") {
			t.Fatalf("%s direct POST status=%d calls=%d body=%s", label, response.StatusCode, probe.calls.Load(), body)
		}
	}
	readOnly := sessions["read-only"]
	response := getPage(readOnly)
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || strings.Contains(string(body), "Run all checks</button>") || strings.Contains(string(body), "Run check</button>") {
		t.Fatalf("read-only GET status=%d body=%s", response.StatusCode, body)
	}
	response = postAll(readOnly, readOnly.token)
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden || probe.calls.Load() != 0 {
		t.Fatalf("read-only direct POST status=%d calls=%d", response.StatusCode, probe.calls.Load())
	}
	both := sessions["both"]
	response = getPage(both)
	body, _ = io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "Run all checks") {
		t.Fatalf("read+run GET status=%d body=%s", response.StatusCode, body)
	}
	for _, token := range []string{"", "invalid-token"} {
		response = postAll(both, token)
		response.Body.Close()
		if response.StatusCode != http.StatusForbidden || probe.calls.Load() != 0 {
			t.Fatalf("invalid CSRF token status=%d calls=%d", response.StatusCode, probe.calls.Load())
		}
	}
	if err := identity.RemovePermission(context.Background(), both.roleID, "health-dashboard.run"); err != nil {
		t.Fatal(err)
	}
	response = postAll(both, both.token)
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden || probe.calls.Load() != 0 {
		t.Fatalf("revoked run permission status=%d calls=%d", response.StatusCode, probe.calls.Load())
	}
}

func TestEmptyDashboardRegistryIsListOnlyUntilRequested(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/empty-health-dashboard.sqlite?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	identity, err := admin.New(admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "empty-health-dashboard", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute, InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: "root@example.test", Name: "Root", Password: "correct horse battery staple"}})
	if err != nil {
		t.Fatal(err)
	}
	checks := emptyHealthProvider{}
	portal, err := dashboard.New(dashboard.Config{BasePath: "/admin", CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	component, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": store, "admin": identity, "health": checks, "dashboard": portal, "health-dashboard": component}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	portal.RegisterRoutes(nil, router)
	server := httptest.NewServer(router)
	defer server.Close()
	client, token := loginDashboardClient(t, server.URL, "root@example.test", "correct horse battery staple")
	response, err := client.Get(server.URL + "/admin/components/health/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "No health-checkable modules registered") {
		t.Fatalf("empty page status=%d body=%s", response.StatusCode, body)
	}
	response = doForm(t, client, http.MethodPost, server.URL+"/admin/components/health/check-all", url.Values{"csrf_token": {token}})
	body, _ = io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "All checks: Healthy") {
		t.Fatalf("empty aggregate status=%d body=%s", response.StatusCode, body)
	}
}

type emptyHealthProvider struct{}

func (emptyHealthProvider) Setup(context.Context, *core.ModuleManager, string) ([]string, error) {
	return nil, nil
}
func (emptyHealthProvider) CheckAll(context.Context) map[string]health.HealthCheckResult {
	return map[string]health.HealthCheckResult{}
}
func (emptyHealthProvider) Check(context.Context, string) (health.HealthCheckResult, error) {
	return health.HealthCheckResult{}, health.ErrUnknownModule
}
func (emptyHealthProvider) List() []string { return nil }

func loginDashboardClient(t *testing.T, serverURL, email, password string) (*http.Client, string) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	page, err := client.Get(serverURL + "/admin/login")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	token := csrfFrom(t, string(body))
	response := doForm(t, client, http.MethodPost, serverURL+"/admin/login", url.Values{"email": {email}, "password": {password}, "return": {"overview"}, "csrf_token": {token}})
	response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("login status=%d for %s", response.StatusCode, email)
	}
	page, err = client.Get(serverURL + "/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(page.Body)
	page.Body.Close()
	return client, csrfFrom(t, string(body))
}

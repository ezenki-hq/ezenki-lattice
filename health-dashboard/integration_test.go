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
	if resp.StatusCode != http.StatusOK || probe.calls.Load() != 0 || !strings.Contains(string(body), "Run all checks") || strings.Count(string(body), `id="dashboard-workspace"`) != 1 {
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
	if resp.StatusCode != http.StatusOK || probe.calls.Load() != 1 || !strings.Contains(string(body), "Unhealthy") || strings.Contains(string(body), "<secret>") || strings.Count(string(body), `id="dashboard-workspace"`) != 1 {
		t.Fatalf("action status=%d calls=%d body=%s", resp.StatusCode, probe.calls.Load(), body)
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
	if denied.StatusCode != http.StatusForbidden || probe.calls.Load() != 1 {
		t.Fatalf("run without permission status=%d calls=%d", denied.StatusCode, probe.calls.Load())
	}
}

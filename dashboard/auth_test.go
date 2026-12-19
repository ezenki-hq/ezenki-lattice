package dashboard

import (
	"context"
	"errors"
	"fmt"
	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/go-chi/chi/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestAuthCookieScopeAndExpiration(t *testing.T) {
	m, err := New(Config{BasePath: "/nested/admin", CookieNamePrefix: "lattice", CSRFKey: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	impl := m.(*module)
	cookie := impl.newAuthCookie("jwt", time.Now().Add(time.Hour))
	if cookie.Name != "lattice_auth" || cookie.Value != "jwt" || cookie.Path != "/nested/admin" || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Domain != "" || cookie.MaxAge <= 0 {
		t.Fatalf("auth cookie=%+v", cookie)
	}
	request := httptest.NewRequest(http.MethodGet, "https://example.test/nested/admin", nil)
	impl.clearAuthCookie(httptest.NewRecorder(), request)
}

func newAuthFixture(t *testing.T, config Config, pipeline []string, steps ...core.Module) (*httptest.Server, admin.Module, *module) {
	return newAuthFixtureWithLimit(t, config, pipeline, admin.LoginRateLimitConfig{Disabled: true}, steps...)
}
func newAuthFixtureWithLimit(t *testing.T, config Config, pipeline []string, loginLimit admin.LoginRateLimitConfig, steps ...core.Module) (*httptest.Server, admin.Module, *module) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "dashboard-auth.sqlite")+"?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(admin.Models()...); err != nil {
		t.Fatal(err)
	}
	dataModule, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	adminConfig := admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "dashboard-test", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute, AuthenticationPipeline: pipeline, InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: "root@example.test", Name: "Root Admin", Password: "correct horse battery staple"}, LoginRateLimit: loginLimit}
	adminModule, err := admin.New(adminConfig)
	if err != nil {
		t.Fatal(err)
	}
	config.CSRFKey = []byte("abcdef0123456789abcdef0123456789")
	if config.BasePath == "" {
		config.BasePath = "/admin"
	}
	if config.ApplicationName == "" {
		config.ApplicationName = "Test Dashboard"
	}
	dashboardModule, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]core.Module{"data": dataModule, "admin": adminModule, "dashboard": dashboardModule, "components": componentModule{}}
	stepIndex := 0
	for _, step := range steps {
		if provider, ok := step.(ComponentProvider); ok {
			_ = provider
			modules["components"] = step
			continue
		}
		modules[fmt.Sprintf("step-%d", stepIndex)] = step
		stepIndex++
	}
	ctx, cancel := context.WithCancel(context.Background())
	modules["test-stop"] = stopAfterSetup{cancel: cancel}
	defer cancel()
	if err := core.RunLattice(ctx, modules); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	dashboardModule.RegisterRoutes(nil, router)
	var server *httptest.Server
	if config.InsecureCookies {
		server = httptest.NewServer(router)
	} else {
		server = httptest.NewTLSServer(router)
	}
	t.Cleanup(server.Close)
	return server, adminModule, dashboardModule.(*module)
}

type stopAfterSetup struct{ cancel context.CancelFunc }

func (s stopAfterSetup) Run(context.Context, *core.ModuleManager, string) error {
	s.cancel()
	return nil
}

func csrfField(body string) string {
	match := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindStringSubmatch(body)
	if len(match) != 2 {
		return ""
	}
	return html.UnescapeString(match[1])
}
func dashboardClient(t *testing.T, server *httptest.Server) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	serverClient := server.Client()
	client := &http.Client{Transport: serverClient.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Jar: jar}
	return client
}
func requestWithOrigin(t *testing.T, client *http.Client, server, method, path string, form url.Values, csrf string) *http.Response {
	t.Helper()
	var body io.Reader
	if form != nil {
		form.Set("csrf_token", csrf)
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, server+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Origin", server)
	req.Header.Set("Referer", server+"/admin/login")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestLoginCookieAndLogout(t *testing.T) {
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/ops/lattice"}, nil)
	client := dashboardClient(t, server)
	login, err := client.Get(server.URL + "/ops/lattice/login")
	if err != nil {
		t.Fatal(err)
	}
	loginBody, _ := io.ReadAll(login.Body)
	login.Body.Close()
	if login.StatusCode != 200 {
		t.Fatalf("login GET status %d", login.StatusCode)
	}
	csrfToken := csrfField(string(loginBody))
	var initialCSRFCookie *http.Cookie
	for _, cookie := range login.Cookies() {
		if strings.HasSuffix(cookie.Name, "_csrf") {
			initialCSRFCookie = cookie
		}
	}
	if csrfToken == "" {
		t.Fatalf("missing CSRF form field: %s", loginBody)
	}
	resp := requestWithOrigin(t, client, server.URL, http.MethodPost, "/ops/lattice/login", url.Values{"email": {"root@example.test"}, "password": {"correct horse battery staple"}, "return": {"overview"}}, csrfToken)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/ops/lattice/overview" {
		t.Fatalf("login response=%d location=%q body=%s", resp.StatusCode, resp.Header.Get("Location"), body)
	}
	if strings.Contains(string(body), "eyJ") || strings.Contains(resp.Header.Get("Location"), "eyJ") {
		t.Fatal("JWT leaked in response")
	}
	var authCookie *http.Cookie
	for _, cookie := range resp.Cookies() {
		if strings.HasSuffix(cookie.Name, "_auth") {
			authCookie = cookie
		}
	}
	csrfCleared := false
	for _, cookie := range resp.Cookies() {
		if strings.HasSuffix(cookie.Name, "_csrf") && cookie.MaxAge == -1 {
			csrfCleared = true
		}
	}
	if !csrfCleared {
		t.Fatal("login did not rotate CSRF cookie state")
	}
	if authCookie == nil || authCookie.Value == "" || !authCookie.HttpOnly || !authCookie.Secure || authCookie.Path != "/ops/lattice" || authCookie.Domain != "" || authCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("auth cookie=%+v", authCookie)
	}
	claims, err := provider.ValidateToken(context.Background(), authCookie.Value)
	if err != nil || claims.ExpiresAt == nil || authCookie.Expires.After(claims.ExpiresAt.Time) {
		t.Fatalf("cookie expiry exceeds JWT: cookie=%+v claims=%+v err=%v", authCookie, claims, err)
	}
	page, err := client.Get(server.URL + "/ops/lattice/overview")
	if err != nil {
		t.Fatal(err)
	}
	pageBody, _ := io.ReadAll(page.Body)
	page.Body.Close()
	if initialCSRFCookie != nil {
		for _, cookie := range client.Jar.Cookies(mustURL(t, server.URL+"/ops/lattice/overview")) {
			if cookie.Name == initialCSRFCookie.Name && cookie.Value == initialCSRFCookie.Value {
				t.Fatal("CSRF cookie was not rotated after login")
			}
		}
	}
	if page.StatusCode != 200 || !strings.Contains(string(pageBody), "Root Admin") || strings.Contains(string(pageBody), authCookie.Value) {
		t.Fatalf("protected page status=%d body=%s", page.StatusCode, pageBody)
	}
	fresh := csrfField(string(pageBody))
	logout := requestWithOrigin(t, client, server.URL, http.MethodPost, "/ops/lattice/logout", url.Values{}, fresh)
	logoutBody, _ := io.ReadAll(logout.Body)
	logout.Body.Close()
	if logout.StatusCode != http.StatusSeeOther || logout.Header.Get("Location") != "/ops/lattice/login" {
		t.Fatalf("logout response=%d location=%q body=%s", logout.StatusCode, logout.Header.Get("Location"), logoutBody)
	}
	csrfLogoutCleared := false
	for _, cookie := range logout.Cookies() {
		if strings.HasSuffix(cookie.Name, "_csrf") && cookie.MaxAge == -1 {
			csrfLogoutCleared = true
		}
	}
	if !csrfLogoutCleared {
		t.Fatal("logout did not clear CSRF cookie")
	}
	for _, cookie := range logout.Cookies() {
		if strings.HasSuffix(cookie.Name, "_auth") && cookie.MaxAge != -1 {
			t.Errorf("auth cookie not cleared: %+v", cookie)
		}
	}
	freshLogin, err := client.Get(server.URL + "/ops/lattice/login")
	if err != nil {
		t.Fatal(err)
	}
	freshBody, _ := io.ReadAll(freshLogin.Body)
	freshLogin.Body.Close()
	if freshLogin.StatusCode != http.StatusOK || csrfField(string(freshBody)) == "" {
		t.Fatalf("fresh login state status=%d body=%s", freshLogin.StatusCode, freshBody)
	}
	var freshCSRFCookie *http.Cookie
	for _, cookie := range freshLogin.Cookies() {
		if strings.HasSuffix(cookie.Name, "_csrf") && cookie.MaxAge >= 0 {
			freshCSRFCookie = cookie
		}
	}
	if freshCSRFCookie == nil || (initialCSRFCookie != nil && freshCSRFCookie.Value == initialCSRFCookie.Value) {
		t.Fatalf("logout did not establish fresh CSRF state: %+v", freshCSRFCookie)
	}
}

func TestHTMXAuthenticationExpiryAndCSRFOrdering(t *testing.T) {
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/nested/admin"}, nil)
	client := dashboardClient(t, server)
	resp := requestWithOrigin(t, client, server.URL, http.MethodPost, "/nested/admin/login", url.Values{"email": {"root@example.test"}, "password": {"pw"}}, "")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing csrf status=%d", resp.StatusCode)
	}
	resp.Body.Close()
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/nested/admin/overview", nil)
	req.Header.Set("HX-Request", "true")
	req.AddCookie(&http.Cookie{Name: "lattice_nested_admin_auth", Value: "tampered", Path: "/nested/admin"})
	hx, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	hx.Body.Close()
	if hx.StatusCode != http.StatusUnauthorized || hx.Header.Get("HX-Redirect") != "/nested/admin/login?return=overview" {
		t.Fatalf("HTMX auth response=%d redirect=%q", hx.StatusCode, hx.Header.Get("HX-Redirect"))
	}
	admins, err := provider.ListAdmins(context.Background(), admin.Page{Limit: 10})
	if err != nil || len(admins) == 0 {
		t.Fatalf("load test administrator: rows=%d err=%v", len(admins), err)
	}
	expired, err := provider.GenerateToken(context.Background(), admins[0].ID, admin.TokenOptions{ExpiresIn: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2200 * time.Millisecond)
	ordinary, _ := http.NewRequest(http.MethodGet, server.URL+"/nested/admin/overview", nil)
	ordinary.AddCookie(&http.Cookie{Name: "lattice_nested_admin_auth", Value: expired})
	ordinaryResp, err := client.Do(ordinary)
	if err != nil {
		t.Fatal(err)
	}
	ordinaryResp.Body.Close()
	if ordinaryResp.StatusCode != http.StatusSeeOther || ordinaryResp.Header.Get("Location") != "/nested/admin/login?return=overview" {
		t.Fatalf("expired ordinary request response=%d location=%q", ordinaryResp.StatusCode, ordinaryResp.Header.Get("Location"))
	}
	hxExpired, _ := http.NewRequest(http.MethodGet, server.URL+"/nested/admin/overview", nil)
	hxExpired.Header.Set("HX-Request", "true")
	hxExpired.AddCookie(&http.Cookie{Name: "lattice_nested_admin_auth", Value: expired})
	hxExpiredResp, err := client.Do(hxExpired)
	if err != nil {
		t.Fatal(err)
	}
	hxExpiredResp.Body.Close()
	if hxExpiredResp.StatusCode != http.StatusUnauthorized || hxExpiredResp.Header.Get("HX-Redirect") != "/nested/admin/login?return=overview" {
		t.Fatalf("expired HTMX request response=%d redirect=%q", hxExpiredResp.StatusCode, hxExpiredResp.Header.Get("HX-Redirect"))
	}
	unsafe, _ := http.NewRequest(http.MethodPost, server.URL+"/nested/admin/logout", strings.NewReader(""))
	unsafe.Header.Set("HX-Request", "true")
	unsafe.AddCookie(&http.Cookie{Name: "lattice_nested_admin_auth", Value: "expired"})
	unsafeResp, err := client.Do(unsafe)
	if err != nil {
		t.Fatal(err)
	}
	unsafeBody, _ := io.ReadAll(unsafeResp.Body)
	unsafeResp.Body.Close()
	if unsafeResp.StatusCode != http.StatusUnauthorized || unsafeResp.Header.Get("HX-Redirect") == "" || strings.Contains(string(unsafeBody), "<!doctype html>") {
		t.Fatalf("unsafe HTMX expiry response=%d headers=%v body=%s", unsafeResp.StatusCode, unsafeResp.Header, unsafeBody)
	}
}

func loginForTest(t *testing.T, client *http.Client, server *httptest.Server, base string) {
	loginForCredentials(t, client, server, base, "root@example.test", "correct horse battery staple")
}
func loginForCredentials(t *testing.T, client *http.Client, server *httptest.Server, base, email, password string) {
	t.Helper()
	resp, err := client.Get(server.URL + base + "/login")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	token := csrfField(string(body))
	if token == "" {
		t.Fatal("login page missing csrf")
	}
	resp = requestWithOrigin(t, client, server.URL, http.MethodPost, base+"/login", url.Values{"email": {email}, "password": {password}, "return": {"overview"}}, token)
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login status=%d", resp.StatusCode)
	}
}

type authOutage struct {
	admin.Module
	err error
}

func (p authOutage) ValidateToken(context.Context, string) (admin.TokenClaims, error) {
	return admin.TokenClaims{}, p.err
}

func TestAuthenticationRechecksAccountAndDistinguishesAdminOutage(t *testing.T) {
	server, provider, dashboardImpl := newAuthFixture(t, Config{BasePath: "/admin"}, nil)
	client := dashboardClient(t, server)
	other, err := provider.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: "other@example.test", Name: "Other Admin", Password: "secondary password"})
	if err != nil {
		t.Fatal(err)
	}
	loginForCredentials(t, client, server, "/admin", other.Email, "secondary password")
	dashboardImpl.mu.Lock()
	dashboardImpl.admin = authOutage{Module: provider, err: errors.New("database offline")}
	dashboardImpl.mu.Unlock()
	outage, err := client.Get(server.URL + "/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	outage.Body.Close()
	if outage.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("Admin outage status=%d", outage.StatusCode)
	}
	hxOutageRequest, err := http.NewRequest(http.MethodGet, server.URL+"/admin/overview", nil)
	if err != nil {
		t.Fatal(err)
	}
	hxOutageRequest.Header.Set("HX-Request", "true")
	hxOutage, err := client.Do(hxOutageRequest)
	if err != nil {
		t.Fatal(err)
	}
	hxBody, _ := io.ReadAll(hxOutage.Body)
	hxOutage.Body.Close()
	if hxOutage.StatusCode != http.StatusServiceUnavailable || strings.Count(string(hxBody), `id="dashboard-workspace"`) != 1 {
		t.Fatalf("HTMX outage must preserve its workspace target: status=%d body=%s", hxOutage.StatusCode, hxBody)
	}
	for _, cookie := range outage.Cookies() {
		if strings.HasSuffix(cookie.Name, "_auth") && cookie.MaxAge < 0 {
			t.Fatal("Admin outage cleared valid auth cookie")
		}
	}
	dashboardImpl.mu.Lock()
	dashboardImpl.admin = provider
	dashboardImpl.mu.Unlock()
	rows, _, err := provider.SearchAdmins(context.Background(), "other@example.test", admin.Page{Limit: 2})
	if err != nil || len(rows) != 1 {
		t.Fatalf("admin query rows=%d err=%v", len(rows), err)
	}
	inactive := false
	if _, err := provider.UpdateAdmin(context.Background(), rows[0].ID, admin.UpdateAdminInput{Active: &inactive}); err != nil {
		t.Fatal(err)
	}
	denied, err := client.Get(server.URL + "/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	denied.Body.Close()
	if denied.StatusCode != http.StatusSeeOther || denied.Header.Get("Location") != "/admin/login?return=overview" {
		t.Fatalf("inactive administrator response=%d location=%q", denied.StatusCode, denied.Header.Get("Location"))
	}
}

func TestSafeReturnTargetsStayOnRegisteredDashboardPages(t *testing.T) {
	m := &module{config: Config{BasePath: "/nested/admin", DefaultLandingPage: "overview"}, protectedRoutes: chi.NewRouter()}
	m.protectedRoutes.(*chi.Mux).Get("/overview", func(http.ResponseWriter, *http.Request) {})
	m.protectedRoutes.(*chi.Mux).Get("/components/reports/view", func(http.ResponseWriter, *http.Request) {})
	for _, value := range []string{"https://evil.test/", "//evil.test", "../login", "components/%2e%2e/login", "components/%2F%2Fevil", "components/reports/missing", "login", "assets/dashboard/dashboard.css", "logout", "%0d%0aLocation:evil"} {
		if got := m.safeReturnPath(value); got != "" {
			t.Errorf("accepted unsafe/unregistered return %q => %q", value, got)
		}
	}
	for _, value := range []string{"overview", "components/reports/view?tab=1"} {
		if got := m.safeReturnPath(value); got == "" {
			t.Errorf("rejected registered dashboard page %q", value)
		}
	}
	request := httptest.NewRequest(http.MethodGet, "/nested/administer/overview", nil)
	if got := m.returnPath(request); got != "" {
		t.Errorf("lookalike base path return=%q", got)
	}
}

type permissionFixture struct{ componentModule }

func (permissionFixture) GetAdminPermissionDefinitions() []admin.PermissionDefinition {
	return []admin.PermissionDefinition{{Key: "components.dashboard.secret", Name: "Secret reports", Description: "Test permission"}}
}

func TestCurrentPermissionChangesApplyImmediatelyAndNavigationIsFiltered(t *testing.T) {
	component := &testComponent{id: "reports", nav: []NavigationEntry{{ID: "secret", Label: "Secret reports", Path: "secret", RequiredPermissions: []string{"components.dashboard.secret"}}}, registerContext: func(r chi.Router, ctx *ComponentContext) {
		r.With(ctx.RequirePermissions("components.dashboard.secret")).Get("/secret", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	}}
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil, permissionFixture{componentModule{components: []Component{component}}})
	client := dashboardClient(t, server)
	account, err := provider.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: "limited@example.test", Name: "Limited Admin", Password: "limited password"})
	if err != nil {
		t.Fatal(err)
	}
	role, err := provider.CreateRole(context.Background(), admin.CreateRoleInput{Name: "Limited", Description: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.AssignRole(context.Background(), account.ID, role.ID); err != nil {
		t.Fatal(err)
	}
	loginForCredentials(t, client, server, "/admin", account.Email, "limited password")
	before, err := client.Get(server.URL + "/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	beforeBody, _ := io.ReadAll(before.Body)
	before.Body.Close()
	if strings.Contains(string(beforeBody), "Secret reports") {
		t.Fatal("hidden navigation entry was rendered")
	}
	denied, err := client.Get(server.URL + "/admin/components/reports/secret")
	if err != nil {
		t.Fatal(err)
	}
	denied.Body.Close()
	if denied.StatusCode != http.StatusForbidden {
		t.Fatalf("permission denial status=%d", denied.StatusCode)
	}
	if err := provider.AssignPermission(context.Background(), role.ID, "components.dashboard.secret"); err != nil {
		t.Fatal(err)
	}
	after, err := client.Get(server.URL + "/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	afterBody, _ := io.ReadAll(after.Body)
	after.Body.Close()
	if !strings.Contains(string(afterBody), "Secret reports") {
		t.Fatal("updated permission not reflected in navigation")
	}
	allowed, err := client.Get(server.URL + "/admin/components/reports/secret")
	if err != nil {
		t.Fatal(err)
	}
	allowed.Body.Close()
	if allowed.StatusCode != http.StatusNoContent {
		t.Fatalf("permission grant status=%d", allowed.StatusCode)
	}
}

func TestLoginFailureAndAdminRateLimitAreSafe(t *testing.T) {
	server, _, _ := newAuthFixtureWithLimit(t, Config{BasePath: "/admin"}, nil, admin.LoginRateLimitConfig{MaxAttempts: 1, Window: time.Minute, MaxTrackedEmails: 10})
	client := dashboardClient(t, server)
	page, err := client.Get(server.URL + "/admin/login")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	first := requestWithOrigin(t, client, server.URL, http.MethodPost, "/admin/login", url.Values{"email": {"root@example.test"}, "password": {"wrong-secret"}}, csrfField(string(body)))
	firstBody, _ := io.ReadAll(first.Body)
	first.Body.Close()
	if first.StatusCode != http.StatusUnauthorized || strings.Contains(string(firstBody), "wrong-secret") {
		t.Fatalf("credential failure status=%d body=%s", first.StatusCode, firstBody)
	}
	second := requestWithOrigin(t, client, server.URL, http.MethodPost, "/admin/login", url.Values{"email": {"root@example.test"}, "password": {"wrong-secret"}}, csrfField(string(firstBody)))
	second.Body.Close()
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("rate limit status=%d", second.StatusCode)
	}
}

func TestOversizedLoginBodyFailsSafely(t *testing.T) {
	server, _, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil)
	client := dashboardClient(t, server)
	page, err := client.Get(server.URL + "/admin/login")
	if err != nil {
		t.Fatal(err)
	}
	pageBody, _ := io.ReadAll(page.Body)
	page.Body.Close()
	form := url.Values{"email": {"root@example.test"}, "password": {strings.Repeat("a", (1<<20)+1)}}
	resp := requestWithOrigin(t, client, server.URL, http.MethodPost, "/admin/login", form, csrfField(string(pageBody)))
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || strings.Contains(string(body), "panic") {
		t.Fatalf("oversized login response=%d body=%s", resp.StatusCode, body)
	}
}

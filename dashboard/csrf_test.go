package dashboard

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestCSRFCoversLoginContinuationLogoutAndEveryUnsafeComponentMethod(t *testing.T) {
	var called atomic.Int32
	component := &testComponent{id: "mutations", register: func(r chi.Router) {
		for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
			r.MethodFunc(method, "/mutate", func(w http.ResponseWriter, _ *http.Request) { called.Add(1); w.WriteHeader(http.StatusNoContent) })
		}
	}}
	server, _, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil, componentModule{components: []Component{component}})
	client := dashboardClient(t, server)
	for _, path := range []string{"/admin/login", "/admin/login/continue"} {
		resp := requestWithOrigin(t, client, server.URL, http.MethodPost, path, url.Values{}, "")
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s missing token status=%d", path, resp.StatusCode)
		}
		resp.Body.Close()
	}
	loginForTest(t, client, server, "/admin")
	page, err := client.Get(server.URL + "/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	pageBody, _ := io.ReadAll(page.Body)
	page.Body.Close()
	token := csrfField(string(pageBody))
	if token == "" {
		t.Fatal("authenticated page omitted csrf field")
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		path := "/admin/components/mutations/mutate"
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader("value=x"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", server.URL)
		req.Header.Set("Referer", server.URL+"/admin/overview")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s missing token status=%d", method, resp.StatusCode)
		}
		req, _ = http.NewRequest(method, server.URL+path, strings.NewReader("value=x"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-CSRF-Token", token)
		req.Header.Set("Origin", server.URL)
		req.Header.Set("Referer", server.URL+"/admin/overview")
		resp, err = client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Errorf("%s valid header status=%d", method, resp.StatusCode)
		}
	}
	if called.Load() != 4 {
		t.Fatalf("component mutation calls=%d want 4", called.Load())
	}
	for _, tc := range []struct {
		path string
		form url.Values
	}{{"/admin/login", url.Values{"email": {"root@example.test"}, "password": {"pw"}}}, {"/admin/login/continue", url.Values{"continuation_token": {"x"}}}, {"/admin/logout", url.Values{}}} {
		resp := requestWithOrigin(t, client, server.URL, http.MethodPost, tc.path, tc.form, "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s missing token status=%d", tc.path, resp.StatusCode)
		}
	}
}

func TestCSRFRejectsCrossOriginAndCookieMismatch(t *testing.T) {
	server, _, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil)
	client := dashboardClient(t, server)
	loginForTest(t, client, server, "/admin")
	page, err := client.Get(server.URL + "/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	token := csrfField(string(body))
	post := func(origin, csrfToken string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, server.URL+"/admin/logout", strings.NewReader(""))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		req.Header.Set("Referer", server.URL+"/admin/overview")
		req.Header.Set("X-CSRF-Token", csrfToken)
		return mustDo(t, client, req)
	}
	cross := post("https://evil.example", token)
	cross.Body.Close()
	if cross.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin request status=%d", cross.StatusCode)
	}
	bad := post(server.URL, "malformed-token")
	bad.Body.Close()
	if bad.StatusCode != http.StatusForbidden {
		t.Fatalf("invalid token status=%d", bad.StatusCode)
	}
}
func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, e := url.Parse(s)
	if e != nil {
		t.Fatal(e)
	}
	return u
}
func mustDo(t *testing.T, client *http.Client, request *http.Request) *http.Response {
	t.Helper()
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func TestCSRFRequiresTokensOnPlainHTTPDevelopmentMode(t *testing.T) {
	server, _, _ := newAuthFixture(t, Config{BasePath: "/admin", InsecureCookies: true}, nil)
	client := dashboardClient(t, server)
	resp := requestWithOrigin(t, client, server.URL, http.MethodPost, "/admin/login", url.Values{"email": {"root@example.test"}, "password": {"pw"}}, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("plaintext request skipped CSRF: %d", resp.StatusCode)
	}
	login, err := client.Get(server.URL + "/admin/login")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(login.Body)
	login.Body.Close()
	good := requestWithOrigin(t, client, server.URL, http.MethodPost, "/admin/login", url.Values{"email": {"root@example.test"}, "password": {"correct horse battery staple"}}, csrfField(string(body)))
	good.Body.Close()
	if good.StatusCode != http.StatusSeeOther {
		t.Fatalf("valid local token status=%d", good.StatusCode)
	}
}

func TestCSRFCookieMismatchFailsWithOtherwiseValidFormToken(t *testing.T) {
	server, _, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil)
	client := dashboardClient(t, server)
	loginForTest(t, client, server, "/admin")
	page, err := client.Get(server.URL + "/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	token := csrfField(string(body))
	var authCookie, csrfCookie *http.Cookie
	for _, cookie := range client.Jar.Cookies(mustURL(t, server.URL+"/admin/logout")) {
		if strings.HasSuffix(cookie.Name, "_auth") {
			authCookie = cookie
		}
		if strings.HasSuffix(cookie.Name, "_csrf") {
			csrfCookie = cookie
		}
	}
	if authCookie == nil || csrfCookie == nil {
		t.Fatalf("missing cookies auth=%v csrf=%v", authCookie != nil, csrfCookie != nil)
	}
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/admin/logout", strings.NewReader(""))
	req.Header.Set("Origin", server.URL)
	req.Header.Set("X-CSRF-Token", token)
	req.Header.Set("Cookie", authCookie.Name+"="+authCookie.Value+"; "+csrfCookie.Name+"=mismatched")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie mismatch status=%d", resp.StatusCode)
	}
}

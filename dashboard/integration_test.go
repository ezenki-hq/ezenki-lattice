package dashboard_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/dashboard/examples/components"
	"github.com/ezenki-hq/ezenki-lattice/data"
	latticehttp "github.com/ezenki-hq/ezenki-lattice/http"
	"github.com/go-chi/chi/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing/fstest"
)

type countedExampleProvider struct {
	*components.Module
	calls atomic.Int32
}

func (p *countedExampleProvider) GetDashboardComponents() []dashboard.Component {
	p.calls.Add(1)
	return p.Module.GetDashboardComponents()
}

type integrationHealth struct{}

func (integrationHealth) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (integrationHealth) GetEndpointKeys() []string { return []string{"first", "second"} }
func (integrationHealth) RegisterRoutes(_ huma.API, r chi.Router) {
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
}

func TestNestedDashboardHTTPIntegration(t *testing.T) {
	reserve := func() string {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		a := l.Addr().String()
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		return a
	}
	first, second := reserve(), reserve()
	for first == second {
		second = reserve()
	}
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "dashboard-integration.sqlite")+"?_foreign_keys=on"), &gorm.Config{})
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
	admins, err := admin.New(admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "dashboard-integration", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute, InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: "root@example.test", Name: "Root Admin", Password: "correct horse battery staple"}})
	if err != nil {
		t.Fatal(err)
	}
	examples := &countedExampleProvider{Module: components.New()}
	branding := fstest.MapFS{"brand/logo.svg": {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)}, "brand/favicon.svg": {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)}}
	dash, err := dashboard.New(dashboard.Config{BasePath: "/ops/lattice", EndpointKeys: []string{"first", "second"}, ApplicationName: "Configured Operations", Branding: dashboard.Branding{FS: branding, Logo: "brand/logo.svg", Favicon: "brand/favicon.svg"}, DefaultLandingPage: "components/example-tools/nested/check?source=default", CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	httpModule := latticehttp.New(latticehttp.Config{Endpoints: map[string]string{"first": first, "second": second}, Listeners: map[string]latticehttp.ListenerConfig{first: {ReadHeaderTimeout: time.Second}, second: {ReadHeaderTimeout: time.Second}}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"data": store, "admin": admins, "dashboard": dash, "third-party": examples, "http": httpModule, "health": integrationHealth{}})
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Core shutdown: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("Core did not stop after context cancellation")
		}
	}()
	clientFor := func(base string) *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	clients := []*http.Client{clientFor(first), clientFor(second)}
	for i, address := range []string{first, second} {
		deadline := time.Now().Add(5 * time.Second)
		for {
			resp, err := clients[i].Get("http://" + address + "/healthz")
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode == 204 {
					break
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("listener %s never became ready: %v", address, err)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if got := examples.calls.Load(); got != 1 {
		t.Fatalf("component discovery ran %d times across two listeners", got)
	}
	accounts, err := admins.ListAdmins(ctx, admin.Page{})
	if err != nil || len(accounts) != 1 {
		t.Fatalf("accounts=%v err=%v", accounts, err)
	}
	token, err := admins.GenerateToken(ctx, accounts[0].ID, admin.TokenOptions{ExpiresIn: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{first, second} {
		client := clientFor(address)
		origin := "http://" + address
		client.Jar.SetCookies(mustURL(t, origin), []*http.Cookie{{Name: "lattice_ops_lattice_auth", Value: token, Path: "/ops/lattice"}})
		root, err := client.Get(origin + "/ops/lattice/")
		if err != nil {
			t.Fatal(err)
		}
		root.Body.Close()
		if root.StatusCode != http.StatusSeeOther || root.Header.Get("Location") != "/ops/lattice/components/example-tools/nested/check?source=default" {
			t.Fatalf("landing redirect: status=%d location=%q", root.StatusCode, root.Header.Get("Location"))
		}
		page, err := client.Get(origin + "/ops/lattice/components/example-tools/")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(page.Body)
		page.Body.Close()
		if page.StatusCode != 200 || !strings.Contains(string(body), "Configured Operations") || !strings.Contains(string(body), "Example tools") {
			t.Fatalf("component page status=%d body=%s", page.StatusCode, body)
		}
		unsupported, requestErr := http.NewRequest(http.MethodOptions, origin+"/ops/lattice/components/example-tools/", nil)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		methodResponse, requestErr := client.Do(unsupported)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		methodResponse.Body.Close()
		if methodResponse.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("unsupported method status=%d", methodResponse.StatusCode)
		}
		for _, asset := range []string{"/ops/lattice/assets/branding/logo.svg", "/ops/lattice/assets/branding/favicon.svg", "/ops/lattice/assets/components/example-tools/tools/app.css"} {
			r, e := client.Get(origin + asset)
			if e != nil {
				t.Fatal(e)
			}
			r.Body.Close()
			if r.StatusCode != 200 {
				t.Errorf("asset %s status=%d", asset, r.StatusCode)
			}
		}
		protected := clientFor(address)
		r, e := protected.Get(origin + "/ops/lattice/assets/components/example-tools/tools/app.js")
		if e != nil {
			t.Fatal(e)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusSeeOther {
			t.Errorf("unauthenticated component asset status=%d", r.StatusCode)
		}
		notFound, e := client.Get(origin + "/ops/lattice/components/example-tools/no-such-route")
		if e != nil {
			t.Fatal(e)
		}
		notFound.Body.Close()
		if notFound.StatusCode != http.StatusNotFound {
			t.Errorf("unknown route status=%d", notFound.StatusCode)
		}
	}
	if examples.calls.Load() != 1 {
		t.Errorf("component discovery count changed to %d", examples.calls.Load())
	}
}
func mustURL(t *testing.T, value string) *url.URL {
	t.Helper()
	u, err := url.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

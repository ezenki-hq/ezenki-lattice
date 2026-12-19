package components_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/dashboard/examples/components"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/go-chi/chi/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stopModule struct{ cancel context.CancelFunc }

func (s stopModule) Run(context.Context, *core.ModuleManager, string) error { s.cancel(); return nil }

func TestExternalComponentsRegisterIsolatedRoutesTemplatesAndAssets(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "example.sqlite")+"?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(admin.Models()...); err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	admins, err := admin.New(admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "external-example-test", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute, InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: "root@example.test", Name: "Root", Password: "a sufficiently long test password"}})
	if err != nil {
		t.Fatal(err)
	}
	dash, err := dashboard.New(dashboard.Config{BasePath: "/ops/lattice", EndpointKeys: []string{"ui"}, CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	modules := map[string]core.Module{"data": store, "admin": admins, "dashboard": dash, "third-party": components.New(), "stop": stopModule{cancel}}
	if err = core.RunLattice(ctx, modules); err != nil {
		t.Fatal(err)
	}
	accounts, err := admins.ListAdmins(context.Background(), admin.Page{})
	if err != nil || len(accounts) != 1 {
		t.Fatalf("accounts=%v err=%v", accounts, err)
	}
	token, err := admins.GenerateToken(context.Background(), accounts[0].ID, admin.TokenOptions{ExpiresIn: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	limited, err := admins.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: "limited@example.test", Name: "Limited", Password: "a sufficiently long password"})
	if err != nil {
		t.Fatal(err)
	}
	limitedToken, err := admins.GenerateToken(context.Background(), limited.ID, admin.TokenOptions{ExpiresIn: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	dash.RegisterRoutes(nil, router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := &http.Client{Transport: server.Client().Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, tc := range []struct{ path, marker string }{{"/ops/lattice/components/example-reports/", "Demo only · report summary"}, {"/ops/lattice/components/example-reports/nested/detail", "Demo only · nested route"}, {"/ops/lattice/components/example-tools/", "Demo only · tools status"}, {"/ops/lattice/components/example-tools/nested/check", "Demo only · nested route"}} {
		req, _ := http.NewRequest(http.MethodGet, server.URL+tc.path, nil)
		req.AddCookie(&http.Cookie{Name: "lattice_ops_lattice_auth", Value: token, Path: "/ops/lattice"})
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), tc.marker) {
			t.Fatalf("GET %s: status=%d body=%s", tc.path, resp.StatusCode, body)
		}
		if tc.path == "/ops/lattice/components/example-reports/" {
			for _, assetURL := range []string{"/assets/components/example-reports/reports/app.css", "/assets/components/example-tools/tools/app.css", "/assets/components/example-reports/reports/app.js", "/assets/components/example-tools/tools/app.js"} {
				if strings.Count(string(body), assetURL) != 1 {
					t.Fatalf("asset %s was not included exactly once", assetURL)
				}
			}
			if strings.Index(string(body), "example-reports/reports/app.css") > strings.Index(string(body), "example-tools/tools/app.css") {
				t.Fatal("component CSS order is not deterministic")
			}
		}
	}
	for _, tc := range []struct{ path, needle string }{{"/ops/lattice/assets/components/example-reports/reports/app.css", ".lattice-example"}, {"/ops/lattice/assets/components/example-tools/tools/app.css", ".lattice-example"}, {"/ops/lattice/assets/components/example-reports/reports/app.js", "examplePanel"}, {"/ops/lattice/assets/components/example-tools/tools/app.js", "example-dialog-open"}} {
		req, _ := http.NewRequest(http.MethodGet, server.URL+tc.path, nil)
		req.AddCookie(&http.Cookie{Name: "lattice_ops_lattice_auth", Value: token, Path: "/ops/lattice"})
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), tc.needle) {
			t.Fatalf("GET %s: status=%d content=%s", tc.path, resp.StatusCode, body)
		}
	}
	unauth, err := client.Get(server.URL + "/ops/lattice/components/example-reports/")
	if err != nil {
		t.Fatal(err)
	}
	unauth.Body.Close()
	if unauth.StatusCode != http.StatusSeeOther {
		t.Fatalf("unauth component status=%d", unauth.StatusCode)
	}
	for _, path := range []string{"/ops/lattice/components/example-reports/", "/ops/lattice/components/example-tools/"} {
		req, _ := http.NewRequest(http.MethodGet, server.URL+path, nil)
		req.AddCookie(&http.Cookie{Name: "lattice_ops_lattice_auth", Value: limitedToken, Path: "/ops/lattice"})
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("permission-gated GET %s status=%d", path, resp.StatusCode)
		}
	}
	overviewReq, _ := http.NewRequest(http.MethodGet, server.URL+"/ops/lattice/overview", nil)
	overviewReq.AddCookie(&http.Cookie{Name: "lattice_ops_lattice_auth", Value: limitedToken, Path: "/ops/lattice"})
	overview, err := client.Do(overviewReq)
	if err != nil {
		t.Fatal(err)
	}
	overviewBody, readErr := io.ReadAll(overview.Body)
	overview.Body.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if overview.StatusCode != http.StatusOK || strings.Contains(string(overviewBody), "Example report summary") || strings.Contains(string(overviewBody), "Report detail") || strings.Contains(string(overviewBody), "Example reports") {
		t.Fatalf("unauthorized navigation/widget leaked into overview: status=%d body=%s", overview.StatusCode, overviewBody)
	}
	if len(components.New().GetDashboardComponents()) != 2 {
		t.Fatal("example module did not expose both components")
	}
}

func TestExternalAuthenticationActionAdapterUsesPublicAPI(t *testing.T) {
	action := dashboard.AuthenticationActionUI{
		Resources: dashboard.Resources{Templates: fstest.MapFS{"challenge.gohtml": {Data: []byte(`{{define "challenge"}}Enter code{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}},
		Template:  "challenge",
		Data: func(_ context.Context, raw json.RawMessage) (any, error) {
			var data map[string]string
			err := json.Unmarshal(raw, &data)
			return data, err
		},
		Parse: func(r *http.Request) (any, error) {
			if err := r.ParseForm(); err != nil {
				return nil, err
			}
			return map[string]string{"code": r.PostForm.Get("code")}, nil
		},
	}
	config := dashboard.Config{CSRFKey: []byte("abcdef0123456789abcdef0123456789"), AuthenticationActions: map[string]dashboard.AuthenticationActionUI{"verify.code": action}}
	if _, err := dashboard.New(config); err != nil {
		t.Fatalf("public authentication action config: %v", err)
	}
}

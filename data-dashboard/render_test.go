package datadashboard

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
)

func TestExplorerRendering(t *testing.T) {
	db, _, portal, mod, root := renderFixture(t)
	secret := "RENDER_SECRET_1fd2"
	if err := db.Create(&httpDashboardItem{Name: "Visible record", Secret: secret}).Error; err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	portal.RegisterRoutes(nil, router)
	server := httptest.NewServer(router)
	defer server.Close()
	client, _ := dashboardClientFor(t, server.URL, root)
	response := dashboardRequest(t, client, http.MethodGet, server.URL+"/ops/lattice/components/data/?model=items", nil, "")
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	text := string(body)
	if response.StatusCode != 200 || strings.Count(text, `id="dashboard-workspace"`) != 1 || !strings.Contains(text, "Data Explorer") || !strings.Contains(text, "Browse and manage records in registered data models.") || !strings.Contains(text, "Visible record") || !strings.Contains(text, "••••••••") || strings.Contains(text, secret) {
		t.Fatalf("workspace render status=%d body=%s", response.StatusCode, text)
	}
	if strings.Count(text, "Ezenki Lattice") < 1 || !strings.Contains(text, "/assets/components/data/app.css") || !strings.Contains(text, "/assets/components/data/app.js") {
		t.Fatalf("portal shell or component assets missing: %s", text)
	}
	request, _ := http.NewRequest(http.MethodGet, server.URL+"/ops/lattice/components/data/?model=items", nil)
	request.Header.Set("HX-Request", "true")
	fragment := dashboardDo(t, client, request)
	fragmentBody, _ := io.ReadAll(fragment.Body)
	fragment.Body.Close()
	if fragment.StatusCode != 200 || strings.Count(string(fragmentBody), `id="dashboard-workspace"`) != 1 || strings.Contains(string(fragmentBody), `<aside class="sidebar"`) {
		t.Fatalf("HTMX fragment status=%d body=%s", fragment.StatusCode, fragmentBody)
	}
	resources := mod.component.DashboardResources()
	for _, name := range resources.Stylesheets {
		f, e := resources.Assets.Open(name)
		if e != nil {
			t.Fatal(e)
		}
		f.Close()
	}
	for _, name := range resources.Scripts {
		f, e := resources.Assets.Open(name)
		if e != nil {
			t.Fatal(e)
		}
		f.Close()
	}
}

func TestDrawerAndSchemaRendering(t *testing.T) {
	db, store, portal, mod, root := renderFixture(t)
	item := httpDashboardItem{Name: "Drawer record", Secret: "DRAWER_SENTINEL"}
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	key, err := mod.keys.Encode(store.GetModels()["items"], &item)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	portal.RegisterRoutes(nil, router)
	server := httptest.NewServer(router)
	defer server.Close()
	client, _ := dashboardClientFor(t, server.URL, root)
	for _, path := range []string{"?model=items&drawer=create", "?model=items&drawer=edit&record_model=items&record=" + key, "?model=items&tab=schema"} {
		response := dashboardRequest(t, client, http.MethodGet, server.URL+"/ops/lattice/components/data/"+path, nil, "")
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		text := string(body)
		if response.StatusCode != 200 || strings.Count(text, `id="dashboard-workspace"`) != 1 || strings.Contains(text, item.Secret) {
			t.Fatalf("drawer/schema %s status=%d body=%s", path, response.StatusCode, text)
		}
		if strings.Contains(path, "drawer=create") && !strings.Contains(text, `name="target_model" value="items"`) {
			t.Fatalf("create drawer missing typed target: %s", text)
		}
		if strings.Contains(path, "drawer=edit") && (!strings.Contains(text, "Leave blank to keep the existing value.") || !strings.Contains(text, `name="field.Secret"`)) {
			t.Fatalf("edit drawer missing safe sensitive replacement: %s", text)
		}
		if strings.Contains(path, "tab=schema") && (!strings.Contains(text, "Sensitive") || !strings.Contains(text, "Secret")) {
			t.Fatalf("schema metadata missing: %s", text)
		}
	}
}

func TestEmbeddedAssets(t *testing.T) {
	resources := (&component{owner: &module{}}).DashboardResources()
	css, err := io.ReadAll(mustOpen(t, resources.Assets, "app.css"))
	if err != nil {
		t.Fatal(err)
	}
	js, err := io.ReadAll(mustOpen(t, resources.Assets, "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), ".lattice-data") || !strings.Contains(string(js), "htmx:afterSwap") || strings.Contains(string(js), "window.htmx =") {
		t.Fatalf("unexpected component asset output")
	}
	if strings.Contains(string(css), ".sidebar{") {
		t.Fatal("component CSS escaped the dashboard component boundary")
	}
}

func mustOpen(t *testing.T, fs fs.FS, name string) fs.File {
	t.Helper()
	f, err := fs.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func renderFixture(t *testing.T) (*gorm.DB, data.Module, dashboard.Module, *module, string) {
	db, store, _, portal, mod, root := dashboardHTTPFixture(t)
	return db, store, portal, mod, root
}

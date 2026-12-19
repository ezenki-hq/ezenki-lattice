package dashboard

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func requestBody(handler http.Handler, path string) (string, int) {
	r := httptest.NewRecorder()
	handler.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
	return r.Body.String(), r.Code
}

func TestResourcesTemplateIsolation(t *testing.T) {
	first := Resources{Templates: fstest.MapFS{"page.gohtml": {Data: []byte(`{{define "content"}}first {{dashName}}{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}, Funcs: map[string]any{"dashName": func() string { return "reports" }}}
	second := Resources{Templates: fstest.MapFS{"page.gohtml": {Data: []byte(`{{define "content"}}second {{dashName}}{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}, Funcs: map[string]any{"dashName": func() string { return "tools" }}}
	for _, tc := range []struct {
		id, want  string
		resources Resources
	}{{"reports", "first reports", first}, {"tools", "second tools", second}} {
		tmpl, err := prepareResources(tc.id, tc.resources)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		if err := tmpl.ExecuteTemplate(&b, "content", nil); err != nil {
			t.Fatal(err)
		}
		if b.String() != tc.want {
			t.Errorf("%s template = %q", tc.id, b.String())
		}
		var helper strings.Builder
		if err := tmpl.ExecuteTemplate(&helper, "dashboard.button", ButtonView{Label: "Open", URL: "/admin", Variant: "primary"}); err != nil || !strings.Contains(helper.String(), "Open") {
			t.Errorf("shared helper not available: output=%q err=%v", helper.String(), err)
		}
	}
	for _, resources := range []Resources{
		{Templates: fstest.MapFS{"x.gohtml": {Data: []byte(`{{define "dashboard.shell"}}override{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}},
		{Templates: fstest.MapFS{"x.gohtml": {Data: []byte(`{{define "content"}}{{broken}}{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}},
		{Templates: fstest.MapFS{"x.gohtml": {Data: []byte(`broken`)}}, TemplatePatterns: []string{"missing*.gohtml"}},
		{Funcs: map[string]any{"bad": nil}},
		{Funcs: map[string]any{"dashboardURL": func() string { return "/" }}},
	} {
		if _, err := prepareResources("reports", resources); err == nil {
			t.Errorf("accepted invalid templates: %+v", resources)
		}
	}
}

func TestAssetsNamespaces(t *testing.T) {
	first := Resources{Assets: fstest.MapFS{"app.js": {Data: []byte("reports")}, "app.css": {Data: []byte(".reports{}")}, "nested/image.svg": {Data: []byte("<svg/>")}, "secret.gohtml": {Data: []byte("secret")}}, Stylesheets: []string{"app.css"}, Scripts: []string{"app.js"}}
	second := Resources{Assets: fstest.MapFS{"app.js": {Data: []byte("tools")}, "app.css": {Data: []byte(".tools{}")}}, Stylesheets: []string{"app.css"}, Scripts: []string{"app.js"}}
	for _, tc := range []struct {
		id         string
		r          Resources
		file, want string
	}{{"reports", first, "app.js", "reports"}, {"tools", second, "app.js", "tools"}} {
		h, err := assetHandler("/admin/assets/components/"+tc.id+"/", tc.r.Assets, []string{tc.r.Scripts[0], tc.r.Stylesheets[0]})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/assets/components/"+tc.id+"/"+tc.file, nil))
		got, code := rec.Body.String(), rec.Code
		if code != 200 || got != tc.want {
			t.Fatalf("%s asset=%q status=%d", tc.id, got, code)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
			t.Errorf("asset headers: %v", rec.Header())
		}
	}
	for _, name := range []string{"../secret.gohtml", "%2e%2e/secret.gohtml", "nested/", "secret.gohtml"} {
		h, _ := assetHandler("/assets/components/reports/", first.Assets, nil)
		if _, code := requestBody(h, "/assets/components/reports/"+name); code == 200 {
			t.Errorf("served forbidden asset path %q", name)
		}
	}
}

func TestAssetEntryPathsRejectUnsafeFiles(t *testing.T) {
	for _, entry := range []string{"../x.css", "missing.css", "x.gohtml", ".", ""} {
		if err := validateAssetEntries(fstest.MapFS{"x.css": {Data: []byte("x")}}, []string{entry}); err == nil {
			t.Errorf("accepted entry %q", entry)
		}
	}
	if err := validateAssetEntries(fstest.MapFS{"x.css": {Data: []byte("x")}}, []string{"x.css"}); err != nil {
		t.Fatal(err)
	}
}

func TestAssetsWithoutFilesystemReturnNotFound(t *testing.T) {
	handler, err := assetHandler("/admin/assets/components/empty/", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/assets/components/empty/missing.js", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing component asset status=%d body=%q", response.Code, response.Body.String())
	}
}

func TestComponentAssetURLValidatesDeclaredAsset(t *testing.T) {
	ctx := &ComponentContext{componentID: "reports", basePath: "/ops/lattice", resources: Resources{Assets: fstest.MapFS{"nested/chart.svg": {Data: []byte("<svg/>")}}}}
	got, err := ctx.AssetURL("nested/chart.svg")
	if err != nil || got != "/ops/lattice/assets/components/reports/nested/chart.svg" {
		t.Fatalf("AssetURL=%q err=%v", got, err)
	}
	for _, name := range []string{"", "../secret.svg", "nested/missing.svg", ".hidden.svg"} {
		if got, err := ctx.AssetURL(name); err == nil {
			t.Errorf("AssetURL(%q)=%q; want error", name, got)
		}
	}
}

func TestEmbeddedResourcesComplete(t *testing.T) {
	files := EmbeddedFiles()
	for _, name := range []string{
		"static/dist/dashboard.css", "static/dist/dashboard.js", "static/dist/runtime.js",
		"static/dist/brand/logo.svg", "static/dist/brand/favicon.svg",
	} {
		data, err := fs.ReadFile(files, name)
		if err != nil || len(data) == 0 {
			t.Fatalf("embedded %s: bytes=%d err=%v", name, len(data), err)
		}
		if strings.Contains(strings.ToLower(string(data)), "cdn.") || strings.Contains(strings.ToLower(string(data)), "fonts.googleapis.com") {
			t.Errorf("embedded %s references a remote dependency", name)
		}
	}
	err := fs.WalkDir(files, "templates", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		for _, tag := range regexp.MustCompile(`(?i)<script\b[^>]*>`).FindAllString(string(body), -1) {
			if !strings.Contains(strings.ToLower(tag), " src=") {
				t.Errorf("template %s contains inline executable JavaScript", name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAdminHTMXWorkspaceTargetsUseOuterSwap(t *testing.T) {
	adminTemplates, err := fs.Sub(embeddedFiles, "templates/admins")
	if err != nil {
		t.Fatal(err)
	}
	err = fs.WalkDir(adminTemplates, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := fs.ReadFile(adminTemplates, name)
		if err != nil {
			return err
		}
		unmatched := strings.ReplaceAll(string(body), `hx-target="#dashboard-workspace" hx-swap="outerHTML"`, "")
		if strings.Contains(unmatched, `hx-target="#dashboard-workspace"`) {
			t.Errorf("%s targets a complete workspace fragment without outerHTML swap", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBrandingServesOnlyConfiguredOverrides(t *testing.T) {
	files := fstest.MapFS{"logo.svg": {Data: []byte("logo")}, "favicon.svg": {Data: []byte("icon")}, "secret.txt": {Data: []byte("secret")}}
	h := brandingHandler("/admin/assets/branding/", Branding{FS: files, Logo: "logo.svg", Favicon: "favicon.svg"})
	for _, name := range []string{"logo.svg", "favicon.svg"} {
		body, code := requestBody(h, "/admin/assets/branding/"+name)
		if code != 200 || body == "" {
			t.Fatalf("branding %s: code=%d body=%q", name, code, body)
		}
	}
	for _, name := range []string{"secret.txt", "../logo.svg", ".hidden"} {
		if body, code := requestBody(h, "/admin/assets/branding/"+name); code == 200 || body == "secret" {
			t.Errorf("served branding path %q", name)
		}
	}
}

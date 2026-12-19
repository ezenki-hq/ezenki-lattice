package dashboard

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"testing/fstest"
)

func TestRenderingFullFragmentAndHistory(t *testing.T) {
	resources := Resources{Templates: fstest.MapFS{"page.gohtml": {Data: []byte(`{{define "page"}}<article><h1>{{.Data.Title}}</h1><span>{{.Administrator.Name}}</span></article>{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}}
	tmpl, err := prepareResources("reports", resources)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &ComponentContext{componentID: "reports", basePath: "/admin", applicationName: "Lattice", templates: tmpl, administrator: admin.Admin{Name: "Ada"}, navigation: []NavigationItem{{ComponentID: "reports", NavigationEntry: NavigationEntry{ID: "reports", Label: "Reports", Path: ""}, URL: "/admin/components/reports/", Active: true}}}
	for _, tc := range []struct {
		name    string
		headers map[string]string
		full    bool
	}{
		{"full", nil, true}, {"fragment", map[string]string{"HX-Request": "true"}, false},
		{"history", map[string]string{"HX-Request": "true", "HX-History-Restore-Request": "true"}, true},
		{"history-alone", map[string]string{"HX-History-Restore-Request": "true"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/admin/components/reports/", nil)
			for k, v := range tc.headers {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			w.Header().Add("Vary", "Accept-Encoding")
			if err := ctx.Render(w, r, Page{Template: "page", Title: "Report title", NavigationID: "reports", Breadcrumbs: []Breadcrumb{{Label: "Bad", URL: "javascript:alert(1)"}}, Data: map[string]string{"Title": "Monthly"}}); err != nil {
				t.Fatal(err)
			}
			body := w.Body.String()
			if strings.Contains(body, `href="javascript:`) {
				t.Errorf("unsafe breadcrumb URL rendered: %s", body)
			}
			if w.Code != 200 || !strings.Contains(body, "Monthly") || !strings.Contains(body, "Ada") {
				t.Fatalf("status/body %d %s", w.Code, body)
			}
			if tc.full && (!strings.Contains(body, "<!doctype html>") || !strings.Contains(body, "dashboard-workspace")) {
				t.Errorf("expected document shell: %s", body)
			}
			if !tc.full && (strings.Contains(body, "<!doctype html>") || !strings.Contains(body, "hx-swap-oob") || !strings.Contains(body, "dashboard-workspace") || !strings.Contains(body, `id="dashboard-breadcrumbs" hx-swap-oob="outerHTML"`)) {
				t.Errorf("expected workspace fragment and OOB navigation: %s", body)
			}
			if w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "HX-Request") || !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "HX-History-Restore-Request") || !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Accept-Encoding") {
				t.Errorf("cache/vary headers: %v", w.Header())
			}
		})
	}
}

func TestRenderingEscapesAndBuffersFailures(t *testing.T) {
	resources := Resources{Templates: fstest.MapFS{"page.gohtml": {Data: []byte(`{{define "page"}}<b>{{.Title}}</b>{{end}}`)}, "bad.gohtml": {Data: []byte(`{{define "bad"}}{{call .Data}}{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}}
	tmpl, err := prepareResources("reports", resources)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &ComponentContext{componentID: "reports", basePath: "/admin", applicationName: "<img>", templates: tmpl}
	w := httptest.NewRecorder()
	if err := ctx.Render(w, httptest.NewRequest("GET", "/", nil), Page{Template: "page", Title: `<script>alert(1)</script>`}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(w.Body.String(), "<script>alert") || strings.Contains(w.Body.String(), "<img>") {
		t.Fatalf("unescaped title: %s", w.Body.String())
	}
	w = httptest.NewRecorder()
	err = ctx.Render(w, httptest.NewRequest("GET", "/", nil), Page{Template: "bad", Data: struct{}{}})
	if err == nil || w.Body.Len() != 0 || w.Code != 200 {
		t.Fatalf("render failure committed response: err=%v code=%d body=%q", err, w.Code, w.Body.String())
	}
	for _, status := range []int{403, 404, 405, 422, 500} {
		for _, hx := range []bool{false, true} {
			w = httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/", nil)
			if hx {
				req.Header.Set("HX-Request", "true")
			}
			ctx.Error(w, req, status, "sensitive SQL detail")
			if w.Code != status || strings.Contains(w.Body.String(), "sensitive SQL") || (!hx && !strings.Contains(w.Body.String(), "<!doctype html>")) || (hx && strings.Contains(w.Body.String(), "<!doctype html>")) {
				t.Errorf("unsafe error status=%d hx=%v body=%s", w.Code, hx, w.Body.String())
			}
			if hx && strings.Count(w.Body.String(), `id="dashboard-workspace"`) != 1 {
				t.Errorf("error fragment must preserve the workspace replacement target: %s", w.Body.String())
			}
		}
	}
}

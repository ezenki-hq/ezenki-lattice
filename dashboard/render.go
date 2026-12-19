package dashboard

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/gorilla/csrf"
	"html/template"
	"net/http"
	"strings"

	"github.com/ezenki-hq/ezenki-lattice/admin"
)

type Breadcrumb struct{ Label, URL string }
type Page struct {
	Template, Title, NavigationID string
	Breadcrumbs                   []Breadcrumb
	Data                          any
	Status                        int
}
type PageView struct {
	ApplicationName, Title, BasePath, ComponentID, ComponentPath, AssetPath string
	ComponentStyles, ComponentScripts                                       []string
	ReturnPath, ContinuationToken, ActionKey                                string
	ActionData                                                              any
	Error                                                                   string
	ActiveNavigation, CSRFToken                                             string
	Administrator                                                           admin.Admin
	CSRFField                                                               template.HTML
	Breadcrumbs                                                             []Breadcrumb
	Navigation                                                              []NavigationItem
	NavigationGroups                                                        []NavigationGroup
	Data                                                                    any
}
type shellView struct {
	PageView
	Content          template.HTML
	FullDocument     bool
	Widgets          []WidgetView
	OverviewFallback []NavigationItem
}

var dashboardTemplate = template.Must(template.New("dashboard").Funcs(template.FuncMap{"dashboardURL": func(base, rel string) (string, error) { return resolveURL(base, rel) }}).ParseFS(embeddedFiles, "templates/shell/*.gohtml", "templates/helpers/*.gohtml", "templates/auth/*.gohtml"))

func (c *ComponentContext) Render(w http.ResponseWriter, r *http.Request, page Page) error {
	if c.templates == nil {
		return fmt.Errorf("component %q has no templates", c.componentID)
	}
	identity, ok := Administrator(r.Context())
	if !ok {
		identity = c.administrator
	}
	view := PageView{ApplicationName: c.applicationName, Title: page.Title, BasePath: c.basePath, ComponentID: c.componentID, ComponentPath: "/components/" + c.componentID, AssetPath: "/assets/components/" + c.componentID, Administrator: identity, ActiveNavigation: page.NavigationID, Data: page.Data, ComponentStyles: c.componentStyles, ComponentScripts: c.componentScripts, CSRFToken: csrf.Token(r), CSRFField: csrf.TemplateField(r)}
	for _, crumb := range page.Breadcrumbs {
		if crumb.URL != "" {
			if resolved, err := c.URL(strings.TrimPrefix(crumb.URL, "/")); err == nil {
				crumb.URL = resolved
			} else {
				crumb.URL = ""
			}
		}
		view.Breadcrumbs = append(view.Breadcrumbs, crumb)
	}
	for _, item := range c.navigation {
		if len(item.RequiredPermissions) > 0 {
			ok, err := c.HasPermissions(r, item.RequiredPermissions...)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
		}
		item.Active = item.ComponentID == c.componentID && item.ID == page.NavigationID
		view.Navigation = append(view.Navigation, item)
	}
	view.NavigationGroups = groupNavigation(view.Navigation)
	var content bytes.Buffer
	if err := c.templates.ExecuteTemplate(&content, page.Template, view); err != nil {
		return fmt.Errorf("render component %q template %q: %w", c.componentID, page.Template, err)
	}
	return renderShell(w, r, view, template.HTML(content.String()), page.Status, nil, nil)
}

func renderShell(w http.ResponseWriter, r *http.Request, view PageView, content template.HTML, status int, widgets []WidgetView, fallback []NavigationItem) error {
	full := r.Header.Get("HX-History-Restore-Request") == "true" || r.Header.Get("HX-Request") != "true"
	shell := shellView{PageView: view, Content: content, FullDocument: full, Widgets: widgets, OverviewFallback: fallback}
	tmpl := "dashboard.fragment"
	if full {
		tmpl = "dashboard.shell"
	}
	var output bytes.Buffer
	if err := dashboardTemplate.ExecuteTemplate(&output, tmpl, shell); err != nil {
		return fmt.Errorf("render dashboard shell: %w", err)
	}
	mergeVary(w.Header(), "HX-Request")
	mergeVary(w.Header(), "HX-History-Restore-Request")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, err := w.Write(output.Bytes())
	return err
}

func (c *ComponentContext) Error(w http.ResponseWriter, r *http.Request, status int, message string) {
	_ = message
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	title := http.StatusText(status)
	if title == "" {
		title = "Request failed"
	}
	view := ErrorView{BasePath: c.basePath, Status: status, Title: title, Message: "The request could not be completed."}
	var body bytes.Buffer
	full := r.Header.Get("HX-History-Restore-Request") == "true" || r.Header.Get("HX-Request") != "true"
	if full {
		_ = dashboardTemplate.ExecuteTemplate(&body, "dashboard.error-document", view)
	} else {
		_ = dashboardTemplate.ExecuteTemplate(&body, "dashboard.error-page", view)
	}
	mergeVary(w.Header(), "HX-Request")
	mergeVary(w.Header(), "HX-History-Restore-Request")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body.Bytes())
}

func (c *ComponentContext) Redirect(w http.ResponseWriter, r *http.Request, relative string) {
	location, err := c.DashboardURL(relative)
	if err != nil {
		http.Error(w, "invalid dashboard destination", http.StatusBadRequest)
		return
	}
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" {
		body, _ := json.Marshal(map[string]string{"path": location, "target": "#dashboard-workspace", "swap": "outerHTML"})
		w.Header().Set("HX-Location", string(body))
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func (c *ComponentContext) DashboardURL(relative string) (string, error) {
	if relative == "" {
		return c.basePath + "/", nil
	}
	return resolveURL(c.basePath, relative)
}

func mergeVary(header http.Header, value string) {
	for _, line := range header.Values("Vary") {
		for _, item := range strings.Split(line, ",") {
			if strings.EqualFold(strings.TrimSpace(item), value) {
				return
			}
		}
	}
	header.Add("Vary", value)
}

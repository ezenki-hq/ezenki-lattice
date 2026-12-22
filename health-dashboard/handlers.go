package healthdashboard

import (
	"net/http"
	"sort"

	"github.com/ezenki-hq/ezenki-lattice/dashboard"
)

type row struct{ Name, Status, Duration, Error string }
type pageData struct {
	Rows      []row
	CanRun    bool
	Aggregate string
}

func (m *module) render(c *dashboard.ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		names := m.checks.List()
		sort.Strings(names)
		rows := make([]row, 0, len(names))
		for _, name := range names {
			rows = append(rows, row{Name: name, Status: "Not checked", Duration: "—", Error: "—"})
		}
		m.renderPage(c, w, r, pageData{Rows: rows, CanRun: m.canRun(c, r)})
	}
}
func (m *module) checkAll(c *dashboard.ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		results := m.checks.CheckAll(r.Context())
		names := m.checks.List()
		sort.Strings(names)
		rows := make([]row, 0, len(names))
		healthy := true
		for _, name := range names {
			result := results[name]
			item := row{Name: name, Duration: result.Duration.String()}
			if result.Error != nil {
				item.Status = "Unhealthy"
				item.Error = result.Error.Error()
				healthy = false
			} else {
				item.Status = "Healthy"
				item.Error = "—"
			}
			rows = append(rows, item)
		}
		aggregate := "Healthy"
		if !healthy {
			aggregate = "Unhealthy"
		}
		m.renderPage(c, w, r, pageData{Rows: rows, CanRun: m.canRun(c, r), Aggregate: aggregate})
	}
}
func (m *module) checkOne(c *dashboard.ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		name := r.Form.Get("module")
		result, err := m.checks.Check(r.Context(), name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		names := m.checks.List()
		sort.Strings(names)
		rows := make([]row, 0, len(names))
		for _, key := range names {
			item := row{Name: key, Status: "Not checked", Duration: "—", Error: "—"}
			if key == name {
				item.Duration = result.Duration.String()
				if result.Error != nil {
					item.Status = "Unhealthy"
					item.Error = result.Error.Error()
				} else {
					item.Status = "Healthy"
				}
			}
			rows = append(rows, item)
		}
		m.renderPage(c, w, r, pageData{Rows: rows, CanRun: m.canRun(c, r)})
	}
}
func (m *module) canRun(c *dashboard.ComponentContext, r *http.Request) bool {
	ok, err := c.HasPermissions(r, m.config.PermissionNamespace+".run")
	return err == nil && ok
}
func (m *module) renderPage(c *dashboard.ComponentContext, w http.ResponseWriter, r *http.Request, data pageData) {
	if err := c.Render(w, r, dashboard.Page{Template: "health.gohtml", Title: "Health checks", NavigationID: "health", Data: data}); err != nil {
		c.Error(w, r, http.StatusInternalServerError, "Unable to render health checks")
	}
}

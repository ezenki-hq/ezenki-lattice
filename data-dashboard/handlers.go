package datadashboard

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
)

func (c *component) workspace(portal *dashboard.ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(context.WithValue(r.Context(), componentContextKey{}, c))
		state, err := parseWorkspaceState(r.URL.Query())
		if err != nil {
			portal.Error(w, r, http.StatusBadRequest, "Invalid workspace state")
			return
		}
		view, err := buildWorkspace(r.Context(), portal, r, state)
		if err != nil {
			renderOperationError(w, r, portal, view, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if err := portal.Render(w, r, dashboard.Page{Template: "data.explorer", Title: "Data Explorer", NavigationID: "explorer", Data: view}); err != nil {
			portal.Error(w, r, http.StatusInternalServerError, "Render failed")
		}
	}
}

func renderOperationError(w http.ResponseWriter, r *http.Request, portal *dashboard.ComponentContext, view workspaceView, err error) {
	op := safeOperationError(err)
	if op == nil {
		portal.Error(w, r, http.StatusInternalServerError, "Request failed")
		return
	}
	view.Error = op.Message
	w.Header().Set("Cache-Control", "no-store")
	if e := portal.Render(w, r, dashboard.Page{Template: "data.explorer", Title: "Data Explorer", NavigationID: "explorer", Data: view, Status: op.Status}); e != nil {
		portal.Error(w, r, op.Status, "Request failed")
	}
}

func requirePermission(portal *dashboard.ComponentContext, r *http.Request, permission string) (bool, int) {
	allowed, err := portal.HasPermissions(r, permission)
	if err != nil {
		return false, http.StatusServiceUnavailable
	}
	if !allowed {
		return false, http.StatusForbidden
	}
	return true, 0
}

func parseBackground(values url.Values) (workspaceState, error) {
	allowed := url.Values{}
	for key, vals := range values {
		if key == "target_model" || key == "record" || key == "selected" || key == "csrf_token" || key == "_csrf" {
			continue
		}
		if strings.HasPrefix(key, "field.") || strings.HasPrefix(key, "state.") || strings.HasPrefix(key, "replace.") || strings.HasPrefix(key, "relation.") || strings.HasPrefix(key, "relation_state.") || strings.HasPrefix(key, "relation_add.") || strings.HasPrefix(key, "relation_remove.") || key == "relation_q" {
			continue
		}
		if key == "background_model" {
			allowed["model"] = vals
			continue
		}
		if key == "background_tab" {
			allowed["tab"] = vals
			continue
		}
		if key == "background_q" {
			allowed["q"] = vals
			continue
		}
		if key == "background_page" {
			allowed["page"] = vals
			continue
		}
		if key == "background_per_page" {
			allowed["per_page"] = vals
			continue
		}
		if key == "background_sort" {
			allowed["sort"] = vals
			continue
		}
		if key == "background_dir" {
			allowed["dir"] = vals
			continue
		}
		if key == "background_selected" {
			allowed["selected"] = vals
			continue
		}
		if len(key) > 11 && key[:11] == "background_" {
			if strings.HasPrefix(key, "background_filter.") {
				allowed["filter."+strings.TrimPrefix(key, "background_filter.")] = vals
				continue
			}
			return workspaceState{}, errInvalidForm
		}
		if len(key) > 7 && key[:7] == "filter." {
			allowed[key] = vals
			continue
		}
		return workspaceState{}, errInvalidForm
	}
	return parseWorkspaceState(allowed)
}

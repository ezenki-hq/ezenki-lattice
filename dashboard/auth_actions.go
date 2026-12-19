package dashboard

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/gorilla/csrf"
)

type preparedAction struct {
	ui        AuthenticationActionUI
	templates *template.Template
}
type actionPageView struct {
	PageView
	Content template.HTML
}

func (m *module) prepareActions(router interface{ Mount(string, http.Handler) }) (map[string]preparedAction, error) {
	out := make(map[string]preparedAction, len(m.config.AuthenticationActions))
	for key, ui := range m.config.AuthenticationActions {
		if ui.Parse == nil {
			return nil, fmt.Errorf("authentication action %q requires an input parser", key)
		}
		templates, err := prepareResources("auth-"+strings.NewReplacer(".", "-", "_", "-").Replace(strings.ToLower(key)), ui.Resources)
		if err != nil {
			return nil, fmt.Errorf("authentication action %q templates: %w", key, err)
		}
		if ui.Template == "" || templates.Lookup(ui.Template) == nil {
			return nil, fmt.Errorf("authentication action %q template %q is unavailable", key, ui.Template)
		}
		if err := validateAssetEntries(ui.Resources.Assets, append(append([]string{}, ui.Resources.Stylesheets...), ui.Resources.Scripts...)); err != nil {
			return nil, fmt.Errorf("authentication action %q assets: %w", key, err)
		}
		prefix := m.config.BasePath + "/assets/auth/" + key + "/"
		handler, err := assetHandler(prefix, ui.Resources.Assets, nil)
		if err != nil {
			return nil, err
		}
		router.Mount("/assets/auth/"+key, handler)
		out[key] = preparedAction{ui: ui, templates: templates}
	}
	return out, nil
}
func (m *module) renderAuthenticationAction(w http.ResponseWriter, r *http.Request, action *admin.AuthenticationAction, next string) {
	if action == nil {
		writeDashboardError(w, r, m.config.BasePath, http.StatusUnauthorized)
		return
	}
	m.mu.RLock()
	prepared, ok := m.actions[action.Key]
	m.mu.RUnlock()
	if !ok {
		m.renderLogin(w, r, PageView{ApplicationName: m.config.ApplicationName, BasePath: m.config.BasePath, Error: "This sign-in step is unavailable. Restart sign-in."}, http.StatusUnauthorized)
		return
	}
	var data any
	var err error
	if prepared.ui.Data != nil {
		data, err = prepared.ui.Data(r.Context(), append(json.RawMessage(nil), action.Data...))
		if err != nil {
			m.renderLogin(w, r, PageView{ApplicationName: m.config.ApplicationName, BasePath: m.config.BasePath, Error: "This sign-in step could not be loaded. Restart sign-in."}, http.StatusServiceUnavailable)
			return
		}
	}
	view := PageView{ApplicationName: m.config.ApplicationName, Title: "Continue sign-in", BasePath: m.config.BasePath, CSRFToken: csrf.Token(r), CSRFField: csrf.TemplateField(r), ReturnPath: next, ContinuationToken: action.ContinuationToken, ActionKey: action.Key, ActionData: data}
	var content bytes.Buffer
	if err := prepared.templates.ExecuteTemplate(&content, prepared.ui.Template, view); err != nil {
		m.renderLogin(w, r, PageView{ApplicationName: m.config.ApplicationName, BasePath: m.config.BasePath, Error: "This sign-in step could not be rendered. Restart sign-in."}, http.StatusInternalServerError)
		return
	}
	styles, scripts := []string(nil), []string(nil)
	for _, n := range prepared.ui.Resources.Stylesheets {
		styles = append(styles, m.config.BasePath+"/assets/auth/"+action.Key+"/"+n)
	}
	for _, n := range prepared.ui.Resources.Scripts {
		scripts = append(scripts, m.config.BasePath+"/assets/auth/"+action.Key+"/"+n)
	}
	view.ComponentStyles, view.ComponentScripts = styles, scripts
	wrapped := actionPageView{PageView: view, Content: template.HTML(content.String())}
	var page bytes.Buffer
	if err := dashboardTemplate.ExecuteTemplate(&page, "dashboard.challenge", wrapped); err != nil {
		writeDashboardError(w, r, m.config.BasePath, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(page.Bytes())
}
func (m *module) continueLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		m.renderLogin(w, r, PageView{ApplicationName: m.config.ApplicationName, BasePath: m.config.BasePath, Error: "The sign-in request is invalid."}, http.StatusBadRequest)
		return
	}
	token := r.PostForm.Get("continuation_token")
	next := m.safeReturnPath(r.PostForm.Get("return"))
	if next == "" {
		next = m.config.DefaultLandingPage
	}
	// The stored Admin pipeline, not the posted action key, chooses the next step.
	var input any
	var err error
	if actionKey := r.PostForm.Get("action_key"); actionKey != "" {
		if action, ok := m.config.AuthenticationActions[actionKey]; ok {
			input, err = action.Parse(r)
			if err != nil {
				m.renderLogin(w, r, PageView{ApplicationName: m.config.ApplicationName, BasePath: m.config.BasePath, Error: "The sign-in response is invalid."}, http.StatusBadRequest)
				return
			}
		} else {
			m.renderLogin(w, r, PageView{ApplicationName: m.config.ApplicationName, BasePath: m.config.BasePath, Error: "This sign-in step is unavailable. Restart sign-in."}, http.StatusUnauthorized)
			return
		}
	}
	result, err := m.admin.ContinueAuthentication(r.Context(), token, input)
	if err != nil {
		if errors.Is(err, admin.ErrInvalidContinuation) || errors.Is(err, admin.ErrInactive) || errors.Is(err, admin.ErrNotFound) || errors.Is(err, admin.ErrAuthenticationDenied) {
			m.renderLogin(w, r, PageView{ApplicationName: m.config.ApplicationName, BasePath: m.config.BasePath, Error: "This sign-in attempt has expired. Restart sign-in."}, http.StatusUnauthorized)
			return
		}
		writeDashboardError(w, r, m.config.BasePath, http.StatusServiceUnavailable)
		return
	}
	m.completeAuthentication(w, r, result, next)
}

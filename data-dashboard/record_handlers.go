package datadashboard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
	"gorm.io/gorm"
)

var errInvalidForm = errors.New("invalid form")

const maxDashboardBody = 1 << 20

func (c *component) formValues(w http.ResponseWriter, r *http.Request) (url.Values, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxDashboardBody)
	if err := r.ParseForm(); err != nil {
		var max *http.MaxBytesError
		if errors.As(err, &max) {
			return nil, errInvalidForm
		}
		return nil, errInvalidForm
	}
	return r.PostForm, nil
}
func single(values url.Values, key string, required bool) (string, error) {
	xs, ok := values[key]
	if !ok {
		if required {
			return "", errInvalidForm
		}
		return "", nil
	}
	if len(xs) != 1 {
		return "", errInvalidForm
	}
	return xs[0], nil
}
func (c *component) requestPolicies() (*modelPolicy, map[string]*modelPolicy, *gorm.DB, map[string]FieldRenderer) {
	c.owner.mu.RLock()
	defer c.owner.mu.RUnlock()
	if c.owner.store == nil {
		return nil, nil, nil, nil
	}
	renderers := copyRenderers(c.owner.renderers)
	policies := buildPolicies(c.owner.store.GetModels(), renderers)
	return nil, policies, c.owner.store.GetDB(), renderers
}
func authorizeOperation(portal *dashboard.ComponentContext, r *http.Request, namespace string, op string) int {
	_, status := requirePermission(portal, r, namespace+"."+op)
	return status
}
func recordFields(values url.Values) url.Values {
	out := url.Values{}
	for k, v := range values {
		prefix, _, ok := strings.Cut(k, ".")
		if ok && (prefix == "field" || prefix == "state" || prefix == "replace" || prefix == "relation" || prefix == "relation_state" || prefix == "relation_add" || prefix == "relation_remove") {
			out[k] = append([]string(nil), v...)
		}
	}
	return out
}
func validPostKeys(values url.Values) bool {
	for key := range values {
		if key == "target_model" || key == "record" || key == "csrf_token" || key == "_csrf" || key == "selected" {
			continue
		}
		if strings.HasPrefix(key, "field.") || strings.HasPrefix(key, "state.") || strings.HasPrefix(key, "replace.") || strings.HasPrefix(key, "relation.") || strings.HasPrefix(key, "relation_state.") || strings.HasPrefix(key, "relation_add.") || strings.HasPrefix(key, "relation_remove.") || strings.HasPrefix(key, "background_") {
			continue
		}
		return false
	}
	return true
}
func decodeRelationInputs(policy *modelPolicy, values map[string]relationInput, codec *keyCodec) (map[string]relationInput, error) {
	out := map[string]relationInput{}
	for name, input := range values {
		r := policy.Relationships[name]
		if r == nil || !r.Available {
			return nil, bindingError(name, "This relationship is unavailable.")
		}
		decode := func(tokens []string) ([]map[string]any, error) {
			if len(tokens) > 100 {
				return nil, errInvalidForm
			}
			keys := make([]map[string]any, 0, len(tokens))
			for _, token := range tokens {
				key, e := codec.Decode(r.Target.Definition, token)
				if e != nil {
					return nil, bindingError(name, "The related selection is invalid.")
				}
				keys = append(keys, key)
			}
			return keys, nil
		}
		var err error
		switch input.State {
		case "keep":
			if len(input.Tokens)+len(input.AddTokens)+len(input.RemoveTokens) > 0 {
				return nil, bindingError(name, "Contradictory relationship input.")
			}
		case "set":
			input.Keys, err = decode(input.Tokens)
			if err != nil {
				return nil, err
			}
			if len(input.AddTokens)+len(input.RemoveTokens) > 0 {
				return nil, bindingError(name, "Contradictory relationship input.")
			}
		case "clear":
			if len(input.Tokens)+len(input.AddTokens)+len(input.RemoveTokens) > 0 {
				return nil, bindingError(name, "Contradictory relationship input.")
			}
		case "patch":
			if len(input.Tokens) > 0 {
				return nil, bindingError(name, "Contradictory relationship input.")
			}
			input.AddKeys, err = decode(input.AddTokens)
			if err != nil {
				return nil, err
			}
			input.RemoveKeys, err = decode(input.RemoveTokens)
			if err != nil {
				return nil, err
			}
		default:
			return nil, bindingError(name, "Choose how to update this relationship.")
		}
		if r.Kind == "belongs_to" && input.State == "set" && len(input.Keys) != 1 {
			return nil, bindingError(name, "Select one related record.")
		}
		out[name] = input
	}
	return out, nil
}
func (c *component) checkModel(policies map[string]*modelPolicy, key, action string, portal *dashboard.ComponentContext, r *http.Request) (*modelPolicy, int) {
	p := policies[key]
	if p == nil || p.Excluded || p.ConfigError != nil || !p.Operations.Read {
		return nil, http.StatusNotFound
	}
	if !operationAllowed(p, action) {
		return nil, http.StatusForbidden
	}
	if status := authorizeOperation(portal, r, c.namespace, action); status != 0 {
		return nil, status
	}
	return p, 0
}
func operationAllowed(p *modelPolicy, action string) bool {
	switch action {
	case "read":
		return p.Operations.Read
	case "create":
		return p.Operations.Create
	case "update":
		return p.Operations.Update
	case "delete":
		return p.Operations.Delete
	}
	return false
}

func (c *component) create(portal *dashboard.ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		values, e := c.formValues(w, r)
		if e != nil {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		if !validPostKeys(values) {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		modelKey, e := single(values, "target_model", true)
		if e != nil {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		_, policies, db, renderers := c.requestPolicies()
		p, status := c.checkModel(policies, modelKey, "create", portal, r)
		if status != 0 {
			portal.Error(w, r, status, "Operation unavailable")
			return
		}
		input, e := bindRecord(r.Context(), p, recordFields(values), "create", renderers)
		if e != nil {
			c.renderFormFailure(w, r, portal, values, modelKey, "create", e)
			return
		}
		relations, e := decodeRelationInputs(p, input.Relations, c.owner.keys)
		if e != nil {
			c.renderFormFailure(w, r, portal, values, modelKey, "create", e)
			return
		}
		input.Relations = relations
		for name, relInput := range input.Relations {
			rp := p.Relationships[name]
			if rp != nil && (rp.Kind == "has_one" || rp.Kind == "has_many") && relInput.State != "" && relInput.State != "keep" {
				if status := authorizeOperation(portal, r, c.namespace, "update"); status != 0 {
					portal.Error(w, r, status, "Operation unavailable")
					return
				}
			}
		}
		err := db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			record, e := createRecord(r.Context(), tx, p, input)
			if e != nil {
				return e
			}
			return applyRelationships(r.Context(), tx, p, record, input.Relations)
		})
		if err != nil {
			c.renderFormFailure(w, r, portal, values, modelKey, "create", err)
			return
		}
		c.redirectSuccess(w, r, portal, values, "created")
	}
}

func (c *component) update(portal *dashboard.ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		values, e := c.formValues(w, r)
		if e != nil {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		if !validPostKeys(values) {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		modelKey, e := single(values, "target_model", true)
		if e != nil {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		token, e := single(values, "record", true)
		if e != nil {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		_, policies, db, renderers := c.requestPolicies()
		p, status := c.checkModel(policies, modelKey, "update", portal, r)
		if status != 0 {
			portal.Error(w, r, status, "Operation unavailable")
			return
		}
		key, e := c.owner.keys.Decode(p.Definition, token)
		if e != nil {
			portal.Error(w, r, 404, "Record unavailable")
			return
		}
		input, e := bindRecord(r.Context(), p, recordFields(values), "edit", renderers)
		if e != nil {
			c.renderFormFailure(w, r, portal, values, modelKey, "edit", e)
			return
		}
		relations, e := decodeRelationInputs(p, input.Relations, c.owner.keys)
		if e != nil {
			c.renderFormFailure(w, r, portal, values, modelKey, "edit", e)
			return
		}
		input.Relations = relations
		err := db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			record, e := updateRecord(r.Context(), tx, p, key, input)
			if e != nil {
				return e
			}
			return applyRelationships(r.Context(), tx, p, record, input.Relations)
		})
		if err != nil {
			c.renderFormFailure(w, r, portal, values, modelKey, "edit", err)
			return
		}
		c.redirectSuccess(w, r, portal, values, "updated")
	}
}

func (c *component) delete(portal *dashboard.ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		values, e := c.formValues(w, r)
		if e != nil {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		if !validPostKeys(values) {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		modelKey, e := single(values, "target_model", true)
		if e != nil {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		token, e := single(values, "record", true)
		if e != nil {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		_, policies, db, _ := c.requestPolicies()
		p, status := c.checkModel(policies, modelKey, "delete", portal, r)
		if status != 0 {
			portal.Error(w, r, status, "Operation unavailable")
			return
		}
		key, e := c.owner.keys.Decode(p.Definition, token)
		if e != nil {
			portal.Error(w, r, 404, "Record unavailable")
			return
		}
		if e := deleteRecords(r.Context(), db, p, []map[string]any{key}); e != nil {
			portal.Error(w, r, safeOperationError(e).Status, "Delete failed")
			return
		}
		c.redirectSuccess(w, r, portal, values, "deleted")
	}
}

func (c *component) deleteSelected(portal *dashboard.ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		values, e := c.formValues(w, r)
		if e != nil {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		if !validPostKeys(values) {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		modelKey, e := single(values, "target_model", true)
		if e != nil {
			portal.Error(w, r, 400, "Invalid form")
			return
		}
		tokens := values["selected"]
		if len(tokens) == 0 || len(tokens) > 100 {
			portal.Error(w, r, 422, "Invalid selection")
			return
		}
		_, policies, db, _ := c.requestPolicies()
		p, status := c.checkModel(policies, modelKey, "delete", portal, r)
		if status != 0 {
			portal.Error(w, r, status, "Operation unavailable")
			return
		}
		keys := make([]map[string]any, 0, len(tokens))
		for _, token := range tokens {
			key, e := c.owner.keys.Decode(p.Definition, token)
			if e != nil {
				portal.Error(w, r, 422, "Invalid selection")
				return
			}
			keys = append(keys, key)
		}
		if e := deleteRecords(r.Context(), db, p, keys); e != nil {
			op := safeOperationError(e)
			portal.Error(w, r, op.Status, "Delete failed")
			return
		}
		c.redirectSuccess(w, r, portal, values, "deleted")
	}
}

func (c *component) redirectSuccess(w http.ResponseWriter, r *http.Request, portal *dashboard.ComponentContext, values url.Values, notice string) {
	state, e := parseBackground(values)
	if e != nil {
		state = workspaceState{Page: 1, PerPage: 8, Tab: "records"}
	}
	state.Drawer = ""
	state.Record = ""
	state.RecordModel = ""
	state.Notice = notice
	if notice == "deleted" {
		state.Selected = nil
	}
	rel := "components/data"
	q := url.Values{}
	if state.ModelSet {
		q.Set("model", state.Model)
	}
	if state.Tab != "" && state.Tab != "records" {
		q.Set("tab", state.Tab)
	}
	if state.Query != "" {
		q.Set("q", state.Query)
	}
	if state.Page > 1 {
		q.Set("page", fmt.Sprint(state.Page))
	}
	if state.PerPage != 8 {
		q.Set("per_page", fmt.Sprint(state.PerPage))
	}
	if state.Sort != "" {
		q.Set("sort", state.Sort)
		q.Set("dir", state.Dir)
	}
	for _, f := range state.Filters {
		q.Add("filter."+f.Field+"."+f.Op, f.Value)
	}
	for _, token := range state.Selected {
		q.Add("selected", token)
	}
	q.Set("notice", notice)
	if enc := q.Encode(); enc != "" {
		rel += "?" + enc
	}
	portal.Redirect(w, r, rel)
}

func (c *component) renderFormFailure(w http.ResponseWriter, r *http.Request, portal *dashboard.ComponentContext, values url.Values, modelKey, mode string, err error) {
	op := safeOperationError(err)
	state, _ := parseBackground(values)
	state.Model = modelKey
	state.ModelSet = true
	state.Drawer = mode
	state.RecordModel = modelKey
	state.Record = values.Get("record")
	state.Notice = ""
	req := r.WithContext(context.WithValue(r.Context(), componentContextKey{}, c))
	view, e := buildWorkspace(req.Context(), portal, req, state)
	if e != nil {
		view = workspaceView{Subtitle: "Browse and manage records in registered data models.", ModelKey: modelKey, Drawer: drawerView{Open: true, Kind: mode, Model: modelKey, Token: state.Record, Error: op.Message}}
	}
	if view.Drawer.Values == nil {
		view.Drawer.Values = map[string]string{}
	}
	c.owner.mu.RLock()
	store := c.owner.store
	renderers := copyRenderers(c.owner.renderers)
	c.owner.mu.RUnlock()
	if store != nil {
		if p := buildPolicies(store.GetModels(), renderers)[modelKey]; p != nil {
			for name, field := range p.ByName {
				if field.Info.Sensitive {
					continue
				}
				if raw, ok := values["field."+name]; ok && len(raw) == 1 {
					view.Drawer.Values[name] = raw[0]
				}
			}
		}
	}
	view.Drawer.Open = true
	view.Drawer.Error = op.Message
	view.Error = op.Message
	w.Header().Set("Cache-Control", "no-store")
	_ = portal.Render(w, r, dashboard.Page{Template: "data.explorer", Title: "Data Explorer", NavigationID: "explorer", Data: view, Status: op.Status})
}

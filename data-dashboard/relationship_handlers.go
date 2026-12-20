package datadashboard

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"net/http"

	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
)

func (c *component) relationshipOptions(portal *dashboard.ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(context.WithValue(r.Context(), componentContextKey{}, c))
		state, e := parseWorkspaceState(r.URL.Query())
		if e != nil {
			portal.Error(w, r, 400, "Invalid selector state")
			return
		}
		_, policies, db, _ := c.requestPolicies()
		modelKey := state.Model
		if !state.ModelSet {
			portal.Error(w, r, 404, "Model unavailable")
			return
		}
		owner, status := c.checkModel(policies, modelKey, "read", portal, r)
		if status != 0 {
			portal.Error(w, r, status, "Model unavailable")
			return
		}
		active := state.Drawer
		if active != "create" && active != "edit" {
			portal.Error(w, r, 403, "Operation unavailable")
			return
		}
		op := active
		if _, status = c.checkModel(policies, modelKey, op, portal, r); status != 0 {
			portal.Error(w, r, status, "Operation unavailable")
			return
		}
		name := r.URL.Query().Get("relation")
		rp := owner.Relationships[name]
		if rp == nil || !rp.Available || !rp.Editable {
			portal.Error(w, r, 404, "Relationship unavailable")
			return
		}
		if active == "create" && (rp.Kind == "has_one" || rp.Kind == "has_many") {
			if status = authorizeOperation(portal, r, c.namespace, "update"); status != 0 {
				portal.Error(w, r, status, "Operation unavailable")
				return
			}
		}
		spec := querySpec{Page: state.RelationPage, PerPage: state.RelationPerPage, Search: state.RelationQuery}
		result, e := relationshipOptions(r.Context(), db, owner, name, spec)
		if e != nil {
			portal.Error(w, r, 422, "Options unavailable")
			return
		}
		inputName := "relation." + name
		if active == "edit" && rp.Collection {
			inputName = "relation_add." + name
		}
		view := relationSelectorView{Name: name, Label: name, Kind: rp.Kind, InputName: inputName, Available: true, Editable: true, Page: result.Page, Total: int(result.Total)}
		c.owner.mu.RLock()
		codec := c.owner.keys
		c.owner.mu.RUnlock()
		selected := map[string]string{}
		for _, token := range state.RelationSelected {
			key, e := codec.Decode(rp.Target.Definition, token)
			if e != nil {
				continue
			}
			sig, e := keySignature(rp.Target.Definition, key)
			if e == nil {
				if _, exists := selected[sig]; !exists {
					if record, e := findRecord(r.Context(), db, rp.Target, key); e == nil {
						if canonical, e := codec.Encode(rp.Target.Definition, record); e == nil {
							selected[sig] = canonical
							view.SelectedTokens = append(view.SelectedTokens, canonical)
						}
					}
				}
			}
		}
		for _, record := range result.Records {
			key, e := recordKey(rp.Target.Definition, record)
			if e != nil {
				continue
			}
			sig, _ := keySignature(rp.Target.Definition, key)
			token := selected[sig]
			if token == "" {
				token, e = codec.Encode(rp.Target.Definition, record)
				if e != nil {
					continue
				}
			}
			view.Options = append(view.Options, relationOptionView{Token: token, Label: recordLabel(r.Context(), rp.Target, record), Selected: selected[sig] != ""})
		}
		if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" && recognizedSelectorTarget(r.Header.Get("HX-Target"), "options") {
			if e := renderRelationshipOptions(w, r, view); e != nil {
				portal.Error(w, r, 500, "Unable to render options")
			}
			return
		}
		state.Relation = name
		state.Drawer = active
		state.Model = modelKey
		state.ModelSet = true
		full, e := buildWorkspace(r.Context(), portal, r, state)
		if e != nil {
			renderOperationError(w, r, portal, full, e)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if e = portal.Render(w, r, dashboard.Page{Template: "data.explorer", Title: "Data Explorer", NavigationID: "explorer", Data: full}); e != nil {
			portal.Error(w, r, 500, "Render failed")
		}
	}
}

func (c *component) relationshipRecords(portal *dashboard.ComponentContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(context.WithValue(r.Context(), componentContextKey{}, c))
		state, e := parseWorkspaceState(r.URL.Query())
		if e != nil {
			portal.Error(w, r, 400, "Invalid selector state")
			return
		}
		_, policies, db, _ := c.requestPolicies()
		if !state.ModelSet {
			portal.Error(w, r, 404, "Model unavailable")
			return
		}
		owner, status := c.checkModel(policies, state.Model, "read", portal, r)
		if status != 0 {
			portal.Error(w, r, status, "Model unavailable")
			return
		}
		name := state.Relation
		if name == "" {
			name = r.URL.Query().Get("relation")
		}
		rp := owner.Relationships[name]
		if rp == nil || !rp.Available {
			portal.Error(w, r, 404, "Relationship unavailable")
			return
		}
		token, e := single(r.URL.Query(), "record", true)
		if e != nil {
			portal.Error(w, r, 400, "Invalid record")
			return
		}
		key, e := c.owner.keys.Decode(owner.Definition, token)
		if e != nil {
			portal.Error(w, r, 404, "Record unavailable")
			return
		}
		record, e := findRecord(r.Context(), db, owner, key)
		if e != nil {
			portal.Error(w, r, 404, "Record unavailable")
			return
		}
		result, e := relatedRecords(r.Context(), db, owner, record, name, querySpec{Page: state.RelationPage, PerPage: state.RelationPerPage, Search: state.RelationQuery})
		if e != nil {
			portal.Error(w, r, 422, "Relationship unavailable")
			return
		}
		c.owner.mu.RLock()
		codec := c.owner.keys
		c.owner.mu.RUnlock()
		view := relationSelectorView{Name: name, Label: name, Kind: rp.Kind, Available: true, Page: result.Page, Total: int(result.Total)}
		for _, item := range result.Records {
			t, e := codec.Encode(rp.Target.Definition, item)
			if e == nil {
				view.Members = append(view.Members, relationOptionView{Token: t, Label: recordLabel(r.Context(), rp.Target, item)})
			}
		}
		if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" && recognizedSelectorTarget(r.Header.Get("HX-Target"), "records") {
			if e := renderRelationshipOptions(w, r, view); e != nil {
				portal.Error(w, r, 500, "Unable to render records")
			}
			return
		}
		state.Drawer = "view"
		state.Record = token
		state.Relation = name
		full, e := buildWorkspace(r.Context(), portal, r, state)
		if e != nil {
			renderOperationError(w, r, portal, full, e)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if e = portal.Render(w, r, dashboard.Page{Template: "data.explorer", Title: "Data Explorer", NavigationID: "explorer", Data: full}); e != nil {
			portal.Error(w, r, 500, "Render failed")
		}
	}
}

func recognizedSelectorTarget(target, kind string) bool { return target == "#relationship-"+kind }
func renderRelationshipOptions(w http.ResponseWriter, r *http.Request, view relationSelectorView) error {
	t, err := template.New("relationship-fragment").ParseFS(templateFiles, "templates/relationships.gohtml")
	if err != nil {
		return fmt.Errorf("parse selector template")
	}
	name := "data.relationship-options"
	var buf bytes.Buffer
	if err = t.ExecuteTemplate(&buf, name, view); err != nil {
		return fmt.Errorf("render selector template")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Add("Vary", "HX-Request")
	w.Header().Add("Vary", "HX-Target")
	_, err = w.Write(buf.Bytes())
	return err
}

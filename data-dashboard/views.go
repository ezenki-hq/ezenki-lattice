package datadashboard

import (
	"context"
	"fmt"
	"net/http"
	"sort"

	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
)

type workspaceView struct {
	Subtitle                                       string
	Models                                         []modelNavView
	Model, ModelKey, Description, Group            string
	Tab, Query, Sort, Dir                          string
	Page, PerPage                                  int
	Total                                          int64
	Rows                                           []recordRowView
	Fields                                         []schemaFieldView
	Drawer                                         drawerView
	Notice, Error                                  string
	URL                                            string
	CanCreate, CanUpdate, CanDelete, HasPrimaryKey bool
	Selected                                       []string
}
type modelNavView struct {
	Key, Name, Group, URL string
	Active                bool
	Count                 int
}
type recordRowView struct {
	Token, Label                string
	Cells                       []string
	Selected                    bool
	ViewURL, EditURL, DeleteURL string
}
type schemaFieldView struct {
	Name, Label, Kind, Input                string
	Required, Nullable, ReadOnly, Sensitive bool
	Renderer                                string
}
type drawerView struct {
	Open, Mode                                  bool
	Kind, Title, Model, ModelName, Token, Error string
	Fields                                      []FieldView
	Values                                      map[string]string
	Relationships                               []relationSelectorView
	CSRFName                                    string
}
type relationSelectorView struct {
	Name, Label, Kind, State string
	Available, Editable      bool
	Members, Options         []relationOptionView
	Page, Total              int
}
type relationOptionView struct {
	Token, Label string
	Selected     bool
}
type componentContextKey struct{}

func buildWorkspace(ctx context.Context, portal *dashboard.ComponentContext, r *http.Request, state workspaceState) (workspaceView, error) {
	view := workspaceView{Subtitle: "Browse and manage records in registered data models.", Tab: state.Tab, Query: state.Query, Sort: state.Sort, Dir: state.Dir, Page: state.Page, PerPage: state.PerPage, Notice: state.Notice, Selected: append([]string(nil), state.Selected...)}
	c, ok := r.Context().Value(componentContextKey{}).(*component)
	if !ok || c == nil || c.owner == nil {
		return view, fmt.Errorf("workspace unavailable")
	}
	c.owner.mu.RLock()
	store := c.owner.store
	renderers := copyRenderers(c.owner.renderers)
	keys := c.owner.keys
	c.owner.mu.RUnlock()
	if store == nil {
		return view, fmt.Errorf("workspace unavailable")
	}
	policies := buildPolicies(store.GetModels(), renderers)
	modelKeys := make([]string, 0, len(policies))
	for key := range policies {
		modelKeys = append(modelKeys, key)
	}
	sort.Strings(modelKeys)
	eligible := []*modelPolicy{}
	for _, key := range modelKeys {
		p := policies[key]
		if p.Excluded || p.ConfigError != nil || !p.Operations.Read {
			continue
		}
		eligible = append(eligible, p)
	}
	for _, p := range eligible {
		view.Models = append(view.Models, modelNavView{Key: p.Definition.Key(), Name: p.Meta.DisplayName, Group: p.Meta.Group})
	}
	if len(eligible) == 0 {
		return view, nil
	}
	selected := state.Model
	if !state.ModelSet {
		selected = eligible[0].Definition.Key()
	}
	p := policies[selected]
	if p == nil || p.Excluded || p.ConfigError != nil || !p.Operations.Read {
		return view, &operationError{Status: 404, Code: "unavailable", Message: "This model is unavailable."}
	}
	view.Model = p.Meta.DisplayName
	view.ModelKey = p.Definition.Key()
	view.Description = p.Meta.Description
	view.Group = p.Meta.Group
	canCreate, _ := portal.HasPermissions(r, c.owner.config.PermissionNamespace+".create")
	canUpdate, _ := portal.HasPermissions(r, c.owner.config.PermissionNamespace+".update")
	canDelete, _ := portal.HasPermissions(r, c.owner.config.PermissionNamespace+".delete")
	view.CanCreate = p.Operations.Create && canCreate
	view.CanUpdate = p.Operations.Update && canUpdate
	view.CanDelete = p.Operations.Delete && canDelete
	view.HasPrimaryKey = len(p.Definition.Schema().PrimaryFields) > 0
	for i := range view.Models {
		view.Models[i].Active = view.Models[i].Key == selected
	}
	state.Model, state.ModelSet = selected, true
	urlValue, err := workspaceURL(portal, state)
	if err == nil {
		view.URL = urlValue
	}
	if state.Tab == "schema" {
		for _, f := range p.Fields {
			view.Fields = append(view.Fields, fieldSchemaView(f))
		}
		return view, nil
	}
	filters, err := filtersForPolicy(r.URL.Query(), p)
	if err != nil {
		return view, &operationError{Status: 422, Code: "invalid_query", Message: "The filter is invalid."}
	}
	spec := querySpec{Page: state.Page, PerPage: state.PerPage, Search: state.Query, Filters: filters}
	if state.Sort != "" {
		desc := state.Dir == "desc"
		spec.Sort = []SortField{{Field: state.Sort, Descending: desc}}
	}
	if state.Sort != "" {
		if f := p.ByName[state.Sort]; f == nil || f.Info.Sensitive || !sortableField(f) {
			return view, &operationError{Status: 422, Code: "invalid_query", Message: "The sort is invalid."}
		}
	}
	result, err := queryRecords(ctx, store.GetDB(), p, spec)
	if err != nil {
		return view, &operationError{Status: 422, Code: "invalid_query", Message: "The records could not be loaded."}
	}
	view.Total, view.Page = result.Total, result.Page
	selectedIDs := map[string]bool{}
	for _, token := range state.Selected {
		id, e := keys.Decode(p.Definition, token)
		if e != nil {
			return view, &operationError{Status: 422, Code: "invalid_selection", Message: "The selection is invalid."}
		}
		sig, e := keySignature(p.Definition, id)
		if e == nil {
			selectedIDs[sig] = true
		}
	}
	for _, record := range result.Records {
		row := recordRowView{}
		for _, name := range p.TableFields {
			f := p.ByName[name]
			if f == nil {
				continue
			}
			fv, rendered, e := projectField(ctx, f, record, "table", renderers)
			if e != nil {
				return view, fmt.Errorf("project dashboard field")
			}
			_ = rendered
			row.Cells = append(row.Cells, fv.Value)
			if p.Meta.RecordLabelField == name {
				row.Label = fv.Value
			}
		}
		if row.Label == "" {
			if len(row.Cells) > 0 {
				row.Label = row.Cells[0]
			} else {
				row.Label = p.Meta.DisplayName
			}
		}
		if view.HasPrimaryKey {
			row.Token, err = keys.Encode(p.Definition, record)
			if err != nil {
				return view, fmt.Errorf("encode dashboard identity")
			}
			id, e := keys.Decode(p.Definition, row.Token)
			if e == nil {
				sig, _ := keySignature(p.Definition, id)
				row.Selected = selectedIDs[sig]
			}
		}
		view.Rows = append(view.Rows, row)
	}
	if state.Drawer != "" {
		drawerModel := selected
		if state.RecordModel != "" {
			drawerModel = state.RecordModel
		}
		dp := policies[drawerModel]
		if dp == nil || dp.Excluded || dp.ConfigError != nil || !dp.Operations.Read {
			return view, &operationError{Status: 404, Code: "unavailable", Message: "This model is unavailable."}
		}
		view.Drawer = drawerView{Open: true, Kind: state.Drawer, Model: drawerModel, ModelName: dp.Meta.DisplayName, Token: state.Record, Values: map[string]string{}}
		view.Drawer.Title = drawerTitle(state.Drawer, dp.Meta.DisplayName)
		needCreate := state.Drawer == "create"
		needUpdate := state.Drawer == "edit"
		needDelete := state.Drawer == "delete" || state.Drawer == "delete-selected"
		if needCreate && (!dp.Operations.Create || !canCreate) || needUpdate && (!dp.Operations.Update || !canUpdate) || needDelete && (!dp.Operations.Delete || !canDelete) {
			return view, &operationError{Status: 403, Code: "forbidden", Message: "This operation is not allowed."}
		}
		var drawerRecord any
		if state.Drawer == "view" || state.Drawer == "edit" || state.Drawer == "delete" {
			id, e := keys.Decode(dp.Definition, state.Record)
			if e != nil {
				return view, &operationError{Status: 404, Code: "not_found", Message: "The record was not found."}
			}
			drawerRecord, e = findRecord(ctx, store.GetDB(), dp, id)
			if e != nil {
				return view, safeOperationError(e)
			}
			mode := "detail"
			if state.Drawer == "edit" {
				mode = "edit"
			}
			for _, f := range dp.Fields {
				fv, _, e := projectField(ctx, f, drawerRecord, mode, renderers)
				if e != nil {
					return view, fmt.Errorf("project dashboard field")
				}
				view.Drawer.Fields = append(view.Drawer.Fields, fv)
				view.Drawer.Values[f.Info.Name] = fv.Value
			}
		}
		for name, rp := range dp.Relationships {
			if !rp.Available {
				continue
			}
			rv := relationSelectorView{Name: name, Label: name, Kind: rp.Kind, Available: true, Editable: rp.Editable, State: "keep", Page: state.RelationPage}
			if state.Relation == name && drawerRecord != nil {
				q := querySpec{Page: state.RelationPage, PerPage: state.RelationPerPage, Search: state.RelationQuery}
				members, e := relatedRecords(ctx, store.GetDB(), dp, drawerRecord, name, q)
				if e == nil {
					rv.Total = int(members.Total)
					for _, record := range members.Records {
						token, e := keys.Encode(rp.Target.Definition, record)
						if e != nil {
							continue
						}
						label := recordLabel(ctx, rp.Target, record)
						rv.Members = append(rv.Members, relationOptionView{Token: token, Label: label})
					}
				}
			} else if state.Relation == name && state.RelationView == "options" && rv.Editable && (state.Drawer == "create" || state.Drawer == "edit") {
				q := querySpec{Page: state.RelationPage, PerPage: state.RelationPerPage, Search: state.RelationQuery}
				options, e := relationshipOptions(ctx, store.GetDB(), dp, name, q)
				if e == nil {
					rv.Page = options.Page
					rv.Total = int(options.Total)
					chosen := map[string]bool{}
					for _, token := range state.RelationSelected {
						id, e := keys.Decode(rp.Target.Definition, token)
						if e == nil {
							sig, _ := keySignature(rp.Target.Definition, id)
							chosen[sig] = true
						}
					}
					for _, record := range options.Records {
						token, e := keys.Encode(rp.Target.Definition, record)
						if e != nil {
							continue
						}
						id, e := keys.Decode(rp.Target.Definition, token)
						if e != nil {
							continue
						}
						sig, _ := keySignature(rp.Target.Definition, id)
						rv.Options = append(rv.Options, relationOptionView{Token: token, Label: recordLabel(ctx, rp.Target, record), Selected: chosen[sig]})
					}
				}
			}
			view.Drawer.Relationships = append(view.Drawer.Relationships, rv)
		}
	}
	return view, nil
}

func fieldSchemaView(f *fieldPolicy) schemaFieldView {
	return schemaFieldView{Name: f.Info.Name, Label: f.Info.Label, Kind: f.Info.Kind, Input: f.Info.Input, Required: f.Info.Required, Nullable: f.Info.Nullable, ReadOnly: f.Info.ReadOnly, Sensitive: f.Info.Sensitive, Renderer: f.renderer}
}

func copyRenderers(in map[string]FieldRenderer) map[string]FieldRenderer {
	out := make(map[string]FieldRenderer, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
func drawerTitle(kind, name string) string {
	switch kind {
	case "create":
		return "Create " + name
	case "edit":
		return "Edit " + name
	case "delete":
		return "Delete " + name
	case "delete-selected":
		return "Delete selected records"
	default:
		return name
	}
}
func recordLabel(ctx context.Context, p *modelPolicy, record any) string {
	if f := p.ByName[p.Meta.RecordLabelField]; f != nil {
		v, _, e := projectField(ctx, f, record, "detail", nil)
		if e == nil && v.Value != "" {
			return v.Value
		}
	}
	for _, name := range p.TableFields {
		f := p.ByName[name]
		if f == nil || f.Info.Sensitive || f.Info.Kind != "string" {
			continue
		}
		v, _, e := projectField(ctx, f, record, "detail", nil)
		if e == nil && v.Value != "" {
			return v.Value
		}
	}
	for _, name := range p.TableFields {
		f := p.ByName[name]
		if f != nil && !f.Info.Sensitive {
			v, _, e := projectField(ctx, f, record, "detail", nil)
			if e == nil && v.Value != "" {
				return v.Value
			}
		}
	}
	return p.Meta.DisplayName
}

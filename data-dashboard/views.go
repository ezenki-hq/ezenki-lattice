package datadashboard

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"

	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/gorilla/csrf"
)

type workspaceView struct {
	Subtitle                                       string
	Models                                         []modelNavView
	Groups                                         []modelGroupView
	Model, ModelKey, Description, Group            string
	Tab, Query, Sort, Dir                          string
	Page, PerPage                                  int
	Total                                          int64
	Start, End, Pages                              int
	PreviousURL, NextURL                           string
	Rows                                           []recordRowView
	Fields                                         []schemaFieldView
	TableFields                                    []schemaFieldView
	FilterFields                                   []schemaFieldView
	Filters                                        []filterSpec
	Drawer                                         drawerView
	Notice, Error                                  string
	URL                                            string
	FocusID                                        string
	BaseURL                                        string
	CreateURL, SchemaURL, RecordsURL               string
	CanCreate, CanUpdate, CanDelete, HasPrimaryKey bool
	Selected                                       []string
}
type modelNavView struct {
	Key, Name, Group, URL string
	Active                bool
	Count                 int
}
type modelGroupView struct {
	Name   string
	Models []modelNavView
}
type recordCellView struct {
	Name, Label, Value, SortURL string
	Sensitive                   bool
	Rendered                    template.HTML
}
type recordRowView struct {
	Token, Label                string
	ViewFocusID, EditFocusID    string
	Cells                       []recordCellView
	Selected                    bool
	ViewURL, EditURL, DeleteURL string
}
type schemaFieldView struct {
	Name, Label, Kind, Input                string
	Required, Nullable, ReadOnly, Sensitive bool
	Renderer                                string
	SortURL                                 string
}
type drawerView struct {
	Open, Mode                                  bool
	Kind, Title, Model, ModelName, Token, Error string
	Fields                                      []drawerFieldView
	Values                                      map[string]string
	Relationships                               []relationSelectorView
	CSRFName                                    string
	CSRFToken                                   string
	ActionURL, BackURL                          string
	Create                                      bool
	CanUpdate, CanDelete                        bool
}
type drawerFieldView struct {
	Info     FieldInfo
	Value    string
	Rendered template.HTML
	Error    string
	Create   bool
}
type relationSelectorView struct {
	Name, Label, Kind, State         string
	InputName                        string
	Available, Editable              bool
	Members, Options                 []relationOptionView
	Page, Total                      int
	MemberPage                       int
	OptionsURL                       string
	PreviousURL, NextURL             string
	MemberPreviousURL, MemberNextURL string
	Collection                       bool
	SelectedTokens                   []string
}
type relationOptionView struct {
	Token, Label string
	ViewURL      string
	Selected     bool
}
type componentContextKey struct{}

func buildWorkspace(ctx context.Context, portal *dashboard.ComponentContext, r *http.Request, state workspaceState) (workspaceView, error) {
	view := workspaceView{Subtitle: "Browse and manage records in registered data models.", Tab: state.Tab, Query: state.Query, Sort: state.Sort, Dir: state.Dir, Page: state.Page, PerPage: state.PerPage, Notice: state.Notice, FocusID: state.FocusID, Selected: append([]string(nil), state.Selected...)}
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
	selected := state.Model
	if !state.ModelSet && len(eligible) > 0 {
		selected = eligible[0].Definition.Key()
	}
	groupMap := map[string][]modelNavView{}
	for _, p := range eligible {
		group := p.Meta.Group
		if group == "" {
			group = "Models"
		}
		var count int64
		_ = store.GetDB().Model(p.Definition.New()).Count(&count).Error
		navState := state
		navState.Model, navState.ModelSet = p.Definition.Key(), true
		navState.Tab, navState.Page, navState.Query = "records", 1, ""
		navState.Sort, navState.Dir, navState.Filters = "", "", nil
		navState.Drawer, navState.Record, navState.RecordModel = "", "", ""
		navState.Selected, navState.RelationSelected = nil, nil
		navState.Relation, navState.RelationQuery, navState.RelationPage = "", "", 1
		navState.RelationView, navState.FocusID = "options", ""
		navURL, _ := workspaceURL(portal, navState)
		nav := modelNavView{Key: p.Definition.Key(), Name: p.Meta.DisplayName, Group: group, URL: navURL, Active: selected == p.Definition.Key(), Count: int(count)}
		view.Models = append(view.Models, nav)
		groupMap[group] = append(groupMap[group], nav)
	}
	groupNames := make([]string, 0, len(groupMap))
	for group := range groupMap {
		groupNames = append(groupNames, group)
	}
	sort.Strings(groupNames)
	for _, group := range groupNames {
		view.Groups = append(view.Groups, modelGroupView{Name: group, Models: groupMap[group]})
	}
	if len(eligible) == 0 {
		return view, nil
	}
	p := policies[selected]
	if p == nil || p.Excluded || p.ConfigError != nil || !p.Operations.Read {
		return view, &operationError{Status: 404, Code: "unavailable", Message: "This model is unavailable."}
	}
	filters, err := filtersForPolicy(r.URL.Query(), p)
	if err != nil {
		return view, &operationError{Status: 422, Code: "invalid_query", Message: "The filter is invalid."}
	}
	state.Filters = filters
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
	for _, name := range p.TableFields {
		if f := p.ByName[name]; f != nil {
			field := fieldSchemaView(f)
			if !f.Info.Sensitive && sortableField(f) {
				sortState := state
				sortState.Sort = name
				sortState.Dir = "asc"
				if state.Sort == name && state.Dir != "desc" {
					sortState.Dir = "desc"
				}
				sortState.Page = 1
				field.SortURL, _ = workspaceURL(portal, sortState)
			}
			view.TableFields = append(view.TableFields, field)
		}
	}
	for i := range view.Models {
		view.Models[i].Active = view.Models[i].Key == selected
		navState := state
		navState.Model = view.Models[i].Key
		navState.ModelSet = true
		navState.Tab = "records"
		navState.Query = ""
		navState.Page = 1
		navState.Sort = ""
		navState.Dir = ""
		navState.Filters = nil
		navState.Selected = nil
		navState.RelationSelected = nil
		navState.Drawer = ""
		navState.Record = ""
		navState.RecordModel = ""
		navState.Relation = ""
		navState.RelationQuery = ""
		navState.RelationPage = 1
		navState.RelationView = "options"
		navState.FocusID = ""
		if u, e := workspaceURL(portal, navState); e == nil {
			view.Models[i].URL = u
		}
	}
	for i := range view.Groups {
		for j := range view.Groups[i].Models {
			for _, model := range view.Models {
				if model.Key == view.Groups[i].Models[j].Key {
					view.Groups[i].Models[j] = model
					break
				}
			}
		}
	}
	state.Model, state.ModelSet = selected, true
	view.Filters = append([]filterSpec(nil), state.Filters...)
	view.BaseURL, _ = portal.URL("")
	urlValue, err := workspaceURL(portal, state)
	if err == nil {
		view.URL = urlValue
	}
	newState := state
	newState.Drawer = "create"
	newState.FocusID = "dd-new-record"
	newState.Record = ""
	newState.RecordModel = selected
	view.CreateURL, _ = workspaceURL(portal, newState)
	tabState := state
	tabState.Drawer = ""
	tabState.Record = ""
	tabState.RecordModel = ""
	tabState.Tab = "schema"
	view.SchemaURL, _ = workspaceURL(portal, tabState)
	tabState.Tab = "records"
	view.RecordsURL, _ = workspaceURL(portal, tabState)
	if state.Tab == "schema" {
		for _, f := range p.Fields {
			view.Fields = append(view.Fields, fieldSchemaView(f))
		}
		return view, nil
	}
	for _, f := range p.Fields {
		if !f.Info.Sensitive && f.Info.Kind != "json" && f.Info.Kind != "unsupported" {
			view.FilterFields = append(view.FilterFields, fieldSchemaView(f))
		}
	}
	view.Filters = filters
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
	view.Pages = 1
	if result.Total > 0 {
		view.Pages = int((result.Total + int64(state.PerPage) - 1) / int64(state.PerPage))
	}
	if result.Total > 0 {
		view.Start = (result.Page-1)*state.PerPage + 1
		view.End = view.Start + len(result.Records) - 1
	}
	pageState := state
	pageState.Page = result.Page - 1
	if pageState.Page >= 1 {
		view.PreviousURL, _ = workspaceURL(portal, pageState)
	}
	pageState.Page = result.Page + 1
	if pageState.Page <= view.Pages {
		view.NextURL, _ = workspaceURL(portal, pageState)
	}
	selectedIDs := map[string]string{}
	for _, token := range state.Selected {
		id, e := keys.Decode(p.Definition, token)
		if e != nil {
			return view, &operationError{Status: 422, Code: "invalid_selection", Message: "The selection is invalid."}
		}
		sig, e := keySignature(p.Definition, id)
		if e == nil {
			selectedIDs[sig] = token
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
			cell := recordCellView{Name: name, Label: f.Info.Label, Value: fv.Value, Sensitive: f.Info.Sensitive, Rendered: rendered}
			sortState := state
			sortState.Sort = name
			if state.Sort == name && state.Dir != "desc" {
				sortState.Dir = "desc"
			} else {
				sortState.Dir = "asc"
			}
			sortState.Page = 1
			if u, e := workspaceURL(portal, sortState); e == nil {
				cell.SortURL = u
			}
			row.Cells = append(row.Cells, cell)
			if p.Meta.RecordLabelField == name {
				row.Label = fv.Value
			}
		}
		if row.Label == "" {
			if len(row.Cells) > 0 {
				row.Label = row.Cells[0].Value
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
				if _, ok := selectedIDs[sig]; ok {
					row.Selected = true
					selectedIDs[sig] = row.Token
				}
			}
		}
		if row.Token != "" {
			row.ViewFocusID, row.EditFocusID = rowFocusIDs(row.Token)
			rowState := state
			rowState.Record = row.Token
			rowState.RecordModel = selected
			rowState.Drawer = "view"
			rowState.FocusID = row.ViewFocusID
			row.ViewURL, _ = workspaceURL(portal, rowState)
			rowState.Drawer = "edit"
			rowState.FocusID = row.EditFocusID
			row.EditURL, _ = workspaceURL(portal, rowState)
			rowState.Drawer = "delete"
			row.DeleteURL, _ = workspaceURL(portal, rowState)
		}
		view.Rows = append(view.Rows, row)
	}
	view.Selected = view.Selected[:0]
	for _, token := range selectedIDs {
		view.Selected = append(view.Selected, token)
	}
	sort.Strings(view.Selected)
	pageState.Selected = append([]string(nil), view.Selected...)
	pageState.Page = result.Page - 1
	if pageState.Page >= 1 {
		view.PreviousURL, _ = workspaceURL(portal, pageState)
	}
	pageState.Page = result.Page + 1
	if pageState.Page <= view.Pages {
		view.NextURL, _ = workspaceURL(portal, pageState)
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
		view.Drawer = drawerView{Open: true, Kind: state.Drawer, Model: drawerModel, ModelName: dp.Meta.DisplayName, Token: state.Record, Values: map[string]string{}, Create: state.Drawer == "create", CSRFToken: csrf.Token(r)}
		view.Drawer.Title = drawerTitle(state.Drawer, dp.Meta.DisplayName)
		needCreate := state.Drawer == "create"
		needUpdate := state.Drawer == "edit"
		needDelete := state.Drawer == "delete" || state.Drawer == "delete-selected"
		if needCreate && (!dp.Operations.Create || !canCreate) || needUpdate && (!dp.Operations.Update || !canUpdate) || needDelete && (!dp.Operations.Delete || !canDelete) {
			return view, &operationError{Status: 403, Code: "forbidden", Message: "This operation is not allowed."}
		}
		view.Drawer.CanUpdate = dp.Operations.Update && canUpdate
		view.Drawer.CanDelete = dp.Operations.Delete && canDelete
		if state.Drawer == "delete-selected" {
			if len(state.Selected) == 0 || len(state.Selected) > 100 {
				return view, &operationError{Status: 422, Code: "invalid_selection", Message: "Select between 1 and 100 records."}
			}
			for _, token := range state.Selected {
				if _, e := keys.Decode(dp.Definition, token); e != nil {
					return view, &operationError{Status: 422, Code: "invalid_selection", Message: "The selection is invalid."}
				}
			}
		}
		if state.Drawer == "create" {
			view.Drawer.ActionURL, _ = portal.URL("records/create")
		} else if state.Drawer == "edit" {
			view.Drawer.ActionURL, _ = portal.URL("records/update")
		} else if state.Drawer == "delete" {
			view.Drawer.ActionURL, _ = portal.URL("records/delete")
		} else if state.Drawer == "delete-selected" {
			view.Drawer.ActionURL, _ = portal.URL("records/delete-selected")
		}
		backState := state
		backState.Drawer = ""
		backState.Record = ""
		backState.RecordModel = ""
		view.Drawer.BackURL, _ = workspaceURL(portal, backState)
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
				fv, rendered, e := projectField(ctx, f, drawerRecord, mode, renderers)
				if e != nil {
					return view, fmt.Errorf("project dashboard field")
				}
				view.Drawer.Fields = append(view.Drawer.Fields, drawerFieldView{Info: fv.Field, Value: fv.Value, Rendered: rendered})
				view.Drawer.Values[f.Info.Name] = fv.Value
			}
		} else if state.Drawer == "create" {
			for _, f := range dp.Fields {
				fv := FieldView{Field: f.Info, Mode: "create", Name: f.Info.Name}
				rendered := template.HTML("")
				if f.renderer != "" {
					if renderer, e := resolveRenderer(f.renderer, renderers); e == nil {
						rendered, _ = renderer.Render(ctx, fv)
					}
				}
				view.Drawer.Fields = append(view.Drawer.Fields, drawerFieldView{Info: f.Info, Rendered: rendered, Create: true})
			}
		}
		for name, rp := range dp.Relationships {
			if !rp.Available {
				continue
			}
			rv := relationSelectorView{Name: name, Label: name, Kind: rp.Kind, Available: true, Editable: rp.Editable, State: "keep", Page: state.RelationPage, Collection: rp.Collection}
			if state.Drawer == "edit" && rp.Collection {
				rv.InputName = "relation_add." + name
			} else {
				rv.InputName = "relation." + name
			}
			selectorQuery := url.Values{"model": {drawerModel}, "drawer": {state.Drawer}, "relation": {name}, "relation_view": {"options"}}
			for _, token := range state.RelationSelected {
				selectorQuery.Add("relation_selected", token)
			}
			if state.Relation == name {
				selectorQuery.Set("relation_page", fmt.Sprint(state.RelationPage))
				selectorQuery.Set("relation_per_page", fmt.Sprint(state.RelationPerPage))
				selectorQuery.Set("relation_q", state.RelationQuery)
			}
			rv.OptionsURL, _ = portal.URL("relationships/options?" + selectorQuery.Encode())
			if drawerRecord != nil {
				q := querySpec{Page: state.RelationPage, PerPage: state.RelationPerPage, Search: state.RelationQuery}
				members, e := relatedRecords(ctx, store.GetDB(), dp, drawerRecord, name, q)
				if e == nil {
					rv.Total = int(members.Total)
					rv.MemberPage = members.Page
					for _, record := range members.Records {
						token, e := keys.Encode(rp.Target.Definition, record)
						if e != nil {
							continue
						}
						label := recordLabel(ctx, rp.Target, record)
						memberState := state
						memberState.Drawer = "view"
						memberState.RecordModel = rp.Target.Definition.Key()
						memberState.Record = token
						memberURL, _ := workspaceURL(portal, memberState)
						rv.Members = append(rv.Members, relationOptionView{Token: token, Label: label, ViewURL: memberURL})
					}
					last := 1
					if members.Total > 0 {
						last = int((members.Total + int64(state.RelationPerPage) - 1) / int64(state.RelationPerPage))
					}
					memberState := state
					memberState.Relation = name
					memberState.RelationView = "records"
					if members.Page > 1 {
						memberState.RelationPage = members.Page - 1
						rv.MemberPreviousURL, _ = workspaceURL(portal, memberState)
					}
					if members.Page < last {
						memberState.RelationPage = members.Page + 1
						rv.MemberNextURL, _ = workspaceURL(portal, memberState)
					}
				}
			}
			if state.Relation == name && state.RelationView == "options" && rv.Editable && (state.Drawer == "create" || state.Drawer == "edit") {
				q := querySpec{Page: state.RelationPage, PerPage: state.RelationPerPage, Search: state.RelationQuery}
				options, e := relationshipOptions(ctx, store.GetDB(), dp, name, q)
				if e == nil {
					rv.Page = options.Page
					rv.Total = int(options.Total)
					last := 1
					if options.Total > 0 {
						last = int((options.Total + int64(state.RelationPerPage) - 1) / int64(state.RelationPerPage))
					}
					if options.Page > 1 {
						selectorQuery.Set("relation_page", fmt.Sprint(options.Page-1))
						rv.PreviousURL, _ = portal.URL("relationships/options?" + selectorQuery.Encode())
					}
					if options.Page < last {
						selectorQuery.Set("relation_page", fmt.Sprint(options.Page+1))
						rv.NextURL, _ = portal.URL("relationships/options?" + selectorQuery.Encode())
					}
					selectorQuery.Set("relation_page", fmt.Sprint(options.Page))
					rv.OptionsURL, _ = portal.URL("relationships/options?" + selectorQuery.Encode())
					chosen := map[string]string{}
					for _, token := range state.RelationSelected {
						id, e := keys.Decode(rp.Target.Definition, token)
						if e == nil {
							sig, _ := keySignature(rp.Target.Definition, id)
							if _, exists := chosen[sig]; !exists {
								if target, e := findRecord(ctx, store.GetDB(), rp.Target, id); e == nil {
									if canonical, e := keys.Encode(rp.Target.Definition, target); e == nil {
										chosen[sig] = canonical
										rv.SelectedTokens = append(rv.SelectedTokens, canonical)
									}
								}
							}
						}
					}
					for _, record := range options.Records {
						id, e := recordKey(rp.Target.Definition, record)
						if e != nil {
							continue
						}
						sig, _ := keySignature(rp.Target.Definition, id)
						token := chosen[sig]
						if token == "" {
							token, e = keys.Encode(rp.Target.Definition, record)
							if e != nil {
								continue
							}
						}
						rv.Options = append(rv.Options, relationOptionView{Token: token, Label: recordLabel(ctx, rp.Target, record), Selected: chosen[sig] != ""})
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

func rowFocusIDs(token string) (string, string) {
	digest := sha256.Sum256([]byte(token))
	base := "dd-record-" + hex.EncodeToString(digest[:8])
	return base + "-view", base + "-edit"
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

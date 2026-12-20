package datadashboard

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
)

type workspaceState struct {
	Model                                 string
	ModelSet                              bool
	Tab, Query, Sort, Dir                 string
	Page, PerPage                         int
	Filters                               []filterSpec
	Drawer, RecordModel, Record           string
	Selected                              []string
	Relation, RelationQuery, RelationView string
	RelationPage, RelationPerPage         int
	RelationSelected                      []string
	FocusID                               string
	Notice                                string
}

func parseWorkspaceState(values url.Values) (workspaceState, error) {
	s := workspaceState{Page: 1, PerPage: 8, Tab: "records", RelationView: "options", RelationPage: 1, RelationPerPage: 8}
	allowed := map[string]bool{"model": true, "tab": true, "q": true, "page": true, "per_page": true, "sort": true, "dir": true, "drawer": true, "record_model": true, "record": true, "relation": true, "relation_q": true, "relation_page": true, "relation_per_page": true, "relation_view": true, "notice": true, "selected": true, "relation_selected": true, "focus_id": true}
	for k := range values {
		if allowed[k] || strings.HasPrefix(k, "filter.") {
			continue
		}
		return s, fmt.Errorf("invalid workspace state")
	}
	get := func(k string) (string, error) {
		xs := values[k]
		if len(xs) > 1 {
			first := xs[0]
			for _, x := range xs[1:] {
				if x != first {
					return "", fmt.Errorf("conflicting workspace state")
				}
			}
			return first, nil
		}
		if len(xs) == 1 {
			return xs[0], nil
		}
		return "", nil
	}
	var err error
	if _, ok := values["model"]; ok {
		s.ModelSet = true
		s.Model, err = get("model")
		if err != nil {
			return s, err
		}
	}
	for key, dst := range map[string]*string{"tab": &s.Tab, "q": &s.Query, "sort": &s.Sort, "dir": &s.Dir, "drawer": &s.Drawer, "record_model": &s.RecordModel, "record": &s.Record, "relation": &s.Relation, "relation_q": &s.RelationQuery, "relation_view": &s.RelationView, "notice": &s.Notice} {
		if _, ok := values[key]; !ok {
			continue
		}
		*dst, err = get(key)
		if err != nil {
			return s, err
		}
	}
	for key, dst := range map[string]*int{"page": &s.Page, "per_page": &s.PerPage, "relation_page": &s.RelationPage, "relation_per_page": &s.RelationPerPage} {
		raw, e := get(key)
		if e != nil {
			return s, e
		}
		if raw != "" {
			*dst, e = strconv.Atoi(raw)
			if e != nil {
				return s, fmt.Errorf("invalid workspace state")
			}
		}
	}
	if s.Page < 1 || s.PerPage < 1 || s.PerPage > 100 || s.RelationPage < 1 || s.RelationPerPage < 1 || s.RelationPerPage > 100 || len(s.Query) > 512 || len(s.RelationQuery) > 512 {
		return s, fmt.Errorf("invalid workspace state")
	}
	if s.Tab != "records" && s.Tab != "schema" || s.Dir != "" && s.Dir != "asc" && s.Dir != "desc" || s.Drawer != "" && s.Drawer != "view" && s.Drawer != "create" && s.Drawer != "edit" && s.Drawer != "delete" && s.Drawer != "delete-selected" || s.RelationView != "options" && s.RelationView != "records" {
		return s, fmt.Errorf("invalid workspace state")
	}
	if len(values["selected"]) > 100 || len(values["relation_selected"]) > 100 {
		return s, fmt.Errorf("invalid workspace selection")
	}
	s.Selected = append([]string(nil), values["selected"]...)
	s.RelationSelected = append([]string(nil), values["relation_selected"]...)
	s.FocusID, err = single(values, "focus_id", false)
	if err != nil || len(s.FocusID) > 128 || !safeFocusID(s.FocusID) {
		return s, fmt.Errorf("invalid focus identifier")
	}
	filterKeys := make([]string, 0)
	for key := range values {
		if strings.HasPrefix(key, "filter.") {
			filterKeys = append(filterKeys, key)
		}
	}
	sort.Strings(filterKeys)
	for _, key := range filterKeys {
		vals := values[key]
		if len(vals) == 0 {
			return s, fmt.Errorf("invalid filter")
		}
		value := vals[0]
		for _, v := range vals[1:] {
			if v != value {
				return s, fmt.Errorf("conflicting filter values")
			}
		}
		field, op, ok := splitFilterKey(strings.TrimPrefix(key, "filter."))
		if !ok {
			return s, fmt.Errorf("invalid filter")
		}
		s.Filters = append(s.Filters, filterSpec{Field: field, Op: op, Value: value})
	}
	if len(s.Filters) > 20 {
		return s, fmt.Errorf("too many filters")
	}
	if s.Notice != "" && s.Notice != "created" && s.Notice != "updated" && s.Notice != "deleted" {
		return s, fmt.Errorf("invalid workspace notice")
	}
	return s, nil
}

func splitFilterKey(raw string) (string, string, bool) {
	for _, op := range []string{"notnull", "isnull", "contains", "gte", "lte", "eq", "ne", "lt", "gt"} {
		suffix := "." + op
		if strings.HasSuffix(raw, suffix) && len(raw) > len(suffix) {
			return strings.TrimSuffix(raw, suffix), op, true
		}
	}
	return "", "", false
}

func workspaceURL(ctx *dashboard.ComponentContext, s workspaceState) (string, error) {
	v := url.Values{}
	if s.ModelSet {
		v.Set("model", s.Model)
	}
	if s.Tab != "" && s.Tab != "records" {
		v.Set("tab", s.Tab)
	}
	if s.Query != "" {
		v.Set("q", s.Query)
	}
	if s.Page > 1 {
		v.Set("page", strconv.Itoa(s.Page))
	}
	if s.PerPage != 8 {
		v.Set("per_page", strconv.Itoa(s.PerPage))
	}
	if s.Sort != "" {
		v.Set("sort", s.Sort)
	}
	if s.Dir != "" {
		v.Set("dir", s.Dir)
	}
	for _, f := range s.Filters {
		v.Add("filter."+f.Field+"."+f.Op, f.Value)
	}
	if s.Drawer != "" {
		v.Set("drawer", s.Drawer)
	}
	if s.RecordModel != "" {
		v.Set("record_model", s.RecordModel)
	}
	if s.Record != "" {
		v.Set("record", s.Record)
	}
	for _, token := range s.Selected {
		v.Add("selected", token)
	}
	if s.Relation != "" {
		v.Set("relation", s.Relation)
	}
	if s.RelationQuery != "" {
		v.Set("relation_q", s.RelationQuery)
	}
	if s.RelationPage > 1 {
		v.Set("relation_page", strconv.Itoa(s.RelationPage))
	}
	if s.RelationPerPage != 8 {
		v.Set("relation_per_page", strconv.Itoa(s.RelationPerPage))
	}
	if s.RelationView != "" && s.RelationView != "options" {
		v.Set("relation_view", s.RelationView)
	}
	for _, token := range s.RelationSelected {
		v.Add("relation_selected", token)
	}
	if s.Notice != "" {
		v.Set("notice", s.Notice)
	}
	if s.FocusID != "" {
		v.Set("focus_id", s.FocusID)
	}
	return ctx.DashboardURL("components/data?" + v.Encode())
}

func safeFocusID(value string) bool {
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func filtersForPolicy(values url.Values, p *modelPolicy) ([]filterSpec, error) {
	filters := []filterSpec{}
	for key, vals := range values {
		if !strings.HasPrefix(key, "filter.") {
			continue
		}
		if len(vals) == 0 {
			return nil, fmt.Errorf("invalid filter")
		}
		first := vals[0]
		for _, v := range vals[1:] {
			if v != first {
				return nil, fmt.Errorf("conflicting filter values")
			}
		}
		matched := false
		for name, field := range p.ByName {
			prefix := "filter." + name + "."
			if !strings.HasPrefix(key, prefix) {
				continue
			}
			op := strings.TrimPrefix(key, prefix)
			if !filterCompatible(field, op) {
				continue
			}
			if field.Info.Sensitive {
				return nil, fmt.Errorf("invalid filter")
			}
			if len(filters) >= 20 {
				return nil, fmt.Errorf("too many filters")
			}
			if op != "isnull" && op != "notnull" {
				if _, err := parseScalar(field, first, false); err != nil {
					return nil, fmt.Errorf("invalid filter")
				}
			}
			filters = append(filters, filterSpec{Field: name, Op: op, Value: first})
			matched = true
			break
		}
		if !matched {
			return nil, fmt.Errorf("invalid filter")
		}
	}
	return filters, nil
}

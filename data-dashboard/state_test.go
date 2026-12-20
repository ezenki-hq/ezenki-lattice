package datadashboard

import (
	"net/url"
	"reflect"
	"testing"
)

func TestWorkspaceStateAndKeys(t *testing.T) {
	s, err := parseWorkspaceState(url.Values{"model": {""}, "page": {"2", "2"}, "per_page": {"25"}, "filter.Address.City.eq": {"Paris"}, "selected": {"a", "b"}, "drawer": {"edit"}, "record_model": {"categories"}})
	if err != nil {
		t.Fatal(err)
	}
	if !s.ModelSet || s.Model != "" || s.Page != 2 || s.PerPage != 25 || s.Drawer != "edit" || s.RecordModel != "categories" || len(s.Filters) != 1 || s.Filters[0].Field != "Address.City" || !reflect.DeepEqual(s.Selected, []string{"a", "b"}) {
		t.Fatalf("parsed state=%+v", s)
	}
	for _, bad := range []url.Values{{"page": {"1", "2"}}, {"sort": {"Name", "Other"}}, {"page": {"0"}}, {"selected": make([]string, 101)}, {"filter.Name.unknown": {"x"}}} {
		if _, err := parseWorkspaceState(bad); err == nil {
			t.Fatalf("accepted invalid state %v", bad)
		}
	}
}

func TestBackgroundStateIgnoresRecordInputs(t *testing.T) {
	state, err := parseBackground(url.Values{
		"target_model": {"example.products"}, "background_model": {"example.products"},
		"background_page": {"2"}, "field.Name": {"new name"}, "state.Active": {"value"},
		"relation_state.Category": {"set"}, "relation.Category": {"opaque-key"}, "csrf_token": {"token"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if state.Model != "example.products" || state.Page != 2 || state.Drawer != "" {
		t.Fatalf("background state=%+v", state)
	}
}

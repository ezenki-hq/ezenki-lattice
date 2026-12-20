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

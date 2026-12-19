package dashboard

import (
	"errors"
	"reflect"
	"testing"
)

func TestNavigationStableAndAuthorized(t *testing.T) {
	components := []registeredComponent{
		{provider: "zeta", component: &testComponent{id: "tools"}, navigation: []NavigationEntry{{ID: "z", Label: "Zulu", Path: "", Group: "Tools", GroupOrder: 2, Order: 2, Icon: "unknown"}, {ID: "a", Label: "Alpha", Path: "", Group: "Tools", GroupOrder: 2, Order: 1, RequiredPermissions: []string{"read", "edit"}}}},
		{provider: "alpha", component: &testComponent{id: "reports"}, navigation: []NavigationEntry{{ID: "home", Label: "Home", Path: "", Group: "General", GroupOrder: 1}}},
	}
	items, err := navigationItems(components, "/admin", func(_ string, required []string) (bool, error) {
		return len(required) == 0 || reflect.DeepEqual(required, []string{"read", "edit"}), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].Label != "Home" || items[1].Label != "Alpha" || items[2].IconGlyph != "▦" {
		t.Fatalf("navigation = %#v", items)
	}
	_, err = navigationItems(components, "/admin", func(string, []string) (bool, error) { return false, errors.New("backend") })
	if err == nil {
		t.Fatal("permission backend error did not fail closed")
	}
}

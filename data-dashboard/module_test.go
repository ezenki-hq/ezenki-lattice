package datadashboard_test

import (
	"reflect"
	"testing"

	dashboard "github.com/ezenki-hq/ezenki-lattice/dashboard"
	datadashboard "github.com/ezenki-hq/ezenki-lattice/data-dashboard"
)

func TestModuleConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config datadashboard.Config
		valid  bool
	}{
		{name: "defaults", valid: true},
		{name: "namespace", config: datadashboard.Config{PermissionNamespace: "catalog"}, valid: true},
		{name: "custom key", config: datadashboard.Config{RecordKeySecret: []byte("0123456789abcdef0123456789abcdef")}, valid: true},
		{name: "short key", config: datadashboard.Config{RecordKeySecret: []byte("short")}},
		{name: "blank namespace", config: datadashboard.Config{PermissionNamespace: " "}},
		{name: "invalid namespace", config: datadashboard.Config{PermissionNamespace: "../admin"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			module, err := datadashboard.New(tc.config)
			if tc.valid && err != nil {
				t.Fatal(err)
			}
			if !tc.valid && err == nil {
				t.Fatal("invalid configuration accepted")
			}
			if tc.valid {
				defs := module.GetAdminPermissionDefinitions()
				if len(defs) != 4 {
					t.Fatalf("permission definitions=%d", len(defs))
				}
				prefix := tc.config.PermissionNamespace
				if prefix == "" {
					prefix = "data-dashboard"
				}
				for i, suffix := range []string{"read", "create", "update", "delete"} {
					if defs[i].Key != prefix+"."+suffix {
						t.Errorf("permission[%d]=%q", i, defs[i].Key)
					}
				}
				components := module.GetDashboardComponents()
				if len(components) != 1 || components[0].ID() != "data" {
					t.Fatalf("components=%v", components)
				}
				entries := components[0].Navigation()
				if len(entries) != 1 || entries[0].Label != "Data Explorer" || entries[0].Path != "" || !reflect.DeepEqual(entries[0].RequiredPermissions, []string{prefix + ".read"}) {
					t.Fatalf("navigation=%+v", entries)
				}
				resources := components[0].(dashboard.ResourceProvider).DashboardResources()
				if resources.Templates == nil || len(resources.TemplatePatterns) != 1 {
					t.Fatal("component resources are incomplete")
				}
			}
		})
	}
}

func TestComponentBeforeSetup(t *testing.T) {
	module, err := datadashboard.New(datadashboard.Config{})
	if err != nil {
		t.Fatal(err)
	}
	first, second := module.GetDashboardComponents(), module.GetDashboardComponents()
	if len(first) != 1 || first[0] != second[0] || first[0].ID() != "data" {
		t.Fatal("component identity depends on Setup")
	}
}

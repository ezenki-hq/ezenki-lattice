package healthdashboard

import (
	"context"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/health"
)

func TestHealthDashboardSetupDependencies(t *testing.T) {
	checks, _ := health.New(health.Config{})
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/health-dashboard.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := admin.New(admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "health-dashboard-test", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	portal, err := dashboard.New(dashboard.Config{CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	m, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]core.Module{"data": store, "admin": identity, "health": checks, "dashboard": portal, "health-dashboard": m}
	if err := core.RunLattice(context.Background(), modules, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if m.(*module).checks != checks {
		t.Fatal("health provider was not selected")
	}
	if m.GetDashboardComponents()[0].ID() != "health" {
		t.Fatal("component identity is not stable after construction")
	}
	definitions := m.GetAdminPermissionDefinitions()
	if len(definitions) != 2 || definitions[0].Key != "health-dashboard.read" || definitions[1].Key != "health-dashboard.run" {
		t.Fatalf("permission definitions=%+v", definitions)
	}
}

func TestHealthDashboardConfigurationAndSetupFailures(t *testing.T) {
	for _, namespace := range []string{"Upper", "with.dot", "with_space", "1number"} {
		if _, err := New(Config{PermissionNamespace: namespace}); err == nil {
			t.Errorf("invalid namespace %q accepted", namespace)
		}
	}
	for _, test := range []struct {
		name    string
		modules map[string]core.Module
		config  Config
		key     string
	}{
		{name: "missing Health", modules: map[string]core.Module{}},
		{name: "ambiguous Health", modules: map[string]core.Module{"health-one": mustHealth(t), "health-two": mustHealth(t)}},
		{name: "missing Dashboard", modules: map[string]core.Module{"health": mustHealth(t)}},
		{name: "registered key mismatch", modules: map[string]core.Module{"health": mustHealth(t)}, config: Config{PermissionNamespace: "health-dashboard"}, key: "dashboard-ui"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ui, err := New(test.config)
			if err != nil {
				t.Fatal(err)
			}
			key := "health-dashboard"
			if test.key != "" {
				key = test.key
			}
			test.modules[key] = ui
			if err := core.RunLattice(context.Background(), test.modules, core.InitializeOnlyStrategy); err == nil {
				t.Fatal("invalid setup succeeded")
			}
		})
	}
}

func mustHealth(t *testing.T) health.Module {
	t.Helper()
	checks, err := health.New(health.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return checks
}

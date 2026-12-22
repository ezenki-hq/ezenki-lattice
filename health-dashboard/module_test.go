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
}

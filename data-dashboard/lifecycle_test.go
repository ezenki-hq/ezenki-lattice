package datadashboard_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/data"
	datadashboard "github.com/ezenki-hq/ezenki-lattice/data-dashboard"
	"github.com/ezenki-hq/ezenki-lattice/data-dashboard/examples/models"
	"github.com/ezenki-hq/ezenki-lattice/event"
	latticehttp "github.com/ezenki-hq/ezenki-lattice/http"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestApplicationInitializationCompositionDoesNotBindHTTP(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/initialization.sqlite?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	admins, err := admin.New(admin.Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "lifecycle-test", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	portal, err := dashboard.New(dashboard.Config{AdminModuleKey: "identity", BasePath: "/ops", EndpointKeys: []string{"admin-ui"}, CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	explorer, err := datadashboard.New(datadashboard.Config{DataModuleKey: "store", PermissionNamespace: "explorer", RecordKeySecret: []byte("0123456789abcdef0123456789abcdef")})
	if err != nil {
		t.Fatal(err)
	}
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := probe.Addr().String()
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}
	modules := map[string]core.Module{
		"store": store, "identity": admins, "portal": portal, "explorer": explorer,
		"events": event.New(), "http": latticehttp.New(latticehttp.Config{Endpoints: map[string]string{"admin-ui": address}}),
		"models": models.NewModule(), "renderer": models.NewRendererModule(),
	}
	if err := core.RunLattice(context.Background(), modules, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable(&models.Product{}) || !db.Migrator().HasTable(&admin.AdminPermission{}) {
		t.Fatal("initialization did not migrate all composed schemas")
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("initialization-only mode bound HTTP listener: %v", err)
	}
	_ = listener.Close()
}

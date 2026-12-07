package admin

import (
	"context"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func testConfig() Config {
	return Config{JWTSigningSecret: make([]byte, 32), JWTIssuer: "test", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute}
}

func TestSetupDependenciesAndModelRegistration(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:admin-setup?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatal(err)
	}
	dataModule, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := New(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	consumer := setupConsumer{t: t}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := core.RunLattice(ctx, map[string]core.Module{"data": dataModule, "admin": provider, "consumer": &consumer}); err != nil {
		t.Fatal(err)
	}
}

type setupConsumer struct{ t *testing.T }

func (c *setupConsumer) Setup(_ context.Context, manager *core.ModuleManager, _ string) error {
	mods := manager.FindModules[data.Module]()
	if len(mods) != 1 {
		c.t.Fatalf("Data module count = %d", len(mods))
	}
	for _, m := range mods {
		for _, key := range []string{modelAdmin, modelRole, modelPermission, modelRoleAssignment, modelRolePermission, modelAuthAttempt} {
			if _, ok := m.GetModel(key); !ok {
				c.t.Errorf("model %s not registered", key)
			}
		}
	}
	return nil
}
func (c *setupConsumer) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

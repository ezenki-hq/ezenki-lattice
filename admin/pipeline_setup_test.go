package admin

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type orderedAuthStep struct {
	key   string
	order *[]string
}

func (s orderedAuthStep) Authenticate(context.Context, AuthenticationStepRequest) (AuthenticationStepResult, error) {
	*s.order = append(*s.order, s.key)
	return AuthenticationStepResult{Status: StepContinue}, nil
}
func (orderedAuthStep) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

type wrongAuthModule struct{}

func (wrongAuthModule) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

func TestConfiguredPipelineDiscoveryAndOrder(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "pipeline.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatal(err)
	}
	dm, _ := data.New(db)
	order := []string{}
	cfg := testConfig()
	cfg.AuthenticationPipeline = []string{"second", "first"}
	cfg.InitialSuperAdmin = &InitialSuperAdminConfig{Email: "pipeline@example.com", Name: "Pipeline", Password: "secret"}
	m, _ := New(cfg)
	checker := &pipelineRunner{order: &order}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := core.RunLattice(ctx, map[string]core.Module{"data": dm, "admin": m, "first": orderedAuthStep{key: "first", order: &order}, "second": orderedAuthStep{key: "second", order: &order}, "runner": checker}); err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0] != "second" || order[1] != "first" {
		t.Fatalf("pipeline order=%v, want [second first]", order)
	}
}

type pipelineRunner struct{ order *[]string }

func (p *pipelineRunner) Run(ctx context.Context, manager *core.ModuleManager, _ string) error {
	var provider AdminProvider
	for _, item := range manager.FindModules[AdminProvider]() {
		provider = item
	}
	var adminModule *module
	for _, item := range manager.FindModules[Module]() {
		adminModule = item.(*module)
	}
	var record adminRecord
	if err := adminModule.db.First(&record, "email = ?", "pipeline@example.com").Error; err != nil {
		return err
	}
	_, err := provider.BeginAuthentication(ctx, record.ID, nil)
	return err
}
func TestPipelineSetupRejectsMissingOrInvalidModules(t *testing.T) {
	for _, test := range []struct {
		name, key string
		invalid   bool
	}{{name: "missing", key: "missing"}, {name: "wrong interface", key: "wrong", invalid: true}} {
		t.Run(test.name, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "pipeline.sqlite")), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			db.AutoMigrate(Models()...)
			dm, _ := data.New(db)
			cfg := testConfig()
			cfg.AuthenticationPipeline = []string{test.key}
			m, _ := New(cfg)
			modules := map[string]core.Module{"data": dm, "admin": m}
			if test.invalid {
				modules[test.key] = wrongAuthModule{}
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := core.RunLattice(ctx, modules); err == nil {
				t.Fatal("invalid authentication extension configuration accepted")
			}
		})
	}
}

package admin

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/ezenki-hq/ezenki-lattice/event"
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
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": dataModule, "admin": provider, "consumer": &consumer}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
}

func TestAdminModelsExcludedFromDashboard(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:admin-dashboard-excluded?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := New(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": store, "admin": provider}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{modelAdmin, modelRole, modelPermission, modelRoleAssignment, modelRolePermission, modelAuthAttempt} {
		definition, ok := store.GetModel(key)
		if !ok || !definition.DashboardExcluded() {
			t.Errorf("Admin model %q excluded=%v registered=%v", key, ok && definition.DashboardExcluded(), ok)
		}
	}
	var roleCount int64
	if err := db.Model(&AdminRole{}).Count(&roleCount).Error; err != nil || roleCount != 1 {
		t.Fatalf("Admin bootstrap did not operate through the registered models: roles=%d err=%v", roleCount, err)
	}
}

func TestAdminPreRegistrationExclusion(t *testing.T) {
	for _, excluded := range []bool{true, false} {
		t.Run(fmt.Sprintf("excluded=%t", excluded), func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:admin-preregistered-%t?mode=memory&cache=shared", excluded)), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.AutoMigrate(Models()...); err != nil {
				t.Fatal(err)
			}
			store, _ := data.New(db)
			if err := store.AddModels(map[string]any{modelAdmin: data.ModelRegistration{Model: adminRecord{}, DashboardExcluded: excluded}}); err != nil {
				t.Fatal(err)
			}
			provider, _ := New(testConfig())
			err = core.RunLattice(context.Background(), map[string]core.Module{"data": store, "admin": provider}, core.InitializeOnlyStrategy)
			if excluded && err != nil {
				t.Fatalf("excluded pre-registration rejected: %v", err)
			}
			if !excluded && (err == nil || !strings.Contains(err.Error(), modelAdmin) || !strings.Contains(err.Error(), "dashboard")) {
				t.Fatalf("non-excluded pre-registration error = %v", err)
			}
		})
	}
}

func TestBootstrapAndRestart(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:admin-bootstrap?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatal(err)
	}
	dataModule, _ := data.New(db)
	cfg := testConfig()
	cfg.InitialSuperAdmin = &InitialSuperAdminConfig{Email: "  ADMIN@EXAMPLE.COM ", Name: "Root", Password: "secret"}
	first, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := core.RunLattice(ctx, map[string]core.Module{"data": dataModule, "admin": first, "check": bootstrapChecker{t: t, db: db, cancel: cancel}}); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&adminRecord{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("admins = %d", count)
	}
	var record adminRecord
	db.First(&record)
	if record.Email != "admin@example.com" || !verifyPassword(record.PasswordHash, "secret") {
		t.Fatal("bootstrap credentials were not normalized and hashed")
	}
	var assignments int64
	if err := db.Model(&AdminRoleAssignment{}).Where("admin_id = ? AND role_id = ?", record.ID, SuperAdminRoleID).Count(&assignments).Error; err != nil || assignments != 1 {
		t.Fatalf("initial Super Admin role assignments=%d err=%v", assignments, err)
	}
	oldHash := record.PasswordHash
	cfg.InitialSuperAdmin.Password = "changed"
	second, _ := New(cfg)
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": dataModule, "admin": second}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	db.First(&record)
	if record.PasswordHash != oldHash {
		t.Fatal("restart changed existing bootstrap password")
	}
}

type bootstrapChecker struct {
	t      *testing.T
	db     *gorm.DB
	cancel context.CancelFunc
}

func (b bootstrapChecker) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	var roles int64
	b.db.Model(&AdminRole{}).Where("id = ?", SuperAdminRoleID).Count(&roles)
	if roles != 1 {
		b.t.Errorf("super admin roles = %d", roles)
	}
	var permissions int64
	b.db.Model(&AdminPermission{}).Count(&permissions)
	if permissions < 6 {
		b.t.Errorf("permissions = %d", permissions)
	}
	b.cancel()
	return nil
}

type setupConsumer struct{ t *testing.T }

func (c *setupConsumer) Setup(context.Context, *core.ModuleManager, string) ([]string, error) {
	return nil, nil
}
func (c *setupConsumer) Run(ctx context.Context, manager *core.ModuleManager, _ string) error {
	mods := manager.FindModules[data.Module]()
	if len(mods) != 1 {
		return fmt.Errorf("data providers=%d", len(mods))
	}
	for _, m := range mods {
		for _, key := range []string{modelAdmin, modelRole, modelPermission, modelRoleAssignment, modelRolePermission, modelAuthAttempt} {
			if _, ok := m.GetModel(key); !ok {
				return fmt.Errorf("model %s not registered", key)
			}
		}
	}
	<-ctx.Done()
	return nil
}

func TestBootstrapConflictRollsBack(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:bootstrap-conflict?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatal(err)
	}
	existing := adminRecord{Admin: Admin{ID: "existing", Email: "same@example.com", Name: "Existing", Active: true}, PasswordHash: "preserve"}
	if err := db.Create(&existing).Error; err != nil {
		t.Fatal(err)
	}
	dm, _ := data.New(db)
	cfg := testConfig()
	cfg.InitialSuperAdmin = &InitialSuperAdminConfig{Email: "same@example.com", Name: "Replacement", Password: "new"}
	m, _ := New(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := core.RunLattice(ctx, map[string]core.Module{"data": dm, "admin": m}); err == nil {
		t.Fatal("bootstrap email conflict was accepted")
	}
	var roles, permissions int64
	db.Model(&AdminRole{}).Count(&roles)
	db.Model(&AdminPermission{}).Count(&permissions)
	if roles != 0 || permissions != 0 {
		t.Fatalf("failed bootstrap left role=%d permissions=%d", roles, permissions)
	}
	var preserved adminRecord
	if err := db.First(&preserved, "id = ?", "existing").Error; err != nil || preserved.PasswordHash != "preserve" {
		t.Fatalf("existing admin changed: %+v err=%v", preserved, err)
	}
}

func TestInitializationMigratesAdminModels(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:missing-migration?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	dm, _ := data.New(db)
	m, _ := New(testConfig())
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := core.RunLattice(ctx, map[string]core.Module{"data": dm, "admin": m}, core.InitializeOnlyStrategy); err != nil {
		t.Fatalf("initialize Admin models: %v", err)
	}
	for _, model := range Models() {
		if !db.Migrator().HasTable(model) {
			t.Errorf("Admin model table %T was not migrated", model)
		}
	}
}

type conflictingAdminModel struct{ Value string }

func TestSetupRejectsMissingDuplicateDataAndModelCollision(t *testing.T) {
	t.Run("missing Data", func(t *testing.T) {
		m, err := New(testConfig())
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := core.RunLattice(ctx, map[string]core.Module{"admin": m}); err == nil {
			t.Fatal("Setup accepted missing Data module")
		}
	})
	t.Run("duplicate Data", func(t *testing.T) {
		db, err := gorm.Open(sqlite.Open("file:admin-duplicate-data?mode=memory&cache=shared"), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.AutoMigrate(Models()...); err != nil {
			t.Fatal(err)
		}
		first, _ := data.New(db)
		second, _ := data.New(db)
		m, _ := New(testConfig())
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := core.RunLattice(ctx, map[string]core.Module{"data-one": first, "data-two": second, "admin": m}); err == nil {
			t.Fatal("Setup accepted multiple Data modules")
		}
	})
	t.Run("model key collision", func(t *testing.T) {
		db, err := gorm.Open(sqlite.Open("file:admin-model-collision?mode=memory&cache=shared"), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.AutoMigrate(Models()...); err != nil {
			t.Fatal(err)
		}
		dm, _ := data.New(db)
		if err := dm.AddModels(map[string]any{modelAdmin: conflictingAdminModel{}}); err != nil {
			t.Fatal(err)
		}
		m, _ := New(testConfig())
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := core.RunLattice(ctx, map[string]core.Module{"data": dm, "admin": m}); err == nil {
			t.Fatal("Setup accepted incompatible Admin model registration")
		}
	})
}

func TestSetupRegistersAdminSchemasWithoutPersistentWrites(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:admin-setup-only?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := New(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	strategy := func(ctx context.Context, manager *core.ModuleManager) error {
		for key, registered := range manager.GetModules() {
			if setup, ok := registered.(core.SetupModule); ok {
				if _, err := setup.Setup(ctx, manager, key); err != nil {
					return err
				}
			}
		}
		if db.Migrator().HasTable(&AdminPermission{}) {
			t.Fatal("Setup migrated persistent tables")
		}
		var permissions int64
		if err := db.Model(&AdminPermission{}).Count(&permissions).Error; err == nil || permissions != 0 {
			t.Fatalf("Setup wrote permissions: count=%d err=%v", permissions, err)
		}
		for _, key := range []string{modelAdmin, modelRole, modelPermission, modelRoleAssignment, modelRolePermission, modelAuthAttempt} {
			if _, ok := store.GetModel(key); !ok {
				t.Errorf("Setup did not register %q", key)
			}
		}
		return nil
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{"store": store, "admin": provider}, strategy); err != nil {
		t.Fatal(err)
	}
}

type stopRunModule struct {
	cancel  context.CancelFunc
	entered chan struct{}
}

func (m stopRunModule) Run(context.Context, *core.ModuleManager, string) error {
	close(m.entered)
	m.cancel()
	return nil
}

func TestAdminSetupReturnsActualProviderDependencies(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/dependency-keys.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	config := testConfig()
	config.AuthenticationPipeline = []string{"step-custom"}
	provider, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	permission := &permissionModule{definitions: []PermissionDefinition{{Key: "permission-contributor.read", Name: "Read", Description: "Read billing"}}}
	modules := map[string]core.Module{"database-custom": store, "event-custom": event.New(), "admin-custom": provider, "step-custom": orderedAuthStep{key: "custom"}, "permission-contributor": permission}
	var got [][]string
	strategy := func(ctx context.Context, manager *core.ModuleManager) error {
		deps, err := provider.Setup(ctx, manager, "admin-custom")
		if err != nil {
			return err
		}
		got = append(got, deps)
		graph := make(map[string][]string)
		for key := range manager.GetModules() {
			graph[key] = nil
		}
		graph["admin-custom"] = deps
		_, err = core.ResolveDependencies(graph)
		return err
	}
	if err := core.RunLattice(context.Background(), modules, strategy); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("setup result count=%d", len(got))
	}
	seen := make(map[string]bool)
	for _, key := range got[0] {
		seen[key] = true
	}
	for _, key := range []string{"database-custom", "event-custom", "step-custom"} {
		if !seen[key] {
			t.Errorf("dependency %q missing from %v", key, got[0])
		}
	}
	if seen["permission-contributor"] {
		t.Fatalf("permission metadata contributor introduced reverse dependency: %v", got[0])
	}
}

func TestRepeatedInitializationPreservesBootstrapCredentials(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/repeat-init.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.InitialSuperAdmin = &InitialSuperAdminConfig{Email: "root@example.com", Name: "Root", Password: "first-password"}
	for range 2 {
		store, err := data.New(db)
		if err != nil {
			t.Fatal(err)
		}
		provider, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := core.RunLattice(context.Background(), map[string]core.Module{"database": store, "admin": provider}, core.InitializeOnlyStrategy); err != nil {
			t.Fatal(err)
		}
		cfg.InitialSuperAdmin.Password = "second-password"
	}
	var admins []adminRecord
	if err := db.Find(&admins).Error; err != nil {
		t.Fatal(err)
	}
	if len(admins) != 1 || !verifyPassword(admins[0].PasswordHash, "first-password") {
		t.Fatalf("repeat initialization changed bootstrap credentials: %+v", admins)
	}
}

func TestRunOnlySkipsPersistentInitialization(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/runtime-only.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := New(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	entered := make(chan struct{})
	err = core.RunLattice(ctx, map[string]core.Module{"database": store, "admin": provider, "stop": stopRunModule{cancel, entered}}, core.RunOnlyStrategy)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	default:
		t.Fatal("runtime module did not start")
	}
	if db.Migrator().HasTable(&AdminPermission{}) {
		t.Fatal("run-only mode migrated Admin tables")
	}
}

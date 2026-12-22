package admin

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestHealthCheckRequiresProtectedRole(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/admin-health.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	m := &module{db: db}
	if err := m.HealthCheck(context.Background()); err == nil {
		t.Fatal("missing schema reported healthy")
	}
	if err := db.AutoMigrate(&AdminRole{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&AdminRole{ID: SuperAdminRoleID, Name: SuperAdminRoleName}).Error; err != nil {
		t.Fatal(err)
	}
	if err := m.HealthCheck(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.HealthCheck(ctx); err == nil {
		t.Fatal("canceled check reported healthy")
	}
}

func TestHealthCheckAdminLifecycleReadOnlyAndClosedDatabase(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/admin-health-lifecycle.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := New(Config{JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "admin-health", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if err := identity.(*module).HealthCheck(context.Background()); err == nil {
		t.Fatal("Admin before Setup reported healthy")
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{"database": store, "admin": identity}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	var before [3]int64
	if err := db.Model(&AdminRole{}).Count(&before[0]).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&AdminPermission{}).Count(&before[1]).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("admin_admins").Count(&before[2]).Error; err != nil {
		t.Fatal(err)
	}
	if err := identity.(*module).HealthCheck(context.Background()); err != nil {
		t.Fatalf("initialized Admin unhealthy: %v", err)
	}
	var after [3]int64
	if err := db.Model(&AdminRole{}).Count(&after[0]).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&AdminPermission{}).Count(&after[1]).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("admin_admins").Count(&after[2]).Error; err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("health check changed Admin data: before=%v after=%v", before, after)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := identity.(*module).HealthCheck(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled health check error=%v", err)
	}
	if err := db.Where("id = ?", SuperAdminRoleID).Delete(&AdminRole{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := identity.(*module).HealthCheck(context.Background()); err == nil {
		t.Fatal("missing protected role reported healthy")
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	if err := identity.(*module).HealthCheck(context.Background()); err == nil {
		t.Fatal("closed Admin database reported healthy")
	}
}

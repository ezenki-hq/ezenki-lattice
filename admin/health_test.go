package admin

import (
	"context"
	"testing"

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

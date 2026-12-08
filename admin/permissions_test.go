package admin

import (
	"context"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
	"time"
)

type permissionModule struct{ definitions []PermissionDefinition }

func (p *permissionModule) GetAdminPermissionDefinitions() []PermissionDefinition {
	return p.definitions
}
func (*permissionModule) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func TestPermissionProviderSyncAndRetention(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:permission-sync?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatal(err)
	}
	dm, _ := data.New(db)
	definition := PermissionDefinition{Key: "billing.invoice.read", Name: "Read invoices", Description: "View invoices"}
	p := &permissionModule{definitions: []PermissionDefinition{definition, definition}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	m, _ := New(testConfig())
	if err := core.RunLattice(ctx, map[string]core.Module{"data": dm, "admin": m, "billing": p}); err != nil {
		t.Fatal(err)
	}
	var row AdminPermission
	if err := db.First(&row, "key = ?", "billing.invoice.read").Error; err != nil {
		t.Fatal(err)
	}
	if row.Name != "Read invoices" {
		t.Fatal(row)
	}
	var definitionCount int64
	if err := db.Model(&AdminPermission{}).Where("key = ?", "billing.invoice.read").Count(&definitionCount).Error; err != nil || definitionCount != 1 {
		t.Fatalf("identical provider definition rows=%d err=%v", definitionCount, err)
	}
	p.definitions[0].Name = "View invoices"
	p.definitions[0].Description = "Updated"
	p.definitions[1] = p.definitions[0]
	ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel2()
	m2, _ := New(testConfig())
	if err := core.RunLattice(ctx2, map[string]core.Module{"data": dm, "admin": m2, "billing": p}); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&row, "key = ?", "billing.invoice.read").Error; err != nil {
		t.Fatal(err)
	}
	if row.Name != "View invoices" || row.Description != "Updated" {
		t.Fatalf("metadata not updated: %+v", row)
	}
	ctx3, cancel3 := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel3()
	m3, _ := New(testConfig())
	if err := core.RunLattice(ctx3, map[string]core.Module{"data": dm, "admin": m3}); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&row, "key = ?", "billing.invoice.read").Error; err != nil {
		t.Fatal("removed provider permission was deleted", err)
	}
}
func TestPermissionProviderConflictFailsSetup(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:permission-conflict?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	db.AutoMigrate(Models()...)
	dm, _ := data.New(db)
	p := &permissionModule{definitions: []PermissionDefinition{{Key: "admin.admins.read", Name: "Conflicting", Description: "Conflict"}}}
	m, _ := New(testConfig())
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := core.RunLattice(ctx, map[string]core.Module{"data": dm, "admin": m, "billing": p}); err == nil {
		t.Fatal("conflicting built-in permission definition accepted")
	}
}

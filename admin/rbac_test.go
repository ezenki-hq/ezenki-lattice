package admin

import (
	"context"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
)

func TestRolePermissionUnionAndLiveUpdates(t *testing.T) {
	m := preparedAdmin(t)
	ctx := context.Background()
	admin, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "rbac@example.com", Name: "RBAC", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	r1, err := m.CreateRole(ctx, CreateRoleInput{Name: "reader", Description: "read"})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := m.CreateRole(ctx, CreateRoleInput{Name: "operator", Description: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.AssignRole(ctx, admin.ID, r1.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.AssignRole(ctx, admin.ID, r2.ID); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"perm.read", "perm.write"} {
		if err := m.testInsertPermission(key); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.AssignPermission(ctx, r1.ID, "perm.read"); err != nil {
		t.Fatal(err)
	}
	if err := m.AssignPermission(ctx, r2.ID, "perm.write"); err != nil {
		t.Fatal(err)
	}
	permissions, err := m.GetAdminPermissions(ctx, admin.ID, Page{})
	if err != nil || len(permissions) != 2 {
		t.Fatalf("permissions=%v err=%v", permissions, err)
	}
	has, err := m.HasPermission(ctx, admin.ID, "perm.read")
	if err != nil || !has {
		t.Fatalf("has=%v err=%v", has, err)
	}
	if err := m.RemovePermission(ctx, r1.ID, "perm.read"); err != nil {
		t.Fatal(err)
	}
	has, _ = m.HasPermission(ctx, admin.ID, "perm.read")
	if has {
		t.Fatal("permission removal was not immediate")
	}
	inactive := false
	if _, err := m.UpdateAdmin(ctx, admin.ID, UpdateAdminInput{Active: &inactive}); err != nil {
		t.Fatal(err)
	}
	has, err = m.HasPermission(ctx, admin.ID, "perm.write")
	if err != nil || has {
		t.Fatalf("inactive admin has permission: %v %v", has, err)
	}
}
func (m *module) testInsertPermission(key string) error {
	id, err := newID()
	if err != nil {
		return err
	}
	return m.db.Create(&AdminPermission{ID: id, Key: key, Name: key, Description: key}).Error
}
func TestSuperAdminImplicitPermission(t *testing.T) {
	m := preparedAdmin(t)
	ctx := context.Background()
	root, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "root@example.com", Name: "Root", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.db.Create(&AdminRole{ID: SuperAdminRoleID, Name: SuperAdminRoleName}).Error; err != nil {
		t.Fatal(err)
	}
	if err := m.AssignRole(ctx, root.ID, SuperAdminRoleID); err != nil {
		t.Fatal(err)
	}
	if err := m.testInsertPermission("future.read"); err != nil {
		t.Fatal(err)
	}
	has, err := m.HasPermission(ctx, root.ID, "future.read")
	if err != nil || !has {
		t.Fatalf("has=%v err=%v", has, err)
	}
}

func TestAssignmentDatabaseConstraints(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:assignment-constraints?mode=memory&cache=shared&_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatal(err)
	}
	admin := adminRecord{Admin: Admin{ID: "valid-admin", Email: "valid@example.com", Name: "Valid", Active: true}, PasswordHash: "hash"}
	role := AdminRole{ID: "valid-role", Name: "valid", Description: ""}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	assignment := AdminRoleAssignment{AdminID: admin.ID, RoleID: role.ID}
	if err := db.Create(&assignment).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&assignment).Error; err == nil {
		t.Fatal("duplicate administrator-role assignment accepted")
	}
	if err := db.Create(&AdminRoleAssignment{AdminID: "missing", RoleID: role.ID}).Error; err == nil {
		t.Fatal("orphan administrator-role assignment accepted")
	}
}

func TestUnknownPermissionAndMissingParent(t *testing.T) {
	m := preparedAdmin(t)
	ctx := context.Background()
	root, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "known-root@example.com", Name: "Root", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.db.Create(&AdminRole{ID: SuperAdminRoleID, Name: SuperAdminRoleName}).Error; err != nil {
		t.Fatal(err)
	}
	if err := m.AssignRole(ctx, root.ID, SuperAdminRoleID); err != nil {
		t.Fatal(err)
	}
	has, err := m.HasPermission(ctx, root.ID, "permissions.never-registered")
	if err != nil || has {
		t.Fatalf("unknown permission result=%v err=%v", has, err)
	}
	if _, err := m.GetRolePermissions(ctx, "missing-role", Page{}); err != ErrNotFound {
		t.Fatalf("missing role error=%v", err)
	}
	if _, err := m.GetAdminPermissions(ctx, "missing-admin", Page{}); err != ErrNotFound {
		t.Fatalf("missing admin error=%v", err)
	}
}

package admin

import (
	"context"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"strings"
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

func TestRoleCRUDAndIdempotentAssignments(t *testing.T) {
	m := preparedAdmin(t)
	ctx := context.Background()
	a, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "role-crud@example.com", Name: "Roles", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	role, err := m.CreateRole(ctx, CreateRoleInput{Name: "  editor  ", Description: "edit content"})
	if err != nil || role.Name != "editor" {
		t.Fatalf("role=%+v err=%v", role, err)
	}
	if _, err := m.GetRole(ctx, role.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.AssignRole(ctx, a.ID, role.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.AssignRole(ctx, a.ID, role.ID); err != nil {
		t.Fatalf("duplicate role assignment was not a no-op: %v", err)
	}
	adminRoles, err := m.GetAdminRoles(ctx, a.ID, Page{})
	if err != nil || len(adminRoles) != 1 || adminRoles[0].ID != role.ID {
		t.Fatalf("admin roles=%v err=%v", adminRoles, err)
	}
	name, description := "publisher", "publish content"
	updated, err := m.UpdateRole(ctx, role.ID, UpdateRoleInput{Name: &name, Description: &description})
	if err != nil || updated.Name != name || updated.Description != description {
		t.Fatalf("updated role=%+v err=%v", updated, err)
	}
	roles, err := m.ListRoles(ctx, Page{Limit: 1})
	if err != nil || len(roles) != 1 {
		t.Fatalf("paged roles=%v err=%v", roles, err)
	}
	if err := m.RemoveRole(ctx, a.ID, role.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveRole(ctx, a.ID, role.ID); err != nil {
		t.Fatalf("removing absent role assignment was not a no-op: %v", err)
	}
	if err := m.DeleteRole(ctx, role.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteRole(ctx, role.ID); err != ErrNotFound {
		t.Fatalf("deleting missing role error=%v", err)
	}
	if _, err := m.CreateRole(ctx, CreateRoleInput{Name: "sUpEr AdMiN"}); err != ErrInvalidInput {
		t.Fatalf("case-variant reserved role error=%v", err)
	}
	tooLongName := strings.Repeat("r", 129)
	if _, err := m.UpdateRole(ctx, role.ID, UpdateRoleInput{Name: &tooLongName}); err != ErrInvalidInput {
		t.Fatalf("oversized role name update error=%v", err)
	}
	tooLongDescription := strings.Repeat("d", 1025)
	if _, err := m.UpdateRole(ctx, role.ID, UpdateRoleInput{Description: &tooLongDescription}); err != ErrInvalidInput {
		t.Fatalf("oversized role description update error=%v", err)
	}
}

func TestProtectedSuperAdminRoleBehavior(t *testing.T) {
	m := preparedAdmin(t)
	ctx := context.Background()
	if err := m.db.Create(&AdminRole{ID: SuperAdminRoleID, Name: SuperAdminRoleName, Description: "protected"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteRole(ctx, SuperAdminRoleID); err != ErrProtectedRole {
		t.Fatalf("delete protected role error=%v", err)
	}
	name := "Changed"
	if _, err := m.UpdateRole(ctx, SuperAdminRoleID, UpdateRoleInput{Name: &name}); err != ErrProtectedRole {
		t.Fatalf("rename protected role error=%v", err)
	}
	description := "Updated description"
	updated, err := m.UpdateRole(ctx, SuperAdminRoleID, UpdateRoleInput{Description: &description})
	if err != nil || updated.Description != description {
		t.Fatalf("protected role description update=%+v err=%v", updated, err)
	}
	if err := m.testInsertPermission("rbac.read"); err != nil {
		t.Fatal(err)
	}
	if err := m.AssignPermission(ctx, SuperAdminRoleID, "rbac.read"); err != ErrProtectedRole {
		t.Fatalf("explicit protected permission assignment error=%v", err)
	}
	permissions, err := m.GetRolePermissions(ctx, SuperAdminRoleID, Page{})
	if err != nil || len(permissions) == 0 {
		t.Fatalf("implicit Super Admin permissions=%v err=%v", permissions, err)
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
	permission := AdminPermission{ID: "valid-permission", Key: "valid.read", Name: "Read", Description: "Read data"}
	if err := db.Create(&permission).Error; err != nil {
		t.Fatal(err)
	}
	rolePermission := AdminRolePermission{RoleID: role.ID, PermissionID: permission.ID}
	if err := db.Create(&rolePermission).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&rolePermission).Error; err == nil {
		t.Fatal("duplicate role-permission assignment accepted")
	}
	if err := db.Create(&AdminRolePermission{RoleID: role.ID, PermissionID: "missing"}).Error; err == nil {
		t.Fatal("orphan role-permission assignment accepted")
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
	if err := m.RemoveRole(ctx, "missing-admin", "missing-role"); err != ErrNotFound {
		t.Fatalf("remove role with missing parents error=%v", err)
	}
	if err := m.RemovePermission(ctx, "missing-role", "missing.permission"); err != ErrNotFound {
		t.Fatalf("remove permission with missing parents error=%v", err)
	}
}

package admin

import (
	"context"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"path/filepath"
	"sync"
	"testing"
)

func preparedAdmin(t *testing.T) *module {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "admin.db")+"?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(Models()...); err != nil {
		t.Fatal(err)
	}
	value, err := New(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	m := value.(*module)
	m.db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	return m
}
func TestAdminCRUD(t *testing.T) {
	m := preparedAdmin(t)
	ctx := context.Background()
	created, err := m.CreateAdmin(ctx, CreateAdminInput{Email: " A@EXAMPLE.COM ", Name: "Alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if created.Email != "a@example.com" || !created.Active {
		t.Fatalf("created=%+v", created)
	}
	read, err := m.GetAdmin(ctx, created.ID)
	if err != nil || read.Email != created.Email {
		t.Fatalf("read=%+v err=%v", read, err)
	}
	name := "Alicia"
	updated, err := m.UpdateAdmin(ctx, created.ID, UpdateAdminInput{Name: &name})
	if err != nil || updated.Name != name {
		t.Fatalf("updated=%+v err=%v", updated, err)
	}
	items, err := m.ListAdmins(ctx, Page{})
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%v err=%v", items, err)
	}
	if err := m.ChangePassword(ctx, created.ID, "secret", "new-secret"); err != nil {
		t.Fatal(err)
	}
	if err := m.ChangePassword(ctx, created.ID, "secret", "third"); err == nil {
		t.Fatal("accepted wrong current password")
	}
	if err := m.ResetPassword(ctx, created.ID, "reset"); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteAdmin(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
}
func TestAdminEmailUniqueness(t *testing.T) {
	m := preparedAdmin(t)
	for i, email := range []string{"Test@Example.com", " test@example.com "} {
		_, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: email, Name: "Test", Password: "password"})
		if i == 0 && err != nil {
			t.Fatal(err)
		}
		if i == 1 && err == nil {
			t.Fatal("duplicate normalized email accepted")
		}
	}
}

func TestConcurrentChangePasswordOnlyOneStaleUpdateCommits(t *testing.T) {
	m := preparedAdmin(t)
	a, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "concurrent-password@example.com", Name: "Concurrent", Password: "current"})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, password := range []string{"first-new", "second-new"} {
		workers.Add(1)
		go func(password string) {
			defer workers.Done()
			<-start
			results <- m.ChangePassword(context.Background(), a.ID, "current", password)
		}(password)
	}
	close(start)
	workers.Wait()
	close(results)
	var succeeded int
	var newPasswords []string
	for _, password := range []string{"first-new", "second-new"} {
		newPasswords = append(newPasswords, password)
	}
	for err := range results {
		if err == nil {
			succeeded++
		} else if err != ErrConflict {
			t.Fatalf("stale concurrent password update error=%v, want ErrConflict", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("successful password changes=%d, want exactly one", succeeded)
	}
	var record adminRecord
	if err := m.db.First(&record, "id = ?", a.ID).Error; err != nil {
		t.Fatal(err)
	}
	valid := 0
	for _, password := range newPasswords {
		if verifyPassword(record.PasswordHash, password) {
			valid++
		}
	}
	if valid != 1 {
		t.Fatalf("valid new passwords=%d, want exactly one", valid)
	}
}

func TestLastSuperAdminProtection(t *testing.T) {
	m := preparedAdmin(t)
	ctx := context.Background()
	root, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "only-root@example.com", Name: "Root", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.db.Create(&AdminRole{ID: SuperAdminRoleID, Name: SuperAdminRoleName}).Error; err != nil {
		t.Fatal(err)
	}
	if err := m.db.Create(&AdminRoleAssignment{AdminID: root.ID, RoleID: SuperAdminRoleID}).Error; err != nil {
		t.Fatal(err)
	}
	inactive := false
	if _, err := m.UpdateAdmin(ctx, root.ID, UpdateAdminInput{Active: &inactive}); err != ErrLastSuperAdmin {
		t.Fatalf("deactivate last super admin err=%v", err)
	}
	if err := m.DeleteAdmin(ctx, root.ID); err != ErrLastSuperAdmin {
		t.Fatalf("delete last super admin err=%v", err)
	}
	if err := m.RemoveRole(ctx, root.ID, SuperAdminRoleID); err != ErrLastSuperAdmin {
		t.Fatalf("remove last super admin role err=%v", err)
	}
}

func TestResetPasswordForInactiveAdmin(t *testing.T) {
	m := preparedAdmin(t)
	ctx := context.Background()
	a, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "inactive-reset@example.com", Name: "Inactive", Password: "old"})
	if err != nil {
		t.Fatal(err)
	}
	inactive := false
	if _, err := m.UpdateAdmin(ctx, a.ID, UpdateAdminInput{Active: &inactive}); err != nil {
		t.Fatal(err)
	}
	if err := m.ResetPassword(ctx, a.ID, "new"); err != nil {
		t.Fatalf("trusted reset failed for inactive administrator: %v", err)
	}
	var record adminRecord
	if err := m.db.First(&record, "id = ?", a.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !verifyPassword(record.PasswordHash, "new") {
		t.Fatal("reset password was not stored")
	}
}

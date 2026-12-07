package admin

import (
	"context"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
)

func preparedAdmin(t *testing.T) *module {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:crudtest?mode=memory&cache=shared"), &gorm.Config{})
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
	m.db = db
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

package admin

import (
	"context"
	"errors"
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"path/filepath"
	"sync"
	"testing"
)

func TestConcurrentLastSuperAdminProtection(t *testing.T) {
	operations := map[string]func(*module, string) error{
		"role removal": func(m *module, id string) error { return m.RemoveRole(context.Background(), id, SuperAdminRoleID) },
		"deactivation": func(m *module, id string) error {
			active := false
			_, err := m.UpdateAdmin(context.Background(), id, UpdateAdminInput{Active: &active})
			return err
		},
		"deletion": func(m *module, id string) error { return m.DeleteAdmin(context.Background(), id) },
	}
	for name, operation := range operations {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "admin.db")
			dsn := fmt.Sprintf("file:%s?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on", path)
			open := func() *gorm.DB {
				db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
				if err != nil {
					t.Fatal(err)
				}
				return db
			}
			db1, db2 := open(), open()
			if err := db1.AutoMigrate(Models()...); err != nil {
				t.Fatal(err)
			}
			if err := db1.Create(&AdminRole{ID: SuperAdminRoleID, Name: SuperAdminRoleName}).Error; err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"root-one", "root-two"} {
				if err := db1.Create(&adminRecord{Admin: Admin{ID: id, Email: id + "@example.com", Name: id, Active: true}, PasswordHash: "test"}).Error; err != nil {
					t.Fatal(err)
				}
				if err := db1.Create(&AdminRoleAssignment{AdminID: id, RoleID: SuperAdminRoleID}).Error; err != nil {
					t.Fatal(err)
				}
			}
			first, _ := New(testConfig())
			second, _ := New(testConfig())
			first.(*module).db = db1
			second.(*module).db = db2
			start := make(chan struct{})
			results := make(chan error, 2)
			var workers sync.WaitGroup
			for _, item := range []struct {
				m  *module
				id string
			}{{first.(*module), "root-one"}, {second.(*module), "root-two"}} {
				workers.Add(1)
				go func(m *module, id string) { defer workers.Done(); <-start; results <- operation(m, id) }(item.m, item.id)
			}
			close(start)
			workers.Wait()
			close(results)
			var errs []error
			successes := 0
			for err := range results {
				errs = append(errs, err)
				if err == nil {
					successes++
				}
			}
			if successes != 1 {
				t.Fatalf("successful protected operations=%d results=%v", successes, errs)
			}
			loserFound := false
			for _, err := range errs {
				if errors.Is(err, ErrLastSuperAdmin) {
					loserFound = true
				}
			}
			if !loserFound {
				t.Fatalf("losing operation did not report last Super Admin protection: %v", errs)
			}
			var remaining int64
			if err := db1.Table("admin_role_assignments").Joins("JOIN admin_admins ON admin_admins.id=admin_role_assignments.admin_id").Where("role_id = ? AND active = ?", SuperAdminRoleID, true).Count(&remaining).Error; err != nil {
				t.Fatal(err)
			}
			if remaining < 1 {
				t.Fatalf("active Super Admins remaining=%d", remaining)
			}
		})
	}
}

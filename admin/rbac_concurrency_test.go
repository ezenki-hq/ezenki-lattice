package admin

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestConcurrentLastSuperAdminRemoval(t *testing.T) {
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
	for i, item := range []struct {
		m  *module
		id string
	}{{first.(*module), "root-one"}, {second.(*module), "root-two"}} {
		_ = i
		workers.Add(1)
		go func(m *module, id string) {
			defer workers.Done()
			<-start
			results <- m.RemoveRole(context.Background(), id, SuperAdminRoleID)
		}(item.m, item.id)
	}
	close(start)
	workers.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		}
	}
	if successes > 1 {
		t.Fatalf("both final-role removals succeeded")
	}
	var remaining int64
	if err := db1.Table("admin_role_assignments").Joins("JOIN admin_admins ON admin_admins.id=admin_role_assignments.admin_id").Where("role_id = ? AND active = ?", SuperAdminRoleID, true).Count(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if remaining < 1 {
		t.Fatalf("active Super Admin assignments remaining = %d", remaining)
	}
}

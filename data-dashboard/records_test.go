package datadashboard

import (
	"context"
	"errors"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/url"
	"strings"
	"testing"
)

type crudFixture struct {
	ID     int `gorm:"primaryKey"`
	Name   string
	Count  int
	Secret string `admin:"sensitive"`
}

func (crudFixture) TableName() string { return "crud_fixtures" }

var crudHookCalls []string

func (r *crudFixture) BeforeCreate(*gorm.DB) error {
	crudHookCalls = append(crudHookCalls, "before-create:"+r.Name)
	return nil
}
func (r *crudFixture) AfterCreate(*gorm.DB) error {
	crudHookCalls = append(crudHookCalls, "after-create:"+r.Name)
	return nil
}
func (r *crudFixture) BeforeUpdate(*gorm.DB) error {
	crudHookCalls = append(crudHookCalls, "before-update:"+r.Name)
	if r.Count == 4 {
		r.Count = 9
	}
	return nil
}
func (r *crudFixture) AfterUpdate(*gorm.DB) error {
	crudHookCalls = append(crudHookCalls, "after-update:"+r.Name)
	return nil
}
func (r *crudFixture) BeforeDelete(*gorm.DB) error {
	crudHookCalls = append(crudHookCalls, "before-delete:"+r.Name)
	if r.Name == "block" {
		return errors.New("secret hook error")
	}
	return nil
}
func (r *crudFixture) AfterDelete(*gorm.DB) error {
	crudHookCalls = append(crudHookCalls, "after-delete:"+r.Name)
	return nil
}
func TestTypedCRUD(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:?_foreign_keys=on"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&crudFixture{}); e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"crud": crudFixture{}}); e != nil {
		t.Fatal(e)
	}
	p := buildPolicies(store.GetModels(), nil)["crud"]
	crudHookCalls = nil
	if e = installExplicitCreateCallback(db); e != nil {
		t.Fatal(e)
	}
	if e = installExplicitUpdateCallback(db); e != nil {
		t.Fatal(e)
	}
	input, e := bindRecord(context.Background(), p, url.Values{"field.Name": {"Alpha"}, "state.Name": {"value"}, "field.Count": {"0"}, "state.Count": {"value"}, "field.Secret": {"original-secret"}, "state.Secret": {"value"}}, "create", nil)
	if e != nil {
		t.Fatal(e)
	}
	_, e = createRecord(context.Background(), db, p, input)
	if e != nil {
		t.Fatal(e)
	}
	var got crudFixture
	if e = db.First(&got).Error; e != nil {
		t.Fatal(e)
	}
	if got.Count != 0 || got.Name != "Alpha" || got.Secret != "original-secret" {
		t.Fatalf("created=%+v", got)
	}
	key := map[string]any{"ID": got.ID}
	update, e := bindRecord(context.Background(), p, url.Values{"field.Count": {"4"}, "state.Count": {"value"}, "field.Secret": {""}, "state.Secret": {"value"}}, "edit", nil)
	if e != nil {
		t.Fatal(e)
	}
	updated, e := updateRecord(context.Background(), db, p, key, update)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.First(&got, got.ID).Error; e != nil {
		t.Fatal(e)
	}
	if got.Count != 9 || got.Secret != "original-secret" {
		t.Fatalf("updated=%+v", got)
	}
	if updated == nil {
		t.Fatal("updated record missing")
	}
	if e = deleteRecords(context.Background(), db, p, []map[string]any{key, key}); e != nil {
		t.Fatal(e)
	}
	for _, event := range []string{"before-create:Alpha", "after-create:Alpha", "before-update:Alpha", "after-update:Alpha", "before-delete:Alpha", "after-delete:Alpha"} {
		count := 0
		for _, actual := range crudHookCalls {
			if actual == event {
				count++
			}
		}
		if count != 1 {
			t.Errorf("hook %q calls=%d; all=%v", event, count, crudHookCalls)
		}
	}
	var remaining int64
	if e = db.Model(&crudFixture{}).Where("id = ?", got.ID).Count(&remaining).Error; e != nil || remaining != 0 {
		t.Fatalf("record still present count=%d err=%v", remaining, e)
	}
}
func TestBulkDeleteRollback(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&crudFixture{}); e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"crud": crudFixture{}}); e != nil {
		t.Fatal(e)
	}
	p := buildPolicies(store.GetModels(), nil)["crud"]
	rows := []crudFixture{{Name: "a"}, {Name: "block"}}
	if e = db.Create(&rows).Error; e != nil {
		t.Fatal(e)
	}
	e = deleteRecords(context.Background(), db, p, []map[string]any{{"ID": rows[0].ID}, {"ID": rows[1].ID}})
	if e == nil {
		t.Fatal("delete hook failure did not fail")
	}
	if safe := safeOperationError(e); strings.Contains(safe.Error(), "secret hook error") {
		t.Fatal("hook error leaked")
	}
	var count int64
	if e = db.Model(&crudFixture{}).Count(&count).Error; e != nil || count != 2 {
		t.Fatalf("rollback count=%d err=%v", count, e)
	}
	if e = deleteRecords(context.Background(), db, p, nil); e == nil {
		t.Fatal("empty bulk delete accepted")
	}
	tooMany := make([]map[string]any, 101)
	for i := range tooMany {
		tooMany[i] = map[string]any{"ID": rows[0].ID}
	}
	if e = deleteRecords(context.Background(), db, p, tooMany); e == nil {
		t.Fatal("oversized bulk delete accepted")
	}
}

type manualKeyFixture struct {
	Key  string `gorm:"primaryKey;autoIncrement:false"`
	Name string
}

func (manualKeyFixture) TableName() string { return "manual_key_fixtures" }
func TestManualPrimaryKeyUpdate(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&manualKeyFixture{}); e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"manual": manualKeyFixture{}}); e != nil {
		t.Fatal(e)
	}
	p := buildPolicies(store.GetModels(), nil)["manual"]
	if e = installExplicitUpdateCallback(db); e != nil {
		t.Fatal(e)
	}
	row := manualKeyFixture{Key: "old", Name: "before"}
	if e = db.Create(&row).Error; e != nil {
		t.Fatal(e)
	}
	if _, e = updateRecord(context.Background(), db, p, map[string]any{}, recordInput{}); e == nil {
		t.Fatal("incomplete key update accepted")
	}
	input, e := bindRecord(context.Background(), p, url.Values{"field.Key": {"new"}, "state.Key": {"value"}}, "edit", nil)
	if e != nil {
		t.Fatal(e)
	}
	updated, e := updateRecord(context.Background(), db, p, map[string]any{"Key": "old"}, input)
	if e != nil {
		t.Fatal(e)
	}
	row = *updated.(*manualKeyFixture)
	if e = db.First(&row, "key = ?", "new").Error; e != nil || row.Name != "before" {
		t.Fatalf("manual key result=%+v err=%v", row, e)
	}
}

type softDeleteFixture struct {
	ID        int `gorm:"primaryKey"`
	Name      string
	DeletedAt gorm.DeletedAt
}

func (softDeleteFixture) TableName() string { return "soft_delete_fixtures" }
func TestTypedDeletePreservesSoftDelete(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&softDeleteFixture{}); e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"soft": softDeleteFixture{}}); e != nil {
		t.Fatal(e)
	}
	p := buildPolicies(store.GetModels(), nil)["soft"]
	row := softDeleteFixture{Name: "keep row"}
	if e = db.Create(&row).Error; e != nil {
		t.Fatal(e)
	}
	if e = deleteRecords(context.Background(), db, p, []map[string]any{{"ID": row.ID}}); e != nil {
		t.Fatal(e)
	}
	var active, total int64
	if e = db.Model(&softDeleteFixture{}).Count(&active).Error; e != nil {
		t.Fatal(e)
	}
	if e = db.Unscoped().Model(&softDeleteFixture{}).Count(&total).Error; e != nil {
		t.Fatal(e)
	}
	if active != 0 || total != 1 {
		t.Fatalf("soft delete active=%d total=%d", active, total)
	}
}

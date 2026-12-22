package data_test

import (
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type atomicRecord struct {
	ID    int64 `gorm:"primaryKey"`
	State string
	Count int
}

func TestFindAndUpdateReturnsUpdatedRows(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/atomic.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&atomicRecord{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]atomicRecord{{State: "ready"}, {State: "ready"}, {State: "skip"}}).Error; err != nil {
		t.Fatal(err)
	}
	var changed []atomicRecord
	n, err := data.FindAndUpdate(db.Model(&atomicRecord{}).Where("state = ?", "ready").Order("id"), &changed, map[string]any{"State": "claimed", "Count": gorm.Expr("count + 1")}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || len(changed) != 1 || changed[0].State != "claimed" || changed[0].Count != 1 {
		t.Fatalf("n=%d changed=%+v", n, changed)
	}
}

func TestAtomicUpdatePreservesPredicateAndDeleteBatch(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/scope.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&atomicRecord{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&[]atomicRecord{{State: "ready"}, {State: "ready"}, {State: "skip"}}).Error; err != nil {
		t.Fatal(err)
	}
	var changed []atomicRecord
	n, err := data.FindAndUpdate(db.Model(&atomicRecord{}).Where("state = ?", "skip").Order("id"), &changed, map[string]any{"State": "claimed"}, 1)
	if err != nil || n != 1 || changed[0].ID != 3 {
		t.Fatalf("update n=%d rows=%+v err=%v", n, changed, err)
	}
	n, err = data.DeleteBatch(db.Model(&atomicRecord{}).Where("state = ?", "ready").Order("id"), 1)
	if err != nil || n != 1 {
		t.Fatalf("delete n=%d err=%v", n, err)
	}
	var count int64
	if err = db.Model(&atomicRecord{}).Where("state = ?", "ready").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("remaining ready=%d", count)
	}
}

func TestRequireTransaction(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/tx.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = data.RequireTransaction(db, db); err == nil {
		t.Fatal("root database accepted as transaction")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	if err = data.RequireTransaction(db, tx); err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback()
}

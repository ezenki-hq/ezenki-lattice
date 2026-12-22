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

package data_test

import (
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type atomicRecord struct {
	ID    int64 `gorm:"primaryKey"`
	State string
	Count int
}

type compositeAtomicRecord struct {
	TenantID int64  `gorm:"primaryKey"`
	RecordID int64  `gorm:"primaryKey"`
	State    string `gorm:"not null"`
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
	if err = data.RequireTransaction(db, tx); err == nil {
		t.Fatal("closed transaction accepted")
	}
}

func TestFindAndUpdateConcurrentPools(t *testing.T) {
	path := t.TempDir() + "/claims.sqlite"
	open := func() *gorm.DB {
		db, err := gorm.Open(sqlite.Open("file:"+path+"?_busy_timeout=5000&_journal_mode=WAL"), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		pool, _ := db.DB()
		pool.SetMaxOpenConns(2)
		return db
	}
	db1, db2 := open(), open()
	if err := db1.AutoMigrate(&atomicRecord{}); err != nil {
		t.Fatal(err)
	}
	rows := make([]atomicRecord, 40)
	for i := range rows {
		rows[i].State = "ready"
	}
	if err := db1.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	ids := make(chan int64, 40)
	errs := make(chan error, 2)
	done := make(chan struct{}, 2)
	claim := func(db *gorm.DB) {
		defer func() { done <- struct{}{} }()
		for {
			var got []atomicRecord
			n, err := data.FindAndUpdate(db.Model(&atomicRecord{}).Where("state = ?", "ready").Order("id"), &got, map[string]any{"State": "claimed"}, 1)
			if err != nil {
				errs <- err
				return
			}
			if n == 0 {
				return
			}
			ids <- got[0].ID
		}
	}
	go claim(db1)
	go claim(db2)
	<-done
	<-done
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	close(ids)
	seen := map[int64]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate claim %d", id)
		}
		seen[id] = true
	}
	if len(seen) != 40 {
		t.Fatalf("claimed %d rows", len(seen))
	}
}

func TestDatabaseClockExpressions(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	nowExpr, err := data.DatabaseNow(db)
	if err != nil {
		t.Fatal(err)
	}
	afterExpr, err := data.DatabaseTimeAfter(db, 500*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	var beforeText, afterText string
	if err = db.Raw("SELECT ?", nowExpr).Scan(&beforeText).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Raw("SELECT ?", afterExpr).Scan(&afterText).Error; err != nil {
		t.Fatal(err)
	}
	before, e1 := time.Parse("2006-01-02 15:04:05.999", beforeText)
	after, e2 := time.Parse("2006-01-02 15:04:05.999", afterText)
	if e1 != nil || e2 != nil {
		t.Fatalf("clock parse before=%q after=%q: %v %v", beforeText, afterText, e1, e2)
	}
	if d := after.Sub(before); d < 400*time.Millisecond || d > 700*time.Millisecond {
		t.Fatalf("offset=%s", d)
	}
	if _, err = data.DatabaseTimeAfter(db, -time.Second); err == nil {
		t.Fatal("negative offset accepted")
	}
}

func TestAtomicUpdateValidationAndZeroLimit(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&atomicRecord{}); err != nil {
		t.Fatal(err)
	}
	rows := []atomicRecord{{ID: 99, State: "stale"}}
	n, err := data.FindAndUpdate(db.Model(&atomicRecord{}).Order("id"), &rows, map[string]any{"State": "claimed"}, 0)
	if err != nil || n != 0 || len(rows) != 0 {
		t.Fatalf("zero n=%d rows=%v err=%v", n, rows, err)
	}
	if _, err = data.FindAndUpdate(db.Model(&atomicRecord{}).Order("id"), &rows, map[string]any{"State": "claimed"}, -1); err == nil {
		t.Fatal("negative limit accepted")
	}
	if _, err = data.FindAndUpdate(db.Model(&atomicRecord{}), &rows, map[string]any{"State": "claimed"}, 1); err == nil {
		t.Fatal("unordered claim accepted")
	}
	if _, err = data.FindAndUpdate(db.Model(&atomicRecord{}).Order("id"), &rows, map[string]any{"Unknown": "claimed"}, 1); err == nil {
		t.Fatal("unknown field accepted")
	}
	if _, err = data.DeleteBatch(db.Model(&atomicRecord{}).Order("id"), -1); err == nil {
		t.Fatal("negative delete limit accepted")
	}
	if _, err = data.FindAndUpdate(db.Model(&atomicRecord{}).Offset(1).Order("id"), &rows, map[string]any{"State": "claimed"}, 1); err == nil {
		t.Fatal("offset scope accepted")
	}
	if _, err = data.FindAndUpdate(db.Model(&atomicRecord{}).Joins("INNER JOIN atomic_records AS joined ON joined.id = atomic_records.id").Order("atomic_records.id"), &rows, map[string]any{"State": "claimed"}, 1); err == nil {
		t.Fatal("join scope accepted")
	}
	if err = db.AutoMigrate(&compositeAtomicRecord{}); err != nil {
		t.Fatal(err)
	}
	var composite []compositeAtomicRecord
	if _, err = data.FindAndUpdate(db.Model(&compositeAtomicRecord{}).Order("tenant_id, record_id"), &composite, map[string]any{"State": "claimed"}, 1); err == nil {
		t.Fatal("composite primary key accepted")
	}
}

func TestFindAndUpdateCustomTableName(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Table("quoted_atomic_table").AutoMigrate(&atomicRecord{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Table("quoted_atomic_table").Create(&atomicRecord{State: "ready"}).Error; err != nil {
		t.Fatal(err)
	}
	var changed []atomicRecord
	n, err := data.FindAndUpdate(db.Table("quoted_atomic_table").Model(&atomicRecord{}).Where("state = ?", "ready").Order("id"), &changed, map[string]any{"State": "claimed"}, 1)
	if err != nil || n != 1 || changed[0].State != "claimed" {
		t.Fatalf("n=%d rows=%+v err=%v", n, changed, err)
	}
}

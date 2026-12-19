package datadashboard

import (
	"context"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"sync"
	"testing"
)

type concurrentDefault struct {
	ID      int  `gorm:"primaryKey"`
	Enabled bool `gorm:"default:true"`
}

func (concurrentDefault) TableName() string { return "concurrent_defaults" }
func TestCreateCallbackScopedAndConcurrent(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&concurrentDefault{}); e != nil {
		t.Fatal(e)
	}
	sqlDB, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	sqlDB.SetMaxOpenConns(1)
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"defaults": concurrentDefault{}}); e != nil {
		t.Fatal(e)
	}
	p := buildPolicies(store.GetModels(), nil)["defaults"]
	if e = installExplicitCreateCallback(db); e != nil {
		t.Fatal(e)
	}
	if e = installExplicitUpdateCallback(db); e != nil {
		t.Fatal(e)
	}
	if e = installExplicitCreateCallback(db); e != nil {
		t.Fatal(e)
	}
	if e = installExplicitUpdateCallback(db); e != nil {
		t.Fatal(e)
	}
	input := recordInput{Values: map[string]any{"Enabled": false}, Columns: []string{"enabled"}}
	const count = 12
	var wg sync.WaitGroup
	errors := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := createRecord(context.Background(), db, p, input); errors <- err }()
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	var rows []concurrentDefault
	if e = db.Find(&rows).Error; e != nil {
		t.Fatal(e)
	}
	if len(rows) != count {
		t.Fatalf("concurrent rows=%d", len(rows))
	}
	for _, row := range rows {
		if row.Enabled {
			t.Fatal("concurrent explicit false replaced by default")
		}
	}
	ordinary := &concurrentDefault{}
	if e = db.Create(ordinary).Error; e != nil {
		t.Fatal(e)
	}
	if !ordinary.Enabled {
		t.Fatal("ordinary GORM create was altered by dashboard callback")
	}
}

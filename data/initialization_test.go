package data_test

import (
	"context"
	"errors"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"strings"
	"testing"
)

type InitArticle struct {
	ID    uint
	Title string
}

func (InitArticle) TableName() string { return "initialization_articles" }

type initRegistrar struct{}

func (initRegistrar) Setup(_ context.Context, m *core.ModuleManager, _ string) ([]string, error) {
	store := m.FindModules[data.Module]()
	for key, d := range store {
		if err := d.AddModels(map[string]any{"article": InitArticle{}}); err != nil {
			return nil, err
		}
		return []string{key}, nil
	}
	return nil, nil
}
func TestInitializeOnlyMigratesRegisteredSchemas(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/init.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{"store": store, "registrar": initRegistrar{}}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable(&InitArticle{}) {
		t.Fatal("registered schema was not migrated")
	}
}

func TestInitializeOnlyIsRepeatableAndZeroSchemasAreNoop(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/repeat.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": store}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if len(store.GetModels()) != 0 {
		t.Fatal("zero-schema data module gained definitions")
	}
	store, _ = data.New(db)
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": store, "registrar": initRegistrar{}}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&InitArticle{Title: "kept"}).Error; err != nil {
		t.Fatal(err)
	}
	store, _ = data.New(db)
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": store, "registrar": initRegistrar{}}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&InitArticle{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("repeat migration count=%d err=%v", count, err)
	}
}

func TestInitializeMigrationFailureAndCancellation(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/failure.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE VIEW initialization_articles AS SELECT 1").Error; err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	err = core.RunLattice(context.Background(), map[string]core.Module{"data-key": store, "registrar": initRegistrar{}}, core.InitializeOnlyStrategy)
	if err == nil || !strings.Contains(err.Error(), "data-key") || !strings.Contains(err.Error(), "initialize") {
		t.Fatalf("migration error=%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store, _ = data.New(db)
	err = core.RunLattice(ctx, map[string]core.Module{"data": store}, core.InitializeOnlyStrategy)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled initialization error=%v", err)
	}
}

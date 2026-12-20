package main

import (
	"context"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/ezenki-hq/ezenki-lattice/data-dashboard/examples/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSeedInitializationRepeatable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]core.Module{"data": store, "examples": models.NewModule(), "seed": newSeedModule(db)}
	if err := core.RunLattice(context.Background(), modules, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&models.Product{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 12 {
		t.Fatalf("first product count = %d, want 12", count)
	}
	if err := db.Model(&models.Product{}).Where("sku = ?", "LAT-N8").Update("description", "operator edit").Error; err != nil {
		t.Fatal(err)
	}
	store, err = data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": store, "examples": models.NewModule(), "seed": newSeedModule(db)}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&models.Product{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 12 {
		t.Fatalf("repeated product count = %d, want 12", count)
	}
	var product models.Product
	if err := db.Where("sku = ?", "LAT-N8").First(&product).Error; err != nil {
		t.Fatal(err)
	}
	if product.Description != "operator edit" {
		t.Fatalf("repeated initialization overwrote operator edit: %q", product.Description)
	}
}

func TestSeedInitializationFailureRollsBack(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{"data": store, "examples": models.NewModule()}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TRIGGER reject_products BEFORE INSERT ON products BEGIN SELECT RAISE(ABORT, 'injected seed failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	store, err = data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	err = core.RunLattice(context.Background(), map[string]core.Module{"data": store, "examples": models.NewModule(), "seed": newSeedModule(db)}, core.InitializeOnlyStrategy)
	if err == nil {
		t.Fatal("seed initialization unexpectedly succeeded")
	}
	var categories, products int64
	if err := db.Model(&models.Category{}).Count(&categories).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&models.Product{}).Count(&products).Error; err != nil {
		t.Fatal(err)
	}
	if categories != 0 || products != 0 {
		t.Fatalf("partial seed persisted: categories=%d products=%d", categories, products)
	}
}

type stopRun struct{ cancel context.CancelFunc }

func (m stopRun) Run(context.Context, *core.ModuleManager, string) error { m.cancel(); return nil }

func TestSeedSkippedAtRuntime(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	err = core.RunLattice(ctx, map[string]core.Module{"data": store, "examples": models.NewModule(), "seed": newSeedModule(db), "stop": stopRun{cancel}}, core.RunOnlyStrategy)
	if err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&models.Product{}) {
		t.Fatal("run-only mode migrated or seeded product tables")
	}
}

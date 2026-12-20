package data_test

import (
	"context"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
)

type InitArticle struct {
	ID    uint
	Title string
}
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

package data_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

type Article struct {
	ID    uint
	Title string `gorm:"column:headline" admin:"label=Title"`
}

type hasValue interface{ ValueCapability() }
type hasPointer interface{ PointerCapability() }

type ValueModel struct{ Name string }

func (ValueModel) ValueCapability() {}

type PointerModel struct{ Name string }

func (*PointerModel) PointerCapability() {}

type InvalidRelation struct{ Missing MissingModel }
type MissingModel struct{ Unknown string }
type CycleA struct {
	ID       uint
	CycleBID uint
	Bs       []CycleB `gorm:"foreignKey:CycleAID"`
}
type CycleB struct {
	ID       uint
	CycleAID uint
	As       []CycleA `gorm:"foreignKey:CycleBID"`
}

func newDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestNew(t *testing.T) {
	if _, err := data.New(nil); err == nil {
		t.Fatal("New(nil) succeeded")
	}
	if _, err := data.New(&gorm.DB{}); err == nil {
		t.Fatal("New(zero DB) succeeded")
	}
	dialector := sqlite.Open(":memory:")
	if _, err := data.New(&gorm.DB{Config: &gorm.Config{Dialector: dialector}}); err == nil {
		t.Fatal("New(uninitialized DB) succeeded")
	}
	db := newDB(t)
	module, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	if module.GetDB() != db {
		t.Fatal("GetDB did not return configured DB")
	}
	if got := module.GetModels(); got == nil || len(got) != 0 {
		t.Fatalf("initial models = %#v", got)
	}
	got := module.GetModels()
	got["injected"] = nil
	if _, ok := module.GetModel("injected"); ok {
		t.Fatal("mutating returned map changed registry")
	}
	var _ core.Module = module
}

func TestModelRegistration(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "app_", SingularTable: true}, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	module, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := module.AddModels(map[string]any{"articles": Article{}, "copy": &Article{}, "": Article{}}); err != nil {
		t.Fatal(err)
	}
	definition, ok := module.GetModel("articles")
	if !ok || definition.Key() != "articles" || definition.Type() != reflect.TypeFor[Article]() {
		t.Fatalf("definition = %#v, %t", definition, ok)
	}
	if definition.Schema().Table != "app_article" {
		t.Fatalf("schema table = %q", definition.Schema().Table)
	}
	field := definition.Schema().FieldsByName["Title"]
	if field == nil || field.DBName != "headline" || field.StructField.Tag.Get("admin") != "label=Title" {
		t.Fatalf("schema field = %#v", field)
	}
	if db.Statement.Parse(&Article{}) != nil || db.Statement.Schema != definition.Schema() {
		t.Fatal("definition did not use GORM's parsed schema")
	}
	if _, ok := module.GetModel("missing"); ok {
		t.Fatal("found missing model")
	}
	all := module.GetModels()
	if len(all) != 3 {
		t.Fatalf("models count = %d", len(all))
	}
	delete(all, "articles")
	all["changed"] = definition
	if _, ok := module.GetModel("articles"); !ok {
		t.Fatal("returned map mutation changed registry")
	}
}

func TestInvalidModelRegistration(t *testing.T) {
	module, err := data.New(newDB(t))
	if err != nil {
		t.Fatal(err)
	}
	for key, model := range map[string]any{"nil": nil, "typed nil": (*Article)(nil), "scalar": 5, "slice": []Article{}, "double pointer": new(*Article), "relationship": InvalidRelation{}} {
		err := module.AddModels(map[string]any{key: model})
		if err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("AddModels(%q) = %v", key, err)
		}
		if _, ok := module.GetModel(key); ok {
			t.Errorf("invalid key %q was published", key)
		}
	}
	if err := module.AddModels(map[string]any{"existing": Article{}}); err != nil {
		t.Fatal(err)
	}
	original, _ := module.GetModel("existing")
	err = module.AddModels(map[string]any{"valid sibling": ValueModel{}, "existing": PointerModel{}})
	if err == nil {
		t.Fatal("duplicate key succeeded")
	}
	if _, ok := module.GetModel("valid sibling"); ok {
		t.Fatal("partial batch was published")
	}
	current, _ := module.GetModel("existing")
	if current != original {
		t.Fatal("duplicate replaced original definition")
	}
	err = module.AddModels(map[string]any{"valid parse sibling": Article{}, "invalid parse": InvalidRelation{}})
	if err == nil {
		t.Fatal("invalid schema registration succeeded")
	}
	if _, ok := module.GetModel("valid parse sibling"); ok {
		t.Fatal("schema parse failure partially published batch")
	}
}

func TestFindModelsByInterface(t *testing.T) {
	module, err := data.New(newDB(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := module.AddModels(map[string]any{"value": ValueModel{}, "pointer": PointerModel{}, "plain": Article{}}); err != nil {
		t.Fatal(err)
	}
	values, err := module.FindModelsByInterface(reflect.TypeFor[hasValue]())
	if err != nil || len(values) != 1 || values["value"] == nil {
		t.Fatalf("value matches = %v, %v", values, err)
	}
	pointers, err := module.FindModelsByInterface(reflect.TypeFor[hasPointer]())
	if err != nil || len(pointers) != 1 || pointers["pointer"] == nil {
		t.Fatalf("pointer matches = %v, %v", pointers, err)
	}
	empty, err := module.FindModelsByInterface(reflect.TypeFor[interface{ Missing() }]())
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty matches = %v, %v", empty, err)
	}
	delete(values, "value")
	if _, ok := module.GetModel("value"); !ok {
		t.Fatal("mutating discovery results changed registry")
	}
	for _, invalid := range []reflect.Type{nil, reflect.TypeFor[Article]()} {
		if _, err := module.FindModelsByInterface(invalid); err == nil {
			t.Errorf("FindModelsByInterface(%v) succeeded", invalid)
		}
	}
}

func TestConcurrentRegistryAccess(t *testing.T) {
	module, err := data.New(newDB(t))
	if err != nil {
		t.Fatal(err)
	}
	const count = 16
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range count {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			key := fmt.Sprintf("model-%d", i)
			if err := module.AddModels(map[string]any{key: Article{}}); err != nil {
				t.Error(err)
			}
			for range 20 {
				module.GetModel(key)
				module.GetModels()
				module.FindModelsByInterface(reflect.TypeFor[hasValue]())
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if len(module.GetModels()) != count {
		t.Fatalf("registry size = %d", len(module.GetModels()))
	}
	var wins int
	var mu sync.Mutex
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := module.AddModels(map[string]any{"duplicate": Article{}})
			mu.Lock()
			if err == nil {
				wins++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("duplicate registration winners = %d", wins)
	}
}

func TestConcurrentRelatedSchemaRegistration(t *testing.T) {
	module, err := data.New(newDB(t))
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	go func() { results <- module.AddModels(map[string]any{"cycle-a": CycleA{}}) }()
	go func() { results <- module.AddModels(map[string]any{"cycle-b": CycleB{}}) }()
	for range 2 {
		select {
		case err := <-results:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("related schema registration deadlocked")
		}
	}
	if len(module.GetModels()) != 2 {
		t.Fatalf("registered models = %d", len(module.GetModels()))
	}
}

func TestDataRun(t *testing.T) {
	module, err := data.New(newDB(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := module.(core.RunModule).Run(context.Background(), &core.ModuleManager{}, "test"); err != nil {
		t.Fatal(err)
	}
}

package datadashboard

import (
	"context"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/url"
	"reflect"
	"testing"
)

type defaultsFixture struct {
	ID        int     `gorm:"primaryKey"`
	Active    bool    `gorm:"default:true"`
	Rank      int     `gorm:"default:7"`
	Name      string  `gorm:"default:fallback"`
	Nick      *string `gorm:"default:nick"`
	HookValue bool    `gorm:"-"`
}

func (defaultsFixture) TableName() string { return "defaults_fixtures" }

var defaultHookCalls int

func (r *defaultsFixture) BeforeCreate(*gorm.DB) error {
	defaultHookCalls++
	r.HookValue = r.Active
	return nil
}
func TestCreateDefaultHookSemantics(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&defaultsFixture{}); e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"defaults": defaultsFixture{}}); e != nil {
		t.Fatal(e)
	}
	def, _ := store.GetModel("defaults")
	p := buildPolicies(store.GetModels(), nil)["defaults"]
	if e = installExplicitCreateCallback(db); e != nil {
		t.Fatal(e)
	}
	defaultHookCalls = 0
	originalSchema := def.Schema()
	originalNameField := def.Schema().FieldsByName["Name"]
	originalNameValueOf := originalNameField.ValueOf
	if e = installExplicitCreateCallback(db); e != nil {
		t.Fatal(e)
	}
	input, e := bindRecord(context.Background(), p, url.Values{"field.Active": {"false"}, "state.Active": {"value"}, "field.Rank": {"0"}, "state.Rank": {"value"}, "field.Name": {""}, "state.Name": {"value"}, "state.Nick": {"null"}}, "create", nil)
	if e != nil {
		t.Fatal(e)
	}
	created, e := createRecord(context.Background(), db, p, input)
	if e != nil {
		t.Fatal(e)
	}
	var got defaultsFixture
	if e = db.First(&got).Error; e != nil {
		t.Fatal(e)
	}
	if got.Active || got.Rank != 0 || got.Name != "" || got.Nick != nil || got.HookValue {
		t.Fatalf("explicit defaults replaced or hook wrong: %+v", got)
	}
	if defaultHookCalls != 1 {
		t.Fatalf("hook calls=%d", defaultHookCalls)
	}
	_ = created
	defaults, e := bindRecord(context.Background(), p, url.Values{"state.Active": {"default"}, "state.Rank": {"default"}, "state.Name": {"default"}, "state.Nick": {"default"}}, "create", nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = createRecord(context.Background(), db, p, defaults); e != nil {
		t.Fatal(e)
	}
	var all []defaultsFixture
	if e = db.Order("id").Find(&all).Error; e != nil {
		t.Fatal(e)
	}
	if len(all) != 2 || !all[1].Active || all[1].Rank != 7 || all[1].Name != "fallback" || all[1].Nick == nil || *all[1].Nick != "nick" {
		t.Fatalf("defaults=%+v", all)
	}
	if defaultHookCalls != 2 {
		t.Fatalf("hook calls=%d", defaultHookCalls)
	}
	if def.Schema() != originalSchema || def.Schema().FieldsByName["Name"] != originalNameField || reflect.ValueOf(def.Schema().FieldsByName["Name"].ValueOf).Pointer() != reflect.ValueOf(originalNameValueOf).Pointer() {
		t.Fatal("shared GORM schema changed")
	}
	ordinary := &defaultsFixture{}
	if e = db.Create(ordinary).Error; e != nil {
		t.Fatal(e)
	}
	if !ordinary.Active || ordinary.Rank != 7 || ordinary.Name != "fallback" || ordinary.Nick == nil || *ordinary.Nick != "nick" {
		t.Fatalf("ordinary GORM defaults changed: %+v", ordinary)
	}
	if def.Schema().FieldsByName["Name"].DefaultValueInterface != "fallback" {
		t.Fatal("shared schema metadata was mutated")
	}
}

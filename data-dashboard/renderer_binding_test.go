package datadashboard

import (
	"context"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/url"
	"testing"
)

type rendererBindFixture struct {
	Name   string `admin:"renderer=money"`
	Locked string `gorm:"->" admin:"renderer=money"`
	Secret string `admin:"sensitive;renderer=money"`
	Status string `admin:"input=select"`
}

func (rendererBindFixture) DataDashboardMetadata() ModelMetadata {
	return ModelMetadata{Fields: map[string]FieldMetadata{"Status": {Options: []Option{{Value: "active", Label: "Active"}, {Value: "inactive", Label: "Inactive"}}}}}
}
func TestRendererParsingAndReadOnlyGuard(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"render": rendererBindFixture{}}); e != nil {
		t.Fatal(e)
	}
	renderer := &recordingRenderer{}
	renderers := map[string]FieldRenderer{"billing.money": renderer}
	p := buildPolicies(store.GetModels(), renderers)["render"]
	input, e := bindRecord(context.Background(), p, url.Values{"field.Name": {"123"}, "state.Name": {"value"}, "field.Status": {"active"}, "state.Status": {"value"}}, "create", renderers)
	if e != nil || input.Values["Name"] != "123" || renderer.parseCalls != 1 {
		t.Fatalf("custom parse input=%+v calls=%d err=%v", input, renderer.parseCalls, e)
	}
	if _, e = bindRecord(context.Background(), p, url.Values{"field.Status": {"invalid"}, "state.Status": {"value"}, "field.Name": {"x"}, "state.Name": {"value"}}, "create", renderers); e == nil {
		t.Fatal("enum value outside the metadata allowlist accepted")
	}
	callsBeforeReadOnly := renderer.parseCalls
	if _, e = bindRecord(context.Background(), p, url.Values{"field.Locked": {"bad"}, "state.Locked": {"value"}}, "create", renderers); e == nil {
		t.Fatal("read-only renderer field accepted")
	}
	if renderer.parseCalls != callsBeforeReadOnly {
		t.Fatal("read-only field invoked custom renderer")
	}
	input, e = bindRecord(context.Background(), p, url.Values{"field.Secret": {""}, "state.Secret": {"value"}, "replace.Secret": {"1"}}, "edit", renderers)
	if e != nil || input.Values["Secret"] != "" {
		t.Fatalf("explicit sensitive empty replacement=%#v err=%v", input.Values, e)
	}
	if _, ok := input.SafeValues["Secret"]; ok {
		t.Fatal("sensitive replacement stored in safe redisplay values")
	}
}

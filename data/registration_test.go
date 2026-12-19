package data_test

import (
	"reflect"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/data"
)

func TestModelRegistrationDescriptor(t *testing.T) {
	module, err := data.New(newDB(t))
	if err != nil {
		t.Fatal(err)
	}
	registrations := map[string]any{
		"plain":    Article{},
		"excluded": data.ModelRegistration{Model: Article{}, DashboardExcluded: true},
		"pointer":  &data.ModelRegistration{Model: &Article{}},
	}
	if err := module.AddModels(registrations); err != nil {
		t.Fatal(err)
	}
	for key, wantExcluded := range map[string]bool{"plain": false, "excluded": true, "pointer": false} {
		definition, ok := module.GetModel(key)
		if !ok || definition.DashboardExcluded() != wantExcluded {
			t.Fatalf("model %q definition=%v excluded=%v, want %v", key, ok, definition != nil && definition.DashboardExcluded(), wantExcluded)
		}
		if definition.Type() != reflect.TypeFor[Article]() {
			t.Fatalf("model %q type = %v", key, definition.Type())
		}
	}
	value, ok := module.GetModel("excluded")
	if !ok {
		t.Fatal("excluded model missing")
	}
	instance := value.New()
	if err := value.SetValues(instance, map[string]any{"Title": "registered"}); err != nil {
		t.Fatal(err)
	}
	got, err := value.GetValue(instance, "Title")
	if err != nil || got != "registered" {
		t.Fatalf("excluded model typed access = %v, %v", got, err)
	}
	if value.Schema() == nil || value.NewSlice() == nil {
		t.Fatal("excluded model lost schema or typed slice support")
	}
}

func TestRegistrationDescriptorAtomicity(t *testing.T) {
	module, err := data.New(newDB(t))
	if err != nil {
		t.Fatal(err)
	}
	invalid := map[string]any{
		"nil model":                 data.ModelRegistration{Model: nil},
		"nil descriptor":            (*data.ModelRegistration)(nil),
		"nested descriptor":         data.ModelRegistration{Model: data.ModelRegistration{Model: Article{}}},
		"nested pointer descriptor": data.ModelRegistration{Model: &data.ModelRegistration{Model: Article{}}},
	}
	for key, value := range invalid {
		err := module.AddModels(map[string]any{"valid sibling": Article{}, key: value})
		if err == nil {
			t.Errorf("invalid registration %q succeeded", key)
		}
		if _, ok := module.GetModel("valid sibling"); ok {
			t.Errorf("registration %q partially published a sibling", key)
		}
	}
	if err := module.AddModels(map[string]any{"existing": Article{}}); err != nil {
		t.Fatal(err)
	}
	if err := module.AddModels(map[string]any{"sibling": Article{}, "existing": data.ModelRegistration{Model: Article{}, DashboardExcluded: true}}); err == nil {
		t.Fatal("descriptor duplicate key succeeded")
	}
	if _, ok := module.GetModel("sibling"); ok {
		t.Fatal("duplicate registration partially published sibling")
	}
	definition, _ := module.GetModel("existing")
	if definition.DashboardExcluded() {
		t.Fatal("duplicate registration changed existing metadata")
	}
	mutated := data.ModelRegistration{Model: Article{}, DashboardExcluded: true}
	if err := module.AddModels(map[string]any{"snapshot": &mutated}); err != nil {
		t.Fatal(err)
	}
	mutated.DashboardExcluded = false
	snapshot, _ := module.GetModel("snapshot")
	if !snapshot.DashboardExcluded() {
		t.Fatal("descriptor mutation changed registered exclusion")
	}
}

func TestDescriptorPreservesTypedHelpers(t *testing.T) {
	module, err := data.New(newDB(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := module.AddModels(map[string]any{"articles": data.ModelRegistration{Model: Article{}, DashboardExcluded: true}}); err != nil {
		t.Fatal(err)
	}
	definition, _ := module.GetModel("articles")
	if err := module.AddModels(map[string]any{"plain": Article{}}); err != nil {
		t.Fatal(err)
	}
	plain, _ := module.GetModel("plain")
	if definition.Schema() != plain.Schema() {
		t.Fatal("same Go model registration no longer shares parsed GORM schema")
	}
	if err := definition.SetValues(definition.New(), map[string]any{"Title": "excluded"}); err != nil {
		t.Fatal(err)
	}
	if _, err := module.FindModelsByInterface(reflect.TypeFor[interface{ Nope() }]()); err != nil {
		t.Fatal(err)
	}
}

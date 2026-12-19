package datadashboard

import (
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type metadataRecord struct {
	ID      int    `gorm:"primaryKey" admin:"label=Record ID"`
	Name    string `gorm:"not null" admin:"label=Display name"`
	Secret  string `admin:"sensitive"`
	Comment string `gorm:"type:text"`
	Locked  string `gorm:"->"`
}

func (metadataRecord) TableName() string { return "metadata_records" }

type metadataOverride struct{ Name string }

func (*metadataOverride) DataDashboardMetadata() ModelMetadata {
	return ModelMetadata{DisplayName: "Entries", Description: "Useful records", Group: "Billing", RecordLabelField: "Name", TableFields: []string{}, SearchableFields: []string{}, Operations: &Operations{Read: true}, DefaultSort: []SortField{{Field: "Name", Descending: true}}, Fields: map[string]FieldMetadata{"Name": {Label: "Entry"}}}
}

type clearSensitive struct {
	Secret string `admin:"sensitive"`
}

func (clearSensitive) TableName() string { return "clear_sensitive" }
func (clearSensitive) DataDashboardMetadata() ModelMetadata {
	return ModelMetadata{Fields: map[string]FieldMetadata{"Secret": {Sensitive: false}}}
}

type valueMetadata struct{ Name string }

func (valueMetadata) DataDashboardMetadata() ModelMetadata {
	return ModelMetadata{DisplayName: "Value receiver"}
}

type aliasSecret struct {
	PK         int    `gorm:"primaryKey"`
	Credential string `gorm:"column:secret"`
}

func (aliasSecret) TableName() string { return "metadata_records" }

type brokenMetadata struct {
	ID int `gorm:"primaryKey"`
}

func (brokenMetadata) DataDashboardMetadata() ModelMetadata {
	return ModelMetadata{Fields: map[string]FieldMetadata{"Missing": {Sensitive: true}}}
}
func (brokenMetadata) TableName() string { return "metadata_records" }
func metadataStore(t *testing.T) data.Module {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	return store
}
func TestMetadataDefaultsAndOverrides(t *testing.T) {
	store := metadataStore(t)
	if err := store.AddModels(map[string]any{"records": metadataRecord{}, "override": metadataOverride{}, "clear": clearSensitive{}, "value": valueMetadata{}}); err != nil {
		t.Fatal(err)
	}
	policies := buildPolicies(store.GetModels(), nil)
	defaults := policies["records"]
	if defaults == nil || defaults.ConfigError != nil {
		t.Fatalf("default policy=%+v", defaults)
	}
	if !defaults.Operations.Read || !defaults.Operations.Create || !defaults.Operations.Update || !defaults.Operations.Delete {
		t.Fatalf("default operations=%+v", defaults.Operations)
	}
	if len(defaults.TableFields) != len(defaults.Fields) {
		t.Fatalf("nil table fields should include mapped readable fields including masked sensitive fields: %v", defaults.TableFields)
	}
	if len(defaults.SearchableFields) == 0 {
		t.Fatal("default text search fields missing")
	}
	if defaults.ByName["ID"].Info.Label != "Record ID" || defaults.ByName["Name"].Info.Label != "Display name" {
		t.Fatalf("admin labels not honored: %+v", defaults.ByName)
	}
	if !defaults.ByName["ID"].Info.Generated {
		t.Fatal("auto-generated integer primary key not marked generated")
	}
	if defaults.ByName["Locked"] == nil || !defaults.ByName["Locked"].Info.ReadOnly {
		t.Fatal("schema read-only restriction was not honored")
	}
	if !defaults.ByName["Name"].Info.Required {
		t.Fatal("schema not-null was not honored")
	}
	if !policies["clear"].ByName["Secret"].Info.Sensitive {
		t.Fatal("model metadata cleared a sensitive admin tag")
	}
	if policies["value"].Meta.DisplayName != "Value receiver" {
		t.Fatal("value receiver metadata was not discovered")
	}
	override := policies["override"]
	if override == nil || override.Meta.DisplayName != "Entries" || override.Meta.Description != "Useful records" || override.Meta.Group != "Billing" {
		t.Fatalf("metadata override=%+v", override)
	}
	if override.Operations.Create || !override.Operations.Read || override.Operations.Update || override.Operations.Delete {
		t.Fatalf("operation allowlist=%+v", override.Operations)
	}
	if override.TableFields == nil || len(override.TableFields) != 0 || override.SearchableFields == nil || len(override.SearchableFields) != 0 {
		t.Fatal("explicit empty field lists lost their meaning")
	}
	if override.ByName["Name"].Info.Label != "Entry" {
		t.Fatal("field label override ignored")
	}
	if override.DefaultSort[0].Field != "Name" || !override.DefaultSort[0].Descending {
		t.Fatalf("sort=%+v", override.DefaultSort)
	}
}
func TestPolicyAliasProtection(t *testing.T) {
	store := metadataStore(t)
	if err := store.AddModels(map[string]any{"base": metadataRecord{}, "alias": data.ModelRegistration{Model: aliasSecret{}, DashboardExcluded: true}, "bad": brokenMetadata{}}); err != nil {
		t.Fatal(err)
	}
	policies := buildPolicies(store.GetModels(), nil)
	base, alias := policies["base"], policies["alias"]
	if base == nil || alias == nil || !base.ByName["Secret"].Info.Sensitive || !base.Excluded || !alias.Excluded {
		t.Fatalf("alias policy failed: base=%+v alias=%+v", base, alias)
	}
	if policies["bad"] == nil || policies["bad"].ConfigError == nil || policies["base"].ConfigError == nil || !policies["base"].Excluded {
		t.Fatal("invalid metadata should safely disable every alias of its table")
	}
	if !policies["base"].Definition.Schema().FieldsByName["Secret"].Readable {
		t.Fatal("policy compilation mutated shared schema")
	}
}

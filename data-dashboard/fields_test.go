package datadashboard

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"reflect"
	"testing"
	"time"
)

type scalarFixture struct {
	ID       int `gorm:"primaryKey"`
	Text     string
	Number   int
	Ratio    float64
	Enabled  bool
	I8       int8
	U8       uint8
	F32      float32
	At       time.Time
	NullText sql.NullString
}

func TestScalarParsing(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"scalar": scalarFixture{}}); e != nil {
		t.Fatal(e)
	}
	p := buildPolicies(store.GetModels(), nil)["scalar"]
	cases := []struct {
		name, raw string
		want      any
	}{{"Text", "", ""}, {"Number", "0", int(0)}, {"Ratio", "1.25", float64(1.25)}, {"Enabled", "false", false}}
	for _, tc := range cases {
		v, e := parseScalar(p.ByName[tc.name], tc.raw, false)
		if e != nil || v != tc.want {
			t.Errorf("%s parsed %#v err=%v want %#v", tc.name, v, e, tc.want)
		}
	}
	for _, tc := range []struct {
		name, raw string
		want      any
	}{{"I8", "-8", int8(-8)}, {"U8", "255", uint8(255)}, {"F32", "0.5", float32(0.5)}, {"At", "2026-12-19T12:30", time.Date(2026, 12, 19, 12, 30, 0, 0, time.UTC)}, {"NullText", "nullable", sql.NullString{String: "nullable", Valid: true}}} {
		got, err := parseScalar(p.ByName[tc.name], tc.raw, false)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s got %#v err=%v want %#v", tc.name, got, err, tc.want)
		}
	}
	if got, err := parseScalar(p.ByName["NullText"], "", true); err != nil || got != (sql.NullString{}) {
		t.Fatalf("nullable null=%#v err=%v", got, err)
	}
	if _, e := parseScalar(p.ByName["Number"], "", true); e == nil {
		t.Fatal("non-nullable Go scalar accepted NULL")
	}
	if _, e := parseScalar(p.ByName["Number"], "NaN", false); e == nil {
		t.Fatal("invalid number accepted")
	}
}

type jsonInner struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}
type jsonFormFixture struct {
	ID                  int             `gorm:"primaryKey"`
	Object              map[string]any  `gorm:"serializer:json"`
	Detail              jsonInner       `gorm:"serializer:json"`
	Raw                 json.RawMessage `gorm:"type:json"`
	Bytes               []byte          `gorm:"type:json"`
	Date                time.Time
	NullNumber          sql.NullInt64
	*EmbeddedFormFields `gorm:"embedded"`
}
type EmbeddedFormFields struct{ Nick *string }

func TestStructuredAndNullableFieldParsing(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"json": jsonFormFixture{}}); e != nil {
		t.Fatal(e)
	}
	definition, _ := store.GetModel("json")
	p := buildPolicies(store.GetModels(), nil)["json"]
	for name, raw := range map[string]string{"Object": `{"enabled":true}`, "Detail": `{"label":"saved","count":3}`, "Raw": `{"name":"raw"}`, "Bytes": `{"bytes":1}`} {
		field := p.ByName[name]
		if field == nil {
			t.Fatalf("field %s missing from schema policy", name)
		}
		value, err := parseField(context.Background(), field, FieldInput{Field: field.Info, Raw: raw}, nil)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		if err := definition.SetValue(definition.New(), name, value); err != nil {
			t.Fatalf("assign %s: %v", name, err)
		}
	}
	if _, err := parseField(context.Background(), p.ByName["Raw"], FieldInput{Field: p.ByName["Raw"].Info, Raw: `{invalid`}, nil); err == nil {
		t.Fatal("invalid JSON accepted")
	}
	value, err := parseScalar(p.ByName["NullNumber"], "42", false)
	if err != nil || value != (sql.NullInt64{Int64: 42, Valid: true}) {
		t.Errorf("sql.NullInt64 parse=%#v err=%v", value, err)
	}
	nick, err := parseScalar(p.ByName["Nick"], "nested", false)
	if err != nil {
		t.Fatal(err)
	}
	instance := definition.New()
	if err := definition.SetValue(instance, "Nick", nick); err != nil {
		t.Fatalf("embedded pointer field assignment: %v", err)
	}
	if reflect.ValueOf(nick).Elem().String() != "nested" {
		t.Fatal("embedded pointer value changed")
	}
}
func TestScalarOverflowAndFiniteValues(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"scalar": scalarFixture{}}); e != nil {
		t.Fatal(e)
	}
	p := buildPolicies(store.GetModels(), nil)["scalar"]
	for _, test := range []struct{ name, raw string }{{"I8", "128"}, {"U8", "256"}, {"F32", "NaN"}, {"F32", "+Inf"}} {
		if _, err := parseScalar(p.ByName[test.name], test.raw, false); err == nil {
			t.Errorf("invalid scalar accepted: %s=%s", test.name, test.raw)
		}
	}
}

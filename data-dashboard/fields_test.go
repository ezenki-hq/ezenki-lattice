package datadashboard

import (
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
)

type scalarFixture struct {
	ID      int `gorm:"primaryKey"`
	Text    string
	Number  int
	Ratio   float64
	Enabled bool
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
	if _, e := parseScalar(p.ByName["Number"], "NaN", false); e == nil {
		t.Fatal("invalid number accepted")
	}
}

package datadashboard

import (
	"context"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"html/template"
	"testing"
)

type projectionRecord struct {
	ID     int    `gorm:"primaryKey"`
	Secret string `admin:"sensitive;renderer=custom"`
	Name   string `admin:"renderer=custom"`
}

func (projectionRecord) TableName() string { return "projection_records" }

type recordingRenderer struct{ calls, parseCalls int }

func (r *recordingRenderer) Render(_ context.Context, v FieldView) (template.HTML, error) {
	r.calls++
	if v.Field.Sensitive {
		return "", nil
	}
	return template.HTML(v.Value), nil
}
func (r *recordingRenderer) Parse(_ context.Context, v FieldInput) (any, error) {
	r.parseCalls++
	return v.Raw, nil
}
func TestSensitiveProjection(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"records": projectionRecord{}}); e != nil {
		t.Fatal(e)
	}
	renderer := &recordingRenderer{}
	renderers := map[string]FieldRenderer{"custom": renderer}
	p := buildPolicies(store.GetModels(), renderers)["records"]
	secret := p.ByName["Secret"]
	v, _, e := projectField(context.Background(), secret, &projectionRecord{Secret: "distinctive-secret"}, "detail", renderers)
	if e != nil {
		t.Fatal(e)
	}
	if v.Value != "••••••••" || renderer.calls != 0 {
		t.Fatalf("sensitive projection=%q calls=%d", v.Value, renderer.calls)
	}
	v, _, e = projectField(context.Background(), secret, &projectionRecord{Secret: "distinctive-secret"}, "edit", renderers)
	if e != nil {
		t.Fatal(e)
	}
	if v.Value != "" || renderer.calls != 0 {
		t.Fatalf("sensitive edit value=%q calls=%d", v.Value, renderer.calls)
	}
	v, _, e = projectField(context.Background(), p.ByName["Name"], &projectionRecord{Name: "safe"}, "detail", renderers)
	if e != nil {
		t.Fatal(e)
	}
	if v.Value != "safe" || renderer.calls != 1 {
		t.Fatalf("safe custom projection=%q calls=%d", v.Value, renderer.calls)
	}
}

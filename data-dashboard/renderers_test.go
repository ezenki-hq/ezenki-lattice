package datadashboard

import (
	"context"
	"html/template"
	"testing"
)

type testRenderer struct{}

func (testRenderer) Render(context.Context, FieldView) (template.HTML, error) { return "", nil }
func (testRenderer) Parse(_ context.Context, in FieldInput) (any, error)      { return in.Raw, nil }
func TestRendererDiscoveryAndBoundary(t *testing.T) {
	got, e := qualifyRenderers(map[string]map[string]FieldRenderer{"billing": {"money": testRenderer{}}})
	if e != nil || got["billing.money"] == nil {
		t.Fatalf("qualified renderers=%v err=%v", got, e)
	}
	if got["billing.money"] == nil {
		t.Fatal("provider-scoped name missing")
	}
	for _, providers := range []map[string]map[string]FieldRenderer{{"a": {"bad name": testRenderer{}}}, {"a": {"nil": nil}}} {
		if _, e := qualifyRenderers(providers); e == nil {
			t.Fatalf("invalid renderers accepted: %v", providers)
		}
	}
	if _, e := resolveRenderer("missing", nil); e == nil {
		t.Fatal("unknown renderer accepted")
	}
}

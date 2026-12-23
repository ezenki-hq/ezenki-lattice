package datadashboard

import (
	"context"
	"html/template"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/go-chi/chi/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type rendererProviderFixture struct {
	cancel     context.CancelFunc
	registered map[string]FieldRenderer
}

func (p *rendererProviderFixture) GetDataDashboardFieldRenderers() map[string]FieldRenderer {
	return p.registered
}
func (p *rendererProviderFixture) Run(context.Context, *core.ModuleManager, string) error {
	p.registered["money"] = nil
	p.cancel()
	return nil
}

type setupRenderer struct{}

func (setupRenderer) Render(context.Context, FieldView) (template.HTML, error) { return "", nil }
func (setupRenderer) Parse(_ context.Context, in FieldInput) (any, error)      { return in.Raw, nil }

type dashboardFixture struct{}

func (dashboardFixture) DashboardComponentHost() {}
func (dashboardFixture) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (dashboardFixture) Setup(context.Context, *core.ModuleManager, string) ([]string, error) {
	return nil, nil
}
func (dashboardFixture) GetEndpointKeys() []string           { return nil }
func (dashboardFixture) RegisterRoutes(huma.API, chi.Router) {}

type cancelFixture struct{ cancel context.CancelFunc }

func (c cancelFixture) Run(context.Context, *core.ModuleManager, string) error {
	c.cancel()
	return nil
}

func TestRendererDiscoveryAndSetupSnapshot(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rendererModule, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	provider := &rendererProviderFixture{cancel: cancel, registered: map[string]FieldRenderer{"money": setupRenderer{}}}
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]core.Module{"data-dashboard": rendererModule, "data": store, "dashboard": dashboardFixture{}, "billing": provider, "stop": cancelFixture{cancel}}
	if err := core.RunLattice(ctx, modules); err != nil {
		t.Fatal(err)
	}
	internal := rendererModule.(*module)
	internal.mu.RLock()
	got := internal.renderers["billing.money"]
	internal.mu.RUnlock()
	if got == nil {
		t.Fatal("renderer was not copied and qualified from its provider")
	}
}

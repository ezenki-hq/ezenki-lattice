package models

import (
	"testing"

	datadashboard "github.com/ezenki-hq/ezenki-lattice/data-dashboard"
)

func TestExampleMetadataAndModels(t *testing.T) {
	if got := len(Models()); got != 8 {
		t.Fatalf("Models() returned %d, want 8", got)
	}
	product := Product{}.DataDashboardMetadata()
	if product.DisplayName != "Products" || product.Group != "Commerce" || product.Fields["PriceCents"].Renderer != "example-renderers.money" {
		t.Fatalf("product metadata: %+v", product)
	}
	connection := APIConnection{}.DataDashboardMetadata()
	if !connection.Fields["Token"].Sensitive || len(connection.TableFields) != 6 {
		t.Fatalf("sensitive field metadata: %+v", connection)
	}
	audit := AuditEvent{}.DataDashboardMetadata()
	if audit.Operations == nil || *audit.Operations != (datadashboard.Operations{Read: true}) {
		t.Fatalf("audit metadata: %+v", audit.Operations)
	}
	regional := RegionalCode{}.DataDashboardMetadata()
	if regional.DisplayName != "Regional codes" {
		t.Fatalf("composite key model metadata: %+v", regional)
	}
}

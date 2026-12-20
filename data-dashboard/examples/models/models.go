// Package models contains the fictional models used by the Data Dashboard example.
package models

import (
	"context"
	"fmt"
	"html/template"
	"strconv"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	datadashboard "github.com/ezenki-hq/ezenki-lattice/data-dashboard"
)

type Category struct {
	ID       uint `gorm:"primaryKey"`
	Name     string
	Products []Product
}

func (Category) DataDashboardMetadata() datadashboard.ModelMetadata {
	return datadashboard.ModelMetadata{DisplayName: "Categories", Description: "Organize the products in the catalogue.", Group: "Commerce", RecordLabelField: "Name", TableFields: []string{"ID", "Name"}, SearchableFields: []string{"Name"}}
}

type Product struct {
	ID          uint `gorm:"primaryKey"`
	Name        string
	SKU         string `gorm:"uniqueIndex"`
	Description string `gorm:"type:text"`
	PriceCents  int64
	Active      bool `gorm:"default:true"`
	CategoryID  *uint
	Category    *Category
}

func (Product) DataDashboardMetadata() datadashboard.ModelMetadata {
	return datadashboard.ModelMetadata{DisplayName: "Products", Description: "Manage products and category assignments.", Group: "Commerce", RecordLabelField: "Name", TableFields: []string{"ID", "Name", "SKU", "PriceCents", "Active", "CategoryID"}, SearchableFields: []string{"Name", "SKU", "Description"}, DefaultSort: []datadashboard.SortField{{Field: "Name"}}, Fields: map[string]datadashboard.FieldMetadata{"SKU": {Label: "SKU"}, "PriceCents": {Label: "Price", Renderer: "example-renderers.money"}}}
}

type Order struct {
	ID        uint   `gorm:"primaryKey"`
	Number    string `gorm:"uniqueIndex"`
	Status    string
	Products  []Product `gorm:"many2many:example_order_products"`
	CreatedAt string
}

func (Order) DataDashboardMetadata() datadashboard.ModelMetadata {
	return datadashboard.ModelMetadata{DisplayName: "Orders", Description: "Review orders and their products.", Group: "Commerce", RecordLabelField: "Number", TableFields: []string{"ID", "Number", "Status", "CreatedAt"}, SearchableFields: []string{"Number", "Status"}, Fields: map[string]datadashboard.FieldMetadata{"Status": {Options: []datadashboard.Option{{Value: "pending", Label: "Pending"}, {Value: "paid", Label: "Paid"}, {Value: "shipped", Label: "Shipped"}}}}}
}

type Page struct {
	Slug      string `gorm:"primaryKey"`
	Title     string
	Body      string `gorm:"type:text"`
	Published bool   `gorm:"default:false"`
	Metadata  string `gorm:"type:json"`
}

func (Page) DataDashboardMetadata() datadashboard.ModelMetadata {
	return datadashboard.ModelMetadata{DisplayName: "Pages", Description: "Manage application content.", Group: "Application", RecordLabelField: "Title", TableFields: []string{"Slug", "Title", "Published"}, SearchableFields: []string{"Slug", "Title", "Body"}}
}

type APIConnection struct {
	ID        uint `gorm:"primaryKey"`
	Name      string
	Endpoint  string
	Token     string
	Enabled   bool `gorm:"default:true"`
	CreatedAt string
}

func (APIConnection) DataDashboardMetadata() datadashboard.ModelMetadata {
	return datadashboard.ModelMetadata{DisplayName: "API connections", Description: "Configure outbound service connections.", Group: "Application", RecordLabelField: "Name", TableFields: []string{"ID", "Name", "Endpoint", "Token", "Enabled", "CreatedAt"}, SearchableFields: []string{"Name", "Endpoint"}, Fields: map[string]datadashboard.FieldMetadata{"Token": {Label: "Access token", Sensitive: true}}}
}

type AuditEvent struct {
	ID        uint `gorm:"primaryKey"`
	Action    string
	Actor     string
	Detail    string `gorm:"type:text"`
	CreatedAt string
}

func (AuditEvent) DataDashboardMetadata() datadashboard.ModelMetadata {
	return datadashboard.ModelMetadata{DisplayName: "Audit events", Description: "Read-only activity history.", Group: "Application", RecordLabelField: "Action", TableFields: []string{"ID", "Action", "Actor", "CreatedAt"}, SearchableFields: []string{"Action", "Actor"}, Operations: &datadashboard.Operations{Read: true}}
}

type RegionalCode struct {
	Region string `gorm:"primaryKey"`
	Code   string `gorm:"primaryKey"`
	Label  string
}

func (RegionalCode) DataDashboardMetadata() datadashboard.ModelMetadata {
	return datadashboard.ModelMetadata{DisplayName: "Regional codes", Description: "Codes use a composite identity.", Group: "Application", RecordLabelField: "Label", TableFields: []string{"Region", "Code", "Label"}, SearchableFields: []string{"Region", "Code", "Label"}}
}

type ExcludedExample struct {
	ID    uint `gorm:"primaryKey"`
	Label string
}

func Models() []any {
	return []any{&Category{}, &Product{}, &Order{}, &Page{}, &APIConnection{}, &AuditEvent{}, &RegionalCode{}, &ExcludedExample{}}
}

type Module struct{}

func NewModule() *Module { return &Module{} }
func (*Module) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (*Module) Setup(_ context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	providers := manager.FindModules[data.Module]()
	if len(providers) != 1 {
		return nil, fmt.Errorf("example models require exactly one data module (found %d)", len(providers))
	}
	var dataKey string
	var store data.Module
	for key, provider := range providers {
		dataKey, store = key, provider
	}
	err := store.AddModels(map[string]any{
		"example.categories": &Category{}, "example.products": &Product{}, "example.orders": &Order{},
		"example.pages": &Page{}, "example.api-connections": &APIConnection{}, "example.audit-events": &AuditEvent{},
		"example.regional-codes": &RegionalCode{},
		"example.excluded":       data.ModelRegistration{Model: &ExcludedExample{}, DashboardExcluded: true},
	})
	if err != nil {
		return nil, err
	}
	return []string{dataKey}, nil
}

type RendererModule struct{}

func NewRendererModule() *RendererModule { return &RendererModule{} }
func (*RendererModule) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (*RendererModule) GetDataDashboardFieldRenderers() map[string]datadashboard.FieldRenderer {
	return map[string]datadashboard.FieldRenderer{"money": moneyRenderer{}}
}

type moneyRenderer struct{}

func (moneyRenderer) Render(_ context.Context, view datadashboard.FieldView) (template.HTML, error) {
	cents := int64(0)
	if view.Value != "" {
		var err error
		cents, err = strconv.ParseInt(view.Value, 10, 64)
		if err != nil {
			return "", fmt.Errorf("invalid price")
		}
	}
	if view.Mode == "create" || view.Mode == "edit" {
		return template.HTML(fmt.Sprintf(`<label><span class="dd-field-label">%s</span><input class="dd-input" type="number" min="0" step="1" name="field.%s" value="%d"></label>`, template.HTMLEscapeString(view.Field.Label), template.HTMLEscapeString(view.Field.Name), cents)), nil
	}
	return template.HTML(fmt.Sprintf("<span>$%d.%02d</span>", cents/100, cents%100)), nil
}
func (moneyRenderer) Parse(_ context.Context, input datadashboard.FieldInput) (any, error) {
	value, err := strconv.ParseInt(input.Raw, 10, 64)
	if err != nil || value < 0 {
		return nil, fmt.Errorf("enter a non-negative price in cents")
	}
	return value, nil
}

var _ core.Module = (*Module)(nil)
var _ core.SetupModule = (*Module)(nil)
var _ datadashboard.FieldRendererProvider = (*RendererModule)(nil)

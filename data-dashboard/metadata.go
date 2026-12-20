package datadashboard

import (
	"context"
	"html/template"
	"reflect"
)

// MetadataProvider optionally supplies presentation and operation metadata for a registered model.
type MetadataProvider interface{ DataDashboardMetadata() ModelMetadata }

type ModelMetadata struct {
	DisplayName      string
	Description      string
	Group            string
	RecordLabelField string
	TableFields      []string
	SearchableFields []string
	DefaultSort      []SortField
	Operations       *Operations
	Fields           map[string]FieldMetadata
}
type Operations struct{ Read, Create, Update, Delete bool }
type SortField struct {
	Field      string
	Descending bool
}
type FieldMetadata struct {
	Label     string
	ReadOnly  bool
	Sensitive bool
	Input     string
	Options   []Option
	Renderer  string
}
type Option struct{ Value, Label string }

// FieldInfo is the schema-derived information exposed to templates and renderers.
type FieldInfo struct {
	Name, Label, Kind, Input                                       string
	GoType                                                         reflect.Type
	Required, Nullable, ReadOnly, Sensitive, Generated, HasDefault bool
	Options                                                        []Option
}

// FieldView is a sanitized field value passed to trusted custom rendering code.
type FieldView struct {
	Field             FieldInfo
	Value, Mode, Name string
}

// FieldInput is a submitted scalar field value for renderer conversion.
type FieldInput struct {
	Field FieldInfo
	Raw   string
	Null  bool
}

// FieldRenderer renders and parses a custom scalar field without access to its record.
type FieldRenderer interface {
	Render(context.Context, FieldView) (template.HTML, error)
	Parse(context.Context, FieldInput) (any, error)
}

// FieldRendererProvider registers custom field renderers from another module.
type FieldRendererProvider interface {
	GetDataDashboardFieldRenderers() map[string]FieldRenderer
}

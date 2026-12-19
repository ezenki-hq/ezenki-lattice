package dashboard

import "html/template"

// The helper view types intentionally contain data rather than trusted HTML.
// Applications may define their own templates and views beside these helpers.
type HeaderView struct {
	Title, Description string
	Breadcrumbs        []Breadcrumb
	Action             *ButtonView
}
type TableView struct {
	Columns      []TableColumn
	Rows         []TableRow
	EmptyMessage string
}
type TableColumn struct{ Label, Align string }
type TableRow struct {
	Cells   []string
	Actions []ButtonView
}
type PaginationView struct {
	CurrentPage, TotalPages, Total int
	PageSize                       int
	PreviousURL, NextURL           string
}
type FormView struct {
	Action, Method, SubmitLabel string
	Fields                      []FieldView
	CSRFField                   template.HTML
}
type FieldView struct {
	Name, Label, Type, Value, Placeholder, Error string
	Required                                     bool
}
type ButtonView struct {
	Label, URL, Variant, Type string
	Disabled                  bool
}
type DialogView struct {
	ID, Title    string
	BodyTemplate string
}
type DropdownView struct {
	Label string
	Items []DropdownItem
}
type DropdownItem struct {
	Label, URL           string
	Divider, Destructive bool
}
type NotificationView struct{ Kind, Message string }
type StatusView struct{ Label, Kind string }
type ErrorView struct {
	BasePath       string
	Status         int
	Title, Message string
}

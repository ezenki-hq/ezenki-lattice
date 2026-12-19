package datadashboard

import (
	"context"
	"database/sql"
	"fmt"
	"html/template"
	"reflect"
	"strconv"
	"time"
)

func projectField(ctx context.Context, policy *fieldPolicy, record any, mode string, renderers map[string]FieldRenderer) (FieldView, template.HTML, error) {
	if policy == nil || record == nil {
		return FieldView{}, "", fmt.Errorf("field is unavailable")
	}
	view := FieldView{Field: policy.Info, Mode: mode, Name: policy.Info.Name}
	view.Field.Options = append([]Option(nil), policy.Info.Options...)
	if policy.Info.Sensitive {
		if mode == "table" || mode == "detail" {
			view.Value = "••••••••"
		} else {
			view.Value = ""
		}
		return view, template.HTML(template.HTMLEscapeString(view.Value)), nil
	}
	v := reflect.ValueOf(record)
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return view, "", fmt.Errorf("record is unavailable")
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return view, "", fmt.Errorf("record is unavailable")
	}
	field := policy.SchemaField.ReflectValueOf(ctx, v)
	for field.IsValid() && field.Kind() == reflect.Pointer {
		if field.IsNil() {
			field = reflect.Value{}
			break
		}
		field = field.Elem()
	}
	if field.IsValid() && field.CanInterface() {
		view.Value = safeScalar(field)
	}
	var rendered template.HTML
	if policyRenderer := policyRendererName(policy); policyRenderer != "" {
		renderer, err := resolveRenderer(policyRenderer, renderers)
		if err != nil {
			return FieldView{}, "", err
		}
		rendered, err = renderer.Render(ctx, view)
		if err != nil {
			return FieldView{}, "", fmt.Errorf("custom field renderer failed")
		}
		return view, rendered, nil
	}
	return view, template.HTML(template.HTMLEscapeString(view.Value)), nil
}

// Renderer is selected by the effective metadata already copied onto FieldInfo.Input only through its policy.
func policyRendererName(policy *fieldPolicy) string { return policy.renderer }
func safeScalar(v reflect.Value) string {
	if !v.IsValid() {
		return ""
	}
	if v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return ""
		}
		return safeScalar(v.Elem())
	}
	switch v.Type() {
	case reflect.TypeOf(sql.NullString{}):
		x := v.Interface().(sql.NullString)
		if x.Valid {
			return x.String
		}
		return ""
	case reflect.TypeOf(sql.NullInt64{}):
		x := v.Interface().(sql.NullInt64)
		if x.Valid {
			return strconv.FormatInt(x.Int64, 10)
		}
		return ""
	case reflect.TypeOf(sql.NullFloat64{}):
		x := v.Interface().(sql.NullFloat64)
		if x.Valid {
			return strconv.FormatFloat(x.Float64, 'f', -1, 64)
		}
		return ""
	case reflect.TypeOf(sql.NullBool{}):
		x := v.Interface().(sql.NullBool)
		if x.Valid {
			return strconv.FormatBool(x.Bool)
		}
		return ""
	case reflect.TypeOf(sql.NullTime{}):
		x := v.Interface().(sql.NullTime)
		if x.Valid {
			return x.Time.Format(time.RFC3339)
		}
		return ""
	}
	if v.Type() == reflect.TypeOf(time.Time{}) {
		return v.Interface().(time.Time).Format(time.RFC3339)
	}
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, v.Type().Bits())
	}
	return ""
}

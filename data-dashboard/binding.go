package datadashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"strings"
)

type recordInput struct {
	Values             map[string]any
	Columns            []string
	Relations          map[string]relationInput
	SafeValues, States map[string]string
}
type relationInput struct {
	State                           string
	Tokens, AddTokens, RemoveTokens []string
	Keys, AddKeys, RemoveKeys       []map[string]any
}

func bindRecord(ctx context.Context, p *modelPolicy, values url.Values, mode string, renderers map[string]FieldRenderer) (recordInput, error) {
	input := recordInput{Values: map[string]any{}, Relations: map[string]relationInput{}, SafeValues: map[string]string{}, States: map[string]string{}}
	if p == nil || p.Excluded || p.ConfigError != nil || !(mode == "create" || mode == "edit") {
		return input, bindingError("", "This model cannot be changed.")
	}
	if mode == "create" && !p.Operations.Create || mode == "edit" && !p.Operations.Update {
		return input, bindingError("", "This operation is not allowed.")
	}
	for key, items := range values {
		if key == "csrf_token" || key == "_csrf" {
			continue
		}
		prefix, name, ok := strings.Cut(key, ".")
		if !ok || name == "" || (prefix != "field" && prefix != "state" && prefix != "replace" && prefix != "relation" && prefix != "relation_state" && prefix != "relation_add" && prefix != "relation_remove") {
			return input, bindingError("", "The submitted form contains an unknown field.")
		}
		if strings.HasPrefix(prefix, "relation") {
			r := p.Relationships[name]
			if r == nil || !r.Available {
				return input, bindingError(name, "This relationship is unavailable.")
			}
			if prefix == "relation_state" && len(items) != 1 {
				return input, bindingError(name, "Invalid relationship state.")
			}
			if prefix != "relation_state" && len(items) > 100 {
				return input, bindingError(name, "Select fewer related records.")
			}
			value := input.Relations[name]
			switch prefix {
			case "relation":
				value.Tokens = append(value.Tokens, items...)
			case "relation_state":
				value.State = items[0]
			case "relation_add":
				value.AddTokens = append(value.AddTokens, items...)
			case "relation_remove":
				value.RemoveTokens = append(value.RemoveTokens, items...)
			}
			input.Relations[name] = value
			continue
		}
		field := p.ByName[name]
		if field == nil {
			return input, bindingError("", "The submitted form contains an unknown field.")
		}
		if prefix == "field" && len(items) > 1 || prefix != "field" && len(items) != 1 {
			return input, bindingError(name, "Enter only one value.")
		}
		if prefix == "field" && len(items) == 0 && field.Info.Kind != "boolean" {
			return input, bindingError(name, "Enter a value.")
		}
		if prefix == "replace" && (items[0] != "1" || !field.Info.Sensitive) {
			return input, bindingError(name, "Invalid replacement request.")
		}
	}
	for _, field := range p.Fields {
		name := field.Info.Name
		rawItems, hasRaw := values["field."+name]
		stateItems, hasState := values["state."+name]
		_, replace := values["replace."+name]
		if !hasRaw && !hasState && !replace {
			continue
		}
		state := ""
		if hasState {
			state = stateItems[0]
		}
		if state == "" {
			if hasRaw || replace {
				state = "value"
			} else if mode == "edit" {
				state = "keep"
			} else {
				state = "default"
			}
		}
		input.States[name] = state
		switch state {
		case "default":
			if mode != "create" || hasRaw || replace {
				return input, bindingError(name, "Invalid default state.")
			}
			continue
		case "keep":
			if mode != "edit" || hasRaw || replace {
				return input, bindingError(name, "Invalid preserve state.")
			}
			continue
		case "null":
			if !fieldWritable(field, mode) {
				return input, bindingError(name, "This field is read only.")
			}
			if hasRaw || replace {
				return input, bindingError(name, "Invalid null state.")
			}
			value, err := parseField(ctx, field, FieldInput{Field: field.Info, Null: true}, renderers)
			if err != nil {
				return input, bindingError(name, "This field cannot be empty.")
			}
			input.Values[name] = value
			input.Columns = append(input.Columns, field.SchemaField.DBName)
			continue
		case "value":
		default:
			return input, bindingError(name, "Invalid field state.")
		}
		if !fieldWritable(field, mode) {
			return input, bindingError(name, "This field is read only.")
		}
		raw := ""
		if hasRaw && len(rawItems) > 0 {
			raw = rawItems[0]
		}
		if field.Info.Kind == "boolean" && (!hasRaw || len(rawItems) == 0) {
			raw = "false"
		}
		if field.Info.Sensitive && raw == "" && !replace {
			if mode == "edit" || mode == "create" {
				continue
			}
		}
		parsed, err := parseField(ctx, field, FieldInput{Field: field.Info, Raw: raw}, renderers)
		if err != nil {
			return input, bindingError(name, "Enter a valid value.")
		}
		input.Values[name] = parsed
		input.Columns = append(input.Columns, field.SchemaField.DBName)
		if !field.Info.Sensitive {
			input.SafeValues[name] = raw
		}
	}
	return input, nil
}
func fieldWritable(field *fieldPolicy, mode string) bool {
	if field == nil || field.metaReadOnly || field.relationRestricted || field.Info.Generated || field.Info.Kind == "unsupported" && field.renderer == "" {
		return false
	}
	if mode == "create" {
		return field.SchemaField.Creatable
	}
	return field.SchemaField.Updatable
}
func bindingError(field, message string) error {
	fields := map[string]string{}
	if field != "" {
		fields[field] = message
	}
	return &operationError{Status: 422, Code: "invalid_input", Message: message, Fields: fields}
}
func parseField(ctx context.Context, field *fieldPolicy, input FieldInput, renderers map[string]FieldRenderer) (any, error) {
	if field == nil || field.metaReadOnly || field.Info.Generated {
		return nil, fmt.Errorf("field unavailable")
	}
	if input.Null {
		return parseScalar(field, "", true)
	}
	if len(field.Info.Options) > 0 {
		allowed := false
		for _, option := range field.Info.Options {
			if option.Value == input.Raw {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, fmt.Errorf("invalid option")
		}
	}
	if field.renderer != "" {
		renderer, err := resolveRenderer(field.renderer, renderers)
		if err != nil {
			return nil, err
		}
		value, err := renderer.Parse(ctx, input)
		if err != nil {
			return nil, fmt.Errorf("invalid custom field value")
		}
		if !assignableToField(field.Info.GoType, value) {
			return nil, fmt.Errorf("custom renderer returned incompatible value")
		}
		return value, nil
	}
	base := indirect(field.Info.GoType)
	if field.Info.Kind == "json" {
		if base.Kind() == reflect.Slice && base.Elem().Kind() == reflect.Uint8 {
			if !json.Valid([]byte(input.Raw)) {
				return nil, fmt.Errorf("invalid JSON")
			}
			value := reflect.MakeSlice(base, len(input.Raw), len(input.Raw))
			reflect.Copy(value, reflect.ValueOf([]byte(input.Raw)))
			if field.Info.GoType.Kind() == reflect.Pointer {
				ptr := reflect.New(base)
				ptr.Elem().Set(value)
				return ptr.Interface(), nil
			}
			return value.Interface(), nil
		}
		target := reflect.New(base)
		if err := json.Unmarshal([]byte(input.Raw), target.Interface()); err != nil {
			return nil, fmt.Errorf("invalid JSON")
		}
		value := target.Elem().Interface()
		if field.Info.GoType.Kind() == reflect.Pointer {
			ptr := reflect.New(base)
			ptr.Elem().Set(target.Elem())
			return ptr.Interface(), nil
		}
		return value, nil
	}
	return parseScalar(field, input.Raw, false)
}
func assignableToField(t reflect.Type, value any) bool {
	if value == nil {
		return t.Kind() == reflect.Pointer || t.Kind() == reflect.Interface || t.Kind() == reflect.Map || t.Kind() == reflect.Slice
	}
	return reflect.TypeOf(value).AssignableTo(t)
}

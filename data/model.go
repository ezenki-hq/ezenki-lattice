package data

import (
	"context"
	"fmt"
	"reflect"

	"gorm.io/gorm/schema"
)

// New allocates a fresh pointer to the model's Go struct type.
func (m *ModelDefinition) New() any { return reflect.New(m.modelType).Interface() }

// NewSlice allocates a pointer to a slice of the model's Go struct type.
func (m *ModelDefinition) NewSlice() any {
	return reflect.New(reflect.SliceOf(m.modelType)).Interface()
}

// GetValue returns a mapped Go field value by its Go struct field name.
func (m *ModelDefinition) GetValue(instance any, name string) (any, error) {
	value, err := m.instanceValue(instance, false)
	if err != nil {
		return nil, err
	}
	field, err := m.modelField(name)
	if err != nil {
		return nil, err
	}
	fieldValue, exists := readFieldPath(value, field.StructField.Index)
	if !exists {
		return nil, nil
	}
	return fieldValue.Interface(), nil
}

// SetValue assigns a compatible Go value to a mapped field by Go field name.
func (m *ModelDefinition) SetValue(instance any, name string, value any) error {
	modelValue, err := m.instanceValue(instance, true)
	if err != nil {
		return err
	}
	field, err := m.modelField(name)
	if err != nil {
		return err
	}
	return m.assignField(modelValue, field, value)
}

// GetValues returns all mapped Go fields keyed by their Go field names.
func (m *ModelDefinition) GetValues(instance any) (map[string]any, error) {
	modelValue, err := m.instanceValue(instance, false)
	if err != nil {
		return nil, err
	}
	values := make(map[string]any, len(m.schema.FieldsByName))
	for name, field := range m.schema.FieldsByName {
		if !m.isMappedField(name, field) {
			continue
		}
		value, exists := readFieldPath(modelValue, field.StructField.Index)
		if exists {
			values[name] = value.Interface()
		} else {
			values[name] = nil
		}
	}
	return values, nil
}

// SetValues validates and assigns mapped Go fields by their Go field names.
func (m *ModelDefinition) SetValues(instance any, values map[string]any) error {
	modelValue, err := m.instanceValue(instance, true)
	if err != nil {
		return err
	}
	type assignment struct {
		field *schema.Field
		value any
	}
	assignments := make([]assignment, 0, len(values))
	for name, value := range values {
		field, err := m.modelField(name)
		if err != nil {
			return err
		}
		if err := validateValue(m.modelType, field, value); err != nil {
			return err
		}
		assignments = append(assignments, assignment{field, value})
	}
	for _, item := range assignments {
		if err := m.assignField(modelValue, item.field, item.value); err != nil {
			return err
		}
	}
	return nil
}

func (m *ModelDefinition) instanceValue(instance any, writable bool) (reflect.Value, error) {
	if instance == nil {
		return reflect.Value{}, fmt.Errorf("model %s instance is nil", m.modelType)
	}
	value := reflect.ValueOf(instance)
	if value.Type() == m.modelType {
		if writable {
			return reflect.Value{}, fmt.Errorf("model %s instance must be a non-nil pointer", m.modelType)
		}
		return value, nil
	}
	if value.Type() != reflect.PointerTo(m.modelType) || value.IsNil() {
		return reflect.Value{}, fmt.Errorf("model %s requires an instance of %s or *%s", m.modelType, m.modelType, m.modelType)
	}
	if writable && !value.Elem().CanSet() {
		return reflect.Value{}, fmt.Errorf("model %s instance is not writable", m.modelType)
	}
	return value.Elem(), nil
}

func (m *ModelDefinition) modelField(name string) (*schema.Field, error) {
	field := m.schema.FieldsByName[name]
	if field == nil || !m.isMappedField(name, field) {
		return nil, fmt.Errorf("model %s has no mapped field %q", m.modelType, name)
	}
	return field, nil
}

func (m *ModelDefinition) isMappedField(name string, field *schema.Field) bool {
	m.schema.Relationships.Mux.RLock()
	defer m.schema.Relationships.Mux.RUnlock()
	_, relationship := m.schema.Relationships.Relations[name]
	return field.DBName != "" && field.DataType != "" && !relationship
}

func readFieldPath(value reflect.Value, indexes []int) (reflect.Value, bool) {
	for _, index := range indexes {
		if index < 0 {
			index = -index - 1
		}
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				return reflect.Value{}, false
			}
			value = value.Elem()
		}
		value = value.Field(index)
	}
	return value, value.IsValid() && value.CanInterface()
}

func (m *ModelDefinition) assignField(instance reflect.Value, field *schema.Field, value any) error {
	if err := validateValue(m.modelType, field, value); err != nil {
		return err
	}
	target := field.ReflectValueOf(context.Background(), instance)
	if !target.IsValid() || !target.CanSet() {
		return fmt.Errorf("model %s field %q cannot be set", m.modelType, field.Name)
	}
	if value == nil {
		target.Set(reflect.Zero(field.FieldType))
	} else {
		target.Set(reflect.ValueOf(value))
	}
	return nil
}

func validateValue(modelType reflect.Type, field *schema.Field, value any) error {
	if value == nil {
		switch field.FieldType.Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.UnsafePointer:
			return nil
		default:
			return fmt.Errorf("model %s field %q of type %s cannot be assigned nil", modelType, field.Name, field.FieldType)
		}
	}
	valueType := reflect.TypeOf(value)
	if !valueType.AssignableTo(field.FieldType) {
		return fmt.Errorf("model %s value of type %s is incompatible with field %q of type %s", modelType, valueType, field.Name, field.FieldType)
	}
	return nil
}

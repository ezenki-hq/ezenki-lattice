package datadashboard

import (
	"database/sql"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"time"
)

func parseScalar(field *fieldPolicy, raw string, null bool) (any, error) {
	if field == nil {
		return nil, fmt.Errorf("field unavailable")
	}
	if null {
		if !field.Info.Nullable {
			return nil, fmt.Errorf("field cannot be null")
		}
		switch field.Info.GoType {
		case reflect.TypeOf(sql.NullString{}):
			return sql.NullString{}, nil
		case reflect.TypeOf(sql.NullInt64{}):
			return sql.NullInt64{}, nil
		case reflect.TypeOf(sql.NullFloat64{}):
			return sql.NullFloat64{}, nil
		case reflect.TypeOf(sql.NullBool{}):
			return sql.NullBool{}, nil
		case reflect.TypeOf(sql.NullTime{}):
			return sql.NullTime{}, nil
		}
		if field.Info.GoType.Kind() == reflect.Pointer {
			return reflect.Zero(field.Info.GoType).Interface(), nil
		}
		return nil, nil
	}
	goType := field.Info.GoType
	base := indirect(goType)
	var parsed any
	switch {
	case base == reflect.TypeOf(time.Time{}):
		var value time.Time
		var err error
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04", "2006-01-02", "15:04"} {
			value, err = time.Parse(layout, raw)
			if err == nil {
				parsed = value
				break
			}
		}
		if parsed == nil {
			return nil, fmt.Errorf("invalid date or time")
		}
	case base == reflect.TypeOf(sql.NullString{}):
		parsed = sql.NullString{String: raw, Valid: true}
	case base == reflect.TypeOf(sql.NullInt64{}):
		n, e := strconv.ParseInt(raw, 10, 64)
		if e != nil {
			return nil, fmt.Errorf("invalid integer")
		}
		parsed = sql.NullInt64{Int64: n, Valid: true}
	case base == reflect.TypeOf(sql.NullFloat64{}):
		n, e := strconv.ParseFloat(raw, 64)
		if e != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, fmt.Errorf("invalid number")
		}
		parsed = sql.NullFloat64{Float64: n, Valid: true}
	case base == reflect.TypeOf(sql.NullBool{}):
		v, e := strconv.ParseBool(raw)
		if e != nil {
			return nil, fmt.Errorf("invalid boolean")
		}
		parsed = sql.NullBool{Bool: v, Valid: true}
	case base == reflect.TypeOf(sql.NullTime{}):
		v, e := time.Parse(time.RFC3339Nano, raw)
		if e != nil {
			return nil, fmt.Errorf("invalid date or time")
		}
		parsed = sql.NullTime{Time: v, Valid: true}
	default:
		switch base.Kind() {
		case reflect.String:
			parsed = raw
		case reflect.Bool:
			v, e := strconv.ParseBool(raw)
			if e != nil {
				return nil, fmt.Errorf("invalid boolean")
			}
			parsed = v
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			v, e := strconv.ParseInt(raw, 10, base.Bits())
			if e != nil {
				return nil, fmt.Errorf("invalid integer")
			}
			target := reflect.New(base).Elem()
			target.SetInt(v)
			parsed = target.Interface()
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			v, e := strconv.ParseUint(raw, 10, base.Bits())
			if e != nil {
				return nil, fmt.Errorf("invalid integer")
			}
			target := reflect.New(base).Elem()
			target.SetUint(v)
			parsed = target.Interface()
		case reflect.Float32, reflect.Float64:
			v, e := strconv.ParseFloat(raw, base.Bits())
			if e != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, fmt.Errorf("invalid number")
			}
			target := reflect.New(base).Elem()
			target.SetFloat(v)
			parsed = target.Interface()
		default:
			return nil, fmt.Errorf("unsupported field type")
		}
	}
	if goType.Kind() == reflect.Pointer {
		ptr := reflect.New(base)
		value := reflect.ValueOf(parsed)
		if !value.IsValid() || !value.Type().AssignableTo(base) {
			return nil, fmt.Errorf("incompatible field value")
		}
		ptr.Elem().Set(value)
		return ptr.Interface(), nil
	}
	value := reflect.ValueOf(parsed)
	if !value.IsValid() || !value.Type().AssignableTo(goType) {
		return nil, fmt.Errorf("incompatible field value")
	}
	return parsed, nil
}
func filterCompatible(field *fieldPolicy, op string) bool {
	if field == nil || field.Info.Sensitive {
		return false
	}
	kind := field.Info.Kind
	switch op {
	case "eq", "ne":
		return kind != "unsupported" && kind != "json"
	case "isnull", "notnull":
		return true
	case "lt", "lte", "gt", "gte":
		return kind == "integer" || kind == "number" || kind == "datetime"
	case "contains":
		return kind == "string"
	}
	return false
}

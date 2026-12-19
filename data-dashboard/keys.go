package datadashboard

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql/driver"
	"encoding"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm/schema"

	"github.com/ezenki-hq/ezenki-lattice/data"
)

const maxRecordToken = 16 << 10

var errNoPrimaryKey = errors.New("model has no primary key")

type keyCodec struct{ aead cipher.AEAD }
type keyPayload struct {
	Version int       `json:"v"`
	Model   string    `json:"m"`
	Parts   []keyPart `json:"p"`
}
type keyPart struct {
	Name  string `json:"n"`
	Type  string `json:"t"`
	Kind  string `json:"k"`
	Value string `json:"x"`
}

func newKeyCodec(secret []byte) (*keyCodec, error) {
	block, err := aes.NewCipher(secret)
	if err != nil {
		return nil, fmt.Errorf("initialize record key protection")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("initialize record key protection")
	}
	return &keyCodec{aead: aead}, nil
}
func modelIdentity(def *data.ModelDefinition) string {
	return def.Key() + "\x00" + def.Type().PkgPath() + "." + def.Type().Name() + "\x00" + def.Schema().Table
}
func primaryFields(def *data.ModelDefinition) []*schema.Field {
	fields := make([]*schema.Field, 0)
	for _, f := range def.Schema().PrimaryFields {
		fields = append(fields, f)
	}
	return fields
}
func (c *keyCodec) Encode(def *data.ModelDefinition, record any) (string, error) {
	if c == nil || c.aead == nil || def == nil {
		return "", fmt.Errorf("record identity unavailable")
	}
	fields := primaryFields(def)
	if len(fields) == 0 {
		return "", errNoPrimaryKey
	}
	payload := keyPayload{Version: 1, Model: modelIdentity(def), Parts: make([]keyPart, 0, len(fields))}
	for _, f := range fields {
		v, err := def.GetValue(record, f.Name)
		if err != nil {
			return "", fmt.Errorf("record identity unavailable")
		}
		part, err := encodeKeyPart(f, v)
		if err != nil {
			return "", fmt.Errorf("record identity unavailable")
		}
		payload.Parts = append(payload.Parts, part)
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("record identity unavailable")
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("record identity unavailable")
	}
	sealed := c.aead.Seal(nonce, nonce, plain, []byte(payload.Model))
	token := base64.RawURLEncoding.EncodeToString(sealed)
	if len(token) > maxRecordToken {
		return "", fmt.Errorf("record identity unavailable")
	}
	return token, nil
}
func (c *keyCodec) Decode(def *data.ModelDefinition, token string) (map[string]any, error) {
	if c == nil || c.aead == nil || def == nil || token == "" || len(token) > maxRecordToken {
		return nil, fmt.Errorf("invalid record identity")
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) < c.aead.NonceSize()+c.aead.Overhead() {
		return nil, fmt.Errorf("invalid record identity")
	}
	nonce, ciphertext := raw[:c.aead.NonceSize()], raw[c.aead.NonceSize():]
	identity := modelIdentity(def)
	plain, err := c.aead.Open(nil, nonce, ciphertext, []byte(identity))
	if err != nil {
		return nil, fmt.Errorf("invalid record identity")
	}
	var payload keyPayload
	if err := json.Unmarshal(plain, &payload); err != nil || payload.Version != 1 || payload.Model != identity {
		return nil, fmt.Errorf("invalid record identity")
	}
	fields := primaryFields(def)
	if len(fields) == 0 {
		return nil, errNoPrimaryKey
	}
	if len(payload.Parts) != len(fields) {
		return nil, fmt.Errorf("invalid record identity")
	}
	result := make(map[string]any, len(fields))
	for i, f := range fields {
		part := payload.Parts[i]
		if part.Name != f.Name || part.Type != f.FieldType.String() {
			return nil, fmt.Errorf("invalid record identity")
		}
		v, err := decodeKeyPart(f, part)
		if err != nil {
			return nil, fmt.Errorf("invalid record identity")
		}
		result[f.Name] = v
	}
	return result, nil
}
func encodeKeyPart(f *schema.Field, value any) (keyPart, error) {
	part := keyPart{Name: f.Name, Type: f.FieldType.String()}
	v := reflect.ValueOf(value)
	if !v.IsValid() {
		return part, fmt.Errorf("missing key")
	}
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return part, fmt.Errorf("null key")
		}
		v = v.Elem()
	}
	if v.CanInterface() {
		if valuer, ok := v.Interface().(driver.Valuer); ok {
			dbValue, err := valuer.Value()
			if err != nil {
				return part, err
			}
			kind, text, err := encodeDriverValue(dbValue)
			if err == nil {
				part.Kind, part.Value = "driver:"+kind, text
				return part, nil
			}
		}
		if v.CanAddr() {
			if valuer, ok := v.Addr().Interface().(driver.Valuer); ok {
				dbValue, err := valuer.Value()
				if err != nil {
					return part, err
				}
				kind, text, err := encodeDriverValue(dbValue)
				if err == nil {
					part.Kind, part.Value = "driver:"+kind, text
					return part, nil
				}
			}
		}
	}
	if v.CanInterface() {
		if marshaler, ok := v.Interface().(encoding.TextMarshaler); ok {
			b, err := marshaler.MarshalText()
			if err != nil {
				return part, err
			}
			part.Kind, part.Value = "text", string(b)
			return part, nil
		}
		if v.CanAddr() {
			if marshaler, ok := v.Addr().Interface().(encoding.TextMarshaler); ok {
				b, err := marshaler.MarshalText()
				if err != nil {
					return part, err
				}
				part.Kind, part.Value = "text", string(b)
				return part, nil
			}
		}
	}
	if v.Type() == reflect.TypeOf(time.Time{}) {
		part.Kind, part.Value = "time", v.Interface().(time.Time).Format(time.RFC3339Nano)
		return part, nil
	}
	switch v.Kind() {
	case reflect.String:
		part.Kind, part.Value = "string", v.String()
	case reflect.Bool:
		part.Kind, part.Value = "bool", strconv.FormatBool(v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		part.Kind, part.Value = "int", strconv.FormatInt(v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		part.Kind, part.Value = "uint", strconv.FormatUint(v.Uint(), 10)
	default:
		return part, fmt.Errorf("unsupported primary key type")
	}
	return part, nil
}
func encodeDriverValue(v driver.Value) (string, string, error) {
	switch x := v.(type) {
	case string:
		return "string", x, nil
	case []byte:
		return "bytes", base64.RawStdEncoding.EncodeToString(x), nil
	case int64:
		return "int", strconv.FormatInt(x, 10), nil
	case float64:
		return "float", strconv.FormatFloat(x, 'g', -1, 64), nil
	case bool:
		return "bool", strconv.FormatBool(x), nil
	case time.Time:
		return "time", x.Format(time.RFC3339Nano), nil
	case nil:
		return "", "", fmt.Errorf("null primary key")
	}
	return "", "", fmt.Errorf("unsupported valuer output")
}
func decodeKeyPart(f *schema.Field, p keyPart) (any, error) {
	base := indirect(f.FieldType)
	var value reflect.Value
	if strings.HasPrefix(p.Kind, "driver:") {
		driverValue, err := decodeDriverValue(strings.TrimPrefix(p.Kind, "driver:"), p.Value)
		if err != nil {
			return nil, err
		}
		ptr := reflect.New(base)
		if scanner, ok := ptr.Interface().(interface{ Scan(any) error }); ok {
			if err := scanner.Scan(driverValue); err != nil {
				return nil, err
			}
			value = ptr.Elem()
		} else if text, ok := ptr.Interface().(encoding.TextUnmarshaler); ok {
			if err := text.UnmarshalText([]byte(p.Value)); err != nil {
				return nil, err
			}
			value = ptr.Elem()
		} else {
			return nil, fmt.Errorf("key scanner unavailable")
		}
	} else if p.Kind == "text" {
		ptr := reflect.New(base)
		text, ok := ptr.Interface().(encoding.TextUnmarshaler)
		if !ok {
			return nil, fmt.Errorf("text key decoder unavailable")
		}
		if err := text.UnmarshalText([]byte(p.Value)); err != nil {
			return nil, err
		}
		value = ptr.Elem()
	} else if p.Kind == "time" {
		v, err := time.Parse(time.RFC3339Nano, p.Value)
		if err != nil {
			return nil, err
		}
		value = reflect.ValueOf(v)
	} else {
		value = reflect.New(base).Elem()
		var err error
		switch p.Kind {
		case "string":
			if base.Kind() != reflect.String {
				return nil, fmt.Errorf("key type mismatch")
			}
			value.SetString(p.Value)
		case "bool":
			if base.Kind() != reflect.Bool {
				return nil, fmt.Errorf("key type mismatch")
			}
			var b bool
			b, err = strconv.ParseBool(p.Value)
			if err == nil {
				value.SetBool(b)
			}
		case "int":
			if base.Kind() < reflect.Int || base.Kind() > reflect.Int64 {
				return nil, fmt.Errorf("key type mismatch")
			}
			var n int64
			n, err = strconv.ParseInt(p.Value, 10, base.Bits())
			if err == nil {
				value.SetInt(n)
			}
		case "uint":
			if base.Kind() < reflect.Uint || base.Kind() > reflect.Uint64 {
				return nil, fmt.Errorf("key type mismatch")
			}
			var n uint64
			n, err = strconv.ParseUint(p.Value, 10, base.Bits())
			if err == nil {
				value.SetUint(n)
			}
		default:
			return nil, fmt.Errorf("unknown key type")
		}
		if err != nil {
			return nil, err
		}
	}
	if f.FieldType.Kind() == reflect.Pointer {
		out := reflect.New(base)
		out.Elem().Set(value)
		return out.Interface(), nil
	}
	if value.Type() != f.FieldType {
		return nil, fmt.Errorf("key type mismatch")
	}
	return value.Interface(), nil
}
func decodeDriverValue(kind, text string) (any, error) {
	switch kind {
	case "string":
		return text, nil
	case "bytes":
		b, e := base64.RawStdEncoding.DecodeString(text)
		return b, e
	case "int":
		v, e := strconv.ParseInt(text, 10, 64)
		return v, e
	case "float":
		v, e := strconv.ParseFloat(text, 64)
		return v, e
	case "bool":
		v, e := strconv.ParseBool(text)
		return v, e
	case "time":
		v, e := time.Parse(time.RFC3339Nano, text)
		return v, e
	}
	return nil, fmt.Errorf("unsupported driver key type")
}

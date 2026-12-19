package datadashboard

import (
	"database/sql/driver"
	"fmt"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
)

type compositeKeyRecord struct {
	Tenant string `gorm:"primaryKey"`
	Code   uint64 `gorm:"primaryKey"`
	Value  string
}

func (compositeKeyRecord) TableName() string { return "composite_key_records" }

type customKey string

func (k customKey) Value() (driver.Value, error) { return string(k), nil }
func (k *customKey) Scan(value any) error {
	switch v := value.(type) {
	case string:
		*k = customKey(v)
	case []byte:
		*k = customKey(v)
	default:
		return fmt.Errorf("bad key")
	}
	return nil
}

type customKeyRecord struct {
	Key   customKey `gorm:"primaryKey"`
	Value string
}

func (customKeyRecord) TableName() string { return "custom_key_records" }

type noKeyRecord struct{ Name string }

type secretKeyRecord struct {
	Key  string `gorm:"primaryKey" admin:"sensitive"`
	Name string
}

func (secretKeyRecord) TableName() string { return "secret_key_records" }
func keyFixture(t *testing.T, model any, key string) (*keyCodec, *data.ModelDefinition, *gorm.DB) {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{key: model}); e != nil {
		t.Fatal(e)
	}
	d, _ := store.GetModel(key)
	codec, e := newKeyCodec([]byte("0123456789abcdef0123456789abcdef"))
	if e != nil {
		t.Fatal(e)
	}
	return codec, d, db
}
func TestRecordKeys(t *testing.T) {
	codec, def, _ := keyFixture(t, compositeKeyRecord{}, "tenant/model")
	input := &compositeKeyRecord{Tenant: "north/secret", Code: 0}
	token, e := codec.Encode(def, input)
	if e != nil {
		t.Fatal(e)
	}
	decoded, e := codec.Decode(def, token)
	if e != nil {
		t.Fatal(e)
	}
	if decoded["Tenant"] != "north/secret" || decoded["Code"] != uint64(0) {
		t.Fatalf("decoded tuple=%#v", decoded)
	}
	other, e := newKeyCodec([]byte("0123456789abcdef0123456789abcdef"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = other.Decode(def, token); e != nil {
		t.Fatalf("same-secret decoder: %v", e)
	}
	wrongKey, wrongDef, _ := keyFixture(t, compositeKeyRecord{}, "other")
	if _, e = wrongKey.Decode(wrongDef, token); e == nil {
		t.Fatal("wrong-model token accepted")
	}
	for _, bad := range []string{"", token + "x", token[:len(token)/2], string(make([]byte, 17*1024))} {
		if _, e := codec.Decode(def, bad); e == nil {
			t.Fatalf("malformed token accepted (%d bytes)", len(bad))
		}
	}
	customCodec, customDef, _ := keyFixture(t, customKeyRecord{}, "custom")
	customToken, e := customCodec.Encode(customDef, &customKeyRecord{Key: "valuer-key"})
	if e != nil {
		t.Fatal(e)
	}
	customDecoded, e := customCodec.Decode(customDef, customToken)
	if e != nil || customDecoded["Key"] != customKey("valuer-key") {
		t.Fatalf("custom valuer key=%#v err=%v", customDecoded, e)
	}
	noKeyCodec, noKeyDef, _ := keyFixture(t, noKeyRecord{}, "no-key")
	if _, e = noKeyCodec.Encode(noKeyDef, &noKeyRecord{Name: "browse"}); e != errNoPrimaryKey {
		t.Fatalf("keyless model diagnostic=%v", e)
	}
	secretCodec, secretDef, _ := keyFixture(t, secretKeyRecord{}, "secrets")
	secretToken, e := secretCodec.Encode(secretDef, &secretKeyRecord{Key: "a-distinctive-secret-key"})
	if e != nil {
		t.Fatal(e)
	}
	if contains(secretToken, "a-distinctive-secret-key") {
		t.Fatal("sensitive primary key is visible in token")
	}
}
func contains(s, part string) bool {
	for i := 0; i+len(part) <= len(s); i++ {
		if s[i:i+len(part)] == part {
			return true
		}
	}
	return false
}

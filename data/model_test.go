package data_test

import (
	"strings"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/gorm"
)

type Embedded struct {
	City string `gorm:"column:city"`
}

type DynamicArticle struct {
	ID               uint
	Title            string `gorm:"column:headline"`
	Alias            string `gorm:"column:headline"`
	Optional         *string
	Ignored          string   `gorm:"-"`
	IgnoredColumn    string   `gorm:"-;column:ignored_column"`
	Tags             []string `gorm:"serializer:json"`
	ReadOnly         string   `gorm:"->"`
	Embedded         `gorm:"embedded;embeddedPrefix:address_"`
	*PointerEmbedded `gorm:"embedded;embeddedPrefix:pointer_"`
	Related          []RelatedArticle `gorm:"column:related_column"`
}

type PointerEmbedded struct{ Note string }
type RelatedArticle struct{ DynamicArticleID uint }

func dynamicDefinition(t *testing.T) (*data.ModelDefinition, *gorm.DB) {
	t.Helper()
	db := newDB(t)
	module, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := module.AddModels(map[string]any{"dynamic": DynamicArticle{}}); err != nil {
		t.Fatal(err)
	}
	definition, _ := module.GetModel("dynamic")
	return definition, db
}

func TestModelInstantiation(t *testing.T) {
	definition, _ := dynamicDefinition(t)
	first, second := definition.New().(*DynamicArticle), definition.New().(*DynamicArticle)
	first.Title = "first"
	if first == second || second.Title != "" {
		t.Fatal("New did not allocate independent models")
	}
	slice, ok := definition.NewSlice().(*[]DynamicArticle)
	if !ok {
		t.Fatalf("NewSlice() has type %T", definition.NewSlice())
	}
	*slice = append(*slice, DynamicArticle{Title: "slice"})
	if (*slice)[0].Title != "slice" {
		t.Fatal("typed slice is not usable")
	}
}

func TestModelFieldValues(t *testing.T) {
	definition, _ := dynamicDefinition(t)
	article := definition.New().(*DynamicArticle)
	article.Title = "native"
	if value, err := definition.GetValue(*article, "Title"); err != nil || value != "native" {
		t.Fatalf("GetValue = %#v, %v", value, err)
	}
	if err := definition.SetValues(article, map[string]any{"Title": "updated", "Alias": "alias", "Tags": []string{"a"}, "ReadOnly": "visible"}); err != nil {
		t.Fatal(err)
	}
	if article.Title != "updated" || article.Alias != "alias" || len(article.Tags) != 1 || article.ReadOnly != "visible" {
		t.Fatalf("values = %#v", article)
	}
	if got, err := definition.GetValues(article); err != nil || got["Title"] != "updated" || got["Tags"].([]string)[0] != "a" {
		t.Fatalf("GetValues = %#v, %v", got, err)
	}
	for _, field := range []string{"headline", "title", "Ignored", "IgnoredColumn", "PointerEmbedded", "Related"} {
		if _, err := definition.GetValue(article, field); err == nil {
			t.Errorf("GetValue(%q) succeeded", field)
		}
	}
	if got, err := definition.GetValues(article); err != nil || got["Alias"] != "alias" || got["Title"] != "updated" {
		t.Fatalf("same-column Go fields = %#v, %v", got, err)
	}
	if err := definition.SetValue(article, "Tags", nil); err != nil {
		t.Fatalf("nil pointer assignment: %v", err)
	}
	if err := definition.SetValue(article, "Optional", nil); err != nil {
		t.Fatalf("nil pointer assignment: %v", err)
	}
}

func TestEmbeddedModelFields(t *testing.T) {
	definition, _ := dynamicDefinition(t)
	article := definition.New().(*DynamicArticle)
	if value, err := definition.GetValue(article, "Note"); err != nil || value != nil {
		t.Fatalf("unset embed read = %#v, %v", value, err)
	}
	if article.PointerEmbedded != nil {
		t.Fatal("read allocated unset embedded pointer")
	}
	if err := definition.SetValue(article, "City", "Paris"); err != nil {
		t.Fatal(err)
	}
	if err := definition.SetValue(article, "Note", "memo"); err != nil {
		t.Fatal(err)
	}
	if article.City != "Paris" || article.PointerEmbedded == nil || article.Note != "memo" {
		t.Fatalf("embedded values = %#v", article)
	}
	if err := definition.SetValue(article, "Title", nil); err == nil {
		t.Fatal("nil scalar assignment succeeded")
	}
	before := article.Title
	if err := definition.SetValues(article, map[string]any{"Title": "changed", "missing": "value"}); err == nil {
		t.Fatal("unknown field batch succeeded")
	}
	if article.Title != before {
		t.Fatal("unknown field batch partially changed model")
	}
	field := definition.Schema().FieldsByName["City"]
	if field == nil || field.DBName != "address_city" {
		t.Fatalf("embedded schema field = %#v", field)
	}
}

func TestInvalidFieldOperations(t *testing.T) {
	definition, _ := dynamicDefinition(t)
	article := definition.New().(*DynamicArticle)
	for _, instance := range []any{nil, (*DynamicArticle)(nil), Article{}, *article} {
		if err := definition.SetValue(instance, "Title", "x"); err == nil {
			t.Errorf("SetValue on %T succeeded", instance)
		}
	}
	if err := definition.SetValue(article, "Title", 4); err == nil || !strings.Contains(err.Error(), "Title") || !strings.Contains(err.Error(), "DynamicArticle") {
		t.Fatalf("incompatible assignment error = %v", err)
	}
	if err := definition.SetValue(article, "missing", "x"); err == nil {
		t.Fatal("unknown field succeeded")
	}
	article.Title = ""
	if err := definition.SetValues(article, map[string]any{"Title": "partial", "Note": 5}); err == nil {
		t.Fatal("invalid batch succeeded")
	}
	if article.Title != "" || article.PointerEmbedded != nil {
		t.Fatalf("invalid batch partially mutated model: %#v", article)
	}
}

package datadashboard

import (
	"context"
	"fmt"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/url"
	"testing"
)

type queryRecord struct {
	ID       int `gorm:"primaryKey"`
	Name     string
	Group    string
	Count    int
	Active   bool
	Optional *string
	Secret   string `admin:"sensitive"`
}

func (queryRecord) TableName() string { return "query_records" }
func queryFixture(t *testing.T) (*modelPolicy, *gorm.DB) {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&queryRecord{}); e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"records": queryRecord{}}); e != nil {
		t.Fatal(e)
	}
	p := buildPolicies(store.GetModels(), nil)["records"]
	rows := make([]queryRecord, 26)
	for i := range rows {
		var optional *string
		if i%3 != 0 {
			value := "set"
			optional = &value
		}
		rows[i] = queryRecord{Secret: "private-token", Optional: optional, Name: fmt.Sprintf("item-%02d", i), Group: []string{"a", "b"}[i%2], Count: i, Active: i%2 == 0}
	}
	if e = db.Create(&rows).Error; e != nil {
		t.Fatal(e)
	}
	return p, db
}
func TestRecordQueries(t *testing.T) {
	p, db := queryFixture(t)
	spec, e := parseQuery(url.Values{}, p)
	if e != nil {
		t.Fatal(e)
	}
	result, e := queryRecords(context.Background(), db, p, spec)
	if e != nil {
		t.Fatal(e)
	}
	if result.Total != 26 || len(result.Records) != 8 || result.Page != 1 || !p.StableOrdering {
		t.Fatalf("default page total=%d rows=%d page=%d", result.Total, len(result.Records), result.Page)
	}
	spec, e = parseQuery(url.Values{"page": {"99"}, "size": {"8"}}, p)
	if e != nil {
		t.Fatal(e)
	}
	result, e = queryRecords(context.Background(), db, p, spec)
	if e != nil {
		t.Fatal(e)
	}
	if result.Page != 4 || len(result.Records) != 2 {
		t.Fatalf("clamped page=%d rows=%d", result.Page, len(result.Records))
	}
	if got := result.Records[0].(*queryRecord).Secret; got != "" {
		t.Fatalf("query selected sensitive value %q", got)
	}
	if _, e := parseQuery(url.Values{"sort": {"Secret"}}, p); e == nil {
		t.Fatal("sensitive sort accepted")
	}
	for _, size := range []int{15, 25, 100} {
		spec, e := parseQuery(url.Values{"size": {fmt.Sprint(size)}}, p)
		if e != nil {
			t.Fatal(e)
		}
		page, e := queryRecords(context.Background(), db, p, spec)
		if e != nil || len(page.Records) != min(size, 26) {
			t.Fatalf("size %d returned %d err=%v", size, len(page.Records), e)
		}
	}
	if err := db.Create(&queryRecord{Name: "literal %_\\ O'Brien", Group: "quote"}).Error; err != nil {
		t.Fatal(err)
	}
	spec, e = parseQuery(url.Values{"q": {"item-0%"}, "filter": {`[{"Field":"Group","Op":"eq","Value":"a"}]`}}, p)
	if e != nil {
		t.Fatal(e)
	}
	result, e = queryRecords(context.Background(), db, p, spec)
	if e != nil {
		t.Fatal(e)
	}
	if result.Total != 0 {
		t.Fatalf("literal wildcard search matched %d", result.Total)
	}
	spec, e = parseQuery(url.Values{"q": {"%_\\ O'Brien"}}, p)
	if e != nil {
		t.Fatal(e)
	}
	result, e = queryRecords(context.Background(), db, p, spec)
	if e != nil || result.Total != 1 {
		t.Fatalf("special literal search total=%d err=%v", result.Total, e)
	}
	spec, e = parseQuery(url.Values{"filter": {`[{"Field":"Count","Op":"gte","Value":"20"}]`}}, p)
	if e != nil {
		t.Fatal(e)
	}
	result, e = queryRecords(context.Background(), db, p, spec)
	if e != nil || result.Total != 6 {
		t.Fatalf("typed filter total=%d err=%v", result.Total, e)
	}
	spec, e = parseQuery(url.Values{"filter": {`[{"field":"Optional","op":"isnull"}]`}}, p)
	if e != nil {
		t.Fatal(e)
	}
	result, e = queryRecords(context.Background(), db, p, spec)
	if e != nil || result.Total != 10 {
		t.Fatalf("null filter total=%d err=%v", result.Total, e)
	}
	spec, e = parseQuery(url.Values{"filter": {`[{"field":"Active","op":"eq","value":"true"}]`}}, p)
	if e != nil {
		t.Fatal(e)
	}
	result, e = queryRecords(context.Background(), db, p, spec)
	if e != nil || result.Total != 13 {
		t.Fatalf("boolean filter total=%d err=%v", result.Total, e)
	}
}
func TestQueryUsesDatabaseLimits(t *testing.T) {
	p, db := queryFixture(t)
	var bounded bool
	if err := db.Callback().Query().Before("gorm:query").Register("dashboard_test:limit", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Clauses["LIMIT"]; ok {
			bounded = true
		}
	}); err != nil {
		t.Fatal(err)
	}
	spec, err := parseQuery(url.Values{}, p)
	if err != nil {
		t.Fatal(err)
	}
	result, err := queryRecords(context.Background(), db, p, spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 8 || !bounded {
		t.Fatalf("records=%d bounded query=%v", len(result.Records), bounded)
	}
}
func TestQueryInputRejection(t *testing.T) {
	p, _ := queryFixture(t)
	for _, values := range []url.Values{{"size": {"101"}}, {"size": {"0"}}, {"page": {"-1"}}, {"page": {"999999999999999999999999"}}, {"page": {"1", "2"}}, {"sort": {"Nope"}}, {"sort": {"Name; DROP TABLE query_records"}}, {"sort": {"Secret"}}, {"filter": {`[{"Field":"Secret","Op":"eq","Value":"x"}]`}}, {"filter": {`[] {}`}}, {"unexpected": {"value"}}} {
		if _, e := parseQuery(values, p); e == nil {
			t.Fatalf("invalid query accepted: %v", values)
		}
	}
}

type compositeQuery struct {
	Tenant string `gorm:"primaryKey"`
	Code   int    `gorm:"primaryKey"`
	Value  string
}

func (compositeQuery) TableName() string { return "composite_queries" }
func TestFindRecordUsesCompleteCompositeKey(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&compositeQuery{}); e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"composite": compositeQuery{}}); e != nil {
		t.Fatal(e)
	}
	p := buildPolicies(store.GetModels(), nil)["composite"]
	if e = db.Create(&[]compositeQuery{{Tenant: "a", Code: 1, Value: "one"}, {Tenant: "a", Code: 2, Value: "two"}}).Error; e != nil {
		t.Fatal(e)
	}
	record, e := findRecord(context.Background(), db, p, map[string]any{"Tenant": "a", "Code": 2})
	if e != nil {
		t.Fatal(e)
	}
	value, e := p.Definition.GetValue(record, "Value")
	if e != nil || value != "two" {
		t.Fatalf("composite lookup value=%v err=%v", value, e)
	}
	if _, e = findRecord(context.Background(), db, p, map[string]any{"Tenant": "a"}); e == nil {
		t.Fatal("incomplete composite key accepted")
	}
}

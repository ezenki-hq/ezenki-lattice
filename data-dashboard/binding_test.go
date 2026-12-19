package datadashboard

import (
	"context"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/url"
	"reflect"
	"testing"
)

type bindFixture struct {
	ID     int `gorm:"primaryKey"`
	Name   string
	Count  int
	Active bool
	Nick   *string
	Secret string `admin:"sensitive"`
	Locked string `gorm:"->"`
}

func bindingPolicy(t *testing.T) *modelPolicy {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	store, e := data.New(db)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.AddModels(map[string]any{"bind": bindFixture{}}); e != nil {
		t.Fatal(e)
	}
	return buildPolicies(store.GetModels(), nil)["bind"]
}
func TestFieldBinding(t *testing.T) {
	p := bindingPolicy(t)
	values := url.Values{"field.Name": {"Hello"}, "state.Name": {"value"}, "field.Count": {"0"}, "state.Count": {"value"}, "field.Active": {}, "state.Active": {"value"}, "state.Nick": {"null"}, "field.Secret": {""}, "state.Secret": {"value"}}
	input, e := bindRecord(context.Background(), p, values, "create", nil)
	if e != nil {
		t.Fatal(e)
	}
	if input.Values["Name"] != "Hello" || input.Values["Count"] != int(0) || input.Values["Active"] != false || !reflect.ValueOf(input.Values["Nick"]).IsNil() {
		t.Fatalf("bound values=%#v", input.Values)
	}
	if _, ok := input.Values["Secret"]; ok {
		t.Fatal("empty create secret unexpectedly bound")
	}
	if _, ok := input.SafeValues["Secret"]; ok {
		t.Fatal("sensitive value copied to safe redisplay")
	}
	for _, bad := range []url.Values{{"field.Name": {"one", "two"}, "state.Name": {"value"}}, {"field.Unknown": {"x"}}, {"field.Count": {"bad"}, "state.Count": {"value"}}} {
		if _, err := bindRecord(context.Background(), p, bad, "create", nil); err == nil {
			t.Fatalf("invalid binding accepted: %v", bad)
		}
	}
	for _, tc := range []struct {
		values url.Values
		want   bool
	}{{url.Values{"field.Secret": {""}, "state.Secret": {"value"}}, false}, {url.Values{"field.Secret": {""}, "state.Secret": {"value"}, "replace.Secret": {"1"}}, true}, {url.Values{"field.Secret": {"replace"}, "state.Secret": {"value"}}, true}} {
		got, err := bindRecord(context.Background(), p, tc.values, "edit", nil)
		if err != nil {
			t.Fatal(err)
		}
		_, present := got.Values["Secret"]
		if present != tc.want {
			t.Errorf("sensitive replacement present=%v want %v", present, tc.want)
		}
		if _, ok := got.SafeValues["Secret"]; ok {
			t.Fatal("sensitive input stored for redisplay")
		}
	}
	attack := url.Values{"field.Locked": {"attack"}, "state.Locked": {"value"}}
	if _, err := bindRecord(context.Background(), p, attack, "create", nil); err == nil {
		t.Fatal("read-only input accepted")
	}
}
func TestExplicitDefaultStates(t *testing.T) {
	p := bindingPolicy(t)
	for _, test := range []struct {
		mode, state string
		valid       bool
	}{{"create", "default", true}, {"edit", "keep", true}, {"edit", "default", false}, {"create", "keep", false}} {
		values := url.Values{"state.Name": {test.state}}
		_, e := bindRecord(context.Background(), p, values, test.mode, nil)
		if (e == nil) != test.valid {
			t.Errorf("%s state %s err=%v", test.mode, test.state, e)
		}
	}
}

package main

import "testing"

func TestRoleStrategyAndListening(t *testing.T) {
	for _, tc := range []struct {
		role     string
		listen   bool
		strategy string
	}{{"single", true, "standard"}, {"initialize", false, "initialize"}, {"publisher", false, "run"}, {"executor", true, "run"}} {
		got, err := settingsForRole(tc.role)
		if err != nil {
			t.Fatal(err)
		}
		if got.listen != tc.listen || got.strategy != tc.strategy || got.ownerKey != "orders" {
			t.Errorf("%s => %#v", tc.role, got)
		}
	}
}
func TestInvalidRoleAndDatabase(t *testing.T) {
	if _, err := settingsForRole("unknown"); err == nil {
		t.Fatal("invalid role accepted")
	}
	if _, err := openDatabase("unsupported", ""); err == nil {
		t.Fatal("invalid database accepted")
	}
}

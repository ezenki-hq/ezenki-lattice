package main

import "testing"

func TestSelectStrategy(t *testing.T) {
	for _, mode := range []string{"standard", "initialize-only", "run-only"} {
		strategy, err := selectStrategy(mode)
		if err != nil || strategy == nil {
			t.Fatalf("selectStrategy(%q) = %v, %v", mode, strategy, err)
		}
	}
	if _, err := selectStrategy("invalid"); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

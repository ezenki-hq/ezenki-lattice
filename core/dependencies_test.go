package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestResolveDependenciesLayers(t *testing.T) {
	tests := []struct {
		name string
		in   map[string][]string
		want [][]string
	}{
		{"empty", nil, nil},
		{"chain", map[string][]string{"a": nil, "b": {"a"}, "c": {"b"}}, [][]string{{"a"}, {"b"}, {"c"}}},
		{"diamond", map[string][]string{"a": nil, "b": {"a"}, "c": {"a"}, "d": {"b", "c"}}, [][]string{{"a"}, {"b", "c"}, {"d"}}},
		{"duplicates and disconnected", map[string][]string{"a": nil, "b": {"a", "a"}, "z": nil}, [][]string{{"a", "z"}, {"b"}}},
		{"empty key", map[string][]string{"": nil, "b": {""}}, [][]string{{""}, {"b"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveDependencies(tt.in)
			if err != nil || (tt.want == nil && len(got) != 0) || (tt.want != nil && !reflect.DeepEqual(got, tt.want)) {
				t.Fatalf("ResolveDependencies() = %v, %v; want %v, nil", got, err, tt.want)
			}
		})
	}
}

func TestResolveDependenciesErrors(t *testing.T) {
	for _, tt := range []struct {
		name string
		in   map[string][]string
		want []string
	}{
		{"missing", map[string][]string{"a": {"missing"}}, []string{"a", "missing"}},
		{"self", map[string][]string{"a": {"a"}}, []string{"a", "self"}},
		{"cycle with descendant", map[string][]string{"a": {"b"}, "b": {"a"}, "c": {"b"}}, []string{"a", "b", "cycle"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ResolveDependencies(tt.in)
			if err == nil {
				t.Fatal("ResolveDependencies() returned nil error")
			}
			for _, word := range tt.want {
				if !strings.Contains(strings.ToLower(err.Error()), word) {
					t.Fatalf("error %q does not contain %q", err, word)
				}
			}
		})
	}
}

func TestResolveDependenciesPreservesInputAndIsDeterministic(t *testing.T) {
	input := map[string][]string{"d": {"b", "c", "b"}, "c": {"a"}, "b": {"a"}, "a": nil}
	before := map[string][]string{"d": {"b", "c", "b"}, "c": {"a"}, "b": {"a"}, "a": nil}
	first, err := ResolveDependencies(input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ResolveDependencies(input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("results differ: %v and %v", first, second)
	}
	if !reflect.DeepEqual(input, before) {
		t.Fatalf("input mutated: %v", input)
	}
}

package datadashboard

import (
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

var rendererName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func qualifyRenderers(providers map[string]map[string]FieldRenderer) (map[string]FieldRenderer, error) {
	keys := make([]string, 0, len(providers))
	for key := range providers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := map[string]FieldRenderer{}
	for _, key := range keys {
		if strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("invalid renderer provider key")
		}
		names := make([]string, 0, len(providers[key]))
		for name := range providers[key] {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			renderer := providers[key][name]
			if !rendererName.MatchString(name) || nilRenderer(renderer) {
				return nil, fmt.Errorf("invalid field renderer registration")
			}
			qualified := key + "." + name
			if _, exists := result[qualified]; exists {
				return nil, fmt.Errorf("duplicate field renderer")
			}
			result[qualified] = renderer
		}
	}
	return result, nil
}
func nilRenderer(r FieldRenderer) bool {
	if r == nil {
		return true
	}
	v := reflect.ValueOf(r)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Func, reflect.Slice:
		return v.IsNil()
	}
	return false
}
func resolveRenderer(name string, renderers map[string]FieldRenderer) (FieldRenderer, error) {
	if renderer, ok := renderers[name]; ok && !nilRenderer(renderer) {
		return renderer, nil
	}
	if strings.Contains(name, ".") {
		return nil, fmt.Errorf("unknown field renderer")
	}
	var found FieldRenderer
	for key, value := range renderers {
		if strings.HasSuffix(key, "."+name) {
			if found != nil {
				return nil, fmt.Errorf("ambiguous field renderer")
			}
			found = value
		}
	}
	if found == nil {
		return nil, fmt.Errorf("unknown field renderer")
	}
	return found, nil
}

package core

import (
	"fmt"
	"sort"
	"strings"
)

// ResolveDependencies returns deterministic topological layers for registered
// module keys. Each dependency must name another key in dependencies.
func ResolveDependencies(dependencies map[string][]string) ([][]string, error) {
	keys := make([]string, 0, len(dependencies))
	for key := range dependencies {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	indegree := make(map[string]int, len(dependencies))
	reverse := make(map[string][]string, len(dependencies))
	for _, key := range keys {
		indegree[key] = 0
		seen := make(map[string]struct{}, len(dependencies[key]))
		for _, dependency := range dependencies[key] {
			if _, ok := dependencies[dependency]; !ok {
				return nil, fmt.Errorf("module %q depends on missing module %q", key, dependency)
			}
			if dependency == key {
				return nil, fmt.Errorf("module %q has a self dependency", key)
			}
			if _, ok := seen[dependency]; ok {
				continue
			}
			seen[dependency] = struct{}{}
			indegree[key]++
			reverse[dependency] = append(reverse[dependency], key)
		}
	}
	for key := range reverse {
		sort.Strings(reverse[key])
	}

	ready := make([]string, 0)
	for _, key := range keys {
		if indegree[key] == 0 {
			ready = append(ready, key)
		}
	}
	layers := make([][]string, 0)
	processed := 0
	for len(ready) > 0 {
		layer := append([]string(nil), ready...)
		layers = append(layers, layer)
		processed += len(layer)
		next := make([]string, 0)
		for _, dependency := range layer {
			for _, dependent := range reverse[dependency] {
				indegree[dependent]--
				if indegree[dependent] == 0 {
					next = append(next, dependent)
				}
			}
		}
		sort.Strings(next)
		ready = next
	}
	if processed != len(dependencies) {
		cycle := dependencyCycle(indegree, reverse)
		return nil, fmt.Errorf("module dependency cycle: %s", strings.Join(cycle, " -> "))
	}
	return layers, nil
}

func dependencyCycle(indegree map[string]int, reverse map[string][]string) []string {
	residual := make([]string, 0)
	for key, degree := range indegree {
		if degree > 0 {
			residual = append(residual, key)
		}
	}
	sort.Strings(residual)
	state := make(map[string]uint8, len(residual))
	stack := make([]string, 0, len(residual))
	position := make(map[string]int, len(residual))
	var found []string
	var visit func(string) bool
	visit = func(key string) bool {
		state[key] = 1
		position[key] = len(stack)
		stack = append(stack, key)
		// Reverse edges point from prerequisite to dependent. Traversing them
		// still finds cycles; reverse the displayed loop to show dependency order.
		for _, dependent := range reverse[key] {
			if indegree[dependent] == 0 {
				continue
			}
			if state[dependent] == 0 {
				if visit(dependent) {
					return true
				}
			} else if state[dependent] == 1 {
				loop := append([]string(nil), stack[position[dependent]:]...)
				loop = append(loop, dependent)
				found = loop
				return true
			}
		}
		stack = stack[:len(stack)-1]
		delete(position, key)
		state[key] = 2
		return false
	}
	for _, key := range residual {
		if state[key] == 0 && visit(key) {
			break
		}
	}
	if len(found) == 0 {
		return residual
	}
	return found
}

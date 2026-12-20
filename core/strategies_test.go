package core

import (
	"context"
	"reflect"
	"testing"
)

type lifecycleFixture struct{ trace chan string }

func (m *lifecycleFixture) Setup(_ context.Context, _ *ModuleManager, key string) ([]string, error) {
	m.trace <- "setup:" + key
	return nil, nil
}
func (m *lifecycleFixture) Initialize(_ context.Context, _ *ModuleManager, key string) error {
	m.trace <- "initialize:" + key
	return nil
}
func (m *lifecycleFixture) Run(ctx context.Context, _ *ModuleManager, key string) error {
	m.trace <- "run:" + key
	<-ctx.Done()
	return nil
}

func TestLifecycleStrategiesModes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		strategy RunStrategy
		want     []string
		waits    bool
	}{
		{"initialize only", InitializeOnlyStrategy, []string{"setup:m", "initialize:m"}, false},
		{"run only", RunOnlyStrategy, []string{"setup:m", "run:m"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := make(chan string, 4)
			ctx, cancel := context.WithCancel(t.Context())
			module := &lifecycleFixture{trace: trace}
			done := make(chan error, 1)
			go func() { done <- RunLattice(ctx, map[string]Module{"m": module}, tc.strategy) }()
			got := []string{<-trace}
			if tc.waits {
				got = append(got, <-trace)
				cancel()
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if !tc.waits {
				got = append(got, <-trace)
			}
			cancel()
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("trace=%v want %v", got, tc.want)
			}
		})
	}
}

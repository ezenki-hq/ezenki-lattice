package core

import (
	"context"
	"maps"
	"sync"
	"testing"
)

type moduleFunc func(context.Context, *ModuleManager) error

func (run moduleFunc) Run(ctx context.Context, manager *ModuleManager, _ string) error {
	return run(ctx, manager)
}

type namedModule struct{ name string }

func (*namedModule) Run(_ context.Context, _ *ModuleManager, _ string) error { return nil }
func (m *namedModule) Name() string                                          { return m.name }

type named interface{ Name() string }

func TestModuleManagerLookup(t *testing.T) {
	module := &namedModule{name: "original"}
	manager := &ModuleManager{modules: map[string]Module{"original": module}}

	if got, ok := manager.GetModule("original"); !ok || got != module {
		t.Errorf("GetModule(original) = (%v, %t), want (%p, true)", got, ok, module)
	}
	if got, ok := manager.GetModule("missing"); ok || got != nil {
		t.Errorf("GetModule(missing) = (%v, %t), want (nil, false)", got, ok)
	}
}

func TestModuleManagerGetModules(t *testing.T) {
	module := &namedModule{name: "original"}
	manager := &ModuleManager{modules: map[string]Module{"original": module}}

	got := manager.GetModules()
	if len(got) != 1 || got["original"] != module {
		t.Fatalf("GetModules() = %v, want the original registration", got)
	}
	got["original"] = &namedModule{name: "replacement"}
	got["added"] = module
	if !maps.Equal(manager.GetModules(), map[string]Module{"original": module}) {
		t.Error("changing the returned map changed the registry")
	}
}

func TestModuleManagerFindModules(t *testing.T) {
	first := &namedModule{name: "first"}
	second := &namedModule{name: "second"}
	plain := moduleFunc(func(context.Context, *ModuleManager) error { return nil })

	single := &ModuleManager{modules: map[string]Module{"one": first, "plain": plain}}
	if got := single.FindModules[named](); !maps.Equal(got, map[string]named{"one": first}) {
		t.Errorf("FindModules[named]() = %v, want one match under its registration key", got)
	}

	manager := &ModuleManager{modules: map[string]Module{"one": first, "two": second, "plain": plain}}
	want := map[string]named{"one": first, "two": second}
	got := manager.FindModules[named]()
	if !maps.Equal(got, want) {
		t.Errorf("FindModules[named]() = %v, want %v", got, want)
	}
	delete(got, "one")
	if !maps.Equal(manager.FindModules[named](), want) {
		t.Error("changing discovery results changed the registry")
	}

	if got := manager.FindModules[*namedModule](); !maps.Equal(got, map[string]*namedModule{"one": first, "two": second}) {
		t.Errorf("FindModules[*namedModule]() = %v, want the original concrete instances", got)
	}
	if got := manager.FindModules[interface{ Missing() }](); got == nil || len(got) != 0 {
		t.Errorf("FindModules for an unmatched interface = %#v, want an allocated empty map", got)
	}
}

func TestModuleManagerConcurrentReads(t *testing.T) {
	module := &namedModule{name: "original"}
	manager := &ModuleManager{modules: map[string]Module{"original": module}}
	start := make(chan struct{})
	var readers sync.WaitGroup
	for range 16 {
		readers.Go(func() {
			<-start
			for range 50 {
				got, ok := manager.GetModule("original")
				if !ok || got != module || manager.GetModules()["original"] != module || manager.FindModules[named]()["original"] != module {
					t.Error("concurrent registry read did not return the original module")
					return
				}
			}
		})
	}
	close(start)
	readers.Wait()
}

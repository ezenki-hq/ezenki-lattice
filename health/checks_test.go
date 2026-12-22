package health

import (
	"context"
	"errors"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"sync"
	"testing"
	"time"
)

func TestCheckPreservesProviderErrorAndDuration(t *testing.T) {
	want := errors.New("unavailable")
	p := &probe{err: want}
	checks, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"probe": p, "health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	result, err := checks.Check(context.Background(), "probe")
	if err != nil || !errors.Is(result.Error, want) || result.Duration < 0 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
func TestCheckUnknownModule(t *testing.T) {
	checks, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if _, err := checks.Check(context.Background(), "missing"); !errors.Is(err, ErrUnknownModule) {
		t.Fatalf("error=%v", err)
	}
}
func TestCheckAllStartsEveryProviderConcurrently(t *testing.T) {
	const count = 4
	entered := make(chan struct{}, count)
	release := make(chan struct{})
	modules := map[string]core.Module{}
	for i := 0; i < count; i++ {
		modules[string(rune('a'+i))] = blockingProbe{entered, release}
	}
	checks, _ := New(Config{Timeout: time.Second})
	modules["health"] = checks
	if err := core.RunLattice(context.Background(), modules, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	done := make(chan map[string]HealthCheckResult, 1)
	go func() { done <- checks.CheckAll(context.Background()) }()
	for i := 0; i < count; i++ {
		select {
		case <-entered:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("checks did not start concurrently")
		}
	}
	close(release)
	if got := <-done; len(got) != count {
		t.Fatalf("results=%d", len(got))
	}
}

type blockingProbe struct {
	entered chan<- struct{}
	release <-chan struct{}
}

func (p blockingProbe) HealthCheck(context.Context) error {
	p.entered <- struct{}{}
	<-p.release
	return nil
}
func TestPerCheckTimeoutAndCallerCancellation(t *testing.T) {
	p := blockingProbe{make(chan struct{}, 1), make(chan struct{})}
	checks, _ := New(Config{Timeout: 20 * time.Millisecond})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"probe": p, "health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	result, err := checks.Check(context.Background(), "probe")
	if err != nil || !errors.Is(result.Error, context.DeadlineExceeded) {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err = checks.Check(ctx, "probe")
	if err != nil || !errors.Is(result.Error, context.Canceled) {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
func TestConcurrentRequests(t *testing.T) {
	p := &probe{}
	checks, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"probe": p, "health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Go(func() {
			if len(checks.CheckAll(context.Background())) != 1 {
				t.Error("missing result")
			}
		})
	}
	wg.Wait()
}

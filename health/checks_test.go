package health

import (
	"context"
	"errors"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"sync"
	"sync/atomic"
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
	probe := &probe{}
	checks, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"probe": probe, "health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if _, err := checks.Check(context.Background(), "missing"); !errors.Is(err, ErrUnknownModule) {
		t.Fatalf("error=%v", err)
	}
	if probe.calls.Load() != 0 {
		t.Fatalf("unknown module invoked provider %d times", probe.calls.Load())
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
			if names := checks.List(); len(names) != 1 || names[0] != "probe" {
				t.Errorf("invalid module list %v", names)
			}
			if _, err := checks.Check(context.Background(), "probe"); err != nil {
				t.Errorf("individual check lookup: %v", err)
			}
		})
	}
	wg.Wait()
}

type contextKey struct{}

type contextProbe func(context.Context) error

func (p contextProbe) HealthCheck(ctx context.Context) error { return p(ctx) }

func TestNoConfiguredTimeoutPropagatesContext(t *testing.T) {
	typeKey := contextKey{}
	wantValue := "request value"
	deadline := time.Now().Add(5 * time.Second)
	seen := make(chan error, 1)
	probe := contextProbe(func(ctx context.Context) error {
		gotDeadline, ok := ctx.Deadline()
		if !ok || !gotDeadline.Equal(deadline) {
			seen <- errors.New("caller deadline was not propagated")
			return nil
		}
		if got := ctx.Value(typeKey); got != wantValue {
			seen <- errors.New("caller context value was not propagated")
			return nil
		}
		seen <- nil
		return nil
	})
	checks, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"probe": probe, "health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithDeadline(context.WithValue(context.Background(), typeKey, wantValue), deadline)
	defer cancel()
	result, err := checks.Check(ctx, "probe")
	if err != nil || result.Error != nil {
		t.Fatalf("result=%+v lookup error=%v", result, err)
	}
	if err := <-seen; err != nil {
		t.Fatal(err)
	}
}

func TestCallerDeadlineWins(t *testing.T) {
	entered := make(chan struct{})
	probe := contextProbe(func(ctx context.Context) error {
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	})
	checks, _ := New(Config{Timeout: time.Second})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"probe": probe, "health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	result, err := checks.Check(ctx, "probe")
	<-entered
	if err != nil || !errors.Is(result.Error, context.DeadlineExceeded) {
		t.Fatalf("caller deadline result=%+v lookup error=%v", result, err)
	}
}

func TestAlreadyCanceledSkipsProviders(t *testing.T) {
	var calls atomic.Int32
	checks, _ := New(Config{})
	probe := contextProbe(func(context.Context) error { calls.Add(1); return nil })
	if err := core.RunLattice(context.Background(), map[string]core.Module{"probe": probe, "health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := checks.Check(ctx, "probe")
	if err != nil || !errors.Is(result.Error, context.Canceled) || calls.Load() != 0 {
		t.Fatalf("result=%+v lookup error=%v calls=%d", result, err, calls.Load())
	}
}

func TestCancellationCompletesAllResults(t *testing.T) {
	const count = 3
	entered := make(chan struct{}, count)
	checks, _ := New(Config{})
	modules := map[string]core.Module{"health": checks}
	for _, name := range []string{"a", "b", "c"} {
		modules[name] = contextProbe(func(ctx context.Context) error {
			entered <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		})
	}
	if err := core.RunLattice(context.Background(), modules, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan map[string]HealthCheckResult, 1)
	go func() { done <- checks.CheckAll(ctx) }()
	for range count {
		select {
		case <-entered:
		case <-time.After(time.Second):
			cancel()
			t.Fatal("not all checks entered before cancellation")
		}
	}
	cancel()
	results := <-done
	if len(results) != count {
		t.Fatalf("got %d results, want %d", len(results), count)
	}
	for name, result := range results {
		if !errors.Is(result.Error, context.Canceled) {
			t.Errorf("%s result error=%v", name, result.Error)
		}
	}
}

func TestIgnoringContextDoesNotBlockCallerOrMutateResults(t *testing.T) {
	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	probe := contextProbe(func(context.Context) error {
		close(entered)
		<-release
		close(finished)
		return nil
	})
	checks, _ := New(Config{Timeout: 20 * time.Millisecond})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"probe": probe, "health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	done := make(chan map[string]HealthCheckResult, 1)
	go func() { done <- checks.CheckAll(context.Background()) }()
	<-entered
	var results map[string]HealthCheckResult
	select {
	case results = <-done:
	case <-time.After(time.Second):
		close(release)
		<-finished
		t.Fatal("caller waited for provider after its timeout")
	}
	result := results["probe"]
	if !errors.Is(result.Error, context.DeadlineExceeded) {
		t.Fatalf("result=%+v", result)
	}
	close(release)
	<-finished
	if len(results) != 1 || !errors.Is(results["probe"].Error, context.DeadlineExceeded) || results["probe"].Duration != result.Duration {
		t.Fatalf("late provider return changed result map: before=%+v after=%+v", result, results["probe"])
	}
}

func TestNilAfterCancellationIsUnhealthy(t *testing.T) {
	entered := make(chan struct{})
	probe := contextProbe(func(ctx context.Context) error {
		close(entered)
		<-ctx.Done()
		return nil
	})
	checks, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"probe": probe, "health": checks}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan HealthCheckResult, 1)
	go func() {
		result, _ := checks.Check(ctx, "probe")
		done <- result
	}()
	<-entered
	cancel()
	if result := <-done; !errors.Is(result.Error, context.Canceled) {
		t.Fatalf("nil after cancellation result=%+v", result)
	}
}

func TestTimeoutIsAppliedIndependentlyToEachCheck(t *testing.T) {
	checks, _ := New(Config{Timeout: 20 * time.Millisecond})
	slow := contextProbe(func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	fast := contextProbe(func(context.Context) error { return nil })
	if err := core.RunLattice(context.Background(), map[string]core.Module{"health": checks, "slow": slow, "fast": fast}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	results := checks.CheckAll(context.Background())
	if !errors.Is(results["slow"].Error, context.DeadlineExceeded) || results["fast"].Error != nil {
		t.Fatalf("independent timeout results=%v", results)
	}
}

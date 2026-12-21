package task

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type observedContext struct {
	context.Context
	once       sync.Once
	doneCalled chan struct{}
}

func (c *observedContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.doneCalled) })
	return c.Context.Done()
}

type cleanupProvider struct {
	setupProvider
	entered, cancelled, release chan struct{}
}

func (p *cleanupProvider) ProcessTask(ctx context.Context, _ Task) error {
	close(p.entered)
	<-ctx.Done()
	close(p.cancelled)
	<-p.release
	return ctx.Err()
}

func TestInitializeOnly(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/migrate.sqlite?_busy_timeout=5000&_foreign_keys=on&_journal_mode=WAL"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	module, _ := New(Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"store": store, "task": module}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Raw("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='river_job'").Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("river_job table count=%d", count)
	}
}
func TestRunPublishOnly(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/publish.sqlite?_busy_timeout=5000&_foreign_keys=on&_journal_mode=WAL"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	initModule, _ := New(Config{})
	if err := core.RunLattice(t.Context(), map[string]core.Module{"store": store, "task": initModule}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	provider := &setupProvider{}
	mod, _ := New(Config{Listen: false})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"store": store, "task": mod, "owner": provider})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for provider.getPublisher() == nil {
		if time.Now().After(deadline) {
			t.Fatal("publisher not assigned")
		}
		runtime.Gosched()
	}
	id, err := provider.getPublisher().Publish(context.Background(), "send", map[string]int{"n": 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var owner, typ string
	if err := db.Raw("SELECT args->>'module', args->>'type' FROM river_job WHERE id = ?", id).Row().Scan(&owner, &typ); err != nil {
		t.Fatal(err)
	}
	if owner != "owner" || typ != "send" {
		t.Fatalf("stored owner=%q type=%q", owner, typ)
	}
	if provider.received.Load() != 0 {
		t.Fatal("publish-only service executed a task")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestRunStartupPublicationWaitsForReadiness(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/ready.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &setupProvider{}
	iface, _ := New(Config{Listen: false})
	if _, err := runSetup(t, map[string]core.Module{"store": store, "task": iface, "owner": provider}); err != nil {
		t.Fatal(err)
	}
	m := iface.(*module)
	inserted := make(chan string, 2)
	m.insert = func(_ context.Context, owner, typ string, _ json.RawMessage, _ TaskOptions) (int64, error) {
		inserted <- owner + ":" + typ
		return 42, nil
	}
	pub := provider.getPublisher()
	select {
	case <-pub.ready:
		t.Fatal("publisher ready before runtime")
	default:
	}
	published := make(chan error, 1)
	confirmedCtx := &observedContext{Context: context.Background(), doneCalled: make(chan struct{})}
	asyncCtx := &observedContext{Context: context.Background(), doneCalled: make(chan struct{})}
	go func() {
		id, err := pub.Publish(confirmedCtx, "send", nil, nil)
		if err == nil && id != 42 {
			err = errors.New("unexpected task ID")
		}
		published <- err
	}()
	asyncPublished := make(chan error, 1)
	go func() { asyncPublished <- pub.PublishAsync(asyncCtx, "async", nil, nil) }()
	<-confirmedCtx.doneCalled
	<-asyncCtx.doneCalled
	ctx, cancel := context.WithCancel(t.Context())
	runDone := make(chan error, 1)
	go func() { runDone <- m.Run(ctx, nil, "task") }()
	if err := <-published; err != nil {
		t.Fatal(err)
	}
	if err := <-asyncPublished; err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{<-inserted: true, <-inserted: true}
	if !got["owner:send"] || !got["owner:async"] {
		t.Fatalf("inserted=%v", got)
	}
	cancel()
	if err := <-runDone; err != nil {
		t.Fatal(err)
	}
	if _, err := pub.Publish(context.Background(), "after-stop", nil, nil); !errors.Is(err, ErrStopped) {
		t.Fatalf("Publish after stop=%v", err)
	}
	if err := pub.PublishAsync(context.Background(), "after-stop", nil, nil); !errors.Is(err, ErrStopped) {
		t.Fatalf("PublishAsync after stop=%v", err)
	}
	if err := m.Run(context.Background(), nil, "task"); err == nil {
		t.Fatal("repeated Run was accepted")
	}
}

func TestRunStartupFailureReleasesPublisher(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/start-fail.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &setupProvider{}
	iface, _ := New(Config{Listen: true})
	if _, err := runSetup(t, map[string]core.Module{"store": store, "task": iface, "owner": provider}); err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	m := iface.(*module)
	published := make(chan error, 1)
	go func() {
		_, err := provider.getPublisher().Publish(context.Background(), "send", nil, nil)
		published <- err
	}()
	runErr := m.Run(context.Background(), nil, "task")
	if runErr == nil {
		t.Fatal("River startup unexpectedly succeeded with a closed pool")
	}
	if err := <-published; err == nil || errors.Is(err, ErrStopped) {
		t.Fatalf("publisher did not receive startup failure: %v", err)
	}
}

func TestPreCancelledRunStartsNoRuntime(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/pre-cancel.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &setupProvider{}
	iface, _ := New(Config{Listen: true})
	if _, err := runSetup(t, map[string]core.Module{"store": store, "task": iface, "owner": provider}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := iface.(*module).Run(ctx, nil, "task"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.getPublisher().ready:
		t.Fatal("pre-cancelled Run marked publisher ready")
	default:
	}
	if _, err := provider.getPublisher().Publish(context.Background(), "x", nil, nil); !errors.Is(err, ErrStopped) {
		t.Fatalf("publisher waiter error=%v", err)
	}
	if err := iface.(*module).Run(context.Background(), nil, "task"); err == nil {
		t.Fatal("second Run after pre-cancel was accepted")
	}
}

func TestShutdownDrainsAcceptedPublishing(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/drain.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &setupProvider{}
	iface, _ := New(Config{Listen: false, ShutdownTimeout: time.Second})
	if _, err := runSetup(t, map[string]core.Module{"store": store, "task": iface, "owner": provider}); err != nil {
		t.Fatal(err)
	}
	m := iface.(*module)
	entered, release, persisted := make(chan struct{}), make(chan struct{}), make(chan struct{})
	m.insert = func(ctx context.Context, _, _ string, _ json.RawMessage, _ TaskOptions) (int64, error) {
		close(entered)
		select {
		case <-release:
			close(persisted)
			return 42, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	runDone := make(chan error, 1)
	go func() { runDone <- m.Run(ctx, nil, "task") }()
	pub := provider.getPublisher()
	for {
		select {
		case <-pub.ready:
			goto ready
		default:
			runtime.Gosched()
		}
	}
ready:
	if err := pub.PublishAsync(context.Background(), "send", nil, nil); err != nil {
		t.Fatal(err)
	}
	<-entered
	cancel()
	<-pub.stopping
	close(release)
	select {
	case <-persisted:
	case <-time.After(time.Second):
		t.Fatal("accepted request was not persisted during grace")
	}
	if err := <-runDone; err != nil {
		t.Fatal(err)
	}
}

func TestShutdownCancelsPublishingAtGraceDeadline(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/deadline.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &setupProvider{}
	iface, _ := New(Config{Listen: false, ShutdownTimeout: 50 * time.Millisecond})
	if _, err := runSetup(t, map[string]core.Module{"store": store, "task": iface, "owner": provider}); err != nil {
		t.Fatal(err)
	}
	m := iface.(*module)
	entered, cancelled := make(chan struct{}), make(chan struct{})
	m.insert = func(ctx context.Context, _, _ string, _ json.RawMessage, _ TaskOptions) (int64, error) {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		return 0, ctx.Err()
	}
	ctx, cancel := context.WithCancel(t.Context())
	runDone := make(chan error, 1)
	go func() { runDone <- m.Run(ctx, nil, "task") }()
	pub := provider.getPublisher()
	for {
		select {
		case <-pub.ready:
			goto deadlineReady
		default:
			runtime.Gosched()
		}
	}
deadlineReady:
	if err := pub.PublishAsync(context.Background(), "send", nil, nil); err != nil {
		t.Fatal(err)
	}
	<-entered
	cancel()
	<-pub.stopping
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("publishing context was not cancelled at deadline")
	}
	if err := <-runDone; err == nil {
		t.Fatal("shutdown deadline was not reported")
	}
}

func TestShutdownWaitsForRiverHandlerCleanup(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/handler-cleanup.sqlite?_busy_timeout=5000&_foreign_keys=on&_journal_mode=WAL"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	initTask, _ := New(Config{})
	if err := core.RunLattice(t.Context(), map[string]core.Module{"store": store, "task": initTask}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	provider := &cleanupProvider{entered: make(chan struct{}), cancelled: make(chan struct{}), release: make(chan struct{})}
	mod, _ := New(Config{Listen: true, ShutdownTimeout: 150 * time.Millisecond})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"store": store, "task": mod, "owner": provider}, core.RunOnlyStrategy)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for provider.getPublisher() == nil {
		if time.Now().After(deadline) {
			t.Fatal("provider publisher setup timed out")
		}
		runtime.Gosched()
	}
	pub := provider.getPublisher()
	select {
	case <-pub.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("executor did not start")
	}
	if _, err := pub.Publish(context.Background(), "wait", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not start")
	}
	cancel()
	select {
	case <-provider.cancelled:
	case <-time.After(time.Second):
		t.Fatal("River did not cancel handler at shutdown deadline")
	}
	select {
	case err := <-done:
		t.Fatalf("Run returned before handler cleanup: %v", err)
	default:
	}
	close(provider.release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not join handler cleanup")
	}
}

func TestListeningShutdownJoinsStopWhenPublishingHitsDeadline(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/listen-deadline.sqlite?_busy_timeout=5000&_foreign_keys=on&_journal_mode=WAL"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &setupProvider{}
	iface, _ := New(Config{Listen: true, ShutdownTimeout: 100 * time.Millisecond})
	if _, err := runSetup(t, map[string]core.Module{"store": store, "task": iface, "owner": provider}); err != nil {
		t.Fatal(err)
	}
	m := iface.(*module)
	if err := m.Initialize(t.Context(), nil, "task"); err != nil {
		t.Fatal(err)
	}
	entered, cancelled := make(chan struct{}), make(chan struct{})
	m.insert = func(ctx context.Context, _, _ string, _ json.RawMessage, _ TaskOptions) (int64, error) {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		return 0, ctx.Err()
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- m.Run(ctx, nil, "task") }()
	pub := provider.getPublisher()
	select {
	case <-pub.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not start")
	}
	if err := pub.PublishAsync(context.Background(), "send", nil, nil); err != nil {
		t.Fatal(err)
	}
	<-entered
	cancel()
	<-pub.stopping
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("publisher lifetime was not cancelled")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not join River Stop and publisher loop")
	}
}

func TestShutdownReturnsMaterialAsyncDrainFailure(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/drain-failure.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &setupProvider{}
	iface, _ := New(Config{Listen: false, ShutdownTimeout: time.Second})
	if _, err := runSetup(t, map[string]core.Module{"store": store, "task": iface, "owner": provider}); err != nil {
		t.Fatal(err)
	}
	m := iface.(*module)
	entered, release := make(chan struct{}), make(chan struct{})
	want := errors.New("drain insert failed")
	var calls atomic.Int64
	m.insert = func(context.Context, string, string, json.RawMessage, TaskOptions) (int64, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
			return 1, nil
		}
		return 0, want
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- m.Run(ctx, nil, "task") }()
	pub := provider.getPublisher()
	for {
		select {
		case <-pub.ready:
			goto failureReady
		default:
			runtime.Gosched()
		}
	}
failureReady:
	if err := pub.PublishAsync(context.Background(), "first", nil, nil); err != nil {
		t.Fatal(err)
	}
	<-entered
	if err := pub.PublishAsync(context.Background(), "second", nil, nil); err != nil {
		t.Fatal(err)
	}
	cancel()
	<-pub.stopping
	close(release)
	if err := <-done; !errors.Is(err, want) {
		t.Fatalf("Run drain error=%v", err)
	}
}

package task

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	_ "github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type integrationProvider struct {
	mu         sync.Mutex
	publisher  *TaskPublisher
	received   chan Task
	startedAt  chan time.Time
	retryCalls atomic.Int64
	failCalls  atomic.Int64
	panicCalls atomic.Int64
}

func (p *integrationProvider) RegisterTasks(pub *TaskPublisher) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.publisher = pub
}
func (p *integrationProvider) ProcessTask(_ context.Context, task Task) error {
	if task.Type == "retry" && p.retryCalls.Add(1) == 1 {
		return errors.New("retry once")
	}
	if task.Type == "fail" {
		p.failCalls.Add(1)
		return errors.New("permanent failure")
	}
	if task.Type == "panic" {
		p.panicCalls.Add(1)
		panic("task handler panic")
	}
	p.received <- task
	if task.Type == "scheduled" && p.startedAt != nil {
		p.startedAt <- time.Now()
	}
	return nil
}
func (p *integrationProvider) getPublisher() *TaskPublisher {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.publisher
}
func TestDatabaseIntegration(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/task.sqlite?_busy_timeout=5000&_foreign_keys=on&_journal_mode=WAL"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	var foreignKeys int
	var journalMode string
	var busyTimeout int
	if err := db.Raw("PRAGMA foreign_keys").Scan(&foreignKeys).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Raw("PRAGMA journal_mode").Scan(&journalMode).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Raw("PRAGMA busy_timeout").Scan(&busyTimeout).Error; err != nil {
		t.Fatal(err)
	}
	if foreignKeys != 1 || journalMode != "wal" || busyTimeout != 5000 {
		t.Fatalf("SQLite settings foreign_keys=%d journal_mode=%q busy_timeout=%d", foreignKeys, journalMode, busyTimeout)
	}
	if err := db.Raw("select sqlite_version()").Scan(new(string)).Error; err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &integrationProvider{received: make(chan Task, 1), startedAt: make(chan time.Time, 1)}
	mod, _ := New(Config{Listen: true, ShutdownTimeout: 5 * time.Second})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"data": store, "task": mod, "orders": provider})
	}()
	var publisher *TaskPublisher
	deadline := time.After(5 * time.Second)
	for publisher == nil {
		publisher = provider.getPublisher()
		select {
		case <-deadline:
			t.Fatal("publisher registration timed out")
		default:
			runtime.Gosched()
		}
	}
	id, err := publisher.Publish(context.Background(), "send", map[string]int{"n": 7}, nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case task := <-provider.received:
		if task.ID != id || task.Module != "orders" || task.Type != "send" || string(task.Payload) != `{"n":7}` {
			t.Fatalf("task=%#v id=%d", task, id)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("River did not execute persisted task")
	}
	var defaultAttempts, defaultPriority int
	if err := db.Raw("SELECT max_attempts, priority FROM river_job WHERE id = ?", id).Row().Scan(&defaultAttempts, &defaultPriority); err != nil {
		t.Fatal(err)
	}
	if defaultAttempts != 25 || defaultPriority != 1 {
		t.Fatalf("River defaults attempts=%d priority=%d", defaultAttempts, defaultPriority)
	}
	retryID, err := publisher.Publish(context.Background(), "retry", map[string]int{"n": 8}, &TaskOptions{MaxAttempts: 2, Priority: 4})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case retried := <-provider.received:
		if retried.ID != retryID || retried.Type != "retry" {
			t.Fatalf("retry task=%#v id=%d", retried, retryID)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("retry did not complete")
	}
	if provider.retryCalls.Load() != 2 {
		t.Fatalf("retry attempts=%d", provider.retryCalls.Load())
	}
	for _, kind := range []string{"fail", "panic"} {
		id, err := publisher.Publish(context.Background(), kind, nil, &TaskOptions{MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		waitRiverState(t, db, id, "discarded", 1)
	}
	future := time.Now().Add(750 * time.Millisecond).UTC()
	scheduledID, err := publisher.Publish(context.Background(), "scheduled", nil, &TaskOptions{ScheduledAt: future, MaxAttempts: 3, Priority: 4})
	if err != nil {
		t.Fatal(err)
	}
	var stored struct {
		Attempts  int
		Priority  int
		Scheduled time.Time
		State     string
	}
	if err := db.Raw("SELECT max_attempts AS attempts, priority, scheduled_at AS scheduled, state FROM river_job WHERE id = ?", scheduledID).Scan(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Attempts != 3 || stored.Priority != 4 || stored.Scheduled.Before(future.Add(-time.Second)) || stored.State != "scheduled" {
		t.Fatalf("stored options=%#v", stored)
	}
	select {
	case startedAt := <-provider.startedAt:
		if startedAt.Before(future) {
			t.Fatalf("scheduled task started early: start=%s scheduled=%s", startedAt, future)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("scheduled task did not execute")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Lattice did not stop")
	}
	repeatTask, _ := New(Config{})
	if err := core.RunLattice(t.Context(), map[string]core.Module{"store": store, "task": repeatTask}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	var preserved int64
	if err := db.Raw("SELECT count(*) FROM river_job WHERE id = ?", scheduledID).Scan(&preserved).Error; err != nil {
		t.Fatal(err)
	}
	if preserved != 1 {
		t.Fatalf("repeat initialization removed job %d", scheduledID)
	}
	var jsonb int
	if err := db.Raw("select json_valid(jsonb('{}'),8)").Scan(&jsonb).Error; err != nil || jsonb != 1 {
		t.Fatalf("SQLite JSONB unavailable, value=%d err=%v", jsonb, err)
	}
}

func TestPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("LATTICE_TASK_POSTGRES_URL")
	if dsn == "" {
		if os.Getenv("LATTICE_TASK_REQUIRE_POSTGRES") == "1" {
			t.Fatal("LATTICE_TASK_POSTGRES_URL is required")
		}
		t.Skip("set LATTICE_TASK_POSTGRES_URL or run scripts/test-postgres.sh")
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("task_test_%d", time.Now().UnixNano())
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := admin.ExecContext(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := gorm.Open(postgres.Open(parsed.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	runPostgresRoundTrip(t, db)
	runPostgresQueueIsolation(t, parsed.String())
}

func runPostgresQueueIsolation(t *testing.T, dsn string) {
	t.Helper()
	open := func() *gorm.DB {
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		pool, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = pool.Close() })
		return db
	}
	initDB := open()
	store, _ := data.New(initDB)
	initTask, _ := New(Config{})
	if err := core.RunLattice(t.Context(), map[string]core.Module{"data": store, "task": initTask}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	publish := func(owner string) {
		pubDB := open()
		pubStore, _ := data.New(pubDB)
		provider := &integrationProvider{received: make(chan Task, 1)}
		mod, _ := New(Config{Listen: false})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			done <- core.RunLattice(ctx, map[string]core.Module{"data": pubStore, "task": mod, owner: provider}, core.RunOnlyStrategy)
		}()
		pub := waitPublisher(t, provider)
		if _, err := pub.Publish(context.Background(), "send", nil, nil); err != nil {
			t.Fatal(err)
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s PostgreSQL publisher did not stop", owner)
		}
	}
	publish("orders")
	publish("billing")
	start := func(owner string) (*integrationProvider, context.CancelFunc, <-chan error, *gorm.DB) {
		execDB := open()
		execStore, _ := data.New(execDB)
		provider := &integrationProvider{received: make(chan Task, 1)}
		mod, _ := New(Config{Listen: true, ShutdownTimeout: time.Second})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			done <- core.RunLattice(ctx, map[string]core.Module{"data": execStore, "task": mod, owner: provider}, core.RunOnlyStrategy)
		}()
		_ = waitPublisher(t, provider)
		return provider, cancel, done, execDB
	}
	orders, cancelOrders, ordersDone, observeDB := start("orders")
	select {
	case got := <-orders.received:
		if got.Module != "orders" {
			t.Fatalf("orders executor got %#v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("PostgreSQL orders executor did not process its queue")
	}
	var billingState string
	if err := observeDB.Raw("SELECT state FROM river_job WHERE queue = ? ORDER BY id DESC LIMIT 1", queueName("billing")).Scan(&billingState).Error; err != nil {
		t.Fatal(err)
	}
	if billingState != "available" {
		t.Fatalf("orders executor consumed billing task; state=%q", billingState)
	}
	cancelOrders()
	select {
	case err := <-ordersDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("orders PostgreSQL executor did not stop")
	}
	billing, cancelBilling, billingDone, _ := start("billing")
	select {
	case got := <-billing.received:
		if got.Module != "billing" {
			t.Fatalf("billing executor got %#v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("PostgreSQL billing executor did not process its queue")
	}
	cancelBilling()
	select {
	case err := <-billingDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("billing PostgreSQL executor did not stop")
	}
}

func TestSQLiteSingleConnectionCancellation(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/single.sqlite?_busy_timeout=5000&_foreign_keys=on&_journal_mode=WAL"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	store, _ := data.New(db)
	initTask, _ := New(Config{})
	if err := core.RunLattice(t.Context(), map[string]core.Module{"store": store, "task": initTask}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	provider := &integrationProvider{received: make(chan Task, 1)}
	mod, _ := New(Config{Listen: false, ShutdownTimeout: time.Second})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"store": store, "task": mod, "orders": provider}, core.RunOnlyStrategy)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for provider.getPublisher() == nil {
		if time.Now().After(deadline) {
			t.Fatal("publisher setup timed out")
		}
		runtime.Gosched()
	}
	select {
	case <-provider.getPublisher().ready:
	case <-time.After(5 * time.Second):
		t.Fatal("publisher did not become ready")
	}
	tx, err := pool.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	requestCtx, requestCancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer requestCancel()
	if _, err := provider.getPublisher().Publish(requestCtx, "send", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("single-connection publication error=%v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.getPublisher().Publish(context.Background(), "send", nil, nil); err != nil {
		t.Fatalf("publication after releasing connection: %v", err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("service did not stop")
	}
}

func TestSQLiteIndependentPoolsIsolateModuleQueues(t *testing.T) {
	dsn := "file:" + t.TempDir() + "/queues.sqlite?_busy_timeout=5000&_foreign_keys=on&_journal_mode=WAL"
	open := func() *gorm.DB {
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		pool, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		pool.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = pool.Close() })
		return db
	}
	initDB := open()
	initStore, _ := data.New(initDB)
	initTask, _ := New(Config{})
	if err := core.RunLattice(t.Context(), map[string]core.Module{"store": initStore, "task": initTask}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}

	publish := func(db *gorm.DB, owner string) {
		t.Helper()
		store, _ := data.New(db)
		provider := &integrationProvider{received: make(chan Task, 1)}
		mod, _ := New(Config{Listen: false})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			done <- core.RunLattice(ctx, map[string]core.Module{"store": store, "task": mod, owner: provider}, core.RunOnlyStrategy)
		}()
		pub := waitPublisher(t, provider)
		if _, err := pub.Publish(context.Background(), "send", map[string]string{"owner": owner}, nil); err != nil {
			t.Fatal(err)
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s publisher did not stop", owner)
		}
	}
	publish(open(), "orders")
	publish(open(), "billing")

	startExecutor := func(db *gorm.DB, owner string, provider *integrationProvider) (context.CancelFunc, <-chan error) {
		t.Helper()
		store, _ := data.New(db)
		mod, _ := New(Config{Listen: true, ShutdownTimeout: time.Second})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			done <- core.RunLattice(ctx, map[string]core.Module{"store": store, "task": mod, owner: provider}, core.RunOnlyStrategy)
		}()
		_ = waitPublisher(t, provider)
		return cancel, done
	}
	orders := &integrationProvider{received: make(chan Task, 1)}
	cancelOrders, ordersDone := startExecutor(open(), "orders", orders)
	select {
	case got := <-orders.received:
		if got.Module != "orders" {
			t.Fatalf("orders executor got %#v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("orders executor did not process its local queue")
	}
	var billingState string
	if err := open().Raw("SELECT state FROM river_job WHERE queue = ? ORDER BY id DESC LIMIT 1", queueName("billing")).Scan(&billingState).Error; err != nil {
		t.Fatal(err)
	}
	if billingState != "available" {
		t.Fatalf("orders executor consumed billing queue task; state=%q", billingState)
	}
	cancelOrders()
	select {
	case err := <-ordersDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("orders executor did not stop")
	}

	billing := &integrationProvider{received: make(chan Task, 1)}
	cancelBilling, billingDone := startExecutor(open(), "billing", billing)
	select {
	case got := <-billing.received:
		if got.Module != "billing" {
			t.Fatalf("billing executor got %#v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("billing executor did not process its local queue")
	}
	cancelBilling()
	select {
	case err := <-billingDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("billing executor did not stop")
	}
}

func waitPublisher(t *testing.T, provider *integrationProvider) *TaskPublisher {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for provider.getPublisher() == nil {
		if time.Now().After(deadline) {
			t.Fatal("publisher setup timed out")
		}
		runtime.Gosched()
	}
	pub := provider.getPublisher()
	select {
	case <-pub.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("publisher did not become ready")
	}
	return pub
}
func runPostgresRoundTrip(t *testing.T, db *gorm.DB) {
	t.Helper()
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	provider := &integrationProvider{received: make(chan Task, 4), startedAt: make(chan time.Time, 1)}
	mod, err := New(Config{Listen: true, ShutdownTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"data": store, "task": mod, "orders": provider})
	}()
	deadline := time.After(5 * time.Second)
	var publisher *TaskPublisher
	for publisher == nil {
		publisher = provider.getPublisher()
		select {
		case <-deadline:
			t.Fatal("publisher setup timed out")
		default:
			runtime.Gosched()
		}
	}
	id, err := publisher.Publish(context.Background(), "send", map[string]int{"n": 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case task := <-provider.received:
		if task.ID != id || task.Module != "orders" {
			t.Fatalf("task=%#v id=%d", task, id)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("PostgreSQL River worker did not execute task")
	}
	var defaultAttempts, defaultPriority int
	if err := db.Raw("SELECT max_attempts, priority FROM river_job WHERE id = ?", id).Row().Scan(&defaultAttempts, &defaultPriority); err != nil {
		t.Fatal(err)
	}
	if defaultAttempts != 25 || defaultPriority != 1 {
		t.Fatalf("PostgreSQL River defaults attempts=%d priority=%d", defaultAttempts, defaultPriority)
	}
	retryID, err := publisher.Publish(context.Background(), "retry", map[string]int{"n": 2}, &TaskOptions{MaxAttempts: 2, Priority: 4})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case retried := <-provider.received:
		if retried.ID != retryID || retried.Type != "retry" {
			t.Fatalf("retry task=%#v id=%d", retried, retryID)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("PostgreSQL retry did not complete")
	}
	if provider.retryCalls.Load() != 2 {
		t.Fatalf("PostgreSQL retry attempts=%d", provider.retryCalls.Load())
	}
	for _, kind := range []string{"fail", "panic"} {
		id, err := publisher.Publish(context.Background(), kind, nil, &TaskOptions{MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		waitRiverState(t, db, id, "discarded", 1)
	}
	future := time.Now().Add(750 * time.Millisecond).UTC()
	scheduledID, err := publisher.Publish(context.Background(), "scheduled", nil, &TaskOptions{ScheduledAt: future, MaxAttempts: 3, Priority: 4})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case startedAt := <-provider.startedAt:
		if startedAt.Before(future) {
			t.Fatalf("PostgreSQL scheduled task started early: start=%s scheduled=%s", startedAt, future)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("PostgreSQL scheduled task did not execute")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("PostgreSQL service did not stop")
	}
	repeatTask, _ := New(Config{})
	if err := core.RunLattice(t.Context(), map[string]core.Module{"data": store, "task": repeatTask}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	var preserved int64
	if err := db.Raw("SELECT count(*) FROM river_job WHERE id = ?", scheduledID).Scan(&preserved).Error; err != nil {
		t.Fatal(err)
	}
	if preserved != 1 {
		t.Fatalf("PostgreSQL repeat initialization removed job %d", scheduledID)
	}
}
func waitRiverState(t *testing.T, db *gorm.DB, id int64, want string, attempts int) {
	t.Helper()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		var gotState string
		var gotAttempts int
		if err := db.Raw("SELECT state, attempt FROM river_job WHERE id = ?", id).Row().Scan(&gotState, &gotAttempts); err != nil {
			t.Fatal(err)
		}
		if gotState == want && gotAttempts == attempts {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("job %d state=%q attempts=%d, want %q/%d", id, gotState, gotAttempts, want, attempts)
		case <-ticker.C:
		}
	}
}

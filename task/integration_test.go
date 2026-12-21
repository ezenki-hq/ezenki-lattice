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
	retryCalls atomic.Int64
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
	p.received <- task
	return nil
}
func (p *integrationProvider) getPublisher() *TaskPublisher {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.publisher
}
func TestDatabaseIntegration(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/task.sqlite?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	if err := db.Raw("select sqlite_version()").Scan(new(string)).Error; err != nil {
		t.Fatal(err)
	}
	store, _ := data.New(db)
	provider := &integrationProvider{received: make(chan Task, 1)}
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
	future := time.Now().Add(2 * time.Minute).UTC()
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
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Lattice did not stop")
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
}
func runPostgresRoundTrip(t *testing.T, db *gorm.DB) {
	t.Helper()
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	provider := &integrationProvider{received: make(chan Task, 4)}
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
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("PostgreSQL service did not stop")
	}
}

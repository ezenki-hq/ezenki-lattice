package task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"os"
	"sync"
	"testing"
	"time"
)

func testStore(t *testing.T) (*taskStore, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/store.sqlite?_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&taskRecord{}); err != nil {
		t.Fatal(err)
	}
	cfg, err := normalizeConfig(Config{LeaseDuration: time.Second, HeartbeatInterval: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	s, err := newTaskStore(db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s, db
}
func TestNativeTaskStoreInsertAndClaimRouting(t *testing.T) {
	s, db := testStore(t)
	payload := json.RawMessage(`{"v":1}`)
	opts := TaskOptions{Priority: 1, MaxAttempts: 2, RetryDelays: []time.Duration{time.Millisecond}}
	id, err := s.insert(context.Background(), "orders", "send", payload, opts)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := s.insert(context.Background(), "billing", "bill", payload, opts)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.claim(context.Background(), []string{"orders"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 || claimed[0].ID != id || claimed[0].Attempts != 1 || claimed[0].RetryCount != 0 || claimed[0].ClaimToken == "" || claimed[0].LastAttemptedAt == nil || claimed[0].LastAttemptedAt.IsZero() {
		t.Fatalf("claimed=%+v", claimed)
	}
	var other taskRecord
	if err = db.First(&other, id2).Error; err != nil {
		t.Fatal(err)
	}
	if other.Status != taskPending {
		t.Fatalf("foreign task status=%s", other.Status)
	}
}

func TestNativeTaskStoreDelayedEligibility(t *testing.T) {
	s, _ := testStore(t)
	id, err := s.insert(context.Background(), "orders", "later", json.RawMessage(`null`), TaskOptions{
		Priority: 1, ScheduledAt: time.Now().Add(150 * time.Millisecond),
	})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(claimed) != 0 {
		t.Fatalf("delayed task claimed early: claimed=%+v err=%v", claimed, err)
	}
	time.Sleep(175 * time.Millisecond)
	claimed, err = s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(claimed) != 1 || claimed[0].ID != id {
		t.Fatalf("delayed task was not discovered: claimed=%+v err=%v", claimed, err)
	}
}
func TestNativeTaskStoreTransactionalPublish(t *testing.T) {
	s, db := testStore(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	id, err := s.insertTx(context.Background(), tx, "orders", "send", json.RawMessage(`null`), TaskOptions{Priority: 1, RetryDelays: []time.Duration{time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err = db.Model(&taskRecord{}).Where("id = ?", id).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rolled-back task count=%d", count)
	}
	if err = data.RequireTransaction(db, db); err == nil {
		t.Fatal("root DB accepted")
	}
}

func TestNativeStoreFinishRetriesAndFences(t *testing.T) {
	s, db := testStore(t)
	id, err := s.insert(context.Background(), "orders", "send", json.RawMessage(`null`), TaskOptions{MaxAttempts: 2, Priority: 1, RetryDelays: []time.Duration{20 * time.Millisecond}})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	rec := claimed[0]
	changed, err := s.finish(context.Background(), rec, errors.New("temporary"))
	if err != nil || !changed {
		t.Fatalf("first finish changed=%v err=%v", changed, err)
	}
	var pending taskRecord
	if err = db.First(&pending, id).Error; err != nil {
		t.Fatal(err)
	}
	if pending.Status != taskPending || pending.RetryCount != 0 || pending.LastError != "temporary" || pending.ClaimToken != "" {
		t.Fatalf("retry state=%+v", pending)
	}
	if changed, err = s.finish(context.Background(), rec, nil); err != nil || changed {
		t.Fatalf("stale finish changed=%v err=%v", changed, err)
	}
	time.Sleep(25 * time.Millisecond)
	claimed, err = s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("retry claim=%+v err=%v", claimed, err)
	}
	if claimed[0].Attempts != 2 || claimed[0].RetryCount != 1 || claimed[0].ClaimToken == rec.ClaimToken {
		t.Fatalf("retry metadata=%+v", claimed[0])
	}
	changed, err = s.finish(context.Background(), claimed[0], errors.New("permanent"))
	if err != nil || !changed {
		t.Fatalf("terminal finish=%v err=%v", changed, err)
	}
	var failed taskRecord
	if err = db.First(&failed, id).Error; err != nil {
		t.Fatal(err)
	}
	if failed.Status != taskFailed || failed.FinishedAt == nil {
		t.Fatalf("terminal state=%+v", failed)
	}
}

func TestNativeStoreSuccessfulRetryRetainsLastError(t *testing.T) {
	s, db := testStore(t)
	id, err := s.insert(context.Background(), "orders", "send", json.RawMessage(`null`), TaskOptions{MaxAttempts: 2, Priority: 1})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(first) != 1 {
		t.Fatalf("first claim=%+v err=%v", first, err)
	}
	if owned, err := s.finish(context.Background(), first[0], errors.New("temporary failure")); err != nil || !owned {
		t.Fatalf("first finish owned=%v err=%v", owned, err)
	}
	if err = db.Model(&taskRecord{}).Where("id = ?", id).Update("next_eligible_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	second, err := s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(second) != 1 || second[0].RetryCount != 1 {
		t.Fatalf("retry claim=%+v err=%v", second, err)
	}
	if owned, err := s.finish(context.Background(), second[0], nil); err != nil || !owned {
		t.Fatalf("successful retry owned=%v err=%v", owned, err)
	}
	var got taskRecord
	if err = db.First(&got, id).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != taskCompleted || got.LastError != "temporary failure" {
		t.Fatalf("success did not retain last execution error: %+v", got)
	}
}

func TestNativeStorePostgresClaim(t *testing.T) {
	dsn := os.Getenv("LATTICE_TASK_POSTGRES_URL")
	if dsn == "" {
		if os.Getenv("LATTICE_TASK_REQUIRE_POSTGRES") == "1" {
			t.Fatal("PostgreSQL required but URL is unset")
		}
		t.Skip("PostgreSQL not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err = db.AutoMigrate(&taskRecord{}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := normalizeConfig(Config{})
	s, _ := newTaskStore(db, cfg)
	id, err := s.insert(context.Background(), "orders", "send", json.RawMessage(`null`), TaskOptions{Priority: 1, RetryDelays: []time.Duration{time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(claimed) != 1 || claimed[0].ID != id {
		t.Fatalf("claimed=%+v err=%v", claimed, err)
	}
}

func TestNativeStorePostgresConcurrentServices(t *testing.T) {
	dsn := os.Getenv("LATTICE_TASK_POSTGRES_URL")
	if dsn == "" {
		if os.Getenv("LATTICE_TASK_REQUIRE_POSTGRES") == "1" {
			t.Fatal("PostgreSQL required but URL is unset")
		}
		t.Skip("PostgreSQL not configured")
	}
	openDB := func() *gorm.DB {
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db1, db2 := openDB(), openDB()
	p1, _ := db1.DB()
	defer p1.Close()
	p2, _ := db2.DB()
	defer p2.Close()
	if err := db1.AutoMigrate(&taskRecord{}); err != nil {
		t.Fatal(err)
	}
	owner := fmt.Sprintf("dist-%d", time.Now().UnixNano())
	cfg, _ := normalizeConfig(Config{})
	s1, _ := newTaskStore(db1, cfg)
	s2, _ := newTaskStore(db2, cfg)
	for i := 0; i < 20; i++ {
		if _, err := s1.insert(context.Background(), owner, "send", json.RawMessage(`null`), TaskOptions{Priority: 1, RetryDelays: []time.Duration{time.Second}}); err != nil {
			t.Fatal(err)
		}
	}
	ids := make(chan int64, 20)
	errs := make(chan error, 2)
	done := make(chan struct{}, 2)
	claim := func(s *taskStore) {
		defer func() { done <- struct{}{} }()
		for {
			rows, err := s.claim(context.Background(), []string{owner}, 1)
			if err != nil {
				errs <- err
				return
			}
			if len(rows) == 0 {
				return
			}
			ids <- rows[0].ID
		}
	}
	go claim(s1)
	go claim(s2)
	<-done
	<-done
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	close(ids)
	seen := map[int64]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate task claim %d", id)
		}
		seen[id] = true
	}
	if len(seen) != 20 {
		t.Fatalf("claimed=%d", len(seen))
	}
}

func TestNativeStorePostgresConcurrentRecovery(t *testing.T) {
	dsn := os.Getenv("LATTICE_TASK_POSTGRES_URL")
	if dsn == "" {
		if os.Getenv("LATTICE_TASK_REQUIRE_POSTGRES") == "1" {
			t.Fatal("PostgreSQL required but URL is unset")
		}
		t.Skip("PostgreSQL not configured")
	}
	openDB := func() *gorm.DB {
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db1, db2 := openDB(), openDB()
	p1, _ := db1.DB()
	defer p1.Close()
	p2, _ := db2.DB()
	defer p2.Close()
	if err := db1.AutoMigrate(&taskRecord{}); err != nil {
		t.Fatal(err)
	}
	owner := fmt.Sprintf("recover-%d", time.Now().UnixNano())
	cfg, _ := normalizeConfig(Config{})
	s1, _ := newTaskStore(db1, cfg)
	s2, _ := newTaskStore(db2, cfg)
	id, err := s1.insert(context.Background(), owner, "send", json.RawMessage(`null`), TaskOptions{Priority: 1, RetryDelays: []time.Duration{time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s1.claim(context.Background(), []string{owner}, 1)
	if err != nil || len(claimed) != 1 || claimed[0].ID != id {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	if err = db1.Model(&taskRecord{}).Where("id = ?", id).Update("lease_expires_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	counts := make(chan int64, 2)
	errs := make(chan error, 2)
	for _, store := range []*taskStore{s1, s2} {
		wg.Add(1)
		go func(store *taskStore) {
			defer wg.Done()
			n, e := store.recoverExpired(context.Background(), []string{owner}, 10)
			counts <- n
			errs <- e
		}(store)
	}
	wg.Wait()
	close(counts)
	close(errs)
	var recovered int64
	for n := range counts {
		recovered += n
	}
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if recovered != 1 {
		t.Fatalf("recovery transitions=%d", recovered)
	}
}

type notificationTestProvider struct{ completed chan struct{} }

func (*notificationTestProvider) RegisterTasks(*TaskPublisher) {}
func (p *notificationTestProvider) ProcessTask(context.Context, Task) error {
	close(p.completed)
	return nil
}

func TestPostgresNotificationWakesTaskBeforePolling(t *testing.T) {
	dsn := os.Getenv("LATTICE_TASK_POSTGRES_URL")
	if dsn == "" {
		if os.Getenv("LATTICE_TASK_REQUIRE_POSTGRES") == "1" {
			t.Fatal("PostgreSQL required but URL is unset")
		}
		t.Skip("PostgreSQL not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err = db.AutoMigrate(&taskRecord{}); err != nil {
		t.Fatal(err)
	}
	owner := fmt.Sprintf("notify-%d", time.Now().UnixNano())
	cfg, _ := normalizeConfig(Config{MaxConcurrentTasks: 1, PollInterval: 5 * time.Second})
	store, _ := newTaskStore(db, cfg)
	sub, err := data.Listen(context.Background(), db, "lattice_task_ready")
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	select {
	case <-sub.Notifications(): // Initial connection wake confirms LISTEN is active.
	case <-time.After(3 * time.Second):
		t.Fatal("listener did not connect")
	}
	wake := make(chan struct{}, 1)
	go func() {
		for notification := range sub.Notifications() {
			if notification.Reconnected || notification.Payload == owner {
				select {
				case wake <- struct{}{}:
				default:
				}
			}
		}
	}()
	provider := &notificationTestProvider{completed: make(chan struct{})}
	e := newExecutor(store, map[string]TaskProvider{owner: provider}, cfg)
	claimCtx, cancelClaim := context.WithCancel(context.Background())
	executionCtx, cancelExecution := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.run(claimCtx, executionCtx, wake) }()
	time.Sleep(50 * time.Millisecond) // Let the initial empty poll finish before publishing.
	if _, err = store.insert(context.Background(), owner, "send", json.RawMessage(`null`), TaskOptions{Priority: 1}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.completed:
	case <-time.After(2 * time.Second):
		t.Fatal("task was not woken before the five-second polling fallback")
	}
	cancelClaim()
	cancelExecution()
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("executor failed to stop")
	}
}

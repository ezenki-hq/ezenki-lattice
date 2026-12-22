package task

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

type slowLeaseProvider struct {
	started chan struct{}
	done    chan struct{}
}

type panicLeaseProvider struct{}

func (panicLeaseProvider) RegisterTasks(*TaskPublisher)            {}
func (panicLeaseProvider) ProcessTask(context.Context, Task) error { panic("handler crashed") }

func TestHandlerPanicIsPersistedAsFailure(t *testing.T) {
	s, db := testStore(t)
	id, err := s.insert(context.Background(), "orders", "panic", json.RawMessage(`null`), TaskOptions{MaxAttempts: 1, Priority: 1})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("claim=%+v err=%v", rows, err)
	}
	runAttempt(context.Background(), s, panicLeaseProvider{}, rows[0])
	var got taskRecord
	if err = db.First(&got, id).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != taskFailed || got.LastError != "task handler panic" {
		t.Fatalf("panic result was not persisted: %+v", got)
	}
}

func (p *slowLeaseProvider) RegisterTasks(*TaskPublisher) {}
func (p *slowLeaseProvider) ProcessTask(ctx context.Context, _ Task) error {
	close(p.started)
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func TestLeaseRenewalAndLostOwnershipCancelsHandler(t *testing.T) {
	s, db := testStore(t)
	s.config.LeaseDuration = 120 * time.Millisecond
	s.config.HeartbeatInterval = 20 * time.Millisecond
	_, err := s.insert(context.Background(), "orders", "slow", json.RawMessage(`null`), TaskOptions{Priority: 1, RetryDelays: []time.Duration{time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("claim=%v err=%v", rows, err)
	}
	p := &slowLeaseProvider{started: make(chan struct{}), done: make(chan struct{})}
	finished := make(chan struct{})
	go func() { runAttempt(context.Background(), s, p, rows[0]); close(finished) }()
	<-p.started
	time.Sleep(250 * time.Millisecond)
	var running taskRecord
	if err = db.First(&running, rows[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if running.LeaseExpiresAt == nil || !running.LeaseExpiresAt.After(time.Now()) {
		t.Fatalf("lease was not renewed: %+v", running.LeaseExpiresAt)
	}
	if err = db.Model(&taskRecord{}).Where("id = ?", rows[0].ID).Update("lease_expires_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("handler was not canceled after lease loss")
	}
	if owned, err := s.finish(context.Background(), rows[0], nil); err != nil || owned {
		t.Fatalf("stale owner wrote result: owned=%v err=%v", owned, err)
	}
}
func TestExpiredLeaseRecoveryAndRetention(t *testing.T) {
	s, db := testStore(t)
	s.config.FailedRetention = time.Millisecond
	id, err := s.insert(context.Background(), "orders", "lost", json.RawMessage(`null`), TaskOptions{MaxAttempts: 1, Priority: 1, RetryDelays: []time.Duration{time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("claim err=%v", err)
	}
	if err = db.Model(&taskRecord{}).Where("id = ?", id).Update("lease_expires_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	n, err := s.recoverExpired(context.Background(), []string{"orders"}, 10)
	if err != nil || n != 1 {
		t.Fatalf("recovered=%d err=%v", n, err)
	}
	var failed taskRecord
	if err = db.First(&failed, id).Error; err != nil {
		t.Fatal(err)
	}
	if failed.Status != taskFailed || failed.LastError != "execution lease expired" {
		t.Fatalf("state=%+v", failed)
	}
	if owned, err := s.renew(context.Background(), rows[0]); err != nil || owned {
		t.Fatalf("expired owner renewed: owned=%v err=%v", owned, err)
	}
	if owned, err := s.finish(context.Background(), rows[0], nil); err != nil || owned {
		t.Fatalf("expired owner completed task: owned=%v err=%v", owned, err)
	}
	if _, err = db.Model(&taskRecord{}).Where("id = ?", id).Update("finished_at", time.Now().Add(-time.Second)).RowsAffected, nil; err != nil {
		t.Fatal(err)
	}
	deleted, err := s.cleanup(context.Background(), 1)
	if err != nil || deleted != 1 {
		t.Fatalf("deleted=%d err=%v", deleted, err)
	}
}

func TestRetentionOptionalAndBoundedAcrossTerminalStatuses(t *testing.T) {
	s, db := testStore(t)
	old := time.Now().Add(-2 * time.Hour)
	rows := []taskRecord{
		{Module: "orders", Type: "completed", Payload: json.RawMessage(`null`), Status: taskCompleted, NextEligibleAt: old, FinishedAt: &old},
		{Module: "orders", Type: "failed", Payload: json.RawMessage(`null`), Status: taskFailed, NextEligibleAt: old, FinishedAt: &old},
		{Module: "orders", Type: "pending", Payload: json.RawMessage(`null`), Status: taskPending, NextEligibleAt: time.Now()},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	deleted, err := s.cleanup(context.Background(), 10)
	if err != nil || deleted != 0 {
		t.Fatalf("disabled retention deleted=%d err=%v", deleted, err)
	}
	s.config.CompletedRetention = time.Hour
	s.config.FailedRetention = time.Hour
	deleted, err = s.cleanup(context.Background(), 1)
	if err != nil || deleted != 1 {
		t.Fatalf("bounded cleanup deleted=%d err=%v", deleted, err)
	}
	var terminal int64
	if err = db.Model(&taskRecord{}).Where("status IN ?", []string{taskCompleted, taskFailed}).Count(&terminal).Error; err != nil {
		t.Fatal(err)
	}
	if terminal != 1 {
		t.Fatalf("bounded cleanup left %d terminal records, want 1", terminal)
	}
	deleted, err = s.cleanup(context.Background(), 10)
	if err != nil || deleted != 1 {
		t.Fatalf("second cleanup deleted=%d err=%v", deleted, err)
	}
	var pending int64
	if err = db.Model(&taskRecord{}).Where("status = ?", taskPending).Count(&pending).Error; err != nil {
		t.Fatal(err)
	}
	if pending != 1 {
		t.Fatalf("cleanup deleted pending record: remaining=%d", pending)
	}
}

func TestConcurrentRecoveryOnlyTransitionsOnce(t *testing.T) {
	s, db := testStore(t)
	id, err := s.insert(context.Background(), "orders", "abandoned", json.RawMessage(`null`), TaskOptions{MaxAttempts: 2, Priority: 1, RetryDelays: []time.Duration{time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.claim(context.Background(), []string{"orders"}, 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("claim err=%v", err)
	}
	if err = db.Model(&taskRecord{}).Where("id = ?", id).Update("lease_expires_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	store2, err := newTaskStore(db, s.config)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan int64, 2)
	errs := make(chan error, 2)
	for _, store := range []*taskStore{s, store2} {
		wg.Add(1)
		go func(st *taskStore) {
			defer wg.Done()
			n, e := st.recoverExpired(context.Background(), []string{"orders"}, 10)
			results <- n
			errs <- e
		}(store)
	}
	wg.Wait()
	close(results)
	close(errs)
	var recovered int64
	for n := range results {
		recovered += n
	}
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	if recovered != 1 {
		t.Fatalf("total recovered=%d", recovered)
	}
	var got taskRecord
	if err = db.First(&got, id).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != taskPending || got.LastError != "execution lease expired" {
		t.Fatalf("state=%+v", got)
	}
}

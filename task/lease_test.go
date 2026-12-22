package task

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

type slowLeaseProvider struct {
	started chan struct{}
	done    chan struct{}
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
	if _, err = db.Model(&taskRecord{}).Where("id = ?", id).Update("finished_at", time.Now().Add(-time.Second)).RowsAffected, nil; err != nil {
		t.Fatal(err)
	}
	deleted, err := s.cleanup(context.Background(), 1)
	if err != nil || deleted != 1 {
		t.Fatalf("deleted=%d err=%v", deleted, err)
	}
}

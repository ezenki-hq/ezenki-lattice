package task

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type routingProvider struct {
	got chan Task
	err error
}

func (*routingProvider) RegisterTasks(*TaskPublisher)                  {}
func (p *routingProvider) ProcessTask(_ context.Context, t Task) error { p.got <- t; return p.err }
func TestQueueName(t *testing.T) {
	want := "task_dqlivwya2ieoil4tgfcst4p2tqccp23dem6o3kk2lw2sw4asu4mq"
	if got := queueName("orders"); got != want {
		t.Fatalf("queue=%q want %q", got, want)
	}
	for _, key := range []string{"", "Orders", "日本語", strings.Repeat("x", 1000)} {
		got := queueName(key)
		if len(got) != 57 || !strings.HasPrefix(got, "task_") {
			t.Errorf("queue for key length %d = %q", len(key), got)
		}
	}
	if queueName("orders") == queueName("Orders") {
		t.Fatal("case-distinct keys collided")
	}
	h := sha256.Sum256([]byte("orders"))
	if got := queueName("orders"); got != "task_"+strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(h[:])) {
		t.Fatal("not full sha256 base32")
	}
}
func TestWorkerDispatch(t *testing.T) {
	wantErr := errors.New("retry me")
	p := &routingProvider{got: make(chan Task, 1), err: wantErr}
	w := taskWorker{providers: map[string]TaskProvider{"orders": p}}
	args := taskArgs{Module: "orders", Type: "send", Payload: json.RawMessage(`{"x":1}`)}
	job := &river.Job[taskArgs]{JobRow: &rivertype.JobRow{ID: 42, Queue: queueName("orders")}, Args: args}
	if err := w.process(context.Background(), job); err != wantErr {
		t.Fatalf("error=%v", err)
	}
	if got := <-p.got; got.ID != 42 || got.Module != "orders" || got.Type != "send" || string(got.Payload) != `{"x":1}` {
		t.Fatalf("task=%#v", got)
	}
}
func TestWorkerRoutesSameTypeByOwningModule(t *testing.T) {
	orders, billing := &routingProvider{got: make(chan Task, 1)}, &routingProvider{got: make(chan Task, 1)}
	w := taskWorker{providers: map[string]TaskProvider{"orders": orders, "billing": billing}}
	for id, owner := range []string{"orders", "billing"} {
		job := makeRiverJob(int64(id+1), queueName(owner), taskArgs{Module: owner, Type: "send", Payload: json.RawMessage(`null`)})
		if err := w.process(context.Background(), job); err != nil {
			t.Fatal(err)
		}
	}
	if got := <-orders.got; got.Module != "orders" || got.Type != "send" {
		t.Fatalf("orders task=%#v", got)
	}
	if got := <-billing.got; got.Module != "billing" || got.Type != "send" {
		t.Fatalf("billing task=%#v", got)
	}
}
func TestWorkerRejectsInvalidEnvelope(t *testing.T) {
	p := &routingProvider{got: make(chan Task, 4)}
	w := taskWorker{providers: map[string]TaskProvider{"orders": p}}
	jobs := []*river.Job[taskArgs]{
		makeRiverJob(1, queueName("other"), taskArgs{Module: "orders", Type: "x", Payload: json.RawMessage(`null`)}),
		makeRiverJob(2, queueName("missing"), taskArgs{Module: "missing", Type: "x", Payload: json.RawMessage(`null`)}),
		makeRiverJob(3, queueName("orders"), taskArgs{Module: "orders", Type: " ", Payload: json.RawMessage(`null`)}),
		makeRiverJob(4, queueName("orders"), taskArgs{Module: "orders", Type: "x", Payload: json.RawMessage(`{`)}),
	}
	for _, job := range jobs {
		if err := w.process(context.Background(), job); err == nil {
			t.Errorf("accepted invalid job %#v", job)
		}
	}
	if len(p.got) != 0 {
		t.Fatal("invalid task reached provider")
	}
}
func makeRiverJob(id int64, queue string, args taskArgs) *river.Job[taskArgs] {
	return &river.Job[taskArgs]{JobRow: &rivertype.JobRow{ID: id, Queue: queue}, Args: args}
}

func TestRiverPreparationBeforeMigrations(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/river.sqlite?_busy_timeout=5000&_foreign_keys=on&_journal_mode=WAL"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	client, migrator, err := newRiverClient(context.Background(), db, map[string]TaskProvider{}, Config{Listen: true, ShutdownTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if client == nil || migrator == nil {
		t.Fatal("missing client or migrator")
	}
	var tables int64
	if err := db.Raw("SELECT count(*) FROM sqlite_master WHERE type='table' AND name LIKE 'river_%'").Scan(&tables).Error; err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Fatalf("River tables created during Setup: %d", tables)
	}
}
func TestRiverRejectsUnsupportedDialect(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := buildRiverClient(mustPool(t, db), "mysql", nil, Config{}); err == nil {
		t.Fatal("unsupported dialect accepted")
	}
}
func mustPool(t *testing.T, db *gorm.DB) *sql.DB {
	t.Helper()
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

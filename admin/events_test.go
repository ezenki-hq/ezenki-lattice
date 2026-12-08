package admin

import (
	"context"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/ezenki-hq/ezenki-lattice/event"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
	"time"
)

type eventRecorder struct {
	ch  chan event.Event
	ctx context.Context
}

func (r *eventRecorder) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (r *eventRecorder) Publish(ctx context.Context, e event.Event) {
	if ctx != r.ctx {
		panic("context not propagated")
	}
	r.ch <- e
}

type eventCreator struct{ rec *eventRecorder }

func (c *eventCreator) Run(ctx context.Context, mgr *core.ModuleManager, _ string) error {
	c.rec.ctx = ctx
	var provider AdminProvider
	for _, p := range mgr.FindModules[AdminProvider]() {
		provider = p
	}
	if provider == nil {
		return ErrNotReady
	}
	_, err := provider.CreateAdmin(ctx, CreateAdminInput{Email: "event@example.com", Name: "Event", Password: "secret"})
	return err
}
func TestAdminEventSourceAndContext(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:events-test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatal(err)
	}
	dm, _ := data.New(db)
	rec := &eventRecorder{ch: make(chan event.Event, 4)}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	m, _ := New(testConfig())
	err = core.RunLattice(ctx, map[string]core.Module{"data": dm, "admin": m, "events": rec, "creator": &eventCreator{rec}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(50 * time.Millisecond)
	for {
		select {
		case ev := <-rec.ch:
			if ev.Type == "admin.created" {
				if ev.Source != "admin" {
					t.Fatalf("source=%q", ev.Source)
				}
				if _, ok := ev.Data.(AdminEventData); !ok {
					t.Fatalf("payload type=%T", ev.Data)
				}
				return
			}
		case <-deadline:
			t.Fatal("admin.created not published")
		}
	}
}

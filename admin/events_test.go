package admin

import (
	"context"
	"encoding/json"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/ezenki-hq/ezenki-lattice/event"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"strings"
	"sync"
	"testing"
	"time"
)

type eventRecorder struct {
	ch    chan event.Event
	once  sync.Once
	ready chan struct{}
	ctx   context.Context
}

func (r *eventRecorder) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	r.once.Do(func() { r.ctx = ctx; close(r.ready) })
	<-ctx.Done()
	return nil
}
func (r *eventRecorder) Publish(ctx context.Context, e event.Event) {
	<-r.ready
	if ctx != r.ctx {
		panic("context not propagated")
	}
	r.ch <- e
}

type eventCreator struct{ rec *eventRecorder }

func (c *eventCreator) Run(ctx context.Context, mgr *core.ModuleManager, _ string) error {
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
	rec := &eventRecorder{ch: make(chan event.Event, 4), ready: make(chan struct{})}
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

type directEventRecorder struct{ events []event.Event }

func (r *directEventRecorder) Publish(ctx context.Context, e event.Event) {
	r.events = append(r.events, e)
}
func TestFailedMutationDoesNotPublish(t *testing.T) {
	m := preparedAdmin(t)
	recorder := &directEventRecorder{}
	m.events = recorder
	m.key = "admin-instance"
	if _, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "unique@example.com", Name: "Safe", Password: "one"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "unique@example.com", Name: "Duplicate", Password: "two"}); err == nil {
		t.Fatal("duplicate admin creation succeeded")
	}
	if len(recorder.events) != 1 {
		t.Fatalf("events after failed mutation=%d", len(recorder.events))
	}
	event := recorder.events[0]
	if event.Source != "admin-instance" || event.Type != "admin.created" {
		t.Fatalf("event=%+v", event)
	}
	if _, ok := event.Data.(AdminEventData); !ok {
		t.Fatalf("payload type=%T", event.Data)
	}
}

func TestAdminEventTypesAndSensitiveData(t *testing.T) {
	m := preparedAdmin(t)
	rec := &directEventRecorder{}
	m.events = rec
	m.key = "admin"
	ctx := context.Background()
	a, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "events-full@example.com", Name: "Events", Password: "event-secret"})
	if err != nil {
		t.Fatal(err)
	}
	name := "Changed"
	m.UpdateAdmin(ctx, a.ID, UpdateAdminInput{Name: &name})
	m.ChangePassword(ctx, a.ID, "event-secret", "new-secret")
	m.ResetPassword(ctx, a.ID, "reset-secret")
	role, err := m.CreateRole(ctx, CreateRoleInput{Name: "events-role", Description: "role"})
	if err != nil {
		t.Fatal(err)
	}
	roleName := "events-role-updated"
	m.UpdateRole(ctx, role.ID, UpdateRoleInput{Name: &roleName})
	m.testInsertPermission("events.read")
	m.AssignRole(ctx, a.ID, role.ID)
	m.AssignPermission(ctx, role.ID, "events.read")
	m.HasPermission(ctx, a.ID, "events.read")
	m.RemovePermission(ctx, role.ID, "events.read")
	m.RemoveRole(ctx, a.ID, role.ID)
	m.DeleteRole(ctx, role.ID)
	m.GenerateToken(ctx, a.ID, TokenOptions{Payload: map[string]string{"credential": "jwt-secret"}})
	_, _ = m.Login(ctx, LoginInput{Email: a.Email, Password: "reset-secret"})
	_, _ = m.Login(ctx, LoginInput{Email: a.Email, Password: "wrong"})
	m.DeleteAdmin(ctx, a.ID)
	expected := map[string]bool{"admin.created": true, "admin.updated": true, "admin.password.changed": true, "admin.password.reset": true, "admin.role.created": true, "admin.role.updated": true, "admin.role.assigned": true, "admin.permission.assigned": true, "admin.permission.removed": true, "admin.role.removed": true, "admin.role.deleted": true, "admin.token.generated": true, "admin.login.succeeded": true, "admin.login.failed": true, "admin.deleted": true}
	seen := map[string]bool{}
	for _, item := range rec.events {
		seen[item.Type] = true
		encoded, err := json.Marshal(item.Data)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"event-secret", "new-secret", "reset-secret", "wrong", "jwt-secret"} {
			if strings.Contains(string(encoded), secret) {
				t.Fatalf("event %s leaked %q", item.Type, secret)
			}
		}
	}
	for kind := range expected {
		if !seen[kind] {
			t.Errorf("event %s not published", kind)
		}
	}
}

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/ezenki-hq/ezenki-lattice/event"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

type realEventListener struct {
	db      *gorm.DB
	results chan struct {
		event event.Event
		err   error
		mark  string
	}
}

func (*realEventListener) GetEventSources() []string { return []string{"admin"} }
func (l *realEventListener) HandleEvent(ctx context.Context, item event.Event) {
	if item.Type != "admin.created" {
		return
	}
	var count int64
	if data, ok := item.Data.(AdminEventData); ok {
		err := l.db.Model(&adminRecord{}).Where("id = ?", data.AdminID).Count(&count).Error
		if err == nil && count != 1 {
			err = errors.New("published admin was not visible after commit")
		}
		l.results <- struct {
			event event.Event
			err   error
			mark  string
		}{event: item, err: err, mark: ctx.Value(eventContextKey{}).(string)}
		return
	}
	l.results <- struct {
		event event.Event
		err   error
		mark  string
	}{event: item, err: errors.New("unexpected event payload"), mark: ""}
}
func (*realEventListener) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

type eventContextKey struct{}

func TestRealEventModuleDispatchesCommittedAdminEvent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "real-event.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatal(err)
	}
	dm, _ := data.New(db)
	listener := &realEventListener{db: db, results: make(chan struct {
		event event.Event
		err   error
		mark  string
	}, 4)}
	m, _ := New(testConfig())
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), eventContextKey{}, "caller-context"))
	latticeDone := make(chan error, 1)
	go func() {
		latticeDone <- core.RunLattice(ctx, map[string]core.Module{"data": dm, "admin": m, "events": event.New(), "listener": listener, "creator": &eventCreator{}})
	}()
	select {
	case result := <-listener.results:
		if result.err != nil || result.mark != "caller-context" || result.event.Source != "admin" || result.event.Type != "admin.created" {
			cancel()
			t.Fatalf("event result=%+v", result)
		}
	case err := <-latticeDone:
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		t.Fatal("Lattice stopped before the real Event listener received the event")
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("timed out waiting for real Event delivery")
	}
	cancel()
	if err := <-latticeDone; err != nil {
		t.Fatal(err)
	}
}

func TestBootstrapEventsAndOperationWithoutEventProvider(t *testing.T) {
	t.Run("bootstrap events", func(t *testing.T) {
		db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "bootstrap-events.sqlite")), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.AutoMigrate(Models()...); err != nil {
			t.Fatal(err)
		}
		dm, _ := data.New(db)
		recorder := &eventRecorder{ch: make(chan event.Event, 4), ready: make(chan struct{})}
		cfg := testConfig()
		cfg.InitialSuperAdmin = &InitialSuperAdminConfig{Email: "bootstrap-events@example.com", Name: "Bootstrap", Password: "secret"}
		m, _ := New(cfg)
		ctx, cancel := context.WithCancel(context.Background())
		latticeDone := make(chan error, 1)
		go func() {
			latticeDone <- core.RunLattice(ctx, map[string]core.Module{"data": dm, "admin": m, "events": recorder})
		}()
		want := map[string]bool{"admin.role.created": true, "admin.created": true, "admin.role.assigned": true}
		for len(want) > 0 {
			select {
			case item := <-recorder.ch:
				if item.Source != "admin" {
					t.Fatalf("bootstrap event source=%q", item.Source)
				}
				delete(want, item.Type)
			case err := <-latticeDone:
				cancel()
				if err != nil {
					t.Fatal(err)
				}
				t.Fatal("Lattice stopped before publishing bootstrap events")
			case <-time.After(5 * time.Second):
				cancel()
				t.Fatalf("missing bootstrap events: %v", want)
			}
		}
		cancel()
		if err := <-latticeDone; err != nil {
			t.Fatal(err)
		}
	})
	t.Run("no Event provider", func(t *testing.T) {
		m := preparedAdmin(t)
		ctx := context.Background()
		account, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "without-events@example.com", Name: "No Events", Password: "secret"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Login(ctx, LoginInput{Email: account.Email, Password: "secret"}); err != nil {
			t.Fatalf("login without Event provider: %v", err)
		}
		if _, err := m.GenerateToken(ctx, account.ID, TokenOptions{}); err != nil {
			t.Fatalf("token generation without Event provider: %v", err)
		}
	})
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

func TestContinuationPublishesLoginSuccessOnlyAfterCompletion(t *testing.T) {
	m := preparedAdmin(t)
	recorder := &directEventRecorder{}
	m.events = recorder
	ctx := context.Background()
	a, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "continuation-event@example.com", Name: "Continuation", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	m.steps = []stepRegistration{{key: "challenge", step: challengeStep{}}}
	m.fingerprint = "continuation-event"
	pending, err := m.Login(ctx, LoginInput{Email: a.Email, Password: "secret"})
	if err != nil || pending.Action == nil || pending.AccessToken != "" {
		t.Fatalf("pending authentication=%+v err=%v", pending, err)
	}
	for _, item := range recorder.events {
		if item.Type == "admin.login.succeeded" {
			t.Fatal("pending action published login success")
		}
	}
	completed, err := m.ContinueAuthentication(ctx, pending.Action.ContinuationToken, map[string]string{"code": "verified"})
	if err != nil || completed.AccessToken == "" {
		t.Fatalf("completed authentication=%+v err=%v", completed, err)
	}
	successes := 0
	for _, item := range recorder.events {
		if item.Type == "admin.login.succeeded" {
			successes++
			data, ok := item.Data.(AdminEventData)
			if !ok || data.AdminID != a.ID {
				t.Fatalf("login success payload=%T %+v", item.Data, item.Data)
			}
		}
	}
	if successes != 1 {
		t.Fatalf("login success events=%d, want one", successes)
	}
}

func TestUpdateEventsPublishAfterCommitEvenIfReturnReadFails(t *testing.T) {
	for _, test := range []struct {
		name      string
		table     string
		eventType string
		update    func(*module, context.Context, string) error
	}{
		{
			name:      "admin",
			table:     "admin_admins",
			eventType: "admin.updated",
			update: func(m *module, ctx context.Context, id string) error {
				name := "Updated"
				_, err := m.UpdateAdmin(ctx, id, UpdateAdminInput{Name: &name})
				return err
			},
		},
		{
			name:      "role",
			table:     "admin_roles",
			eventType: "admin.role.updated",
			update: func(m *module, ctx context.Context, id string) error {
				name := "Updated role"
				_, err := m.UpdateRole(ctx, id, UpdateRoleInput{Name: &name})
				return err
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := preparedAdmin(t)
			recorder := &directEventRecorder{}
			m.events = recorder
			ctx := context.Background()
			var id string
			if test.name == "admin" {
				admin, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "update-event@example.com", Name: "Original", Password: "secret"})
				if err != nil {
					t.Fatal(err)
				}
				id = admin.ID
			} else {
				role, err := m.CreateRole(ctx, CreateRoleInput{Name: "original-role"})
				if err != nil {
					t.Fatal(err)
				}
				id = role.ID
			}
			recorder.events = nil

			var failNextQuery atomic.Bool
			failNextQuery.Store(true)
			if err := m.db.Callback().Query().Before("gorm:query").Register("admin:test-fail-followup-read", func(tx *gorm.DB) {
				if tx.Statement.Table == test.table && failNextQuery.CompareAndSwap(true, false) {
					tx.AddError(errors.New("injected follow-up read failure"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			if err := test.update(m, ctx, id); err == nil {
				t.Fatal("expected follow-up read failure")
			}
			if failNextQuery.Load() {
				t.Fatal("failure callback did not intercept the follow-up read")
			}
			if len(recorder.events) != 1 || recorder.events[0].Type != test.eventType {
				t.Fatalf("events=%+v, want committed %s event", recorder.events, test.eventType)
			}
		})
	}
}

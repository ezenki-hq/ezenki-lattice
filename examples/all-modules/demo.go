package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	datadashboard "github.com/ezenki-hq/ezenki-lattice/data-dashboard"
	"github.com/ezenki-hq/ezenki-lattice/event"
	"github.com/ezenki-hq/ezenki-lattice/schedule"
	"github.com/ezenki-hq/ezenki-lattice/task"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Note struct {
	ID        uint    `gorm:"primaryKey"`
	SeedKey   *string `gorm:"uniqueIndex"`
	Message   string  `gorm:"type:text;not null"`
	CreatedAt time.Time
}

func (Note) DataDashboardMetadata() datadashboard.ModelMetadata {
	return datadashboard.ModelMetadata{DisplayName: "Notes", Description: "Example notes stored in PostgreSQL.", Group: "Example", RecordLabelField: "Message", TableFields: []string{"ID", "Message", "CreatedAt"}, SearchableFields: []string{"Message"}, Fields: map[string]datadashboard.FieldMetadata{"SeedKey": {ReadOnly: true}}}
}

type TaskRun struct {
	TaskID    int64 `gorm:"primaryKey"`
	Message   string
	CreatedAt time.Time
}

func (TaskRun) DataDashboardMetadata() datadashboard.ModelMetadata {
	return datadashboard.ModelMetadata{DisplayName: "Task runs", Description: "Completed scheduled tasks.", Group: "Example", RecordLabelField: "TaskID", TableFields: []string{"TaskID", "Message", "CreatedAt"}, Operations: &datadashboard.Operations{Read: true}}
}

type demoModule struct {
	lifetime  context.Context
	db        *gorm.DB
	store     data.Module
	schedule  schedule.Module
	events    event.EventProvider
	publisher *task.TaskPublisher
}

func newDemo(lifetime context.Context) *demoModule { return &demoModule{lifetime: lifetime} }

func (m *demoModule) Setup(ctx context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	stores := manager.FindModules[data.Module]()
	if len(stores) != 1 {
		return nil, fmt.Errorf("demo requires exactly one Data module")
	}
	schedules := manager.FindModules[schedule.Module]()
	if len(schedules) != 1 {
		return nil, fmt.Errorf("demo requires exactly one Schedule module")
	}
	events := manager.FindModules[event.EventProvider]()
	if len(events) != 1 {
		return nil, fmt.Errorf("demo requires exactly one Event module")
	}
	for key, provider := range stores {
		m.store = provider
		_ = key
	}
	for key, provider := range schedules {
		m.schedule = provider
		_ = key
	}
	for key, provider := range events {
		m.events = provider
		_ = key
	}
	m.db = m.store.GetDB()
	if err := m.store.AddModels(map[string]any{"example.notes": Note{}, "example.task-runs": data.ModelRegistration{Model: TaskRun{}, DashboardExcluded: false}}); err != nil {
		return nil, err
	}
	if err := m.schedule.RegisterInterval(10*time.Second, actionFunc{invoke: func() {
		if err := m.publishTick(); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("scheduled task publish failed: %v", err)
		}
	}}); err != nil {
		return nil, err
	}
	return []string{"data", "schedule", "event"}, ctx.Err()
}

func (m *demoModule) Initialize(ctx context.Context, _ *core.ModuleManager, _ string) error {
	return m.seed(ctx)
}

func (m *demoModule) seed(ctx context.Context) error {
	key := "welcome"
	note := Note{SeedKey: &key, Message: "Welcome to the Lattice all modules example."}
	return m.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "seed_key"}}, DoNothing: true}).Create(&note).Error
}

func (m *demoModule) RegisterTasks(publisher *task.TaskPublisher) { m.publisher = publisher }

func (m *demoModule) publishTick() error {
	ctx, cancel := context.WithTimeout(m.lifetime, 5*time.Second)
	defer cancel()
	if m.publisher == nil {
		return task.ErrNotReady
	}
	_, err := m.publisher.Publish(ctx, "demo.tick", map[string]string{"message": "Scheduled task completed"}, nil)
	return err
}

func (m *demoModule) ProcessTask(ctx context.Context, work task.Task) error {
	if work.Type != "demo.tick" {
		return fmt.Errorf("unsupported task type %q", work.Type)
	}
	var payload struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(work.Payload, &payload); err != nil {
		return fmt.Errorf("decode task: %w", err)
	}
	if payload.Message == "" {
		return errors.New("task message is required")
	}
	result := m.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "task_id"}}, DoNothing: true}).Create(&TaskRun{TaskID: work.ID, Message: payload.Message})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		m.events.Publish(ctx, event.Event{Source: "demo", Type: "demo.completed", Data: completion{TaskID: work.ID}, Timestamp: time.Now().UTC()})
	}
	return nil
}

func (m *demoModule) GetEndpointKeys() []string { return []string{"web"} }
func (m *demoModule) RegisterRoutes(_ huma.API, router chi.Router) {
	router.Get("/", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/admin/", http.StatusFound) })
}

type completion struct {
	TaskID int64 `json:"task_id"`
}
type completionListener struct{}

func (*completionListener) GetEventSources() []string { return []string{"demo"} }
func (*completionListener) HandleEvent(_ context.Context, e event.Event) {
	if e.Type == "demo.completed" {
		if done, ok := e.Data.(completion); ok {
			log.Printf("demo task completed task_id=%d", done.TaskID)
		}
	}
}

type actionFunc struct{ invoke func() }

func (a actionFunc) Invoke() { a.invoke() }

type recordingEvents struct {
	mu     sync.Mutex
	events []event.Event
}

func (r *recordingEvents) Publish(_ context.Context, e event.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

var _ core.SetupModule = (*demoModule)(nil)
var _ core.InitializeModule = (*demoModule)(nil)
var _ task.TaskProvider = (*demoModule)(nil)
var _ interface {
	GetEndpointKeys() []string
	RegisterRoutes(huma.API, chi.Router)
} = (*demoModule)(nil)

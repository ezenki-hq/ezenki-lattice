package main

import (
	"context"
	"os"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/task"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPublishTickCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	demo := newDemo(ctx)
	cancel()
	if err := demo.publishTick(); err == nil {
		t.Fatal("publishTick with a cancelled application context returned nil")
	}
}

func TestProcessTask(t *testing.T) {
	db := testDatabase(t)
	demo := newDemo(context.Background())
	demo.db = db
	demo.events = &recordingEvents{}
	if err := db.AutoMigrate(&TaskRun{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := demo.ProcessTask(ctx, task.Task{ID: 17, Type: "unknown"}); err == nil {
		t.Fatal("unknown task type was accepted")
	}
	work := task.Task{ID: 17, Type: "demo.tick", Payload: []byte(`{"message":"Scheduled task completed"}`)}
	if err := demo.ProcessTask(ctx, work); err != nil {
		t.Fatal(err)
	}
	if err := demo.ProcessTask(ctx, work); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&TaskRun{}).Where("task_id = ?", 17).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("TaskRun count = %d, err = %v; want 1, nil", count, err)
	}
	if got := len(demo.events.(*recordingEvents).events); got != 1 {
		t.Fatalf("completion event count = %d; want 1", got)
	}
	if err := demo.ProcessTask(ctx, task.Task{ID: 18, Type: "demo.tick", Payload: []byte("{")}); err == nil {
		t.Fatal("malformed task payload was accepted")
	}
}

func TestSeedPreservesEdits(t *testing.T) {
	db := testDatabase(t)
	if err := db.AutoMigrate(&Note{}); err != nil {
		t.Fatal(err)
	}
	demo := newDemo(context.Background())
	demo.db = db
	if err := demo.seed(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&Note{}).Where("seed_key = ?", "welcome").Update("message", "edited").Error; err != nil {
		t.Fatal(err)
	}
	if err := demo.seed(context.Background()); err != nil {
		t.Fatal(err)
	}
	var note Note
	if err := db.Where("seed_key = ?", "welcome").First(&note).Error; err != nil || note.Message != "edited" {
		t.Fatalf("welcome note = %#v, err = %v; want preserved edit", note, err)
	}
	var count int64
	if err := db.Model(&Note{}).Where("seed_key = ?", "welcome").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("welcome seed count = %d, err = %v; want 1, nil", count, err)
	}
}

func testDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("LATTICE_EXAMPLE_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set LATTICE_EXAMPLE_POSTGRES_URL to run PostgreSQL integration test")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if raw, err := db.DB(); err == nil {
			_ = raw.Close()
		}
	})
	return db
}

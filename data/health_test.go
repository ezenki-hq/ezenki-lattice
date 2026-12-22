package data

import (
	"context"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestHealthCheckPingsConfiguredDatabase(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/health.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mod, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := mod.(*module).HealthCheck(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestHealthCheckClosedDatabase(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/health.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mod, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	if err := mod.(*module).HealthCheck(context.Background()); err == nil {
		t.Fatal("closed database reported healthy")
	}
}

func TestHealthCheckCanceledContext(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/health.sqlite"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mod, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := mod.(*module).HealthCheck(ctx); err == nil {
		t.Fatal("canceled context reported healthy")
	}
}

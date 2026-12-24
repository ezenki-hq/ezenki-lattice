package task

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const crashHelperEnv = "LATTICE_TASK_CRASH_HELPER"

func TestTaskCrashWorker(t *testing.T) {
	if os.Getenv(crashHelperEnv) != "1" {
		return
	}
	db, err := gorm.Open(sqlite.Open(os.Getenv("LATTICE_TASK_CRASH_DB")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := normalizeConfig(Config{LeaseDuration: 100 * time.Millisecond, HeartbeatInterval: 20 * time.Millisecond})
	store, _ := newTaskStore(db, cfg)
	if rows, err := store.claim(context.Background(), []string{"crash-owner"}, 1); err != nil || len(rows) != 1 {
		t.Fatalf("child claim=%+v err=%v", rows, err)
	}
	if err := os.WriteFile(os.Getenv("LATTICE_TASK_CRASH_MARKER"), []byte("claimed"), 0600); err != nil {
		t.Fatal(err)
	}
	select {}
}

func TestProcessCrashRecoversExpiredTask(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crash.sqlite")
	dsn := "file:" + path + "?_busy_timeout=5000&_journal_mode=WAL"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&taskRecord{}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := normalizeConfig(Config{LeaseDuration: 100 * time.Millisecond, HeartbeatInterval: 20 * time.Millisecond})
	store, _ := newTaskStore(db, cfg)
	if _, err = store.insert(context.Background(), "crash-owner", "send", json.RawMessage(`null`), TaskOptions{MaxAttempts: 2, Priority: 1}); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "claimed")
	cmd := exec.Command(os.Args[0], "-test.run=^TestTaskCrashWorker$")
	cmd.Env = append(os.Environ(), crashHelperEnv+"=1", "LATTICE_TASK_CRASH_DB="+dsn, "LATTICE_TASK_CRASH_MARKER="+marker)
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err = os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatal("child did not claim task")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err = cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err = cmd.Wait(); err == nil {
		t.Fatal("crashed child unexpectedly exited successfully")
	}
	ctx := context.Background()
	expiryDeadline := time.Now().Add(5 * time.Second)
	for {
		var record taskRecord
		if err = db.Where("module = ?", "crash-owner").First(&record).Error; err != nil {
			t.Fatal(err)
		}
		databaseNow, clockErr := data.DatabaseTime(ctx, db)
		if clockErr != nil {
			t.Fatal(clockErr)
		}
		if record.LeaseExpiresAt == nil {
			t.Fatalf("crashed task has no lease expiry: %+v", record)
		}
		if !record.LeaseExpiresAt.After(databaseNow) {
			break
		}
		if time.Now().After(expiryDeadline) {
			t.Fatalf("task lease did not expire: lease_expires_at=%s database_now=%s", record.LeaseExpiresAt.Format(time.RFC3339Nano), databaseNow.Format(time.RFC3339Nano))
		}
		time.Sleep(10 * time.Millisecond)
	}
	n, err := store.recoverExpired(ctx, []string{"crash-owner"}, 10)
	if err != nil || n != 1 {
		var current taskRecord
		_ = db.Where("module = ?", "crash-owner").First(&current).Error
		t.Fatalf("recovered=%d err=%v task=%+v", n, err, current)
	}
	var record taskRecord
	if err = db.Where("module = ?", "crash-owner").First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.Status != taskPending || record.Attempts != 1 || record.RetryCount != 0 || record.LastError != "execution lease expired" {
		t.Fatalf("crash recovery state=%+v", record)
	}
}

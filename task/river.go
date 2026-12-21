package task

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/riverdriver/riversqlite"
	"github.com/riverqueue/river/rivermigrate"
	"gorm.io/gorm"
)

type taskArgs struct {
	Module  string          `json:"module"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

func (taskArgs) Kind() string { return "lattice_task" }

type taskWorker struct {
	river.WorkerDefaults[taskArgs]
	providers map[string]TaskProvider
}

func (w *taskWorker) Work(ctx context.Context, job *river.Job[taskArgs]) error {
	return w.process(ctx, job)
}
func (w *taskWorker) process(ctx context.Context, job *river.Job[taskArgs]) error {
	if job == nil || strings.TrimSpace(job.Args.Type) == "" || !json.Valid(job.Args.Payload) {
		return fmt.Errorf("invalid task envelope")
	}
	provider, ok := w.providers[job.Args.Module]
	if !ok {
		return fmt.Errorf("task owner module %q is not registered", job.Args.Module)
	}
	if job.Queue != queueName(job.Args.Module) {
		return fmt.Errorf("task queue does not match owner module %q", job.Args.Module)
	}
	return provider.ProcessTask(ctx, Task{ID: job.ID, Module: job.Args.Module, Type: job.Args.Type, Payload: append(json.RawMessage(nil), job.Args.Payload...)})
}
func queueName(moduleKey string) string {
	sum := sha256.Sum256([]byte(moduleKey))
	return "task_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:]))
}

func newRiverClient(ctx context.Context, db *gorm.DB, providers map[string]TaskProvider, config Config) (*river.Client[*sql.Tx], *rivermigrate.Migrator[*sql.Tx], error) {
	if db == nil || db.Dialector == nil {
		return nil, nil, fmt.Errorf("task requires a configured Data database")
	}
	pool, err := db.DB()
	if err != nil {
		return nil, nil, fmt.Errorf("get Data SQL pool: %w", err)
	}
	if err := pool.PingContext(ctx); err != nil {
		return nil, nil, fmt.Errorf("ping Data SQL pool: %w", err)
	}
	return buildRiverClient(pool, db.Dialector.Name(), providers, config)
}

func buildRiverClient(pool *sql.DB, dialect string, providers map[string]TaskProvider, config Config) (*river.Client[*sql.Tx], *rivermigrate.Migrator[*sql.Tx], error) {
	var driver riverdriver.Driver[*sql.Tx]
	switch dialect {
	case "postgres":
		driver = riverdatabasesql.New(pool)
	case "sqlite":
		driver = riversqlite.New(pool)
	default:
		return nil, nil, fmt.Errorf("unsupported Data dialect %q", dialect)
	}
	migrator, err := rivermigrate.New(driver, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("create River migrator: %w", err)
	}
	workers := river.NewWorkers()
	river.AddWorker(workers, &taskWorker{providers: providers})
	cfg := &river.Config{Workers: workers, PollOnly: dialect == "postgres", SoftStopTimeout: config.ShutdownTimeout}
	if config.Listen && len(providers) > 0 {
		cfg.Queues = make(map[string]river.QueueConfig, len(providers))
		for key := range providers {
			cfg.Queues[queueName(key)] = river.QueueConfig{MaxWorkers: 100}
		}
	}
	client, err := river.NewClient(driver, cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("create River client: %w", err)
	}
	return client, migrator, nil
}

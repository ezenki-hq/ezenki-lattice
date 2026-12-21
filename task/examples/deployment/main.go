package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/ezenki-hq/ezenki-lattice/task"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type roleSettings struct {
	listen   bool
	strategy string
	ownerKey string
}

func settingsForRole(role string) (roleSettings, error) {
	switch role {
	case "single":
		return roleSettings{true, "standard", "orders"}, nil
	case "initialize":
		return roleSettings{false, "initialize", "orders"}, nil
	case "publisher":
		return roleSettings{false, "run", "orders"}, nil
	case "executor":
		return roleSettings{true, "run", "orders"}, nil
	default:
		return roleSettings{}, fmt.Errorf("invalid role %q", role)
	}
}
func openDatabase(kind, dsn string) (*gorm.DB, error) {
	switch kind {
	case "sqlite":
		if dsn == "" {
			dsn = "file:tasks.sqlite?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
		}
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		if err == nil {
			pool, e := db.DB()
			if e != nil {
				return nil, e
			}
			pool.SetMaxOpenConns(1)
		}
		return db, err
	case "postgres":
		if dsn == "" {
			return nil, fmt.Errorf("PostgreSQL DSN is required")
		}
		return gorm.Open(postgres.Open(dsn), &gorm.Config{})
	default:
		return nil, fmt.Errorf("invalid database %q", kind)
	}
}

type ordersModule struct {
	publisher *task.TaskPublisher
	async     bool
	submit    bool
}

func (o *ordersModule) RegisterTasks(p *task.TaskPublisher) { o.publisher = p }
func (o *ordersModule) Submit(ctx context.Context, orderID string) error {
	payload := struct {
		OrderID string `json:"order_id"`
	}{orderID}
	if o.async {
		if err := o.publisher.PublishAsync(ctx, "order.created", payload, nil); err != nil {
			return err
		}
		log.Printf("accepted order task into local publishing channel")
		return nil
	}
	id, err := o.publisher.Publish(ctx, "order.created", payload, nil)
	if err == nil {
		log.Printf("persisted order task id=%d", id)
	}
	return err
}
func (*ordersModule) ProcessTask(_ context.Context, t task.Task) error {
	var payload struct {
		OrderID string `json:"order_id"`
	}
	if err := json.Unmarshal(t.Payload, &payload); err != nil {
		return err
	}
	log.Printf("process order module=%s id=%d order=%s", t.Module, t.ID, payload.OrderID)
	return nil
}
func (o *ordersModule) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	if o.publisher == nil {
		return fmt.Errorf("publisher not assigned")
	}
	if o.submit {
		if err := o.Submit(ctx, "example-order"); err != nil {
			return err
		}
	}
	<-ctx.Done()
	return nil
}
func main() {
	role := flag.String("role", "single", "single|initialize|publisher|executor")
	database := flag.String("database", "sqlite", "sqlite|postgres")
	dsn := flag.String("dsn", "", "database connection string")
	async := flag.Bool("async", false, "use fire-and-forget publishing in publisher role")
	flag.Parse()
	settings, err := settingsForRole(*role)
	if err != nil {
		log.Fatal(err)
	}
	db, err := openDatabase(*database, *dsn)
	if err != nil {
		log.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	store, err := data.New(db)
	if err != nil {
		log.Fatal(err)
	}
	taskModule, err := task.New(task.Config{Listen: settings.listen})
	if err != nil {
		log.Fatal(err)
	}
	modules := map[string]core.Module{"data": store, "task": taskModule}
	if *role != "initialize" {
		owner := &ordersModule{async: *async, submit: *role == "publisher" || *role == "single"}
		modules[settings.ownerKey] = owner
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch settings.strategy {
	case "initialize":
		err = core.RunLattice(ctx, modules, core.InitializeOnlyStrategy)
	case "run":
		err = core.RunLattice(ctx, modules, core.RunOnlyStrategy)
	default:
		err = core.RunLattice(ctx, modules)
	}
	if err != nil {
		log.Fatal(err)
	}
}

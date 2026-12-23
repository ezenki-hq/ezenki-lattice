package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/data"
	datadashboard "github.com/ezenki-hq/ezenki-lattice/data-dashboard"
	"github.com/ezenki-hq/ezenki-lattice/event"
	"github.com/ezenki-hq/ezenki-lattice/health"
	healthdashboard "github.com/ezenki-hq/ezenki-lattice/health-dashboard"
	healthhttp "github.com/ezenki-hq/ezenki-lattice/health-http"
	latticehttp "github.com/ezenki-hq/ezenki-lattice/http"
	"github.com/ezenki-hq/ezenki-lattice/schedule"
	"github.com/ezenki-hq/ezenki-lattice/task"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func run(ctx context.Context) error {
	required := []string{"LATTICE_DATABASE_URL", "LATTICE_ADMIN_EMAIL", "LATTICE_ADMIN_PASSWORD", "LATTICE_JWT_SECRET", "LATTICE_CSRF_KEY", "LATTICE_DATA_DASHBOARD_KEY"}
	values := make(map[string]string, len(required))
	for _, key := range required {
		values[key] = os.Getenv(key)
		if strings.TrimSpace(values[key]) == "" {
			return fmt.Errorf("%s must be set", key)
		}
	}
	db, err := gorm.Open(postgres.Open(values["LATTICE_DATABASE_URL"]), &gorm.Config{})
	if err != nil {
		return fmt.Errorf("open PostgreSQL: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get PostgreSQL pool: %w", err)
	}
	sqlDB.SetMaxOpenConns(10)
	defer sqlDB.Close()

	store, err := data.New(db)
	if err != nil {
		return err
	}
	jobs, err := task.New(task.Config{Listen: true, MaxConcurrentTasks: 2, ShutdownTimeout: 10 * time.Second})
	if err != nil {
		return err
	}
	portal, err := dashboard.New(dashboard.Config{BasePath: "/admin", EndpointKeys: []string{"web"}, ApplicationName: "Lattice Example", CSRFKey: []byte(values["LATTICE_CSRF_KEY"]), InsecureCookies: true})
	if err != nil {
		return err
	}
	explorer, err := datadashboard.New(datadashboard.Config{DataModuleKey: "data", RecordKeySecret: []byte(values["LATTICE_DATA_DASHBOARD_KEY"])})
	if err != nil {
		return err
	}
	checkModule, err := health.New(health.Config{Timeout: 2 * time.Second})
	if err != nil {
		return err
	}
	checkRoutes, err := healthhttp.New(healthhttp.Config{EndpointKeys: []string{"web"}, EnableModuleEndpoint: true})
	if err != nil {
		return err
	}
	checkUI, err := healthdashboard.New(healthdashboard.Config{})
	if err != nil {
		return err
	}
	admins, err := admin.New(admin.Config{InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: values["LATTICE_ADMIN_EMAIL"], Name: "Example Administrator", Password: values["LATTICE_ADMIN_PASSWORD"]}, JWTSigningSecret: []byte(values["LATTICE_JWT_SECRET"]), JWTIssuer: "lattice-all-modules-example", AccessTokenLifetime: 30 * time.Minute, AuthenticationAttemptExpiration: 5 * time.Minute})
	if err != nil {
		return err
	}
	demo := newDemo(ctx)
	modules := map[string]core.Module{
		"data": store, "http": latticehttp.New(latticehttp.Config{Endpoints: map[string]string{"web": "0.0.0.0:8080"}, Listeners: map[string]latticehttp.ListenerConfig{"0.0.0.0:8080": {ReadHeaderTimeout: 5 * time.Second, ShutdownTimeout: 10 * time.Second}}}),
		"task": jobs, "schedule": schedule.New(), "event": event.New(), "admin": admins, "dashboard": portal, "data-dashboard": explorer,
		"health": checkModule, "health-http": checkRoutes, "health-dashboard": checkUI, "demo": demo, "demo-events": &completionListener{},
	}
	return core.RunLattice(ctx, modules)
}

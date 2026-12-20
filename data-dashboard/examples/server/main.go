// Command server runs the documented Data Dashboard example.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/data"
	datadashboard "github.com/ezenki-hq/ezenki-lattice/data-dashboard"
	"github.com/ezenki-hq/ezenki-lattice/data-dashboard/examples/models"
	latticehttp "github.com/ezenki-hq/ezenki-lattice/http"
	"github.com/go-chi/chi/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8080", "HTTP listener address (loopback by default)")
	insecure := flag.Bool("dev-http", false, "allow non-Secure cookies for local HTTP development")
	flag.Parse()
	for _, key := range []string{"LATTICE_ADMIN_EMAIL", "LATTICE_ADMIN_PASSWORD", "LATTICE_JWT_SECRET", "LATTICE_CSRF_KEY"} {
		if strings.TrimSpace(os.Getenv(key)) == "" {
			log.Fatalf("%s must be set", key)
		}
	}
	secret, csrfKey := []byte(os.Getenv("LATTICE_JWT_SECRET")), []byte(os.Getenv("LATTICE_CSRF_KEY"))
	if len(secret) < 32 {
		log.Fatal("LATTICE_JWT_SECRET must contain at least 32 bytes")
	}
	if len(csrfKey) != 32 {
		log.Fatal("LATTICE_CSRF_KEY must contain exactly 32 bytes")
	}
	lifetime := 30 * time.Minute
	if configured := os.Getenv("LATTICE_ACCESS_TOKEN_LIFETIME"); configured != "" {
		var err error
		lifetime, err = time.ParseDuration(configured)
		if err != nil || lifetime < time.Second {
			log.Fatal("LATTICE_ACCESS_TOKEN_LIFETIME must be a duration of at least one second")
		}
	}
	db, err := gorm.Open(sqlite.Open("lattice-data-dashboard-example.db?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		log.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatal(err)
	}
	defer sqlDB.Close()
	if err := db.AutoMigrate(append(admin.Models(), models.Models()...)...); err != nil {
		log.Fatalf("migrate example models: %v", err)
	}
	if err := seed(db); err != nil {
		log.Fatalf("seed example records: %v", err)
	}
	store, err := data.New(db)
	if err != nil {
		log.Fatal(err)
	}
	admins, err := admin.New(admin.Config{InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: os.Getenv("LATTICE_ADMIN_EMAIL"), Name: "Example Administrator", Password: os.Getenv("LATTICE_ADMIN_PASSWORD")}, JWTSigningSecret: secret, JWTIssuer: "lattice-data-dashboard-example", AccessTokenLifetime: lifetime, AuthenticationAttemptExpiration: 10 * time.Minute})
	if err != nil {
		log.Fatal(err)
	}
	dash, err := dashboard.New(dashboard.Config{BasePath: "/ops/lattice", EndpointKeys: []string{"admin-ui"}, ApplicationName: "Ezenki Lattice Example", CSRFKey: csrfKey, InsecureCookies: *insecure})
	if err != nil {
		log.Fatal(err)
	}
	explorer, err := datadashboard.New(datadashboard.Config{DataModuleKey: "data", RecordKeySecret: []byte(os.Getenv("LATTICE_DATA_DASHBOARD_KEY"))})
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	modules := map[string]core.Module{
		"data": store, "examples": models.NewModule(), "example-renderers": models.NewRendererModule(), "admin": admins,
		"data-dashboard": explorer, "dashboard": dash,
		"http":   latticehttp.New(latticehttp.Config{Endpoints: map[string]string{"admin-ui": *listen}, Listeners: map[string]latticehttp.ListenerConfig{*listen: {ReadHeaderTimeout: 5 * time.Second, ShutdownTimeout: 10 * time.Second}}}),
		"health": healthModule{},
	}
	if err := core.RunLattice(ctx, modules); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}

func seed(db *gorm.DB) error {
	var count int64
	if err := db.Model(&models.Product{}).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return nil
	}
	categories := []models.Category{{Name: "Lattice devices"}, {Name: "Accessories"}, {Name: "Software"}}
	if err := db.Create(&categories).Error; err != nil {
		return err
	}
	products := []models.Product{
		{Name: "Lattice Node 8", SKU: "LAT-N8", Description: "Compact edge compute node", PriceCents: 18900, Active: true, CategoryID: &categories[0].ID},
		{Name: "Lattice Node 16", SKU: "LAT-N16", Description: "High capacity edge compute node", PriceCents: 32900, Active: true, CategoryID: &categories[0].ID},
		{Name: "Quiet cooling kit", SKU: "ACC-QCK", Description: "Low noise replacement fan", PriceCents: 4900, Active: true, CategoryID: &categories[1].ID},
		{Name: "Rack mounting kit", SKU: "ACC-RMK", Description: "Rack hardware for Lattice nodes", PriceCents: 6900, Active: true, CategoryID: &categories[1].ID},
		{Name: "Lattice Monitor", SKU: "SW-MON", Description: "Service health dashboard licence", PriceCents: 12000, Active: true, CategoryID: &categories[2].ID},
		{Name: "Backup Scheduler", SKU: "SW-BKP", Description: "Scheduled backup service", PriceCents: 8500, Active: false, CategoryID: &categories[2].ID},
		{Name: "Spare power supply", SKU: "LAT-PSU", Description: "Replacement power supply", PriceCents: 7400, Active: true, CategoryID: &categories[0].ID},
		{Name: "Console cable", SKU: "ACC-CBL", Description: "USB console cable", PriceCents: 1600, Active: true, CategoryID: &categories[1].ID},
		{Name: "Optical uplink", SKU: "LAT-OPT", Description: "Dual port optical adapter", PriceCents: 15900, Active: true, CategoryID: &categories[0].ID},
		{Name: "Support renewal", SKU: "SW-SUP", Description: "Annual support renewal", PriceCents: 9900, Active: true, CategoryID: &categories[2].ID},
		{Name: "Desktop stand", SKU: "ACC-STD", Description: "Stable desktop stand", PriceCents: 2900, Active: true, CategoryID: &categories[1].ID},
		{Name: "Lattice Node 4", SKU: "LAT-N4", Description: "Entry edge compute node", PriceCents: 12900, Active: true, CategoryID: &categories[0].ID},
	}
	if err := db.Create(&products).Error; err != nil {
		return err
	}
	if err := db.Create(&[]models.Order{{Number: "ORD-1041", Status: "paid", CreatedAt: "2026-12-01"}, {Number: "ORD-1042", Status: "pending", CreatedAt: "2026-12-03"}, {Number: "ORD-1043", Status: "shipped", CreatedAt: "2026-12-05"}}).Error; err != nil {
		return err
	}
	if err := db.Create(&[]models.Page{{Slug: "welcome", Title: "Welcome to Lattice", Body: "A modular Go application framework.", Published: true, Metadata: `{"section":"home"}`}, {Slug: "status", Title: "Service status", Body: "All example services are operating.", Metadata: `{"section":"support"}`}}).Error; err != nil {
		return err
	}
	if err := db.Create(&[]models.APIConnection{{Name: "Primary service", Endpoint: "https://service.example.test/api", Token: "dashboard-server-only-sample-token-do-not-expose", Enabled: true, CreatedAt: "2026-12-01"}, {Name: "Metrics collector", Endpoint: "https://metrics.example.test/v1", Token: "another-private-sample-token", Enabled: true, CreatedAt: "2026-11-20"}}).Error; err != nil {
		return err
	}
	if err := db.Create(&[]models.AuditEvent{{Action: "product.created", Actor: "ops@example.test", Detail: "Created seed product", CreatedAt: "2026-12-01"}, {Action: "page.published", Actor: "editor@example.test", Detail: "Published welcome page", CreatedAt: "2026-12-02"}}).Error; err != nil {
		return err
	}
	return db.Create(&[]models.RegionalCode{{Region: "us-west", Code: "primary", Label: "West primary"}, {Region: "eu-central", Code: "backup", Label: "Central backup"}}).Error
}

type healthModule struct{}

func (healthModule) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (healthModule) GetEndpointKeys() []string { return []string{"admin-ui"} }
func (healthModule) RegisterRoutes(_ huma.API, r chi.Router) {
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
}

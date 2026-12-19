// Command server runs the documented Lattice dashboard example.
package main

import (
	"context"
	"flag"
	"fmt"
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
	"github.com/ezenki-hq/ezenki-lattice/dashboard/examples/components"
	"github.com/ezenki-hq/ezenki-lattice/data"
	latticehttp "github.com/ezenki-hq/ezenki-lattice/http"
	"github.com/go-chi/chi/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8080", "HTTP listener address (loopback by default)")
	insecure := flag.Bool("dev-http", false, "allow non-Secure cookies for explicitly local HTTP development")
	flag.Parse()
	var err error
	for _, key := range []string{"LATTICE_ADMIN_EMAIL", "LATTICE_ADMIN_PASSWORD", "LATTICE_JWT_SECRET", "LATTICE_CSRF_KEY"} {
		if strings.TrimSpace(os.Getenv(key)) == "" {
			log.Fatalf("%s must be set", key)
		}
	}
	secret := []byte(os.Getenv("LATTICE_JWT_SECRET"))
	csrfKey := []byte(os.Getenv("LATTICE_CSRF_KEY"))
	lifetime := 30 * time.Minute
	if configured := os.Getenv("LATTICE_ACCESS_TOKEN_LIFETIME"); configured != "" {
		lifetime, err = time.ParseDuration(configured)
		if err != nil || lifetime < time.Second {
			log.Fatal("LATTICE_ACCESS_TOKEN_LIFETIME must be a duration of at least one second")
		}
	}
	if len(csrfKey) != 32 {
		log.Fatal("LATTICE_CSRF_KEY must contain exactly 32 bytes")
	}
	if len(secret) < 32 {
		log.Fatal("LATTICE_JWT_SECRET must contain at least 32 bytes")
	}

	db, err := gorm.Open(sqlite.Open("lattice-dashboard-example.db"), &gorm.Config{})
	if err != nil {
		log.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatal(err)
	}
	defer sqlDB.Close()
	if err := migrate(db); err != nil {
		log.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		log.Fatal(err)
	}
	admins, err := admin.New(admin.Config{
		InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: os.Getenv("LATTICE_ADMIN_EMAIL"), Name: "Example Administrator", Password: os.Getenv("LATTICE_ADMIN_PASSWORD")},
		JWTSigningSecret:  secret, JWTIssuer: "lattice-dashboard-example", AccessTokenLifetime: lifetime, AuthenticationAttemptExpiration: 10 * time.Minute,
	})
	if err != nil {
		log.Fatal(err)
	}
	componentModule := components.New()
	dash, err := dashboard.New(dashboard.Config{BasePath: "/ops/lattice", EndpointKeys: []string{"admin-ui"}, ApplicationName: "Ezenki Lattice Example", CSRFKey: csrfKey, InsecureCookies: *insecure})
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	modules := map[string]core.Module{
		"data": store, "admin": admins, "third-party": componentModule, "dashboard": dash,
		"http":   latticehttp.New(latticehttp.Config{Endpoints: map[string]string{"admin-ui": *listen}, Listeners: map[string]latticehttp.ListenerConfig{*listen: {ReadHeaderTimeout: 5 * time.Second, ShutdownTimeout: 10 * time.Second}}}),
		"health": healthModule{},
	}
	if err := core.RunLattice(ctx, modules); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}

func migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(admin.Models()...); err != nil {
		return fmt.Errorf("migrate Admin models: %w", err)
	}
	return nil
}

// healthModule exposes a minimal readiness endpoint on every HTTP listener.
type healthModule struct{}

func (healthModule) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (healthModule) GetEndpointKeys() []string { return []string{"admin-ui"} }
func (healthModule) RegisterRoutes(_ huma.API, r chi.Router) {
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
}

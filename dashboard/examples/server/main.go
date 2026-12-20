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
	mode := flag.String("mode", "standard", "Lattice mode: standard, initialize-only, or run-only")
	insecure := flag.Bool("dev-http", false, "allow non-Secure cookies for explicitly local HTTP development")
	flag.Parse()
	var err error
	strategy, err := selectStrategy(*mode)
	if err != nil {
		log.Fatal(err)
	}
	for _, key := range []string{"LATTICE_JWT_SECRET", "LATTICE_CSRF_KEY"} {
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
	store, err := data.New(db)
	if err != nil {
		log.Fatal(err)
	}
	adminConfig := admin.Config{
		JWTSigningSecret: secret, JWTIssuer: "lattice-dashboard-example", AccessTokenLifetime: lifetime, AuthenticationAttemptExpiration: 10 * time.Minute,
	}
	if os.Getenv("LATTICE_ADMIN_EMAIL") != "" || os.Getenv("LATTICE_ADMIN_PASSWORD") != "" {
		if os.Getenv("LATTICE_ADMIN_EMAIL") == "" || os.Getenv("LATTICE_ADMIN_PASSWORD") == "" {
			log.Fatal("LATTICE_ADMIN_EMAIL and LATTICE_ADMIN_PASSWORD must be set together")
		}
		adminConfig.InitialSuperAdmin = &admin.InitialSuperAdminConfig{Email: os.Getenv("LATTICE_ADMIN_EMAIL"), Name: "Example Administrator", Password: os.Getenv("LATTICE_ADMIN_PASSWORD")}
	} else if *mode != "run-only" {
		log.Fatal("LATTICE_ADMIN_EMAIL and LATTICE_ADMIN_PASSWORD are required for initialization")
	}
	admins, err := admin.New(adminConfig)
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
	if err := core.RunLattice(ctx, modules, strategy); err != nil {
		log.Fatal(err)
	}
}

func selectStrategy(mode string) (core.RunStrategy, error) {
	switch mode {
	case "standard":
		return core.StandardStrategy, nil
	case "initialize-only":
		return core.InitializeOnlyStrategy, nil
	case "run-only":
		return core.RunOnlyStrategy, nil
	default:
		return nil, fmt.Errorf("unknown mode %q", mode)
	}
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

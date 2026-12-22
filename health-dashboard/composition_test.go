package healthdashboard

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/dashboard"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/ezenki-hq/ezenki-lattice/health"
	healthhttp "github.com/ezenki-hq/ezenki-lattice/health-http"
	latticehttp "github.com/ezenki-hq/ezenki-lattice/http"
	"github.com/ezenki-hq/ezenki-lattice/task"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestHealthCompositionInitializeOnly(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "composition.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := admin.New(admin.Config{
		JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "health-composition",
		AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute,
		InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: "root@example.test", Name: "Root", Password: "correct horse battery staple"},
	})
	if err != nil {
		t.Fatal(err)
	}
	portal, err := dashboard.New(dashboard.Config{BasePath: "/admin", CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	checks, err := health.New(health.Config{})
	if err != nil {
		t.Fatal(err)
	}
	work, err := task.New(task.Config{})
	if err != nil {
		t.Fatal(err)
	}
	api, err := healthhttp.New(healthhttp.Config{EnableModuleEndpoint: true})
	if err != nil {
		t.Fatal(err)
	}
	ui, err := New(Config{PermissionNamespace: "ops-health"})
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]core.Module{
		"db-main": store, "admin-main": identity, "admin-ui": portal,
		"health-local": checks, "task-worker": work, "http-api": latticehttp.New(latticehttp.Config{DefaultHost: "127.0.0.1", DefaultPort: 0}),
		"health-api": api, "ops-health": ui,
	}
	if err := core.RunLattice(context.Background(), modules, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	want := []string{"admin-main", "admin-ui", "db-main", "http-api", "task-worker"}
	got := checks.List()
	if len(got) != len(want) {
		t.Fatalf("registered health modules = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("registered health modules = %v, want %v", got, want)
		}
	}
	if permissions := ui.GetAdminPermissionDefinitions(); len(permissions) != 2 || permissions[0].Key != "ops-health.read" || permissions[1].Key != "ops-health.run" {
		t.Fatalf("permission definitions = %+v", permissions)
	}
	results := checks.CheckAll(context.Background())
	for _, key := range []string{"db-main", "admin-main", "admin-ui"} {
		if result := results[key]; result.Error != nil {
			t.Errorf("%s should be healthy after initialization: %v", key, result.Error)
		}
	}
	for _, key := range []string{"task-worker", "http-api"} {
		if result := results[key]; result.Error == nil {
			t.Errorf("%s should remain unhealthy without Run: %+v", key, result)
		}
	}
	if _, err := db.DB(); err != nil {
		t.Fatal(err)
	}
}

func TestHealthCompositionRunOnlyAndStandard(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "runtime-composition.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	// Prepare schema and the protected Admin role before RunOnly, which must
	// start runtime services without running migrations or initialization.
	if err := core.RunLattice(context.Background(), composeModules(t, db, 0), core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	port := availablePort(t)
	modules := composeModules(t, db, port)
	checks := modules["health-local"].(health.HealthCheckProvider)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- core.RunLattice(ctx, modules, core.RunOnlyStrategy) }()
	joined := false
	defer func() {
		cancel()
		if !joined {
			<-done
		}
	}()
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if time.Now().After(deadline) {
			cancel()
			<-done
			joined = true
			t.Fatal("RunOnly composition did not become healthy")
		}
		response, requestErr := client.Get(baseURL + "/health")
		if requestErr == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				break
			}
		}
		select {
		case err := <-done:
			joined = true
			cancel()
			t.Fatalf("RunOnly composition exited before readiness: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	for _, result := range checks.CheckAll(context.Background()) {
		if result.Error != nil {
			cancel()
			<-done
			joined = true
			t.Fatalf("RunOnly native check failed: %v", result.Error)
		}
	}
	response, err := client.Get(baseURL + "/health/task-worker")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("single-module health status = %d", response.StatusCode)
	}
	cancel()
	runErr := <-done
	joined = true
	if runErr != nil {
		t.Fatal(runErr)
	}
	if result, err := checks.Check(context.Background(), "task-worker"); err != nil || result.Error == nil {
		t.Fatal("Task remained healthy after RunOnly shutdown")
	}

	standardPort := availablePort(t)
	standardModules := composeModules(t, db, standardPort)
	standardChecks := standardModules["health-local"].(health.HealthCheckProvider)
	standardCtx, stopStandard := context.WithCancel(context.Background())
	standardDone := make(chan error, 1)
	go func() { standardDone <- core.RunLattice(standardCtx, standardModules) }()
	standardJoined := false
	defer func() {
		stopStandard()
		if !standardJoined {
			<-standardDone
		}
	}()
	standardURL := fmt.Sprintf("http://127.0.0.1:%d/health", standardPort)
	standardClient := &http.Client{Timeout: 2 * time.Second}
	deadline = time.Now().Add(10 * time.Second)
	for {
		if time.Now().After(deadline) {
			stopStandard()
			<-standardDone
			standardJoined = true
			t.Fatal("Standard composition did not become healthy")
		}
		response, requestErr := standardClient.Get(standardURL)
		if requestErr == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				break
			}
		}
		select {
		case err := <-standardDone:
			standardJoined = true
			stopStandard()
			t.Fatalf("Standard composition exited before readiness: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	for _, result := range standardChecks.CheckAll(context.Background()) {
		if result.Error != nil {
			stopStandard()
			<-standardDone
			standardJoined = true
			t.Fatalf("Standard native check failed: %v", result.Error)
		}
	}
	stopStandard()
	standardErr := <-standardDone
	standardJoined = true
	if standardErr != nil {
		t.Fatal(standardErr)
	}
}

func composeModules(t *testing.T, db *gorm.DB, port int) map[string]core.Module {
	t.Helper()
	store, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := admin.New(admin.Config{
		JWTSigningSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "health-composition",
		AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute,
		InitialSuperAdmin: &admin.InitialSuperAdminConfig{Email: "root@example.test", Name: "Root", Password: "correct horse battery staple"},
	})
	if err != nil {
		t.Fatal(err)
	}
	portal, err := dashboard.New(dashboard.Config{BasePath: "/admin", EndpointKeys: []string{"admin"}, CSRFKey: []byte("abcdef0123456789abcdef0123456789"), InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	checks, err := health.New(health.Config{})
	if err != nil {
		t.Fatal(err)
	}
	work, err := task.New(task.Config{})
	if err != nil {
		t.Fatal(err)
	}
	api, err := healthhttp.New(healthhttp.Config{EndpointKeys: []string{"api"}, EnableModuleEndpoint: true})
	if err != nil {
		t.Fatal(err)
	}
	ui, err := New(Config{PermissionNamespace: "ops-health"})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]core.Module{
		"db-main": store, "admin-main": identity, "admin-ui": portal,
		"health-local": checks, "task-worker": work,
		"http-api":   latticehttp.New(latticehttp.Config{Endpoints: map[string]string{"api": fmt.Sprintf("127.0.0.1:%d", port), "admin": fmt.Sprintf("127.0.0.1:%d", port)}}),
		"health-api": api, "ops-health": ui,
	}
}

func availablePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func TestHealthInstancesStayLocal(t *testing.T) {
	first, _ := health.New(health.Config{})
	second, _ := health.New(health.Config{})
	if err := core.RunLattice(context.Background(), map[string]core.Module{"health": first, "only-first": healthyProbe{}}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if err := core.RunLattice(context.Background(), map[string]core.Module{"health": second, "only-second": healthyProbe{}}, core.InitializeOnlyStrategy); err != nil {
		t.Fatal(err)
	}
	if got := first.List(); len(got) != 1 || got[0] != "only-first" {
		t.Fatalf("first=%v", got)
	}
	if got := second.List(); len(got) != 1 || got[0] != "only-second" {
		t.Fatalf("second=%v", got)
	}
	if _, err := first.Check(context.Background(), "only-second"); err == nil {
		t.Fatal("first service found remote module")
	}
}

type healthyProbe struct{}

func (healthyProbe) HealthCheck(context.Context) error { return nil }

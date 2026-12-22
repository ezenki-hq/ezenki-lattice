package http

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/go-chi/chi/v5"
)

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	return address
}

type discoveredRoutes struct {
	address string
	cancel  context.CancelFunc
}

func (p *discoveredRoutes) GetEndpointKeys() []string { return []string{"route"} }
func (p *discoveredRoutes) RegisterRoutes(_ huma.API, router chi.Router) {
	router.Get("/found", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
}
func (p *discoveredRoutes) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (p *discoveredRoutes) Setup(_ context.Context, _ *core.ModuleManager, _ string) ([]string, error) {
	return nil, nil
}

func TestRunDiscoversProviders(t *testing.T) {
	address := freeAddress(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	provider := &discoveredRoutes{}
	module := New(Config{DefaultHost: "127.0.0.1", DefaultPort: mustPort(resolveTCPAddr(t, address))})
	done := make(chan error, 1)
	go func() { done <- core.RunLattice(ctx, map[string]core.Module{"http": module, "routes": provider}) }()
	client := http.Client{Timeout: 2 * time.Second}
	var response *http.Response
	var err error
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		response, err = client.Get("http://" + address + "/found")
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != 204 {
		t.Fatalf("status %d", response.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("lattice did not shut down")
	}
}

func TestRunMappedConfiguration(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	httpModule := New(Config{DefaultPort: mustPort(occupied.Addr()), Endpoints: map[string]string{}})
	if err := httpModule.(*module).Run(context.Background(), &core.ModuleManager{}, "test"); err != nil {
		t.Fatal(err)
	}
	provider := &testProvider{keys: []string{"good", "missing"}}
	_, err = resolveListeners(Config{Endpoints: map[string]string{"good": ":1"}}, map[string]HTTPRouteProvider{"provider": provider})
	if err == nil || !strings.Contains(err.Error(), "provider") || provider.calls != 1 {
		t.Fatalf("err=%v calls=%d", err, provider.calls)
	}
}

func resolveTCPAddr(t *testing.T, address string) net.Addr {
	t.Helper()
	addr, err := net.ResolveTCPAddr("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	return addr
}

func mustPort(address net.Addr) int {
	_, port, err := net.SplitHostPort(address.String())
	if err != nil {
		panic(err)
	}
	var result int
	_, _ = fmt.Sscan(port, &result)
	return result
}

func TestRunUnknownEndpointPreventsAllRegistration(t *testing.T) {
	valid := &testProvider{keys: []string{"known"}}
	invalid := &testProvider{keys: []string{"missing"}}
	module := New(Config{Endpoints: map[string]string{"known": freeAddress(t)}})
	err := core.RunLattice(context.Background(), map[string]core.Module{"http": module, "valid": valid, "invalid": invalid})
	if err == nil || !strings.Contains(err.Error(), "invalid") || valid.registerCalls != 0 || invalid.registerCalls != 0 {
		t.Fatalf("error=%v registrations=%d,%d", err, valid.registerCalls, invalid.registerCalls)
	}
}

type contextObserver struct{ done chan struct{} }

func (o *contextObserver) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	close(o.done)
	return nil
}

func TestRunBindFailure(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	first := freeAddress(t)
	module := New(Config{Endpoints: map[string]string{"first": first, "busy": busy.Addr().String()}}).(*module)
	peer := &contextObserver{done: make(chan struct{})}
	err = core.RunLattice(context.Background(), map[string]core.Module{"http": module, "peer": peer})
	var opError *net.OpError
	if !errors.As(err, &opError) || !strings.Contains(err.Error(), "http") || !strings.Contains(err.Error(), busy.Addr().String()) {
		t.Fatalf("error = %v", err)
	}
	if healthErr := module.HealthCheck(context.Background()); healthErr == nil {
		t.Fatal("HTTP bind failure reported healthy")
	}
	select {
	case <-peer.done:
	case <-time.After(time.Second):
		t.Fatal("peer module did not observe cancellation")
	}
	listener, err := net.Listen("tcp", first)
	if err != nil {
		t.Fatalf("first listener leaked: %v", err)
	}
	_ = listener.Close()
}

func TestRunGracefulShutdown(t *testing.T) {
	addresses := []string{freeAddress(t), freeAddress(t)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	module := New(Config{Endpoints: map[string]string{"one": addresses[0], "two": addresses[1]}}).(*module)
	go func() { done <- module.Run(ctx, &core.ModuleManager{}, "test") }()
	waitFor(t, func() bool {
		for _, address := range addresses {
			connection, err := net.DialTimeout("tcp", address, 20*time.Millisecond)
			if err != nil {
				return false
			}
			_ = connection.Close()
		}
		return true
	})
	if err := module.HealthCheck(context.Background()); err != nil {
		t.Fatalf("both active listeners should be healthy: %v", err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown timed out")
	}
	for _, address := range addresses {
		if connection, err := net.DialTimeout("tcp", address, 30*time.Millisecond); err == nil {
			_ = connection.Close()
			t.Fatalf("listener %s still accepts", address)
		}
	}
}

func TestRunGracefulShutdownWaitsForActiveRequest(t *testing.T) {
	addresses := []string{freeAddress(t), freeAddress(t)}
	entered := []chan struct{}{make(chan struct{}), make(chan struct{})}
	release := []chan struct{}{make(chan struct{}), make(chan struct{})}
	providers := []*blockingProvider{{key: "first", entered: entered[0], release: release[0]}, {key: "second", entered: entered[1], release: release[1]}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"http": New(Config{Endpoints: map[string]string{"first": addresses[0], "second": addresses[1]}}), "first": providers[0], "second": providers[1]})
	}()
	waitFor(t, func() bool {
		for _, address := range addresses {
			connection, err := net.DialTimeout("tcp", address, 20*time.Millisecond)
			if err != nil {
				return false
			}
			_ = connection.Close()
		}
		return true
	})
	requestDone := make([]chan error, 2)
	for index, address := range addresses {
		requestDone[index] = make(chan error, 1)
		go func(index int, address string) {
			response, err := http.Get("http://" + address + "/block")
			if err == nil {
				_ = response.Body.Close()
			}
			requestDone[index] <- err
		}(index, address)
	}
	for _, started := range entered {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("handler did not begin")
		}
	}
	cancel()
	for _, finish := range release {
		close(finish)
	}
	for _, request := range requestDone {
		select {
		case err := <-request:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("active request was interrupted")
		}
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("servers did not finish graceful shutdown")
	}
}

func TestRunShutdownTimeout(t *testing.T) {
	address := freeAddress(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	provider := &blockingProvider{address: address, entered: entered, release: release}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- core.RunLattice(ctx, map[string]core.Module{"http": New(Config{Endpoints: map[string]string{"block": address}, Listeners: map[string]ListenerConfig{address: {ShutdownTimeout: 30 * time.Millisecond}}}), "provider": provider})
	}()
	waitFor(t, func() bool {
		connection, err := net.DialTimeout("tcp", address, 20*time.Millisecond)
		if err != nil {
			return false
		}
		_ = connection.Close()
		return true
	})
	connection, err := net.DialTimeout("tcp", address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if _, err := fmt.Fprintf(connection, "GET /block HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("handler did not block")
	}
	cancel()
	_ = connection.SetReadDeadline(time.Now().Add(time.Second))
	buffer := make([]byte, 1)
	if _, err := connection.Read(buffer); err == nil {
		t.Fatal("stuck request connection remained open after shutdown timeout")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("forced shutdown timed out")
	}
}

func (*blockingProvider) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

type blockingProvider struct {
	key     string
	address string
	entered chan struct{}
	release chan struct{}
}

func (p *blockingProvider) GetEndpointKeys() []string {
	if p.key == "" {
		return []string{"block"}
	}
	return []string{p.key}
}
func (p *blockingProvider) RegisterRoutes(_ huma.API, router chi.Router) {
	router.Get("/block", func(w http.ResponseWriter, _ *http.Request) { close(p.entered); <-p.release; w.WriteHeader(200) })
}

func TestRunUnexpectedServerError(t *testing.T) {
	sentinel := errors.New("accept failed")
	listener := &errorListener{err: sentinel}
	peer, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	peerAddress := peer.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := &http.Server{Handler: http.NotFoundHandler()}
	peerServer := &http.Server{Handler: http.NotFoundHandler()}
	httpModule := &module{}
	httpModule.healthy.Store(true)
	err = runServersWithShutdown(ctx, []boundListener{{address: "broken", server: server, listener: listener, shutdownTimeout: time.Second}, {address: peerAddress, server: peerServer, listener: peer, shutdownTimeout: time.Second}}, func() { httpModule.healthy.Store(false) })
	if !errors.Is(err, sentinel) {
		t.Fatalf("error %v", err)
	}
	if err := httpModule.HealthCheck(context.Background()); err == nil {
		t.Fatal("serve failure reported healthy")
	}
	if connection, dialErr := net.DialTimeout("tcp", peerAddress, 30*time.Millisecond); dialErr == nil {
		_ = connection.Close()
		t.Fatal("peer listener was not shut down")
	}
}

type errorListener struct {
	err  error
	once sync.Once
}

func (l *errorListener) Accept() (net.Conn, error) {
	var err error
	l.once.Do(func() { err = l.err })
	if err == nil {
		err = l.err
	}
	return nil, err
}
func (*errorListener) Close() error   { return nil }
func (*errorListener) Addr() net.Addr { return testAddr("broken") }

type testAddr string

func (a testAddr) Network() string { return "test" }
func (a testAddr) String() string  { return string(a) }

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition timed out")
}

func TestRunPreCanceledDoesNotBind(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	httpModule := New(Config{DefaultHost: "127.0.0.1", DefaultPort: mustPort(occupied.Addr())})
	if err := httpModule.(*module).Run(ctx, &core.ModuleManager{}, "test"); err != nil {
		t.Fatal(err)
	}
}

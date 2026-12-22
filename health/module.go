package health

import (
	"context"
	"errors"
	"fmt"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"sort"
	"sync"
	"time"
)

type HealthCheckable interface {
	HealthCheck(ctx context.Context) error
}
type HealthCheckResult struct {
	Error    error
	Duration time.Duration
}
type HealthCheckProvider interface {
	CheckAll(ctx context.Context) map[string]HealthCheckResult
	Check(ctx context.Context, name string) (HealthCheckResult, error)
	List() []string
}
type Module interface {
	core.SetupModule
	HealthCheckProvider
}
type Config struct{ Timeout time.Duration }

var ErrUnknownModule = errors.New("unknown health check module")

type module struct {
	config Config
	mu     sync.RWMutex
	checks map[string]HealthCheckable
}

func New(config Config) (Module, error) {
	if config.Timeout < 0 {
		return nil, fmt.Errorf("health check timeout cannot be negative")
	}
	return &module{config: config}, nil
}
func (m *module) Setup(_ context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	checks := manager.FindModules[HealthCheckable]()
	m.mu.Lock()
	m.checks = checks
	m.mu.Unlock()
	return nil, nil
}
func (m *module) List() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	keys := make([]string, 0, len(m.checks))
	for key := range m.checks {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
func (m *module) Check(ctx context.Context, name string) (HealthCheckResult, error) {
	m.mu.RLock()
	check, ok := m.checks[name]
	m.mu.RUnlock()
	if !ok {
		return HealthCheckResult{}, fmt.Errorf("%w: %q", ErrUnknownModule, name)
	}
	return m.execute(ctx, check), nil
}
func (m *module) CheckAll(ctx context.Context) map[string]HealthCheckResult {
	m.mu.RLock()
	checks := make(map[string]HealthCheckable, len(m.checks))
	for key, check := range m.checks {
		checks[key] = check
	}
	m.mu.RUnlock()
	results := make(map[string]HealthCheckResult, len(checks))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for key, check := range checks {
		key, check := key, check
		wg.Go(func() { result := m.execute(ctx, check); mu.Lock(); results[key] = result; mu.Unlock() })
	}
	wg.Wait()
	return results
}
func (m *module) execute(ctx context.Context, check HealthCheckable) HealthCheckResult {
	if ctx == nil {
		return HealthCheckResult{Error: errors.New("health check context is nil")}
	}
	started := time.Now()
	if err := ctx.Err(); err != nil {
		return HealthCheckResult{Error: err, Duration: time.Since(started)}
	}
	checkCtx := ctx
	cancel := func() {}
	if m.config.Timeout > 0 {
		checkCtx, cancel = context.WithTimeout(ctx, m.config.Timeout)
	}
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- check.HealthCheck(checkCtx) }()
	var err error
	select {
	case err = <-result:
		if contextErr := checkCtx.Err(); contextErr != nil {
			err = contextErr
		}
	case <-checkCtx.Done():
		err = checkCtx.Err()
	}
	return HealthCheckResult{Error: err, Duration: time.Since(started)}
}

var _ Module = (*module)(nil)

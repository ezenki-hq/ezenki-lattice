package dashboard

import (
	"context"
	"errors"
)

// HealthCheck reports whether dashboard setup produced an active handler.
func (m *module) HealthCheck(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.RLock()
	ready := m.ready && m.handler != nil && m.admin != nil
	m.mu.RUnlock()
	if !ready {
		return errors.New("dashboard is not set up")
	}
	return nil
}

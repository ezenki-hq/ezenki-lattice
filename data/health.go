package data

import (
	"context"
	"fmt"
)

// HealthCheck verifies that the configured database pool is reachable.
func (m *module) HealthCheck(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pool, err := m.db.DB()
	if err != nil {
		return fmt.Errorf("get configured database pool: %w", err)
	}
	if err := pool.PingContext(ctx); err != nil {
		return fmt.Errorf("ping configured database: %w", err)
	}
	return nil
}

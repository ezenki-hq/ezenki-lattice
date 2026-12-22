package http

import (
	"context"
	"errors"
)

// HealthCheck reports whether configured listeners are serving.
func (m *module) HealthCheck(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !m.healthy.Load() {
		return errors.New("HTTP listeners are not serving")
	}
	return nil
}

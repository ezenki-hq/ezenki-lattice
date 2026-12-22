package task

import (
	"context"
	"errors"
)

// HealthCheck verifies active publisher readiness and task-table readability.
func (m *module) HealthCheck(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	ready, db := m.healthReady, m.db
	m.mu.Unlock()
	if !ready || db == nil {
		return errors.New("task runtime is not ready")
	}
	var ids []int64
	if err := db.WithContext(ctx).Model(&taskRecord{}).Select("id").Limit(1).Find(&ids).Error; err != nil {
		return err
	}
	return ctx.Err()
}

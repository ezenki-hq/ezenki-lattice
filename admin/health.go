package admin

import (
	"context"
	"fmt"

	"gorm.io/gorm"
)

// HealthCheck verifies the initialized protected Super Admin role is readable.
func (m *module) HealthCheck(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db, err := m.ready(ctx)
	if err != nil {
		return err
	}
	var role AdminRole
	if err := db.Select("id").First(&role, "id = ?", SuperAdminRoleID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return fmt.Errorf("protected Super Admin role is missing")
		}
		return fmt.Errorf("read protected Super Admin role: %w", err)
	}
	return nil
}

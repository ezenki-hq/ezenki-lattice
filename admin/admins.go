package admin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/event"
	"gorm.io/gorm"
)

func (m *module) ready(ctx context.Context) (*gorm.DB, error) {
	m.mu.RLock()
	db := m.db
	m.mu.RUnlock()
	if db == nil {
		return nil, ErrNotReady
	}
	return db.WithContext(ctx), nil
}
func (m *module) publish(ctx context.Context, kind string, payload any) {
	m.mu.RLock()
	p, key := m.events, m.key
	m.mu.RUnlock()
	if p != nil {
		p.Publish(ctx, event.Event{Source: key, Type: kind, Data: payload})
	}
}
func (m *module) CreateAdmin(ctx context.Context, input CreateAdminInput) (Admin, error) {
	db, err := m.ready(ctx)
	if err != nil {
		return Admin{}, err
	}
	email, err := normalizeEmail(input.Email)
	if err != nil {
		return Admin{}, fmt.Errorf("%w: email", ErrInvalidInput)
	}
	if strings.TrimSpace(input.Name) == "" || len(input.Name) > 255 {
		return Admin{}, fmt.Errorf("%w: name", ErrInvalidInput)
	}
	hash, err := hashPassword(input.Password)
	if err != nil {
		return Admin{}, fmt.Errorf("%w: password", ErrInvalidInput)
	}
	id, err := newID()
	if err != nil {
		return Admin{}, err
	}
	record := adminRecord{Admin: Admin{ID: id, Email: email, Name: strings.TrimSpace(input.Name), Active: true}, PasswordHash: hash}
	if err := db.Create(&record).Error; err != nil {
		return Admin{}, fmt.Errorf("create admin: %w", err)
	}
	m.publish(ctx, "admin.created", AdminEventData{AdminID: id})
	return record.Admin, nil
}
func (m *module) GetAdmin(ctx context.Context, id string) (Admin, error) {
	db, err := m.ready(ctx)
	if err != nil {
		return Admin{}, err
	}
	var record adminRecord
	if err := db.First(&record, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Admin{}, ErrNotFound
		}
		return Admin{}, err
	}
	return record.Admin, nil
}
func (m *module) ListAdmins(ctx context.Context, page Page) ([]Admin, error) {
	db, err := m.ready(ctx)
	if err != nil {
		return nil, err
	}
	offset, limit, err := pageLimit(page)
	if err != nil {
		return nil, err
	}
	var records []adminRecord
	if err := db.Order("created_at, id").Offset(offset).Limit(limit).Find(&records).Error; err != nil {
		return nil, err
	}
	result := make([]Admin, len(records))
	for i, record := range records {
		result[i] = record.Admin
	}
	return result, nil
}
func (m *module) UpdateAdmin(ctx context.Context, id string, input UpdateAdminInput) (Admin, error) {
	db, err := m.ready(ctx)
	if err != nil {
		return Admin{}, err
	}
	updates := map[string]any{}
	if input.Email != nil {
		email, err := normalizeEmail(*input.Email)
		if err != nil {
			return Admin{}, ErrInvalidInput
		}
		updates["email"] = email
	}
	if input.Name != nil {
		if strings.TrimSpace(*input.Name) == "" || len(*input.Name) > 255 {
			return Admin{}, ErrInvalidInput
		}
		updates["name"] = strings.TrimSpace(*input.Name)
	}
	if input.Active != nil {
		updates["active"] = *input.Active
	}
	if len(updates) == 0 {
		return m.GetAdmin(ctx, id)
	}
	updates["updated_at"] = time.Now().UTC()
	err = db.Transaction(func(tx *gorm.DB) error {
		if input.Active != nil && !*input.Active {
			if err := lockSuperAdmin(tx); err != nil {
				return err
			}
			var count int64
			if err := tx.Table("admin_role_assignments").Joins("JOIN admin_admins ON admin_admins.id = admin_role_assignments.admin_id").Where("admin_role_assignments.role_id = ? AND admin_admins.active = ? AND admin_admins.id = ?", SuperAdminRoleID, true, id).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				var total int64
				if err := tx.Table("admin_role_assignments").Joins("JOIN admin_admins ON admin_admins.id = admin_role_assignments.admin_id").Where("admin_role_assignments.role_id = ? AND admin_admins.active = ?", SuperAdminRoleID, true).Count(&total).Error; err != nil {
					return err
				}
				if total <= 1 {
					return ErrLastSuperAdmin
				}
			}
		}
		result := tx.Model(&adminRecord{}).Where("id = ?", id).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return Admin{}, err
	}
	updated, err := m.GetAdmin(ctx, id)
	if err == nil {
		m.publish(ctx, "admin.updated", AdminEventData{AdminID: id})
	}
	return updated, err
}
func lockSuperAdmin(tx *gorm.DB) error {
	return tx.Model(&AdminRole{}).Where("id = ?", SuperAdminRoleID).UpdateColumn("description", gorm.Expr("description")).Error
}
func (m *module) DeleteAdmin(ctx context.Context, id string) error {
	db, err := m.ready(ctx)
	if err != nil {
		return err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := lockSuperAdmin(tx); err != nil {
			return err
		}
		var count int64
		if err := tx.Table("admin_role_assignments").Joins("JOIN admin_admins ON admin_admins.id = admin_role_assignments.admin_id").Where("admin_role_assignments.role_id = ? AND admin_admins.active = ? AND admin_admins.id = ?", SuperAdminRoleID, true, id).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			var total int64
			if err := tx.Table("admin_role_assignments").Joins("JOIN admin_admins ON admin_admins.id = admin_role_assignments.admin_id").Where("admin_role_assignments.role_id = ? AND admin_admins.active = ?", SuperAdminRoleID, true).Count(&total).Error; err != nil {
				return err
			}
			if total <= 1 {
				return ErrLastSuperAdmin
			}
		}
		result := tx.Where("admin_id = ?", id).Delete(&AdminRoleAssignment{})
		if result.Error != nil {
			return result.Error
		}
		result = tx.Where("admin_id = ?", id).Delete(&AdminAuthAttempt{})
		if result.Error != nil {
			return result.Error
		}
		result = tx.Delete(&adminRecord{}, "id = ?", id)
		if result.RowsAffected == 0 {
			return ErrNotFound
		}
		return result.Error
	})
	if err == nil {
		m.publish(ctx, "admin.deleted", AdminEventData{AdminID: id})
	}
	return err
}
func (m *module) ChangePassword(ctx context.Context, id, current, newPassword string) error {
	return m.changePassword(ctx, id, current, newPassword, false)
}
func (m *module) ResetPassword(ctx context.Context, id, newPassword string) error {
	return m.changePassword(ctx, id, "", newPassword, true)
}
func (m *module) changePassword(ctx context.Context, id, current, newPassword string, reset bool) error {
	db, err := m.ready(ctx)
	if err != nil {
		return err
	}
	hash, err := hashPassword(newPassword)
	if err != nil {
		return ErrInvalidInput
	}
	var record adminRecord
	if err := db.First(&record, "id = ?", id).Error; err != nil {
		return ErrNotFound
	}
	if !record.Active && !reset {
		return ErrInactive
	}
	if !reset && !verifyPassword(record.PasswordHash, current) {
		return ErrInvalidCredentials
	}
	result := db.Model(&adminRecord{}).Where("id = ? AND password_hash = ?", id, record.PasswordHash).Updates(map[string]any{"password_hash": hash, "updated_at": time.Now().UTC()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrConflict
	}
	kind := "admin.password.changed"
	if reset {
		kind = "admin.password.reset"
	}
	m.publish(ctx, kind, AdminEventData{AdminID: id})
	return nil
}

package admin

import (
	"context"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

func (m *module) CreateRole(ctx context.Context, in CreateRoleInput) (AdminRole, error) {
	db, e := m.ready(ctx)
	if e != nil {
		return AdminRole{}, e
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 128 || len(in.Description) > 1024 || strings.EqualFold(name, SuperAdminRoleName) {
		return AdminRole{}, ErrInvalidInput
	}
	id, e := newID()
	if e != nil {
		return AdminRole{}, e
	}
	r := AdminRole{ID: id, Name: name, Description: in.Description}
	if e = db.Create(&r).Error; e != nil {
		return AdminRole{}, fmt.Errorf("create role: %w", e)
	}
	m.publish(ctx, "admin.role.created", RoleEventData{RoleID: id})
	return r, nil
}
func (m *module) GetRole(ctx context.Context, id string) (AdminRole, error) {
	db, e := m.ready(ctx)
	if e != nil {
		return AdminRole{}, e
	}
	var r AdminRole
	if err := db.First(&r, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return r, ErrNotFound
		}
		return r, err
	}
	return r, nil
}
func (m *module) ListRoles(ctx context.Context, p Page) ([]AdminRole, error) {
	db, e := m.ready(ctx)
	if e != nil {
		return nil, e
	}
	o, l, e := pageLimit(p)
	if e != nil {
		return nil, e
	}
	var rows []AdminRole
	e = db.Order("name,id").Offset(o).Limit(l).Find(&rows).Error
	return rows, e
}
func (m *module) UpdateRole(ctx context.Context, id string, in UpdateRoleInput) (AdminRole, error) {
	db, e := m.ready(ctx)
	if e != nil {
		return AdminRole{}, e
	}
	if id == SuperAdminRoleID && in.Name != nil && *in.Name != SuperAdminRoleName {
		return AdminRole{}, ErrProtectedRole
	}
	updates := map[string]any{}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len(name) > 128 || strings.EqualFold(name, SuperAdminRoleName) && id != SuperAdminRoleID {
			return AdminRole{}, ErrInvalidInput
		}
		updates["name"] = name
	}
	if in.Description != nil {
		if len(*in.Description) > 1024 {
			return AdminRole{}, ErrInvalidInput
		}
		updates["description"] = *in.Description
	}
	if len(updates) == 0 {
		return m.GetRole(ctx, id)
	}
	updates["updated_at"] = time.Now().UTC()
	res := db.Model(&AdminRole{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return AdminRole{}, res.Error
	}
	if res.RowsAffected == 0 {
		return AdminRole{}, ErrNotFound
	}
	m.publish(ctx, "admin.role.updated", RoleEventData{RoleID: id})
	r, e := m.GetRole(ctx, id)
	return r, e
}
func (m *module) DeleteRole(ctx context.Context, id string) error {
	if id == SuperAdminRoleID {
		return ErrProtectedRole
	}
	db, e := m.ready(ctx)
	if e != nil {
		return e
	}
	e = db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Where("role_id = ?", id).Delete(&AdminRoleAssignment{}).Error; e != nil {
			return e
		}
		if e := tx.Where("role_id = ?", id).Delete(&AdminRolePermission{}).Error; e != nil {
			return e
		}
		res := tx.Delete(&AdminRole{}, "id = ?", id)
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return res.Error
	})
	if e == nil {
		m.publish(ctx, "admin.role.deleted", RoleEventData{RoleID: id})
	}
	return e
}
func (m *module) AssignRole(ctx context.Context, adminID, roleID string) error {
	db, e := m.ready(ctx)
	if e != nil {
		return e
	}
	var a adminRecord
	if err := db.First(&a, "id = ?", adminID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	var r AdminRole
	if err := db.First(&r, "id = ?", roleID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	var changed bool
	e = db.Transaction(func(tx *gorm.DB) error {
		if roleID == SuperAdminRoleID {
			if e := lockSuperAdmin(tx); e != nil {
				return e
			}
		}
		res := tx.Clauses(clauseOnConflict()).Create(&AdminRoleAssignment{AdminID: adminID, RoleID: roleID})
		changed = res.RowsAffected == 1
		return res.Error
	})
	if e == nil && changed {
		m.publish(ctx, "admin.role.assigned", RoleAssignmentEventData{AdminID: adminID, RoleID: roleID})
	}
	return e
}
func (m *module) RemoveRole(ctx context.Context, adminID, roleID string) error {
	db, e := m.ready(ctx)
	if e != nil {
		return e
	}
	var admin adminRecord
	if err := db.First(&admin, "id = ?", adminID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	var role AdminRole
	if err := db.First(&role, "id = ?", roleID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	var changed bool
	e = db.Transaction(func(tx *gorm.DB) error {
		if roleID == SuperAdminRoleID {
			if e := lockSuperAdmin(tx); e != nil {
				return e
			}
			var count int64
			if e := tx.Table("admin_role_assignments").Joins("JOIN admin_admins ON admin_admins.id=admin_role_assignments.admin_id").Where("admin_role_assignments.admin_id = ? AND admin_role_assignments.role_id = ? AND admin_admins.active = ?", adminID, roleID, true).Count(&count).Error; e != nil {
				return e
			}
			if count > 0 {
				var total int64
				if e := tx.Table("admin_role_assignments").Joins("JOIN admin_admins ON admin_admins.id=admin_role_assignments.admin_id").Where("admin_role_assignments.role_id = ? AND admin_admins.active = ?", roleID, true).Count(&total).Error; e != nil {
					return e
				}
				if total <= 1 {
					return ErrLastSuperAdmin
				}
			}
		}
		result := tx.Where("admin_id = ? AND role_id = ?", adminID, roleID).Delete(&AdminRoleAssignment{})
		changed = result.RowsAffected > 0
		return result.Error
	})
	if e == nil && changed {
		m.publish(ctx, "admin.role.removed", RoleAssignmentEventData{AdminID: adminID, RoleID: roleID})
	}
	return e
}
func (m *module) GetAdminRoles(ctx context.Context, id string, p Page) ([]AdminRole, error) {
	db, e := m.ready(ctx)
	if e != nil {
		return nil, e
	}
	o, l, e := pageLimit(p)
	if e != nil {
		return nil, e
	}
	var admin adminRecord
	if err := db.First(&admin, "id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	var rows []AdminRole
	e = db.Table("admin_roles").Joins("JOIN admin_role_assignments ON admin_role_assignments.role_id=admin_roles.id").Where("admin_role_assignments.admin_id = ?", id).Order("admin_roles.name,admin_roles.id").Offset(o).Limit(l).Find(&rows).Error
	return rows, e
}
func (m *module) ListPermissions(ctx context.Context, p Page) ([]AdminPermission, error) {
	db, e := m.ready(ctx)
	if e != nil {
		return nil, e
	}
	o, l, e := pageLimit(p)
	if e != nil {
		return nil, e
	}
	var rows []AdminPermission
	e = db.Order("key,id").Offset(o).Limit(l).Find(&rows).Error
	return rows, e
}
func (m *module) GetRolePermissions(ctx context.Context, id string, p Page) ([]AdminPermission, error) {
	db, e := m.ready(ctx)
	if e != nil {
		return nil, e
	}
	o, l, e := pageLimit(p)
	if e != nil {
		return nil, e
	}
	var rows []AdminPermission
	if id != SuperAdminRoleID {
		var role AdminRole
		if err := db.First(&role, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrNotFound
			}
			return nil, err
		}
	}
	q := db.Model(&AdminPermission{})
	if id != SuperAdminRoleID {
		q = q.Joins("JOIN admin_role_permissions ON admin_role_permissions.permission_id=admin_permissions.id").Where("admin_role_permissions.role_id = ?", id)
	}
	e = q.Order("admin_permissions.key,admin_permissions.id").Offset(o).Limit(l).Find(&rows).Error
	return rows, e
}
func (m *module) GetAdminPermissions(ctx context.Context, id string, p Page) ([]AdminPermission, error) {
	db, e := m.ready(ctx)
	if e != nil {
		return nil, e
	}
	o, l, e := pageLimit(p)
	if e != nil {
		return nil, e
	}
	var a adminRecord
	if err := db.First(&a, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if !a.Active {
		return []AdminPermission{}, nil
	}
	var rows []AdminPermission
	q := db.Model(&AdminPermission{}).Joins("JOIN admin_role_permissions ON admin_role_permissions.permission_id=admin_permissions.id").Joins("JOIN admin_role_assignments ON admin_role_assignments.role_id=admin_role_permissions.role_id").Where("admin_role_assignments.admin_id = ?", id)
	var superCount int64
	if err := db.Model(&AdminRoleAssignment{}).Where("admin_id = ? AND role_id = ?", id, SuperAdminRoleID).Count(&superCount).Error; err != nil {
		return nil, err
	}
	if superCount > 0 {
		q = db.Model(&AdminPermission{})
	}
	e = q.Distinct("admin_permissions.id, admin_permissions.key, admin_permissions.name, admin_permissions.description").Order("admin_permissions.key").Offset(o).Limit(l).Find(&rows).Error
	return rows, e
}
func (m *module) AssignPermission(ctx context.Context, roleID, key string) error {
	db, e := m.ready(ctx)
	if e != nil {
		return e
	}
	if roleID == SuperAdminRoleID {
		return ErrProtectedRole
	}
	var role AdminRole
	if err := db.First(&role, "id = ?", roleID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	var p AdminPermission
	if err := db.First(&p, "key = ?", key).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	result := db.Clauses(clauseOnConflict()).Create(&AdminRolePermission{RoleID: roleID, PermissionID: p.ID})
	e = result.Error
	if e == nil && result.RowsAffected == 1 {
		m.publish(ctx, "admin.permission.assigned", PermissionAssignmentEventData{RoleID: roleID, PermissionKey: key})
	}
	return e
}
func (m *module) RemovePermission(ctx context.Context, roleID, key string) error {
	if roleID == SuperAdminRoleID {
		return ErrProtectedRole
	}
	db, e := m.ready(ctx)
	if e != nil {
		return e
	}
	var role AdminRole
	if err := db.First(&role, "id = ?", roleID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	var permission AdminPermission
	if err := db.First(&permission, "key = ?", key).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	result := db.Where("role_id = ? AND permission_id IN (SELECT id FROM admin_permissions WHERE key = ?)", roleID, key).Delete(&AdminRolePermission{})
	e = result.Error
	if e == nil && result.RowsAffected > 0 {
		m.publish(ctx, "admin.permission.removed", PermissionAssignmentEventData{RoleID: roleID, PermissionKey: key})
	}
	return e
}
func (m *module) HasPermission(ctx context.Context, adminID, key string) (bool, error) {
	db, e := m.ready(ctx)
	if e != nil {
		return false, e
	}
	var count int64
	e = db.Table("admin_admins").Joins("JOIN admin_role_assignments ON admin_role_assignments.admin_id=admin_admins.id").Joins("JOIN admin_roles ON admin_roles.id=admin_role_assignments.role_id").Where("admin_admins.id = ? AND admin_admins.active = ? AND EXISTS (SELECT 1 FROM admin_permissions defined WHERE defined.key = ?) AND (admin_roles.id = ? OR EXISTS (SELECT 1 FROM admin_role_permissions rp JOIN admin_permissions p ON p.id=rp.permission_id WHERE rp.role_id=admin_roles.id AND p.key=?))", adminID, true, key, SuperAdminRoleID, key).Count(&count).Error
	return count > 0, e
}
func clauseOnConflict() clause.OnConflict { return clause.OnConflict{DoNothing: true} }

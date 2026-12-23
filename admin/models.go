package admin

import "time"

const (
	modelAdmin          = "admin.admin"
	modelRole           = "admin.role"
	modelPermission     = "admin.permission"
	modelRoleAssignment = "admin.role_assignment"
	modelRolePermission = "admin.role_permission"
	modelAuthAttempt    = "admin.auth_attempt"
	SuperAdminRoleID    = "00000000-0000-4000-8000-000000000001"
	SuperAdminRoleName  = "Super Admin"
)

type Admin struct {
	ID        string    `json:"id" gorm:"primaryKey;size:36"`
	Email     string    `json:"email" gorm:"size:320;not null;uniqueIndex"`
	Name      string    `json:"name" gorm:"size:255;not null"`
	Active    bool      `json:"active" gorm:"not null;default:true;index"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
type adminRecord struct {
	Admin
	PasswordHash string `json:"-" gorm:"size:512;not null"`
}

func (adminRecord) TableName() string { return "admin_admins" }

type AdminRole struct {
	ID          string    `json:"id" gorm:"primaryKey;size:36"`
	Name        string    `json:"name" gorm:"size:128;not null;uniqueIndex"`
	Description string    `json:"description" gorm:"size:1024;not null"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (AdminRole) TableName() string { return "admin_roles" }

type AdminPermission struct {
	ID          string `json:"id" gorm:"primaryKey;size:36"`
	Key         string `json:"key" gorm:"size:255;not null;uniqueIndex"`
	Name        string `json:"name" gorm:"size:255;not null"`
	Description string `json:"description" gorm:"size:1024;not null"`
}

func (AdminPermission) TableName() string { return "admin_permissions" }

type AdminRoleAssignment struct {
	AdminID string      `gorm:"primaryKey;size:36;not null;index"`
	RoleID  string      `gorm:"primaryKey;size:36;not null;index"`
	Admin   adminRecord `gorm:"foreignKey:AdminID;references:ID;constraint:OnDelete:CASCADE"`
	Role    AdminRole   `gorm:"foreignKey:RoleID;references:ID;constraint:OnDelete:CASCADE"`
}

func (AdminRoleAssignment) TableName() string { return "admin_role_assignments" }

type AdminRolePermission struct {
	RoleID       string          `gorm:"primaryKey;size:36;not null;index"`
	PermissionID string          `gorm:"primaryKey;size:36;not null;index"`
	Role         AdminRole       `gorm:"foreignKey:RoleID;references:ID;constraint:OnDelete:CASCADE"`
	Permission   AdminPermission `gorm:"foreignKey:PermissionID;references:ID;constraint:OnDelete:CASCADE"`
}

func (AdminRolePermission) TableName() string { return "admin_role_permissions" }

type AdminAuthAttempt struct {
	ID                  string      `gorm:"primaryKey;size:36"`
	AdminID             string      `gorm:"size:36;not null;index"`
	TokenHash           string      `gorm:"size:64;not null;uniqueIndex"`
	PipelineFingerprint string      `gorm:"size:64;not null"`
	Step                int         `gorm:"not null"`
	State               []byte      `gorm:"type:bytea"`
	Payload             []byte      `gorm:"type:bytea"`
	CreatedAt           time.Time   `gorm:"not null"`
	ExpiresAt           time.Time   `gorm:"not null;index"`
	Admin               adminRecord `gorm:"foreignKey:AdminID;references:ID;constraint:OnDelete:CASCADE"`
}

func (AdminAuthAttempt) TableName() string { return "admin_auth_attempts" }

type PermissionDefinition struct {
	Key         string
	Name        string
	Description string
}
type AdminPermissionProvider interface{ GetAdminPermissionDefinitions() []PermissionDefinition }

func Models() []any {
	return []any{adminRecord{}, AdminRole{}, AdminPermission{}, AdminRoleAssignment{}, AdminRolePermission{}, AdminAuthAttempt{}}
}

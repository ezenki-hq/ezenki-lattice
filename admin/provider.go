package admin

import (
	"context"
	"encoding/json"
	"github.com/golang-jwt/jwt/v5"
	"time"
)

type Page struct {
	Offset int
	Limit  int
}

// AdminSearchProvider searches administrator names and email addresses without
// requiring consumers to scan every page returned by AdminProvider.ListAdmins.
type AdminSearchProvider interface {
	SearchAdmins(context.Context, string, Page) ([]Admin, int64, error)
}

type CreateAdminInput struct{ Email, Name, Password string }
type UpdateAdminInput struct {
	Email, Name *string
	Active      *bool
}
type AdminProvider interface {
	CreateAdmin(context.Context, CreateAdminInput) (Admin, error)
	GetAdmin(context.Context, string) (Admin, error)
	ListAdmins(context.Context, Page) ([]Admin, error)
	UpdateAdmin(context.Context, string, UpdateAdminInput) (Admin, error)
	DeleteAdmin(context.Context, string) error
	ChangePassword(context.Context, string, string, string) error
	ResetPassword(context.Context, string, string) error
	CreateRole(context.Context, CreateRoleInput) (AdminRole, error)
	GetRole(context.Context, string) (AdminRole, error)
	ListRoles(context.Context, Page) ([]AdminRole, error)
	UpdateRole(context.Context, string, UpdateRoleInput) (AdminRole, error)
	DeleteRole(context.Context, string) error
	AssignRole(context.Context, string, string) error
	RemoveRole(context.Context, string, string) error
	GetAdminRoles(context.Context, string, Page) ([]AdminRole, error)
	ListPermissions(context.Context, Page) ([]AdminPermission, error)
	GetRolePermissions(context.Context, string, Page) ([]AdminPermission, error)
	GetAdminPermissions(context.Context, string, Page) ([]AdminPermission, error)
	AssignPermission(context.Context, string, string) error
	RemovePermission(context.Context, string, string) error
	HasPermission(context.Context, string, string) (bool, error)
	Login(context.Context, LoginInput) (AuthenticationResult, error)
	BeginAuthentication(context.Context, string, any) (AuthenticationResult, error)
	ContinueAuthentication(context.Context, string, any) (AuthenticationResult, error)
	GenerateToken(context.Context, string, TokenOptions) (string, error)
	ValidateToken(context.Context, string) (TokenClaims, error)
}

func pageLimit(page Page) (int, int, error) {
	if page.Offset < 0 || page.Limit < 0 {
		return 0, 0, ErrInvalidInput
	}
	limit := page.Limit
	if limit == 0 {
		limit = 50
	}
	return page.Offset, limit, nil
}

type CreateRoleInput struct{ Name, Description string }
type UpdateRoleInput struct{ Name, Description *string }

type TokenOptions struct {
	ExpiresIn time.Duration
	Payload   any
}
type TokenClaims struct {
	jwt.RegisteredClaims
	Payload json.RawMessage `json:"payload,omitempty"`
}

type LoginInput struct {
	Email, Password string
	Payload         any
}
type AuthenticationAction struct {
	Key, Path, ContinuationToken string
	Data                         json.RawMessage
}
type AuthenticationResult struct {
	AccessToken string
	Action      *AuthenticationAction
}
type AuthenticationStepStatus uint8

const (
	StepContinue AuthenticationStepStatus = iota + 1
	StepActionRequired
	StepDenied
)

type AuthenticationStepRequest struct {
	Admin        Admin
	Continuing   bool
	State, Input json.RawMessage
}
type AuthenticationStepResult struct {
	Status          AuthenticationStepStatus
	ActionKey, Path string
	State, Data     json.RawMessage
}
type AdminAuthenticationStep interface {
	Authenticate(context.Context, AuthenticationStepRequest) (AuthenticationStepResult, error)
}

package admin

import "context"

type Page struct {
	Offset int
	Limit  int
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

package dashboard

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/admin"
)

type permissionAdmin struct {
	admin.AdminProvider
	grants map[string]bool
	err    error
}

func (p permissionAdmin) HasPermission(_ context.Context, _ string, key string) (bool, error) {
	return p.grants[key], p.err
}

func TestAuthenticationCurrentContextAndPermissions(t *testing.T) {
	identity := admin.Admin{ID: "a", Name: "Ada", Email: "ada@example.com", Active: true}
	claims := admin.TokenClaims{}
	ctx := context.WithValue(context.Background(), identityContextKey{}, identity)
	ctx = context.WithValue(ctx, claimsContextKey{}, claims)
	got, ok := Administrator(ctx)
	if !ok || !reflect.DeepEqual(got, identity) {
		t.Fatalf("administrator=%+v ok=%v", got, ok)
	}
	gotClaims, ok := Claims(ctx)
	if !ok || !reflect.DeepEqual(gotClaims, claims) {
		t.Fatalf("claims=%+v ok=%v", gotClaims, ok)
	}
	if _, ok := Administrator(context.Background()); ok {
		t.Fatal("found identity on an anonymous request")
	}
	provider := permissionAdmin{grants: map[string]bool{"one": true, "two": false}}
	component := &ComponentContext{admin: provider}
	request := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	if ok, err := component.HasPermissions(request, "one"); err != nil || !ok {
		t.Fatalf("single permission: %v %v", ok, err)
	}
	if ok, err := component.HasPermissions(request, "one", "two"); err != nil || ok {
		t.Fatalf("all-of permissions: %v %v", ok, err)
	}
	provider.err = errors.New("backend")
	component.admin = provider
	if ok, err := component.HasPermissions(request, "one"); err == nil || ok {
		t.Fatalf("permission outage must fail closed: %v %v", ok, err)
	}
}

package dashboard

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/admin"
)

type permissionDefinitionsFixture struct {
	componentModule
	definitions []admin.PermissionDefinition
}

func (p permissionDefinitionsFixture) GetAdminPermissionDefinitions() []admin.PermissionDefinition {
	return append([]admin.PermissionDefinition(nil), p.definitions...)
}

func TestRoleManagementFlow(t *testing.T) {
	permissionKey := "components.dashboard.reports.read"
	secondPermission := "components.dashboard.reports.edit"
	providerComponent := permissionDefinitionsFixture{definitions: []admin.PermissionDefinition{{Key: permissionKey, Name: "Read reports", Description: "View report data."}, {Key: secondPermission, Name: "Edit reports", Description: "Manage report data."}}}
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil, providerComponent)
	client := dashboardClient(t, server)
	loginForTest(t, client, server, "/admin")
	invalidRole := postForm(t, client, server, "/admin/components/admins/roles/new", "/admin/components/admins/roles", url.Values{"name": {" "}, "description": {strings.Repeat("d", 1025)}})
	invalidBody, _ := io.ReadAll(invalidRole.Body)
	invalidRole.Body.Close()
	if invalidRole.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(invalidBody), "role name") || !strings.Contains(string(invalidBody), "Description must be at most") {
		t.Fatalf("invalid role form response=%d body=%s", invalidRole.StatusCode, invalidBody)
	}
	created := postForm(t, client, server, "/admin/components/admins/roles/new", "/admin/components/admins/roles", url.Values{"name": {"Report readers"}, "description": {"Can read reports."}})
	if created.StatusCode != http.StatusSeeOther {
		t.Fatalf("create role response=%d", created.StatusCode)
	}
	newForm, err := client.Get(server.URL + "/admin/components/admins/roles/new")
	if err != nil {
		t.Fatal(err)
	}
	newFormBody, _ := io.ReadAll(newForm.Body)
	newForm.Body.Close()
	hxForm := url.Values{"name": {"HTMX role"}, "description": {"created with HTMX"}, "csrf_token": {csrfField(string(newFormBody))}}
	hxRequest, _ := http.NewRequest(http.MethodPost, server.URL+"/admin/components/admins/roles", strings.NewReader(hxForm.Encode()))
	hxRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	hxRequest.Header.Set("Origin", server.URL)
	hxRequest.Header.Set("Referer", server.URL+"/admin/components/admins/roles/new")
	hxRequest.Header.Set("HX-Request", "true")
	hxResponse, err := client.Do(hxRequest)
	if err != nil {
		t.Fatal(err)
	}
	hxResponse.Body.Close()
	if hxResponse.StatusCode != http.StatusOK || hxResponse.Header.Get("HX-Location") == "" {
		t.Fatalf("HTMX role create status=%d location=%q", hxResponse.StatusCode, hxResponse.Header.Get("HX-Location"))
	}
	roles, err := provider.ListRoles(context.Background(), admin.Page{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	var role admin.AdminRole
	for _, item := range roles {
		if item.Name == "Report readers" {
			role = item
		}
	}
	if role.ID == "" {
		t.Fatal("created role not found")
	}
	detail := getBody(t, client, server.URL+"/admin/components/admins/roles/"+role.ID)
	if detail.StatusCode != http.StatusOK || !strings.Contains(detail.Body, "Report readers") {
		t.Fatalf("role detail: %d %s", detail.StatusCode, detail.Body)
	}
	updated := postForm(t, client, server, "/admin/components/admins/roles/"+role.ID, "/admin/components/admins/roles/"+role.ID+"/edit", url.Values{"name": {"Report editors"}, "description": {"Can read and manage reports."}})
	if updated.StatusCode != http.StatusSeeOther {
		t.Fatalf("update role response=%d", updated.StatusCode)
	}
	role, err = provider.GetRole(context.Background(), role.ID)
	if err != nil || role.Name != "Report editors" {
		t.Fatalf("role=%+v err=%v", role, err)
	}
	account, err := provider.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: "roles-user@example.test", Name: "Roles User", Password: "roles user password"})
	if err != nil {
		t.Fatal(err)
	}
	secondRole, err := provider.CreateRole(context.Background(), admin.CreateRoleInput{Name: "Secondary access"})
	if err != nil {
		t.Fatal(err)
	}
	for _, roleID := range []string{role.ID, secondRole.ID} {
		assigned := postForm(t, client, server, "/admin/components/admins/accounts/"+account.ID+"/roles", "/admin/components/admins/accounts/"+account.ID+"/roles/assign", url.Values{"role_id": {roleID}})
		if assigned.StatusCode != http.StatusSeeOther {
			t.Fatalf("role assignment response=%d", assigned.StatusCode)
		}
	}
	if err := provider.AssignPermission(context.Background(), secondRole.ID, secondPermission); err != nil {
		t.Fatal(err)
	}
	accountRoles, err := provider.GetAdminRoles(context.Background(), account.ID, admin.Page{Limit: 10})
	if err != nil || len(accountRoles) != 2 {
		t.Fatalf("account roles=%d err=%v", len(accountRoles), err)
	}
	grant := postForm(t, client, server, "/admin/components/admins/roles/"+role.ID+"/permissions", "/admin/components/admins/roles/"+role.ID+"/permissions/assign", url.Values{"permission_key": {permissionKey}})
	if grant.StatusCode != http.StatusSeeOther {
		t.Fatalf("permission assignment response=%d", grant.StatusCode)
	}
	effective := getBody(t, client, server.URL+"/admin/components/admins/accounts/"+account.ID+"/permissions")
	if effective.StatusCode != http.StatusOK || !strings.Contains(effective.Body, permissionKey) || !strings.Contains(effective.Body, secondPermission) {
		t.Fatalf("effective permissions: %d %s", effective.StatusCode, effective.Body)
	}
	allowed, err := provider.HasPermission(context.Background(), account.ID, permissionKey)
	if err != nil || !allowed {
		t.Fatalf("effective permission allowed=%v err=%v", allowed, err)
	}
	permissionRemoval := postForm(t, client, server, "/admin/components/admins/roles/"+role.ID+"/permissions", "/admin/components/admins/roles/"+role.ID+"/permissions/remove", url.Values{"permission_key": {permissionKey}})
	permissionRemoval.Body.Close()
	allowed, err = provider.HasPermission(context.Background(), account.ID, permissionKey)
	if permissionRemoval.StatusCode != http.StatusSeeOther || err != nil || allowed {
		t.Fatalf("permission removal status=%d allowed=%v err=%v", permissionRemoval.StatusCode, allowed, err)
	}
	removed := requestWithOrigin(t, client, server.URL, http.MethodPost, "/admin/components/admins/accounts/"+account.ID+"/roles/"+secondRole.ID+"/remove", url.Values{}, csrfFieldFromPage(t, client, server.URL+"/admin/components/admins/accounts/"+account.ID+"/roles"))
	if removed.StatusCode != http.StatusSeeOther {
		body, _ := io.ReadAll(removed.Body)
		t.Fatalf("role removal response=%d %s", removed.StatusCode, body)
	}
	removed.Body.Close()
	accountRoles, err = provider.GetAdminRoles(context.Background(), account.ID, admin.Page{Limit: 10})
	if err != nil || len(accountRoles) != 1 || accountRoles[0].ID != role.ID {
		t.Fatalf("remaining account roles=%+v err=%v", accountRoles, err)
	}
	_, err = provider.UpdateAdmin(context.Background(), account.ID, admin.UpdateAdminInput{Active: ptr(false)})
	if err != nil {
		t.Fatal(err)
	}
	allowed, err = provider.HasPermission(context.Background(), account.ID, permissionKey)
	if err != nil || allowed {
		t.Fatalf("inactive account permission allowed=%v err=%v", allowed, err)
	}
	deleteResponse := postForm(t, client, server, "/admin/components/admins/roles/"+secondRole.ID+"/delete", "/admin/components/admins/roles/"+secondRole.ID+"/delete", url.Values{})
	if deleteResponse.StatusCode != http.StatusSeeOther {
		t.Fatalf("delete role response=%d", deleteResponse.StatusCode)
	}
	if err := provider.DeleteRole(context.Background(), role.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRoleReadDoesNotEnrichPermissionDefinitions(t *testing.T) {
	key := "components.dashboard.private"
	fixture := permissionDefinitionsFixture{definitions: []admin.PermissionDefinition{{Key: key, Name: "Private permission", Description: "Do not disclose"}}}
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil, fixture)
	role, err := provider.CreateRole(context.Background(), admin.CreateRoleInput{Name: "Permission holder"})
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.AssignPermission(context.Background(), role.ID, key); err != nil {
		t.Fatal(err)
	}
	account, err := provider.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: "role-reader@example.test", Name: "Role Reader", Password: "role reader password"})
	if err != nil {
		t.Fatal(err)
	}
	readRole, err := provider.CreateRole(context.Background(), admin.CreateRoleInput{Name: "Role readers"})
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.AssignRole(context.Background(), account.ID, readRole.ID); err != nil {
		t.Fatal(err)
	}
	if err := provider.AssignPermission(context.Background(), readRole.ID, "admin.roles.read"); err != nil {
		t.Fatal(err)
	}
	client := dashboardClient(t, server)
	loginForCredentials(t, client, server, "/admin", account.Email, "role reader password")
	page := getBody(t, client, server.URL+"/admin/components/admins/roles/"+role.ID)
	if page.StatusCode != http.StatusOK || strings.Contains(page.Body, key) || strings.Contains(page.Body, "Private permission") {
		t.Fatalf("role read leaked permission definitions: %d %s", page.StatusCode, page.Body)
	}
}

func ptr(value bool) *bool { return &value }

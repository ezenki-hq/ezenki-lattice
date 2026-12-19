package dashboard

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/admin"
)

func TestProtectedAdministrationErrors(t *testing.T) {
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil)
	client := dashboardClient(t, server)
	loginForTest(t, client, server, "/admin")
	root, err := provider.ListAdmins(context.Background(), admin.Page{Limit: 5})
	if err != nil || len(root) == 0 {
		t.Fatalf("root account rows=%d err=%v", len(root), err)
	}
	super := root[0]
	deactivate := postForm(t, client, server, "/admin/components/admins/accounts/"+super.ID+"/edit", "/admin/components/admins/accounts/"+super.ID+"/edit", url.Values{"email": {super.Email}, "name": {super.Name}, "active": {"false"}})
	deactivateBody, _ := responseBody(deactivate)
	if deactivate.StatusCode != http.StatusConflict || !strings.Contains(string(deactivateBody), "last active Super Admin") {
		t.Fatalf("deactivate last Super Admin response=%d body=%s", deactivate.StatusCode, deactivateBody)
	}
	deleteAdmin := postForm(t, client, server, "/admin/components/admins/accounts/"+super.ID+"/delete", "/admin/components/admins/accounts/"+super.ID+"/delete", url.Values{})
	deleteAdminBody, _ := responseBody(deleteAdmin)
	if deleteAdmin.StatusCode != http.StatusConflict || !strings.Contains(string(deleteAdminBody), "last active Super Admin") {
		t.Fatalf("delete last Super Admin response=%d body=%s", deleteAdmin.StatusCode, deleteAdminBody)
	}
	removeSuper := requestWithOrigin(t, client, server.URL, http.MethodPost, "/admin/components/admins/accounts/"+super.ID+"/roles/"+admin.SuperAdminRoleID+"/remove", url.Values{}, csrfFieldFromPage(t, client, server.URL+"/admin/components/admins/accounts/"+super.ID+"/roles"))
	removeBody, _ := responseBody(removeSuper)
	if removeSuper.StatusCode != http.StatusConflict || !strings.Contains(string(removeBody), "last active Super Admin") {
		t.Fatalf("remove last Super Admin role response=%d body=%s", removeSuper.StatusCode, removeBody)
	}
	protectedRename := postForm(t, client, server, "/admin/components/admins/roles/"+admin.SuperAdminRoleID, "/admin/components/admins/roles/"+admin.SuperAdminRoleID+"/edit", url.Values{"name": {"Renamed"}, "description": {"changed"}})
	renameBody, _ := responseBody(protectedRename)
	if protectedRename.StatusCode != http.StatusConflict || !strings.Contains(string(renameBody), "protected Super Admin role") {
		t.Fatalf("rename protected role response=%d body=%s", protectedRename.StatusCode, renameBody)
	}
	protectedDelete := postForm(t, client, server, "/admin/components/admins/roles/"+admin.SuperAdminRoleID+"/delete", "/admin/components/admins/roles/"+admin.SuperAdminRoleID+"/delete", url.Values{})
	protectedDeleteBody, _ := responseBody(protectedDelete)
	if protectedDelete.StatusCode != http.StatusConflict || !strings.Contains(string(protectedDeleteBody), "protected Super Admin role") {
		t.Fatalf("delete protected role response=%d body=%s", protectedDelete.StatusCode, protectedDeleteBody)
	}
	protectedPermission := postForm(t, client, server, "/admin/components/admins/roles/"+admin.SuperAdminRoleID+"/permissions", "/admin/components/admins/roles/"+admin.SuperAdminRoleID+"/permissions/assign", url.Values{"permission_key": {"admin.admins.read"}})
	permissionBody, _ := responseBody(protectedPermission)
	if protectedPermission.StatusCode != http.StatusConflict || !strings.Contains(string(permissionBody), "protected Super Admin role") {
		t.Fatalf("assign protected role permission response=%d body=%s", protectedPermission.StatusCode, permissionBody)
	}
	unchanged, err := provider.GetRole(context.Background(), admin.SuperAdminRoleID)
	if err != nil || unchanged.Name != admin.SuperAdminRoleName {
		t.Fatalf("protected role changed: %+v err=%v", unchanged, err)
	}
	active, err := provider.GetAdmin(context.Background(), super.ID)
	if err != nil || !active.Active {
		t.Fatalf("Super Admin account changed: %+v err=%v", active, err)
	}
	roles, err := provider.GetAdminRoles(context.Background(), super.ID, admin.Page{Limit: 10})
	if err != nil || len(roles) != 1 || roles[0].ID != admin.SuperAdminRoleID {
		t.Fatalf("protected Super Admin assignment changed: roles=%+v err=%v", roles, err)
	}
}

func responseBody(resp *http.Response) ([]byte, error) {
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	return body, err
}

func TestLargeRolePermissionCollections(t *testing.T) {
	definitions := make([]admin.PermissionDefinition, 55)
	for i := range definitions {
		definitions[i] = admin.PermissionDefinition{Key: fmt.Sprintf("components.dashboard.permission.%03d", i), Name: fmt.Sprintf("Permission %03d", i), Description: "Large collection fixture"}
	}
	fixture := permissionDefinitionsFixture{definitions: definitions}
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil, fixture)
	client := dashboardClient(t, server)
	loginForTest(t, client, server, "/admin")
	account, err := provider.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: "large-roles@example.test", Name: "Large Collection", Password: "large roles password"})
	if err != nil {
		t.Fatal(err)
	}
	roles := make([]admin.AdminRole, 55)
	for i := range roles {
		roles[i], err = provider.CreateRole(context.Background(), admin.CreateRoleInput{Name: fmt.Sprintf("Large Role %03d", i)})
		if err != nil {
			t.Fatal(err)
		}
		if i < 55 {
			if err := provider.AssignRole(context.Background(), account.ID, roles[i].ID); err != nil {
				t.Fatal(err)
			}
		}
		if err := provider.AssignPermission(context.Background(), roles[i].ID, definitions[i].Key); err != nil {
			t.Fatal(err)
		}
	}
	choiceAccount, err := provider.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: "role-choice@example.test", Name: "Role Choice", Password: "role choice password"})
	if err != nil {
		t.Fatal(err)
	}
	rolesPage := getBody(t, client, server.URL+"/admin/components/admins/roles?page=3&per_page=25")
	if rolesPage.StatusCode != http.StatusOK || !strings.Contains(rolesPage.Body, "Large Role 054") {
		t.Fatalf("later role page: %d %s", rolesPage.StatusCode, rolesPage.Body)
	}
	permissionsPage := getBody(t, client, server.URL+"/admin/components/admins/permissions?page=3&per_page=25")
	if permissionsPage.StatusCode != http.StatusOK || !strings.Contains(permissionsPage.Body, definitions[54].Key) {
		t.Fatalf("later permission page: %d %s", permissionsPage.StatusCode, permissionsPage.Body)
	}
	accountRoles := getBody(t, client, server.URL+"/admin/components/admins/accounts/"+account.ID+"/roles?page=3&per_page=25")
	if accountRoles.StatusCode != http.StatusOK || !strings.Contains(accountRoles.Body, "Large Role 054") {
		t.Fatalf("later account role page: %d %s", accountRoles.StatusCode, accountRoles.Body)
	}
	effective := getBody(t, client, server.URL+"/admin/components/admins/accounts/"+account.ID+"/permissions?page=3&per_page=25")
	if effective.StatusCode != http.StatusOK || !strings.Contains(effective.Body, definitions[54].Key) {
		t.Fatalf("later effective permission page: %d %s", effective.StatusCode, effective.Body)
	}
	choice := getBody(t, client, server.URL+"/admin/components/admins/accounts/"+choiceAccount.ID+"/roles?choice_page=3&choice_per_page=25")
	if choice.StatusCode != http.StatusOK || !strings.Contains(choice.Body, roles[54].ID) {
		t.Fatalf("later role choice page: %d %s", choice.StatusCode, choice.Body)
	}
	choiceRole, err := provider.CreateRole(context.Background(), admin.CreateRoleInput{Name: "Later Permission Choice"})
	if err != nil {
		t.Fatal(err)
	}
	permissionChoices := getBody(t, client, server.URL+"/admin/components/admins/roles/"+choiceRole.ID+"/permissions?choice_page=3&choice_per_page=25")
	if permissionChoices.StatusCode != http.StatusOK || !strings.Contains(permissionChoices.Body, definitions[54].Key) {
		t.Fatalf("later permission choice page: %d %s", permissionChoices.StatusCode, permissionChoices.Body)
	}
	assignRole := postForm(t, client, server, "/admin/components/admins/accounts/"+choiceAccount.ID+"/roles?choice_page=3&choice_per_page=25", "/admin/components/admins/accounts/"+choiceAccount.ID+"/roles/assign?choice_page=3&choice_per_page=25", url.Values{"role_id": {roles[54].ID}})
	assignRoleBody, _ := io.ReadAll(assignRole.Body)
	assignRole.Body.Close()
	if assignRole.StatusCode != http.StatusSeeOther || !strings.Contains(assignRole.Header.Get("Location"), "choice_page=3") {
		t.Fatalf("assign later role response=%d location=%q body=%s", assignRole.StatusCode, assignRole.Header.Get("Location"), assignRoleBody)
	}
	assignedRoles, err := provider.GetAdminRoles(context.Background(), choiceAccount.ID, admin.Page{Limit: 10})
	if err != nil || len(assignedRoles) != 1 || assignedRoles[0].ID != roles[54].ID {
		t.Fatalf("later role choice assignment=%+v err=%v", assignedRoles, err)
	}
	assignedPermissions := postForm(t, client, server, "/admin/components/admins/roles/"+choiceRole.ID+"/permissions?choice_page=3&choice_per_page=25", "/admin/components/admins/roles/"+choiceRole.ID+"/permissions/assign?choice_page=3&choice_per_page=25", url.Values{"permission_key": {definitions[54].Key}})
	assignedPermissionBody, _ := io.ReadAll(assignedPermissions.Body)
	assignedPermissions.Body.Close()
	if assignedPermissions.StatusCode != http.StatusSeeOther || !strings.Contains(assignedPermissions.Header.Get("Location"), "choice_page=3") {
		t.Fatalf("assign later permission page status=%d location=%q body=%s", assignedPermissions.StatusCode, assignedPermissions.Header.Get("Location"), assignedPermissionBody)
	}
	assignedPermissionRows, err := provider.GetRolePermissions(context.Background(), choiceRole.ID, admin.Page{Limit: 10})
	if err != nil || len(assignedPermissionRows) != 1 || assignedPermissionRows[0].Key != definitions[54].Key {
		t.Fatalf("later permission choice assignment=%+v err=%v", assignedPermissionRows, err)
	}
}

func TestRolePermissionEndpointAuthorization(t *testing.T) {
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil)
	account, err := provider.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: "authorization-target@example.test", Name: "Target", Password: "authorization target password"})
	if err != nil {
		t.Fatal(err)
	}
	grants := [][]string{nil, {"admin.roles.read"}, {"admin.roles.write"}, {"admin.admins.read"}, {"admin.admins.write"}, {"admin.permissions.read"}, {"admin.permissions.assign"}, {"admin.roles.read", "admin.permissions.assign"}, {"admin.admins.read", "admin.roles.read"}, {"admin.admins.write", "admin.roles.write"}, {"admin.admins.read", "admin.permissions.read"}, {"admin.roles.read", "admin.permissions.read"}, {"admin.admins.read", "admin.admins.write", "admin.roles.read", "admin.roles.write", "admin.permissions.read", "admin.permissions.assign"}}
	types := []struct {
		method, path string
		form         url.Values
		required     []string
		expected     int
	}{
		{http.MethodGet, "/roles", nil, []string{"admin.roles.read"}, 200},
		{http.MethodGet, "/roles/new", nil, []string{"admin.roles.write"}, 200},
		{http.MethodGet, "/roles/missing-role", nil, []string{"admin.roles.read"}, 404},
		{http.MethodPost, "/roles", url.Values{}, []string{"admin.roles.write"}, 422},
		{http.MethodPost, "/roles/missing-role/edit", url.Values{}, []string{"admin.roles.write"}, 404},
		{http.MethodGet, "/roles/missing-role/delete", nil, []string{"admin.roles.write"}, 404},
		{http.MethodPost, "/roles/missing-role/delete", url.Values{}, []string{"admin.roles.write"}, 404},
		{http.MethodGet, "/accounts/TARGET/roles", nil, []string{"admin.admins.read", "admin.roles.read"}, 200},
		{http.MethodPost, "/accounts/TARGET/roles/assign", url.Values{"role_id": {"missing-role"}}, []string{"admin.admins.write", "admin.roles.write"}, 404},
		{http.MethodPost, "/accounts/TARGET/roles/missing-role/remove", url.Values{}, []string{"admin.admins.write", "admin.roles.write"}, 404},
		{http.MethodGet, "/permissions", nil, []string{"admin.permissions.read"}, 200},
		{http.MethodGet, "/roles/missing-role/permissions", nil, []string{"admin.roles.read", "admin.permissions.read"}, 404},
		{http.MethodGet, "/accounts/TARGET/permissions", nil, []string{"admin.admins.read", "admin.permissions.read"}, 200},
		{http.MethodPost, "/roles/missing-role/permissions/assign", url.Values{"permission_key": {"admin.admins.read"}}, []string{"admin.permissions.assign", "admin.roles.read"}, 404},
		{http.MethodPost, "/roles/missing-role/permissions/remove", url.Values{"permission_key": {"admin.admins.read"}}, []string{"admin.permissions.assign", "admin.roles.read"}, 404},
	}
	for i, required := range grants {
		name := fmt.Sprintf("grant-set-%02d", i)
		user, err := provider.CreateAdmin(context.Background(), admin.CreateAdminInput{Email: name + "@example.test", Name: name, Password: "grant matrix password"})
		if err != nil {
			t.Fatal(err)
		}
		if len(required) > 0 {
			role, err := provider.CreateRole(context.Background(), admin.CreateRoleInput{Name: "Grant role " + name})
			if err != nil {
				t.Fatal(err)
			}
			if err := provider.AssignRole(context.Background(), user.ID, role.ID); err != nil {
				t.Fatal(err)
			}
			for _, key := range required {
				if err := provider.AssignPermission(context.Background(), role.ID, key); err != nil {
					t.Fatal(err)
				}
			}
		}
		client := dashboardClient(t, server)
		loginForCredentials(t, client, server, "/admin", user.Email, "grant matrix password")
		token := csrfFieldFromPage(t, client, server.URL+"/admin/overview")
		overview := getBody(t, client, server.URL+"/admin/overview")
		canReadRoles, _ := provider.HasPermission(context.Background(), user.ID, "admin.roles.read")
		canWriteRoles, _ := provider.HasPermission(context.Background(), user.ID, "admin.roles.write")
		if strings.Contains(overview.Body, `href="/admin/components/admins/roles"`) != canReadRoles || strings.Contains(overview.Body, "Create role") != canWriteRoles {
			t.Errorf("role navigation visibility read=%v write=%v", canReadRoles, canWriteRoles)
		}
		for _, tc := range types {
			path := strings.ReplaceAll(tc.path, "TARGET", account.ID)
			var response *http.Response
			if tc.method == http.MethodGet {
				var e error
				response, e = client.Get(server.URL + "/admin/components/admins" + path)
				if e != nil {
					t.Fatal(e)
				}
			} else {
				response = requestWithOrigin(t, client, server.URL, tc.method, "/admin/components/admins"+path, tc.form, token)
			}
			response.Body.Close()
			allowed := true
			for _, key := range tc.required {
				ok, e := provider.HasPermission(context.Background(), user.ID, key)
				if e != nil {
					t.Fatal(e)
				}
				if !ok {
					allowed = false
				}
			}
			want := http.StatusForbidden
			if allowed {
				want = tc.expected
			}
			if response.StatusCode != want {
				t.Errorf("grants=%v %s %s status=%d want=%d", required, tc.method, path, response.StatusCode, want)
			}
		}
	}
}

func csrfFieldFromPage(t *testing.T, client *http.Client, target string) string {
	t.Helper()
	page, err := client.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	return csrfField(string(body))
}

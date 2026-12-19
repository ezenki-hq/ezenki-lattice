package dashboard

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/admin"
)

func TestAdministratorManagementFlow(t *testing.T) {
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil)
	client := dashboardClient(t, server)
	loginForTest(t, client, server, "/admin")
	listing := getBody(t, client, server.URL+"/admin/components/admins/accounts")
	if listing.StatusCode != http.StatusOK || !strings.Contains(listing.Body, "root@example.test") {
		t.Fatalf("administrator listing: %d %s", listing.StatusCode, listing.Body)
	}
	filtered := getBody(t, client, server.URL+"/admin/components/admins/accounts?q=root@example.test&page=1")
	if filtered.StatusCode != http.StatusOK || !strings.Contains(filtered.Body, "root@example.test") {
		t.Fatalf("filtered listing: %d %s", filtered.StatusCode, filtered.Body)
	}
	empty := getBody(t, client, server.URL+"/admin/components/admins/accounts?q=no-such-administrator")
	if empty.StatusCode != http.StatusOK || !strings.Contains(empty.Body, "No administrators match this search") {
		t.Fatalf("empty search: %d %s", empty.StatusCode, empty.Body)
	}
	create := postForm(t, client, server, "/admin/components/admins/accounts/new", "/admin/components/admins/accounts", url.Values{"email": {"alice@example.test"}, "name": {"Alice Admin"}, "password": {"alice secure password"}, "confirm_password": {"alice secure password"}})
	if create.StatusCode != http.StatusSeeOther || create.Header.Get("Location") == "" {
		t.Fatalf("create response: %d %v", create.StatusCode, create.Header)
	}
	resp, _, err := provider.SearchAdmins(context.Background(), "alice@example.test", admin.Page{Limit: 10})
	if err != nil || len(resp) != 1 {
		t.Fatalf("created admin count=%d err=%v", len(resp), err)
	}
	account := resp[0]
	detail := getBody(t, client, server.URL+"/admin/components/admins/accounts/"+account.ID)
	if detail.StatusCode != http.StatusOK || !strings.Contains(detail.Body, "Alice Admin") {
		t.Fatalf("account detail: %d %s", detail.StatusCode, detail.Body)
	}
	newName := "Alice Updated"
	edit := postForm(t, client, server, "/admin/components/admins/accounts/"+account.ID+"/edit", "/admin/components/admins/accounts/"+account.ID+"/edit", url.Values{"name": {newName}, "email": {account.Email}, "active": {"true"}})
	if edit.StatusCode != http.StatusSeeOther {
		t.Fatalf("edit response: %d %v", edit.StatusCode, edit.Header)
	}
	stored, err := provider.GetAdmin(context.Background(), account.ID)
	if err != nil || stored.Name != newName {
		t.Fatalf("updated administrator=%+v err=%v", stored, err)
	}
	reset := postForm(t, client, server, "/admin/components/admins/accounts/"+account.ID+"/password", "/admin/components/admins/accounts/"+account.ID+"/password", url.Values{"password": {"new alice password"}, "confirm_password": {"new alice password"}})
	if reset.StatusCode != http.StatusSeeOther {
		t.Fatalf("password reset response: %d %v", reset.StatusCode, reset.Header)
	}
	deactivate := postForm(t, client, server, "/admin/components/admins/accounts/"+account.ID+"/edit", "/admin/components/admins/accounts/"+account.ID+"/edit", url.Values{"name": {newName}, "email": {account.Email}, "active": {"false"}})
	if deactivate.StatusCode != http.StatusSeeOther {
		t.Fatalf("deactivate response: %d %v", deactivate.StatusCode, deactivate.Header)
	}
	stored, _ = provider.GetAdmin(context.Background(), account.ID)
	if stored.Active {
		t.Fatal("administrator remains active")
	}
	inactiveListing := getBody(t, client, server.URL+"/admin/components/admins/accounts?q=alice@example.test")
	if inactiveListing.StatusCode != http.StatusOK || !strings.Contains(inactiveListing.Body, "Inactive") {
		t.Fatalf("inactive status was not rendered: %d %s", inactiveListing.StatusCode, inactiveListing.Body)
	}
	activate := postForm(t, client, server, "/admin/components/admins/accounts/"+account.ID+"/edit", "/admin/components/admins/accounts/"+account.ID+"/edit", url.Values{"name": {newName}, "email": {account.Email}, "active": {"true"}})
	if activate.StatusCode != http.StatusSeeOther {
		t.Fatalf("reactivate response: %d %v", activate.StatusCode, activate.Header)
	}
	loginForCredentials(t, dashboardClient(t, server), server, "/admin", account.Email, "new alice password")
	confirm := getBody(t, client, server.URL+"/admin/components/admins/accounts/"+account.ID+"/delete")
	deleted := postForm(t, client, server, "/admin/components/admins/accounts/"+account.ID+"/delete", "/admin/components/admins/accounts/"+account.ID+"/delete", url.Values{})
	if confirm.StatusCode != http.StatusOK {
		t.Fatalf("delete confirmation status=%d", confirm.StatusCode)
	}
	if deleted.StatusCode != http.StatusSeeOther {
		t.Fatalf("delete response: %d %v", deleted.StatusCode, deleted.Header)
	}
	if _, err := provider.GetAdmin(context.Background(), account.ID); err != admin.ErrNotFound {
		t.Fatalf("deleted account error=%v", err)
	}
	hx := postForm(t, client, server, "/admin/components/admins/accounts/new", "/admin/components/admins/accounts", url.Values{"email": {"hx@example.test"}, "name": {"HX Admin"}, "password": {"hx secure password"}, "confirm_password": {"hx secure password"}})
	if hx.StatusCode != http.StatusSeeOther {
		t.Fatalf("normal POST expected PRG, got %d", hx.StatusCode)
	}
	page, err := client.Get(server.URL + "/admin/components/admins/accounts/new")
	if err != nil {
		t.Fatal(err)
	}
	pageBody, _ := io.ReadAll(page.Body)
	page.Body.Close()
	form := url.Values{"email": {"hx-fragment@example.test"}, "name": {"HTMX Admin"}, "password": {"htmx secure password"}, "confirm_password": {"htmx secure password"}, "csrf_token": {csrfField(string(pageBody))}}
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/admin/components/admins/accounts", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", server.URL)
	req.Header.Set("Referer", server.URL+"/admin/components/admins/accounts/new")
	req.Header.Set("HX-Request", "true")
	hxResponse, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	hxResponse.Body.Close()
	if hxResponse.StatusCode != http.StatusOK || hxResponse.Header.Get("HX-Location") == "" {
		t.Fatalf("HTMX create response=%d HX-Location=%q", hxResponse.StatusCode, hxResponse.Header.Get("HX-Location"))
	}
}

func TestAdministratorInputAndPagination(t *testing.T) {
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil)
	client := dashboardClient(t, server)
	loginForTest(t, client, server, "/admin")
	bad := postForm(t, client, server, "/admin/components/admins/accounts", "/admin/components/admins/accounts", url.Values{"email": {"Root Admin <root@example.test>"}, "name": {" "}, "password": {"secret"}, "confirm_password": {"different"}})
	badBody, _ := io.ReadAll(bad.Body)
	bad.Body.Close()
	if bad.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(badBody), "email") || strings.Contains(string(badBody), "value=\"secret\"") {
		t.Fatalf("invalid form: %d %s", bad.StatusCode, badBody)
	}
	for _, query := range []string{"page=0", "page=nope", "page=1&page=2", "per_page=200"} {
		response, err := client.Get(server.URL + "/admin/components/admins/accounts?" + query)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("query %q status=%d", query, response.StatusCode)
		}
	}
	missing, err := client.Get(server.URL + "/admin/components/admins/accounts/missing-id")
	if err != nil {
		t.Fatal(err)
	}
	missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing account status=%d", missing.StatusCode)
	}
	roots, err := provider.ListAdmins(t.Context(), admin.Page{Limit: 10})
	if err != nil || len(roots) == 0 {
		t.Fatalf("load Super Admin: rows=%d err=%v", len(roots), err)
	}
	lastSuper := postForm(t, client, server, "/admin/components/admins/accounts/"+roots[0].ID+"/edit", "/admin/components/admins/accounts/"+roots[0].ID+"/edit", url.Values{"email": {roots[0].Email}, "name": {roots[0].Name}, "active": {"false"}})
	lastSuperBody, _ := io.ReadAll(lastSuper.Body)
	lastSuper.Body.Close()
	if lastSuper.StatusCode != http.StatusConflict || !strings.Contains(string(lastSuperBody), "last active Super Admin") {
		t.Fatalf("last Super Admin response=%d body=%s", lastSuper.StatusCode, lastSuperBody)
	}
	duplicate := postForm(t, client, server, "/admin/components/admins/accounts/new", "/admin/components/admins/accounts", url.Values{"email": {roots[0].Email}, "name": {"Duplicate"}, "password": {"duplicate password"}, "confirm_password": {"duplicate password"}})
	duplicateBody, _ := io.ReadAll(duplicate.Body)
	duplicate.Body.Close()
	if duplicate.StatusCode != http.StatusServiceUnavailable || strings.Contains(strings.ToLower(string(duplicateBody)), "unique constraint") {
		t.Fatalf("duplicate database response=%d body=%s", duplicate.StatusCode, duplicateBody)
	}
	page, err := client.Get(server.URL + "/admin/components/admins/accounts/new")
	if err != nil {
		t.Fatal(err)
	}
	pageBody, _ := io.ReadAll(page.Body)
	page.Body.Close()
	large := url.Values{"email": {"large@example.test"}, "name": {"Large form"}, "password": {strings.Repeat("x", (1<<20)+1)}, "confirm_password": {"x"}, "csrf_token": {csrfField(string(pageBody))}}
	largeRequest, _ := http.NewRequest(http.MethodPost, server.URL+"/admin/components/admins/accounts", strings.NewReader(large.Encode()))
	largeRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	largeRequest.Header.Set("Origin", server.URL)
	largeRequest.Header.Set("Referer", server.URL+"/admin/components/admins/accounts/new")
	largeResponse, err := client.Do(largeRequest)
	if err != nil {
		t.Fatal(err)
	}
	largeBody, _ := io.ReadAll(largeResponse.Body)
	largeResponse.Body.Close()
	if largeResponse.StatusCode < 400 || largeResponse.StatusCode >= 500 || strings.Contains(strings.ToLower(string(largeBody)), "panic") {
		t.Fatalf("oversized management form response=%d body=%s", largeResponse.StatusCode, largeBody)
	}
	malformed, _ := http.NewRequest(http.MethodPost, server.URL+"/admin/components/admins/accounts", strings.NewReader("email=%ZZ"))
	malformed.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	malformed.Header.Set("Origin", server.URL)
	malformed.Header.Set("Referer", server.URL+"/admin/components/admins/accounts/new")
	malformed.Header.Set("X-CSRF-Token", csrfField(string(pageBody)))
	malformedResponse, err := client.Do(malformed)
	if err != nil {
		t.Fatal(err)
	}
	malformedBody, _ := io.ReadAll(malformedResponse.Body)
	malformedResponse.Body.Close()
	if malformedResponse.StatusCode < 400 || malformedResponse.StatusCode >= 500 || strings.Contains(strings.ToLower(string(malformedBody)), "panic") {
		t.Fatalf("malformed management form response=%d body=%s", malformedResponse.StatusCode, malformedBody)
	}
}

func TestAdminOperationErrorsStayUsefulAndSafe(t *testing.T) {
	resources := newAdministration(stubAdmin{}, stubAdmin{}).(ResourceProvider).DashboardResources()
	templates, err := prepareResources("admins", resources)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &ComponentContext{componentID: "admins", basePath: "/admin", applicationName: "Test", templates: templates}
	for _, tc := range []struct {
		err      error
		status   int
		contains string
	}{{admin.ErrLastSuperAdmin, http.StatusConflict, "last active Super Admin"}, {admin.ErrProtectedRole, http.StatusConflict, "protected Super Admin access"}, {admin.ErrInvalidInput, http.StatusUnprocessableEntity, "Check the administrator details"}, {errors.New("UNIQUE constraint failed: secret_table.password_hash"), http.StatusServiceUnavailable, "The request could not be completed"}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/admin/components/admins/accounts", nil)
		handleAdminOperationError(ctx, w, r, tc.err)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "secret_table") || !strings.Contains(w.Body.String(), tc.contains) {
			t.Errorf("error %v produced status=%d body=%s", tc.err, w.Code, w.Body.String())
		}
	}
}

func TestAccountEndpointAuthorization(t *testing.T) {
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil)
	rootClient := dashboardClient(t, server)
	loginForTest(t, rootClient, server, "/admin")
	rootRows, err := provider.ListAdmins(t.Context(), admin.Page{Limit: 10})
	if err != nil || len(rootRows) == 0 {
		t.Fatalf("root account lookup: rows=%d err=%v", len(rootRows), err)
	}
	createRole := func(name string, accountID string, permissions ...string) {
		t.Helper()
		role, err := provider.CreateRole(t.Context(), admin.CreateRoleInput{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		if err := provider.AssignRole(t.Context(), accountID, role.ID); err != nil {
			t.Fatal(err)
		}
		for _, permission := range permissions {
			if err := provider.AssignPermission(t.Context(), role.ID, permission); err != nil {
				t.Fatal(err)
			}
		}
	}
	readOnly, err := provider.CreateAdmin(t.Context(), admin.CreateAdminInput{Email: "reader@example.test", Name: "Reader", Password: "reader password"})
	if err != nil {
		t.Fatal(err)
	}
	createRole("Account readers", readOnly.ID, "admin.admins.read")
	writeOnly, err := provider.CreateAdmin(t.Context(), admin.CreateAdminInput{Email: "writer@example.test", Name: "Writer", Password: "writer password"})
	if err != nil {
		t.Fatal(err)
	}
	createRole("Account writers", writeOnly.ID, "admin.admins.write")
	allAccess, err := provider.CreateAdmin(t.Context(), admin.CreateAdminInput{Email: "manager@example.test", Name: "Manager", Password: "manager password"})
	if err != nil {
		t.Fatal(err)
	}
	createRole("Account managers", allAccess.ID, "admin.admins.read", "admin.admins.write")
	noAccess, err := provider.CreateAdmin(t.Context(), admin.CreateAdminInput{Email: "noaccess@example.test", Name: "No Access", Password: "no access password"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		user admin.Admin
		want map[string]int
	}{{"none", noAccess, map[string]int{"/": 303, "/accounts": 403, "/accounts/TARGET": 403, "/accounts/new": 403, "/accounts/TARGET/edit": 403, "/accounts/TARGET/delete": 403, "/accounts/TARGET/password": 403, "/profile": 200}}, {"read only", readOnly, map[string]int{"/": 303, "/accounts": 200, "/accounts/TARGET": 200, "/accounts/new": 403, "/accounts/TARGET/edit": 403, "/accounts/TARGET/delete": 403, "/accounts/TARGET/password": 403, "/profile": 200}}, {"write only", writeOnly, map[string]int{"/": 303, "/accounts": 403, "/accounts/TARGET": 403, "/accounts/new": 200, "/accounts/TARGET/edit": 200, "/accounts/TARGET/delete": 200, "/accounts/TARGET/password": 200, "/profile": 200}}, {"all", allAccess, map[string]int{"/": 303, "/accounts": 200, "/accounts/TARGET": 200, "/accounts/new": 200, "/accounts/TARGET/edit": 200, "/accounts/TARGET/delete": 200, "/accounts/TARGET/password": 200, "/profile": 200}}} {
		t.Run(tc.name, func(t *testing.T) {
			target, err := provider.CreateAdmin(t.Context(), admin.CreateAdminInput{Email: tc.user.ID + "-target@example.test", Name: "Managed User", Password: "managed password"})
			if err != nil {
				t.Fatal(err)
			}
			client := dashboardClient(t, server)
			loginForCredentials(t, client, server, "/admin", tc.user.Email, map[string]string{"none": "no access password", "read only": "reader password", "write only": "writer password", "all": "manager password"}[tc.name])
			for rawPath, want := range tc.want {
				path := strings.ReplaceAll(rawPath, "TARGET", target.ID)
				response, err := client.Get(server.URL + "/admin/components/admins" + path)
				if err != nil {
					t.Fatal(err)
				}
				response.Body.Close()
				if response.StatusCode != want {
					t.Errorf("GET %s status=%d want=%d", path, response.StatusCode, want)
				}
			}
			list := getBody(t, client, server.URL+"/admin/components/admins/accounts")
			if tc.name == "read only" && (strings.Contains(list.Body, "Super Admin") || strings.Contains(list.Body, "Account readers")) {
				t.Fatal("administrator listing included role details without role read permission")
			}
			page, err := client.Get(server.URL + "/admin/overview")
			if err != nil {
				t.Fatal(err)
			}
			pageBody, _ := io.ReadAll(page.Body)
			page.Body.Close()
			token := csrfField(string(pageBody))
			if token == "" {
				t.Fatal("overview missing CSRF token")
			}
			for _, path := range []string{"/accounts", "/accounts/" + target.ID + "/edit", "/accounts/" + target.ID + "/password", "/accounts/" + target.ID + "/delete"} {
				form := url.Values{}
				if path == "/accounts" {
					form.Set("email", tc.user.ID+"-created@example.test")
					form.Set("name", "Permission Write")
					form.Set("password", "permission write password")
					form.Set("confirm_password", "permission write password")
				}
				if strings.HasSuffix(path, "/edit") {
					form.Set("email", target.Email)
					form.Set("name", target.Name)
					form.Set("active", "true")
				}
				if strings.HasSuffix(path, "/password") {
					form.Set("password", "forged password")
					form.Set("confirm_password", "forged password")
				}
				response := requestWithOrigin(t, client, server.URL, http.MethodPost, "/admin/components/admins"+path, form, token)
				response.Body.Close()
				want := http.StatusForbidden
				if tc.name == "write only" || tc.name == "all" {
					want = http.StatusSeeOther
				}
				if response.StatusCode != want {
					t.Errorf("POST %s status=%d want=%d", path, response.StatusCode, want)
				}
			}
			if tc.name == "write only" {
				response := postForm(t, client, server, "/admin/components/admins/accounts/new", "/admin/components/admins/accounts", url.Values{"email": {"write-only-extra@example.test"}, "name": {"Write Only Created"}, "password": {"write-only password"}, "confirm_password": {"write-only password"}})
				if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/admin/overview" {
					t.Fatalf("write-only create response=%d location=%q", response.StatusCode, response.Header.Get("Location"))
				}
			}
		})
	}
}

type testHTTPBody struct {
	StatusCode int
	Header     http.Header
	Body       string
}

func getBody(t *testing.T, client *http.Client, target string) testHTTPBody {
	t.Helper()
	resp, err := client.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return testHTTPBody{resp.StatusCode, resp.Header, string(body)}
}
func postForm(t *testing.T, client *http.Client, server *httptest.Server, getPath, postPath string, values url.Values) *http.Response {
	t.Helper()
	page, err := client.Get(server.URL + getPath)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	token := csrfField(string(body))
	if token == "" {
		t.Fatalf("form at %s has no CSRF field: %s", getPath, body)
	}
	return requestWithOrigin(t, client, server.URL, http.MethodPost, postPath, values, token)
}

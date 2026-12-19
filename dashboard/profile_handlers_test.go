package dashboard

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/admin"
)

func TestProfileCannotTargetAnotherAdmin(t *testing.T) {
	server, provider, _ := newAuthFixture(t, Config{BasePath: "/admin"}, nil)
	client := dashboardClient(t, server)
	profileAccount, err := provider.CreateAdmin(t.Context(), admin.CreateAdminInput{Email: "profile@example.test", Name: "Profile User", Password: "profile old password"})
	if err != nil {
		t.Fatal(err)
	}
	loginForCredentials(t, client, server, "/admin", profileAccount.Email, "profile old password")
	page := getBody(t, client, server.URL+"/admin/components/admins/profile")
	if page.StatusCode != http.StatusOK || !strings.Contains(page.Body, "Change your password") {
		t.Fatalf("profile page: %d %s", page.StatusCode, page.Body)
	}
	root, err := provider.ListAdmins(t.Context(), admin.Page{Limit: 10})
	if err != nil || len(root) < 2 {
		t.Fatalf("admins=%d err=%v", len(root), err)
	}
	wrong := postForm(t, client, server, "/admin/components/admins/profile", "/admin/components/admins/profile/password", url.Values{"admin_id": {root[0].ID}, "current_password": {"wrong"}, "password": {"replacement password"}, "confirm_password": {"replacement password"}})
	wrongBody, _ := io.ReadAll(wrong.Body)
	wrong.Body.Close()
	if wrong.StatusCode != http.StatusUnprocessableEntity || strings.Contains(string(wrongBody), "wrong") {
		t.Fatalf("wrong profile password: %d", wrong.StatusCode)
	}
	good := postForm(t, client, server, "/admin/components/admins/profile", "/admin/components/admins/profile/password", url.Values{"admin_id": {root[0].ID}, "current_password": {"profile old password"}, "password": {"replacement password"}, "confirm_password": {"replacement password"}})
	if good.StatusCode != http.StatusSeeOther {
		t.Fatalf("profile password response %d", good.StatusCode)
	}
	loginForCredentials(t, dashboardClient(t, server), server, "/admin", profileAccount.Email, "replacement password")
	loginForCredentials(t, dashboardClient(t, server), server, "/admin", root[0].Email, "correct horse battery staple")
}

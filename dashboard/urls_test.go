package dashboard

import "testing"

func TestDashboardURLBoundaries(t *testing.T) {
	for _, tc := range []struct{ base, path, want string }{
		{"/ops/lattice", "components/admins/accounts?q=alice", "/ops/lattice/components/admins/accounts?q=alice"},
		{"/admin", "overview", "/admin/overview"},
	} {
		got, err := resolveURL(tc.base, tc.path)
		if err != nil || got != tc.want {
			t.Errorf("resolveURL(%q,%q)=(%q,%v), want %q", tc.base, tc.path, got, err, tc.want)
		}
	}
	for _, path := range []string{"//evil.test", "https://evil.test", "/ops/lattice-other/", "../login", "%2e%2e/login", "x%2fy", "x\\y", "x\r\nLocation: https://evil.test"} {
		if got, err := resolveURL("/ops/lattice", path); err == nil {
			t.Errorf("resolveURL accepted %q as %q", path, got)
		}
	}
}

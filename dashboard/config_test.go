package dashboard

import (
	"testing"
	"testing/fstest"
)

func TestConfigDefaultsAndSnapshot(t *testing.T) {
	keys := []string{"admin"}
	key := []byte("0123456789abcdef0123456789abcdef")
	cfg, err := normalizeConfig(Config{BasePath: "/ops/lattice/", EndpointKeys: keys, CSRFKey: key})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BasePath != "/ops/lattice" || cfg.ApplicationName != "Ezenki Lattice" || cfg.DefaultLandingPage != "overview" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	keys[0] = "changed"
	key[0] = 'x'
	if cfg.EndpointKeys[0] != "admin" || cfg.CSRFKey[0] != '0' {
		t.Fatal("configuration retained caller-owned slice")
	}
	if _, err := normalizeConfig(Config{CSRFKey: make([]byte, 32), Branding: Branding{FS: fstest.MapFS{"logo.svg": {Data: []byte("logo")}}, Logo: "logo.svg", Favicon: "missing.svg"}}); err == nil {
		t.Fatal("accepted missing favicon")
	}
}

func TestConfigRejectsUnsafePaths(t *testing.T) {
	base := []string{"/", "relative", "/a//b", "/a/../b", "/a\\b", "/a%2fb", "/a?b", "/a#b", "/a/{id}", "/a/*", "/a/\nb"}
	for _, value := range base {
		t.Run("base "+value, func(t *testing.T) {
			if _, err := normalizeConfig(Config{BasePath: value, CSRFKey: make([]byte, 32)}); err == nil {
				t.Fatalf("accepted unsafe base path %q", value)
			}
		})
	}
	for _, value := range []string{"/components/admins", "//evil.test", "https://evil.test", "../login", "components/%2e%2e/login", "components/admins#fragment", "login?return=overview", "logout?next=overview", "assets/dashboard/dashboard.css?return=overview"} {
		t.Run("landing "+value, func(t *testing.T) {
			if _, err := normalizeConfig(Config{DefaultLandingPage: value, CSRFKey: make([]byte, 32)}); err == nil {
				t.Fatalf("accepted unsafe landing path %q", value)
			}
		})
	}
	if _, err := normalizeConfig(Config{DefaultLandingPage: "login", CSRFKey: make([]byte, 32)}); err == nil {
		t.Fatal("accepted auth landing loop")
	}
}

func TestConfigEndpointKeysAndCSRF(t *testing.T) {
	for _, cfg := range []Config{
		{CSRFKey: make([]byte, 31)}, {CSRFKey: make([]byte, 33)},
		{CSRFKey: make([]byte, 32), EndpointKeys: []string{"admin", "admin"}},
		{CSRFKey: make([]byte, 32), EndpointKeys: []string{" "}},
	} {
		if _, err := normalizeConfig(cfg); err == nil {
			t.Fatalf("accepted invalid config %+v", cfg)
		}
	}
	if _, err := normalizeConfig(Config{CSRFKey: make([]byte, 32), EndpointKeys: []string{}}); err != nil {
		t.Fatalf("empty listener keys: %v", err)
	}
}

package admin

import (
	"bytes"
	"testing"
	"time"
)

func TestConfigValidationAndCopy(t *testing.T) {
	secret := make([]byte, 32)
	cfg := Config{JWTSigningSecret: secret, JWTIssuer: "lattice", AccessTokenLifetime: time.Hour, AuthenticationAttemptExpiration: time.Minute}
	created, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	secret[0] = 1
	if created == nil {
		t.Fatal("New returned nil module")
	}
	if !bytes.Equal(created.(*module).config.JWTSigningSecret, make([]byte, 32)) {
		t.Fatal("New did not copy signing secret")
	}
	bad := cfg
	bad.JWTSigningSecret = []byte("short")
	if _, err := New(bad); err == nil {
		t.Fatal("accepted weak signing secret")
	}
	bad = cfg
	bad.AuthenticationPipeline = []string{"step", "step"}
	if _, err := New(bad); err == nil {
		t.Fatal("accepted duplicate pipeline keys")
	}
	bad = cfg
	bad.InitialSuperAdmin = &InitialSuperAdminConfig{Email: "root@example.com", Name: string(make([]byte, 256)), Password: "secret"}
	if _, err := New(bad); err == nil {
		t.Fatal("accepted an initial administrator name beyond the model limit")
	}
}

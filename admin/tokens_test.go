package admin

import (
	"context"
	"github.com/golang-jwt/jwt/v5"
	"strings"
	"testing"
	"time"
)

func TestTokenPayloadAndValidation(t *testing.T) {
	m := preparedAdmin(t)
	a, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "token@example.com", Name: "Token", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := m.GenerateToken(context.Background(), a.ID, TokenOptions{Payload: map[string]any{"tenant": "blue"}})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := m.ValidateToken(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Subject != a.ID || string(claims.Payload) != "{\"tenant\":\"blue\"}" {
		t.Fatalf("claims=%+v payload=%s", claims, claims.Payload)
	}
	inactive := false
	m.UpdateAdmin(context.Background(), a.ID, UpdateAdminInput{Active: &inactive})
	if _, err := m.ValidateToken(context.Background(), token); err != nil {
		t.Fatal("cryptographic validation consulted current admin state", err)
	}
}
func TestTokenRejectsExpiredAndBadIssuer(t *testing.T) {
	m := preparedAdmin(t)
	now := time.Now()
	base := jwt.RegisteredClaims{Subject: "id", Issuer: "wrong", IssuedAt: jwt.NewNumericDate(now.Add(-time.Hour)), ExpiresAt: jwt.NewNumericDate(now.Add(-time.Minute)), ID: "jti"}
	raw, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, base).SignedString(m.config.JWTSigningSecret)
	if _, err := m.ValidateToken(context.Background(), raw); err == nil {
		t.Fatal("accepted expired token with bad issuer")
	}
	valid := jwt.RegisteredClaims{Subject: "id", Issuer: "test", IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)), ID: "jti"}
	badSignature, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, valid).SignedString([]byte("wrong secret"))
	if _, err := m.ValidateToken(context.Background(), badSignature); err == nil {
		t.Fatal("accepted invalid signature")
	}
	if _, err := m.ValidateToken(context.Background(), strings.TrimSpace("bad")); err == nil {
		t.Fatal("accepted malformed token")
	}
}

func TestValidateTokenRejectsAlgorithmsAndMissingClaims(t *testing.T) {
	m := preparedAdmin(t)
	now := time.Now().UTC()
	valid := jwt.RegisteredClaims{
		Subject: "admin-id", Issuer: "test", IssuedAt: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)), ID: "token-id",
	}
	sign := func(method jwt.SigningMethod, claims jwt.Claims, key any) string {
		t.Helper()
		raw, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for _, tc := range []struct {
		name  string
		token string
	}{
		{name: "HS512", token: sign(jwt.SigningMethodHS512, valid, m.config.JWTSigningSecret)},
		{name: "none", token: sign(jwt.SigningMethodNone, valid, jwt.UnsafeAllowNoneSignatureType)},
		{name: "future issued at", token: sign(jwt.SigningMethodHS256, jwt.RegisteredClaims{
			Subject: valid.Subject, Issuer: valid.Issuer, IssuedAt: jwt.NewNumericDate(now.Add(time.Hour)),
			ExpiresAt: jwt.NewNumericDate(now.Add(2 * time.Hour)), ID: valid.ID,
		}, m.config.JWTSigningSecret)},
		{name: "missing subject", token: sign(jwt.SigningMethodHS256, jwt.RegisteredClaims{Issuer: valid.Issuer, IssuedAt: valid.IssuedAt, ExpiresAt: valid.ExpiresAt, ID: valid.ID}, m.config.JWTSigningSecret)},
		{name: "missing issuer", token: sign(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: valid.Subject, IssuedAt: valid.IssuedAt, ExpiresAt: valid.ExpiresAt, ID: valid.ID}, m.config.JWTSigningSecret)},
		{name: "missing issued at", token: sign(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: valid.Subject, Issuer: valid.Issuer, ExpiresAt: valid.ExpiresAt, ID: valid.ID}, m.config.JWTSigningSecret)},
		{name: "missing expiration", token: sign(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: valid.Subject, Issuer: valid.Issuer, IssuedAt: valid.IssuedAt, ID: valid.ID}, m.config.JWTSigningSecret)},
		{name: "missing token id", token: sign(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: valid.Subject, Issuer: valid.Issuer, IssuedAt: valid.IssuedAt, ExpiresAt: valid.ExpiresAt}, m.config.JWTSigningSecret)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := m.ValidateToken(context.Background(), tc.token); err == nil {
				t.Fatal("accepted invalid token")
			}
		})
	}
}

func TestGenerateTokenDurationAndUniqueID(t *testing.T) {
	m := preparedAdmin(t)
	a, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "duration@example.com", Name: "Duration", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := m.GenerateToken(context.Background(), a.ID, TokenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.GenerateToken(context.Background(), a.ID, TokenOptions{ExpiresIn: 2 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	firstClaims, err := m.ValidateToken(context.Background(), first)
	if err != nil {
		t.Fatal(err)
	}
	secondClaims, err := m.ValidateToken(context.Background(), second)
	if err != nil {
		t.Fatal(err)
	}
	if firstClaims.ExpiresAt.Time.Sub(firstClaims.IssuedAt.Time) != m.config.AccessTokenLifetime {
		t.Fatalf("default lifetime=%s want %s", firstClaims.ExpiresAt.Time.Sub(firstClaims.IssuedAt.Time), m.config.AccessTokenLifetime)
	}
	if secondClaims.ExpiresAt.Time.Sub(secondClaims.IssuedAt.Time) != 2*time.Hour {
		t.Fatalf("custom lifetime=%s", secondClaims.ExpiresAt.Time.Sub(secondClaims.IssuedAt.Time))
	}
	if firstClaims.ID == secondClaims.ID {
		t.Fatal("generated tokens reused a jti")
	}
	inactive := false
	if _, err := m.UpdateAdmin(context.Background(), a.ID, UpdateAdminInput{Active: &inactive}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GenerateToken(context.Background(), a.ID, TokenOptions{}); err != ErrInactive {
		t.Fatalf("inactive administrator token error=%v", err)
	}
}

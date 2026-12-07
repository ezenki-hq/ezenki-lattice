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

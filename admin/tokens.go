package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
	"time"
)

var ErrInvalidToken = errors.New("invalid access token")

func (m *module) GenerateToken(ctx context.Context, id string, options TokenOptions) (string, error) {
	db, err := m.ready(ctx)
	if err != nil {
		return "", err
	}
	var admin adminRecord
	if err := db.First(&admin, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", ErrNotFound
		}
		return "", err
	}
	if !admin.Active {
		return "", ErrInactive
	}
	return m.issueToken(ctx, id, options.ExpiresIn, options.Payload)
}
func (m *module) issueToken(ctx context.Context, id string, duration time.Duration, payload any) (string, error) {
	if duration == 0 {
		duration = m.config.AccessTokenLifetime
	}
	if duration < time.Second {
		return "", ErrInvalidInput
	}
	var raw json.RawMessage
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return "", fmt.Errorf("marshal token payload: %w", err)
		}
		raw = encoded
	}
	now := time.Now().UTC()
	jti, err := newID()
	if err != nil {
		return "", err
	}
	claims := TokenClaims{RegisteredClaims: jwt.RegisteredClaims{Subject: id, Issuer: m.config.JWTIssuer, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(duration)), ID: jti}, Payload: raw}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.config.JWTSigningSecret)
	if err != nil {
		return "", err
	}
	m.publish(ctx, "admin.token.generated", TokenGeneratedEventData{AdminID: id, TokenID: jti, ExpiresAt: now.Add(duration)})
	return signed, nil
}
func (m *module) ValidateToken(_ context.Context, tokenString string) (TokenClaims, error) {
	var claims TokenClaims
	token, err := jwt.ParseWithClaims(tokenString, &claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, ErrInvalidToken
		}
		return m.config.JWTSigningSecret, nil
	}, jwt.WithIssuer(m.config.JWTIssuer), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || token == nil || !token.Valid {
		return TokenClaims{}, ErrInvalidToken
	}
	if claims.Subject == "" || claims.ID == "" || claims.IssuedAt == nil || claims.ExpiresAt == nil || !claims.ExpiresAt.After(claims.IssuedAt.Time) {
		return TokenClaims{}, ErrInvalidToken
	}
	return claims, nil
}

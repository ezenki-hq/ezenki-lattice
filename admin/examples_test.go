package admin_test

import (
	"context"
	"errors"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
)

func providerUsage(ctx context.Context, manager *core.ModuleManager) error {
	providers := manager.FindModules[admin.AdminProvider]()
	provider, ok := providers["admin"]
	if !ok {
		return errors.New("Admin provider is missing")
	}
	account, err := provider.CreateAdmin(ctx, admin.CreateAdminInput{Email: "operator@example.com", Name: "Operator", Password: "temporary-password"})
	if err != nil {
		return err
	}
	token, err := provider.GenerateToken(ctx, account.ID, admin.TokenOptions{Payload: map[string]string{"application": "example"}})
	if err != nil {
		return err
	}
	_, err = provider.ValidateToken(ctx, token)
	return err
}

func validConfig() admin.Config {
	return admin.Config{JWTSigningSecret: []byte("at-least-32-random-bytes-from-secret-store"), JWTIssuer: "example-app", AccessTokenLifetime: 15 * time.Minute, AuthenticationAttemptExpiration: 5 * time.Minute}
}

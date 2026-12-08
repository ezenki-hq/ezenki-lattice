package admin

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

type InitialSuperAdminConfig struct{ Email, Name, Password string }
type LoginRateLimitConfig struct {
	Disabled         bool
	MaxAttempts      int
	Window           time.Duration
	MaxTrackedEmails int
}
type Config struct {
	InitialSuperAdmin               *InitialSuperAdminConfig
	JWTSigningSecret                []byte
	JWTIssuer                       string
	AccessTokenLifetime             time.Duration
	AuthenticationAttemptExpiration time.Duration
	AuthenticationPipeline          []string
	LoginRateLimit                  LoginRateLimitConfig
}

var (
	ErrNotReady           = errors.New("admin module is not ready")
	ErrInvalidInput       = errors.New("invalid input")
	ErrNotFound           = errors.New("not found")
	ErrConflict           = errors.New("conflict")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInactive           = errors.New("administrator is inactive")
	ErrLastSuperAdmin     = errors.New("cannot remove the last active Super Admin")
	ErrProtectedRole      = errors.New("protected Super Admin role")
)

func validateConfig(cfg Config) error {
	if len(cfg.JWTSigningSecret) < 32 {
		return fmt.Errorf("JWT signing secret must contain at least 32 bytes")
	}
	if strings.TrimSpace(cfg.JWTIssuer) == "" {
		return fmt.Errorf("JWT issuer is required")
	}
	if cfg.AccessTokenLifetime < time.Second {
		return fmt.Errorf("access token lifetime must be at least one second")
	}
	if cfg.AuthenticationAttemptExpiration <= 0 {
		return fmt.Errorf("authentication attempt expiration must be positive")
	}
	seen := make(map[string]struct{}, len(cfg.AuthenticationPipeline))
	for _, key := range cfg.AuthenticationPipeline {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("authentication pipeline keys must not be blank")
		}
		if _, ok := seen[key]; ok {
			return fmt.Errorf("duplicate authentication pipeline key %q", key)
		}
		seen[key] = struct{}{}
	}
	limit := cfg.LoginRateLimit
	if !limit.Disabled && (limit.MaxAttempts < 0 || limit.Window < 0 || limit.MaxTrackedEmails < 0) {
		return fmt.Errorf("login rate limit values cannot be negative")
	}
	if cfg.InitialSuperAdmin != nil {
		if _, err := normalizeEmail(cfg.InitialSuperAdmin.Email); err != nil {
			return fmt.Errorf("initial super admin email: %w", err)
		}
		name := strings.TrimSpace(cfg.InitialSuperAdmin.Name)
		if name == "" || len(name) > 255 {
			return fmt.Errorf("initial super admin name must contain between 1 and 255 bytes")
		}
		if len(cfg.InitialSuperAdmin.Password) == 0 || len(cfg.InitialSuperAdmin.Password) > 1024 {
			return fmt.Errorf("initial super admin password length must be between 1 and 1024 bytes")
		}
	}
	return nil
}

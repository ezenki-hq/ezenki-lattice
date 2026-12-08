package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
)

type stepRegistration struct {
	key  string
	step AdminAuthenticationStep
}

var (
	ErrRateLimited          = errors.New("login rate limit exceeded")
	ErrAuthenticationDenied = errors.New("authentication denied")
	ErrInvalidContinuation  = errors.New("invalid or expired continuation token")
)

func (m *module) Login(ctx context.Context, input LoginInput) (AuthenticationResult, error) {
	if m.limiter != nil && !m.limiter.allow(strings.ToLower(strings.TrimSpace(input.Email)), time.Now()) {
		m.publish(ctx, "admin.login.failed", LoginFailureEventData{Reason: "rate_limited"})
		return AuthenticationResult{}, ErrRateLimited
	}
	email, err := normalizeEmail(input.Email)
	if err != nil {
		_ = verifyPassword(dummyPasswordHash, input.Password)
		m.publish(ctx, "admin.login.failed", LoginFailureEventData{Reason: "credentials"})
		return AuthenticationResult{}, ErrInvalidCredentials
	}
	db, err := m.ready(ctx)
	if err != nil {
		return AuthenticationResult{}, err
	}
	var record adminRecord
	queryErr := db.First(&record, "email = ?", email).Error
	if queryErr != nil && !errors.Is(queryErr, gorm.ErrRecordNotFound) {
		return AuthenticationResult{}, queryErr
	}
	encodedHash := record.PasswordHash
	if errors.Is(queryErr, gorm.ErrRecordNotFound) {
		encodedHash = dummyPasswordHash
	}
	passwordMatches := verifyPassword(encodedHash, input.Password)
	if errors.Is(queryErr, gorm.ErrRecordNotFound) || !record.Active || !passwordMatches {
		m.publish(ctx, "admin.login.failed", LoginFailureEventData{Reason: "credentials"})
		return AuthenticationResult{}, ErrInvalidCredentials
	}
	return m.startPipeline(ctx, record.Admin, input.Payload)
}
func (m *module) BeginAuthentication(ctx context.Context, id string, payload any) (AuthenticationResult, error) {
	db, err := m.ready(ctx)
	if err != nil {
		return AuthenticationResult{}, err
	}
	var record adminRecord
	if err := db.First(&record, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return AuthenticationResult{}, ErrNotFound
		}
		return AuthenticationResult{}, err
	}
	if !record.Active {
		return AuthenticationResult{}, ErrInactive
	}
	return m.startPipeline(ctx, record.Admin, payload)
}
func (m *module) startPipeline(ctx context.Context, a Admin, payload any) (AuthenticationResult, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return AuthenticationResult{}, ErrInvalidInput
	}
	result, err := m.runSteps(ctx, a, 0, false, nil, nil, encoded, time.Time{})
	if err != nil {
		m.publish(ctx, "admin.login.failed", LoginFailureEventData{Reason: "pipeline"})
	}
	return result, err
}
func (m *module) runSteps(ctx context.Context, a Admin, start int, continuing bool, state, input, payload []byte, expires time.Time) (AuthenticationResult, error) {
	m.mu.RLock()
	steps, fp := append([]stepRegistration(nil), m.steps...), m.fingerprint
	m.mu.RUnlock()
	for i := start; i < len(steps); i++ {
		var requestState, requestInput json.RawMessage
		if continuing && i == start {
			requestState = state
			requestInput = input
		}
		result, err := steps[i].step.Authenticate(ctx, AuthenticationStepRequest{Admin: a, Continuing: continuing && i == start, State: requestState, Input: requestInput})
		if err != nil {
			return AuthenticationResult{}, ErrAuthenticationDenied
		}
		switch result.Status {
		case StepContinue:
			continuing = false
		case StepDenied:
			return AuthenticationResult{}, ErrAuthenticationDenied
		case StepActionRequired:
			if (len(result.State) > 0 && !json.Valid(result.State)) || (len(result.Data) > 0 && !json.Valid(result.Data)) {
				return AuthenticationResult{}, ErrAuthenticationDenied
			}
			if strings.TrimSpace(result.ActionKey) == "" {
				return AuthenticationResult{}, ErrAuthenticationDenied
			}
			if expires.IsZero() {
				expires = time.Now().Add(m.config.AuthenticationAttemptExpiration)
			}
			if !expires.After(time.Now()) {
				return AuthenticationResult{}, ErrInvalidContinuation
			}
			token, err := randomContinuationToken()
			if err != nil {
				return AuthenticationResult{}, err
			}
			digest := sha256.Sum256([]byte(token))
			db, err := m.ready(ctx)
			if err != nil {
				return AuthenticationResult{}, err
			}
			id, err := newID()
			if err != nil {
				return AuthenticationResult{}, err
			}
			attempt := AdminAuthAttempt{ID: id, AdminID: a.ID, TokenHash: hex.EncodeToString(digest[:]), PipelineFingerprint: fp, Step: i, State: result.State, Payload: payload, CreatedAt: time.Now().UTC(), ExpiresAt: expires.UTC()}
			if err := db.Create(&attempt).Error; err != nil {
				return AuthenticationResult{}, err
			}
			return AuthenticationResult{Action: &AuthenticationAction{Key: result.ActionKey, Path: result.Path, ContinuationToken: token, Data: result.Data}}, nil
		default:
			return AuthenticationResult{}, ErrAuthenticationDenied
		}
	}
	if !expires.IsZero() && !expires.After(time.Now()) {
		return AuthenticationResult{}, ErrInvalidContinuation
	}
	db, err := m.ready(ctx)
	if err != nil {
		return AuthenticationResult{}, err
	}
	var record adminRecord
	if db.First(&record, "id = ? AND active = ?", a.ID, true).Error != nil {
		return AuthenticationResult{}, ErrInactive
	}
	var custom any
	if len(payload) > 0 {
		custom = json.RawMessage(payload)
	}
	token, err := m.issueToken(ctx, a.ID, 0, custom)
	if err != nil {
		return AuthenticationResult{}, err
	}
	m.publish(ctx, "admin.login.succeeded", AdminEventData{AdminID: a.ID})
	return AuthenticationResult{AccessToken: token}, nil
}
func (m *module) ContinueAuthentication(ctx context.Context, token string, input any) (AuthenticationResult, error) {
	db, err := m.ready(ctx)
	if err != nil {
		return AuthenticationResult{}, err
	}
	digest := sha256.Sum256([]byte(token))
	hash := hex.EncodeToString(digest[:])
	now := time.Now().UTC()
	var attempt AdminAuthAttempt
	if db.Where("token_hash = ? AND pipeline_fingerprint = ? AND expires_at > ?", hash, m.fingerprint, now).First(&attempt).Error != nil {
		return AuthenticationResult{}, ErrInvalidContinuation
	}
	res := db.Where("id = ? AND token_hash = ? AND pipeline_fingerprint = ? AND expires_at > ?", attempt.ID, hash, m.fingerprint, now).Delete(&AdminAuthAttempt{})
	if res.Error != nil {
		return AuthenticationResult{}, res.Error
	}
	if res.RowsAffected != 1 {
		return AuthenticationResult{}, ErrInvalidContinuation
	}
	var admin adminRecord
	if db.First(&admin, "id = ? AND active = ?", attempt.AdminID, true).Error != nil {
		return AuthenticationResult{}, ErrInactive
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return AuthenticationResult{}, ErrInvalidInput
	}
	result, err := m.runSteps(ctx, admin.Admin, attempt.Step, true, attempt.State, encoded, attempt.Payload, attempt.ExpiresAt)
	if err != nil {
		m.publish(ctx, "admin.login.failed", LoginFailureEventData{Reason: "pipeline"})
	}
	return result, err
}
func randomContinuationToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate continuation token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

var dummyPasswordHash string

func init() { dummyPasswordHash, _ = hashPassword("unusable dummy credential") }

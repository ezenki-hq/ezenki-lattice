package admin

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"
)

type challengeStep struct{}

func (challengeStep) Authenticate(_ context.Context, r AuthenticationStepRequest) (AuthenticationStepResult, error) {
	if !r.Continuing {
		return AuthenticationStepResult{Status: StepActionRequired, ActionKey: "verify", Path: "/verify", State: json.RawMessage(`{"phase":1}`), Data: json.RawMessage(`{"prompt":"code"}`)}, nil
	}
	if string(r.State) != `{"phase":1}` {
		panic("state lost")
	}
	return AuthenticationStepResult{Status: StepContinue}, nil
}
func TestLoginContinuationIssuesTokenOnlyAfterStep(t *testing.T) {
	m := preparedAdmin(t)
	a, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "flow@example.com", Name: "Flow", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	m.steps = []stepRegistration{{key: "challenge", step: challengeStep{}}}
	m.fingerprint = "test-pipeline"
	first, err := m.Login(context.Background(), LoginInput{Email: a.Email, Password: "secret", Payload: json.RawMessage(`{"count":9007199254740993}`)})
	if err != nil {
		t.Fatal(err)
	}
	if first.AccessToken != "" || first.Action == nil || first.Action.Path != "/verify" {
		t.Fatalf("pending result=%+v", first)
	}
	second, err := m.ContinueAuthentication(context.Background(), first.Action.ContinuationToken, map[string]string{"code": "123456"})
	if err != nil {
		t.Fatal(err)
	}
	if second.AccessToken == "" || second.Action != nil {
		t.Fatalf("completed result=%+v", second)
	}
	claims, err := m.ValidateToken(context.Background(), second.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if string(claims.Payload) != `{"count":9007199254740993}` {
		t.Fatalf("payload=%s", claims.Payload)
	}
	if _, err := m.ContinueAuthentication(context.Background(), first.Action.ContinuationToken, nil); err == nil {
		t.Fatal("continuation token was reusable")
	}
}
func TestLoginUniformInvalidCredentials(t *testing.T) {
	m := preparedAdmin(t)
	for _, email := range []string{"absent@example.com", "broken"} {
		_, err := m.Login(context.Background(), LoginInput{Email: email, Password: "bad"})
		if err != ErrInvalidCredentials {
			t.Fatalf("email=%q err=%v", email, err)
		}
	}
	_ = time.Second
}

type blockingStep struct {
	started chan struct{}
	release chan struct{}
}

func (s blockingStep) Authenticate(ctx context.Context, r AuthenticationStepRequest) (AuthenticationStepResult, error) {
	if !r.Continuing {
		return AuthenticationStepResult{Status: StepActionRequired, ActionKey: "wait"}, nil
	}
	close(s.started)
	<-s.release
	return AuthenticationStepResult{Status: StepContinue}, nil
}
func TestContinuationExpiresDuringExtension(t *testing.T) {
	m := preparedAdmin(t)
	m.config.AuthenticationAttemptExpiration = 30 * time.Millisecond
	a, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "late@example.com", Name: "Late", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	step := blockingStep{started: make(chan struct{}), release: make(chan struct{})}
	m.steps = []stepRegistration{{key: "block", step: step}}
	m.fingerprint = "expiry-test"
	first, err := m.BeginAuthentication(context.Background(), a.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := m.ContinueAuthentication(context.Background(), first.Action.ContinuationToken, nil)
		done <- err
	}()
	<-step.started
	time.Sleep(40 * time.Millisecond)
	close(step.release)
	if err := <-done; err != ErrInvalidContinuation {
		t.Fatalf("continuation completed after expiry: %v", err)
	}
}

type concurrentStep struct {
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (s *concurrentStep) Authenticate(ctx context.Context, r AuthenticationStepRequest) (AuthenticationStepResult, error) {
	if !r.Continuing {
		return AuthenticationStepResult{Status: StepActionRequired, ActionKey: "once"}, nil
	}
	s.calls.Add(1)
	select {
	case s.entered <- struct{}{}:
	default:
	}
	<-s.release
	return AuthenticationStepResult{Status: StepContinue}, nil
}
func TestConcurrentContinuationSingleUse(t *testing.T) {
	m := preparedAdmin(t)
	a, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "once@example.com", Name: "Once", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	step := &concurrentStep{entered: make(chan struct{}, 2), release: make(chan struct{})}
	m.steps = []stepRegistration{{key: "once", step: step}}
	m.fingerprint = "single-use"
	pending, err := m.BeginAuthentication(context.Background(), a.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	token := pending.Action.ContinuationToken
	go func() { _, err := m.ContinueAuthentication(context.Background(), token, nil); results <- err }()
	go func() { _, err := m.ContinueAuthentication(context.Background(), token, nil); results <- err }()
	<-step.entered
	close(step.release)
	one, two := <-results, <-results
	if (one == nil) == (two == nil) {
		t.Fatalf("expected exactly one success: %v, %v", one, two)
	}
	if step.calls.Load() != 1 {
		t.Fatalf("extension called %d times", step.calls.Load())
	}
}

func TestLoginRateLimit(t *testing.T) {
	m := preparedAdmin(t)
	m.limiter = newLoginLimiter(LoginRateLimitConfig{MaxAttempts: 1, Window: time.Minute, MaxTrackedEmails: 2})
	if _, err := m.Login(context.Background(), LoginInput{Email: "limit@example.com", Password: "bad"}); err != ErrInvalidCredentials {
		t.Fatalf("first attempt err=%v", err)
	}
	if _, err := m.Login(context.Background(), LoginInput{Email: "LIMIT@example.com", Password: "bad"}); err != ErrRateLimited {
		t.Fatalf("second attempt err=%v", err)
	}
}

type invalidActionStep struct{}

func (invalidActionStep) Authenticate(context.Context, AuthenticationStepRequest) (AuthenticationStepResult, error) {
	return AuthenticationStepResult{Status: StepActionRequired, ActionKey: "invalid", Data: json.RawMessage("{")}, nil
}
func TestInvalidExtensionJSONFailsClosed(t *testing.T) {
	m := preparedAdmin(t)
	a, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "invalid-json@example.com", Name: "Invalid", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	m.steps = []stepRegistration{{key: "bad", step: invalidActionStep{}}}
	if _, err := m.BeginAuthentication(context.Background(), a.ID, nil); err != ErrAuthenticationDenied {
		t.Fatalf("invalid action data error=%v", err)
	}
}

func TestLoginPropagatesDatabaseFailure(t *testing.T) {
	m := preparedAdmin(t)
	_, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "db-error@example.com", Name: "DB", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := m.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Login(context.Background(), LoginInput{Email: "db-error@example.com", Password: "secret"}); err == nil || err == ErrInvalidCredentials {
		t.Fatalf("database failure mapped to credential error: %v", err)
	}
}

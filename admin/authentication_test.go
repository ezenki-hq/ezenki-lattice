package admin

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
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

type actionSequenceStep struct{ key string }

func (s actionSequenceStep) Authenticate(_ context.Context, request AuthenticationStepRequest) (AuthenticationStepResult, error) {
	if request.Continuing {
		return AuthenticationStepResult{Status: StepContinue}, nil
	}
	return AuthenticationStepResult{Status: StepActionRequired, ActionKey: s.key, Path: "/" + s.key}, nil
}

type denyStep struct{}

func (denyStep) Authenticate(context.Context, AuthenticationStepRequest) (AuthenticationStepResult, error) {
	return AuthenticationStepResult{Status: StepDenied}, nil
}

func TestPipelineMultipleActionsAndDenial(t *testing.T) {
	t.Run("multiple actions", func(t *testing.T) {
		m := preparedAdmin(t)
		a, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "two-actions@example.com", Name: "Two Actions", Password: "secret"})
		if err != nil {
			t.Fatal(err)
		}
		m.steps = []stepRegistration{{key: "first", step: actionSequenceStep{key: "first-action"}}, {key: "second", step: actionSequenceStep{key: "second-action"}}}
		m.fingerprint = "two-actions"
		first, err := m.BeginAuthentication(context.Background(), a.ID, map[string]string{"flow": "original"})
		if err != nil || first.AccessToken != "" || first.Action == nil || first.Action.Key != "first-action" {
			t.Fatalf("first action=%+v err=%v", first, err)
		}
		second, err := m.ContinueAuthentication(context.Background(), first.Action.ContinuationToken, nil)
		if err != nil || second.AccessToken != "" || second.Action == nil || second.Action.Key != "second-action" {
			t.Fatalf("second action=%+v err=%v", second, err)
		}
		if first.Action.ContinuationToken == second.Action.ContinuationToken {
			t.Fatal("continuation token was not rotated")
		}
		complete, err := m.ContinueAuthentication(context.Background(), second.Action.ContinuationToken, nil)
		if err != nil || complete.AccessToken == "" || complete.Action != nil {
			t.Fatalf("completed result=%+v err=%v", complete, err)
		}
		claims, err := m.ValidateToken(context.Background(), complete.AccessToken)
		if err != nil || string(claims.Payload) != `{"flow":"original"}` {
			t.Fatalf("payload=%s err=%v", claims.Payload, err)
		}
	})
	t.Run("denied", func(t *testing.T) {
		m := preparedAdmin(t)
		a, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "denied@example.com", Name: "Denied", Password: "secret"})
		if err != nil {
			t.Fatal(err)
		}
		m.steps = []stepRegistration{{key: "deny", step: denyStep{}}}
		result, err := m.BeginAuthentication(context.Background(), a.ID, nil)
		if err != ErrAuthenticationDenied || result.AccessToken != "" || result.Action != nil {
			t.Fatalf("denied result=%+v err=%v", result, err)
		}
	})
}

func TestPipelineChangeInvalidatesContinuationAndInactiveCannotResume(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*module, Admin) error
	}{
		{name: "pipeline change", change: func(m *module, _ Admin) error { m.fingerprint = "changed"; return nil }},
		{name: "deactivated account", change: func(m *module, a Admin) error {
			inactive := false
			_, err := m.UpdateAdmin(context.Background(), a.ID, UpdateAdminInput{Active: &inactive})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := preparedAdmin(t)
			a, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "resume-" + strings.ReplaceAll(tc.name, " ", "-") + "@example.com", Name: "Resume", Password: "secret"})
			if err != nil {
				t.Fatal(err)
			}
			m.steps = []stepRegistration{{key: "challenge", step: actionSequenceStep{key: "verify"}}}
			m.fingerprint = "initial"
			pending, err := m.BeginAuthentication(context.Background(), a.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.change(m, a); err != nil {
				t.Fatal(err)
			}
			if tc.name == "deactivated account" {
				if _, err := m.BeginAuthentication(context.Background(), a.ID, nil); err != ErrInactive {
					t.Fatalf("inactive administrator entry error=%v", err)
				}
			}
			_, err = m.ContinueAuthentication(context.Background(), pending.Action.ContinuationToken, nil)
			if err == nil {
				t.Fatal("invalidated or inactive continuation was accepted")
			}
		})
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
	a, err := m.CreateAdmin(context.Background(), CreateAdminInput{Email: "inactive-login@example.com", Name: "Inactive", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	inactive := false
	if _, err := m.UpdateAdmin(context.Background(), a.ID, UpdateAdminInput{Active: &inactive}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Login(context.Background(), LoginInput{Email: a.Email, Password: "secret"}); err != ErrInvalidCredentials {
		t.Fatalf("inactive login err=%v", err)
	}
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

func TestLoginRateLimitCapacityExpiryAndConcurrency(t *testing.T) {
	limiter := newLoginLimiter(LoginRateLimitConfig{MaxAttempts: 2, Window: time.Minute, MaxTrackedEmails: 1})
	now := time.Now()
	if !limiter.allow("one@example.com", now) || !limiter.allow("one@example.com", now.Add(time.Second)) {
		t.Fatal("within-limit attempts were rejected")
	}
	if limiter.allow("two@example.com", now.Add(2*time.Second)) {
		t.Fatal("tracked email capacity was exceeded")
	}
	if !limiter.allow("two@example.com", now.Add(2*time.Minute)) {
		t.Fatal("expired tracked email did not free capacity")
	}

	concurrent := newLoginLimiter(LoginRateLimitConfig{MaxAttempts: 7, Window: time.Minute, MaxTrackedEmails: 10})
	start := make(chan struct{})
	var workers sync.WaitGroup
	var accepted atomic.Int32
	for i := 0; i < 50; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			if concurrent.allow("same@example.com", now) {
				accepted.Add(1)
			}
		}()
	}
	close(start)
	workers.Wait()
	if accepted.Load() != 7 {
		t.Fatalf("concurrent attempts accepted=%d, want 7", accepted.Load())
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

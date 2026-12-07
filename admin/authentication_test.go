package admin

import (
	"context"
	"encoding/json"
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
	first, err := m.Login(context.Background(), LoginInput{Email: a.Email, Password: "secret", Payload: map[string]string{"app": "x"}})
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
	if string(claims.Payload) != `{"app":"x"}` {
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

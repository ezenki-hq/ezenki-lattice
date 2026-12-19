package dashboard

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ezenki-hq/ezenki-lattice/admin"
	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/go-chi/chi/v5"
)

type twoStepChallenge struct{}

func (twoStepChallenge) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func (twoStepChallenge) Authenticate(_ context.Context, request admin.AuthenticationStepRequest) (admin.AuthenticationStepResult, error) {
	if !request.Continuing {
		return admin.AuthenticationStepResult{Status: admin.StepActionRequired, ActionKey: "verify.code", Path: "https://evil.example/steal", Data: json.RawMessage(`{"prompt":"Enter the verification code"}`)}, nil
	}
	var input map[string]string
	if len(request.Input) > 0 {
		_ = json.Unmarshal(request.Input, &input)
	}
	switch input["code"] {
	case "one":
		return admin.AuthenticationStepResult{Status: admin.StepActionRequired, ActionKey: "verify.code", Data: json.RawMessage(`{"prompt":"Enter the next code"}`)}, nil
	case "two":
		return admin.AuthenticationStepResult{Status: admin.StepContinue}, nil
	default:
		return admin.AuthenticationStepResult{Status: admin.StepDenied}, nil
	}
}

func TestAuthenticationActionsRotateContinuationAndIssueAccessCookie(t *testing.T) {
	dataCalls := 0
	resources := Resources{
		Templates:        fstest.MapFS{"challenge.gohtml": {Data: []byte(`{{define "challenge"}}<p>{{.ActionData.Prompt}}</p><label>Code<input name="code" autocomplete="one-time-code" required></label>{{end}}`)}},
		TemplatePatterns: []string{"*.gohtml"},
		Assets:           fstest.MapFS{"challenge.js": {Data: []byte("window.challengeAsset=true")}},
		Scripts:          []string{"challenge.js"},
	}
	action := AuthenticationActionUI{Resources: resources, Template: "challenge", Data: func(_ context.Context, raw json.RawMessage) (any, error) {
		dataCalls++
		var value map[string]string
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		return struct{ Prompt string }{value["prompt"]}, nil
	}, Parse: func(r *http.Request) (any, error) { return map[string]string{"code": r.PostForm.Get("code")}, nil }}
	server, _, _ := newAuthFixture(t, Config{BasePath: "/nested/admin", AuthenticationActions: map[string]AuthenticationActionUI{"verify.code": action}}, []string{"step-0"}, twoStepChallenge{})
	client := dashboardClient(t, server)
	login, err := client.Get(server.URL + "/nested/admin/login")
	if err != nil {
		t.Fatal(err)
	}
	loginBody, _ := io.ReadAll(login.Body)
	login.Body.Close()
	first := requestWithOrigin(t, client, server.URL, http.MethodPost, "/nested/admin/login", url.Values{"email": {"root@example.test"}, "password": {"correct horse battery staple"}, "return": {"overview"}}, csrfField(string(loginBody)))
	firstBody, _ := io.ReadAll(first.Body)
	first.Body.Close()
	if first.StatusCode != 200 || !strings.Contains(string(firstBody), "Enter the verification code") {
		t.Fatalf("challenge status=%d body=%s", first.StatusCode, firstBody)
	}
	if strings.Contains(first.Header.Get("Location"), "evil.example") || strings.Contains(string(firstBody), "https://evil.example") {
		t.Fatalf("Admin action path was followed: %s", firstBody)
	}
	for _, cookie := range first.Cookies() {
		if strings.HasSuffix(cookie.Name, "_auth") && cookie.Value != "" {
			t.Fatal("challenge issued an access cookie")
		}
	}
	firstToken := hiddenValue(string(firstBody), "continuation_token")
	if firstToken == "" || strings.Contains(first.Header.Get("Location"), firstToken) {
		t.Fatal("continuation token missing from hidden form or leaked to URL")
	}
	asset, err := client.Get(server.URL + "/nested/admin/assets/auth/verify.code/challenge.js")
	if err != nil {
		t.Fatal(err)
	}
	assetBody, _ := io.ReadAll(asset.Body)
	asset.Body.Close()
	if asset.StatusCode != 200 || !strings.Contains(string(assetBody), "challengeAsset") {
		t.Fatalf("action asset response=%d body=%s", asset.StatusCode, assetBody)
	}
	second := requestWithOrigin(t, client, server.URL, http.MethodPost, "/nested/admin/login/continue", url.Values{"continuation_token": {firstToken}, "action_key": {"verify.code"}, "code": {"one"}, "return": {"overview"}}, csrfField(string(firstBody)))
	secondBody, _ := io.ReadAll(second.Body)
	second.Body.Close()
	if second.StatusCode != 200 || !strings.Contains(string(secondBody), "Enter the next code") {
		t.Fatalf("second challenge status=%d body=%s", second.StatusCode, secondBody)
	}
	secondToken := hiddenValue(string(secondBody), "continuation_token")
	if secondToken == "" || secondToken == firstToken {
		t.Fatalf("continuation token did not rotate: first=%q second=%q", firstToken, secondToken)
	}
	replay := requestWithOrigin(t, client, server.URL, http.MethodPost, "/nested/admin/login/continue", url.Values{"continuation_token": {firstToken}, "action_key": {"verify.code"}, "code": {"one"}, "return": {"overview"}}, csrfField(string(secondBody)))
	replay.Body.Close()
	if replay.StatusCode != http.StatusUnauthorized {
		t.Fatalf("replayed continuation status=%d", replay.StatusCode)
	}
	last := requestWithOrigin(t, client, server.URL, http.MethodPost, "/nested/admin/login/continue", url.Values{"continuation_token": {secondToken}, "action_key": {"verify.code"}, "code": {"two"}, "return": {"overview"}}, csrfField(string(secondBody)))
	last.Body.Close()
	if last.StatusCode != http.StatusSeeOther || last.Header.Get("Location") != "/nested/admin/overview" {
		t.Fatalf("completion status=%d location=%q", last.StatusCode, last.Header.Get("Location"))
	}
	found := false
	for _, cookie := range last.Cookies() {
		if strings.HasSuffix(cookie.Name, "_auth") && cookie.Value != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("completed challenge did not issue access cookie")
	}
	if dataCalls != 2 {
		t.Fatalf("action Data calls=%d want 2", dataCalls)
	}
}

func newChiRouterForActionTest() *chi.Mux { return chi.NewRouter() }

func hiddenValue(body, name string) string {
	match := regexp.MustCompile(`name="` + regexp.QuoteMeta(name) + `" value="([^"]+)"`).FindStringSubmatch(body)
	if len(match) != 2 {
		return ""
	}
	return html.UnescapeString(match[1])
}

func TestAuthenticationActionSetupAndParseFailuresFailClosed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action AuthenticationActionUI
		key    string
	}{{"missing parser", AuthenticationActionUI{Template: "x", Resources: Resources{Templates: fstest.MapFS{"x.gohtml": {Data: []byte(`{{define "x"}}x{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}}}, "step"}, {"missing template", AuthenticationActionUI{Parse: func(*http.Request) (any, error) { return nil, nil }, Template: "missing", Resources: Resources{Templates: fstest.MapFS{"x.gohtml": {Data: []byte(`{{define "x"}}x{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}}}, "step"}} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(Config{AuthenticationActions: map[string]AuthenticationActionUI{tc.key: tc.action}, CSRFKey: make([]byte, 32)})
			if err != nil {
				t.Fatal(err)
			}
			m := &module{config: Config{AuthenticationActions: map[string]AuthenticationActionUI{tc.key: tc.action}, BasePath: "/admin"}}
			if _, err := m.prepareActions(newChiRouterForActionTest()); err == nil {
				t.Fatal("invalid action UI accepted")
			}
		})
	}
}

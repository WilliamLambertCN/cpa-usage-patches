package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

type guardTestExecutor struct {
	ProviderExecutor
	reserve float64
	checked []string
	allowed map[string]bool
	sent    []string
}

func (e *guardTestExecutor) Identifier() string { return "codex" }
func (e *guardTestExecutor) CheckCodexPlanQuota(_ context.Context, a *Auth, reserve float64) (bool, error) {
	e.reserve = reserve
	e.checked = append(e.checked, a.ID)
	v, ok := e.allowed[a.ID]
	if !ok {
		return false, errors.New("unavailable")
	}
	return v, nil
}
func (e *guardTestExecutor) Execute(_ context.Context, a *Auth, _ cliproxyexecutor.Request, _ cliproxyexecutor.Options) (cliproxyexecutor.Response, error) {
	e.sent = append(e.sent, a.ID)
	return cliproxyexecutor.Response{}, nil
}
func TestPlanQuotaAdmissionRouting(t *testing.T) {
	t.Setenv("CPA_CODEX_QUOTA_GUARD", "1")
	ctx := context.Background()
	e := &guardTestExecutor{allowed: map[string]bool{"a": false, "b": true}}
	m := NewManager(nil, &FillFirstSelector{}, nil)
	m.RegisterExecutor(e)
	const model = "gpt-quota-guard-test"
	for _, id := range []string{"a", "b"} {
		registry.GetGlobalRegistry().RegisterClient(id, "codex", []*registry.ModelInfo{{ID: model}})
		t.Cleanup(func() { registry.GetGlobalRegistry().UnregisterClient(id) })
		_, err := m.Register(ctx, &Auth{ID: id, Provider: "codex", Status: StatusActive, Attributes: map[string]string{AttributeAuthKind: AuthKindOAuth}})
		if err != nil {
			t.Fatal(err)
		}
	}
	req := cliproxyexecutor.Request{Model: model}
	run := func() error {
		_, err := m.Execute(ctx, []string{"codex"}, req, cliproxyexecutor.Options{})
		return err
	}
	if err := run(); err != nil || len(e.sent) != 1 || e.sent[0] != "b" || len(e.checked) != 2 || e.checked[0] != "a" {
		t.Fatalf("failover checked=%v sent=%v err=%v", e.checked, e.sent, err)
	}
	for _, tc := range []struct {
		allow  map[string]bool
		code   string
		status int
	}{
		{map[string]bool{"a": false, "b": false}, "codex_quota_reserve", 429},
		{nil, "codex_quota_unverified", 503},
	} {
		e.allowed = tc.allow
		_, errStream := m.ExecuteStream(ctx, []string{"codex"}, req, cliproxyexecutor.Options{Stream: true})
		_, errSelect := m.SelectAuthByKind(ctx, "codex", model, AuthKindOAuth, cliproxyexecutor.Options{})
		for _, err := range []error{run(), errStream, errSelect} {
			var ae *Error
			if !errors.As(err, &ae) || ae.Code != tc.code || ae.StatusCode() != tc.status || len(e.sent) != 1 {
				t.Fatalf("guard: sent=%v err=%v want=%s/%d", e.sent, err, tc.code, tc.status)
			}
		}
	}
	e.allowed = map[string]bool{"a": true}
	if err := run(); err != nil || len(e.sent) != 2 || e.sent[1] != "a" {
		t.Fatalf("recovery sent=%v err=%v", e.sent, err)
	}
	apply := func(raw string) {
		cfg, err := config.ParseConfigBytes([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		m.SetConfig(cfg)
	}
	e.allowed = nil
	n := len(e.checked)
	apply("oauth: {providers: {codex: {quota-guard: {enabled: false}}}}")
	if err := run(); err != nil || len(e.checked) != n {
		t.Fatalf("explicit false did not override legacy enable: %v", err)
	}
	t.Setenv("CPA_CODEX_QUOTA_GUARD", "0")
	apply("oauth: {providers: {codex: {quota-guard: {enabled: true, reserve-percent: 2}}}}")
	if err := run(); err == nil || len(e.checked) == n || e.reserve != 2 {
		t.Fatalf("updated YAML not applied: reserve=%v err=%v", e.reserve, err)
	}
}

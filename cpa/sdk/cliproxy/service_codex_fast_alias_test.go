package cliproxy

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/gorilla/websocket"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	runtimeexecutor "github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

func TestCodexFastAliasRegistration(t *testing.T) {
	const base, alias = "gpt-6-luna", "gpt-6-luna-fast"
	for _, tc := range []struct {
		name      string
		apiKey    bool
		prefixed  bool
		excluded  string
		manual    []config.OAuthModelAlias
		wantAlias string
		wantSrc   string
		wantAuto  bool
	}{
		{name: "automatic", wantAlias: alias, wantSrc: base, wantAuto: true},
		{name: "prefixed", prefixed: true, wantAlias: "team/" + alias, wantSrc: base, wantAuto: true},
		{name: "excluded", excluded: "*-fast"},
		{name: "API key", apiKey: true},
		{name: "manual wins", manual: []config.OAuthModelAlias{{Name: "gpt-6-sol", Alias: alias, Fork: true}}, wantAlias: alias, wantSrc: "gpt-6-sol"},
		{name: "renamed GPT model", manual: []config.OAuthModelAlias{{Name: base, Alias: "gpt-custom"}}, wantAlias: "gpt-custom-fast", wantSrc: base, wantAuto: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg := registry.GetGlobalRegistry()
			cfg := &config.Config{OAuthModelAlias: map[string][]config.OAuthModelAlias{"codex": tc.manual}}
			manager := coreauth.NewManager(nil, nil, nil)
			manager.SetConfig(cfg)
			manager.SetOAuthModelAlias(cfg.OAuthModelAlias)
			svc := &Service{cfg: cfg}
			auth := &coreauth.Auth{ID: t.Name(), Provider: "codex", Attributes: map[string]string{"plan_type": "pro", coreauth.AttributeAuthKind: coreauth.AuthKindOAuth}}
			if tc.excluded != "" {
				auth.Attributes["excluded_models"] = tc.excluded
			}
			if tc.apiKey {
				auth.Attributes[coreauth.AttributeAuthKind] = coreauth.AuthKindAPIKey
				cfg.CodexKey = []config.CodexKey{{APIKey: "fixture-key", Models: []config.CodexModel{{Name: base}}}}
				auth.Attributes[coreauth.AttributeAPIKey] = "fixture-key"
			}
			if tc.prefixed {
				auth.Prefix = "team"
				cfg.ForceModelPrefix = true
			}
			t.Cleanup(func() { reg.UnregisterClient(auth.ID) })
			svc.registerModelsForAuth(t.Context(), auth)

			if tc.wantAlias != "" {
				route := reg.LookupClientModelRoute(auth.ID, tc.wantAlias)
				if route.ID != tc.wantAlias || route.CodexFastAlias != tc.wantAuto || route.OAuthAliasSource != tc.wantSrc {
					t.Fatalf("registered route = %+v, want %q -> %q (automatic: %t)", route, tc.wantAlias, tc.wantSrc, tc.wantAuto)
				}
				if got := manager.ResolveExecutionModel(auth, tc.wantAlias+"(high)"); got != tc.wantSrc+"(high)" {
					t.Fatalf("resolved model = %q, want %q", got, tc.wantSrc+"(high)")
				}
				if _, listed := openAIModelIDSet(reg.GetAvailableModels("openai"))[tc.wantAlias]; !listed {
					t.Fatalf("model listing lacks %q", tc.wantAlias)
				}
			}
			if tc.wantAlias != alias && reg.LookupClientModelRoute(auth.ID, alias).ID != "" {
				t.Fatalf("unexpected unprefixed or excluded alias %q", alias)
			}
			if tc.name == "automatic" {
				for _, id := range []string{base, "gpt-image-2", "gpt-6-chat-thinking"} {
					if reg.LookupClientModelRoute(auth.ID, id).ID == "" {
						t.Fatalf("normal model %q is missing", id)
					}
				}
				for _, id := range []string{"gpt-image-2-fast", "gpt-6-chat-thinking-fast", alias + "-fast"} {
					if reg.LookupClientModelRoute(auth.ID, id).ID != "" {
						t.Fatalf("unexpected automatic alias %q", id)
					}
				}
			}
		})
	}
}

func TestCodexFastAliasOnlyOrdinaryGPT(t *testing.T) {
	const base = "gpt-6-luna"
	models := []*ModelInfo{
		{ID: base},
		{ID: "gpt-6.3-astra", SupportedInputModalities: []string{"text", "image", "audio"}},
		{ID: "gpt-6-text", OAuthAliasSource: base},
		{ID: "gpt-6-image", OAuthAliasSource: base},
		{ID: "gpt-6-voice", OAuthAliasSource: base},
		{ID: "gpt-6-realtime", OAuthAliasSource: base},
		{ID: "gpt-6-transcribe", OAuthAliasSource: base},
		{ID: "gpt-6-chat-thinking", OAuthAliasSource: base},
		{ID: "gpt-6-embedding", OAuthAliasSource: base},
		{ID: "gpt-special", OAuthAliasSource: base, Type: registry.OpenAIImageModelType},
		{ID: "gpt-review", OAuthAliasSource: "codex-auto-review"},
	}
	result := appendCodexFastAliases(models, nil, nil)
	if len(result) != len(models)+2 {
		t.Fatalf("got %d aliases; want exactly two ordinary GPT aliases", len(result)-len(models))
	}
	if result[len(models)].ID != base+"-fast" || result[len(models)+1].ID != "gpt-6.3-astra-fast" {
		t.Fatalf("unexpected aliases %q and %q", result[len(models)].ID, result[len(models)+1].ID)
	}
}

func TestCodexFastAliasUpstreamTier(t *testing.T) {
	const base, alias = "gpt-6-luna", "gpt-6-luna-fast"
	const completed = `{"type":"response.completed","response":{"id":"resp_1","object":"response","status":"completed","model":"gpt-6-luna","output":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}}`
	type wireRequest struct {
		body      []byte
		hint      string
		websocket bool
	}
	for _, tc := range []struct {
		name, model, wantTier string
		stream, ws, filter    bool
	}{
		{name: "standard", model: base},
		{name: "HTTP", model: alias, wantTier: "priority"},
		{name: "SSE with reasoning suffix", model: alias + "(high)", wantTier: "priority", stream: true},
		{name: "WebSocket", model: alias, wantTier: "priority", stream: true, ws: true},
		{name: "payload filter wins", model: alias, filter: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			captured := make(chan wireRequest, 2)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hint := r.Header.Get("X-Codex-Routing-Hint")
				if websocket.IsWebSocketUpgrade(r) {
					upgrader := websocket.Upgrader{}
					conn, err := upgrader.Upgrade(w, r, nil)
					if err != nil {
						t.Error(err)
						return
					}
					defer func() { _ = conn.Close() }()
					_, body, err := conn.ReadMessage()
					if err != nil {
						t.Error(err)
						return
					}
					captured <- wireRequest{body: body, hint: hint, websocket: true}
					_ = conn.WriteMessage(websocket.TextMessage, []byte(completed))
					return
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				captured <- wireRequest{body: body, hint: hint}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprintf(w, "data: %s\n\n", completed)
			}))
			t.Cleanup(server.Close)

			cfg := &config.Config{}
			cfg.DisableImageGeneration = config.DisableImageGenerationAll
			if tc.filter {
				cfg.Payload.Filter = []config.PayloadFilterRule{{Models: []config.PayloadModelRule{{Name: alias}}, Params: []string{"service_tier"}}}
			}
			manager := coreauth.NewManager(nil, nil, nil)
			manager.SetConfig(cfg)
			if tc.ws {
				manager.RegisterExecutor(runtimeexecutor.NewCodexWebsocketsExecutor(cfg))
			} else {
				manager.RegisterExecutor(runtimeexecutor.NewCodexExecutor(cfg))
			}
			auth := &coreauth.Auth{
				ID: t.Name(), Provider: "codex",
				Attributes: map[string]string{"plan_type": "pro", "base_url": server.URL},
				Metadata:   map[string]any{"type": "codex", "access_token": "fixture-token"},
			}
			if _, err := manager.Register(t.Context(), auth); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { registry.GetGlobalRegistry().UnregisterClient(auth.ID) })
			svc := &Service{cfg: cfg, coreManager: manager}
			svc.registerModelsForAuth(t.Context(), auth)
			req := cliproxyexecutor.Request{
				Model:   tc.model,
				Payload: []byte(fmt.Sprintf(`{"model":%q,"input":"hello"}`, tc.model)),
			}
			opts := cliproxyexecutor.Options{SourceFormat: sdktranslator.FormatOpenAIResponse, Stream: tc.stream}
			if tc.stream {
				resp, err := manager.ExecuteStream(t.Context(), []string{"codex"}, req, opts)
				if err != nil {
					t.Fatal(err)
				}
				for chunk := range resp.Chunks {
					if chunk.Err != nil {
						t.Fatal(chunk.Err)
					}
				}
			} else if _, err := manager.Execute(t.Context(), []string{"codex"}, req, opts); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-captured:
				wantHint := "model=" + base
				if tc.wantTier != "" {
					wantHint += ";tier=" + tc.wantTier
				}
				model := ojson.GetBytesNoCopy(got.body, "model").String()
				tier := ojson.GetBytesNoCopy(got.body, "service_tier").String()
				if model != base || tier != tc.wantTier || got.hint != wantHint || got.websocket != tc.ws {
					t.Fatalf("wire model=%q tier=%q hint=%q websocket=%t; want %q %q %q %t", model, tier, got.hint, got.websocket, base, tc.wantTier, wantHint, tc.ws)
				}
			default:
				t.Fatal("did not receive a request")
			}
		})
	}
}

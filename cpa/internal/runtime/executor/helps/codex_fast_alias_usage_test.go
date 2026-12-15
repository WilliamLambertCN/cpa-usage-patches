package helps

import (
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
)

func TestCodexFastAliasKeepsBillableAliasWithReasoningSuffix(t *testing.T) {
	const base = "gpt-6-luna"
	const alias = base + "-fast"
	auth := &cliproxyauth.Auth{ID: t.Name(), Provider: "codex"}
	reg := registry.GetGlobalRegistry()
	reg.RegisterClient(auth.ID, auth.Provider, []*registry.ModelInfo{{
		ID: alias, OAuthAlias: alias, OAuthAliasSource: base, CodexFastAlias: true,
	}})
	t.Cleanup(func() { reg.UnregisterClient(auth.ID) })

	ctx := usage.WithRequestedModelAlias(t.Context(), alias+"(high)")
	record := NewUsageReporter(ctx, "codex", base, auth).buildRecord(usage.Detail{}, false)
	if record.Model != base || record.Alias != alias {
		t.Fatalf("usage model=%q alias=%q, want %q %q", record.Model, record.Alias, base, alias)
	}
}

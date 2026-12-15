package auth

import (
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/thinking"
)

// CodexFastAliasRoute resolves the registered route, not merely a name ending in -fast.
func (a *Auth) CodexFastAliasRoute(requestedModel string) registry.ClientModelRouteInfo {
	requestedModel = strings.TrimSpace(requestedModel)
	base := thinking.ParseSuffix(requestedModel).ModelName
	if !strings.HasSuffix(strings.ToLower(base), "-fast") || modelAliasChannel(a) != "codex" || IsCodexUseSIWC(a) || a.Attributes[homeUpstreamModelAttributeKey] != "" {
		return registry.ClientModelRouteInfo{}
	}
	reg := registry.GetGlobalRegistry()
	route := reg.LookupClientModelRoute(a.ID, requestedModel, base)
	if prefix := strings.TrimSpace(a.Prefix) + "/"; route.ID == "" && prefix != "/" && !strings.HasPrefix(base, prefix) {
		route = reg.LookupClientModelRoute(a.ID, prefix+requestedModel, prefix+base)
	}
	return route
}

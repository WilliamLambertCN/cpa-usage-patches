package auth

import (
	"context"
	"maps"
	"net/http"
	"os"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

type quotaCandidatePicker func(map[string]struct{}) (*Auth, ProviderExecutor, string, error)

// Probe before returning a local Codex OAuth credential. Do not mark it in
// cooldown: quota and credential recovery are rechecked on the next request.
func (m *Manager) guardedCodexPick(ctx context.Context, tried map[string]struct{}, pick quotaCandidatePicker) (*Auth, ProviderExecutor, string, error) {
	var guard config.CodexQuotaGuard
	if cfg, _ := m.runtimeConfig.Load().(*config.Config); cfg != nil {
		guard = cfg.Codex.QuotaGuard
	}
	if (guard.Enabled == nil && os.Getenv("CPA_CODEX_QUOTA_GUARD") != "1") || (guard.Enabled != nil && !*guard.Enabled) {
		return pick(tried)
	}
	excluded := tried
	copied := false
	var denied *Error
	for {
		if ctx != nil && ctx.Err() != nil {
			return nil, nil, "", ctx.Err()
		}
		a, e, p, err := pick(excluded)
		if err != nil || a == nil {
			if denied != nil {
				return nil, nil, "", wrapRequestStopError(denied)
			}
			return a, e, p, err
		}
		if !strings.EqualFold(a.Provider, "codex") || a.AuthKind() == AuthKindAPIKey {
			if denied == nil {
				return a, e, p, nil
			}
			// A quota failure must not silently switch to an unrelated paid route.
		} else {
			probe, ok := unwrapProviderExecutor(e).(interface {
				CheckCodexPlanQuota(context.Context, *Auth, float64) (bool, error)
			})
			if ok && a.AuthKind() == AuthKindOAuth {
				healthy, errProbe := probe.CheckCodexPlanQuota(m.WithAuthTransport(ctx, a), a, guard.Reserve())
				if errProbe == nil && healthy {
					return a, e, p, nil
				}
				if errProbe == nil {
					denied = &Error{Code: "codex_quota_reserve", Message: "Codex quota guard: remaining plan allowance is at or below the reserve", HTTPStatus: http.StatusTooManyRequests}
				}
			}
			if denied == nil {
				denied = &Error{Code: "codex_quota_unverified", Message: "Codex quota guard: no fresh, verified plan allowance", HTTPStatus: http.StatusServiceUnavailable}
			}
		}
		if !copied {
			excluded = maps.Clone(tried)
			if excluded == nil {
				excluded = make(map[string]struct{})
			}
			copied = true
		}
		if _, seen := excluded[a.ID]; seen || a.ID == "" {
			return nil, nil, "", wrapRequestStopError(denied)
		}
		excluded[a.ID] = struct{}{}
	}
}

package helps

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

const codexQuotaURL = "https://chatgpt.com/backend-api/wham/usage"

var errQuotaUnknown = errors.New("Codex plan quota could not be verified")

type guardWindow struct {
	Used    *float64 `json:"used_percent"`
	Reset   int64    `json:"reset_at"`
	Seconds int64    `json:"limit_window_seconds"`
}
type guardLimit struct {
	Allowed   *bool        `json:"allowed"`
	Reached   *bool        `json:"limit_reached"`
	Primary   *guardWindow `json:"primary_window"`
	Secondary *guardWindow `json:"secondary_window"`
}

func validAllowance(raw []byte, account string, now time.Time, reserve float64) (bool, error) {
	if !(reserve >= 0 && reserve <= 100) {
		return false, errQuotaUnknown
	}
	var data struct {
		Account    string      `json:"account_id"`
		Limit      *guardLimit `json:"rate_limit"`
		Additional []struct {
			Limit *guardLimit `json:"rate_limit"`
		} `json:"additional_rate_limits"`
	}
	if err := json.Unmarshal(raw, &data); err != nil || account == "" || data.Account != account {
		return false, errQuotaUnknown
	}
	limits := []*guardLimit{data.Limit}
	for _, extra := range data.Additional {
		limits = append(limits, extra.Limit)
	}
	for _, limit := range limits {
		if limit == nil || limit.Allowed == nil || limit.Reached == nil {
			return false, errQuotaUnknown
		}
		if !*limit.Allowed || *limit.Reached {
			return false, nil
		}
		if limit.Primary == nil {
			return false, errQuotaUnknown
		}
		for _, window := range []*guardWindow{limit.Primary, limit.Secondary} {
			if window == nil {
				continue
			}
			if window.Used == nil || *window.Used < 0 || *window.Used > 100 || window.Reset <= now.Unix() || window.Seconds <= 0 {
				return false, errQuotaUnknown
			}
			if *window.Used >= 100-reserve {
				return false, nil
			}
		}
	}
	return true, nil
}

// CheckCodexPlanQuota makes a read-only, per-admission probe. Do not reuse a
// healthy result across requests, even when a previous attempt just succeeded.
func CheckCodexPlanQuota(ctx context.Context, cfg *config.Config, a *cliproxyauth.Auth, reserve float64) (bool, error) {
	if a == nil {
		return false, errQuotaUnknown
	}
	token, _ := a.Metadata["access_token"].(string)
	account, _ := a.Metadata["account_id"].(string)
	if token == "" || account == "" {
		return false, errQuotaUnknown
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, codexQuotaURL, nil)
	if err != nil {
		return false, errQuotaUnknown
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("ChatGPT-Account-Id", account)
	req.Header.Set("Cache-Control", "no-cache, no-store")
	req.Header.Set("Accept", "application/json")
	client := *NewUtlsHTTPClient(ctx, cfg, a, 0)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return false, errQuotaUnknown
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return false, errQuotaUnknown
	}
	now := time.Now()
	if age := res.Header.Get("Age"); age != "" {
		n, e := strconv.Atoi(strings.TrimSpace(age))
		if e != nil || n != 0 {
			return false, errQuotaUnknown
		}
	}
	date, e := http.ParseTime(res.Header.Get("Date"))
	if e != nil || now.Sub(date) > 15*time.Second || date.Sub(now) > 15*time.Second {
		return false, errQuotaUnknown
	}
	const max = 256 << 10
	raw, e := io.ReadAll(io.LimitReader(res.Body, max+1))
	if e != nil || len(raw) > max {
		return false, errQuotaUnknown
	}
	return validAllowance(raw, account, now, reserve)
}

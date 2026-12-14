package helps

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	auth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

type quotaTestTransport func(*http.Request) (*http.Response, error)

func (f quotaTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestPlanQuotaAdmissionProbe(t *testing.T) {
	now := time.Now()
	win := func(v string) string {
		return fmt.Sprintf(`{"used_percent":%s,"limit_window_seconds":604800,"reset_at":%d}`, v, now.Unix()+3600)
	}
	limit := func(p, s string) string {
		return `{"allowed":true,"limit_reached":false,"primary_window":` + p + `,"secondary_window":` + s + `}`
	}
	doc := func(l string) string { return `{"account_id":"target","rate_limit":` + l + `}` }
	good := doc(limit(win("15"), "null"))
	for _, tc := range []struct {
		used    string
		reserve float64
		want    bool
	}{{"99", 1, false}, {"98.99", 1, true}, {"99.75", 0, true}, {"100", 0, false}, {"0", 100, false}} {
		got, err := validAllowance([]byte(doc(limit(win(tc.used), "null"))), "target", now, tc.reserve)
		if err != nil || got != tc.want {
			t.Fatalf("used=%s reserve=%v allowed=%v err=%v", tc.used, tc.reserve, got, err)
		}
	}
	for _, tc := range []struct {
		name, body string
		status     int
		age, date  string
		allow      bool
		unknown    bool
	}{
		{"fresh", good, 200, "", now.UTC().Format(http.TimeFormat), true, false},
		{"integer one percent left", doc(limit(win("99"), "null")), 200, "", now.UTC().Format(http.TimeFormat), true, false},
		{"integer zero left", doc(limit(win("100"), "null")), 200, "", now.UTC().Format(http.TimeFormat), false, false},
		{"exhausted additional window", strings.TrimSuffix(good, "}") + `,"additional_rate_limits":[{"rate_limit":` + limit(win("100"), "null") + `}]}`, 200, "", now.UTC().Format(http.TimeFormat), false, false},
		{"reached", strings.Replace(good, `"limit_reached":false`, `"limit_reached":true`, 1), 200, "", now.UTC().Format(http.TimeFormat), false, false},
		{"boundary", doc(limit(win("99.5"), "null")), 200, "", now.UTC().Format(http.TimeFormat), false, false},
		{"above", doc(limit(win("99.49"), "null")), 200, "", now.UTC().Format(http.TimeFormat), true, false},
		{"5h or weekly", doc(limit(win("5"), win("100"))), 200, "", now.UTC().Format(http.TimeFormat), false, false},
		{"wrong account", strings.Replace(good, "target", "other", 1), 200, "", now.UTC().Format(http.TimeFormat), false, true},
		{"missing window", doc(limit("null", "null")), 200, "", now.UTC().Format(http.TimeFormat), false, true},
		{"missing percentage", strings.Replace(good, `"used_percent":15,`, "", 1), 200, "", now.UTC().Format(http.TimeFormat), false, true},
		{"redirect", "", 302, "", "", false, true}, {"expired", good, 200, "", now.Add(-time.Minute).UTC().Format(http.TimeFormat), false, true}, {"cached", good, 200, "7", now.UTC().Format(http.TimeFormat), false, true}, {"upstream error", "", 503, "", "", false, true}, {"malformed", "{", 200, "", now.UTC().Format(http.TimeFormat), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := quotaTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != codexQuotaURL || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer dummy" || r.Header.Get("ChatGPT-Account-Id") != "target" {
					t.Fatal("unexpected quota request")
				}
				h := http.Header{}
				h.Set("Date", tc.date)
				h.Set("Age", tc.age)
				return &http.Response{StatusCode: tc.status, Header: h, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			})
			ctx := context.WithValue(context.Background(), "cliproxy.roundtripper", http.RoundTripper(rt))
			a := &auth.Auth{Metadata: map[string]any{"account_id": "target", "access_token": "dummy"}}
			ok, err := CheckCodexPlanQuota(ctx, nil, a, 0.5)
			if ok != tc.allow || (err != nil) != tc.unknown {
				t.Fatalf("allow=%v err=%v", ok, err)
			}
		})
	}
}

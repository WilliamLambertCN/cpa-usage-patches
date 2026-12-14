package config

import (
	"fmt"
	"testing"
)

func TestCodexQuotaGuardYAML(t *testing.T) {
	for _, tc := range []struct {
		input   string
		reserve float64
		enabled string
	}{
		{"config-version: 8", 0.5, "unset"},
		{"oauth: {providers: {codex: {quota-guard: {enabled: false, reserve-percent: 0}}}}", 0, "false"},
		{"oauth: {providers: {codex: {quota-guard: {enabled: true, reserve-percent: 1.5}}}}", 1.5, "true"},
		{"codex: {quota-guard: {enabled: true}}", 0.5, "true"},
	} {
		cfg, err := ParseConfigBytes([]byte(tc.input))
		if err != nil {
			t.Fatal(err)
		}
		g := cfg.Codex.QuotaGuard
		enabled := "unset"
		if g.Enabled != nil {
			enabled = fmt.Sprint(*g.Enabled)
		}
		if enabled != tc.enabled || g.Reserve() != tc.reserve {
			t.Fatalf("got %s %v from %q", enabled, g.Reserve(), tc.input)
		}
	}
	for _, bad := range []string{"-1", "101", ".nan", ".inf", "no-number"} {
		if _, err := ParseConfigBytes([]byte("oauth: {providers: {codex: {quota-guard: {reserve-percent: " + bad + "}}}}")); err == nil {
			t.Fatalf("accepted invalid reserve %q", bad)
		}
	}
}

package test

import (
	"cpa-usage-keeper/internal/helper"
	"cpa-usage-keeper/internal/pricing"
	"testing"
)

func TestCodexFastAliasPolicy(t *testing.T) {
	const base = "gpt-7-future"
	for _, tc := range []struct {
		name, model, alias, priced, executor string
		rules                                []pricing.RuleConfig
		want                                 float64
	}{
		{"new model", base, base + "-fast", base, "CodexExecutor", nil, 2.5},
		{"custom alias", base, "team-fast", base, "CodexExecutor", nil, 2.5},
		{"ordinary", base, base, base, "CodexExecutor", nil, 1},
		{"image inherited alias", "gpt-image-5", base + "-fast", "gpt-image-5", "CodexExecutor", nil, 1},
		{"different executor", base, base + "-fast", base, "ClaudeExecutor", nil, 1},
		{"alias fallback", base, "team-fast", "team-fast", "CodexExecutor", nil, 1},
		{"direct Fast price", "fast-fast", "fast-fast", "fast-fast", "CodexExecutor", nil, 1},
		{"existing alias rule", base, "team-fast", base, "CodexExecutor", []pricing.RuleConfig{{Key: "model_alias", Value: "team-fast", Multiplier: 2.5}}, 2.5},
		{"explicit exemption", base, "team-fast", base, "CodexExecutor", []pricing.RuleConfig{{Key: "model_alias", Value: "team-fast", Multiplier: 1}}, 1},
		{"explicit custom", base, "team-fast", base, "CodexExecutor", []pricing.RuleConfig{{Key: "model_alias", Value: "team-fast", Multiplier: 3}}, 3},
		{"unrelated alias rule", base, "team-fast", base, "CodexExecutor", []pricing.RuleConfig{{Key: "model_alias", Value: "other-fast", Multiplier: 1}}, 2.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := compileResolver(t, pricing.ModelConfig{Pricing: testPricingWithPrompt(tc.priced, 1), Rules: tc.rules})
			d := pricing.UsageDimensions{Model: tc.model, ModelAlias: tc.alias, ExecutorType: tc.executor}
			assertResultCost(t, r.CalculateFee(pricing.NewCostSubject(d, helper.UsageTokenCostInput{InputTokens: 1_000_000})), tc.want)
		})
	}
}

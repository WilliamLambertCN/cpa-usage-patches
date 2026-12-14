package pricing

import (
	"strings"
	"time"

	"cpa-usage-keeper/internal/helper"
)

// CostSubject 是所有 usage 来源进入计价领域的唯一固定输入。
type CostSubject struct {
	Dimensions UsageDimensions
	Tokens     helper.UsageTokenCostInput
	// Timestamp 是已存 CPA 事件时间，供每日时段分支匹配。
	Timestamp time.Time
}

// NewCostSubject 规范化事件身份字段；时间由调用方从 CPA 已存 timestamp 填入。
func NewCostSubject(dimensions UsageDimensions, tokens helper.UsageTokenCostInput) CostSubject {
	return CostSubject{
		Dimensions: canonicalizeUsageDimensions(dimensions),
		Tokens:     tokens,
	}
}

// Resolver 在创建时固定绑定一个 Snapshot，确保同一事件批次不会混用新旧价格。
type Resolver struct {
	snapshot *Snapshot
}

// CalculateFee 用本批固定配置选择整条请求的单价及倍率，仅返回 USD 总额和可用性。
// 仅事件入库、首次回填及显式重算写回调用；不写数据库，也不暴露分项或匹配追溯。
func (r Resolver) CalculateFee(subject CostSubject) FeeResult {
	model, found := r.matchModel(subject.Dimensions)
	if !found {
		return FeeResult{Available: !helper.UsageTokenInputRequiresPricing(subject.Tokens)}
	}

	// 分支在编译时已校验互斥；命中后成组替换五项单价，并沿用模型级 CacheWriteDefaultTier 决定是否分档。
	selected := model.pricing
	for _, branch := range model.branches {
		if !branch.matches(subject, r.snapshot.location) {
			continue
		}
		selected.PromptPricePer1M = branch.prices.Input
		selected.CompletionPricePer1M = branch.prices.Output
		selected.CacheReadPricePer1M = branch.prices.CacheRead
		selected.CacheWritePricePer1M = branch.prices.CacheWrite
		selected.CacheWriteLongPricePer1M = branch.prices.CacheWriteLong
		break
	}
	ruleMultiplier := 1.0
	if model.pricing.PriceMultiplier == nil || *model.pricing.PriceMultiplier != 0 {
		ruleMultiplier = matchingRuleMultiplier(model, subject.Dimensions)
		if ruleMultiplier == 0 {
			return FeeResult{Available: true}
		}
	}
	total, available := helper.CalculateUsageTokenCostWithAvailability(subject.Tokens, selected)
	if !available {
		return FeeResult{Available: false}
	}
	return FeeResult{TotalCostUSD: total * ruleMultiplier, Available: true}
}

// matchModel 先匹配实际 model，未命中才使用 alias，保持既有模型选择顺序。
func (r Resolver) matchModel(dimensions UsageDimensions) (compiledModel, bool) {
	if r.snapshot == nil {
		return compiledModel{}, false
	}
	if model, ok := r.snapshot.modelsByName[dimensions.Model]; ok {
		return model, true
	}
	if model, ok := r.snapshot.modelsByName[dimensions.ModelAlias]; ok {
		return model, true
	}
	return compiledModel{}, false
}

const codexFastMultiplier = 2.5

// 文本模型的普通基础价可用于 Fast 别名；不对图片、音视频或已是 Fast 的价目再次加价。
func isCodexFastBase(model string) bool {
	return !strings.HasSuffix(model, "-fast") && !strings.Contains(model, "image") && !strings.Contains(model, "audio") && !strings.Contains(model, "video") && !strings.Contains(model, "realtime") && !strings.Contains(model, "tts") && !strings.Contains(model, "transcrib")
}

// matchingRuleMultiplier 连乘所有精确匹配的条件；任一零倍率使整条请求免费。
// 精确别名规则（包括倍率 1）优先于本机 Codex Fast 默认值；其他维度照常叠加。
func matchingRuleMultiplier(model compiledModel, dimensions UsageDimensions) float64 {
	multiplier := 1.0
	hasAliasRule := false
	for _, rule := range model.rules {
		if dimensions.Value(rule.field) != rule.value {
			continue
		}
		if rule.multiplier == 0 {
			return 0
		}
		if rule.field == RuleFieldModelAlias && dimensions.ModelAlias == rule.value {
			hasAliasRule = true
		}
		multiplier *= rule.multiplier
	}
	if !hasAliasRule && dimensions.ExecutorType == "CodexExecutor" && strings.HasSuffix(dimensions.ModelAlias, "-fast") && model.pricing.Model == dimensions.Model && isCodexFastBase(dimensions.Model) {
		multiplier *= codexFastMultiplier
	}
	return multiplier
}

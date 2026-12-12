package quotacapacity

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

const (
	astra62                  = "gpt-6.2-astra"
	astra63                  = "gpt-6.3-astra"
	astraPolicyStartMS int64 = 1_796_947_200_000 // 2026-12-11 UTC，按发布日划界
	astraUsageFactor         = 3
)

// astraPolicyEstimate 只比较同一订阅窗口内的 Standard 假设情景。日志没有速度证据，
// 不把样本称为实测 Standard，也不把政策倍数写回预算或当作实测费率。
func astraPolicyEstimate(in Input, target, baseline Model, source *sums, reason string) Estimate {
	eligiblePlan := slices.Contains([]string{"plus", "pro", "prolite", "pro5x", "pro20x", "business"}, strings.ToLower(in.Rule))
	eligibleWindow := in.Pool == "codex" && in.RemainingPercent != nil && in.SnapshotAtMS <= in.EvaluatedAtMS &&
		in.EvaluatedAtMS >= astraPolicyStartMS && (reason == "" || reason == "evidence_sparse")
	measured := baseline.Pool == in.Pool && baseline.Support == "confirmed" && baseline.Access == "confirmed" &&
		baseline.AccessAtMS <= in.EvaluatedAtMS && source.valid(in.PrecisionPP)
	canAssumeStandard := (target.Variant == "" || target.Variant == "Standard") && (baseline.Variant == "" || baseline.Variant == "Standard")
	if !eligiblePlan || !eligibleWindow || !measured || !canAssumeStandard {
		return unavailable(cmp.Or(reason, "evidence_sparse"))
	}
	// 仅缩放该情景的单位用量消耗比例。用目标模型单价重算源模型的同一组分量，
	// 在最后一步才将 Token 向下取整、将微美元四舍五入。
	projection := sums{parts: source.parts}
	projection.q.Quo(&source.q, ratio(astraUsageFactor))
	if amount, ok := cost(source.parts, target.API); ok {
		projection.price.Set(amount)
		projection.priced = true
	}
	est := calibrated(&projection, percent(*in.RemainingPercent))
	est.Method = "policy_reference"
	est.Basis = &EstimateBasis{
		Source: "codex_astra_standard", Version: "codex-astra-standard-2026-12-11",
		TokenBasis: "assumed_standard", BaselineModel: astra62, BaselineSamples: source.count,
		UsageFactor: strconv.Itoa(astraUsageFactor), SourceURL: "https://openai.com/index/introducing-gpt-6-3-astra/",
	}
	if est.FullAPIMicros.Value != nil {
		est.Basis.FullAPIMicros = *est.FullAPIMicros.Value
	} else if *in.RemainingPercent == 0 {
		est.APIMicros = Metric{Value: new("0")}
	}
	return est
}

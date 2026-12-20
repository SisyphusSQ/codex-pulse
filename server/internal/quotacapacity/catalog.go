package quotacapacity

import (
	"slices"
	"strings"

	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
)

// ReferenceModels 只提供价格候选，不据此确认平台支持、账号权限或额度池。
func ReferenceModels(provider string, at int64) ([]Model, string) {
	out := []Model{}
	version := ""
	seen := map[string]bool{}
	add := func(id, name, pool string, r Rates) {
		canonical := Canonical(provider, id)
		if name == id {
			name = canonical
		}
		id = canonical
		if provider == "codex" && strings.HasPrefix(id, "gpt-") {
			parts := strings.Split(strings.TrimPrefix(id, "gpt-"), "-")
			if len(parts) == 2 {
				name = "GPT-" + parts[0] + " " + strings.ToUpper(parts[1][:1]) + parts[1][1:]
			}
		}
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, Model{ID: id, Name: name, Pool: pool, Support: "unknown", Access: "unknown", API: r})
	}
	switch provider {
	case "codex":
		var current pricing.CatalogVersion
		for _, c := range pricing.BuiltinOpenAICatalog() {
			if c.EffectiveFromMS <= at {
				current = c
			}
		}
		version = current.PricingVersion
		for _, r := range current.Models {
			if r.MatchKind == pricing.ModelMatchExact {
				add(r.ModelPattern, r.ModelPattern, "", Rates{r.InputMicrosPerMillion, r.CachedInputMicrosPerMillion, nil, r.OutputMicrosPerMillion})
			}
		}
	case "cursor":
		version = pricing.CursorPricingVersion
		for _, r := range pricing.BuiltinCursorModelRates() {
			add(r.ModelID, r.ModelID, "", Rates{new(r.InputMicros), new(r.CacheReadMicros), r.CacheWriteMicros, new(r.OutputMicros)})
		}
	case "grok":
		version = pricing.GrokPricingVersion
		for _, r := range pricing.BuiltinGrokModelRates() {
			add(r.ModelID, r.ModelID, "", Rates{new(r.InputMicros), new(r.CachedMicros), new(r.InputMicros), new(r.OutputMicros)})
		}
	case "agy":
		version = pricing.AGYCatalogVersion
		for _, r := range pricing.AGYReferenceRatesAt(at) {
			add(r.ModelID, r.DisplayName, "", Rates{new(r.InputMicros), new(r.CachedMicros), nil, new(r.OutputMicros)})
		}
	}
	return out, version
}

// Canonical 使用已有平台目录解析别名，不把路由未知的 Auto 猜成模型。
func Canonical(provider, model string) string {
	switch provider {
	case "codex":
		id := attribution.NormalizeModel(model).Key
		if id == "gpt-5.6" {
			return "gpt-5.6-sol"
		}
		return id
	case "cursor":
		if r, ok := pricing.CursorRateForModel(model, pricing.CursorPricingVerifiedAtMS); ok {
			return r.ModelID
		}
	case "grok":
		if r, ok := pricing.GrokRateForModel(model); ok {
			return r.ModelID
		}
	case "agy":
		id, _ := pricing.ResolveAGYModelID(model, "")
		return id
	}
	return strings.ToLower(strings.TrimSpace(model))
}

// ConfirmObserved 仅确认实际近期成功消费的身份与权限；不向其他池传播。
func ConfirmObserved(models []Model, provider, pool string, facts []Fact, at int64) []Model {
	out := slices.Clone(models)
	indices := make(map[string]int, len(out))
	for i, m := range out {
		indices[m.ID] = i
	}
	for _, f := range facts {
		if f.Pool != pool || f.AtMS < at-7*DayMS || f.AtMS > at || f.AvailableAtMS > at || f.Model == "" || f.Usage.Total == nil || *f.Usage.Total <= 0 {
			continue
		}
		id := Canonical(provider, f.Model)
		if id == "" {
			continue
		}
		i, found := indices[id]
		if !found {
			indices[id] = len(out)
			out = append(out, Model{ID: id, Name: id, Pool: pool, Support: "confirmed", Access: "confirmed", AccessAtMS: max(f.AtMS, f.AvailableAtMS)})
		} else {
			if out[i].Support == "retired" || out[i].Access == "denied" {
				continue
			}
			if out[i].Support == "reference" {
				out[i].referencePool = out[i].Pool
			}
			available := max(f.AtMS, f.AvailableAtMS)
			if out[i].Access != "confirmed" || out[i].AccessAtMS > available {
				out[i].AccessAtMS = available
			}
			out[i].Pool = pool
			out[i].Support = "confirmed"
			out[i].Access = "confirmed"
		}
	}
	return out
}

// modelsAt 只撤回预测时尚未知的访问确认。原本没有同池参考身份的模型仍受权限门槛限制。
func modelsAt(models []Model, pool string, at int64) []Model {
	past := slices.Clone(models)
	for i, m := range past {
		if m.Support == "confirmed" && m.Access == "confirmed" && m.AccessAtMS > at &&
			m.referencePool != "" && m.referencePool == pool && m.Pool == pool {
			past[i].Support, past[i].Access, past[i].AccessAtMS = "reference", "unknown", 0
		}
	}
	return past
}

// Unconfirmed 保留没有可信账号或额度窗口时的模型条目，不读取未归属历史。
func Unconfirmed(provider, scope string, at int64) (Result, error) {
	models, version := ReferenceModels(provider, at)
	return Compute(Input{Provider: provider, Window: "unconfirmed:" + provider, Scope: scope, EvaluatedAtMS: at, Reason: "identity_unknown", Targets: ForecastTargets(provider), Models: models, PriceVersion: version})
}

// ForecastTargets 将展示范围与历史计价目录分开，旧模型仍参与完整消费计价。
func ForecastTargets(provider string) []string {
	if provider == "codex" {
		return []string{"gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-6.1-sol", "gpt-6.1-terra", astra62, "gpt-6.2-sol", astra63}
	}
	return []string{}
}

// ReferencePool 只给已明确共享订阅池的 Codex 候选赋予参考情景，不声称账号权限。
func ReferencePool(models []Model, provider, pool string) []Model {
	models = slices.Clone(models)
	if provider == "codex" && pool == "codex" {
		for i := range models {
			if slices.Contains(ForecastTargets(provider), models[i].ID) {
				models[i].Pool = pool
				models[i].Support = "reference"
			}
		}
	}
	return models
}

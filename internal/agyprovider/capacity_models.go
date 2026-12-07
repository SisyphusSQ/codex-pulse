package agyprovider

import (
	"slices"
	"strings"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
)

// capacityModels 只接受官方成员声明和档位映射，不用名称家族或相同百分比猜池。
func capacityModels(result LSSandwichResult, at int64) []reportingv1.CapacityModel {
	models := []reportingv1.CapacityModel{}
	seen := map[string]bool{}
	for _, cfg := range result.Status.ClientModelConfigs {
		raw := ""
		if cfg.ModelOrAlias != nil {
			raw = cfg.ModelOrAlias.Model
		}
		id, _ := pricing.ResolveAGYModelID(raw, cfg.ModelID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		name := cfg.Label
		if name == "" {
			name = id
		}
		model := reportingv1.CapacityModel{ID: id, Name: name, Observations: []reportingv1.CapacityModelObservation{}}
		if raw != "" && raw != id {
			model.Aliases = []string{raw}
		}
		if q := cfg.QuotaInfo; q != nil {
			if norm, ok := normalizeQuotaFraction(q.RemainingFraction, q.Disabled, q.ResetTime, at); ok && norm.resetsAtMS != nil {
				model.Observations = append(model.Observations, reportingv1.CapacityModelObservation{AtMS: at, UsedPercent: new(float64(norm.usedPercent)), ResetMS: *norm.resetsAtMS})
			}
		}
		matched := 0
		for _, group := range result.QuotaSummary.Groups {
			declaration, ok := strings.CutPrefix(strings.TrimSpace(group.Description), "Models within this group: ")
			if !ok {
				continue
			}
			members := strings.Split(declaration, ",")
			for i := range members {
				members[i] = strings.TrimSpace(members[i])
			}
			included := declaredCapacityMember(cfg, result.Status.GroupedModels, members)
			if !included {
				continue
			}
			matched++
			slices.Sort(members)
			model.PoolID = "agy.group:" + reportingv1.Key(append([]string{group.DisplayName}, members...)...)
			model.PoolName = sanitizeLabel(group.DisplayName, "AGY")
			model.PoolBasis = "official_group_description"
			model.PoolMembers = nil
			for _, candidate := range result.Status.ClientModelConfigs {
				if !declaredCapacityMember(candidate, result.Status.GroupedModels, members) {
					continue
				}
				if candidate.ModelID != "" {
					model.PoolMembers = append(model.PoolMembers, candidate.ModelID)
				}
				if candidate.ModelOrAlias != nil && candidate.ModelOrAlias.Model != "" {
					model.PoolMembers = append(model.PoolMembers, candidate.ModelOrAlias.Model)
				}
			}
			for base, family := range result.Status.GroupedModels {
				if slices.Contains(members, family.DisplayName) {
					model.PoolMembers = append(model.PoolMembers, base)
				}
			}
			slices.Sort(model.PoolMembers)
			model.PoolMembers = slices.Compact(model.PoolMembers)

			model.Windows = nil
			kinds := map[string]bool{}
			for _, bucket := range group.Buckets {
				kind, minutes := "", int64(0)
				switch bucket.Window {
				case "5h":
					kind, minutes = "primary", 300
				case "weekly":
					kind, minutes = "secondary", 10080
				default:
					continue
				}
				if kinds[kind] {
					model.Windows = nil
					break
				}
				kinds[kind] = true
				norm, ok := normalizeQuotaFraction(bucket.RemainingFraction, bucket.Disabled, bucket.ResetTime, at)
				if !ok {
					continue
				}
				reset := int64(0)
				if norm.resetsAtMS != nil {
					reset = *norm.resetsAtMS
				}
				model.Windows = append(model.Windows, reportingv1.CapacityModelWindow{Kind: kind, Minutes: minutes, Observations: []reportingv1.CapacityModelObservation{{AtMS: at, UsedPercent: new(float64(norm.usedPercent)), ResetMS: reset}}})
			}
		}
		if matched != 1 {
			model.PoolID, model.PoolName, model.PoolBasis = "", "", ""
			model.Windows = nil
			model.PoolMembers = nil
		}
		models = append(models, model)
	}
	return models
}

func declaredCapacityMember(cfg LSClientModelConfig, families map[string]LSGroupedModel, members []string) bool {
	if slices.Contains(members, cfg.Label) {
		return true
	}
	for base, family := range families {
		if !slices.Contains(members, family.DisplayName) {
			continue
		}
		if cfg.ModelID == base {
			return true
		}
		for _, level := range family.SupportedThinkingLevels {
			if level.ThinkingSuffix != "" && cfg.ModelID == base+"-"+level.ThinkingSuffix {
				return true
			}
		}
	}
	return false
}

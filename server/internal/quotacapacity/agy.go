package quotacapacity

import (
	"slices"
	"strconv"

	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
)

// ownAGYInputs 使用模型自有 quotaInfo，不从名称或相同比例推断共享池。
func ownAGYInputs(account string, evidence SourceEvidence, at int64) []Input {
	prices, version := agyReferenceModels(evidence, at)
	out := []Input{}
	// 一份旧目录可以同时包含原枚举和标准名。合并同一个自有窗口的观测，消费只挂载一次。
	groups := map[string][]int{}
	for i, m := range evidence.Models {
		groups[m.ID] = append(groups[m.ID], i)
	}
	for i, model := range evidence.Models {
		if groups[model.ID][0] != i {
			continue
		}
		pool := "agy.model:" + model.ID
		in := Input{Provider: "agy", Account: account, Pool: pool, Window: pool, Scope: "center_observed_only", EvaluatedAtMS: at, PriceVersion: version, PrecisionPP: 1, Targets: []string{model.ID}, Models: slices.Clone(prices), Coverage: evidence.Coverage, State: "unavailable", Reason: evidence.Reason}
		for _, f := range evidence.Facts {
			f.Pool = ""
			if f.Model == model.ID {
				f.Pool = pool
			}
			in.Facts = append(in.Facts, f)
		}
		observations := map[int64]Observation{}
		for _, index := range groups[model.ID] {
			for _, o := range evidence.Models[index].Observations {
				if o.AtMS > at || o.UsedPercent == nil {
					continue
				}
				epoch, rule := "", ""
				for _, c := range in.Coverage {
					if c.FromMS <= o.AtMS && o.AtMS <= c.ThroughMS {
						if epoch != "" && epoch != c.Epoch {
							epoch = ""
							rule = ""
							break
						}
						epoch = c.Epoch
						rule = evidence.Rules[epoch]
					}
				}
				recordAGYObservation(&in, observations, Observation{AtMS: o.AtMS, ResetMS: o.ResetMS, UsedPercent: *o.UsedPercent, Epoch: epoch, Rule: rule, Trusted: epoch != ""})
				if o.AtMS >= in.SnapshotAtMS {
					in.SnapshotAtMS = o.AtMS
					in.ResetMS = o.ResetMS
					in.RemainingPercent = new(100 - *o.UsedPercent)
					in.Rule = rule
				}
			}
		}
		for _, o := range observations {
			in.Observations = append(in.Observations, o)
		}
		if in.SnapshotAtMS > 0 && at-in.SnapshotAtMS <= 5*60_000 {
			in.State = "fresh"
		}
		found := false
		for i := range in.Models {
			if in.Models[i].ID == model.ID {
				in.Models[i].Name = model.Name
				in.Models[i].Pool = pool
				in.Models[i].Support = "reference"
				found = true
			}
		}
		if !found {
			in.Models = append(in.Models, Model{ID: model.ID, Name: model.Name, Pool: pool, Support: "reference", Access: "unknown"})
		}
		in.Models = ConfirmObserved(in.Models, "agy", pool, in.Facts, at)
		out = append(out, in)
	}
	return out
}

func recordAGYObservation(in *Input, observations map[int64]Observation, obs Observation) {
	if old, exists := observations[obs.AtMS]; exists {
		if old.UsedPercent != obs.UsedPercent || old.ResetMS != obs.ResetMS {
			in.Reason = "source_conflict"
			obs.Trusted = false
		}
		obs.Trusted = obs.Trusted && old.Trusted
	}
	observations[obs.AtMS] = obs
}

// AGYInputs 优先按来源明确声明的共享池和窗口建立输入；旧元数据保留模型自有窗口。
func AGYInputs(account string, evidence SourceEvidence, at int64) []Input {
	// 老客户端把占位符写入模型 ID 和事实；先统一两侧，再按官方声明关联池。
	evidence.Models = slices.Clone(evidence.Models)
	for i, m := range evidence.Models {
		evidence.Models[i].ID = Canonical("agy", m.ID)
	}
	evidence.Facts = slices.Clone(evidence.Facts)
	for i, f := range evidence.Facts {
		evidence.Facts[i].Model = Canonical("agy", f.Model)
	}
	prices, version := agyReferenceModels(evidence, at)
	aliases := map[string]string{}
	membership := map[string]string{}
	for _, m := range evidence.Models {
		for _, alias := range m.Aliases {
			key := Canonical("agy", alias)
			// 基础响应名可由多个档位共享，只能用官方池成员关系归池。
			if key == pricing.AGYHeliumBase && pricing.IsAGYHeliumTier(m.ID) {
				continue
			}
			if previous, ok := aliases[key]; ok && previous != m.ID {
				aliases[key] = ""
			} else {
				aliases[key] = m.ID
			}
		}
		if m.PoolID != "" {
			membership[m.ID] = m.PoolID
			for _, id := range m.PoolMembers {
				membership[Canonical("agy", id)] = m.PoolID
			}
		}
	}
	inputs := []Input{}
	indices := map[string]int{}
	observations := map[string]map[int64]Observation{}
	legacy := evidence
	legacy.Models = nil
	for _, m := range evidence.Models {
		if m.PoolBasis != "official_group_description" || m.PoolID == "" || len(m.Windows) == 0 {
			legacy.Models = append(legacy.Models, m)
			continue
		}
		for _, window := range m.Windows {
			key := m.PoolID + ":" + strconv.FormatInt(window.Minutes, 10)
			slot, ok := indices[key]
			if !ok {
				slot = len(inputs)
				indices[key] = slot
				observations[key] = map[int64]Observation{}
				in := Input{Provider: "agy", Account: account, Pool: m.PoolID, PoolName: m.PoolName, Window: key, WindowMinutes: window.Minutes, Rule: evidence.Rule, Scope: "center_observed_only", EvaluatedAtMS: at, PriceVersion: version, PrecisionPP: 1, Models: slices.Clone(prices), Targets: []string{}, Coverage: evidence.Coverage, State: "unavailable", Reason: evidence.Reason}
				// shortcut: 示例美元预算不是实际配额，获得同池有效样本后自动替换。
				if window.Minutes == 300 {
					in.ReferenceBudget = &ReferenceBudget{FullAPIMicros: 150_000_000, Version: "agy-example-budget-v1"}
				} else if window.Minutes == 10080 {
					in.ReferenceBudget = &ReferenceBudget{FullAPIMicros: 600_000_000, Version: "agy-example-budget-v1"}
				}
				inputs = append(inputs, in)
			}
			in := &inputs[slot]
			if !slices.Contains(in.Targets, m.ID) {
				in.Targets = append(in.Targets, m.ID)
				found := false
				for i := range in.Models {
					if in.Models[i].ID == m.ID {
						in.Models[i].Name = m.Name
						in.Models[i].Pool = m.PoolID
						in.Models[i].Support = "reference"
						found = true
					}
				}
				if !found {
					in.Models = append(in.Models, Model{ID: m.ID, Name: m.Name, Pool: m.PoolID, Support: "reference", Access: "unknown"})
				}
			}
			for _, o := range window.Observations {
				if o.AtMS > at || o.UsedPercent == nil {
					continue
				}
				epoch, rule := "", ""
				for _, c := range in.Coverage {
					if c.FromMS <= o.AtMS && o.AtMS <= c.ThroughMS {
						if epoch != "" && epoch != c.Epoch {
							epoch, rule = "", ""
							break
						}
						epoch, rule = c.Epoch, evidence.Rules[c.Epoch]
					}
				}
				obs := Observation{AtMS: o.AtMS, StartMS: 0, ResetMS: o.ResetMS, UsedPercent: *o.UsedPercent, Epoch: epoch, Rule: rule, Trusted: epoch != ""}
				if o.ResetMS > 0 {
					obs.StartMS = o.ResetMS - window.Minutes*60_000
				}
				recordAGYObservation(in, observations[key], obs)
				if o.AtMS >= in.SnapshotAtMS {
					in.SnapshotAtMS = o.AtMS
					in.StartMS = obs.StartMS
					in.ResetMS = o.ResetMS
					in.RemainingPercent = new(100 - *o.UsedPercent)
				}
			}
		}
	}
	for key, slot := range indices {
		in := &inputs[slot]
		for _, o := range observations[key] {
			in.Observations = append(in.Observations, o)
		}
		for _, f := range evidence.Facts {
			if id := aliases[f.Model]; id != "" {
				f.Model = id
			}
			f.Pool = membership[f.Model]
			in.Facts = append(in.Facts, f)
		}
		if in.SnapshotAtMS > 0 && at-in.SnapshotAtMS <= 5*60_000 {
			in.State = "fresh"
		}
		in.Models = ConfirmObserved(in.Models, "agy", in.Pool, in.Facts, at)
	}
	return append(inputs, ownAGYInputs(account, legacy, at)...)
}

// 当前档位即使未在价目菜单单列，也使用既有目录的精确费率。
func agyReferenceModels(evidence SourceEvidence, at int64) ([]Model, string) {
	models, version := ReferenceModels("agy", at)
	seen := map[string]bool{}
	for _, m := range models {
		seen[m.ID] = true
	}
	for _, m := range evidence.Models {
		for _, id := range append([]string{m.ID}, m.PoolMembers...) {
			id = Canonical("agy", id)
			if seen[id] {
				continue
			}
			rate, ok := pricing.AGYRateAt(id, at)
			if !ok {
				continue
			}
			seen[id] = true
			models = append(models, Model{ID: id, Name: rate.DisplayName, Support: "unknown", Access: "unknown", API: Rates{new(rate.InputMicros), new(rate.CachedMicros), nil, new(rate.OutputMicros)}})
		}
	}
	return models, version
}

package reportingv1

import (
	"math"
	"slices"
	"strings"
)

// CapacityEvidence 声明已导出的完整消费范围；中心必须核对事实集合及发布状态。
type CapacityModelObservation struct {
	AtMS        int64    `json:"at_ms"`
	UsedPercent *float64 `json:"used_percent"`
	ResetMS     int64    `json:"reset_ms"`
}

// CapacityModel 来自账号夹读确认的当前模型配置，不包含原始响应。
type CapacityModel struct {
	Aliases      []string                   `json:"aliases,omitempty"`
	PoolID       string                     `json:"pool_id,omitempty"`
	PoolName     string                     `json:"pool_name,omitempty"`
	PoolBasis    string                     `json:"pool_basis,omitempty"`
	PoolMembers  []string                   `json:"pool_members,omitempty"`
	Windows      []CapacityModelWindow      `json:"windows,omitempty"`
	ID           string                     `json:"id"`
	Name         string                     `json:"name"`
	Observations []CapacityModelObservation `json:"observations"`
}

// CapacityModelWindow 仅承载官方分组明确标识的额度窗口；reset 未提供时保留0。
type CapacityModelWindow struct {
	Kind         string                     `json:"kind"`
	Minutes      int64                      `json:"minutes"`
	Observations []CapacityModelObservation `json:"observations"`
}

type CapacityEvidence struct {
	Models        []CapacityModel `json:"models,omitempty"`
	Provider      string          `json:"provider"`
	AccountID     string          `json:"account_id"`
	LocalScope    string          `json:"local_scope"`
	PoolID        string          `json:"pool_id"`
	Rule          string          `json:"rule"`
	SourceEpoch   string          `json:"source_epoch"`
	HomeID        string          `json:"home_id"`
	FromMS        int64           `json:"from_ms"`
	ThroughMS     int64           `json:"through_ms"`
	CollectedAtMS int64           `json:"collected_at_ms"`
	FactCount     int64           `json:"fact_count"`
	FactsDigest   string          `json:"facts_digest"`
}

func (c CapacityEvidence) Valid() bool {
	if len(c.Models) > 64 || len(c.Models) > 0 && (c.Provider != "agy" || c.PoolID != "agy.account") {
		return false
	}
	seen := map[string]bool{}
	aliases := map[string]string{}
	memberPools := map[string]string{}
	for _, m := range c.Models {
		if !identifier(m.ID, 128) || !identifier(m.Name, 255) || seen[m.ID] || len(m.Observations) > 256 || len(m.Aliases) > 16 || len(m.Windows) > 2 || len(m.PoolMembers) > 128 {
			return false
		}
		for _, alias := range append(slices.Clone(m.Aliases), m.ID) {
			if !identifier(alias, 128) || aliases[alias] != "" && aliases[alias] != m.ID {
				return false
			}
			aliases[alias] = m.ID
		}
		if m.PoolID != "" && (!identifier(m.PoolID, 128) || !strings.HasPrefix(m.PoolID, "agy.group:") || !identifier(m.PoolName, 255) || m.PoolBasis != "official_group_description") {
			return false
		}
		if m.PoolID == "" && (len(m.Windows) > 0 || m.PoolName != "" || m.PoolBasis != "" || len(m.PoolMembers) > 0) {
			return false
		}
		members := append([]string{m.ID}, m.Aliases...)
		members = append(members, m.PoolMembers...)
		for _, member := range members {
			if !identifier(member, 128) {
				return false
			}
			if previous, exists := memberPools[member]; exists && previous != m.PoolID {
				return false
			}
			memberPools[member] = m.PoolID
		}
		windows := map[string]bool{}
		for _, w := range m.Windows {
			if windows[w.Kind] || !(w.Kind == "primary" && w.Minutes == 300 || w.Kind == "secondary" && w.Minutes == 10080) || len(w.Observations) > 256 {
				return false
			}
			windows[w.Kind] = true
			for _, o := range w.Observations {
				if !validCapacityObservation(o, c.CollectedAtMS) {
					return false
				}
			}
		}
		seen[m.ID] = true
		for _, o := range m.Observations {
			if !validCapacityObservation(o, c.CollectedAtMS) {
				return false
			}
		}
	}

	return slices.Contains([]string{"codex", "cursor", "grok", "agy"}, c.Provider) && identifier(c.AccountID, 255) && identifier(c.LocalScope, 128) && c.LocalScope != "default" && identifier(c.PoolID, 128) && identifier(c.Rule, 128) && identifier(c.SourceEpoch, 128) && identifier(c.HomeID, 128) && timestamp(c.FromMS) && timestamp(c.ThroughMS) && timestamp(c.CollectedAtMS) && c.FromMS <= c.ThroughMS && c.ThroughMS <= c.CollectedAtMS && c.FactCount >= 0 && c.FactCount <= MaxSnapshotFacts && len(c.FactsDigest) == 64 && strings.Trim(c.FactsDigest, "0123456789abcdef") == ""
}

func validCapacityObservation(o CapacityModelObservation, at int64) bool {
	return timestamp(o.AtMS) && o.AtMS <= at && timestamp(o.ResetMS) && (o.UsedPercent == nil || !math.IsNaN(*o.UsedPercent) && !math.IsInf(*o.UsedPercent, 0) && *o.UsedPercent >= 0 && *o.UsedPercent <= 100)
}

// CapacityFactsDigest 使用排序后的全局事实 ID 证明集合，不改变事实身份。
func CapacityFactsDigest(ids []string) string {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	return Key(ids...)
}

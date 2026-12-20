package store

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"gorm.io/gorm"

	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
	"github.com/SisyphusSQ/codex-pulse/internal/quotaevidence"
)

// CapacityEvidence 读取原始观测与活动索引；不使用节奏曲线压缩点或历史邮箱猜归属。
func (r *Repository) CapacityEvidence(ctx context.Context, provider, account string, source ReportingSource, at int64) (quotaevidence.SourceEvidence, error) {
	return r.codexCapacityEvidence(ctx, provider, account, source, at, true)
}

// CodexWindowObservations returns arbitrated quota observations using the same
// account boundaries and gap detection as capacity evidence.
func (r *Repository) CodexWindowObservations(ctx context.Context, account string, source ReportingSource, at int64) (map[string][]quotaevidence.Observation, error) {
	evidence, err := r.codexCapacityEvidence(ctx, "codex", account, source, at, false)
	return evidence.Observations, err
}

func (r *Repository) codexCapacityEvidence(ctx context.Context, provider, account string, source ReportingSource, at int64, includeFacts bool) (quotaevidence.SourceEvidence, error) {
	out := quotaevidence.SourceEvidence{Facts: []quotaevidence.Fact{}, Coverage: []quotaevidence.Coverage{}, Observations: map[string][]quotaevidence.Observation{}}
	if account == "" {
		out.Reason = "identity_unknown"
		return out, nil
	}
	// AGY 的 quota group 尚无明确 model ID 成员；不能沿用按名称/相同比例归池。
	if provider == "agy" {
		out.Reason = "pool_unknown"
		return out, nil
	}
	// Cursor/Grok 现有来源只持有安装级用量，没有可夹读确认的账号身份。
	if provider != "codex" {
		out.Reason = "identity_unknown"
		return out, nil
	}
	err := r.database.ViewSnapshot(ctx, func(ctx context.Context, db *gorm.DB) error {
		binding, err := loadStoredCodexAccountBinding(ctx, db)
		if err != nil {
			return err
		}
		if binding.State != CodexAccountBindingConfirmed || binding.AccountScope == nil || *binding.AccountScope != account {
			out.Reason = "identity_unknown"
			return nil
		}
		var state struct {
			Index                  codexCapacityIndex `gorm:"embedded"`
			HomePath, HomeDeviceID string
			HomeInode              int64
			TokenScanFinishedAtMS  *int64
		}
		if err := db.Table("light_index_state").Where("state_id = 1").Take(&state).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				out.Reason = "data_incomplete"
				return nil
			}
			return err
		}
		if state.HomePath != source.Path || state.HomeDeviceID != source.DeviceID || state.HomeInode != source.Inode {
			out.Reason = "identity_unknown"
			return nil
		}
		var ranges []ReportingAccountRange
		if err := db.Raw(`SELECT q.account_scope, c.binding_generation, MIN(q.first_observed_at_ms) AS from_ms, MAX(q.first_observed_at_ms) AS through_ms
FROM quota_observations q JOIN source_refresh_claims c ON c.claim_id=q.request_id
JOIN source_refresh_schedules s ON s.source_instance_id=c.source_instance_id
WHERE s.source_type='app_server_rate_limits' AND s.scope_key=q.account_scope
AND c.state='completed' AND c.binding_generation>0 AND q.account_scope<>'default'
AND q.source='app_server' AND q.validity='accepted' AND q.limit_id='codex'
AND q.first_observed_at_ms=q.last_observed_at_ms
AND q.first_observed_at_ms BETWEEN c.started_at_ms AND c.expires_at_ms
AND q.first_observed_at_ms BETWEEN ? AND ? GROUP BY q.account_scope,c.binding_generation ORDER BY from_ms,through_ms`, source.StartAtMS, at).Scan(&ranges).Error; err != nil {
			return err
		}
		for i, v := range ranges {
			if v.AccountScope != account {
				continue
			}
			overlap := false
			for j, other := range ranges {
				if i != j && v.FromMS <= other.ThroughMS && other.FromMS <= v.ThroughMS {
					overlap = true
					break
				}
			}
			if overlap {
				continue
			}
			through := v.ThroughMS
			if state.TokenScanFinishedAtMS != nil {
				through = min(through, *state.TokenScanFinishedAtMS)
			} else {
				through = 0
			}
			out.Coverage = append(out.Coverage, quotaevidence.Coverage{FromMS: max(v.FromMS, source.HomeConfirmedAtMS), ThroughMS: through, Epoch: strconv.FormatInt(v.BindingGeneration, 10), Complete: state.Index.TokenScanState == "complete" && through >= v.FromMS})
		}
		projection, err := r.projectCodexCapacity(db, source, state.Index, out.Coverage)
		if err != nil {
			return err
		}
		out.Coverage = slices.Clone(projection.coverage)
		for i := range out.Coverage {
			out.Coverage[i].AvailableAtMS = at
		}
		if !projection.complete {
			out.Reason = "data_incomplete"
		}
		if includeFacts {
			out.Facts = projection.facts
		}
		// Read just the evidence for this exact observation and window. Keep
		// rejected and unbound rows in the observation budget.
		rows, err := db.Raw(`SELECT q.first_observed_at_ms,q.last_observed_at_ms,q.window_kind,q.limit_id,
   q.plan_type,q.resets_at_ms,q.window_minutes,q.used_percent,q.validity,
   COALESCE(e.disposition,''),COALESCE(e.window_generation,0)
   FROM quota_observations q LEFT JOIN quota_arbitration_evidence e
   ON e.account_scope=q.account_scope AND e.window_kind=q.window_kind AND e.limit_id=q.limit_id AND e.observation_id=q.observation_id
   WHERE q.account_scope=? AND q.source='app_server' AND q.first_observed_at_ms BETWEEN ? AND ?
   ORDER BY q.first_observed_at_ms,q.observation_id LIMIT ?`, account, source.StartAtMS, at, quotaevidence.MaxObservations+1).Rows()
		if err != nil {
			return err
		}
		defer rows.Close()
		count := 0
		var o quotaObservationModel
		var disposition string
		var generation int64
		for rows.Next() {
			count++
			if count > quotaevidence.MaxObservations {
				return quotaevidence.ErrBudget
			}
			if err := rows.Scan(&o.FirstObservedAtMS, &o.LastObservedAtMS, &o.WindowKind, &o.LimitID, &o.PlanType, &o.ResetsAtMS, &o.WindowMinutes, &o.UsedPercent, &o.Validity, &disposition, &generation); err != nil {
				return err
			}
			allowed := disposition == string(QuotaEvidenceSelected) || disposition == string(QuotaEvidenceEligible) || disposition == string(QuotaEvidenceSuperseded)
			if o.LimitID == nil {
				continue
			}
			epoch := ""
			for _, c := range out.Coverage {
				if c.FromMS <= o.FirstObservedAtMS && o.FirstObservedAtMS <= c.ThroughMS {
					epoch = c.Epoch
					break
				}
			}
			key := o.WindowKind + ":" + *o.LimitID
			rule := "unknown"
			if o.PlanType != nil {
				rule = *o.PlanType
			}
			reset := o.ResetsAtMS
			if allowed && generation > 0 {
				reset = generation
			}
			out.Observations[key] = append(out.Observations[key], quotaevidence.Observation{AtMS: o.FirstObservedAtMS, StartMS: reset - o.WindowMinutes*60_000, ResetMS: reset, UsedPercent: o.UsedPercent, Epoch: epoch, Rule: rule, Trusted: allowed && o.Validity == "accepted" && o.FirstObservedAtMS == o.LastObservedAtMS && epoch != "" && rule != "unknown"})
		}
		return rows.Err()
	})
	return out, err
}

func (r *Repository) scanCodexCapacity(db *gorm.DB, source ReportingSource, coverage []quotaevidence.Coverage) (codexCapacityProjection, error) {
	facts := []quotaevidence.Fact{}
	after := ""
	complete := true
	gaps := map[string][]int64{}
	for {
		page := ReportingPage{}
		if err := r.exportReportingCodexTokens(db, source, after, &page, codexCapacityExport); err != nil {
			if errors.Is(err, ErrReportingSource) {
				complete = false
				break
			}
			return codexCapacityProjection{}, err
		}
		complete = complete && page.Authority
		for _, s := range page.Sessions {
			complete = complete && s.Complete
			previous := int64(-1)
			ordinals := map[string]int64{}
			for _, c := range s.Contributions {
				if c.ObservedAtMS == nil {
					if c.TotalTokens != nil && *c.TotalTokens > 0 {
						complete = false
					}
					continue
				}
				time := *c.ObservedAtMS
				id := ""
				for _, cr := range coverage {
					if time < cr.FromMS || time > cr.ThroughMS {
						continue
					}
					// An identical contribution necessarily has the same time.
					// Count every candidate at that time, including an unattributed
					// predecessor, before deciding whether it can be published.
					if id == "" {
						id, _ = reportingContributionID(s.Provider, s.SessionID, c, ordinals)
					}
					knownStart := previous >= cr.FromMS && previous <= time || s.CreatedAtMS != nil && *s.CreatedAtMS >= cr.FromMS && *s.CreatedAtMS <= time
					if knownStart {
						model := ""
						if c.Model != nil {
							model = attribution.NormalizeModel(*c.Model).Key
						}
						facts = append(facts, quotaevidence.Fact{ID: id, Model: model, Pool: "codex", Epoch: cr.Epoch, AtMS: time, AvailableAtMS: s.CollectedAtMS, Usage: quotaevidence.Usage{Input: c.InputTokens, CacheRead: c.CachedTokens, CacheWrite: c.CacheWriteTokens, Output: c.OutputTokens, Reasoning: c.ReasoningTokens, Total: c.TotalTokens}})
					} else if c.TotalTokens != nil && *c.TotalTokens > 0 || c.CachedTokens != nil && *c.CachedTokens > 0 {
						// 跨身份的增量只切断其所在时刻，不能抹去之前已确认的区间。
						gaps[cr.Epoch] = append(gaps[cr.Epoch], time)
					}
				}
				previous = time
				if len(facts) > quotaevidence.MaxFacts {
					return codexCapacityProjection{}, quotaevidence.ErrBudget
				}
			}
		}
		if page.Next == "" || page.Next == after {
			break
		}
		after = page.Next
	}
	segments := []quotaevidence.Coverage{}
	for _, c := range coverage {
		times := gaps[c.Epoch]
		slices.Sort(times)
		for _, at := range slices.Compact(times) {
			if at > c.FromMS+1 {
				before := c
				before.ThroughMS = at - 1
				segments = append(segments, before)
			}
			c.FromMS = at
		}
		segments = append(segments, c)
	}
	coverage = segments
	kept := facts[:0]
	for _, f := range facts {
		for _, c := range coverage {
			if f.Epoch == c.Epoch && f.AtMS > c.FromMS && f.AtMS <= c.ThroughMS {
				kept = append(kept, f)
				break
			}
		}
	}
	facts = kept
	if !complete {
		for i := range coverage {
			coverage[i].Complete = false
		}
	}
	return codexCapacityProjection{facts: facts, coverage: coverage, complete: complete}, nil
}

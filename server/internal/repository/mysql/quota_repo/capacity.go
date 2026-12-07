package quota_repo

import (
	"context"
	"encoding/json/v2"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	quota_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/quota_dto"
	"github.com/SisyphusSQ/codex-pulse/server/internal/quotacapacity"
	reporting_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/reporting_repo"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func (r *Quota) CapacityEvidence(ctx context.Context, q quota_dto.Query, provider, account, pool string, at int64) (quotacapacity.SourceEvidence, error) {
	out := quotacapacity.SourceEvidence{Facts: []quotacapacity.Fact{}, Coverage: []quotacapacity.Coverage{}, Reason: "data_incomplete", Rules: map[string]string{}}
	var proofs []reporting_do.CapacityEvidence
	db := r.engine.DB(ctx).Model(&reporting_do.CapacityEvidence{}).Where("provider=? AND account_key=? AND pool_id=? AND through_ms>=? AND collected_at_ms<=? AND received_at_ms<=?", provider, account, pool, max(0, at-28*quotacapacity.DayMS), at, at)
	if q.ClientID != "" {
		db = db.Where("client_id=?", q.ClientID)
	}
	var catalog reporting_do.CapacityEvidence
	if provider == "agy" {
		if err := db.Session(new(gorm.Session)).Where("from_ms=through_ms").Order("collected_at_ms DESC,id DESC").Limit(1).Find(&catalog).Error; err != nil {
			return out, err
		}
		if catalog.ID > 0 {
			db = db.Where("client_id=? AND home_id=? AND rule=?", catalog.ClientID, catalog.HomeID, catalog.Rule)
		}
	}
	// 目录的零跨度范围不占训练证明预算，也不能被当作完整消费覆盖。
	db = db.Where("from_ms < through_ms")
	latest := db.Select("*, ROW_NUMBER() OVER (PARTITION BY client_id,home_id,source_epoch,rule,from_ms ORDER BY through_ms DESC,id DESC) AS evidence_rank")
	limit := 1025
	// AGY滚动保留区间会改变起点；只使用当前来源最新声明，不能拼接相互覆盖的旧代次。
	if provider == "agy" {
		limit = 1
	}
	if err := r.engine.DB(ctx).Table("(?) AS e", latest).Where("evidence_rank=1").Order("through_ms DESC,id DESC").Limit(limit).Find(&proofs).Error; err != nil {
		return out, err
	}
	if len(proofs) > 1024 {
		return out, utils.ErrRequestBudget
	}
	// 最新已接收目录独立于事实完整性；训练仍需下方完整性证明。
	if catalog.ID == 0 && len(proofs) > 0 {
		catalog = proofs[0]
	}
	if catalog.ModelsJSON != nil {
		if err := json.Unmarshal([]byte(*catalog.ModelsJSON), &out.Models); err != nil {
			return out, err
		}
		out.Rule = catalog.Rule
	}
	factIDs := map[string]bool{}
	budget := 0
	for _, proof := range proofs {
		if provider == "agy" && (proof.ClientID != catalog.ClientID || proof.HomeID != catalog.HomeID || proof.Rule != catalog.Rule) {
			continue
		}
		filter := q
		filter.ClientID = proof.ClientID
		facts := r.accountTokenFacts(ctx, filter, provider, account, proof.FromMS+1, proof.ThroughMS+1, at).Select("id,observed_at_ms,total_tokens")
		usage := reporting_repo.PublishedUsage(r.engine.DB(ctx)).
			Joins("JOIN pulse_sessions s ON s.id=u.session_key AND s.provider=? AND s.deleted=0", provider).
			Where("EXISTS (SELECT 1 FROM pulse_session_sources source WHERE source.session_key=u.session_key AND source.client_id=? AND source.home_id=?)", proof.ClientID, proof.HomeID).
			Where("u.observed_at_ms>? AND u.observed_at_ms<=?", proof.FromMS, proof.ThroughMS).
			Select("u.contribution_id,u.observed_at_ms,u.total_tokens,u.model,u.input_tokens,u.cached_tokens,u.cache_write_tokens,u.output_tokens,u.reasoning_tokens,s.complete,s.conflict").Limit(quotacapacity.MaxFacts + 1)
		var publishedCount int64
		if err := r.engine.DB(ctx).Table("(?) AS published", usage).Count(&publishedCount).Error; err != nil {
			return out, err
		}
		if publishedCount > quotacapacity.MaxFacts {
			return out, utils.ErrRequestBudget
		}
		if publishedCount != proof.FactCount {
			continue
		}
		var rows []quota_dto.CapacityFact
		err := r.engine.DB(ctx).Table("(?) AS facts", facts).Joins("LEFT JOIN (?) AS u ON u.contribution_id=facts.id AND u.observed_at_ms=facts.observed_at_ms AND u.total_tokens=facts.total_tokens", usage).Select("facts.id,facts.observed_at_ms AS at_ms,u.contribution_id IS NOT NULL AND u.complete=1 AND u.conflict=0 AS matched,u.model,u.input_tokens AS input,u.cached_tokens AS cache_read,u.cache_write_tokens AS cache_write,u.output_tokens AS output,u.reasoning_tokens AS reasoning,facts.total_tokens AS total").Limit(quotacapacity.MaxFacts + 1).Scan(&rows).Error
		if err != nil {
			return out, err
		}
		budget += len(rows)
		if budget > quotacapacity.MaxFacts {
			return out, utils.ErrRequestBudget
		}
		ids := make([]string, 0, len(rows))
		complete := true
		for _, row := range rows {
			ids = append(ids, row.ID)
			complete = complete && row.Matched
		}
		if int64(len(ids)) != proof.FactCount || reportingv1.CapacityFactsDigest(ids) != proof.FactsDigest || !complete {
			continue
		}
		epoch := reportingv1.Key(account, provider, pool, proof.Rule, proof.ClientID, proof.HomeID, proof.SourceEpoch)
		out.Rules[epoch] = proof.Rule
		out.Coverage = append(out.Coverage, quotacapacity.Coverage{Source: proof.ClientID, FromMS: proof.FromMS, ThroughMS: proof.ThroughMS, AvailableAtMS: at, Epoch: epoch, Complete: true})
		for _, row := range rows {
			if factIDs[row.ID] {
				continue
			}
			factIDs[row.ID] = true
			model := ""
			if row.Model != nil {
				model = quotacapacity.Canonical(provider, *row.Model)
			}
			out.Facts = append(out.Facts, quotacapacity.Fact{ID: row.ID, AtMS: row.AtMS, AvailableAtMS: at, Model: model, Pool: pool, Epoch: epoch, Usage: quotacapacity.Usage{Input: row.Input, CacheRead: row.CacheRead, CacheWrite: row.CacheWrite, Output: row.Output, Reasoning: row.Reasoning, Total: row.Total}})
		}
	}
	if len(out.Coverage) > 0 {
		out.Reason = ""
	}
	return out, nil
}

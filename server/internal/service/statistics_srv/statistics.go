package statistics_srv

import (
	"context"
	"encoding/json/v2"
	"math/big"
	"strconv"
	"strings"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	access_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/access_do"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	access_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/access_dto"
	statistics_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/statistics_dto"
	statistics_vo "github.com/SisyphusSQ/codex-pulse/server/internal/models/vo/statistics_vo"
	statistics_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/statistics_repo"
	access_srv "github.com/SisyphusSQ/codex-pulse/server/internal/service/access_srv"
	"github.com/SisyphusSQ/codex-pulse/server/internal/sessionmerge"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

type Statistics struct {
	repository *statistics_repo.Statistics
	now        func() time.Time
	cache      *statisticsCache
}

func NewStatistics(repository *statistics_repo.Statistics) *Statistics {
	return &Statistics{repository: repository, now: time.Now}
}

// statisticsRead 仅保存本次只读快照的计算状态；对外只返回明确 VO。
type statisticsRead struct {
	q                                                                 statistics_dto.StatisticsQuery
	projects                                                          map[string]reporting_do.Project
	metadata                                                          map[string]reporting_do.Session
	sources                                                           map[string][]statistics_vo.StatisticsSource
	clients                                                           map[string]access_do.Client
	status                                                            []reporting_do.DeviceStatus
	total                                                             *statisticsAggregate
	providers, models, days, sessions, hours, projectGroups, timeline map[string]*statisticsAggregate
	providerSeen                                                      map[string]bool
	openCodeCoverage                                                  map[string]struct{}
	collected                                                         *int64
	modelDays                                                         map[string]*statisticsAggregate
	modelTotals                                                       map[string]*statisticsAggregate
	cursorPools                                                       map[string]*statisticsAggregate
	modelTrendExceeded                                                bool
	heatmapOnly                                                       bool
	usageOnly                                                         bool
	projection                                                        string
	dayStart, dayEnd                                                  int64
	dayKey                                                            string
}

func (s *Statistics) read(ctx context.Context, q statistics_dto.StatisticsQuery) (*statisticsRead, error) {
	return s.readWithModelTrend(ctx, q, false)
}
func (s *Statistics) readWithModelTrend(ctx context.Context, q statistics_dto.StatisticsQuery, include bool) (*statisticsRead, error) {
	return s.readFacts(ctx, q, include, false)
}
func (s *Statistics) readFacts(ctx context.Context, q statistics_dto.StatisticsQuery, include, heatmapOnly bool) (*statisticsRead, error) {
	return s.readProjection(ctx, q, include, heatmapOnly, "all")
}
func (s *Statistics) readFor(ctx context.Context, q statistics_dto.StatisticsQuery, projection string) (*statisticsRead, error) {
	return s.readProjection(ctx, q, false, false, projection)
}
func (s *Statistics) readProjection(ctx context.Context, q statistics_dto.StatisticsQuery, include, heatmapOnly bool, projection string) (*statisticsRead, error) {
	out := &statisticsRead{q: q, projects: map[string]reporting_do.Project{}, metadata: map[string]reporting_do.Session{}, sources: map[string][]statistics_vo.StatisticsSource{}, clients: map[string]access_do.Client{}, total: newStatisticsAggregate(), providers: map[string]*statisticsAggregate{}, models: map[string]*statisticsAggregate{}, days: map[string]*statisticsAggregate{}, sessions: map[string]*statisticsAggregate{}, hours: map[string]*statisticsAggregate{}, projectGroups: map[string]*statisticsAggregate{}, timeline: map[string]*statisticsAggregate{}, providerSeen: map[string]bool{}}
	out.heatmapOnly = heatmapOnly
	out.usageOnly = include && projection != "overview"
	out.projection = projection
	if include {
		out.modelDays = map[string]*statisticsAggregate{}
		out.modelTotals = map[string]*statisticsAggregate{}
		out.cursorPools = map[string]*statisticsAggregate{}
	}
	projects, err := s.repository.Projects(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		out.projects[p.ID] = p
		if out.visibleProvider(p.Provider) && (q.Provider == "" || q.Provider == p.Provider) && (q.ClientID == "" || q.ClientID == p.ClientID) && (q.ProjectID == "" || q.ProjectID == p.GroupID) && p.UpdatedAtMS > 0 {
			out.providerSeen[p.Provider] = true
		}
	}
	clients, err := s.repository.Clients(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range clients {
		out.clients[c.ID] = c
	}
	out.status, err = s.repository.Status(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, st := range out.status {
		if !out.visibleProvider(st.Provider) {
			continue
		}
		if st.CollectedAtMS != nil {
			if out.collected == nil || *st.CollectedAtMS > *out.collected {
				out.collected = st.CollectedAtMS
			}
			if st.Status == "ready" || st.Status == "partial" {
				out.providerSeen[st.Provider] = true
			}
		}
	}
	metadata, err := s.repository.Sessions(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, m := range metadata {
		if !out.visibleProvider(m.Provider) {
			continue
		}
		out.metadata[m.ID] = m
		if q.ClientID == "" && m.CollectedAtMS > 0 {
			out.providerSeen[m.Provider] = true
			if out.collected == nil || m.CollectedAtMS > *out.collected {
				out.collected = new(m.CollectedAtMS)
			}
		}
	}
	// 机器过滤路径先读 pulse_machine_usage_sources 轻量索引，仅按时间范围交集打开对应来源正文，覆盖全部 Provider。
	sourceRows := 0
	factRows := 0
	if q.ClientID == "" {
		if !heatmapOnly && !include && projection != "projects" && projection != "sessions" && projection != "project" {
			err = s.repository.StreamSourceMetadata(ctx, q, func(row statistics_dto.SourceMetadata) error {
				sourceRows++
				if sourceRows > statistics_dto.MaximumStatisticsSources {
					return utils.ErrRequestBudget
				}
				out.sources[row.SessionKey] = append(out.sources[row.SessionKey], statistics_vo.StatisticsSource{ID: row.ID, ClientID: row.ClientID, ClientName: out.clients[row.ClientID].Name, CollectedAtMS: row.CollectedAtMS, Revision: row.Revision, SourceKind: row.SourceKind, Complete: row.Complete, Deleted: row.Deleted})
				return nil
			})
		}
	} else {
		baseMeta := out.metadata
		out.metadata = make(map[string]reporting_do.Session, len(baseMeta))
		var machineSources []reporting_do.MachineUsageSource
		machineSources, err = s.repository.MachineUsageSources(ctx, q)
		if err == nil {
			for _, src := range machineSources {
				if !out.visibleProvider(src.Provider) {
					continue
				}
				m := baseMeta[src.SessionKey]
				m.ID = src.SessionKey
				m.Provider = src.Provider
				m.SessionID = src.SessionID
				m.Title = src.Title
				m.ProjectID = src.ProjectID
				m.CollectedAtMS = src.CollectedAtMS
				m.Complete = src.Complete
				m.Conflict = src.Conflict
				m.CanonicalSourceID = src.SourceID
				if m.CollectedAtMS > 0 {
					out.providerSeen[m.Provider] = true
					if out.collected == nil || m.CollectedAtMS > *out.collected {
						out.collected = new(m.CollectedAtMS)
					}
				}
				if !out.matches(m) {
					continue
				}
				out.metadata[m.ID] = m
				if src.UntimedModels != nil {
					var untimed map[string]int64
					if e := json.Unmarshal([]byte(*src.UntimedModels), &untimed); e != nil {
						return nil, e
					}
					for model, count := range untimed {
						if matchesUsageModel(m.Provider, model, q.Model) {
							out.total.untimed += count
						}
					}
				}
			}
		}
		if err == nil {
			err = s.repository.StreamMachineUsageSources(ctx, q, func(row reporting_do.SessionSource) error {
				sourceRows++
				if sourceRows > statistics_dto.MaximumStatisticsSources {
					return utils.ErrRequestBudget
				}
				m, ok := out.metadata[row.SessionKey]
				if !ok {
					return nil
				}
				source, e := sessionmerge.DecodeSource(row)
				if e != nil {
					return e
				}
				chosen := source.Snapshot
				m.SessionKind = chosen.SessionKind
				m.SourceKind = chosen.SourceKind
				m.HistoryStartAtMS = chosen.HistoryStartAtMS
				m.CreatedAtMS = chosen.CreatedAtMS
				m.LastActiveAtMS = chosen.LastActiveAtMS
				out.metadata[row.SessionKey] = m
				for _, c := range chosen.Contributions {
					if c.ObservedAtMS == nil || *c.ObservedAtMS < q.StartAtMS || *c.ObservedAtMS >= q.EndAtMS {
						continue
					}
					factRows++
					if factRows > statistics_dto.MaximumStatisticsFacts {
						return utils.ErrRequestBudget
					}
					out.usage(usageFromContribution(row.SessionKey, c))
					if out.modelTrendExceeded && projection != "overview" {
						return utils.ErrRequestBudget
					}
				}
				return nil
			})
		}
		if err == nil && !heatmapOnly && !include && projection != "projects" && projection != "sessions" && projection != "project" {
			metaRows := 0
			err = s.repository.StreamSourceMetadata(ctx, q, func(row statistics_dto.SourceMetadata) error {
				metaRows++
				if metaRows > statistics_dto.MaximumStatisticsSources {
					return utils.ErrRequestBudget
				}
				out.sources[row.SessionKey] = append(out.sources[row.SessionKey], statistics_vo.StatisticsSource{ID: row.ID, ClientID: row.ClientID, ClientName: out.clients[row.ClientID].Name, CollectedAtMS: row.CollectedAtMS, Revision: row.Revision, SourceKind: row.SourceKind, Complete: row.Complete, Deleted: row.Deleted})
				return nil
			})
		}
	}
	if err != nil {
		return nil, err
	}
	if q.ClientID == "" {
		for key, m := range out.metadata {
			if !out.matches(m) {
				delete(out.metadata, key)
			}
		}
		// 限制 IN 参数数量；宽搜索仍流式读取并由同一字面匹配结果过滤。
		if q.Search != "" && len(out.metadata) <= 4096 {
			q.MatchedSessionKeys = make([]string, 0, len(out.metadata))
			for key := range out.metadata {
				q.MatchedSessionKeys = append(q.MatchedSessionKeys, key)
			}
		}
		stream := s.repository.StreamUsage
		if heatmapOnly {
			stream = s.repository.StreamHeatmapUsage
		}
		if err := stream(ctx, q, func(row reporting_do.Usage) error {
			if row.ObservedAtMS != nil && (*row.ObservedAtMS < q.StartAtMS || *row.ObservedAtMS >= q.EndAtMS) {
				return nil
			}
			factRows++
			if factRows > statistics_dto.MaximumStatisticsFacts {
				return utils.ErrRequestBudget
			}
			out.usage(row)
			if out.modelTrendExceeded && projection != "overview" {
				return utils.ErrRequestBudget
			}
			return nil
		}); err != nil {
			return nil, err
		}
		if err := s.repository.StreamUntimed(ctx, q, func(row reporting_do.Usage) error {
			factRows++
			if factRows > statistics_dto.MaximumStatisticsFacts {
				return utils.ErrRequestBudget
			}
			if m, ok := out.metadata[row.SessionKey]; ok && matchesUsageModel(m.Provider, valueString(row.Model, "unknown"), q.Model) {
				out.total.untimed++
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}
func usageFromContribution(key string, c reportingv1.Contribution) reporting_do.Usage {
	row := reporting_do.Usage{SessionKey: key, ContributionID: c.ID, ObservedAtMS: c.ObservedAtMS, Model: c.Model, InputTokens: c.InputTokens, CachedTokens: c.CachedTokens, CacheWriteTokens: c.CacheWriteTokens, OutputTokens: c.OutputTokens, ReasoningTokens: c.ReasoningTokens, TotalTokens: c.TotalTokens, CostMicroUSD: c.CostMicroUSD, ReportedChargeMicroUSD: c.ReportedChargeMicroUSD, PricingVersion: c.PricingVersion, PricingMode: c.PricingMode, CostStatus: c.CostStatus}
	if c.Rates != nil {
		row.InputPrice = c.Rates.InputMicroUSD
		row.CachedPrice = c.Rates.CachedMicroUSD
		row.CacheWritePrice = c.Rates.CacheWriteMicroUSD
		row.OutputPrice = c.Rates.OutputMicroUSD
	}
	return row
}
func (o *statisticsRead) visibleProvider(provider string) bool {
	if provider != reportingv1.OpenCodeProvider {
		return true
	}
	switch o.projection {
	case "sessions", "session", "projects", "project":
		return false
	default:
		return o.q.ProjectID == ""
	}
}

func (o *statisticsRead) matches(m reporting_do.Session) bool {
	if o.q.ProjectID != "" && o.projects[m.ProjectID].GroupID != o.q.ProjectID {
		return false
	}
	if o.q.Search != "" {
		term := strings.ToLower(o.q.Search)
		return strings.Contains(strings.ToLower(m.Title), term) || strings.Contains(strings.ToLower(m.SessionID), term) || strings.Contains(strings.ToLower(o.projects[m.ProjectID].Name), term)
	}
	return true
}
func matchesUsageModel(provider, model, filter string) bool {
	if filter == "" || model == filter {
		return true
	}
	if provider != "agy" {
		return false
	}
	id, _ := pricing.ResolveAGYModelID(model, "")
	want, _ := pricing.ResolveAGYModelID(filter, "")
	return want != "" && (id == want || (want == pricing.AGYHeliumBase && pricing.IsAGYHeliumTier(id)))
}

func (o *statisticsRead) usage(row reporting_do.Usage) {
	m, ok := o.metadata[row.SessionKey]
	if !ok || !matchesUsageModel(m.Provider, valueString(row.Model, "unknown"), o.q.Model) {
		return
	}
	if m.Provider == "agy" {
		row.Model = pricing.AGYModelKey(row.Model)
	}
	if row.ObservedAtMS == nil {
		o.total.untimed++
		return
	}
	at := *row.ObservedAtMS
	if at < o.q.StartAtMS || at >= o.q.EndAtMS {
		return
	}
	if m.Provider == reportingv1.OpenCodeProvider && (!m.Complete || m.Conflict) {
		// 汇总需要质量计数，但后台载体不进入产品的会话数量。
		if o.openCodeCoverage == nil {
			o.openCodeCoverage = make(map[string]struct{})
		}
		o.openCodeCoverage[row.SessionKey] = struct{}{}
	}
	o.providerSeen[m.Provider] = true
	if o.dayKey == "" || at < o.dayStart || at >= o.dayEnd {
		start := statisticsDay(at, o.q.Location)
		o.dayStart, o.dayEnd, o.dayKey = start.UnixMilli(), start.AddDate(0, 0, 1).UnixMilli(), start.Format(time.DateOnly)
	}
	day := o.dayKey
	if o.modelDays != nil {
		model := valueString(row.Model, "unknown")
		key := strings.Join([]string{m.Provider, model, day}, "\x00")
		if _, exists := o.modelDays[key]; !exists && len(o.modelDays) >= 20000 {
			o.modelTrendExceeded = true
			if o.projection != "overview" {
				return
			}
			o.modelDays, o.modelTotals, o.cursorPools = nil, nil, nil
		} else {
			aggregateFor(o.modelDays, key).usage(row, day, m.Provider)
			aggregateFor(o.modelTotals, m.Provider+"\x00"+model).usage(row, day, m.Provider)
			if m.Provider == "cursor" {
				aggregateFor(o.cursorPools, pricing.CursorUsagePoolForModel(model, at)).usage(row, day, m.Provider)
			}
		}
	}

	if o.heatmapOnly {
		o.total.usage(row, day, m.Provider)
		aggregateFor(o.days, day).usage(row, day, m.Provider)
		return
	}
	if o.usageOnly {
		for _, g := range []*statisticsAggregate{o.total, aggregateFor(o.providers, m.Provider), aggregateFor(o.days, day)} {
			g.usage(row, day, m.Provider)
		}
		return
	}
	groups := []*statisticsAggregate{o.total}
	if m.Provider != reportingv1.OpenCodeProvider && (o.projection == "all" || o.projection == "overview" || o.projection == "sessions" || o.projection == "session" || o.projection == "project") {
		groups = append(groups, sessionAggregate(o.sessions, row.SessionKey))
	}
	if o.projection == "all" || o.projection == "overview" || o.projection == "session" || o.projection == "project" {
		groups = append(groups, aggregateFor(o.days, day))
	}
	if o.projection == "all" || o.projection == "overview" || o.projection == "project" {
		groups = append(groups, aggregateFor(o.models, valueString(row.Model, "unknown")))
	}
	if m.Provider != reportingv1.OpenCodeProvider && (o.projection == "all" || o.projection == "overview" || o.projection == "projects" || o.projection == "project") {
		groups = append(groups, aggregateFor(o.projectGroups, o.projects[m.ProjectID].GroupID))
	}
	if o.projection == "all" || o.projection == "overview" {
		local := time.UnixMilli(at).In(o.q.Location)
		groups = append(groups, aggregateFor(o.providers, m.Provider), aggregateFor(o.hours, local.Format("Mon-15")), aggregateFor(o.timeline, statisticsHourKey(at, o.q.Location)))
	}
	for _, g := range groups {
		g.usage(row, day, m.Provider)
	}
}
func statisticsRange(q statistics_dto.StatisticsQuery) statistics_vo.StatisticsRange {
	return statistics_vo.StatisticsRange{StartAtMS: q.StartAtMS, EndAtMS: q.EndAtMS, TimeZone: q.TimeZone}
}
func (o *statisticsRead) scope() string {
	if o.q.ClientID != "" {
		return "collector:" + o.q.ClientID
	}
	return "global_deduplicated"
}
func (o *statisticsRead) coverage(now time.Time) statistics_vo.StatisticsCoverage {
	_, unpriced := o.total.finish(false)
	c := statistics_vo.StatisticsCoverage{State: "unknown", KnownProviders: len(o.providerSeen), UnpricedFacts: unpriced, UnknownTokenFacts: o.total.unknown, UntimedFacts: o.total.untimed, CollectedAtMS: o.collected, Stale: o.collected == nil || now.UnixMilli()-*o.collected > int64(15*time.Minute/time.Millisecond)}
	// ready 描述本机索引状态；不能证明全部分页已经送达中心。
	// 当前只确认收到的事实，未收到全量导出清单前不把范围覆盖声明为完整。
	c.RangeCovered = false
	c.Scope = "received_facts"
	latest := map[string]int64{}
	for _, st := range o.status {
		if st.CollectedAtMS != nil {
			latest[st.Provider] = max(latest[st.Provider], *st.CollectedAtMS)
		}
	}
	for _, m := range o.metadata {
		latest[m.Provider] = max(latest[m.Provider], m.CollectedAtMS)
	}
	for provider := range o.providerSeen {
		if latest[provider] == 0 || now.UnixMilli()-latest[provider] > int64(15*time.Minute/time.Millisecond) {
			c.Stale = true
		}
	}
	countCoverage := func(key string) {
		m := o.metadata[key]
		if !m.Complete {
			c.PartialSessions++
		}
		if m.Conflict {
			c.ConflictedSessions++
		}
	}
	for key := range o.total.sessions {
		countCoverage(key)
	}
	for key := range o.openCodeCoverage {
		countCoverage(key)
	}
	if c.KnownProviders > 0 {
		c.State = "known"
		if c.Stale || !c.RangeCovered || c.UnpricedFacts > 0 || c.UnknownTokenFacts > 0 || c.UntimedFacts > 0 || c.PartialSessions > 0 || c.ConflictedSessions > 0 {
			c.State = "partial"
		}
	}
	return c
}
func (o *statisticsRead) trend() []statistics_vo.StatisticsDay {
	out := make([]statistics_vo.StatisticsDay, 0)
	for day := statisticsDay(o.q.StartAtMS, o.q.Location); day.UnixMilli() < o.q.EndAtMS; day = day.AddDate(0, 0, 1) {
		key := day.Format(time.DateOnly)
		g := o.days[key]
		if g == nil {
			g = newStatisticsAggregate()
		}
		// 收到其他日期的事实或 Provider 状态不能证明本日已观测为零。
		totals, _ := g.finish(false)
		out = append(out, statistics_vo.StatisticsDay{Date: key, StartAtMS: day.UnixMilli(), Totals: totals})
	}
	return out
}
func (o *statisticsRead) totals() statistics_vo.StatisticsTotals {
	totals, _ := o.total.finish(len(o.providerSeen) > 0)
	if o.q.Provider == reportingv1.OpenCodeProvider ||
		(len(o.providerSeen) == 1 && o.providerSeen[reportingv1.OpenCodeProvider]) {
		totals.CostMicroUSD = nil
		totals.CostStatus = "unknown"
	}
	return totals
}

func (o *statisticsRead) summary(now time.Time) statistics_vo.StatisticsSummary {
	totals := o.totals()
	models := statisticsSlices(o.models, len(o.providerSeen) > 0)
	// Cursor 按整个请求范围一次舍入。模型构成单独舍入的差值明确列出，不能改动事实或报成另一模型。
	if totals.CostMicroUSD != nil {
		delta, _ := new(big.Int).SetString(*totals.CostMicroUSD, 10)
		for _, m := range models {
			if m.Totals.CostMicroUSD != nil {
				n, _ := new(big.Int).SetString(*m.Totals.CostMicroUSD, 10)
				delta.Sub(delta, n)
			}
		}
		if delta.Sign() != 0 {
			zero, _ := newStatisticsAggregate().finish(true)
			zero.CostMicroUSD = new(delta.String())
			models = append(models, statistics_vo.StatisticsSlice{Key: "rounding_adjustment", Name: "范围舍入差额", Totals: zero})
		}
	}
	trend := o.trend()
	hours := make([]statistics_vo.StatisticsHour, 0, 168)
	for weekday := range 7 {
		for hour := range 24 {
			key := time.Date(2023, 1, 1+weekday, hour, 0, 0, 0, time.UTC).Format("Mon-15")
			g := o.hours[key]
			observed := g != nil
			if g == nil {
				g = newStatisticsAggregate()
			}
			t, _ := g.finish(false)
			var count *string
			if observed {
				count = new(strconv.FormatInt(t.Sessions, 10))
			}
			hours = append(hours, statistics_vo.StatisticsHour{SessionCount: count, Weekday: weekday, Hour: hour, Tokens: t.TotalTokens, Sessions: t.Sessions})
		}
	}
	return statistics_vo.StatisticsSummary{Range: statisticsRange(o.q), Scope: o.scope(), CostBasis: "codex_day_model_version;cursor_range_sum;event_cost_sum", TrendCostRoundingDeltaMicroUSD: decimalDifference(totals.CostMicroUSD, trend), Totals: totals, Coverage: o.coverage(now), Providers: statisticsSlices(o.providers, len(o.providerSeen) > 0), Models: models, Devices: []statistics_vo.StatisticsSlice{{Key: "execution_unknown", Name: "执行设备未知", Totals: totals}}, Trend: trend, WeekdayHours: hours, ActivityGranularity: o.activityGranularity(), ActivityTimeline: o.activityTimeline(), TopSessions: o.topSessions(), Tools: []statistics_vo.StatisticsSlice{}, Skills: []statistics_vo.StatisticsSlice{}}
}
func (s *Statistics) Summary(ctx context.Context, p access_dto.Principal, q statistics_dto.StatisticsQuery) (result statistics_vo.StatisticsSummary, err error) {
	if err = access_srv.RequireAdmin(p); err != nil {
		return
	}
	if s.cache != nil {
		result, status, err := cachedProjection(ctx, s.cache, "summary", q, s.summary)
		result.Cache = status
		return result, err
	}
	return s.summary(ctx, q)
}

func (s *Statistics) summary(ctx context.Context, q statistics_dto.StatisticsQuery) (result statistics_vo.StatisticsSummary, err error) {
	now := s.now()
	err = s.repository.Snapshot(ctx, func(ctx context.Context) error {
		current, err := s.read(ctx, q)
		if err != nil {
			return err
		}
		result = current.summary(now)
		// 热力图固定到当前自然日之前的连续 365 个自然日，与 KPI 范围独立。
		h := q
		local := now.In(q.Location)
		end := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, q.Location).AddDate(0, 0, 1)
		h.EndAtMS = end.UnixMilli()
		h.StartAtMS = end.AddDate(0, 0, -365).UnixMilli()
		annual, err := s.readFacts(ctx, h, false, true)
		if err != nil {
			return err
		}
		result.Heatmap = annual.trend()
		result.HeatmapRange = statisticsRange(h)
		result.HeatmapCoverage = annual.coverage(now)
		annualTotals := annual.totals()
		result.HeatmapTotals = annualTotals
		result.HeatmapActivity = statisticsActivity(result.Heatmap, annualTotals.TotalTokens)
		return nil
	})
	return
}

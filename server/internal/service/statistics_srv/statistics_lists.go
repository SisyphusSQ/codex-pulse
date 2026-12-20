package statistics_srv

import (
	"cmp"
	"context"
	"math/big"
	"slices"
	"strings"

	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	access_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/access_dto"
	statistics_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/statistics_dto"
	statistics_vo "github.com/SisyphusSQ/codex-pulse/server/internal/models/vo/statistics_vo"
	access_srv "github.com/SisyphusSQ/codex-pulse/server/internal/service/access_srv"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func (o *statisticsRead) sessionView(m reporting_do.Session) statistics_vo.StatisticsSession {
	g := o.sessions[m.ID]
	if g == nil {
		g = newStatisticsAggregate()
	}
	totals, _ := g.finish(len(o.providerSeen) > 0)
	var raw *string
	if m.SessionKind != "unassigned_usage" {
		raw = new(m.SessionID)
	}
	project := o.projects[m.ProjectID]
	sources := o.sources[m.ID]
	if sources == nil {
		sources = []statistics_vo.StatisticsSource{}
	}
	return statistics_vo.StatisticsSession{ID: m.ID, Provider: m.Provider, SessionID: raw, Title: m.Title, SessionKind: m.SessionKind, ProjectID: m.ProjectID, ProjectGroupID: project.GroupID, ProjectName: project.Name, CreatedAtMS: m.CreatedAtMS, LastActiveAtMS: m.LastActiveAtMS, CollectedAtMS: m.CollectedAtMS, Complete: m.Complete, Conflict: m.Conflict, Sources: sources, Totals: totals}
}
func inStatisticsRange(at *int64, q statistics_dto.StatisticsQuery) bool {
	return at != nil && *at >= q.StartAtMS && *at < q.EndAtMS
}
func decimalCompare(a, b *string) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	left, _ := new(big.Int).SetString(*a, 10)
	right, _ := new(big.Int).SetString(*b, 10)
	return left.Cmp(right)
}
func timestampCompare(a, b *int64) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	return cmp.Compare(*a, *b)
}
func compareSession(a, b statistics_vo.StatisticsSession, q statistics_dto.StatisticsQuery) int {
	var result int
	switch q.Sort {
	case "title", "name":
		result = strings.Compare(a.Title, b.Title)
	case "tokens":
		result = decimalCompare(a.Totals.TotalTokens, b.Totals.TotalTokens)
	case "cost":
		result = decimalCompare(a.Totals.CostMicroUSD, b.Totals.CostMicroUSD)
	default:
		result = timestampCompare(a.LastActiveAtMS, b.LastActiveAtMS)
	}
	if q.Direction == "desc" {
		result = -result
	}
	if result == 0 {
		return strings.Compare(a.ID, b.ID)
	}
	return result
}
func statisticsPage[T any](items []T, q statistics_dto.StatisticsQuery) ([]T, statistics_vo.StatisticsPage) {
	page := statistics_vo.StatisticsPage{Page: q.Page, Limit: q.Limit, Total: int64(len(items))}
	start := min(len(items), (q.Page-1)*q.Limit)
	end := min(len(items), start+q.Limit)
	return items[start:end], page
}
func (o *statisticsRead) sessionList() statistics_vo.StatisticsSessions {
	items := make([]statistics_vo.StatisticsSession, 0)
	for _, m := range o.metadata {
		if o.sessions[m.ID] == nil && (!inStatisticsRange(m.CreatedAtMS, o.q) && !inStatisticsRange(m.LastActiveAtMS, o.q)) {
			continue
		}
		if o.q.Model != "" && o.sessions[m.ID] == nil {
			continue
		}
		items = append(items, o.sessionView(m))
	}
	slices.SortFunc(items, func(a, b statistics_vo.StatisticsSession) int { return compareSession(a, b, o.q) })
	items, page := statisticsPage(items, o.q)
	totals, _ := o.total.finish(len(o.providerSeen) > 0)
	return statistics_vo.StatisticsSessions{Range: statisticsRange(o.q), Scope: o.scope(), Page: page, Items: items, Totals: totals}
}
func (s *Statistics) Sessions(ctx context.Context, p access_dto.Principal, q statistics_dto.StatisticsQuery) (result statistics_vo.StatisticsSessions, err error) {
	if err = access_srv.RequireAdmin(p); err != nil {
		return
	}
	err = s.repository.Snapshot(ctx, func(ctx context.Context) error {
		read, err := s.readFor(ctx, q, "sessions")
		if err != nil {
			return err
		}
		result = read.sessionList()
		result.Coverage = read.coverage(s.now())
		if err := s.attachPageSources(ctx, q, result.Items, read); err != nil {
			return err
		}
		_, err = s.attachThroughput(ctx, q, result.Items, read.metadata, false)
		return err
	})
	return
}
func (s *Statistics) Session(ctx context.Context, p access_dto.Principal, q statistics_dto.StatisticsQuery, key string) (result statistics_vo.StatisticsSessionDetail, err error) {
	if err = access_srv.RequireAdmin(p); err != nil {
		return
	}
	if !statisticsKey(key) {
		return result, utils.ErrBadParamInput
	}
	// 来源是列表筛选项。精确定位时允许从主会话进入其他角色的子会话。
	q.CodexRole = ""
	q.SessionKey = key
	err = s.repository.Snapshot(ctx, func(ctx context.Context) error {
		read, err := s.readFor(ctx, q, "session")
		if err != nil {
			return err
		}
		m, ok := read.metadata[key]
		if !ok {
			return utils.ErrNotFound
		}
		result = statistics_vo.StatisticsSessionDetail{Session: read.sessionView(m), Range: statisticsRange(q), Trend: read.trend(), Tools: []statistics_vo.StatisticsSlice{}, Skills: []statistics_vo.StatisticsSlice{}, Coverage: read.coverage(s.now())}
		items := []statistics_vo.StatisticsSession{result.Session}
		result.ThroughputTurns, err = s.attachThroughput(ctx, q, items, read.metadata, true)
		if err != nil {
			return err
		}
		result.Session = items[0]
		if m.Provider == "codex" {
			result.TreeUsage, err = s.sessionTree(ctx, q, result.Session)
			return err
		}
		return nil
	})
	return
}
func (o *statisticsRead) projectViews() []statistics_vo.StatisticsProject {
	groups := map[string]statistics_vo.StatisticsProject{}
	// 每个会话只归入一次项目组，避免每个项目再遍历全部会话。
	activity := map[string]*int64{}
	conflicts := map[string]bool{}
	for _, m := range o.metadata {
		id := o.projects[m.ProjectID].GroupID
		if timestampCompare(m.LastActiveAtMS, activity[id]) > 0 {
			activity[id] = m.LastActiveAtMS
		}
		conflicts[id] = conflicts[id] || m.Conflict
	}
	for _, p := range o.projects {
		if !o.visibleProvider(p.Provider) {
			continue
		}
		if o.q.ProjectID != "" && p.GroupID != o.q.ProjectID {
			continue
		}
		if o.q.Provider != "" && p.Provider != o.q.Provider {
			continue
		}
		if o.q.ClientID != "" && p.ClientID != o.q.ClientID {
			continue
		}
		group := groups[p.GroupID]
		if group.ID == "" {
			group.ID = p.GroupID
			group.Name = p.Name
		}
		if p.ID == p.GroupID {
			group.Name = p.Name
		}
		group.Members = append(group.Members, p.ID)
		if !slices.ContainsFunc(group.Machines, func(m statistics_vo.StatisticsMachine) bool { return m.ClientID == p.ClientID }) {
			group.Machines = append(group.Machines, statistics_vo.StatisticsMachine{ClientID: p.ClientID, ClientName: o.clients[p.ClientID].Name})
		}
		groups[p.GroupID] = group
	}
	out := make([]statistics_vo.StatisticsProject, 0, len(groups))
	for id, project := range groups {
		g := o.projectGroups[id]
		if g == nil {
			g = newStatisticsAggregate()
		}
		project.Totals, _ = g.finish(len(o.providerSeen) > 0)
		project.LastActiveAtMS = activity[id]
		project.Conflict = conflicts[id]
		if o.q.Search != "" && len(g.sessions) == 0 && !strings.Contains(strings.ToLower(project.Name), strings.ToLower(o.q.Search)) {
			continue
		}
		slices.Sort(project.Members)
		slices.SortFunc(project.Machines, func(a, b statistics_vo.StatisticsMachine) int { return strings.Compare(a.ClientID, b.ClientID) })
		out = append(out, project)
	}
	slices.SortFunc(out, func(a, b statistics_vo.StatisticsProject) int {
		var result int
		switch o.q.Sort {
		case "title", "name":
			result = strings.Compare(a.Name, b.Name)
		case "tokens":
			result = decimalCompare(a.Totals.TotalTokens, b.Totals.TotalTokens)
		case "cost":
			result = decimalCompare(a.Totals.CostMicroUSD, b.Totals.CostMicroUSD)
		default:
			result = timestampCompare(a.LastActiveAtMS, b.LastActiveAtMS)
		}
		if o.q.Direction == "desc" {
			result = -result
		}
		if result == 0 {
			return strings.Compare(a.ID, b.ID)
		}
		return result
	})
	return out
}
func (s *Statistics) Projects(ctx context.Context, p access_dto.Principal, q statistics_dto.StatisticsQuery) (result statistics_vo.StatisticsProjects, err error) {
	if err = access_srv.RequireAdmin(p); err != nil {
		return
	}
	err = s.repository.Snapshot(ctx, func(ctx context.Context) error {
		read, err := s.readFor(ctx, q, "projects")
		if err != nil {
			return err
		}
		items, page := statisticsPage(read.projectViews(), q)
		totals, _ := read.total.finish(len(read.providerSeen) > 0)
		result = statistics_vo.StatisticsProjects{Range: statisticsRange(q), Scope: read.scope(), Page: page, Items: items, Totals: totals, Coverage: read.coverage(s.now())}
		return nil
	})
	return
}
func (s *Statistics) Project(ctx context.Context, p access_dto.Principal, q statistics_dto.StatisticsQuery, key string) (result statistics_vo.StatisticsProjectDetail, err error) {
	if err = access_srv.RequireAdmin(p); err != nil {
		return
	}
	if !statisticsKey(key) {
		return result, utils.ErrBadParamInput
	}
	if q.ProjectID != "" && q.ProjectID != key {
		return result, utils.ErrNotFound
	}
	q.ProjectID = key
	err = s.repository.Snapshot(ctx, func(ctx context.Context) error {
		read, err := s.readFor(ctx, q, "project")
		if err != nil {
			return err
		}
		items := read.projectViews()
		if len(items) != 1 {
			return utils.ErrNotFound
		}
		sessions := read.sessionList()
		sessions.Coverage = read.coverage(s.now())
		if err := s.attachPageSources(ctx, q, sessions.Items, read); err != nil {
			return err
		}
		if _, err := s.attachThroughput(ctx, q, sessions.Items, read.metadata, false); err != nil {
			return err
		}
		summary := read.summary(s.now())
		result = statistics_vo.StatisticsProjectDetail{Project: items[0], Sessions: sessions, Trend: summary.Trend, Models: summary.Models}
		return nil
	})
	return
}

// attachPageSources 只延迟列表展示元数据；统计候选、总量和机器范围仲裁仍完整计算。
func (s *Statistics) attachPageSources(ctx context.Context, q statistics_dto.StatisticsQuery, items []statistics_vo.StatisticsSession, read *statisticsRead) error {
	if len(items) == 0 {
		return nil
	}
	q.MatchedSessionKeys = make([]string, 0, len(items))
	positions := make(map[string]int, len(items))
	for i, item := range items {
		q.MatchedSessionKeys = append(q.MatchedSessionKeys, item.ID)
		positions[item.ID] = i
	}
	count := 0
	return s.repository.StreamSourceMetadata(ctx, q, func(row statistics_dto.SourceMetadata) error {
		count++
		if count > statistics_dto.MaximumStatisticsSources {
			return utils.ErrRequestBudget
		}
		i := positions[row.SessionKey]
		items[i].Sources = append(items[i].Sources, statistics_vo.StatisticsSource{ID: row.ID, ClientID: row.ClientID, ClientName: read.clients[row.ClientID].Name, CollectedAtMS: row.CollectedAtMS, Revision: row.Revision, SourceKind: row.SourceKind, Complete: row.Complete, Deleted: row.Deleted})
		return nil
	})
}
func (s *Statistics) Devices(ctx context.Context, p access_dto.Principal) (out []statistics_vo.StatisticsDevice, err error) {
	out = []statistics_vo.StatisticsDevice{}
	if err = access_srv.RequireAdmin(p); err != nil {
		return
	}
	now := s.now().UnixMilli()
	err = s.repository.Snapshot(ctx, func(ctx context.Context) error {
		clients, err := s.repository.Clients(ctx)
		if err != nil {
			return err
		}
		status, err := s.repository.Status(ctx, statistics_dto.StatisticsQuery{})
		if err != nil {
			return err
		}
		for _, c := range clients {
			if c.RevokedAtMS != nil {
				continue
			}
			view := statistics_vo.StatisticsDevice{ID: c.ID, Name: c.Name, RevokedAtMS: c.RevokedAtMS, LastReceivedAtMS: c.LastReceivedAtMS, Providers: []statistics_vo.StatisticsDeviceProvider{}}
			for _, st := range status {
				if st.ClientID != c.ID {
					continue
				}
				view.Providers = append(view.Providers, statistics_vo.StatisticsDeviceProvider{SyncState: st.SyncState, SyncCheckedAtMS: st.SyncCheckedAtMS, FullSyncState: st.FullSyncState, Provider: st.Provider, Version: st.Version, CollectedAtMS: st.CollectedAtMS, CoverageStartMS: st.CoverageStartMS, CoverageEndMS: st.CoverageEndMS, PendingBatches: st.PendingBatches, Status: st.Status, ReceivedAtMS: st.ReceivedAtMS, Stale: st.CollectedAtMS == nil || now-*st.CollectedAtMS > int64(15*60*1000)})
			}
			out = append(out, view)
		}
		return nil
	})
	return
}

func (s *Statistics) sessionTree(ctx context.Context, q statistics_dto.StatisticsQuery, root statistics_vo.StatisticsSession) (*statistics_vo.SessionTreeUsage, error) {
	edges, err := s.repository.SpawnBranches(ctx, root.ID, q.ClientID)
	if err != nil || len(edges) == 0 {
		return nil, err
	}
	q.SessionKey = ""
	q.Search = ""
	q.CodexRole = ""
	q.MatchedSessionKeys = make([]string, 0, len(edges))
	assigned := make(map[string]string, len(edges))
	for _, edge := range edges {
		if parent, ok := assigned[edge.ChildKey]; ok && parent != edge.BranchKey {
			return nil, utils.ErrConflict
		}
		assigned[edge.ChildKey] = edge.BranchKey
		q.MatchedSessionKeys = append(q.MatchedSessionKeys, edge.ChildKey)
	}
	read, err := s.readFor(ctx, q, "sessions")
	if err != nil {
		return nil, err
	}
	tree := &statistics_vo.SessionTreeUsage{OwnTokens: root.Totals.TotalTokens}
	total := new(big.Int)
	complete := true
	for start := 0; start < len(edges); {
		branch := edges[start].BranchKey
		child := statistics_vo.SessionBranchUsage{SessionKey: branch}
		sum := new(big.Int)
		known := true
		for start < len(edges) && edges[start].BranchKey == branch {
			id := edges[start].ChildKey
			start++
			meta, ok := read.metadata[id]
			if !ok || !meta.Complete || meta.Conflict {
				known = false
				continue
			}
			v := read.sessionView(meta).Totals.TotalTokens
			if id == branch {
				child.OwnTokens = v
			}
			if v == nil {
				known = false
				continue
			}
			n, ok := new(big.Int).SetString(*v, 10)
			if !ok {
				return nil, utils.ErrBadParamInput
			}
			sum.Add(sum, n)
		}
		if known {
			child.TreeTokens = new(sum.String())
			total.Add(total, sum)
		} else {
			complete = false
		}
		tree.Children = append(tree.Children, child)
	}
	if complete {
		tree.DescendantTokens = new(total.String())
		if root.Complete && !root.Conflict && tree.OwnTokens != nil {
			if own, ok := new(big.Int).SetString(*tree.OwnTokens, 10); ok {
				tree.TreeTokens = new(total.Add(total, own).String())
			}
		}
	}
	return tree, nil
}

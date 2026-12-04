package providerquery

import (
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
)

type ProjectGroup[S, E any] struct {
	Key, Name        string
	LastActivityAtMS int64
	Sessions         []S
	Events           []E
}

// GroupProjects preserves the first display name and the input order of each project's sessions.
func GroupProjects[S, E any](sessions []S, events map[string][]E, describe func(S) SessionFilterMeta) []ProjectGroup[S, E] {
	indices := make(map[string]int)
	groups := make([]ProjectGroup[S, E], 0)
	for _, session := range sessions {
		meta := describe(session)
		index, ok := indices[meta.ProjectKey]
		if !ok {
			index = len(groups)
			indices[meta.ProjectKey] = index
			groups = append(groups, ProjectGroup[S, E]{Key: meta.ProjectKey, Name: meta.ProjectDisplayName})
		}
		group := &groups[index]
		group.LastActivityAtMS = max(group.LastActivityAtMS, meta.LastActivityAtMS)
		group.Sessions = append(group.Sessions, session)
		group.Events = append(group.Events, events[meta.SessionID]...)
	}
	return groups
}

func usageSortKey[E any](field, id, name string, lastActivity int64, events []E, tokens, cost func([]E) int64) SortKey {
	key := SortKey{Tie: id}
	switch field {
	case "lastActivityAt":
		key.IntVal = lastActivity
	case "totalTokens":
		key.IntVal = tokens(events)
	case "estimatedCost":
		key.IntVal = cost(events)
	case "displayName":
		key.UseStr, key.StrVal = true, name
	default:
		key.UseStr, key.StrVal = true, id
	}
	return key
}

func SortSessions[S, E any](rows []S, primary basequery.SortTerm, events map[string][]E, describe func(S) SessionFilterMeta, tokens, cost func([]E) int64) {
	SortWithKeys(rows, primary.Direction, func(session S) SortKey {
		meta := describe(session)
		return usageSortKey(primary.Field, meta.SessionID, meta.SessionID, meta.LastActivityAtMS, events[meta.SessionID], tokens, cost)
	})
}

func SortProjects[S, E any](rows []ProjectGroup[S, E], primary basequery.SortTerm, tokens, cost func([]E) int64) {
	SortWithKeys(rows, primary.Direction, func(group ProjectGroup[S, E]) SortKey {
		return usageSortKey(primary.Field, group.Key, group.Name, group.LastActivityAtMS, group.Events, tokens, cost)
	})
}

// UsagePage holds the matched and visible totals for the same cursor and snapshot.
type UsagePage[Row, Item any] struct {
	Rows                      []Row
	Items                     []Item
	Info                      *basequery.PageInfo
	MatchedCount              basequery.NumericValue
	MatchedTotals, PageTotals usagecost.UsageTotals
}

// CollectUsagePage prices each event once for its item, page and matched totals.
func CollectUsagePage[Row, Event, Item any](
	rows []Row, request basequery.ValidatedRequest, generation int64,
	eventsFor func(Row) []Event, factFor func(Event) UsageFact,
	itemFor func(Row, int, usagecost.UsageTotals) Item,
) (UsagePage[Row, Item], error) {
	fingerprint := QueryFingerprint(request)
	offset, limit, err := Page(request.Page, generation, fingerprint)
	if err != nil {
		return UsagePage[Row, Item]{}, err
	}
	offset = min(offset, len(rows))
	visible := SlicePage(rows, offset, limit)
	page := UsagePage[Row, Item]{
		Rows: visible, Items: make([]Item, 0, len(visible)),
		Info:         PageInfo(offset, limit, len(rows), generation, fingerprint),
		MatchedCount: Known(int64(len(rows)), basequery.NumericCount),
	}
	var pageAcc TotalsAccumulator
	for _, row := range visible {
		events := eventsFor(row)
		var itemAcc TotalsAccumulator
		for _, event := range events {
			fact := factFor(event)
			itemAcc.Add(fact)
			pageAcc.Add(fact)
		}
		totals, _ := itemAcc.Build()
		page.Items = append(page.Items, itemFor(row, len(events), totals))
	}
	page.PageTotals, _ = pageAcc.Build()
	matchedAcc := pageAcc
	addRows := func(others []Row) {
		for _, row := range others {
			for _, event := range eventsFor(row) {
				matchedAcc.Add(factFor(event))
			}
		}
	}
	addRows(rows[:offset])
	addRows(rows[offset+len(visible):])
	page.MatchedTotals, _ = matchedAcc.Build()
	return page, nil
}

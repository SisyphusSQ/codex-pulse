package lightindex

import (
	"context"
	"errors"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

// PagePreview reports the event-time facts for one fixed main-session source.
// LegacyLeaf is the amount that indexing only the current file would publish.
type PagePreview struct {
	TokensByPage     []int64 `json:"tokens_by_page"`
	Known            int64   `json:"known_tokens"`
	LegacyLeaf       int64   `json:"legacy_leaf_tokens"`
	FirstCorrections []int64 `json:"corrected_boundary_tokens"`
}

func PreviewRolloutPages(ctx context.Context, homePath, rollout, sessionID string, from, until time.Time) (summary PagePreview, err error) {
	if !from.Before(until) || sessionID == "" {
		return summary, errPageHistory
	}
	home, err := logsource.NewHomeProbe().ProbeIdentity(ctx, homePath)
	if err != nil {
		return summary, err
	}
	identity := storelight.LightHomeIdentity{Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode}
	ins, err := logsource.NewConfirmedDiscoverer(home.Path, home.DeviceID, home.Inode)
	if err != nil {
		return summary, err
	}
	root, err := logsource.NewConfirmedSnapshotReader(home.Path, home.DeviceID, home.Inode, DefaultTokenScanChunkBytes)
	if err != nil {
		return summary, err
	}
	physical, err := ins.Inspect(ctx, rollout, nil)
	if err != nil {
		return summary, err
	}
	leaf, s, err := openPage(ctx, root, physical)
	if err != nil {
		return summary, err
	}
	if leaf != root {
		defer leaf.Close()
	}
	meta, err := pageHeader(ctx, leaf, s)
	if err != nil {
		return summary, err
	}
	if !meta.belongsTo(sessionID) || meta.Base == nil {
		return summary, errPageHistory
	}
	if meta.isSpawned() {
		return summary, errors.New("main-session preview requires a non-spawned source")
	}
	history, err := resolvePages(ctx, identity, sessionID, s, *meta.Base, root, ins, nil)
	if err != nil {
		return summary, err
	}
	pages, err := newPageReader(ctx, root, leaf, ins, history, s)
	if err != nil {
		return summary, err
	}
	defer pages.close()
	scanner := NewTokenScanner(TokenScannerOptions{})
	scanner.pageFirst = pages.firstCounters
	var state ScanState
	for i, seg := range pages.segments {
		var subtotal int64
		end := state.DurableOffset + seg.end
		for state.DurableOffset < end {
			batch := scanner.newSession(state)
			read, err := pages.ReadGrowingLimited(ctx, pages.snapshot, state.DurableOffset, DefaultTokenScanMaxLine+logsource.PrefixLimitBytes, func(data []byte, _ bool) error { return batch.feed(ctx, data) })
			result := batch.finish()
			if err != nil {
				return summary, err
			}
			if result.pageGap || result.DurableOffset == state.DurableOffset || !result.Complete && read.EOF {
				return summary, errPageHistory
			}
			state = result.State
			for _, d := range result.TokenDeltas {
				if d.ObservedAtMS < from.UnixMilli() || d.ObservedAtMS >= until.UnixMilli() {
					continue
				}
				total := d.Tokens.Input + d.Tokens.Output + d.Tokens.Reasoning
				subtotal += total
				old := total
				if d.Prior != nil && d.Prior.Basis == reportingv1.RolloutPageBasis {
					summary.FirstCorrections = append(summary.FirstCorrections, total)
					old = d.Prior.Total()
				}
				if i == len(pages.segments)-1 {
					summary.LegacyLeaf += old
				}
			}
		}
		summary.Known += subtotal
		summary.TokensByPage = append(summary.TokensByPage, subtotal)
	}
	return summary, nil
}

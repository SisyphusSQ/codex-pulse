package lightindex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

// A page boundary belongs to a physical JSONL prefix. File size and mtime alone
// cannot identify it: the predecessor may legitimately have more records.
type historyBase struct {
	Thread  string `json:"thread_id"`
	Ordinal int64  `json:"end_ordinal_exclusive"`
	Bytes   int64  `json:"end_byte_offset"`
}
type pageMeta struct {
	Source      json.RawMessage `json:"source"`
	ForkOrdinal int64           `json:"forked_from_ordinal_exclusive"`
	Fork        string          `json:"forked_from_id"`
	ID          string          `json:"id"`
	Session     string          `json:"session_id"`
	Base        *historyBase    `json:"history_base"`
}

func (m pageMeta) belongsTo(id string) bool {
	if m.Session != "" {
		return m.Session == id
	}
	return m.ID == id
}
func (m pageMeta) isSpawned() bool {
	return bytes.Contains(m.Source, []byte(`"subagent"`))
}

func (m pageMeta) standaloneAgent() bool {
	var source struct {
		Subagent json.RawMessage `json:"subagent"`
	}
	if json.Unmarshal(m.Source, &source) != nil {
		return false
	}
	if string(source.Subagent) == `"review"` {
		return true
	}
	var fields map[string]string
	return json.Unmarshal(source.Subagent, &fields) == nil && len(fields) == 1 && fields["other"] == "guardian"
}

type pageSegment struct {
	physical, logical logsource.Snapshot
	end               int64
	counters          pageCounters
}
type pageHistory struct {
	head         string
	base         historyBase
	fork         *historyBase
	forkSources  []logsource.Snapshot
	forkID       string
	forkOrdinal  int64
	balance      counterKey
	parents      []pageSegment // oldest first, no source content
	headSnapshot logsource.Snapshot
	streamDigest string
	counters     pageCounters
}
type tokenRangeReader interface {
	Decoded() bool
	ReadGrowingLimited(context.Context, logsource.Snapshot, int64, int64, func([]byte, bool) error) (logsource.SnapshotReadResult, error)
}

var errPageHistory = errors.New("unverified rollout history boundary")
var errRangeEnd = errors.New("rollout range complete")

func isPageScan(id string) bool { return strings.HasPrefix(id, storelight.PageSourcePrefix) }

// Read only complete lines needed by the probe. Controlled stop preserves the
// source reader's post-read identity check and never persists source content.
func visitPageLines(ctx context.Context, r *logsource.SnapshotReader, s logsource.Snapshot, visit func([]byte, int64) (bool, error)) error {
	var tail []byte
	var offset int64
	_, err := r.Read(ctx, s, 0, func(chunk []byte, _ bool) error {
		for len(chunk) > 0 {
			part, rest, complete := bytes.Cut(chunk, []byte{'\n'})
			if len(tail)+len(part) > DefaultTokenScanMaxLine {
				return errTokenScanLineTooLong
			}
			tail = append(tail, part...)
			if !complete {
				return nil
			}
			offset += int64(len(tail)) + 1
			stop, err := visit(tail, offset)
			if err != nil {
				return err
			}
			if stop {
				return logsource.StopSnapshotRead(errRangeEnd)
			}
			tail = tail[:0]
			chunk = rest
		}
		return nil
	})
	if errors.Is(err, errRangeEnd) {
		return nil
	}
	return err
}
func pageHeader(ctx context.Context, r *logsource.SnapshotReader, s logsource.Snapshot) (meta pageMeta, err error) {
	err = visitPageLines(ctx, r, s, func(line []byte, _ int64) (bool, error) {
		var row struct {
			Type    string
			Payload json.RawMessage
		}
		if !bytes.Contains(line, sessionMetaNeedle) {
			return true, nil
		}
		if json.Unmarshal(line, &row) != nil {
			return true, errPageHistory
		}
		if row.Type == "session_meta" && json.Unmarshal(row.Payload, &meta) != nil {
			return true, errPageHistory
		}
		return true, nil
	})
	return
}

// At most four observations per page can introduce a previously unseen raw
// component. Retain what a standalone scan charged at each of those offsets.
// Older log formats need not introduce all four components on the same line.
type pageCounters map[int64]reportingv1.CodexOwnership

func initialPageCounters(ctx context.Context, r *logsource.SnapshotReader, s logsource.Snapshot) (pageCounters, error) {
	counters := pageCounters{}
	scanner := NewTokenScanner(TokenScannerOptions{})
	var state ScanState
	var seen TokenCounterSnapshot
	err := visitPageLines(ctx, r, s, func(line []byte, end int64) (bool, error) {
		if !bytes.Contains(line, tokenCountNeedle) {
			return false, nil
		}
		result := ScanResult{State: state}
		scanner.processLine(line, end-int64(len(line))-1, end, map[string]int{}, &result)
		prior := seen
		state = result.State
		seen = overlayCounters(seen, state.LastRaw)
		raw := seen
		if raw.Input.Present != prior.Input.Present || raw.CachedInput.Present != prior.CachedInput.Present || raw.Output.Present != prior.Output.Present || raw.Reasoning.Present != prior.Reasoning.Present {
			old := reportingv1.CodexOwnership{Basis: reportingv1.RolloutPageBasis}
			if len(result.TokenDeltas) > 0 {
				d := result.TokenDeltas[0]
				old.Input, old.Cached, old.Output, old.Reasoning = d.Tokens.Input, d.Tokens.CachedInput, d.Tokens.Output, d.Tokens.Reasoning
				old.Inclusive = d.InclusiveReasoning
			}
			counters[end] = old
		}
		return raw.Input.Present && raw.CachedInput.Present && raw.Output.Present && raw.Reasoning.Present, nil
	})
	return counters, err
}
func matchesBoundary(ctx context.Context, r *logsource.SnapshotReader, s logsource.Snapshot, b historyBase) (bool, error) {
	if b.Bytes <= 0 || b.Ordinal <= 0 || b.Bytes > s.Fingerprint.SizeBytes {
		return false, nil
	}
	var read, lines int64
	var complete bool
	_, err := r.Read(ctx, s, 0, func(chunk []byte, _ bool) error {
		part := chunk[:min(int64(len(chunk)), b.Bytes-read)]
		lines += int64(bytes.Count(part, []byte{'\n'}))
		read += int64(len(part))
		if read == b.Bytes {
			complete = len(part) > 0 && part[len(part)-1] == '\n'
			return logsource.StopSnapshotRead(errRangeEnd)
		}
		return nil
	})
	if err != nil && !errors.Is(err, errRangeEnd) {
		return false, err
	}
	return complete && lines == b.Ordinal, nil
}
func openPage(ctx context.Context, r *logsource.SnapshotReader, s logsource.Snapshot) (*logsource.SnapshotReader, logsource.Snapshot, error) {
	if strings.HasSuffix(s.Path, ".zst") {
		return r.OpenZstdSnapshot(ctx, s)
	}
	return r, s, nil
}

// A canonical file name can rule out another session before opening its
// source. For renamed files only the header can establish ownership.
const rolloutUUID = `[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}`

var canonicalRolloutName = regexp.MustCompile(`(?i)^rollout-[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}-[0-9]{2}-[0-9]{2}-(` + rolloutUUID + `)(?:_(` + rolloutUUID + `))?\.jsonl(?:\.zst)?$`)

// New continuation pages keep the root session ID in both header fields.
// Their physical thread ID is the second UUID in the canonical file name.
// Offsets are page-local, but ordinal numbers include all preceding prefixes.
func parentBoundary(path, id string, meta pageMeta, b historyBase) (historyBase, bool) {
	if !meta.belongsTo(id) {
		return historyBase{}, false
	}
	if meta.Base != nil && meta.ID == id {
		name := canonicalRolloutName.FindStringSubmatch(filepath.Base(path))
		if name != nil && name[2] != "" {
			if meta.Session != id || name[1] != id || name[2] != b.Thread || meta.Base.Ordinal <= 0 || b.Ordinal <= meta.Base.Ordinal {
				return historyBase{}, false
			}
			b.Ordinal -= meta.Base.Ordinal
			return b, true
		}
	}
	// The first physical page of a fork has no suffix but its ordinals
	// already include the inherited prefix.
	if meta.Fork != "" && meta.Base != nil && meta.ForkOrdinal == meta.Base.Ordinal {
		if b.Ordinal <= meta.ForkOrdinal {
			return historyBase{}, false
		}
		b.Ordinal -= meta.ForkOrdinal
	}
	return b, meta.ID == b.Thread
}

// Lazily enumerate once per scan pass. A missing predecessor can reappear
// on the next pass, so never persist negative results across refreshes.
type rolloutIndex struct {
	byRoot  map[string][]string
	renamed []string
}

func (index *rolloutIndex) candidates(ctx context.Context, home, id, thread string) ([]string, error) {
	if index.byRoot == nil {
		var next rolloutIndex
		next.byRoot = map[string][]string{}

		for _, dir := range []string{"sessions", "archived_sessions"} {
			root := filepath.Join(home, dir)
			err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					if path == root && errors.Is(err, fs.ErrNotExist) {
						return nil
					}
					return err
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				if entry.IsDir() || !(strings.HasSuffix(path, ".jsonl") || strings.HasSuffix(path, ".jsonl.zst")) {
					return nil
				}
				if name := canonicalRolloutName.FindStringSubmatch(entry.Name()); name != nil {
					next.byRoot[name[1]] = append(next.byRoot[name[1]], path)
				} else {
					next.renamed = append(next.renamed, path)
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
		*index = next
	}
	// Legacy page names can carry only the physical thread UUID.
	if thread != id {
		return slices.Concat(index.byRoot[id], index.byRoot[thread], index.renamed), nil
	}
	return slices.Concat(index.byRoot[id], index.renamed), nil
}
func inspectParent(ctx context.Context, r *logsource.SnapshotReader, ins rolloutInspector, path, id string, b historyBase) (seg pageSegment, meta pageMeta, match bool, err error) {
	physical, err := ins.Inspect(ctx, path, nil)
	if err != nil {
		return
	}
	view, s, err := openPage(ctx, r, physical)
	if err != nil {
		return
	}
	if view != r {
		defer view.Close()
	}
	if s.Fingerprint.SizeBytes < b.Bytes {
		return
	}
	meta, err = pageHeader(ctx, view, s)
	if err != nil {
		return
	}
	boundary, ok := parentBoundary(path, id, meta, b)
	if !ok {
		return
	}
	match, err = matchesBoundary(ctx, view, s, boundary)
	if err != nil || !match {
		return
	}
	seg = pageSegment{physical: physical, logical: s, end: b.Bytes}
	if meta.Base != nil {
		seg.counters, err = initialPageCounters(ctx, view, s)
	}
	return
}
func (h *pageHistory) unchanged(ctx context.Context, ins rolloutInspector) (bool, error) {
	for i, src := range h.forkSources {
		same, err := ins.Unchanged(ctx, src.Path, src)
		if err == nil && !same && !strings.HasSuffix(src.Path, ".zst") {
			// Use the same append proof as an incremental rollout scan. Nothing
			// after the validated fork boundary is ever read as a child event.
			var current logsource.Snapshot
			current, err = ins.Inspect(ctx, src.Path, &src)
			if err == nil && forkAppended(src, current) {
				h.forkSources[i] = current
				continue
			}
		}
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil || !same {
			return false, err
		}
	}
	for _, p := range h.parents {
		same, err := ins.Unchanged(ctx, p.physical.Path, p.physical)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil || !same {
			return false, err
		}
	}
	return true, nil
}
func resolvePages(ctx context.Context, home storelight.LightHomeIdentity, id string, head logsource.Snapshot, leaf pageMeta, r *logsource.SnapshotReader, ins rolloutInspector, cached *pageHistory, index *rolloutIndex) (*pageHistory, error) {
	b := *leaf.Base
	if cached != nil && cached.forkID == leaf.Fork && cached.forkOrdinal == leaf.ForkOrdinal && cached.head == head.Path && cached.base == b {
		same, err := cached.unchanged(ctx, ins)
		if err != nil {
			return nil, err
		}
		if same {
			return cached, nil
		}
	}
	if b.Thread == "" || b.Bytes <= 0 || b.Ordinal <= 0 {
		return nil, errPageHistory
	}
	h := &pageHistory{head: head.Path, base: b, forkID: leaf.Fork, forkOrdinal: leaf.ForkOrdinal}
	if leaf.Fork != "" && (leaf.Fork == id || leaf.ForkOrdinal < 0 || leaf.ID != id || leaf.ForkOrdinal == 0 && leaf.Fork != b.Thread) {
		return nil, errPageHistory
	}
	used := map[string]bool{head.Path: true}
	for {
		if b.Thread == "" || b.Bytes <= 0 || b.Ordinal <= 0 {
			return nil, errPageHistory
		}
		if leaf.Fork != "" && (b.Ordinal <= leaf.ForkOrdinal || leaf.ForkOrdinal == 0) {
			if leaf.ForkOrdinal != 0 && b.Ordinal != leaf.ForkOrdinal {
				return nil, errPageHistory
			}
			if err := h.resolveFork(ctx, home, id, b, r, ins, index); err != nil {
				return nil, err
			}
			break
		}
		paths, err := index.candidates(ctx, home.Path, id, b.Thread)
		if err != nil {
			return nil, err
		}
		var selected pageSegment
		var next *historyBase
		for _, path := range paths {
			if used[path] {
				continue
			}
			p, meta, ok, err := inspectParent(ctx, r, ins, path, id, b)
			if err != nil {
				name := filepath.Base(path)
				if ctx.Err() == nil && !meta.belongsTo(id) && !strings.Contains(name, id) && !strings.Contains(name, b.Thread) && !canonicalRolloutName.MatchString(name) {
					continue
				}
				return nil, err
			}
			if !ok {
				continue
			}
			if meta.Fork != leaf.Fork || meta.ForkOrdinal != leaf.ForkOrdinal || selected.end != 0 {
				return nil, errPageHistory
			}
			selected = p
			next = meta.Base
		}
		if selected.end == 0 {
			return nil, errPageHistory
		}
		used[selected.physical.Path] = true
		h.parents = append(h.parents, selected)
		if next == nil {
			if leaf.Fork != "" {
				return nil, errPageHistory
			}
			break
		}
		b = *next
	}
	slices.Reverse(h.parents)
	return h, nil
}

type pageReader struct {
	root, head     *logsource.SnapshotReader
	inspector      rolloutInspector
	history        *pageHistory
	segments       []pageSegment
	firstCounters  pageCounters
	forkFirst      int64
	snapshot       logsource.Snapshot
	compressedView *logsource.SnapshotReader
	compressedPath string
	manifest       string
}

func newPageReader(ctx context.Context, r, leaf *logsource.SnapshotReader, ins rolloutInspector, h *pageHistory, s logsource.Snapshot) (*pageReader, error) {
	if (len(h.parents) > 0 || h.fork != nil) && h.headSnapshot.Fingerprint.Digest != s.Fingerprint.Digest {
		counters, err := initialPageCounters(ctx, leaf, s)
		if err != nil {
			return nil, err
		}
		h.headSnapshot = s
		h.counters = counters
	}
	pages := append(slices.Clone(h.parents), pageSegment{logical: s, end: s.Fingerprint.SizeBytes, counters: h.counters})
	p := &pageReader{root: r, head: leaf, inspector: ins, history: h, segments: pages, firstCounters: pageCounters{}, snapshot: s}
	hash := sha256.New()
	var start int64
	for i, seg := range pages {
		if seg.end > math.MaxInt64-start {
			return nil, errPageHistory
		}
		for offset, old := range seg.counters {
			if offset <= seg.end {
				p.firstCounters[start+offset] = old
				if h.fork != nil && (p.forkFirst == 0 || start+offset < p.forkFirst) {
					p.forkFirst = start + offset
				}
			}
		}
		start += seg.end
		if i < len(h.parents) {
			fmt.Fprintf(hash, "%s:%d\n", seg.physical.Fingerprint.Digest, seg.end)
		}
	}
	p.snapshot.SourceFileID = storelight.PageSourcePrefix + s.SourceFileID
	if h.fork != nil {
		p.snapshot.SourceFileID = storelight.ForkSourcePrefix + s.SourceFileID
		// Parent appends and recompression cannot change the validated cut.
		fmt.Fprintf(hash, "fork:%s:%v:%v\n", h.forkID, *h.fork, h.balance)
	} else if len(h.parents) == 0 {
		p.snapshot.SourceFileID = storelight.PageGapSourcePrefix + s.SourceFileID
		fmt.Fprint(hash, "unverified")
	}
	p.manifest = hex.EncodeToString(hash.Sum(nil))
	fp := &p.snapshot.Fingerprint
	fp.SizeBytes = start
	fp.PrefixSHA256 = p.bind(s.Fingerprint.PrefixSHA256)
	fp.Digest = p.bind(s.Fingerprint.Digest)
	h.streamDigest = fp.Digest
	if c := s.Comparison; c != nil {
		p.snapshot.Comparison = &logsource.PrefixComparison{PrefixBytes: c.PrefixBytes, PrefixSHA256: p.bind(c.PrefixSHA256)}
	}
	return p, nil
}
func (p *pageReader) bind(digest string) string {
	sum := sha256.Sum256([]byte(p.manifest + digest))
	return hex.EncodeToString(sum[:])
}

// On restart a short head may have grown beyond the saved prefix. Rebuild
// the same comparison proof from at most 4 KiB of logical head bytes.
func (p *pageReader) compareShortPrefix(ctx context.Context, prior *storelight.LightTokenScan) error {
	if prior == nil || prior.Identity.SourceFileID != p.snapshot.SourceFileID || prior.Identity.Path != p.snapshot.Path {
		return nil
	}
	n := prior.Identity.PrefixBytes
	if n >= p.snapshot.Fingerprint.PrefixBytes || p.snapshot.Comparison != nil && p.snapshot.Comparison.PrefixBytes == n {
		return nil
	}
	hash := sha256.New()
	remaining := n
	_, err := p.head.ReadGrowingLimited(ctx, p.segments[len(p.segments)-1].logical, 0, logsource.PrefixLimitBytes+1, func(chunk []byte, _ bool) error {
		take := min(remaining, int64(len(chunk)))
		hash.Write(chunk[:take])
		remaining -= take
		if remaining == 0 {
			return logsource.StopSnapshotRead(errRangeEnd)
		}
		return nil
	})
	if err != nil && !errors.Is(err, errRangeEnd) {
		return err
	}
	if remaining != 0 {
		return errPageHistory
	}
	p.snapshot.Comparison = &logsource.PrefixComparison{PrefixBytes: n, PrefixSHA256: p.bind(hex.EncodeToString(hash.Sum(nil)))}
	return nil
}
func (p *pageReader) Decoded() bool { return p.head.Decoded() }
func (p *pageReader) close() {
	if p.compressedView != nil {
		p.compressedView.Close()
	}
}
func (p *pageReader) parentReader(ctx context.Context, seg pageSegment) (*logsource.SnapshotReader, error) {
	if !strings.HasSuffix(seg.physical.Path, ".zst") {
		return p.root, nil
	}
	if p.compressedPath != seg.physical.Path {
		p.close()
		view, _, err := openPage(ctx, p.root, seg.physical)
		if err != nil {
			return nil, err
		}
		p.compressedView = view
		p.compressedPath = seg.physical.Path
	}
	return p.compressedView, nil
}
func pageCoverageMissing(reader tokenRangeReader) bool {
	pages, ok := reader.(*pageReader)
	return ok && pages.history.fork == nil && len(pages.history.parents) == 0
}

// Each batch stays within one physical segment, with a logical offset across
// the whole session. Predecessors always end at an independently verified LF.
func (p *pageReader) ReadGrowingLimited(ctx context.Context, _ logsource.Snapshot, start, budget int64, consume func([]byte, bool) error) (out logsource.SnapshotReadResult, err error) {
	var base int64
	for i, seg := range p.segments {
		leaf := i == len(p.segments)-1
		if start >= base+seg.end && !leaf {
			base += seg.end
			continue
		}
		view := p.head
		if !leaf {
			view, err = p.parentReader(ctx, seg)
			if err != nil {
				return
			}
		}
		local := start - base
		remain := seg.end - local
		if remain < 0 {
			return out, logsource.ErrInvalidSnapshot
		}
		out.Offset = start
		got, err := view.ReadGrowingLimited(ctx, seg.logical, local, max(budget, seg.logical.Fingerprint.PrefixBytes+1), func(chunk []byte, _ bool) error {
			n := min(remain, int64(len(chunk)))
			remain -= n
			out.Offset += n
			out.ContentBytes += n
			if err := consume(chunk[:n], leaf && remain == 0); err != nil {
				return err
			}
			if !leaf && remain == 0 {
				return logsource.StopSnapshotRead(errRangeEnd)
			}
			return nil
		})
		out.BytesRead = got.BytesRead
		out.EOF = leaf && remain == 0
		if err != nil && !errors.Is(err, errRangeEnd) {
			return out, err
		}
		if out.EOF {
			ok, err := p.history.unchanged(ctx, p.inspector)
			if err != nil {
				return out, err
			}
			if !ok {
				return out, logsource.ErrChangedDuringScan
			}
		}
		return out, nil
	}
	return out, logsource.ErrInvalidSnapshot
}

func (runtime *Runtime) unchangedRollout(ctx context.Context, ins rolloutInspector, active storelight.LightTokenScan) (bool, error) {
	id := active.Identity
	if h := runtime.pageHistory[active.SessionID]; h != nil && h.streamDigest == id.FingerprintSHA256 && h.head == id.Path {
		same, err := ins.Unchanged(ctx, id.Path, h.headSnapshot)
		if err != nil || !same {
			return false, err
		}
		return h.unchanged(ctx, ins)
	}
	if runtime.singleFiles[active.SessionID] == id.FingerprintSHA256 {
		return ins.Unchanged(ctx, id.Path, snapshotFromStoredScan(active))
	}
	return false, nil
}

func (runtime *Runtime) scanRolloutView(ctx context.Context, home storelight.LightHomeIdentity, session storelight.LightSessionMetadata, ins rolloutInspector, root, view *logsource.SnapshotReader, head logsource.Snapshot, cached *storelight.LightSessionScanSnapshot, budget *scanSliceBudget) (bool, error) {
	meta, err := pageHeader(ctx, view, head)
	if err != nil {
		return false, err
	}
	// Standalone Guardian and Review rollouts can carry the task's session_id.
	// They are independently billable only when their own ID and fresh counter agree.
	if session.Origin == "subagent" {
		if meta.ID != session.SessionID || meta.Base != nil || meta.Fork != "" || !meta.standaloneAgent() {
			return false, errPageHistory
		}
		total, last, _, err := firstRequest(ctx, view, head)
		if err != nil {
			return false, err
		}
		if total != last {
			return false, errPageHistory
		}
	} else if session.Origin != "" && (meta.ID != session.SessionID || !meta.belongsTo(session.SessionID) || meta.isSpawned()) {
		return false, errPageHistory
	}
	if meta.Base == nil || meta.Base.Thread != session.SessionID && session.ParentSessionID != nil && *session.ParentSessionID == meta.Base.Thread {
		if runtime.singleFiles == nil {
			runtime.singleFiles = map[string]string{}
		}
		runtime.singleFiles[session.SessionID] = head.Fingerprint.Digest
		delete(runtime.pageHistory, session.SessionID)
		return runtime.scanSessionData(ctx, home, session, head, view, cached, budget)
	}
	if !meta.belongsTo(session.SessionID) {
		return false, errPageHistory
	}
	h, err := runtime.rolloutHistory(ctx, home, session.SessionID, head, meta, root, ins)
	if errors.Is(err, errPageHistory) {
		delete(runtime.pageHistory, session.SessionID)
		// A head-only scan can preserve independently observed suffix deltas.
		// Never replace a verified prefix with a suffix of unknown overlap.
		active := cached.Active
		if active != nil {
			sameGap := active.Identity.Path == head.Path && active.Identity.SourceFileID == storelight.PageGapSourcePrefix+head.SourceFileID
			oldSingleFile := false
			if active.Identity.SourceFileID == head.SourceFileID {
				decision := DecideRefresh(checkpointFromStoredScan(*active), homeIdentity(home), fileIdentity(identityFromSnapshot(home, head)), active.ParserVersion)
				oldSingleFile = decision.Kind == RefreshReuse || decision.Kind == RefreshAppend
			}
			if !sameGap && (!oldSingleFile || meta.Fork != "") {
				return false, err
			}
		}
		h = &pageHistory{head: head.Path, base: *meta.Base}
	} else if err != nil {
		return false, err
	} else {
		if runtime.pageHistory == nil {
			runtime.pageHistory = map[string]*pageHistory{}
		}
		runtime.pageHistory[session.SessionID] = h
	}
	pages, err := newPageReader(ctx, root, view, ins, h, head)
	if err != nil {
		return false, err
	}
	defer pages.close()
	prior := cached.Pending
	if prior == nil {
		prior = cached.Active
	}
	if err := pages.compareShortPrefix(ctx, prior); err != nil {
		return false, err
	}
	return runtime.scanSessionData(ctx, home, session, pages.snapshot, pages, cached, budget)
}

func pageCountersContinuous(prev, cur TokenCounterSnapshot, total, last *rawUsage) bool {
	fresh := false
	if a, ok := total.key(); ok {
		b, valid := last.key()
		fresh = valid && a == b
	}
	missing := func(p, c OptionalCounter) bool { return c.Present && c.Value != 0 && !p.Present }
	return fresh || !knownCountersDecrease(prev, cur) && !missing(prev.Input, cur.Input) && !missing(prev.CachedInput, cur.CachedInput) && !missing(prev.Output, cur.Output) && !missing(prev.Reasoning, cur.Reasoning)
}

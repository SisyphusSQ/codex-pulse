package lightindex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
	"github.com/SisyphusSQ/codex-pulse/internal/jsonshape"
	"github.com/SisyphusSQ/codex-pulse/internal/throughput"
)

const (
	DefaultTokenScanChunkBytes = 64 << 10
	DefaultTokenScanMaxLine    = 64 << 20
	maximumSafeInvocationInt   = int64(9_007_199_254_740_991)
)

var (
	sessionMetaNeedle     = []byte(`"session_meta"`)
	taskStartedNeedle     = []byte(`"task_started"`)
	turnStartedNeedle     = []byte(`"turn_started"`)
	taskCompleteNeedle    = []byte(`"task_complete"`)
	turnCompleteNeedle    = []byte(`"turn_complete"`)
	turnAbortedNeedle     = []byte(`"turn_aborted"`)
	tokenCountNeedle      = []byte(`"token_count"`)
	turnContextNeedle     = []byte(`"turn_context"`)
	functionCallNeedle    = []byte(`"function_call"`)
	customToolCallNeedle  = []byte(`"custom_tool_call"`)
	mcpToolCallEndNeedle  = []byte(`"mcp_tool_call_end"`)
	webSearchEndNeedle    = []byte(`"web_search_end"`)
	imageGenerationNeedle = []byte(`"image_generation_end"`)
	explicitSkillNeedle   = []byte(`<skill>`)
	skillFileNeedle       = []byte(`SKILL.md`)
	candidateNeedles      = [][]byte{
		sessionMetaNeedle,
		taskStartedNeedle, turnStartedNeedle, taskCompleteNeedle, turnCompleteNeedle, turnAbortedNeedle,
		tokenCountNeedle, turnContextNeedle, functionCallNeedle, customToolCallNeedle,
		mcpToolCallEndNeedle, webSearchEndNeedle, imageGenerationNeedle,
		explicitSkillNeedle, skillFileNeedle,
	}
	strictEventNeedles = [][]byte{
		tokenCountNeedle,
		taskStartedNeedle, turnStartedNeedle, taskCompleteNeedle, turnCompleteNeedle, turnAbortedNeedle,
	}
	nestedToolPattern      = regexp.MustCompile(`tools\.([A-Za-z][A-Za-z0-9_]*)[[:space:]]*\(`)
	explicitSkillPattern   = regexp.MustCompile(`(?s)<skill>.*?<name>[[:space:]]*([^<]{1,256})[[:space:]]*</name>`)
	loadedSkillPathPattern = regexp.MustCompile(`(?:^|[/\\])(?:(?:plugins[/\\]cache[/\\][^/\\[:space:]'\"]+[/\\]([^/\\[:space:]'\"]+)[/\\][^/\\[:space:]'\"]+[/\\])?skills[/\\]([^/\\[:space:]'\"]{1,256})[/\\]SKILL\.md)`)
	safeInvocationName     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:/-]{0,127}$`)
)

type InvocationKind string

const (
	InvocationKindTool  InvocationKind = "tool"
	InvocationKindSkill InvocationKind = "skill"
)

type InvocationSource string

const (
	InvocationSourceResponseFunction InvocationSource = "response_function"
	InvocationSourceResponseCustom   InvocationSource = "response_custom"
	InvocationSourceExecNested       InvocationSource = "exec_nested"
	InvocationSourceMCP              InvocationSource = "mcp"
	InvocationSourceWebSearch        InvocationSource = "web_search"
	InvocationSourceImageGeneration  InvocationSource = "image_generation"
	InvocationSourceSkillExplicit    InvocationSource = "skill_explicit"
	InvocationSourceSkillFileLoaded  InvocationSource = "skill_file_loaded"
)

type InvocationOutcome string

const (
	InvocationOutcomeUnknown   InvocationOutcome = "unknown"
	InvocationOutcomeSucceeded InvocationOutcome = "succeeded"
	InvocationOutcomeFailed    InvocationOutcome = "failed"
)

type InvocationDelta struct {
	SourceOffset int64
	Ordinal      int
	ObservedAtMS int64
	Kind         InvocationKind
	Name         string
	Source       InvocationSource
	Outcome      InvocationOutcome
	DurationMS   *int64
}

type TokenTotals struct {
	Input       int64
	CachedInput int64
	Output      int64
	Reasoning   int64
}

type DailyTokenDelta struct {
	Day    string
	Tokens TokenTotals
}

type TimedTokenDelta struct {
	Prior              *reportingv1.CodexOwnership
	InclusiveReasoning bool
	SourceOffset       int64
	ObservedAtMS       int64
	ModelKey           *string
	ModelSource        attribution.Source
	Tokens             TokenTotals
}

type ScanDiagnostic struct {
	Code        string
	StartOffset int64
	EndOffset   int64
}

type OptionalCounter struct {
	Value   int64
	Present bool
}

type TokenCounterSnapshot struct {
	Input       OptionalCounter
	CachedInput OptionalCounter
	Output      OptionalCounter
	Reasoning   OptionalCounter
}

type ScanState struct {
	DurableOffset      int64
	LastRaw            TokenCounterSnapshot
	CounterEpoch       int64
	Aggregates         TokenTotals
	CurrentModelKey    *string
	CurrentModelSource attribution.Source
}

type ScanResult struct {
	pageGap          bool
	State            ScanState
	DurableOffset    int64
	BytesRead        int64
	LinesSeen        int64
	CandidateLines   int64
	JSONDecoded      int64
	TokenEvents      int64
	Complete         bool
	DailyDeltas      []DailyTokenDelta
	TokenDeltas      []TimedTokenDelta
	InvocationDeltas []InvocationDelta
	TurnEvents       []throughput.Event
	Diagnostics      []ScanDiagnostic
}

type TokenScannerOptions struct {
	ParentCounters ParentCounters
	SpawnedAtMS    int64
	ChunkBytes     int
	MaxLine        int
}

type TokenScanner struct {
	missingHistory  bool
	pageFirst       pageCounters
	forkFirst       int64
	forkBalance     counterKey
	parentCounters  ParentCounters
	parentCollector ParentCounters
	parentID        string
	spawnedAtMS     int64
	chunkBytes      int
	maxLine         int
}

func NewTokenScanner(options TokenScannerOptions) *TokenScanner {
	chunkBytes := options.ChunkBytes
	if chunkBytes <= 0 {
		chunkBytes = DefaultTokenScanChunkBytes
	}
	maxLine := options.MaxLine
	if maxLine <= 0 {
		maxLine = DefaultTokenScanMaxLine
	}
	return &TokenScanner{parentCounters: options.ParentCounters, spawnedAtMS: options.SpawnedAtMS, chunkBytes: chunkBytes, maxLine: maxLine}
}

type tokenScanSession struct {
	scanner      *TokenScanner
	result       ScanResult
	buf          []byte
	pending      []byte
	dailyIndexes map[string]int
}

func (scanner *TokenScanner) newSession(seed ScanState) *tokenScanSession {
	if seed.CurrentModelSource == "" {
		seed.CurrentModelSource = attribution.SourceMissing
	}
	buf := make([]byte, 0, scanner.chunkBytes)
	return &tokenScanSession{
		scanner:      scanner,
		result:       ScanResult{State: seed, DurableOffset: seed.DurableOffset},
		buf:          buf,
		pending:      buf,
		dailyIndexes: make(map[string]int),
	}
}

func (session *tokenScanSession) feed(ctx context.Context, chunk []byte) error {
	if len(chunk) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	session.result.BytesRead += int64(len(chunk))
	session.buf = append(session.pending, chunk...)
	session.pending = session.buf
	for {
		newline := bytes.IndexByte(session.pending, '\n')
		if newline < 0 {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		lineStart := session.result.DurableOffset
		lineEnd := lineStart + int64(newline+1)
		line := session.pending[:newline]
		session.result.LinesSeen++
		if len(line) > session.scanner.maxLine {
			session.result.TurnEvents = append(session.result.TurnEvents, throughput.Event{Offset: lineEnd, Kind: "gap"})
			session.result.Diagnostics = append(session.result.Diagnostics, ScanDiagnostic{
				Code: "candidate_line_too_long", StartOffset: lineStart, EndOffset: lineEnd,
			})
		} else {
			session.scanner.processLine(line, lineStart, lineEnd, session.dailyIndexes, &session.result)
		}
		session.result.DurableOffset = lineEnd
		session.result.State.DurableOffset = lineEnd
		session.pending = session.pending[newline+1:]
	}
	// 压缩残余字节回到缓冲区头部；遇超大行扩容后及时缩回 64KB 避免长期占内存。
	if len(session.pending) == 0 {
		if cap(session.buf) > session.scanner.chunkBytes {
			clear(session.buf[:cap(session.buf)])
			session.buf = make([]byte, 0, session.scanner.chunkBytes)
		} else {
			session.buf = session.buf[:0]
		}
		session.pending = session.buf
	} else if cap(session.buf) > session.scanner.chunkBytes && len(session.pending) <= session.scanner.chunkBytes {
		shrunk := make([]byte, len(session.pending), session.scanner.chunkBytes)
		copy(shrunk, session.pending)
		clear(session.buf[:cap(session.buf)])
		session.buf = shrunk
		session.pending = session.buf
	} else {
		n := copy(session.buf[:cap(session.buf)], session.pending)
		session.buf = session.buf[:n]
		session.pending = session.buf
	}
	return nil
}

func (session *tokenScanSession) finish() ScanResult {
	session.result.Complete = len(session.pending) == 0
	clear(session.buf[:cap(session.buf)])
	session.buf = nil
	session.pending = nil
	return session.result
}

func (scanner *TokenScanner) Scan(ctx context.Context, reader io.Reader, seed ScanState) (ScanResult, error) {
	if seed.CurrentModelSource == "" {
		seed.CurrentModelSource = attribution.SourceMissing
	}
	if scanner == nil || scanner.chunkBytes <= 0 || scanner.maxLine <= 0 || reader == nil || seed.DurableOffset < 0 {
		return ScanResult{State: seed, DurableOffset: seed.DurableOffset}, errors.New("invalid token scanner input")
	}
	if err := ctx.Err(); err != nil {
		return ScanResult{State: seed, DurableOffset: seed.DurableOffset}, err
	}

	buffer := make([]byte, scanner.chunkBytes)
	defer clear(buffer)
	session := scanner.newSession(seed)

	for {
		if err := ctx.Err(); err != nil {
			return session.result, err
		}
		readBytes, readErr := reader.Read(buffer)
		if readBytes > 0 {
			if err := session.feed(ctx, buffer[:readBytes]); err != nil {
				return session.result, err
			}
		}

		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return session.finish(), nil
			}
			return session.result, fmt.Errorf("read token source: %w", readErr)
		}
		if readBytes == 0 {
			return session.result, io.ErrNoProgress
		}
	}
}

func (scanner *TokenScanner) processLine(
	line []byte,
	startOffset int64,
	endOffset int64,
	dailyIndexes map[string]int,
	result *ScanResult,
) {
	if scanner.parentCollector != nil {
		scanner.collectParent(line, startOffset)
		return
	}
	if !candidateLine(line) {
		return
	}
	result.CandidateLines++
	result.JSONDecoded++

	var envelope struct {
		Timestamp string          `json:"timestamp"`
		Type      string          `json:"type"`
		Payload   json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(line, &envelope); err != nil {
		result.TurnEvents = append(result.TurnEvents, throughput.Event{Offset: endOffset, Kind: "gap"})
		result.Diagnostics = append(result.Diagnostics, ScanDiagnostic{
			Code: "candidate_bad_json", StartOffset: startOffset, EndOffset: endOffset,
		})
		return
	}
	if scanner.spawnedAtMS > 0 && envelope.Type != "session_meta" {
		if at, err := time.Parse(time.RFC3339Nano, envelope.Timestamp); err == nil && at.UnixMilli() < scanner.spawnedAtMS && (envelope.Type != "event_msg" || !bytes.Contains(envelope.Payload, []byte(`"token_count"`))) {
			return
		}
	}
	if envelope.Type == "turn_context" {
		var payload struct {
			Model string `json:"model"`
		}
		if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
			result.Diagnostics = append(result.Diagnostics, ScanDiagnostic{
				Code: "candidate_invalid_payload", StartOffset: startOffset, EndOffset: endOffset,
			})
			return
		}
		decision := attribution.NormalizeModel(payload.Model)
		result.State.CurrentModelKey = optionalString(decision.Key)
		result.State.CurrentModelSource = decision.Source
		return
	}
	if envelope.Type == "session_meta" {
		var meta struct {
			ForkedFrom json.RawMessage `json:"forked_from_id"`
		}
		if json.Unmarshal(envelope.Payload, &meta) == nil && len(meta.ForkedFrom) > 0 && string(meta.ForkedFrom) != "null" {
			result.TurnEvents = append(result.TurnEvents, throughput.Event{Kind: "inherited", Offset: endOffset})
		}
		return
	}
	if envelope.Type == "response_item" {
		scanner.processResponseItem(envelope.Timestamp, envelope.Payload, startOffset, endOffset, result)
		return
	}
	if envelope.Type != "event_msg" {
		return
	}
	if hasAnyNeedle(line, strictEventNeedles) {
		if jsonshape.ValidateDocument(line) != nil {
			result.TurnEvents = append(result.TurnEvents, throughput.Event{Offset: endOffset, Kind: "gap"})
			result.Diagnostics = append(result.Diagnostics, ScanDiagnostic{Code: "candidate_invalid_payload", StartOffset: startOffset, EndOffset: endOffset})
			return
		}
	}

	var payload struct {
		Type        string          `json:"type"`
		TurnID      *string         `json:"turn_id"`
		StartedAt   *int64          `json:"started_at"`
		CompletedAt *int64          `json:"completed_at"`
		DurationMS  *int64          `json:"duration_ms"`
		Invocation  json.RawMessage `json:"invocation"`
		Result      json.RawMessage `json:"result"`
		Info        *struct {
			Last  *rawUsage `json:"last_token_usage"`
			Total *rawUsage `json:"total_token_usage"`
		} `json:"info"`
	}
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		if event, handled := decodeThroughputLifecycle(envelope.Timestamp, envelope.Payload, endOffset); handled {
			result.TurnEvents = append(result.TurnEvents, event)
			return
		}
		result.TurnEvents = append(result.TurnEvents, throughput.Event{Offset: endOffset, Kind: "gap"})
		result.Diagnostics = append(result.Diagnostics, ScanDiagnostic{
			Code: "candidate_invalid_payload", StartOffset: startOffset, EndOffset: endOffset,
		})
		return
	}
	switch payload.Type {
	case "task_started", "turn_started", "task_complete", "turn_complete", "turn_aborted":
		result.TurnEvents = append(result.TurnEvents, buildThroughputLifecycleEvent(
			envelope.Timestamp,
			payload.Type,
			payload.TurnID,
			payload.StartedAt,
			payload.CompletedAt,
			payload.DurationMS,
			endOffset,
		))
		return
	case "token_count":
	default:
		scanner.processEventInvocation(envelope.Timestamp, payload.Type, payload.DurationMS, payload.Invocation, payload.Result, startOffset, endOffset, result)
		return
	}
	if payload.Info == nil || payload.Info.Total == nil {
		return
	}
	observedAt, err := time.Parse(time.RFC3339Nano, envelope.Timestamp)
	if err != nil {
		result.TurnEvents = append(result.TurnEvents, throughput.Event{Offset: endOffset, Kind: "gap"})
		result.Diagnostics = append(result.Diagnostics, ScanDiagnostic{
			Code: "candidate_invalid_timestamp", StartOffset: startOffset, EndOffset: endOffset,
		})
		return
	}
	current, ok := tokenCounterSnapshotFromPointers(
		payload.Info.Total.Input, payload.Info.Total.CachedInput, payload.Info.Total.Output, payload.Info.Total.Reasoning,
	)
	if !ok {
		result.TurnEvents = append(result.TurnEvents, throughput.Event{Offset: endOffset, Kind: "gap"})
		result.Diagnostics = append(result.Diagnostics, ScanDiagnostic{
			Code: "candidate_invalid_counter", StartOffset: startOffset, EndOffset: endOffset,
		})
		return
	}

	if scanner.spawnedAtMS != 0 && observedAt.UnixMilli() < scanner.spawnedAtMS {
		// A copied parent counter is a baseline for the first owned observation.
		result.State.LastRaw = current
		return
	}
	if scanner.missingHistory {
		// An unobserved component starts at its first raw value. Subsequent
		// adjacent observations can still prove deltas while the prefix is absent.
		result.State.LastRaw = overlayCounters(current, result.State.LastRaw)
	}
	// At a page boundary a newly appearing nonzero component (or a reset)
	// has no preceding balance. Only a source-proven fresh counter can start
	// from zero there. Keep the currently published generation otherwise.
	oldPageCharge, pageBoundary := scanner.pageFirst[endOffset]
	if scanner.forkFirst != 0 && endOffset == scanner.forkFirst {
		baseline, valid := forkBaseline(scanner.forkBalance, payload.Info.Total, payload.Info.Last)
		if !valid {
			result.pageGap = true
			return
		}
		result.State.LastRaw = baseline
	}
	if pageBoundary && !pageCountersContinuous(result.State.LastRaw, current, payload.Info.Total, payload.Info.Last) {
		result.pageGap = true
		return
	}
	before := result.State.Aggregates
	previous, epoch := result.State.LastRaw, result.State.CounterEpoch
	delta := applySessionCounterDelta(&result.State, current)
	var outputDelta *int64
	if current.Output.Present {
		if previous.Output.Present && epoch == result.State.CounterEpoch ||
			current.Output.Value == 0 || payload.Info.Last != nil && payload.Info.Last.Output != nil && *payload.Info.Last.Output == current.Output.Value {
			value := delta.Output
			outputDelta = &value
		}
	}
	// Pulse stores disjoint output and reasoning components for pricing. TPS
	// retains the original model output delta, including reasoning.
	inclusiveReasoning := false
	if total := payload.Info.Total.Total; total != nil && current.Input.Present && current.Output.Present &&
		*total >= current.Input.Value && *total-current.Input.Value == current.Output.Value && delta.Reasoning <= delta.Output {
		inclusiveReasoning = delta.Reasoning > 0
		delta.Output -= delta.Reasoning
		result.State.Aggregates.Output -= delta.Reasoning
	}
	var prior *reportingv1.CodexOwnership
	// Replayed records before the first owned charge can have post-fork timestamps.
	// Match both cumulative and per-request counters against a pre-fork observation.
	if !scanner.missingHistory && scanner.spawnedAtMS > 0 && before == (TokenTotals{}) {
		copied := scanner.parentCounters.copied(payload.Info.Total, payload.Info.Last, scanner.spawnedAtMS)
		old := delta
		oldInclusive := inclusiveReasoning
		basis := "matched_parent_prefix"
		if copied {
			delta = TokenTotals{}
			inclusiveReasoning = false
			outputDelta = nil
		} else if !previous.anyPresent() {
			if last, valid := payload.Info.Last.key(); valid {
				if total, ok := payload.Info.Total.key(); ok && last[0] < total[0] && last[1] <= total[1] && last[2] <= total[2] && last[3] <= total[3] && last[4] <= total[4] && last[2] <= last[1] {
					basis = "first_request_only"
					var base counterKey
					for i := range total {
						base[i] = total[i] - last[i]
					}
					if at, ok := scanner.parentCounters[parentObservation{total: base, last: counterKey{-1}}]; ok && at <= scanner.spawnedAtMS {
						basis = "matched_parent_balance"
					}
					delta = TokenTotals{Input: last[1], CachedInput: last[2], Output: last[3], Reasoning: last[4]}
					if last[0] >= last[1] && last[0]-last[1] == last[3] && last[4] <= last[3] {
						delta.Output -= delta.Reasoning
						inclusiveReasoning = delta.Reasoning > 0
					} else {
						inclusiveReasoning = false
					}
					outputDelta = new(last[3])
				}
			}
		}
		if old != delta {
			prior = &reportingv1.CodexOwnership{Basis: basis, Input: old.Input, Cached: old.CachedInput, Output: old.Output, Reasoning: old.Reasoning, Inclusive: oldInclusive}
			result.State.Aggregates = addTotals(before, delta)
		}
	}
	if pageBoundary && prior == nil {
		old := TokenTotals{Input: oldPageCharge.Input, CachedInput: oldPageCharge.Cached, Output: oldPageCharge.Output, Reasoning: oldPageCharge.Reasoning}
		if old != delta {
			if delta.Input > old.Input || delta.CachedInput > old.CachedInput || delta.Output > old.Output || delta.Reasoning > old.Reasoning {
				result.pageGap = true
				return
			}
			prior = &oldPageCharge
		}
	}
	turnID := safeThroughputID(payload.TurnID)
	at := observedAt.UnixMilli()
	usageEvent := throughput.Event{
		Offset: endOffset, Kind: "usage", TurnID: turnID, AtMS: &at, TimeSource: "log_timestamp", OutputDelta: outputDelta, OutputObserved: current.Output.Present,
	}
	if payload.TurnID != nil && turnID == nil || at < 0 || at > throughput.MaxInteger || outputDelta != nil && *outputDelta > throughput.MaxInteger {
		usageEvent = throughput.Event{Offset: endOffset, Kind: "gap"}
	}
	result.TurnEvents = append(result.TurnEvents, usageEvent)
	result.TokenEvents++
	if delta == (TokenTotals{}) && prior == nil {
		return
	}
	result.TokenDeltas = append(result.TokenDeltas, TimedTokenDelta{
		SourceOffset: endOffset, ObservedAtMS: observedAt.UnixMilli(),
		ModelKey: cloneString(result.State.CurrentModelKey), ModelSource: result.State.CurrentModelSource,
		Tokens: delta, InclusiveReasoning: inclusiveReasoning, Prior: prior,
	})
	day := observedAt.UTC().Format("2006-01-02")
	if index, ok := dailyIndexes[day]; ok {
		result.DailyDeltas[index].Tokens = addTotals(result.DailyDeltas[index].Tokens, delta)
		return
	}
	dailyIndexes[day] = len(result.DailyDeltas)
	result.DailyDeltas = append(result.DailyDeltas, DailyTokenDelta{Day: day, Tokens: delta})
}

func candidateLine(line []byte) bool {
	return hasAnyNeedle(line, candidateNeedles)
}

func hasAnyNeedle(line []byte, needles [][]byte) bool {
	for _, needle := range needles {
		if bytes.Contains(line, needle) {
			return true
		}
	}
	return false
}

func (scanner *TokenScanner) processResponseItem(
	timestamp string,
	raw json.RawMessage,
	startOffset int64,
	endOffset int64,
	result *ScanResult,
) {
	var payload struct {
		Type    string `json:"type"`
		Name    string `json:"name"`
		Input   string `json:"input"`
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		result.Diagnostics = append(result.Diagnostics, ScanDiagnostic{
			Code: "candidate_invalid_payload", StartOffset: startOffset, EndOffset: endOffset,
		})
		return
	}
	observedAtMS, ok := invocationTimestamp(timestamp, startOffset, endOffset, result)
	if !ok {
		return
	}
	switch payload.Type {
	case "function_call":
		appendInvocation(result, endOffset, observedAtMS, InvocationKindTool, payload.Name,
			InvocationSourceResponseFunction, InvocationOutcomeUnknown, nil)
	case "custom_tool_call":
		appendInvocation(result, endOffset, observedAtMS, InvocationKindTool, payload.Name,
			InvocationSourceResponseCustom, InvocationOutcomeUnknown, nil)
		for _, match := range nestedToolPattern.FindAllStringSubmatch(payload.Input, -1) {
			if len(match) != 2 || strings.Contains(match[1], "__") {
				continue
			}
			appendInvocation(result, endOffset, observedAtMS, InvocationKindTool, match[1],
				InvocationSourceExecNested, InvocationOutcomeUnknown, nil)
		}
		appendLoadedSkills(result, payload.Input, endOffset, observedAtMS)
	case "message":
		if payload.Role != "user" {
			return
		}
		seen := make(map[string]struct{})
		for _, content := range payload.Content {
			if content.Type != "input_text" {
				continue
			}
			for _, match := range explicitSkillPattern.FindAllStringSubmatch(content.Text, -1) {
				if len(match) != 2 {
					continue
				}
				name := strings.TrimSpace(match[1])
				if _, duplicated := seen[name]; duplicated {
					continue
				}
				seen[name] = struct{}{}
				appendInvocation(result, endOffset, observedAtMS, InvocationKindSkill, name,
					InvocationSourceSkillExplicit, InvocationOutcomeUnknown, nil)
			}
		}
	}
}

func (scanner *TokenScanner) processEventInvocation(
	timestamp string,
	eventType string,
	durationMS *int64,
	invocationRaw json.RawMessage,
	resultRaw json.RawMessage,
	startOffset int64,
	endOffset int64,
	result *ScanResult,
) {
	if eventType != "mcp_tool_call_end" && eventType != "web_search_end" && eventType != "image_generation_end" {
		return
	}
	observedAtMS, ok := invocationTimestamp(timestamp, startOffset, endOffset, result)
	if !ok {
		return
	}
	switch eventType {
	case "mcp_tool_call_end":
		var invocation struct {
			Server string `json:"server"`
			Tool   string `json:"tool"`
		}
		if err := json.Unmarshal(invocationRaw, &invocation); err != nil {
			result.Diagnostics = append(result.Diagnostics, ScanDiagnostic{
				Code: "candidate_invalid_payload", StartOffset: startOffset, EndOffset: endOffset,
			})
			return
		}
		outcome := InvocationOutcomeUnknown
		var resultFields map[string]json.RawMessage
		if json.Unmarshal(resultRaw, &resultFields) == nil {
			switch {
			case resultFields["Ok"] != nil:
				outcome = InvocationOutcomeSucceeded
			case resultFields["Err"] != nil:
				outcome = InvocationOutcomeFailed
			}
		}
		appendInvocation(result, endOffset, observedAtMS, InvocationKindTool,
			strings.TrimSpace(invocation.Server)+"."+strings.TrimSpace(invocation.Tool),
			InvocationSourceMCP, outcome, durationMS)
	case "web_search_end":
		appendInvocation(result, endOffset, observedAtMS, InvocationKindTool, "web_search",
			InvocationSourceWebSearch, InvocationOutcomeUnknown, durationMS)
	case "image_generation_end":
		appendInvocation(result, endOffset, observedAtMS, InvocationKindTool, "image_generation",
			InvocationSourceImageGeneration, InvocationOutcomeUnknown, durationMS)
	}
}

func appendLoadedSkills(result *ScanResult, input string, sourceOffset int64, observedAtMS int64) {
	seen := make(map[string]struct{})
	for _, match := range loadedSkillPathPattern.FindAllStringSubmatch(input, -1) {
		if len(match) != 3 {
			continue
		}
		name := strings.TrimSpace(match[2])
		if plugin := strings.TrimSpace(match[1]); plugin != "" {
			name = plugin + ":" + name
		}
		if _, duplicated := seen[name]; duplicated {
			continue
		}
		seen[name] = struct{}{}
		appendInvocation(result, sourceOffset, observedAtMS, InvocationKindSkill, name,
			InvocationSourceSkillFileLoaded, InvocationOutcomeUnknown, nil)
	}
}

func invocationTimestamp(
	timestamp string,
	startOffset int64,
	endOffset int64,
	result *ScanResult,
) (int64, bool) {
	observedAt, err := time.Parse(time.RFC3339Nano, timestamp)
	if err != nil {
		result.Diagnostics = append(result.Diagnostics, ScanDiagnostic{
			Code: "candidate_invalid_timestamp", StartOffset: startOffset, EndOffset: endOffset,
		})
		return 0, false
	}
	observedAtMS := observedAt.UnixMilli()
	if observedAtMS < 0 || observedAtMS > maximumSafeInvocationInt {
		result.Diagnostics = append(result.Diagnostics, ScanDiagnostic{
			Code: "candidate_invalid_timestamp", StartOffset: startOffset, EndOffset: endOffset,
		})
		return 0, false
	}
	return observedAtMS, true
}

func appendInvocation(
	result *ScanResult,
	sourceOffset int64,
	observedAtMS int64,
	kind InvocationKind,
	name string,
	source InvocationSource,
	outcome InvocationOutcome,
	durationMS *int64,
) {
	name = strings.TrimSpace(name)
	if !safeInvocationName.MatchString(name) ||
		(durationMS != nil && (*durationMS < 0 || *durationMS > maximumSafeInvocationInt)) {
		return
	}
	ordinal := 0
	for index := len(result.InvocationDeltas) - 1; index >= 0; index-- {
		if result.InvocationDeltas[index].SourceOffset != sourceOffset {
			break
		}
		ordinal++
	}
	result.InvocationDeltas = append(result.InvocationDeltas, InvocationDelta{
		SourceOffset: sourceOffset, Ordinal: ordinal, ObservedAtMS: observedAtMS,
		Kind: kind, Name: name, Source: source, Outcome: outcome, DurationMS: cloneInt64(durationMS),
	})
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func tokenCounterSnapshotFromPointers(input, cached, output, reasoning *int64) (TokenCounterSnapshot, bool) {
	if invalidOptionalCounter(input) || invalidOptionalCounter(cached) ||
		invalidOptionalCounter(output) || invalidOptionalCounter(reasoning) {
		return TokenCounterSnapshot{}, false
	}
	return TokenCounterSnapshot{
		Input:       optionalCounterFromPointer(input),
		CachedInput: optionalCounterFromPointer(cached),
		Output:      optionalCounterFromPointer(output),
		Reasoning:   optionalCounterFromPointer(reasoning),
	}, true
}

func invalidOptionalCounter(value *int64) bool {
	return value != nil && *value < 0
}

func optionalCounterFromPointer(value *int64) OptionalCounter {
	if value == nil {
		return OptionalCounter{}
	}
	return OptionalCounter{Value: *value, Present: true}
}

func applySessionCounterDelta(state *ScanState, current TokenCounterSnapshot) TokenTotals {
	if state == nil {
		return TokenTotals{}
	}
	if !state.LastRaw.anyPresent() {
		state.LastRaw = current
		delta := current.knownTotals()
		state.Aggregates = addTotals(state.Aggregates, delta)
		return delta
	}
	if knownCountersDecrease(state.LastRaw, current) {
		state.CounterEpoch++
		state.LastRaw = current
		delta := current.knownTotals()
		state.Aggregates = addTotals(state.Aggregates, delta)
		return delta
	}
	delta := knownCounterDelta(state.LastRaw, current)
	state.LastRaw = overlayCounters(state.LastRaw, current)
	state.Aggregates = addTotals(state.Aggregates, delta)
	return delta
}

func (snapshot TokenCounterSnapshot) anyPresent() bool {
	return snapshot.Input.Present || snapshot.CachedInput.Present ||
		snapshot.Output.Present || snapshot.Reasoning.Present
}

func (snapshot TokenCounterSnapshot) knownTotals() TokenTotals {
	return TokenTotals{
		Input:       presentCounterValue(snapshot.Input),
		CachedInput: presentCounterValue(snapshot.CachedInput),
		Output:      presentCounterValue(snapshot.Output),
		Reasoning:   presentCounterValue(snapshot.Reasoning),
	}
}

func presentCounterValue(value OptionalCounter) int64 {
	if !value.Present {
		return 0
	}
	return value.Value
}

func knownCountersDecrease(previous, current TokenCounterSnapshot) bool {
	return knownCounterDecreases(previous.Input, current.Input) ||
		knownCounterDecreases(previous.CachedInput, current.CachedInput) ||
		knownCounterDecreases(previous.Output, current.Output) ||
		knownCounterDecreases(previous.Reasoning, current.Reasoning)
}

func knownCounterDecreases(previous, current OptionalCounter) bool {
	return previous.Present && current.Present && current.Value < previous.Value
}

func knownCounterDelta(previous, current TokenCounterSnapshot) TokenTotals {
	return TokenTotals{
		Input:       knownComponentDelta(previous.Input, current.Input),
		CachedInput: knownComponentDelta(previous.CachedInput, current.CachedInput),
		Output:      knownComponentDelta(previous.Output, current.Output),
		Reasoning:   knownComponentDelta(previous.Reasoning, current.Reasoning),
	}
}

func knownComponentDelta(previous, current OptionalCounter) int64 {
	if !current.Present {
		return 0
	}
	if !previous.Present {
		return current.Value
	}
	if current.Value < previous.Value {
		return 0
	}
	return current.Value - previous.Value
}

func overlayCounters(previous, current TokenCounterSnapshot) TokenCounterSnapshot {
	return TokenCounterSnapshot{
		Input:       overlayCounter(previous.Input, current.Input),
		CachedInput: overlayCounter(previous.CachedInput, current.CachedInput),
		Output:      overlayCounter(previous.Output, current.Output),
		Reasoning:   overlayCounter(previous.Reasoning, current.Reasoning),
	}
}

func overlayCounter(previous, current OptionalCounter) OptionalCounter {
	if current.Present {
		return current
	}
	return previous
}

func addTotals(left, right TokenTotals) TokenTotals {
	return TokenTotals{
		Input:       left.Input + right.Input,
		CachedInput: left.CachedInput + right.CachedInput,
		Output:      left.Output + right.Output,
		Reasoning:   left.Reasoning + right.Reasoning,
	}
}

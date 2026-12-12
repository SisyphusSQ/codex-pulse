package lightindex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"testing/quick"
	"time"
)

func TestTokenScannerAttributesTimedDeltasToSafeCurrentModel(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		`{"timestamp":"2026-07-19T01:00:00Z","type":"turn_context","payload":{"model":" OpenAI/GPT-5.4-Mini "}}`,
		tokenLine("2026-07-19T01:00:01Z", 10, 2, 3, 1),
	}, "\n") + "\n"
	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 32}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	encoded, err := json.Marshal(struct {
		State  ScanState
		Deltas []TimedTokenDelta
	}{State: result.State, Deltas: result.TokenDeltas})
	if err != nil {
		t.Fatalf("marshal scanner result: %v", err)
	}
	if !bytes.Contains(encoded, []byte(`"gpt-5.4-mini"`)) ||
		!bytes.Contains(encoded, []byte(`"model_alias"`)) {
		t.Fatalf("scanner result does not preserve normalized model attribution: %s", encoded)
	}
	if result.State.CurrentModelKey == nil || *result.State.CurrentModelKey != "gpt-5.4-mini" ||
		result.State.CurrentModelSource != "model_alias" || len(result.TokenDeltas) != 1 ||
		result.TokenDeltas[0].ModelKey == nil || *result.TokenDeltas[0].ModelKey != "gpt-5.4-mini" {
		t.Fatalf("typed model attribution = %#v, deltas=%#v", result.State, result.TokenDeltas)
	}
	resumed, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 32}).Scan(
		context.Background(),
		bytes.NewBufferString(tokenLine("2026-07-19T01:00:02Z", 20, 4, 6, 2)+"\n"),
		result.State,
	)
	if err != nil || len(resumed.TokenDeltas) != 1 || resumed.TokenDeltas[0].ModelKey == nil ||
		*resumed.TokenDeltas[0].ModelKey != "gpt-5.4-mini" || resumed.TokenDeltas[0].ModelSource != "model_alias" {
		t.Fatalf("resumed model attribution = %#v, %v", resumed, err)
	}
}

func TestTokenScannerExtractsPrivacySafeToolInvocations(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		`{"timestamp":"2026-08-07T01:00:00Z","type":"response_item","payload":{"type":"function_call","name":"wait","arguments":"{\"secret\":\"do-not-store\"}"}}`,
		`{"timestamp":"2026-08-07T01:00:01Z","type":"response_item","payload":{"type":"custom_tool_call","name":"exec","input":"await tools.exec_command({cmd: 'private command'}); await tools.mcp__linear__list_issues({team: 'secret'})"}}`,
		`{"timestamp":"2026-08-07T01:00:02Z","type":"event_msg","payload":{"type":"mcp_tool_call_end","duration_ms":42,"invocation":{"server":"linear","tool":"list_issues","arguments":{"team":"secret"}},"result":{"Ok":{"content":[]}}}}`,
	}, "\n") + "\n"

	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 31}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	want := []InvocationDelta{
		{Kind: InvocationKindTool, Name: "wait", Source: InvocationSourceResponseFunction, Outcome: InvocationOutcomeUnknown},
		{Kind: InvocationKindTool, Name: "exec", Source: InvocationSourceResponseCustom, Outcome: InvocationOutcomeUnknown},
		{Kind: InvocationKindTool, Name: "exec_command", Source: InvocationSourceExecNested, Outcome: InvocationOutcomeUnknown},
		{Kind: InvocationKindTool, Name: "linear.list_issues", Source: InvocationSourceMCP, Outcome: InvocationOutcomeSucceeded},
	}
	if len(result.InvocationDeltas) != len(want) {
		t.Fatalf("InvocationDeltas = %#v, want %d items", result.InvocationDeltas, len(want))
	}
	for index, expected := range want {
		got := result.InvocationDeltas[index]
		if got.Kind != expected.Kind || got.Name != expected.Name || got.Source != expected.Source ||
			got.Outcome != expected.Outcome || got.SourceOffset <= 0 || got.ObservedAtMS <= 0 {
			t.Fatalf("InvocationDeltas[%d] = %#v, want %#v with offsets", index, got, expected)
		}
	}
	if result.InvocationDeltas[3].DurationMS == nil || *result.InvocationDeltas[3].DurationMS != 42 {
		t.Fatalf("MCP duration = %#v, want 42", result.InvocationDeltas[3].DurationMS)
	}
	encoded, err := json.Marshal(result.InvocationDeltas)
	if err != nil {
		t.Fatalf("marshal invocation deltas: %v", err)
	}
	for _, forbidden := range []string{"do-not-store", "private command", "secret", "mcp__linear__list_issues"} {
		if bytes.Contains(encoded, []byte(forbidden)) {
			t.Fatalf("privacy-sensitive value %q leaked into deltas: %s", forbidden, encoded)
		}
	}
}

func TestTokenScannerKeepsAmbiguousToolEndOutcomesUnknown(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		`{"timestamp":"2026-08-07T01:00:00Z","type":"event_msg","payload":{"type":"web_search_end","duration_ms":42}}`,
		`{"timestamp":"2026-08-07T01:00:01Z","type":"event_msg","payload":{"type":"image_generation_end","duration_ms":58}}`,
	}, "\n") + "\n"

	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 31}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(result.InvocationDeltas) != 2 ||
		result.InvocationDeltas[0].Outcome != InvocationOutcomeUnknown ||
		result.InvocationDeltas[1].Outcome != InvocationOutcomeUnknown {
		t.Fatalf("ambiguous end outcomes = %#v, want unknown", result.InvocationDeltas)
	}
}

func TestTokenScannerSkipsInvocationOutsideSafeNumericRange(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		`{"timestamp":"1969-12-31T23:59:59Z","type":"response_item","payload":{"type":"function_call","name":"wait"}}`,
		`{"timestamp":"2026-08-07T01:00:00Z","type":"event_msg","payload":{"type":"web_search_end","duration_ms":9223372036854775807}}`,
	}, "\n") + "\n"

	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 31}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(result.InvocationDeltas) != 0 {
		t.Fatalf("unsafe invocation values were retained: %#v", result.InvocationDeltas)
	}
	if len(result.Diagnostics) != 1 || result.Diagnostics[0].Code != "candidate_invalid_timestamp" {
		t.Fatalf("diagnostics = %#v, want invalid timestamp", result.Diagnostics)
	}
}

func TestTokenScannerDetectsSkillActivityWithoutPersistingContentOrPaths(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		`{"timestamp":"2026-08-07T02:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<skill><name>personal-thin-skills:discuss-first</name><location>/private/skill.md</location></skill>"}]}}`,
		`{"timestamp":"2026-08-07T02:00:01Z","type":"response_item","payload":{"type":"custom_tool_call","name":"exec","input":"sed -n '1,200p' /Users/example/.codex/skills/go-code-style/SKILL.md && sed -n '1,200p' /Users/example/.codex/skills/go-code-style/SKILL.md && sed -n '1,200p' /Users/example/.codex/plugins/cache/sisyphus-private/personal-thin-skills/0.4.0/skills/discuss-first/SKILL.md"}}`,
	}, "\n") + "\n"

	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 29}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	var skills []InvocationDelta
	for _, delta := range result.InvocationDeltas {
		if delta.Kind == InvocationKindSkill {
			skills = append(skills, delta)
		}
	}
	want := []InvocationDelta{
		{Kind: InvocationKindSkill, Name: "personal-thin-skills:discuss-first", Source: InvocationSourceSkillExplicit, Outcome: InvocationOutcomeUnknown},
		{Kind: InvocationKindSkill, Name: "go-code-style", Source: InvocationSourceSkillFileLoaded, Outcome: InvocationOutcomeUnknown},
		{Kind: InvocationKindSkill, Name: "personal-thin-skills:discuss-first", Source: InvocationSourceSkillFileLoaded, Outcome: InvocationOutcomeUnknown},
	}
	if len(skills) != len(want) {
		t.Fatalf("skill deltas = %#v, want %#v", skills, want)
	}
	for index, expected := range want {
		got := skills[index]
		if got.Kind != expected.Kind || got.Name != expected.Name || got.Source != expected.Source ||
			got.Outcome != expected.Outcome || got.SourceOffset <= 0 || got.ObservedAtMS <= 0 {
			t.Fatalf("skills[%d] = %#v, want %#v with offsets", index, got, expected)
		}
	}
	encoded, err := json.Marshal(skills)
	if err != nil {
		t.Fatalf("marshal skills: %v", err)
	}
	for _, forbidden := range []string{"/Users/example", "sed -n", "private/skill.md", "sisyphus-private"} {
		if bytes.Contains(encoded, []byte(forbidden)) {
			t.Fatalf("privacy-sensitive value %q leaked into skills: %s", forbidden, encoded)
		}
	}
}

func TestTokenScannerPrefiltersBeforeJSONDecode(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		`not-json-and-not-a-token-event`,
		`{"timestamp":"2026-07-19T01:00:00Z","type":"response_item","payload":{"text":"token_count"}}`,
		`{"timestamp":"2026-07-19T01:00:01Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10,"cached_input_tokens":2,"output_tokens":3,"reasoning_output_tokens":1}}}}`,
	}, "\n") + "\n"

	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 32}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if result.LinesSeen != 3 || result.CandidateLines != 2 || result.JSONDecoded != 2 || result.TokenEvents != 1 {
		t.Fatalf("unexpected scan counters: %+v", result)
	}
	if len(result.Diagnostics) != 0 {
		t.Fatalf("non-candidate invalid JSON must not produce diagnostics: %+v", result.Diagnostics)
	}
	if result.DurableOffset != int64(len(content)) || !result.Complete {
		t.Fatalf("unexpected completion: offset=%d complete=%t", result.DurableOffset, result.Complete)
	}
	assertTotals(t, result.State.Aggregates, TokenTotals{Input: 10, CachedInput: 2, Output: 3, Reasoning: 1})
	assertCounterSnapshot(t, result.State.LastRaw, presentCounters(10, 2, 3, 1))
}

func TestTokenScannerKeepsTrailingPartialLineBehindDurableOffset(t *testing.T) {
	t.Parallel()

	complete := `{"timestamp":"2026-07-19T01:00:01Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10}}}}` + "\n"
	partial := `{"timestamp":"2026-07-19T01:00:02Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":99}}}}`
	content := complete + partial

	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 17}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if result.DurableOffset != int64(len(complete)) || result.Complete {
		t.Fatalf("partial tail crossed durable boundary: %+v", result)
	}
	if result.BytesRead != int64(len(content)) || result.LinesSeen != 1 || result.TokenEvents != 1 {
		t.Fatalf("unexpected partial-tail counters: %+v", result)
	}
	assertTotals(t, result.State.Aggregates, TokenTotals{Input: 10})
	assertCounterSnapshot(t, result.State.LastRaw, TokenCounterSnapshot{Input: OptionalCounter{Value: 10, Present: true}})
}

func TestTokenScannerOpensNewEpochWhenAnyKnownCounterDecreases(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		tokenLine("2026-07-18T23:59:59Z", 100, 20, 10, 2),
		tokenLine("2026-07-19T00:00:01Z", 90, 25, 10, 1),
		tokenLine("2026-07-19T00:00:02Z", 130, 25, 15, 4),
	}, "\n") + "\n"

	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 41}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if result.State.CounterEpoch != 1 {
		t.Fatalf("counter epoch = %d, want 1 after reset", result.State.CounterEpoch)
	}
	assertCounterSnapshot(t, result.State.LastRaw, presentCounters(130, 25, 15, 4))
	assertTotals(t, result.State.Aggregates, TokenTotals{Input: 230, CachedInput: 45, Output: 25, Reasoning: 6})
	if len(result.DailyDeltas) != 2 {
		t.Fatalf("daily delta count = %d, want 2: %+v", len(result.DailyDeltas), result.DailyDeltas)
	}
	if len(result.TokenDeltas) != 3 || result.TokenDeltas[0].ObservedAtMS != 1_784_419_199_000 ||
		result.TokenDeltas[0].SourceOffset <= 0 {
		t.Fatalf("timed deltas = %+v", result.TokenDeltas)
	}
	assertTotals(t, result.TokenDeltas[0].Tokens, TokenTotals{Input: 100, CachedInput: 20, Output: 10, Reasoning: 2})
	assertTotals(t, result.TokenDeltas[1].Tokens, TokenTotals{Input: 90, CachedInput: 25, Output: 10, Reasoning: 1})
	assertTotals(t, result.TokenDeltas[2].Tokens, TokenTotals{Input: 40, Output: 5, Reasoning: 3})
	assertDailyDelta(t, result.DailyDeltas[0], "2026-07-18", TokenTotals{Input: 100, CachedInput: 20, Output: 10, Reasoning: 2})
	assertDailyDelta(t, result.DailyDeltas[1], "2026-07-19", TokenTotals{Input: 130, CachedInput: 25, Output: 15, Reasoning: 4})
}

func TestTokenScannerResumesFromSeedOffsetAndLastRawCounters(t *testing.T) {
	t.Parallel()

	appendContent := tokenLine("2026-07-19T01:00:00Z", 130, 30, 15, 4) + "\n"
	seed := ScanState{
		DurableOffset: 4096,
		LastRaw:       presentCounters(100, 20, 10, 2),
		Aggregates:    TokenTotals{Input: 100, CachedInput: 20, Output: 10, Reasoning: 2},
	}

	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 64}).Scan(
		context.Background(), bytes.NewBufferString(appendContent), seed,
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if result.DurableOffset != seed.DurableOffset+int64(len(appendContent)) {
		t.Fatalf("durable offset = %d, want %d", result.DurableOffset, seed.DurableOffset+int64(len(appendContent)))
	}
	assertTotals(t, result.State.Aggregates, TokenTotals{Input: 130, CachedInput: 30, Output: 15, Reasoning: 4})
	assertCounterSnapshot(t, result.State.LastRaw, presentCounters(130, 30, 15, 4))
	if len(result.DailyDeltas) != 1 {
		t.Fatalf("daily delta count = %d, want 1", len(result.DailyDeltas))
	}
	assertDailyDelta(t, result.DailyDeltas[0], "2026-07-19", TokenTotals{Input: 30, CachedInput: 10, Output: 5, Reasoning: 2})
}

func TestTokenScannerCancellationDoesNotAdvanceOffset(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	seed := ScanState{
		DurableOffset: 123,
		LastRaw:       TokenCounterSnapshot{Input: OptionalCounter{Value: 10, Present: true}},
		Aggregates:    TokenTotals{Input: 10},
	}

	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 64}).Scan(
		ctx, bytes.NewBufferString(tokenLine("2026-07-19T01:00:00Z", 20, 0, 0, 0)+"\n"), seed,
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Scan() error = %v, want context.Canceled", err)
	}
	if result.DurableOffset != seed.DurableOffset || result.TokenEvents != 0 {
		t.Fatalf("canceled scan advanced state: %+v", result)
	}
}

func TestTokenScannerEmitsIndecomposableDailyDeltasFromLegalCumulativeCheckpoints(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		tokenLine("2026-07-19T23:00:00Z", 100, 0, 0, 0),
		tokenLine("2026-07-20T01:00:00Z", 110, 20, 0, 0),
	}, "\n") + "\n"
	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 32}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	assertTotals(t, result.State.Aggregates, TokenTotals{Input: 110, CachedInput: 20})
	assertCounterSnapshot(t, result.State.LastRaw, presentCounters(110, 20, 0, 0))
	if len(result.TokenDeltas) != 2 ||
		result.TokenDeltas[0].Tokens != (TokenTotals{Input: 100}) ||
		result.TokenDeltas[1].Tokens != (TokenTotals{Input: 10, CachedInput: 20}) {
		t.Fatalf("timed deltas = %#v, want date-boundary 100/0 then 10/20", result.TokenDeltas)
	}
	if len(result.DailyDeltas) != 2 ||
		result.DailyDeltas[0].Day != "2026-07-19" ||
		result.DailyDeltas[0].Tokens != (TokenTotals{Input: 100}) ||
		result.DailyDeltas[1].Day != "2026-07-20" ||
		result.DailyDeltas[1].Tokens != (TokenTotals{Input: 10, CachedInput: 20}) {
		t.Fatalf("daily deltas = %#v, want cached increment isolated to the new day", result.DailyDeltas)
	}
}

func TestTokenScannerTreatsMissingCountersAsAbsentNotZero(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		`{"timestamp":"2026-07-19T01:00:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100,"output_tokens":10}}}}`,
		`{"timestamp":"2026-07-19T01:00:01Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":0,"cached_input_tokens":5,"output_tokens":10}}}}`,
		`{"timestamp":"2026-07-19T01:00:02Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"cached_input_tokens":8,"output_tokens":12}}}}`,
	}, "\n") + "\n"

	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 64}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if result.State.CounterEpoch != 1 {
		t.Fatalf("counter epoch = %d, want 1 after explicit zero reset", result.State.CounterEpoch)
	}
	assertTotals(t, result.TokenDeltas[0].Tokens, TokenTotals{Input: 100, Output: 10})
	assertTotals(t, result.TokenDeltas[1].Tokens, TokenTotals{Input: 0, CachedInput: 5, Output: 10})
	assertTotals(t, result.TokenDeltas[2].Tokens, TokenTotals{CachedInput: 3, Output: 2})
	assertTotals(t, result.State.Aggregates, TokenTotals{Input: 100, CachedInput: 8, Output: 22})
	assertCounterSnapshot(t, result.State.LastRaw, TokenCounterSnapshot{
		Input:       OptionalCounter{Value: 0, Present: true},
		CachedInput: OptionalCounter{Value: 8, Present: true},
		Output:      OptionalCounter{Value: 12, Present: true},
	})
}

func TestTokenScannerOneComponentDecreaseRestartsWholeEpoch(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		tokenLine("2026-07-19T01:00:00Z", 50, 10, 20, 4),
		tokenLine("2026-07-19T01:00:01Z", 80, 4, 30, 6),
	}, "\n") + "\n"

	result, err := NewTokenScanner(TokenScannerOptions{}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if result.State.CounterEpoch != 1 {
		t.Fatalf("counter epoch = %d, want 1 when cached input decreases", result.State.CounterEpoch)
	}
	assertTotals(t, result.TokenDeltas[1].Tokens, TokenTotals{Input: 80, CachedInput: 4, Output: 30, Reasoning: 6})
	assertTotals(t, result.State.Aggregates, TokenTotals{Input: 130, CachedInput: 14, Output: 50, Reasoning: 10})
}

func TestTokenScannerCrossDayMonotonicGrowthKeepsSameEpoch(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		tokenLine("2026-07-18T23:59:59Z", 100, 20, 10, 2),
		tokenLine("2026-07-19T00:00:01Z", 130, 25, 15, 4),
	}, "\n") + "\n"

	result, err := NewTokenScanner(TokenScannerOptions{}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if result.State.CounterEpoch != 0 {
		t.Fatalf("counter epoch = %d, want 0 for monotonic growth", result.State.CounterEpoch)
	}
	assertDailyDelta(t, result.DailyDeltas[0], "2026-07-18", TokenTotals{Input: 100, CachedInput: 20, Output: 10, Reasoning: 2})
	assertDailyDelta(t, result.DailyDeltas[1], "2026-07-19", TokenTotals{Input: 30, CachedInput: 5, Output: 5, Reasoning: 2})
	assertTotals(t, result.State.Aggregates, TokenTotals{Input: 130, CachedInput: 25, Output: 15, Reasoning: 4})
}

func TestTokenScannerResumeWithoutLastRawTreatsCurrentAsFirstIncrement(t *testing.T) {
	t.Parallel()

	appendContent := tokenLine("2026-07-19T01:00:00Z", 130, 30, 15, 4) + "\n"
	result, err := NewTokenScanner(TokenScannerOptions{}).Scan(
		context.Background(), bytes.NewBufferString(appendContent),
		ScanState{DurableOffset: 4096, Aggregates: TokenTotals{Input: 100, CachedInput: 20, Output: 10, Reasoning: 2}},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	assertTotals(t, result.TokenDeltas[0].Tokens, TokenTotals{Input: 130, CachedInput: 30, Output: 15, Reasoning: 4})
	assertTotals(t, result.State.Aggregates, TokenTotals{Input: 230, CachedInput: 50, Output: 25, Reasoning: 6})
}

func tokenLine(timestamp string, input, cached, output, reasoning int64) string {
	return `{"timestamp":"` + timestamp + `","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{` +
		`"input_tokens":` + intString(input) + `,"cached_input_tokens":` + intString(cached) +
		`,"output_tokens":` + intString(output) + `,"reasoning_output_tokens":` + intString(reasoning) + `}}}}`
}

func intString(value int64) string {
	return strconv.FormatInt(value, 10)
}

func assertTotals(t *testing.T, got, want TokenTotals) {
	t.Helper()
	if got != want {
		t.Fatalf("totals = %+v, want %+v", got, want)
	}
}

func assertDailyDelta(t *testing.T, got DailyTokenDelta, wantDay string, want TokenTotals) {
	t.Helper()
	if got.Day != wantDay || got.Tokens != want {
		t.Fatalf("daily delta = %+v, want day=%s tokens=%+v", got, wantDay, want)
	}
}

func presentCounters(input, cached, output, reasoning int64) TokenCounterSnapshot {
	return TokenCounterSnapshot{
		Input:       OptionalCounter{Value: input, Present: true},
		CachedInput: OptionalCounter{Value: cached, Present: true},
		Output:      OptionalCounter{Value: output, Present: true},
		Reasoning:   OptionalCounter{Value: reasoning, Present: true},
	}
}

func assertCounterSnapshot(t *testing.T, got, want TokenCounterSnapshot) {
	t.Helper()
	if got != want {
		t.Fatalf("last raw = %+v, want %+v", got, want)
	}
}

func TestTokenScannerResumesAstraModelAcrossChunks(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		`{"timestamp":"2026-07-19T01:00:00Z","type":"turn_context","payload":{"model":" OpenAI/GPT-6-Astra "}}`,
		tokenLine("2026-07-19T01:00:01Z", 10, 2, 3, 1),
	}, "\n") + "\n"
	result, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 32}).Scan(
		context.Background(), bytes.NewBufferString(content), ScanState{},
	)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	encoded, err := json.Marshal(struct {
		State  ScanState
		Deltas []TimedTokenDelta
	}{State: result.State, Deltas: result.TokenDeltas})
	if err != nil {
		t.Fatalf("marshal scanner result: %v", err)
	}
	if !bytes.Contains(encoded, []byte(`"gpt-6-astra"`)) ||
		!bytes.Contains(encoded, []byte(`"model_alias"`)) {
		t.Fatalf("scanner result does not preserve normalized model attribution: %s", encoded)
	}
	if result.State.CurrentModelKey == nil || *result.State.CurrentModelKey != "gpt-6-astra" ||
		result.State.CurrentModelSource != "model_alias" || len(result.TokenDeltas) != 1 ||
		result.TokenDeltas[0].ModelKey == nil || *result.TokenDeltas[0].ModelKey != "gpt-6-astra" {
		t.Fatalf("typed model attribution = %#v, deltas=%#v", result.State, result.TokenDeltas)
	}
	resumed, err := NewTokenScanner(TokenScannerOptions{ChunkBytes: 32}).Scan(
		context.Background(),
		bytes.NewBufferString(tokenLine("2026-07-19T01:00:02Z", 20, 4, 6, 2)+"\n"),
		result.State,
	)
	if err != nil || len(resumed.TokenDeltas) != 1 || resumed.TokenDeltas[0].ModelKey == nil ||
		*resumed.TokenDeltas[0].ModelKey != "gpt-6-astra" || resumed.TokenDeltas[0].ModelSource != "model_alias" {
		t.Fatalf("resumed model attribution = %#v, %v", resumed, err)
	}
}

func TestTokenScannerShrinksPendingBufferAfterOversizedLine(t *testing.T) {
	t.Parallel()

	scanner := NewTokenScanner(TokenScannerOptions{ChunkBytes: 128, MaxLine: 64 * 1024})
	session := scanner.newSession(ScanState{})

	// Feed a 4 KiB line (>> 2*ChunkBytes) followed by a normal short token line.
	oversized := `{"timestamp":"2026-07-19T01:00:00Z","type":"response_item","payload":{"text":"` + strings.Repeat("x", 4096) + `"}}` + "\n"
	normal := tokenLine("2026-07-19T01:00:01Z", 15, 3, 5, 2) + "\n"

	if err := session.feed(context.Background(), []byte(oversized)); err != nil {
		t.Fatalf("feed(oversized) error = %v", err)
	}
	if cap(session.buf) > 2*scanner.chunkBytes {
		t.Fatalf("session.buf capacity after oversized line = %d, want <= %d", cap(session.buf), 2*scanner.chunkBytes)
	}
	if err := session.feed(context.Background(), []byte(normal)); err != nil {
		t.Fatalf("feed(normal) error = %v", err)
	}
	result := session.finish()
	if !result.Complete || result.LinesSeen != 2 || result.TokenEvents != 1 {
		t.Fatalf("unexpected scan result = %+v", result)
	}
	assertTotals(t, result.State.Aggregates, TokenTotals{Input: 15, CachedInput: 3, Output: 5, Reasoning: 2})
}

func TestGPT63ModelSwitchAndResumePreserveDisjointUsage(t *testing.T) {
	t.Parallel()
	// 在换模后、下一笔增量前重启。等待期间重放相同累计值不能重复计费。
	check := func(input, cached, output, reasoning uint16, chunk uint8) bool {
		in, out := int64(input)+1, int64(output)+1
		cache, think := int64(cached)%(in+1), int64(reasoning)%(out+1)
		line := func(at string, n int64) string {
			raw := tokenLine(at, n*in, n*cache, n*out, n*think)
			return strings.Replace(raw, `"input_tokens":`, `"total_tokens":`+intString(n*(in+out))+`,"cache_write_input_tokens":0,"input_tokens":`, 1)
		}
		scan := func(state ScanState, lines ...string) (ScanResult, error) {
			scanner := NewTokenScanner(TokenScannerOptions{ChunkBytes: int(chunk) + 1})
			return scanner.Scan(t.Context(), strings.NewReader(strings.Join(lines, "\n")+"\n"), state)
		}
		before, err := scan(ScanState{},
			`{"type":"turn_context","payload":{"model":"gpt-6.2-astra"}}`,
			line("2026-12-11T23:59:58Z", 1),
			`{"type":"turn_context","payload":{"model":" OpenAI/GPT-6.3-Astra ","effort":"persistent"}}`)
		if err != nil || len(before.TokenDeltas) != 1 {
			return false
		}
		after, err := scan(before.State, line("2026-12-12T00:01:20Z", 1), line("2026-12-12T01:15:30Z", 2),
			`{"type":"turn_context","payload":{"model":"gpt-6.2-astra"}}`, line("2026-12-12T02:15:30Z", 3))
		if err != nil || len(after.TokenDeltas) != 2 || len(after.DailyDeltas) != 1 || after.DailyDeltas[0].Day != "2026-12-12" {
			return false
		}
		for i, d := range append(before.TokenDeltas, after.TokenDeltas...) {
			want := []string{"gpt-6.2-astra", "gpt-6.3-astra", "gpt-6.2-astra"}[i]
			if d.ModelKey == nil || *d.ModelKey != want || d.Tokens != (TokenTotals{Input: in, CachedInput: cache, Output: out - think, Reasoning: think}) {
				return false
			}
		}
		return after.State.Aggregates == (TokenTotals{Input: 3 * in, CachedInput: 3 * cache, Output: 3 * (out - think), Reasoning: 3 * think})
	}
	if err := quick.Check(check, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSpawnedUsageOwnsOnlyPostBirthIncrements(t *testing.T) {
	birth := time.Date(2026, 7, 19, 1, 0, 0, 0, time.UTC)
	check := func(input, output, reasoning uint16, resets bool) bool {
		in, out := int64(input)+1, int64(output)+1
		r := int64(reasoning) % (out + 1)
		line := func(at time.Time, i, o, r int64) string {
			return strings.Replace(tokenLine(at.Format(time.RFC3339Nano), i, 0, o, r), "\"input_tokens\":", "\"total_tokens\":"+strconv.FormatInt(i+o, 10)+",\"input_tokens\":", 1)
		}
		baseline := int64(100000)
		i, o, rs := in, out, r
		if !resets {
			i += baseline
			o += baseline
			rs += baseline
		}
		// An inherited counter is observed one millisecond before birth. An identical
		// post-birth snapshot is replayed once; neither contributes additional usage.
		record := line(birth, i, o, rs)
		content := line(birth.Add(-time.Millisecond), baseline, baseline, baseline) + "\n" + record + "\n" + record + "\n"
		result, err := NewTokenScanner(TokenScannerOptions{SpawnedAtMS: birth.UnixMilli()}).Scan(t.Context(), strings.NewReader(content), ScanState{})
		if err != nil || len(result.TokenDeltas) != 1 {
			return false
		}
		d := result.TokenDeltas[0]
		return d.Tokens.Input == in && d.Tokens.Output == out-r && d.Tokens.Reasoning == r && d.InclusiveReasoning == (r > 0)
	}
	if err := quick.Check(check, nil); err != nil {
		t.Fatal(err)
	}
}

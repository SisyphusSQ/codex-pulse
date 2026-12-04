package lightindex

import (
	"encoding/json"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/throughput"
)

func safeThroughputID(value *string) *string {
	if value == nil || len(*value) == 0 || len(*value) > 128 {
		return nil
	}
	for _, ch := range *value {
		if ch != '-' && ch != '_' && ch != '.' && !(ch >= 'a' && ch <= 'z') && !(ch >= 'A' && ch <= 'Z') && !(ch >= '0' && ch <= '9') {
			return nil
		}
	}
	return value
}

func decodeThroughputLifecycle(timestamp string, raw json.RawMessage, offset int64) (throughput.Event, bool) {
	var header struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &header) != nil {
		return throughput.Event{}, false
	}
	if throughputLifecycleKind(header.Type) == "" {
		return throughput.Event{}, false
	}
	var payload struct {
		TurnID      *string `json:"turn_id"`
		StartedAt   *int64  `json:"started_at"`
		CompletedAt *int64  `json:"completed_at"`
		Duration    *int64  `json:"duration_ms"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return throughput.Event{Kind: "gap", Offset: offset}, true
	}
	return buildThroughputLifecycleEvent(timestamp, header.Type, payload.TurnID, payload.StartedAt, payload.CompletedAt, payload.Duration, offset), true
}

func throughputLifecycleKind(eventType string) string {
	switch eventType {
	case "task_started", "turn_started":
		return "start"
	case "task_complete", "turn_complete":
		return "complete"
	case "turn_aborted":
		return "abort"
	default:
		return ""
	}
}

func buildThroughputLifecycleEvent(
	timestamp string,
	eventType string,
	rawTurnID *string,
	startedAt *int64,
	completedAt *int64,
	duration *int64,
	offset int64,
) throughput.Event {
	kind := throughputLifecycleKind(eventType)
	gap := throughput.Event{Kind: "gap", Offset: offset}
	if kind == "" {
		return gap
	}
	id := safeThroughputID(rawTurnID)
	if kind != "abort" && id == nil || rawTurnID != nil && id == nil {
		return gap
	}
	var at *int64
	source := "log_timestamp"
	if parsed, err := time.Parse(time.RFC3339Nano, timestamp); err == nil && parsed.UnixMilli() >= 0 && parsed.UnixMilli() <= throughput.MaxInteger {
		value := parsed.UnixMilli()
		at = &value
	}
	started := throughputSeconds(startedAt)
	if at == nil {
		source = "source_seconds"
		if kind == "start" {
			at = started
		} else {
			at = throughputSeconds(completedAt)
		}
	}
	if duration != nil && (*duration < 0 || *duration > throughput.MaxInteger) {
		return gap
	}
	return throughput.Event{Kind: kind, Offset: offset, TurnID: id, AtMS: at, TimeSource: source, StartedAtMS: started, DurationMS: duration}
}

func throughputSeconds(value *int64) *int64 {
	if value == nil || *value < 0 || *value > throughput.MaxInteger/1000 {
		return nil
	}
	ms := *value * 1000
	return &ms
}

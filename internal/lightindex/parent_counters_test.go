package lightindex

import (
	"fmt"
	"strings"
	"testing"
)

func TestRetimedForkPrefixAndFirstRequest(t *testing.T) {
	const born = 1000
	event := func(n, last int) string {
		return fmt.Sprintf("{\"timestamp\":\"1970-01-01T00:00:01.500Z\",\"type\":\"event_msg\",\"payload\":{\"type\":\"token_count\",\"info\":{\"total_token_usage\":{\"total_tokens\":%d,\"input_tokens\":%d,\"cached_input_tokens\":0,\"output_tokens\":0,\"reasoning_output_tokens\":0},\"last_token_usage\":{\"total_tokens\":%d,\"input_tokens\":%d,\"cached_input_tokens\":0,\"output_tokens\":0,\"reasoning_output_tokens\":0}}}}\n", n, n, last, last)
	}
	for _, inherited := range []int{10, 4500, 2100000000} {
		evidence := ParentCounters{parentObservation{counterKey{int64(inherited), int64(inherited)}, counterKey{10, 10}}: 500}
		scanner := NewTokenScanner(TokenScannerOptions{SpawnedAtMS: born, ParentCounters: evidence})
		prefix := event(inherited, 10)
		one, err := scanner.Scan(t.Context(), strings.NewReader(prefix), ScanState{})
		if err != nil {
			t.Fatal(err)
		}
		if one.State.Aggregates.Input != 0 || len(one.TokenDeltas) != 1 || one.TokenDeltas[0].Prior.Basis != "matched_parent_prefix" {
			t.Fatalf("prefix %+v", one)
		}
		data := event(inherited+5, 5) + event(inherited+5, 5) + event(inherited+12, 7)
		resumed, err := scanner.Scan(t.Context(), strings.NewReader(data), one.State)
		if err != nil || resumed.State.Aggregates.Input != 12 {
			t.Fatalf("resumed %v %v", resumed.State, err)
		}
		first, err := scanner.Scan(t.Context(), strings.NewReader(event(inherited+5, 5)), ScanState{})
		if err != nil || first.State.Aggregates.Input != 5 {
			t.Fatalf("first %+v err=%v", first, err)
		}
	}
}

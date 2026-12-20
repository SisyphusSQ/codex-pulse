package reportingv1

import (
	"bytes"
	"encoding/json"
	"strconv"
	"testing"
)

func TestEncodeSnapshotBatchesMatchesWire(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000000"
	for _, n := range []int{0, 1, 1000, 1001, 2030} {
		s := SessionSnapshot{Provider: "codex", SessionID: "s", HomeID: "h", Revision: 1, ProjectID: "unknown", SourceKind: "light_index", Title: "A <B> & C"}
		for i := range n {
			s.Contributions = append(s.Contributions, Contribution{ID: Key(strconv.Itoa(i)), CostStatus: "unpriced"})
		}
		parts, err := SplitSnapshot(s)
		if err != nil {
			t.Fatal(err)
		}
		index := 0
		err = EncodeSnapshotBatches(s, func() string { return id }, func(batchID string, body []byte) {
			b := Batch{Version: Version, ID: id, Sessions: []SessionSnapshot{parts[index]}}
			want, e := json.Marshal(b)
			if batchID != id || e != nil || b.Validate() != nil || !bytes.Equal(body, want) {
				t.Fatalf("wire mismatch n=%d part=%d", n, index)
			}
			index++
		})
		if err != nil || index != len(parts) {
			t.Fatalf("n=%d emitted=%d err=%v", n, index, err)
		}
	}
}

func TestEncodeSnapshotBatchesRejectsInvalidLaterID(t *testing.T) {
	s := SessionSnapshot{Provider: "codex", SessionID: "s", HomeID: "h", Revision: 1, ProjectID: "unknown", SourceKind: "light_index"}
	for i := range 1001 {
		s.Contributions = append(s.Contributions, Contribution{ID: Key(strconv.Itoa(i)), CostStatus: "unpriced"})
	}
	n := 0
	err := EncodeSnapshotBatches(s, func() string {
		n++
		if n == 2 {
			return "bad"
		}
		return "00000000-0000-0000-0000-000000000000"
	}, func(_ string, _ []byte) {})
	if err != ErrInvalid {
		t.Fatalf("invalid ID: %v", err)
	}
}

package reportingv1

import (
	"slices"
	"testing"
)

func TestProviderRegistryConsistency(t *testing.T) {
	want := []string{"codex", "cursor", "grok", "dsh", "agy", "opencode"}
	if got := ProviderIDs(); !slices.Equal(got, want) {
		t.Fatalf("ProviderIDs() = %v, want %v", got, want)
	}
	seen := make(map[string]bool, len(Providers))
	for _, spec := range Providers {
		if spec.ID == "" || seen[spec.ID] {
			t.Fatalf("duplicate or empty provider id: %+v", spec)
		}
		seen[spec.ID] = true
		if !ValidProvider(spec.ID) {
			t.Fatalf("ValidProvider(%q) = false", spec.ID)
		}
		if _, ok := LookupProvider(spec.ID); !ok {
			t.Fatalf("LookupProvider(%q) = false", spec.ID)
		}
		if spec.ID != OpenCodeProvider && !AllowedSourceKind(spec.ID, "") {
			t.Fatalf("provider %q must allow empty source_kind", spec.ID)
		}
		if spec.SupportsLifecycleCapsule {
			if spec.CapsuleSourceKind == "" || !AllowedSourceKind(spec.ID, spec.CapsuleSourceKind) {
				t.Fatalf("capsule source kind %q not allowed for %q", spec.CapsuleSourceKind, spec.ID)
			}
			if !SupportsLifecycleCapsuleSource(spec.ID, spec.CapsuleSourceKind) {
				t.Fatalf("SupportsLifecycleCapsuleSource(%q, %q) = false", spec.ID, spec.CapsuleSourceKind)
			}
		} else if SupportsLifecycleCapsule(spec.ID) {
			t.Fatalf("SupportsLifecycleCapsule(%q) = true, want false", spec.ID)
		}
	}
	if ValidProvider("unknown") || SupportsLifecycleCapsule("unknown") || AllowedSourceKind("agy", "dsh_local") || SupportsLifecycleCapsuleSource("codex", "strict_index") {
		t.Fatal("registry accepted invalid provider or source_kind combination")
	}
}

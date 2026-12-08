package sessionmerge

import (
	"testing"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/reporting_dto"
)

func TestOpenCodeUnpricedModelDisagreementKeepsAcceptedSource(t *testing.T) {
	accepted := reporting_dto.SourceSnapshot{ID: "accepted", Snapshot: reportingv1.SessionSnapshot{
		Provider: reportingv1.OpenCodeProvider, Complete: true,
		Contributions: []reportingv1.Contribution{{ID: "same-operation", Model: new("route / alpha"), CostStatus: "unpriced"}},
	}}
	for _, c := range []struct {
		name     string
		model    *string
		conflict bool
	}{
		{name: "different", model: new("route / beta"), conflict: true},
		{name: "same", model: new("route / alpha")},
		{name: "unknown"},
		{name: "empty", model: new("")},
	} {
		t.Run(c.name, func(t *testing.T) {
			incoming := accepted
			incoming.ID = "remote"
			fact := accepted.Snapshot.Contributions[0]
			fact.Model = c.model
			incoming.Snapshot.Contributions = []reportingv1.Contribution{fact}
			decision := DecideSnapshot([]reporting_dto.SourceSnapshot{incoming, accepted}, &accepted)
			if decision.Source.ID != accepted.ID || decision.Conflict != c.conflict {
				t.Fatalf("source=%s conflict=%t, want accepted source with conflict=%t", decision.Source.ID, decision.Conflict, c.conflict)
			}
		})
	}
}

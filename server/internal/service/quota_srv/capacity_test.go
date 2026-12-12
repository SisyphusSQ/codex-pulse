package quota_srv

import (
	"errors"
	"strconv"
	"testing"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	quota_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/quota_dto"
	centerfixture "github.com/SisyphusSQ/codex-pulse/server/internal/testsupport/center"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func TestCapacityRequiresCompletePublishedConsumptionAndAccountScope(t *testing.T) {
	s, reporting, admin, clients := quotaFixture(t)
	now := time.Now().Add(time.Minute).UnixMilli()
	s.now = func() time.Time { return time.UnixMilli(now) }
	const raw = "capacity-account"
	reset := now + 3600000
	start := now - 40*60000
	b := accountFacts(raw)
	ids := []string{}
	snapshot := centerfixture.Snapshot()
	snapshot.CollectedAtMS = now
	snapshot.Contributions = nil
	usage := reportingv1.AccountTokenUsage{Version: 2, Provider: "codex", AccountID: raw, LocalScope: "scope-" + raw, WindowStartAtMS: reset - 300*60000, ResetsAtMS: reset, CollectedAtMS: now}
	for i := range 5 {
		at := start + int64(i)*10*60000
		b.Quotas = append(b.Quotas, quotaFact("capacity-"+strconv.Itoa(i), raw, float64(i*5), at, reset))
		if i == 0 {
			continue
		}
		c := centerfixture.Contribution(2_500_000, at)
		c.Model = new("gpt-6.2-astra")
		c.ID = reportingv1.ContributionID("codex", snapshot.SessionID, c, 0)
		snapshot.Contributions = append(snapshot.Contributions, c)
		ids = append(ids, c.ID)
		usage.Facts = append(usage.Facts, reportingv1.AccountTokenFact{ID: c.ID, SessionID: snapshot.SessionID, ObservedAtMS: at, InputTokens: 2_500_000, ReasoningTokens: new(int64(0)), TotalTokens: 2_500_000})
	}
	b.AccountUsage = []reportingv1.AccountTokenUsage{usage}
	b.CapacityEvidence = []reportingv1.CapacityEvidence{{Provider: "codex", AccountID: raw, LocalScope: "scope-" + raw, PoolID: "codex", Rule: "plus", SourceEpoch: "home-binding-1", HomeID: snapshot.HomeID, FromMS: start, ThroughMS: now, CollectedAtMS: now, FactCount: 4, FactsDigest: reportingv1.CapacityFactsDigest(ids)}}
	sendQuota(t, reporting, clients[0], b)
	q := quota_dto.Query{AccountKey: reportingv1.Key("codex", raw)}
	before, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(before.Windows) != 1 || before.Windows[0].Recent.Tokens.Value != nil {
		t.Fatal("unpublished subtotal trained capacity", before, err)
	}
	centerfixture.SendSnapshot(t, reporting, clients[0], snapshot)
	after, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(after.Windows) != 1 || after.Windows[0].Recent.Tokens.Value == nil || *after.Windows[0].Recent.Tokens.Value != "40000000" {
		t.Fatal("published complete facts did not calibrate actual short window", after, err)
	}
	foundPolicy := false
	for _, m := range after.Windows[0].Models {
		if m.ID == "gpt-6.3-astra" {
			foundPolicy = m.Estimate.Method == "policy_reference" && m.Estimate.Basis != nil && m.Estimate.Basis.BaselineSamples == 4 &&
				m.Estimate.Tokens.Value != nil && *m.Estimate.Tokens.Value == "120000000"
		}
	}
	if after.Windows[0].WindowMinutes != 300 || !foundPolicy {
		t.Fatal("published 6.2 evidence did not reach the 6.3 conditional forecast", after.Windows[0])
	}
	// 第二台设备的相同历史不能让已选设备的端点全部因 epoch 不同而失效。
	sendQuota(t, reporting, clients[1], b)
	centerfixture.SendSnapshot(t, reporting, clients[1], snapshot)
	now++
	sendQuota(t, reporting, clients[0], reportingv1.Batch{Quotas: []reportingv1.QuotaObservation{quotaFact("capacity-current-device", raw, 20, now, reset)}})
	copied, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(copied.Windows) != 1 || copied.Windows[0].Recent.Tokens.Value == nil || *copied.Windows[0].Recent.Tokens.Value != "40000000" {
		t.Fatal("equivalent copied history suppressed selected-device calibration", copied, err)
	}
	foreign := centerfixture.Snapshot()
	foreign.HomeID, foreign.SessionID, foreign.CollectedAtMS = "another-home", "another-session", now
	c := centerfixture.Contribution(1_000_000, start+5*60000)
	c.ID = reportingv1.ContributionID("codex", foreign.SessionID, c, 0)
	foreign.Contributions = []reportingv1.Contribution{c}
	centerfixture.SendSnapshot(t, reporting, clients[0], foreign)
	isolated, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(isolated.Windows) != 1 || isolated.Windows[0].Recent.Tokens.Value == nil || *isolated.Windows[0].Recent.Tokens.Value != "40000000" {
		t.Fatal("another Home changed a scoped capacity estimate", err)
	}
	late := centerfixture.Contribution(500_000, start+5*60000)
	late.Model = new("gpt-6.2-astra")
	late.ID = reportingv1.ContributionID("codex", snapshot.SessionID, late, 0)
	snapshot.Revision++
	snapshot.Contributions = append(snapshot.Contributions, late)
	centerfixture.SendSnapshot(t, reporting, clients[0], snapshot)
	changedPublication, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(changedPublication.Windows) != 1 || changedPublication.Windows[0].Recent.Tokens.Value != nil {
		t.Fatal("late published consumption was hidden by an old proof", err)
	}
	b.AccountUsage[0].Facts = append(b.AccountUsage[0].Facts, reportingv1.AccountTokenFact{ID: late.ID, SessionID: snapshot.SessionID, ObservedAtMS: *late.ObservedAtMS, InputTokens: 500_000, ReasoningTokens: new(int64(0)), TotalTokens: 500_000})
	ids = append(ids, late.ID)
	b.CapacityEvidence[0].FactCount, b.CapacityEvidence[0].FactsDigest = int64(len(ids)), reportingv1.CapacityFactsDigest(ids)
	sendQuota(t, reporting, clients[0], reportingv1.Batch{AccountUsage: b.AccountUsage, CapacityEvidence: b.CapacityEvidence})
	reconciled, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(reconciled.Windows) != 1 || reconciled.Windows[0].Recent.Tokens.Value == nil {
		t.Fatal("updated full proof did not restore capacity", err)
	}
	snapshot.Revision++
	snapshot.Complete = false
	centerfixture.SendSnapshot(t, reporting, clients[0], snapshot)
	partial, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(partial.Windows) != 1 || partial.Windows[0].Recent.Tokens.Value != nil {
		t.Fatal("partial publication trained a capacity estimate", err)
	}
	snapshot.Revision++
	snapshot.Complete = true
	centerfixture.SendSnapshot(t, reporting, clients[0], snapshot)
	// 同一证明重传与第二台设备不能扩大事实范围。
	sendQuota(t, reporting, clients[0], reportingv1.Batch{CapacityEvidence: b.CapacityEvidence})
	q.ClientID = clients[1].ID
	other, err := s.Capacity(t.Context(), admin, q)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range other.Windows {
		if w.Recent.Tokens.Value != nil {
			t.Fatal("foreign device facts leaked")
		}
	}
	if _, err := s.Capacity(t.Context(), clients[0], q); !errors.Is(err, utils.ErrForbidden) {
		t.Fatal("collector queried admin capacity", err)
	}
	q.ClientID = ""
	q.AccountKey = reportingv1.Key("codex", "unknown")
	other, err = s.Capacity(t.Context(), admin, q)
	if err != nil || len(other.Windows) != 0 {
		t.Fatal("account isolation failed", other, err)
	}
	q.AccountKey = reportingv1.Key("codex", raw)
	changed := accountFacts(raw)
	changed.Accounts[0].Plan = new("pro")
	changed.Accounts[0].CollectedAtMS = now
	for _, observation := range b.Quotas {
		observation.ID += "-week"
		observation.WindowKind = "secondary"
		observation.WindowMinutes = new(int64(10080))
		changed.Quotas = append(changed.Quotas, observation)
	}
	sendQuota(t, reporting, clients[0], changed)
	changedPlan, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(changedPlan.Windows) != 1 || changedPlan.Windows[0].Recent.Tokens.Value != nil {
		t.Fatal("old plan proof overrode current account rules", changedPlan, err)
	}
}

func TestCapacityRestrictsUnconfirmedCatalogs(t *testing.T) {
	s, _, admin, _ := quotaFixture(t)
	for _, provider := range []string{"codex", "cursor", "grok", "agy"} {
		out, err := s.Capacity(t.Context(), admin, quota_dto.Query{Provider: provider})
		if err != nil || len(out.Windows) != 1 || len(out.Windows[0].Models) != 0 || out.Windows[0].Recent.Tokens.Value != nil {
			t.Fatal(provider, out, err)
		}
	}
	if _, err := s.Capacity(t.Context(), admin, quota_dto.Query{Provider: "dsh"}); !errors.Is(err, utils.ErrBadParamInput) {
		t.Fatal(err)
	}
}

func TestCapacityDoesNotSpliceObservationEndpointsAcrossSources(t *testing.T) {
	for _, boundary := range []string{"client", "binding", "home"} {
		t.Run(boundary, func(t *testing.T) {
			sameClient := boundary != "client"
			s, reporting, admin, clients := quotaFixture(t)
			now := time.Now().Add(time.Minute).UnixMilli()
			s.now = func() time.Time { return time.UnixMilli(now) }
			const raw = "split-source-account"
			reset := now + 3600000
			start := now - 50*60000
			batches := []reportingv1.Batch{accountFacts(raw), accountFacts(raw)}
			snapshot := centerfixture.Snapshot()
			snapshot.CollectedAtMS, snapshot.Contributions = now, nil
			usage := reportingv1.AccountTokenUsage{Version: 2, Provider: "codex", AccountID: raw, LocalScope: "scope-" + raw, WindowStartAtMS: reset - 300*60000, ResetsAtMS: reset, CollectedAtMS: now}
			ids := []string{}
			for i := range 6 {
				at := start + int64(i)*10*60000
				batches[i%2].Quotas = append(batches[i%2].Quotas, quotaFact("split-"+strconv.Itoa(i), raw, float64(i*5), at, reset))
				if i == 0 {
					continue
				}
				c := centerfixture.Contribution(2_500_000, at)
				c.Model = new("gpt-6.2-sol")
				c.ID = reportingv1.ContributionID("codex", snapshot.SessionID, c, 0)
				snapshot.Contributions = append(snapshot.Contributions, c)
				ids = append(ids, c.ID)
				usage.Facts = append(usage.Facts, reportingv1.AccountTokenFact{ID: c.ID, SessionID: snapshot.SessionID, ObservedAtMS: at, InputTokens: 2_500_000, ReasoningTokens: new(int64(0)), TotalTokens: 2_500_000})
			}
			for i := range batches {
				batches[i].AccountUsage = []reportingv1.AccountTokenUsage{usage}
				batches[i].CapacityEvidence = []reportingv1.CapacityEvidence{{Provider: "codex", AccountID: raw, LocalScope: "scope-" + raw, PoolID: "codex", Rule: "plus", SourceEpoch: "source-" + strconv.Itoa(i), HomeID: snapshot.HomeID, FromMS: start, ThroughMS: now, CollectedAtMS: now, FactCount: int64(len(ids)), FactsDigest: reportingv1.CapacityFactsDigest(ids)}}
				if boundary == "home" {
					batches[i].CapacityEvidence[0].SourceEpoch = "same-opaque-epoch"
					if i == 1 {
						batches[i].CapacityEvidence[0].HomeID = "another-home"
					}
				}
				client := clients[i]
				if sameClient {
					client = clients[0]
				}
				sendQuota(t, reporting, client, batches[i])
			}
			centerfixture.SendSnapshot(t, reporting, clients[0], snapshot)
			if boundary == "home" {
				snapshot.HomeID = "another-home"
				centerfixture.SendSnapshot(t, reporting, clients[0], snapshot)
			}
			out, err := s.Capacity(t.Context(), admin, quota_dto.Query{AccountKey: reportingv1.Key("codex", raw)})
			if err != nil || len(out.Windows) != 1 || out.Windows[0].Recent.Tokens.Value != nil {
				t.Fatal("cross-source endpoints formed a calibration interval", out, err)
			}
		})
	}
}

func TestAGYCapacityUsesCurrentCatalogAndConfirmedWholeAccountFacts(t *testing.T) {
	s, reporting, admin, clients := quotaFixture(t)
	now := time.Now().Add(time.Minute).UnixMilli()
	s.now = func() time.Time { return time.UnixMilli(now) }
	const raw = "agy-capacity-account"
	start, reset := now-40*60000, now+3600000
	b := accountFacts(raw)
	b.Accounts[0].Provider = "agy"
	b.Bindings[0].Provider = "agy"
	snapshot := centerfixture.Snapshot()
	snapshot.Provider = "agy"
	snapshot.SourceKind = "agy_local"
	snapshot.CollectedAtMS = now
	snapshot.Contributions = nil
	model := reportingv1.CapacityModel{ID: "gemini-4-carbon", Name: "Gemini 4 Carbon"}
	usage := reportingv1.AccountTokenUsage{Version: 0, Provider: "agy", AccountID: raw, LocalScope: "scope-" + raw, WindowStartAtMS: reset - 10080*60000, ResetsAtMS: reset, CollectedAtMS: now}
	ids := []string{}
	for i := range 5 {
		at := start + int64(i)*10*60000
		model.Observations = append(model.Observations, reportingv1.CapacityModelObservation{AtMS: at, UsedPercent: new(float64(i * 5)), ResetMS: reset})
		if i == 0 {
			continue
		}
		c := centerfixture.Contribution(2_500_000, at)
		c.Model = new(model.ID)
		c.ID = reportingv1.ContributionID("agy", snapshot.SessionID, c, 0)
		snapshot.Contributions = append(snapshot.Contributions, c)
		ids = append(ids, c.ID)
		usage.Facts = append(usage.Facts, reportingv1.AccountTokenFact{ID: c.ID, SessionID: snapshot.SessionID, ObservedAtMS: at, InputTokens: 2_500_000, TotalTokens: 2_500_000, ReasoningTokens: new(int64(0))})
	}
	b.AccountUsage = []reportingv1.AccountTokenUsage{usage}
	b.CapacityEvidence = []reportingv1.CapacityEvidence{{Provider: "agy", AccountID: raw, LocalScope: "scope-" + raw, PoolID: "agy.account", Rule: "plus", SourceEpoch: "agy-epoch", HomeID: snapshot.HomeID, FromMS: start, ThroughMS: now, CollectedAtMS: now, FactCount: 4, FactsDigest: reportingv1.CapacityFactsDigest(ids), Models: []reportingv1.CapacityModel{model}}}
	sendQuota(t, reporting, clients[0], b)
	q := quota_dto.Query{Provider: "agy", AccountKey: reportingv1.Key("agy", raw)}
	before, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(before.Windows) != 1 || before.Windows[0].Models[0].Estimate.FullTokens.Value != nil {
		t.Fatal("unpublished AGY consumption trained", before, err)
	}
	centerfixture.SendSnapshot(t, reporting, clients[0], snapshot)
	after, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(after.Windows) != 1 || len(after.Windows[0].Models) != 1 {
		t.Fatal(after, err)
	}
	m := after.Windows[0].Models[0]
	if m.ID != model.ID || m.Estimate.FullTokens.Value == nil || *m.Estimate.FullTokens.Value != "50000000" || m.Estimate.Method != "model_calibration" {
		t.Fatal(m)
	}
	// 滚动裁剪改变声明起点和opaque epoch，不得让同一来源的新旧重叠证明互相破坏。
	updated := b.CapacityEvidence[0]
	updated.FromMS++
	updated.SourceEpoch = "agy-retained-range-next"
	sendQuota(t, reporting, clients[0], reportingv1.Batch{CapacityEvidence: []reportingv1.CapacityEvidence{updated}})
	retained, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(retained.Windows) != 1 || retained.Windows[0].Models[0].Estimate.FullTokens.Value == nil || *retained.Windows[0].Models[0].Estimate.FullTokens.Value != "50000000" {
		t.Fatal("overlapping retained AGY proofs suppressed calibration", retained, err)
	}
	q.ClientID = clients[1].ID
	isolated, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(isolated.Windows) != 0 {
		t.Fatal("another device inherited the catalog", isolated, err)
	}
	q.ClientID = ""
	q.AccountKey = reportingv1.Key("agy", "another-account")
	isolated, err = s.Capacity(t.Context(), admin, q)
	if err != nil || len(isolated.Windows) != 0 {
		t.Fatal("another account inherited prediction", isolated, err)
	}
}

func TestAGYCurrentCatalogDoesNotRequireConsumptionCompleteness(t *testing.T) {
	s, receiver, admin, clients := quotaFixture(t)
	now := time.Now().UnixMilli()
	s.now = func() time.Time { return time.UnixMilli(now) }
	const raw = "agy-catalog-only-account"
	b := accountFacts(raw)
	b.Accounts[0].Provider = "agy"
	b.Bindings[0].Provider = "agy"
	models := []reportingv1.CapacityModel{{ID: "gemini-4-neon-xhigh", Name: "Gemini 4 Neon (XHigh)", Observations: []reportingv1.CapacityModelObservation{{AtMS: now, UsedPercent: new(40.0), ResetMS: now + 3600000}}}, {ID: "claude-opus-5-5-high", Name: "Claude Opus 5.5 (High)", Observations: []reportingv1.CapacityModelObservation{{AtMS: now, UsedPercent: new(20.0), ResetMS: now + 3600000}}}}
	b.CapacityEvidence = []reportingv1.CapacityEvidence{{Provider: "agy", AccountID: raw, LocalScope: "scope-" + raw, PoolID: "agy.account", Rule: "plus", SourceEpoch: "catalog", HomeID: "real-home-scope", FromMS: now, ThroughMS: now, CollectedAtMS: now, FactsDigest: reportingv1.CapacityFactsDigest(nil), Models: models}}
	sendQuota(t, receiver, clients[0], b)
	q := quota_dto.Query{Provider: "agy", AccountKey: reportingv1.Key("agy", raw)}
	result, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(result.Windows) != 2 {
		t.Fatal(result, err)
	}
	for _, w := range result.Windows {
		if w.Reason != "data_incomplete" || w.Evidence.Intervals != 0 || len(w.Models) != 1 || w.Models[0].Estimate.FullTokens.Value != nil {
			t.Fatal("catalog fabricated calibrated consumption", w)
		}
	}
	q.ClientID = clients[1].ID
	isolated, err := s.Capacity(t.Context(), admin, q)
	if err != nil || len(isolated.Windows) != 0 {
		t.Fatal("catalog crossed collector scope", isolated, err)
	}
}

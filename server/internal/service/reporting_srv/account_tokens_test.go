package reporting_srv

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	centerfixture "github.com/SisyphusSQ/codex-pulse/server/internal/testsupport/center"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

const accountTokensNow int64 = 1_790_000_000_000

func tokenBatch(count int, account string) reportingv1.Batch {
	u := reportingv1.AccountTokenUsage{
		Provider: "codex", AccountID: account, LocalScope: "scope-" + account,
		WindowStartAtMS: accountTokensNow - 10080*60000 + 3600000,
		ResetsAtMS:      accountTokensNow + 3600000, CollectedAtMS: accountTokensNow,
		Facts: []reportingv1.AccountTokenFact{},
	}
	b := reportingv1.Batch{
		Version: 1, ID: uuid.New().String(),
		Bindings:     []reportingv1.AccountBinding{{Provider: "codex", LocalScope: u.LocalScope, AccountID: account, ConfirmedAtMS: accountTokensNow}},
		AccountUsage: []reportingv1.AccountTokenUsage{u},
	}
	for start := 0; start < count; start += 367 {
		packet := u
		packet.Facts = make([]reportingv1.AccountTokenFact, 0, 367)
		for i := start; i < min(start+367, count); i++ {
			f := reportingv1.AccountTokenFact{SessionID: fmt.Sprintf("session-%d", i/367), ObservedAtMS: accountTokensNow - 10000 + int64(i), InputTokens: 10, ReasoningTokens: new(int64(0)), TotalTokens: 10}
			f.ID = reportingv1.ContributionID("codex", f.SessionID, f.Contribution(), 0)
			packet.Facts = append(packet.Facts, f)
		}
		b.AccountUsage = append(b.AccountUsage, packet)
	}
	return b
}

func tokenCounts(t *testing.T, db *gorm.DB, facts, sources, periods, batches int64) {
	t.Helper()
	for _, check := range []struct {
		model any
		want  int64
	}{{&reporting_do.AccountTokenFact{}, facts}, {&reporting_do.AccountTokenSource{}, sources}, {&reporting_do.AccountTokenPeriod{}, periods}, {&reporting_do.Batch{}, batches}} {
		var got int64
		if err := db.Model(check.model).Count(&got).Error; err != nil || got != check.want {
			t.Fatalf("%T count = %d, want %d: %v", check.model, got, check.want, err)
		}
	}
}

func TestAccountTokensLargeBatchBoundedQueriesReplayAndCopies(t *testing.T) {
	s, db, clients := reportingFixture(t)
	s.now = func() time.Time { return time.UnixMilli(accountTokensNow) }
	b := tokenBatch(5132, "a")
	queries := 0
	// 数据库往返即使只有 5ms，逐事实执行也会耗尽预算；分块处理应保持固定查询规模。
	latency := func(tx *gorm.DB) {
		queries++
		select {
		case <-time.After(5 * time.Millisecond):
		case <-tx.Statement.Context.Done():
			_ = tx.AddError(tx.Statement.Context.Err())
		}
	}
	if err := db.Callback().Create().Before("gorm:create").Register("test:latency", latency); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Before("gorm:query").Register("test:latency", latency); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	first, err := s.Accept(ctx, clients[0], b)
	if err != nil {
		t.Fatal("large batch did not fit request budget:", err)
	}
	if queries > 40 {
		t.Fatalf("large batch used %d queries; expected at most 40", queries)
	}
	t.Logf("5132 facts accepted with %d create/read operations", queries)
	tokenCounts(t, db, 5132, 5132, 1, 1)
	s.now = func() time.Time { return time.UnixMilli(accountTokensNow + 1000) }
	replay, err := s.Accept(t.Context(), clients[0], b)
	if err != nil || replay != first {
		t.Fatal("replay changed receipt:", err)
	}
	b.ID = uuid.New().String()
	if _, err := s.Accept(t.Context(), clients[1], b); err != nil {
		t.Fatal("device copy failed:", err)
	}
	tokenCounts(t, db, 5132, 10264, 2, 2)
}

func TestAccountTokensLateConflictRollsBackAllChunks(t *testing.T) {
	s, db, clients := reportingFixture(t)
	s.now = func() time.Time { return time.UnixMilli(accountTokensNow) }
	b := tokenBatch(2132, "a")
	var facts []reportingv1.AccountTokenFact
	for _, u := range b.AccountUsage {
		facts = append(facts, u.Facts...)
	}
	slices.SortFunc(facts, func(a, b reportingv1.AccountTokenFact) int { return strings.Compare(a.ID, b.ID) })
	seed := b
	seed.AccountUsage = slices.Clone(b.AccountUsage[:1])
	seed.AccountUsage[0].Facts = facts[len(facts)-1:]
	if _, err := s.Accept(t.Context(), clients[0], seed); err != nil {
		t.Fatal(err)
	}
	// 全局排序的最后一条事实已属于账号 a，冲突之前插入的两千余条也必须回滚。
	bad := tokenBatch(2132, "b")
	if _, err := s.Accept(t.Context(), clients[1], bad); !errors.Is(err, utils.ErrConflict) {
		t.Fatal("account reassignment was not rejected:", err)
	}
	tokenCounts(t, db, 1, 1, 1, 1)
	var bindings int64
	if err := db.Model(&reporting_do.AccountBinding{}).Count(&bindings).Error; err != nil || bindings != 1 {
		t.Fatal("conflicting batch leaked binding:", bindings, err)
	}
}

func TestAccountTokensPeriodsKeepLatestAndBindingCacheChecksIdentity(t *testing.T) {
	s, db, clients := reportingFixture(t)
	s.now = func() time.Time { return time.UnixMilli(accountTokensNow + 1000) }
	b := tokenBatch(0, "a")
	latest := b.AccountUsage[0]
	latest.CollectedAtMS += 500
	b.AccountUsage = append([]reportingv1.AccountTokenUsage{latest}, b.AccountUsage...)
	if _, err := s.Accept(t.Context(), clients[0], b); err != nil {
		t.Fatal(err)
	}
	var period reporting_do.AccountTokenPeriod
	if err := db.First(&period).Error; err != nil || period.CollectedAtMS != latest.CollectedAtMS {
		t.Fatal("period timestamp regressed:", period.CollectedAtMS, err)
	}
	// 同一 scope 后面的不同 account ID 仍须核对绑定，不能复用前一账号的缓存。
	b.ID = uuid.New().String()
	b.AccountUsage[1].AccountID = "b"
	if _, err := s.Accept(t.Context(), clients[0], b); !errors.Is(err, utils.ErrConflict) {
		t.Fatal("binding cache accepted mismatched identity:", err)
	}
	tokenCounts(t, db, 0, 0, 1, 1)
}

func TestAccountTokensSourceFailureAndCancellationRollBack(t *testing.T) {
	for _, cancelRequest := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel=%t", cancelRequest), func(t *testing.T) {
			s, db, clients := reportingFixture(t)
			s.now = func() time.Time { return time.UnixMilli(accountTokensNow) }
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			writes := 0
			failure := errors.New("source write failed")
			if err := db.Callback().Create().Before("gorm:create").Register("test:fail-source", func(tx *gorm.DB) {
				if tx.Statement.Table != "pulse_account_token_sources" {
					return
				}
				writes++
				if writes == 2 {
					if cancelRequest {
						cancel()
					} else {
						_ = tx.AddError(failure)
					}
				}
			}); err != nil {
				t.Fatal(err)
			}
			_, err := s.Accept(ctx, clients[0], tokenBatch(2132, "a"))
			want := failure
			if cancelRequest {
				want = context.Canceled
			}
			if !errors.Is(err, want) {
				t.Fatal("write failure/cancellation was not returned:", err)
			}
			tokenCounts(t, db, 0, 0, 0, 0)
		})
	}
}

func TestCodexReasoningCorrectionRetainsAccountSourcesOnLegacyReplay(t *testing.T) {
	s, db, clients := reportingFixture(t)
	s.now = func() time.Time { return time.UnixMilli(accountTokensNow) }
	legacy := tokenBatch(1, "a")
	fact := &legacy.AccountUsage[1].Facts[0]
	fact.OutputTokens, fact.ReasoningTokens, fact.TotalTokens = 7, new(int64(3)), 20
	fact.ID = reportingv1.ContributionID("codex", fact.SessionID, fact.Contribution(), 0)
	accept := func(client int, b reportingv1.Batch) {
		t.Helper()
		b.ID = uuid.New().String()
		if _, err := s.Accept(t.Context(), clients[client], b); err != nil {
			t.Fatal(err)
		}
	}
	accept(0, legacy)
	accept(1, legacy)
	corrected := *fact
	corrected.OutputTokens, corrected.TotalTokens, corrected.CodexInclusiveOrdinal = 4, 17, new(int64)
	updated := legacy
	updated.AccountUsage = slices.Clone(legacy.AccountUsage)
	updated.AccountUsage[1].Facts = []reportingv1.AccountTokenFact{corrected}
	accept(1, updated)
	accept(0, legacy)
	accept(0, updated)
	tokenCounts(t, db, 1, 2, 2, 5)
	var account reporting_do.AccountTokenFact
	if err := db.First(&account).Error; err != nil || account.ID != corrected.ID || account.TotalTokens != 17 {
		t.Fatalf("corrected fact: %+v, %v", account, err)
	}
	var audit []reporting_do.CodexUsageCorrection
	if err := db.Find(&audit).Error; err != nil || len(audit) != 1 || audit[0].OldTotal != 20 || audit[0].NewTotal != 17 {
		t.Fatalf("audit: %+v, %v", audit, err)
	}
}

func TestFrozenSessionCorrectionUpdatesExistingAccountAndAcceptsLateCopy(t *testing.T) {
	s, db, clients := reportingFixture(t)
	s.now = func() time.Time { return time.UnixMilli(accountTokensNow).Add(9 * 24 * time.Hour) }
	b := tokenBatch(1, "a")
	f := &b.AccountUsage[1].Facts[0]
	f.OutputTokens = 9
	f.ReasoningTokens = new(int64(4))
	f.TotalTokens = 23
	f.ID = reportingv1.ContributionID("codex", f.SessionID, f.Contribution(), 0)
	if _, err := s.Accept(t.Context(), clients[0], b); err != nil {
		t.Fatal(err)
	}
	snap := centerfixture.Snapshot()
	snap.SessionID = f.SessionID
	snap.CollectedAtMS = accountTokensNow
	snap.Contributions = []reportingv1.Contribution{f.Contribution()}
	centerfixture.SendSnapshot(t, s, clients[0], snap)
	old := snap
	fixed := snap.Contributions[0]
	fixed.OutputTokens = new(int64(5))
	fixed.TotalTokens = new(int64(19))
	fixed.CodexInclusiveOrdinal = new(int64)
	snap.Contributions = []reportingv1.Contribution{fixed}
	snap.CodexUsageVersion = 1
	snap.Revision++
	centerfixture.SendSnapshot(t, s, clients[0], snap)
	old.Revision = 3
	centerfixture.SendSnapshot(t, s, clients[0], old)
	b.ID = uuid.New().String()
	if _, err := s.Accept(t.Context(), clients[1], b); err != nil {
		t.Fatal(err)
	}
	_, total := readSession(t, db)
	var account reporting_do.AccountTokenFact
	if err := db.First(&account).Error; err != nil || account.TotalTokens != 19 || total != 19 {
		t.Fatalf("projection %d, account %d: %v", total, account.TotalTokens, err)
	}
	var sources int64
	if err := db.Model(&reporting_do.AccountTokenSource{}).Where("fact_id=?", f.ID).Count(&sources).Error; err != nil || sources != 2 {
		t.Fatalf("sources=%d: %v", sources, err)
	}
}

func TestOwnedUsageAfterFrozenReasoningCorrectionAndLegacyReplay(t *testing.T) {
	s, db, clients := reportingFixture(t)
	s.now = func() time.Time { return time.UnixMilli(accountTokensNow).Add(9 * 24 * time.Hour) }
	b := tokenBatch(1, "a")
	f := &b.AccountUsage[1].Facts[0]
	f.OutputTokens, f.ReasoningTokens, f.TotalTokens = 9, new(int64(4)), 23
	f.ID = reportingv1.ContributionID("codex", f.SessionID, f.Contribution(), 0)
	if _, err := s.Accept(t.Context(), clients[0], b); err != nil {
		t.Fatal(err)
	}
	snap := centerfixture.Snapshot()
	snap.SessionID = f.SessionID
	snap.SessionRole = "subagent"
	snap.ParentSessionKey = reportingv1.Key("codex", "parent")
	snap.CollectedAtMS = accountTokensNow
	c := f.Contribution()
	c.OutputTokens, c.TotalTokens, c.CodexInclusiveOrdinal = new(int64(5)), new(int64(19)), new(int64)
	snap.CodexUsageVersion = 1
	snap.Contributions = []reportingv1.Contribution{c}
	centerfixture.SendSnapshot(t, s, clients[0], snap)
	owned := c
	owned.CodexInclusiveOrdinal = nil
	owned.InputTokens, owned.CachedTokens, owned.OutputTokens, owned.ReasoningTokens, owned.TotalTokens = new(int64), new(int64), new(int64), new(int64), new(int64)
	owned.CodexOwnership = &reportingv1.CodexOwnership{Input: *c.InputTokens, Cached: *c.CachedTokens, Output: 5, Reasoning: 4, Inclusive: true, Basis: "matched_parent_prefix"}
	snap.Revision++
	snap.Contributions = []reportingv1.Contribution{owned}
	centerfixture.SendSnapshot(t, s, clients[0], snap)
	snap.Revision++
	snap.Contributions = []reportingv1.Contribution{c}
	centerfixture.SendSnapshot(t, s, clients[0], snap)
	b.ID = uuid.New().String()
	if _, err := s.Accept(t.Context(), clients[1], b); err != nil {
		t.Fatal(err)
	}
	_, total := readSession(t, db)
	var fact reporting_do.AccountTokenFact
	if err := db.First(&fact).Error; err != nil || total != 0 || fact.TotalTokens != 0 || fact.ID != f.ID {
		t.Fatalf("replayed session=%d account=%+v err=%v", total, fact, err)
	}
	var audit reporting_do.CodexUsageCorrection
	if err := db.First(&audit).Error; err != nil || audit.OldTotal != 23 || audit.NewTotal != 19 || audit.Effective() != 0 || audit.OwnedBasis != "matched_parent_prefix" {
		t.Fatalf("ledger %+v err=%v", audit, err)
	}
}

func TestMainSessionPageCorrectionRestoresHourAndSurvivesReplay(t *testing.T) {
	for _, age := range []time.Duration{time.Hour, 9 * 24 * time.Hour} {
		t.Run(age.String(), func(t *testing.T) {
			svc, db, clients := reportingFixture(t)
			svc.now = func() time.Time { return time.UnixMilli(accountTokensNow).Add(age) }
			accounts := tokenBatch(1, "a")
			f := &accounts.AccountUsage[1].Facts[0]
			f.SessionID = "session"
			f.InputTokens = 1748853937
			f.CachedTokens = 1745694976
			f.ReasoningTokens = new(int64(121883))
			// Legacy output is disjoint in v0.21.5, while its wire identity also
			// preserves the inclusive output of still older clients.
			f.OutputTokens = 717422 - *f.ReasoningTokens
			f.TotalTokens = 1749571359
			f.CodexInclusiveOrdinal = new(int64)
			f.ID = reportingv1.ContributionID("codex", f.SessionID, f.Contribution(), 0)
			if _, err := svc.Accept(t.Context(), clients[0], accounts); err != nil {
				t.Fatal(err)
			}
			old := centerfixture.Snapshot()
			old.CodexUsageVersion = 1
			old.CollectedAtMS = accountTokensNow
			first := f.Contribution()
			later := centerfixture.Contribution(1137825, f.ObservedAtMS+1)
			old.Contributions = []reportingv1.Contribution{first, later}
			centerfixture.SendSnapshot(t, svc, clients[0], old)
			fixed := old
			fixed.Revision++
			if age > 7*24*time.Hour {
				fixed.SessionRole = "fork"
			}
			corrected := first
			corrected.CodexOwnership = &reportingv1.CodexOwnership{Basis: reportingv1.RolloutPageBasis, Input: f.InputTokens, Cached: f.CachedTokens, Output: f.OutputTokens, Reasoning: *f.ReasoningTokens, Inclusive: true}
			corrected.InputTokens, corrected.CachedTokens = new(int64(278902)), new(int64(278528))
			corrected.OutputTokens, corrected.ReasoningTokens, corrected.TotalTokens = new(int64(58)), new(int64(51)), new(int64(279011))
			fixed.Contributions = []reportingv1.Contribution{centerfixture.Contribution(59205011, f.ObservedAtMS-1), corrected, later}
			// An independent provider and session already accounts for the rest of the fixed range.
			other := centerfixture.Snapshot()
			other.Provider = "dsh"
			other.SourceKind = "dsh_local"
			other.SessionID = "other"
			other.Contributions = []reportingv1.Contribution{centerfixture.Contribution(218408256, f.ObservedAtMS)}
			other.Contributions[0].ID = reportingv1.ContributionID(other.Provider, other.SessionID, other.Contributions[0], 0)
			centerfixture.SendSnapshot(t, svc, clients[0], other)
			old.Revision = fixed.Revision + 1
			for _, s := range []reportingv1.SessionSnapshot{fixed, fixed, old} {
				centerfixture.SendSnapshot(t, svc, clients[0], s)
				_, got := readSession(t, db)
				if got != 279030103 {
					t.Fatalf("published %d", got)
				}
			}
			accounts.ID = uuid.New().String()
			if _, err := svc.Accept(t.Context(), clients[1], accounts); err != nil {
				t.Fatal(err)
			}
			if fixed.SessionRole != "" {
				var count int64
				if err := db.Model(&reporting_do.SessionCapsule{}).Where("session_role=?", fixed.SessionRole).Count(&count).Error; err != nil || count != 2 {
					t.Fatalf("source and canonical fork badges: %d %v", count, err)
				}
			}
			var account reporting_do.AccountTokenFact
			var audit reporting_do.CodexUsageCorrection
			if err := db.First(&account, "id=?", f.ID).Error; err != nil || account.TotalTokens != 279011 {
				t.Fatalf("account tokens %d: %v", account.TotalTokens, err)
			}
			if err := db.First(&audit, "id=?", f.ID).Error; err != nil || audit.Effective() != 279011 || audit.OwnedBasis != reportingv1.RolloutPageBasis {
				t.Fatalf("audit %+v: %v", audit, err)
			}
		})
	}
}

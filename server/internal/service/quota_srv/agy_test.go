package quota_srv

import (
	"net/url"
	"testing"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	quota_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/quota_dto"
)

func TestAGYMultiPoolMultiDeviceQuotaAndPaceQueries(t *testing.T) {
	s, reporting, admin, clients := quotaFixture(t)

	// Query parser accepts provider=agy.
	values, _ := url.ParseQuery("provider=agy&view=summary")
	parsed, err := ParseQuery(values)
	if err != nil || parsed.Provider != "agy" || parsed.View != "summary" {
		t.Fatalf("ParseQuery rejected provider=agy: %+v err=%v", parsed, err)
	}

	scopeA := reportingv1.Key("agy-account", "user-a")
	scopeB := reportingv1.Key("agy-account", "user-b")
	reset5h := quotaNow + 2*3600000
	resetWeekly := quotaNow + 4*86400000

	// Device 0 and Device 1 report Account A across multiple pools (agy.gemini, agy.argon, agy.carbon, agy.claude_gpt).
	for i, client := range clients[:2] {
		localScope := reportingv1.Key("agy-scope", client.ID, scopeA)
		at := quotaNow - int64(2-i)*60000
		sendQuota(t, reporting, client, reportingv1.Batch{
			Accounts: []reportingv1.Account{{
				Provider:      "agy",
				ID:            scopeA,
				Plan:          new("Google AI Ultra 20×"),
				CollectedAtMS: at,
			}},
			Bindings: []reportingv1.AccountBinding{{
				Provider:      "agy",
				LocalScope:    localScope,
				AccountID:     scopeA,
				ConfirmedAtMS: quotaNow - 3600000,
			}},
			Quotas: []reportingv1.QuotaObservation{
				{
					Provider: "agy", ID: reportingv1.Key("q", client.ID, "gemini-5h"),
					AccountID: new(scopeA), LocalScope: localScope, LimitID: "agy.gemini", WindowKind: "primary",
					WindowMinutes: new(int64(300)), WindowStartAtMS: new(reset5h - 300*60000), ResetsAtMS: new(reset5h),
					ObservedAtMS: at, UsedPercent: new(float64(30 + i*10)), Validity: "accepted", Source: "agy_ls_rpc", HistoryOrigin: "confirmed",
				},
				{
					Provider: "agy", ID: reportingv1.Key("q", client.ID, "gemini-wk"),
					AccountID: new(scopeA), LocalScope: localScope, LimitID: "agy.gemini", WindowKind: "secondary",
					WindowMinutes: new(int64(10080)), WindowStartAtMS: new(resetWeekly - 10080*60000), ResetsAtMS: new(resetWeekly),
					ObservedAtMS: at, UsedPercent: new(float64(12)), Validity: "accepted", Source: "agy_ls_rpc", HistoryOrigin: "confirmed",
				},
				{
					Provider: "agy", ID: reportingv1.Key("q", client.ID, "claude-5h"),
					AccountID: new(scopeA), LocalScope: localScope, LimitID: "agy.claude_gpt", WindowKind: "primary",
					WindowMinutes: new(int64(300)), WindowStartAtMS: new(reset5h - 300*60000), ResetsAtMS: new(reset5h),
					ObservedAtMS: at, UsedPercent: new(float64(50)), Validity: "accepted", Source: "agy_ls_rpc", HistoryOrigin: "confirmed",
				},
			},
		})
	}

	// Device 2 reports Account B (Pro with independent argon/carbon pools) + a Codex window to verify isolation.
	localScopeB := reportingv1.Key("agy-scope", clients[2].ID, scopeB)
	sendQuota(t, reporting, clients[2], reportingv1.Batch{
		Accounts: []reportingv1.Account{{
			Provider:      "agy",
			ID:            scopeB,
			Plan:          new("Google AI Pro"),
			CollectedAtMS: quotaNow - 30000,
		}},
		Bindings: []reportingv1.AccountBinding{{
			Provider:      "agy",
			LocalScope:    localScopeB,
			AccountID:     scopeB,
			ConfirmedAtMS: quotaNow - 30000,
		}},
		Quotas: []reportingv1.QuotaObservation{
			{
				Provider: "agy", ID: reportingv1.Key("q", clients[2].ID, "argon-5h"),
				AccountID: new(scopeB), LocalScope: localScopeB, LimitID: "agy.argon", WindowKind: "primary",
				WindowMinutes: new(int64(300)), WindowStartAtMS: new(reset5h - 300*60000), ResetsAtMS: new(reset5h),
				ObservedAtMS: quotaNow - 30000, UsedPercent: new(float64(15)), Validity: "accepted", Source: "agy_ls_rpc", HistoryOrigin: "confirmed",
			},
			{
				Provider: "agy", ID: reportingv1.Key("q", clients[2].ID, "carbon-5h"),
				AccountID: new(scopeB), LocalScope: localScopeB, LimitID: "agy.carbon", WindowKind: "primary",
				WindowMinutes: new(int64(300)), WindowStartAtMS: new(reset5h - 300*60000), ResetsAtMS: new(reset5h),
				ObservedAtMS: quotaNow - 30000, UsedPercent: new(float64(25)), Validity: "accepted", Source: "agy_ls_rpc", HistoryOrigin: "confirmed",
			},
		},
	})
	codexBatch := accountFacts("codex-a")
	codexBatch.Quotas = []reportingv1.QuotaObservation{quotaFact("codex-q", "codex-a", 10, quotaNow-10000, reset5h)}
	sendQuota(t, reporting, clients[0], codexBatch)

	// Query provider=agy: must return 5 distinct account×pool×window entries (3 for A + 2 for B), never summed across devices, never leaking Codex.
	allAGY := readQuota(t, s, admin, quota_dto.Query{Provider: "agy"})
	if len(allAGY.Accounts) != 2 || len(allAGY.Windows) != 5 {
		t.Fatalf("expected 2 AGY accounts and 5 pool windows, got accounts=%d windows=%d", len(allAGY.Accounts), len(allAGY.Windows))
	}
	for _, a := range allAGY.Accounts {
		if a.Provider != "agy" || a.Email != nil {
			t.Fatalf("AGY account leaked non-AGY or email: %+v", a)
		}
	}
	foundGeminiPrimary := false
	for _, w := range allAGY.Windows {
		if w.Provider != "agy" {
			t.Fatalf("non-AGY window leaked: %+v", w)
		}
		if w.LimitID == "agy.gemini" && w.WindowKind == "primary" {
			foundGeminiPrimary = true
			// Latest observation (Device 1 at quotaNow-60s) is 40%, NOT 30+40=70%!
			if w.Current.UsedPercent == nil || *w.Current.UsedPercent != 40 || len(w.Observations) != 2 {
				t.Fatalf("AGY multi-device observations summed or lost: used=%v obs=%d", w.Current.UsedPercent, len(w.Observations))
			}
		}
	}
	if !foundGeminiPrimary {
		t.Fatal("missing agy.gemini primary window")
	}

	// Filter by device 0: must see only Device 0's 30% observation (per-device preservation).
	dev0 := readQuota(t, s, admin, quota_dto.Query{Provider: "agy", ClientID: clients[0].ID})
	if len(dev0.Windows) != 3 {
		t.Fatalf("expected 3 AGY windows for device 0, got %d", len(dev0.Windows))
	}
	for _, w := range dev0.Windows {
		if w.LimitID == "agy.gemini" && w.WindowKind == "primary" {
			if w.Current.UsedPercent == nil || *w.Current.UsedPercent != 30 {
				t.Fatalf("expected device 0 used_percent=30, got %v", w.Current.UsedPercent)
			}
		}
	}

	// Filter by Account B: must see only argon + carbon pools.
	accB := readQuota(t, s, admin, quota_dto.Query{Provider: "agy", AccountKey: reportingv1.Key("agy", scopeB)})
	if len(accB.Windows) != 2 {
		t.Fatalf("expected 2 pools for Account B, got %d", len(accB.Windows))
	}

	// Pace endpoint works for provider=agy.
	pace, err := s.Pace(t.Context(), admin, quota_dto.Query{Provider: "agy"})
	if err != nil || len(pace.Windows) != 5 {
		t.Fatalf("AGY pace query failed: windows=%d err=%v", len(pace.Windows), err)
	}
}

func TestAGYWeeklyResetRecoverySummaryAndDetail(t *testing.T) {
	s, reporting, admin, clients := quotaFixture(t)
	account := reportingv1.Key("agy-account", "recovery")
	scope := reportingv1.Key("agy-scope", account)
	const minute = int64(60000)
	const original = quotaNow + 2*86400000
	const jump = quotaNow + 7*86400000 - 30*minute
	fact := func(id string, ago, reset int64, used float64) reportingv1.QuotaObservation {
		return reportingv1.QuotaObservation{
			Provider: "agy", ID: reportingv1.Key("q", id), AccountID: &account, LocalScope: scope,
			LimitID: "agy.gemini", WindowKind: "secondary", WindowMinutes: new(int64(10080)),
			WindowStartAtMS: new(reset - 10080*minute), ResetsAtMS: &reset, ObservedAtMS: quotaNow - ago*minute,
			UsedPercent: &used, Validity: "accepted", Source: "agy_ls_rpc", HistoryOrigin: "confirmed",
		}
	}
	sendQuota(t, reporting, clients[0], reportingv1.Batch{
		Accounts: []reportingv1.Account{{Provider: "agy", ID: account, CollectedAtMS: quotaNow - minute}},
		Bindings: []reportingv1.AccountBinding{{Provider: "agy", LocalScope: scope, AccountID: account, ConfirmedAtMS: quotaNow - 60*minute}},
		Quotas: []reportingv1.QuotaObservation{
			fact("before", 30, original, 21), fact("zero", 25, jump, 0), fact("zero2", 20, jump, 0),
			fact("back", 15, original, 22),
		},
	})
	pending := readQuota(t, s, admin, quota_dto.Query{Provider: "agy", View: "summary"}).Windows[0].Current
	if pending.Freshness != "suspicious" || pending.Reason != "reset_regression" {
		t.Fatalf("single correction must explain the held value: %+v", pending)
	}
	sendQuota(t, reporting, clients[0], reportingv1.Batch{Quotas: []reportingv1.QuotaObservation{fact("latest", 1, original, 26)}})
	for _, view := range []string{"summary", ""} {
		w := readQuota(t, s, admin, quota_dto.Query{Provider: "agy", View: view}).Windows[0]
		c := w.Current
		if c.Freshness != "fresh" || c.RemainingPercent == nil || *c.RemainingPercent != 74 || c.ResetsAtMS == nil || *c.ResetsAtMS != original {
			t.Fatalf("view=%q current=%+v", view, c)
		}
		if view == "" && len(w.Cycles) != 1 {
			t.Fatalf("unexpected cycles: %+v", w.Cycles)
		}
	}
}

func TestAGYMidCycleResetMultiDevicePaceAndBaseline(t *testing.T) {
	s, reporting, admin, clients := quotaFixture(t)
	account := reportingv1.Key("agy-account", "mid-cycle-reset")
	const (
		minute      = int64(60_000)
		weekMinutes = int64(10_080)
		weekMS      = weekMinutes * minute
		curReset    = quotaNow + weekMS*30/100 // 当前处于约 70% 周期进度
		curStart    = curReset - weekMS
		prevReset   = curStart
		prevStart   = prevReset - weekMS
		olderReset  = prevStart
		olderStart  = olderReset - weekMS
	)
	fact := func(clientID, id string, at, reset int64, used float64) reportingv1.QuotaObservation {
		scope := reportingv1.Key("agy-scope", clientID, account)
		return reportingv1.QuotaObservation{
			Provider: "agy", ID: reportingv1.Key("q", clientID, id), AccountID: &account, LocalScope: scope,
			LimitID: "agy.gemini", WindowKind: "secondary", WindowMinutes: new(weekMinutes),
			WindowStartAtMS: new(reset - weekMS), ResetsAtMS: &reset, ObservedAtMS: at,
			UsedPercent: &used, Validity: "accepted", Source: "agy_ls_rpc", HistoryOrigin: "confirmed",
		}
	}
	for i, client := range clients[:2] {
		scope := reportingv1.Key("agy-scope", client.ID, account)
		sendQuota(t, reporting, client, reportingv1.Batch{
			Accounts: []reportingv1.Account{{Provider: "agy", ID: account, Plan: new("Google AI Ultra 20×"), CollectedAtMS: quotaNow - int64(i)*minute}},
			Bindings: []reportingv1.AccountBinding{{Provider: "agy", LocalScope: scope, AccountID: account, ConfirmedAtMS: olderStart}},
		})
	}
	resetAt := quotaNow - 150*minute
	sendQuota(t, reporting, clients[0], reportingv1.Batch{Quotas: []reportingv1.QuotaObservation{
		// 更早的正常完整周周期：应进入历史中位数基线。
		fact(clients[0].ID, "older-0", olderStart+5*minute, olderReset, 0),
		fact(clients[0].ID, "older-50", olderStart+weekMS/2, olderReset, 40),
		fact(clients[0].ID, "older-end", olderReset-5*minute, olderReset, 80),
		// 上一周期：完整首尾覆盖，但中途发生周期内重置 -> 留作上一周期展示完整上跳，排除出历史中位数基线。
		fact(clients[0].ID, "prev-0", prevStart+5*minute, prevReset, 0),
		fact(clients[0].ID, "prev-peak", prevStart+weekMS*60/100, prevReset, 60),
		fact(clients[0].ID, "prev-reset", prevStart+weekMS*61/100, prevReset, 0),
		fact(clients[0].ID, "prev-end", prevReset-5*minute, prevReset, 35),
		// 当前周期：0% -> 64% -> 周期内归零 0% -> 重新消耗到 5%。
		fact(clients[0].ID, "cur-0", curStart+5*minute, curReset, 0),
		fact(clients[0].ID, "cur-mid", curStart+weekMS*40/100, curReset, 30),
		fact(clients[0].ID, "cur-peak", resetAt-5*minute, curReset, 64),
		fact(clients[0].ID, "cur-reset-0", resetAt, curReset, 0),
		fact(clients[0].ID, "cur-reset-plateau", resetAt+110*minute, curReset, 0),
		fact(clients[0].ID, "cur-post-1", resetAt+115*minute, curReset, 1),
		fact(clients[0].ID, "cur-post-2", resetAt+125*minute, curReset, 2),
		fact(clients[0].ID, "cur-post-3", resetAt+135*minute, curReset, 3),
		fact(clients[0].ID, "cur-post-4", resetAt+145*minute, curReset, 4),
		fact(clients[0].ID, "cur-post-5", quotaNow, curReset, 5),
	}})
	// 第二台机器在重新消耗到 1% 后 1 分钟因轮询错峰仍上报 0%。
	sendQuota(t, reporting, clients[1], reportingv1.Batch{Quotas: []reportingv1.QuotaObservation{
		fact(clients[1].ID, "cur-stagger-0", resetAt+116*minute, curReset, 0),
	}})

	pace, err := s.Pace(t.Context(), admin, quota_dto.Query{Provider: "agy"})
	if err != nil || len(pace.Windows) != 1 {
		t.Fatalf("Pace() windows=%d err=%v", len(pace.Windows), err)
	}
	w := pace.Windows[0]
	if len(w.CurrentPoints) < 8 ||
		w.CurrentPoints[0].ObservedAtMS != curStart+5*minute ||
		w.CurrentPoints[2].UsedPercent != 64 ||
		w.CurrentPoints[3].UsedPercent != 0 ||
		w.CurrentPoints[len(w.CurrentPoints)-1].UsedPercent != 5 {
		t.Fatalf("CurrentPoints truncated mid-cycle reset: %#v", w.CurrentPoints)
	}
	if w.Forecast.Method != "recent_theil_sen" || w.Forecast.UnknownReason != nil {
		t.Fatalf("Forecast = %#v, want valid post-reset forecast (not evidence_flat)", w.Forecast)
	}
	if w.PreviousCycle == nil || w.PreviousCycle.ResetsAtMS != prevReset || !w.PreviousCycle.Complete || len(w.PreviousCycle.Points) != 4 {
		t.Fatalf("PreviousCycle = %#v, want full mid-cycle-reset previous cycle", w.PreviousCycle)
	}
	if w.HistoryCycleCount != 1 || len(w.HistoricalCycles) != 1 || w.HistoricalCycles[0].ResetsAtMS != olderReset {
		t.Fatalf("HistoricalCycles = %#v (count=%d), want only older normal cycle", w.HistoricalCycles, w.HistoryCycleCount)
	}
}

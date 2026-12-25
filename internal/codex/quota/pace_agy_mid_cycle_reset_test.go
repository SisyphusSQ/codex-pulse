package quota

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func agyPaceObservation(
	id string,
	usedPercent float64,
	observedAtMS int64,
	resetsAtMS int64,
	windowMinutes int64,
) store.QuotaObservation {
	limitID := "agy.gemini"
	kind := store.QuotaWindowSecondary
	if windowMinutes == 300 {
		kind = store.QuotaWindowPrimary
	}
	return store.QuotaObservation{
		ObservationID:     id,
		AccountScope:      "agy-scope-a",
		Source:            store.QuotaSourceAGYLS,
		LimitID:           &limitID,
		WindowKind:        kind,
		UsedPercent:       usedPercent,
		WindowMinutes:     windowMinutes,
		ResetsAtMS:        resetsAtMS,
		Validity:          store.QuotaValidityAccepted,
		FirstObservedAtMS: observedAtMS,
		LastObservedAtMS:  observedAtMS,
		SampleCount:       1,
	}
}

func TestAGYMidCycleResetPreservesCurveAndForecastsPostResetSegment(t *testing.T) {
	t.Parallel()

	const (
		windowMinutes = int64(10_080)
		durationMS    = windowMinutes * 60_000
		windowStart   = int64(1_797_742_188_000)
		resetAtMS     = windowStart + durationMS
		minuteMS      = int64(60_000)
	)
	// 复现真实场景：0% -> 64% (68.44%) -> 周期内归零 0% (68.49%) -> 0% (69.63%) ->
	// 1% (69.68%) -> 多机错峰 0% (69.70%) -> 5% (70.02%)。
	at := func(pct float64) int64 {
		return windowStart + int64(pct/100*float64(durationMS))
	}
	resetTime := at(68.49)
	earlyEval := resetTime + 20*minuteMS
	laterEval := resetTime + 150*minuteMS

	baseObs := []store.QuotaObservation{
		agyPaceObservation("start", 0, windowStart+5*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("mid-1", 30, at(30), resetAtMS, windowMinutes),
		agyPaceObservation("mid-2", 64, at(68.44), resetAtMS, windowMinutes),
		agyPaceObservation("reset-0", 0, resetTime, resetAtMS, windowMinutes),
	}

	source := store.QuotaSourceAGYLS
	makeFacts := func(obs []store.QuotaObservation, used float64, evalAt int64) store.QuotaCurrentWindowSnapshot {
		return store.QuotaCurrentWindowSnapshot{
			Current: store.QuotaCurrent{
				AccountScope:         "agy-scope-a",
				WindowKind:           store.QuotaWindowSecondary,
				LimitID:              "agy.gemini",
				EffectiveUsedPercent: &used,
				WindowMinutes:        int64Pointer(windowMinutes),
				ResetsAtMS:           int64Pointer(resetAtMS),
				WindowGeneration:     int64Pointer(resetAtMS),
				SelectedSource:       &source,
				FreshnessState:       store.QuotaCurrentFresh,
				ConflictState:        store.QuotaConflictNone,
				EvaluatedAtMS:        evalAt,
			},
			Observations: obs,
		}
	}

	// 1. 刚重置 20 分钟：曲线完整保留 0% -> 64% -> 0% -> 2%，推算应报 evidence_sparse 而非 evidence_flat。
	earlyObs := append(append([]store.QuotaObservation(nil), baseObs...),
		agyPaceObservation("early-1", 1, resetTime+10*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("early-2", 2, earlyEval, resetAtMS, windowMinutes),
	)
	earlyCenter, err := ComputePaceWindow(makeFacts(earlyObs, 2, earlyEval), "agy-scope-a", earlyEval)
	if err != nil {
		t.Fatalf("ComputePaceWindow(early) error = %v", err)
	}
	if len(earlyCenter.CurrentPoints) != 6 ||
		earlyCenter.CurrentPoints[0].UsedPercent != 0 ||
		earlyCenter.CurrentPoints[2].UsedPercent != 64 ||
		earlyCenter.CurrentPoints[3].UsedPercent != 0 ||
		earlyCenter.CurrentPoints[5].UsedPercent != 2 {
		t.Fatalf("early CurrentPoints truncated mid-cycle reset: %#v", earlyCenter.CurrentPoints)
	}
	if earlyCenter.Forecast.State != PaceForecastUnavailable ||
		earlyCenter.Forecast.UnknownReason == nil ||
		*earlyCenter.Forecast.UnknownReason != PaceUnknownEvidenceSparse {
		t.Fatalf("early Forecast = %#v, want evidence_sparse after mid-cycle reset", earlyCenter.Forecast)
	}

	// 2. 重置后超过 30 分钟且含多机错峰 1%->0%，应完整保留曲线与 0% 平台并正常建立趋势推算。
	laterObs := append(append([]store.QuotaObservation(nil), baseObs...),
		agyPaceObservation("plateau-end", 0, resetTime+110*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("post-1", 1, resetTime+115*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("stagger-0", 0, resetTime+116*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("post-2", 2, resetTime+125*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("post-3", 3, resetTime+135*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("post-4", 4, resetTime+142*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("post-5", 5, laterEval, resetAtMS, windowMinutes),
	)
	laterFacts := makeFacts(laterObs, 5, laterEval)
	laterCenter, err := ComputePaceWindow(laterFacts, "agy-scope-a", laterEval)
	if err != nil {
		t.Fatalf("ComputePaceWindow(later) error = %v", err)
	}
	if len(laterCenter.CurrentPoints) < 8 ||
		laterCenter.CurrentPoints[0].ObservedAtMS != windowStart+5*minuteMS ||
		laterCenter.CurrentPoints[2].UsedPercent != 64 ||
		laterCenter.CurrentPoints[3].UsedPercent != 0 ||
		laterCenter.CurrentPoints[3].ObservedAtMS != resetTime ||
		laterCenter.CurrentPoints[len(laterCenter.CurrentPoints)-1].UsedPercent != 5 {
		t.Fatalf("later CurrentPoints = %#v, want full curve across mid-cycle reset and stagger", laterCenter.CurrentPoints)
	}
	if laterCenter.Forecast.Method != PaceForecastMethodRecentTheilSen ||
		laterCenter.Forecast.UnknownReason != nil {
		t.Fatalf("later Forecast = %#v, want valid post-reset theil-sen forecast", laterCenter.Forecast)
	}

	// 本地 Pace 入口应给出一致的前段曲线与推算结果。
	localWindow, err := buildPaceWindow(laterFacts, "agy-scope-a", laterEval)
	if err != nil {
		t.Fatalf("buildPaceWindow(later) error = %v", err)
	}
	if !reflect.DeepEqual(localWindow.Forecast, laterCenter.Forecast) {
		t.Fatalf("local forecast %#v != center forecast %#v", localWindow.Forecast, laterCenter.Forecast)
	}
	if len(localWindow.CurrentPoints) == 0 || localWindow.CurrentPoints[0].ObservedAtMS != windowStart+5*minuteMS {
		t.Fatalf("local CurrentPoints lost pre-reset curve: %#v", localWindow.CurrentPoints)
	}

	// 3. 反例校验：重置后先出现 1% 活跃消耗，再收到另一台机器错峰 0%（64% -> 1% -> 0% -> 1% -> 5%），
	// 不得因紧邻前一点为 1% 而漏判周期内重置。
	staggeredResetObs := []store.QuotaObservation{
		agyPaceObservation("s-start", 0, windowStart+5*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("s-peak", 64, resetTime-5*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("s-burn-1", 1, resetTime, resetAtMS, windowMinutes),
		agyPaceObservation("s-stagger-0", 0, resetTime+minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("s-post-1", 1, resetTime+15*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("s-post-3", 3, resetTime+30*minuteMS, resetAtMS, windowMinutes),
		agyPaceObservation("s-post-5", 5, resetTime+45*minuteMS, resetAtMS, windowMinutes),
	}
	staggeredWindow, err := ComputePaceWindow(makeFacts(staggeredResetObs, 5, resetTime+45*minuteMS), "agy-scope-a", resetTime+45*minuteMS)
	if err != nil {
		t.Fatalf("ComputePaceWindow(staggered) error = %v", err)
	}
	if staggeredWindow.Forecast.Method != PaceForecastMethodRecentTheilSen || staggeredWindow.Forecast.UnknownReason != nil {
		t.Fatalf("staggered reset Forecast = %#v, want valid post-reset forecast", staggeredWindow.Forecast)
	}
}

func TestAGYCycleStartResidueStillTrimmedAndBaselineExcludesMidCycleReset(t *testing.T) {
	t.Parallel()

	const (
		windowMinutes = int64(10_080)
		durationMS    = windowMinutes * 60_000
		minuteMS      = int64(60_000)
		cycle1Reset   = int64(2_000_000_000_000)
		cycle2Reset   = cycle1Reset + durationMS
		cycle3Reset   = cycle2Reset + durationMS
		currentReset  = cycle3Reset + durationMS
		evaluatedAtMS = currentReset - durationMS/2
	)
	c1Start := cycle1Reset - durationMS
	c2Start := cycle2Reset - durationMS
	c3Start := cycle3Reset - durationMS
	curStart := currentReset - durationMS

	source := store.QuotaSourceAGYLS
	used := 25.0
	current := store.QuotaCurrent{
		AccountScope:         "agy-scope-a",
		WindowKind:           store.QuotaWindowSecondary,
		LimitID:              "agy.gemini",
		EffectiveUsedPercent: &used,
		WindowMinutes:        int64Pointer(windowMinutes),
		ResetsAtMS:           int64Pointer(currentReset),
		WindowGeneration:     int64Pointer(currentReset),
		SelectedSource:       &source,
		FreshnessState:       store.QuotaCurrentFresh,
		ConflictState:        store.QuotaConflictNone,
		EvaluatedAtMS:        evaluatedAtMS,
	}

	observations := []store.QuotaObservation{
		// Cycle 1：带周期最开头 +10s 残留 100% 和正常 1% 抖动 -> 清理开头残留，保留进入历史基线。
		agyPaceObservation("c1-residue", 100, c1Start+10_000, cycle1Reset, windowMinutes),
		agyPaceObservation("c1-start", 0, c1Start+20_000, cycle1Reset, windowMinutes),
		agyPaceObservation("c1-jitter-1", 1, c1Start+10*minuteMS, cycle1Reset, windowMinutes),
		agyPaceObservation("c1-jitter-0", 0, c1Start+11*minuteMS, cycle1Reset, windowMinutes),
		agyPaceObservation("c1-mid", 50, c1Start+durationMS/2, cycle1Reset, windowMinutes),
		agyPaceObservation("c1-end", 90, cycle1Reset-10*minuteMS, cycle1Reset, windowMinutes),

		// Cycle 2：含 -1% 舍入波动后的单点陈旧缓存 0% 尖刺（64% -> 63% -> 0% -> 63%） -> 视为正常周期，保留进入历史基线。
		agyPaceObservation("c2-start", 0, c2Start+minuteMS, cycle2Reset, windowMinutes),
		agyPaceObservation("c2-peak", 64, c2Start+durationMS/3, cycle2Reset, windowMinutes),
		agyPaceObservation("c2-before-glitch", 63, c2Start+durationMS/3+minuteMS, cycle2Reset, windowMinutes),
		agyPaceObservation("c2-glitch", 0, c2Start+durationMS/3+2*minuteMS, cycle2Reset, windowMinutes),
		agyPaceObservation("c2-after-glitch", 63, c2Start+durationMS/3+3*minuteMS, cycle2Reset, windowMinutes),
		agyPaceObservation("c2-end", 80, cycle2Reset-10*minuteMS, cycle2Reset, windowMinutes),

		// Cycle 3（最近结束的上一周期）：中段周期内重置（0% -> 64% -> 0% -> 40%） ->
		// 保留在 PreviousCycle 展示完整上跳与 Complete=true，但排除出历史中位数基线。
		agyPaceObservation("c3-start", 0, c3Start+minuteMS, cycle3Reset, windowMinutes),
		agyPaceObservation("c3-peak", 64, c3Start+durationMS*68/100, cycle3Reset, windowMinutes),
		agyPaceObservation("c3-reset", 0, c3Start+durationMS*69/100, cycle3Reset, windowMinutes),
		agyPaceObservation("c3-after", 40, cycle3Reset-10*minuteMS, cycle3Reset, windowMinutes),

		// Current cycle
		agyPaceObservation("cur-start", 0, curStart+minuteMS, currentReset, windowMinutes),
		agyPaceObservation("cur-now", used, evaluatedAtMS, currentReset, windowMinutes),
	}

	previous, historical := historicalPaceCycles(current, observations)
	if previous == nil || previous.WindowGeneration != cycle3Reset {
		t.Fatalf("previous = %#v, want cycle3 (%d)", previous, cycle3Reset)
	}
	if !previous.Complete {
		t.Fatalf("previous.Complete = false, want true (start-to-end covered)")
	}
	if len(previous.Points) != 4 ||
		previous.Points[0].UsedPercent != 0 ||
		previous.Points[1].UsedPercent != 64 ||
		previous.Points[2].UsedPercent != 0 ||
		previous.Points[3].UsedPercent != 40 {
		t.Fatalf("previous.Points = %#v, want full curve with mid-cycle reset jump", previous.Points)
	}
	if len(historical) != 2 ||
		historical[0].WindowGeneration != cycle2Reset ||
		historical[1].WindowGeneration != cycle1Reset {
		t.Fatalf("historical = %#v, want only cycle2 and cycle1 (excluding mid-cycle-reset cycle3)", historical)
	}
	if historical[1].Points[0].ObservedAtMS != c1Start+20_000 || historical[1].Points[0].UsedPercent != 0 {
		t.Fatalf("cycle1 failed to trim cycle-start residue: %#v", historical[1].Points)
	}
}

func TestNonAGYSourcePreservesExistingZeroResetTrimBehavior(t *testing.T) {
	t.Parallel()

	const (
		windowMinutes = int64(10_080)
		durationMS    = windowMinutes * 60_000
		windowStart   = int64(2_000_000_000_000)
		resetAtMS     = windowStart + durationMS
		evaluatedAtMS = windowStart + durationMS*75/100
	)
	source := store.QuotaSourceAppServer
	used := 5.0
	current := store.QuotaCurrent{
		AccountScope:         store.QuotaAccountScopeDefault,
		WindowKind:           store.QuotaWindowPrimary,
		LimitID:              "codex",
		EffectiveUsedPercent: &used,
		WindowMinutes:        int64Pointer(windowMinutes),
		ResetsAtMS:           int64Pointer(resetAtMS),
		WindowGeneration:     int64Pointer(resetAtMS),
		SelectedSource:       &source,
		FreshnessState:       store.QuotaCurrentFresh,
		ConflictState:        store.QuotaConflictNone,
		EvaluatedAtMS:        evaluatedAtMS,
	}
	observations := []store.QuotaObservation{
		paceObservation("codex-start", source, 0, windowStart+60_000, resetAtMS, windowMinutes),
		paceObservation("codex-mid", source, 60, windowStart+durationMS*60/100, resetAtMS, windowMinutes),
		paceObservation("codex-zero", source, 0, windowStart+durationMS*70/100, resetAtMS, windowMinutes),
		paceObservation("codex-now", source, used, evaluatedAtMS, resetAtMS, windowMinutes),
	}
	points := currentPacePoints(current, observations)
	if len(points) != 2 || points[0].UsedPercent != 0 || points[1].UsedPercent != used {
		t.Fatalf("non-AGY source behavior changed: got %#v", points)
	}
}

func TestAGYMidCycleResetProperties(t *testing.T) {
	t.Parallel()

	rng := rand.New(rand.NewPCG(20261225, 810))
	source := store.QuotaSourceAGYLS

	for trial := range 200 {
		windowMinutes := int64(10_080)
		if trial%2 == 0 {
			windowMinutes = 300
		}
		durationMS := windowMinutes * 60_000
		windowStart := int64(1_800_000_000_000) + int64(trial)*durationMS*3
		resetAtMS := windowStart + durationMS

		// 生成 1~2 次真实周期内重置的随机观测序列，并随机混入开头残留、多机 1%->0% 错峰与单点陈旧 0% 尖刺。
		type sample struct {
			at   int64
			used float64
		}
		var samples []sample
		hasCycleStartResidue := trial%3 == 0
		if hasCycleStartResidue {
			samples = append(samples,
				sample{windowStart + 10_000, 100},
				sample{windowStart + 20_000, 0},
			)
		} else {
			samples = append(samples, sample{windowStart + 60_000, 0})
		}

		// 第一段消耗：推进到 20%~55% 进度，峰值 10%~80%。
		firstResetPct := 25 + rng.IntN(30)
		peak1 := float64(10 + rng.IntN(70))
		t1 := windowStart + durationMS*int64(firstResetPct-5)/100
		samples = append(samples, sample{t1, peak1})

		// 周期内归零重置点。
		reset1At := windowStart + durationMS*int64(firstResetPct)/100
		samples = append(samples, sample{reset1At, 0})

		lastResetAt := reset1At
		if trial%4 == 0 {
			// 可选第二次周期内重置。
			peak2 := float64(5 + rng.IntN(40))
			t2 := windowStart + durationMS*int64(firstResetPct+10)/100
			reset2At := windowStart + durationMS*int64(firstResetPct+15)/100
			samples = append(samples, sample{t2, peak2}, sample{reset2At, 0})
			lastResetAt = reset2At
		}

		// 重置后消耗 4~8 个点，并可选夹杂一次 1%->0% 多机错峰。
		stepMS := int64(10 * 60_000)
		if windowMinutes == 300 {
			stepMS = 5 * 60_000
		}
		curAt := lastResetAt
		curUsed := 0.0
		steps := 4 + rng.IntN(5)
		for s := range steps {
			curAt += stepMS
			if curAt >= resetAtMS-60_000 {
				break
			}
			curUsed += float64(1 + rng.IntN(3))
			if curUsed > 95 {
				curUsed = 95
			}
			samples = append(samples, sample{curAt, curUsed})
			if s == 0 && curUsed == 1 && trial%5 == 0 {
				curAt += 30_000
				samples = append(samples, sample{curAt, 0})
				curUsed = 0
			}
		}
		evaluatedAtMS := samples[len(samples)-1].at
		finalUsed := samples[len(samples)-1].used

		obs := make([]store.QuotaObservation, 0, len(samples))
		postResetObs := make([]store.QuotaObservation, 0, len(samples))
		for idx, s := range samples {
			o := agyPaceObservation(fmt.Sprintf("t%d-%d", trial, idx), s.used, s.at, resetAtMS, windowMinutes)
			obs = append(obs, o)
			if s.at >= lastResetAt {
				postResetObs = append(postResetObs, o)
			}
		}

		current := store.QuotaCurrent{
			AccountScope:         "agy-scope-a",
			WindowKind:           obs[0].WindowKind,
			LimitID:              "agy.gemini",
			EffectiveUsedPercent: &finalUsed,
			WindowMinutes:        int64Pointer(windowMinutes),
			ResetsAtMS:           int64Pointer(resetAtMS),
			WindowGeneration:     int64Pointer(resetAtMS),
			SelectedSource:       &source,
			FreshnessState:       store.QuotaCurrentFresh,
			ConflictState:        store.QuotaConflictNone,
			EvaluatedAtMS:        evaluatedAtMS,
		}
		facts := store.QuotaCurrentWindowSnapshot{Current: current, Observations: obs}
		postOnlyFacts := store.QuotaCurrentWindowSnapshot{Current: current, Observations: postResetObs}

		got, err := ComputePaceWindow(facts, "agy-scope-a", evaluatedAtMS)
		if err != nil {
			t.Fatalf("trial %d ComputePaceWindow error = %v", trial, err)
		}
		postOnly, err := ComputePaceWindow(postOnlyFacts, "agy-scope-a", evaluatedAtMS)
		if err != nil {
			t.Fatalf("trial %d ComputePaceWindow(postOnly) error = %v", trial, err)
		}

		// 性质 1：周期内重置前的峰值与重置归零点必须保留在曲线中，且开头残留被清理。
		foundPeak1, foundLastReset := false, false
		for _, p := range got.CurrentPoints {
			if p.ObservedAtMS == t1 && p.UsedPercent == peak1 {
				foundPeak1 = true
			}
			if p.ObservedAtMS == lastResetAt && p.UsedPercent == 0 {
				foundLastReset = true
			}
			if hasCycleStartResidue && p.ObservedAtMS == windowStart+10_000 {
				t.Fatalf("trial %d kept cycle-start residue point: %#v", trial, got.CurrentPoints)
			}
		}
		if !foundPeak1 || !foundLastReset {
			t.Fatalf("trial %d lost pre-reset peak (%t) or reset jump (%t): %#v", trial, foundPeak1, foundLastReset, got.CurrentPoints)
		}

		// 性质 2：若回看窗覆盖最后一次周期内重置，推算结果必须与仅保留重置后观测的结果完全一致。
		lookbackMS := min(max(durationMS/4, int64(30*60_000)), int64(24*60*60_000))
		if lastResetAt >= max(windowStart, evaluatedAtMS-lookbackMS) &&
			!reflect.DeepEqual(got.Forecast, postOnly.Forecast) {
			t.Fatalf("trial %d forecast leaked pre-reset evidence: got=%#v postOnly=%#v", trial, got.Forecast, postOnly.Forecast)
		}

		// 性质 3：该周期结束后作为历史周期，必须出现在 PreviousCycle 但绝不进入 HistoricalCycles。
		nextReset := resetAtMS + durationMS
		nextEval := resetAtMS + durationMS/2
		nextUsed := 10.0
		nextCurrent := current
		nextCurrent.EffectiveUsedPercent = &nextUsed
		nextCurrent.ResetsAtMS = int64Pointer(nextReset)
		nextCurrent.WindowGeneration = int64Pointer(nextReset)
		nextCurrent.EvaluatedAtMS = nextEval
		allObs := append(append([]store.QuotaObservation(nil), obs...),
			agyPaceObservation(fmt.Sprintf("t%d-end", trial), min(finalUsed+5, 99), resetAtMS-60_000, resetAtMS, windowMinutes),
			agyPaceObservation(fmt.Sprintf("t%d-next", trial), nextUsed, nextEval, nextReset, windowMinutes),
		)
		prev, hist := historicalPaceCycles(nextCurrent, allObs)
		if prev == nil || prev.WindowGeneration != resetAtMS {
			t.Fatalf("trial %d previous cycle missing: %#v", trial, prev)
		}
		if len(hist) != 0 {
			t.Fatalf("trial %d mid-cycle-reset cycle leaked into historical baseline: %#v", trial, hist)
		}
	}
}

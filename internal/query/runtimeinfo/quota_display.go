package runtimeinfo

import (
	"math"
	"sort"
	"strings"
	"unicode"

	quotaquery "github.com/SisyphusSQ/codex-pulse/internal/codex/quota"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

const (
	agyLimitGemini    = "agy.gemini"
	agyLimitArgon     = "agy.argon"
	agyLimitCarbon    = "agy.carbon"
	agyLimitClaudeGPT = "agy.claude_gpt"
)

// NormalizeQuotaCurrentResponse normalizes all CurrentWindow display fields and
// computes DisplayPools and TightestWindowKey on response.
func NormalizeQuotaCurrentResponse(response *QuotaCurrentResponse) {
	if response == nil {
		return
	}
	evaluatedAtMS := response.Current.EvaluatedAtMS
	for index := range response.Current.Windows {
		quotaquery.NormalizeCurrentWindow(&response.Current.Windows[index], evaluatedAtMS)
	}
	response.DisplayPools, response.TightestWindowKey = BuildQuotaDisplayMetadata(
		response.Current.Windows,
		evaluatedAtMS,
	)
}

// BuildQuotaDisplayMetadata groups quota windows by pool, orders windows within each pool,
// and selects the tightest non-expired window both per pool and globally.
func BuildQuotaDisplayMetadata(
	windows []quotaquery.CurrentWindow,
	evaluatedAtMS int64,
) ([]QuotaDisplayPool, *string) {
	if len(windows) == 0 {
		return nil, nil
	}

	type poolEntry struct {
		poolKey   string
		limitName *string
		windows   []quotaquery.CurrentWindow
		order     int
	}
	byPool := make(map[string]*poolEntry, len(windows))
	poolKeys := make([]string, 0, len(windows))
	hasAGYPool := false
	for _, window := range windows {
		if strings.HasPrefix(window.LimitID, "agy.") {
			hasAGYPool = true
		}
		entry, exists := byPool[window.LimitID]
		if !exists {
			entry = &poolEntry{
				poolKey: window.LimitID,
				order:   len(poolKeys),
			}
			byPool[window.LimitID] = entry
			poolKeys = append(poolKeys, window.LimitID)
		}
		if entry.limitName == nil && window.LimitName != nil && strings.TrimSpace(*window.LimitName) != "" {
			name := strings.TrimSpace(*window.LimitName)
			entry.limitName = &name
		}
		entry.windows = append(entry.windows, window)
	}

	if hasAGYPool {
		sort.Slice(poolKeys, func(i, j int) bool {
			li, lj := poolKeys[i], poolKeys[j]
			ri, rj := agyPoolOrderRank(li), agyPoolOrderRank(lj)
			if ri != rj {
				return ri < rj
			}
			return li < lj
		})
	}

	pools := make([]QuotaDisplayPool, 0, len(poolKeys))
	for _, key := range poolKeys {
		entry := byPool[key]
		sortedWindows := append([]quotaquery.CurrentWindow(nil), entry.windows...)
		sort.SliceStable(sortedWindows, func(i, j int) bool {
			return comparePoolWindows(sortedWindows[i], sortedWindows[j])
		})
		windowKeys := make([]string, 0, len(sortedWindows))
		seenKeys := make(map[string]struct{}, len(sortedWindows))
		for _, w := range sortedWindows {
			wk := quotaquery.WindowKey(w.WindowKind, w.LimitID)
			if _, dup := seenKeys[wk]; dup {
				continue
			}
			seenKeys[wk] = struct{}{}
			windowKeys = append(windowKeys, wk)
		}
		pools = append(pools, QuotaDisplayPool{
			PoolKey:           key,
			Label:             quotaPoolDisplayLabel(key, entry.limitName),
			WindowKeys:        windowKeys,
			TightestWindowKey: selectTightestNonExpiredWindowKey(sortedWindows, evaluatedAtMS),
		})
	}

	globalTightest := selectTightestNonExpiredWindowKey(windows, evaluatedAtMS)
	return pools, globalTightest
}

func agyPoolOrderRank(limitID string) int {
	switch limitID {
	case agyLimitGemini:
		return 0
	case agyLimitArgon:
		return 1
	case agyLimitCarbon:
		return 2
	case agyLimitClaudeGPT:
		return 3
	default:
		return 4
	}
}

func isPrimaryQuotaWindow(window quotaquery.CurrentWindow) bool {
	if window.WindowKind == store.QuotaWindowPrimary {
		return true
	}
	if window.WindowKind == store.QuotaWindowSecondary {
		return false
	}
	return window.WindowMinutes != nil && *window.WindowMinutes > 0 && *window.WindowMinutes <= 360
}

func quotaWindowOrderRank(window quotaquery.CurrentWindow) int {
	if isPrimaryQuotaWindow(window) {
		return 0
	}
	if window.WindowKind == store.QuotaWindowSecondary {
		return 1
	}
	return 2
}

func comparePoolWindows(lhs, rhs quotaquery.CurrentWindow) bool {
	lr, rr := quotaWindowOrderRank(lhs), quotaWindowOrderRank(rhs)
	if lr != rr {
		return lr < rr
	}
	lm := int64(math.MaxInt64)
	if lhs.WindowMinutes != nil {
		lm = *lhs.WindowMinutes
	}
	rm := int64(math.MaxInt64)
	if rhs.WindowMinutes != nil {
		rm = *rhs.WindowMinutes
	}
	if lm != rm {
		return lm < rm
	}
	return quotaquery.WindowKey(lhs.WindowKind, lhs.LimitID) < quotaquery.WindowKey(rhs.WindowKind, rhs.LimitID)
}

func quotaPoolDisplayLabel(limitID string, limitName *string) string {
	if limitName != nil {
		if trimmed := strings.TrimSpace(*limitName); trimmed != "" {
			return trimmed
		}
	}
	switch limitID {
	case agyLimitGemini:
		return "Gemini"
	case agyLimitArgon:
		return "Gemini 4 Argon"
	case agyLimitCarbon:
		return "Gemini 4 Carbon"
	case agyLimitClaudeGPT:
		return "Claude & GPT"
	case "cursor.models":
		return "Cursor Models"
	case "cursor.other_models":
		return "Other Models"
	case "cursor.grok_bot":
		return "Grok Bot"
	default:
		if slug, ok := strings.CutPrefix(limitID, "agy.pool."); ok {
			cleaned := strings.TrimSpace(strings.ReplaceAll(slug, "_", " "))
			if cleaned != "" {
				return capitalizeWords(cleaned)
			}
		}
		return limitID
	}
}

func capitalizeWords(input string) string {
	var builder strings.Builder
	builder.Grow(len(input))
	startWord := true
	for _, r := range input {
		if unicode.IsSpace(r) {
			startWord = true
			builder.WriteRune(r)
			continue
		}
		if startWord {
			builder.WriteRune(unicode.ToTitle(r))
			startWord = false
		} else {
			builder.WriteRune(unicode.ToLower(r))
		}
	}
	return builder.String()
}

func isValidNonExpiredQuotaWindow(window quotaquery.CurrentWindow, evaluatedAtMS int64) bool {
	if window.DisplayRemainingPercent == nil ||
		math.IsNaN(*window.DisplayRemainingPercent) ||
		math.IsInf(*window.DisplayRemainingPercent, 0) {
		return false
	}
	switch window.Freshness {
	case store.QuotaCurrentFresh, store.QuotaCurrentStale, store.QuotaCurrentSuspicious:
	default:
		return false
	}
	if window.IsExpired || quotaquery.ComputeWindowIsExpired(window.Freshness, window.ResetsAtMS, evaluatedAtMS) {
		return false
	}
	if window.ResetRemainingMS != nil && *window.ResetRemainingMS <= 0 {
		return false
	}
	return true
}

func selectTightestNonExpiredWindowKey(
	windows []quotaquery.CurrentWindow,
	evaluatedAtMS int64,
) *string {
	var best *quotaquery.CurrentWindow
	for index := range windows {
		candidate := windows[index]
		if !isValidNonExpiredQuotaWindow(candidate, evaluatedAtMS) {
			continue
		}
		if best == nil || isTighterQuotaWindow(candidate, *best) {
			cp := candidate
			best = &cp
		}
	}
	if best == nil {
		return nil
	}
	key := quotaquery.WindowKey(best.WindowKind, best.LimitID)
	return &key
}

func isTighterQuotaWindow(lhs, rhs quotaquery.CurrentWindow) bool {
	lr, rr := *lhs.DisplayRemainingPercent, *rhs.DisplayRemainingPercent
	if lr != rr {
		return lr < rr
	}
	lp, rp := isPrimaryQuotaWindow(lhs), isPrimaryQuotaWindow(rhs)
	if lp != rp {
		return lp && !rp
	}
	lRank, rRank := agyPoolOrderRank(lhs.LimitID), agyPoolOrderRank(rhs.LimitID)
	if lRank != rRank {
		return lRank < rRank
	}
	if lhs.LimitID != rhs.LimitID {
		return lhs.LimitID < rhs.LimitID
	}
	return quotaquery.WindowKey(lhs.WindowKind, lhs.LimitID) < quotaquery.WindowKey(rhs.WindowKind, rhs.LimitID)
}

package reporting

import (
	"testing"

	"github.com/SisyphusSQ/codex-pulse/internal/quotaevidence"
)

func TestRetainedActualPeriodsPreservePreviousResetAndExcludeUntrusted(t *testing.T) {
	const day = quotaevidence.DayMS
	at := int64(40 * day)
	obs := []quotaevidence.Observation{}
	for i := range 6 {
		start := at - int64(5-i)*day
		obs = append(obs, quotaevidence.Observation{AtMS: start + 1000, StartMS: start, ResetMS: start + day, Trusted: true})
	}
	obs = append(obs, quotaevidence.Observation{AtMS: at + 2000, StartMS: at, ResetMS: at + day, Trusted: false}, quotaevidence.Observation{AtMS: at + 3000, StartMS: at, ResetMS: at + day, Trusted: true})
	periods := retainedUsagePeriods(obs, at+1000)
	if len(periods) != 4 || periods[0].StartMS != at || periods[1].ResetMS != at || periods[3].StartMS != at-3*day {
		t.Fatal("actual previous periods were discarded or future evidence entered", periods)
	}
}

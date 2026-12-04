package dashboardsummary

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/grokprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/query/runtimeinfo"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

type grokBillingFixture struct{ snapshot store.GrokSnapshot }

func (f grokBillingFixture) GrokSnapshot(context.Context) (store.GrokSnapshot, error) {
	return f.snapshot, nil
}
func (grokBillingFixture) ReplaceGrokSnapshot(context.Context, store.GrokSnapshot) error { return nil }

type scopedGrokQuota struct{ provider *grokprovider.QueryService }

func (s scopedGrokQuota) QuotaCurrent(ctx context.Context, _ agentprovider.Scope, at int64) (runtimeinfo.QuotaCurrentResponse, error) {
	return s.provider.QuotaCurrent(ctx, at)
}

func dashboardGrokQuota(t testing.TB) *Service {
	t.Helper()
	fixture := grokBillingFixture{store.GrokSnapshot{Generation: 1, CollectedAtMS: 1, Billing: &store.GrokBillingSnapshot{Generation: 1, CollectedAtMS: 1, PeriodType: "monthly", PeriodStartMS: 1, PeriodEndMS: 3_600_000, UsedPercent: 25}}}
	collector, err := grokprovider.NewCollector(fixture, grokprovider.Config{SessionsRoot: t.TempDir(), MinimumRefresh: time.Hour, Now: func() time.Time { return time.UnixMilli(1) }})
	if err != nil {
		t.Fatal(err)
	}
	provider, err := grokprovider.NewQueryService(collector, fixture)
	if err != nil {
		t.Fatal(err)
	}
	service, err := New(&usageStub{}, scopedGrokQuota{provider}, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func TestCachedGrokQuotaMatchesProviderAcrossBillingPeriod(t *testing.T) {
	t.Parallel()
	service := dashboardGrokQuota(t)
	for _, at := range []int64{100, 700_000, 3_599_999, 3_600_000, 3_600_001} {
		want, err := service.quota.QuotaCurrent(t.Context(), agentprovider.Scope{Provider: agentprovider.Grok}, at)
		if err != nil {
			t.Fatal(err)
		}
		got, err := service.loadQuota(t.Context(), agentprovider.Grok, at, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(want, got) {
			t.Errorf("at %d: provider status=%s windows=%v, cached status=%s windows=%v", at, want.Meta.Status, want.Current.Windows, got.Meta.Status, got.Current.Windows)
		}
	}
}

func BenchmarkDashboardGrokQuota(b *testing.B) {
	service := dashboardGrokQuota(b)
	for _, scenario := range []string{"cold", "hot-next-ms"} {
		b.Run(scenario, func(b *testing.B) {
			b.ReportAllocs()
			at := int64(100)
			for b.Loop() {
				at = 100 + (at-99)%1000
				if scenario == "cold" {
					service.InvalidateUsageAndQuota()
				}
				_, gen := service.generations()
				if _, err := service.loadQuota(b.Context(), agentprovider.Grok, at, gen, 0); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

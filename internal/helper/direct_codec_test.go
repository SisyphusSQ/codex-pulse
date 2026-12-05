package helper

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"

	corev1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/core/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	quotaquery "github.com/SisyphusSQ/codex-pulse/internal/codex/quota"
	"github.com/SisyphusSQ/codex-pulse/internal/core"
	"github.com/SisyphusSQ/codex-pulse/internal/creditbalance"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/dashboardsummary"
	"github.com/SisyphusSQ/codex-pulse/internal/query/runtimeinfo"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func TestDirectCodecMatchesEncodeResponseBitForBit(t *testing.T) {
	t.Parallel()

	t.Run("UsageCost/rich", func(t *testing.T) {
		src := sampleRichUsageCostResponse(t, 30)
		got, err := encodeDirectUsageCostResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectUsageCostResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.UsageCostResponse{})
	})

	t.Run("UsageCost/minimal", func(t *testing.T) {
		src := sampleMinimalUsageCostResponse(t)
		got, err := encodeDirectUsageCostResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectUsageCostResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.UsageCostResponse{})
	})

	t.Run("DashboardSummary/rich", func(t *testing.T) {
		src := sampleRichDashboardSummaryResponse(t, 30)
		got, err := encodeDirectDashboardSummaryResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectDashboardSummaryResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.DashboardSummaryResponse{})
	})

	t.Run("DashboardSummary/minimal", func(t *testing.T) {
		src := sampleMinimalDashboardSummaryResponse(t)
		got, err := encodeDirectDashboardSummaryResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectDashboardSummaryResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.DashboardSummaryResponse{})
	})

	t.Run("QuotaCurrent/rich", func(t *testing.T) {
		src := sampleRichQuotaCurrentResponse()
		got, err := encodeDirectQuotaCurrentResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectQuotaCurrentResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.QuotaCurrentResponse{})
	})

	t.Run("QuotaCurrent/minimal", func(t *testing.T) {
		src := sampleMinimalQuotaCurrentResponse()
		got, err := encodeDirectQuotaCurrentResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectQuotaCurrentResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.QuotaCurrentResponse{})
	})

	t.Run("QuotaPace/rich", func(t *testing.T) {
		src := sampleRichQuotaPaceResponse()
		got, err := encodeDirectQuotaPaceResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectQuotaPaceResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.QuotaPaceResponse{})
	})

	t.Run("QuotaPace/minimal", func(t *testing.T) {
		src := runtimeinfo.QuotaPaceResponse{
			Meta: basequery.ResponseMeta{Version: basequery.ContractVersion, Status: basequery.ResponseComplete},
			Pace: quotaquery.PaceResponse{Version: quotaquery.PaceContractVersion, AccountScope: "default"},
		}
		got, err := encodeDirectQuotaPaceResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectQuotaPaceResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.QuotaPaceResponse{})
	})

	t.Run("ListSessions/rich", func(t *testing.T) {
		src := sampleRichSessionListResponse(t, 12)
		got, err := encodeDirectSessionListResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectSessionListResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.SessionListResponse{})
	})

	t.Run("ListSessions/minimal", func(t *testing.T) {
		src := sampleMinimalSessionListResponse(t)
		got, err := encodeDirectSessionListResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectSessionListResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.SessionListResponse{})
	})

	t.Run("ListProjects/rich", func(t *testing.T) {
		src := sampleRichProjectListResponse(t, 10)
		got, err := encodeDirectProjectListResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectProjectListResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.ProjectListResponse{})
	})

	t.Run("ListProjects/minimal", func(t *testing.T) {
		src := sampleMinimalProjectListResponse(t)
		got, err := encodeDirectProjectListResponse(src)
		if err != nil {
			t.Fatalf("encodeDirectProjectListResponse() error = %v", err)
		}
		assertDirectMatchesEncodeResponse(t, src, got, &corev1.ProjectListResponse{})
	})
}

func TestDirectCodecRejectsInvalidNumericAndFloatValues(t *testing.T) {
	t.Parallel()

	zero := int64(0)
	reason := basequery.UnknownUnavailable
	bothSet := basequery.NumericValue{Value: &zero, Unit: basequery.NumericTokens, UnknownReason: &reason}
	neitherSet := basequery.NumericValue{Unit: basequery.NumericTokens}
	badUnit := basequery.NumericValue{Value: &zero, Unit: "invalid_unit"}

	t.Run("UsageCost invalid numeric", func(t *testing.T) {
		src := sampleMinimalUsageCostResponse(t)
		src.Totals.TotalTokens = bothSet
		if _, err := encodeDirectUsageCostResponse(src); !errors.Is(err, core.ErrProtoMapping) {
			t.Fatalf("err = %v, want ErrProtoMapping", err)
		}
	})

	t.Run("UsageCost invalid optional numeric", func(t *testing.T) {
		src := sampleMinimalUsageCostResponse(t)
		src.ReportedUSDMicros = &neitherSet
		if _, err := encodeDirectUsageCostResponse(src); !errors.Is(err, core.ErrProtoMapping) {
			t.Fatalf("err = %v, want ErrProtoMapping", err)
		}
	})

	t.Run("DashboardSummary invalid numeric", func(t *testing.T) {
		src := sampleMinimalDashboardSummaryResponse(t)
		src.Totals.TotalTokens = badUnit
		if _, err := encodeDirectDashboardSummaryResponse(src); !errors.Is(err, core.ErrProtoMapping) {
			t.Fatalf("err = %v, want ErrProtoMapping", err)
		}
	})

	t.Run("ListSessions invalid nested cacheHitRate", func(t *testing.T) {
		src := sampleRichSessionListResponse(t, 1)
		over := int64(10_001)
		src.Items[0].CacheHitRate = &basequery.NumericValue{Value: &over, Unit: basequery.NumericBasisPoints}
		if _, err := encodeDirectSessionListResponse(src); !errors.Is(err, core.ErrProtoMapping) {
			t.Fatalf("err = %v, want ErrProtoMapping", err)
		}
	})

	t.Run("ListProjects invalid numeric", func(t *testing.T) {
		src := sampleMinimalProjectListResponse(t)
		src.MatchedCount = bothSet
		if _, err := encodeDirectProjectListResponse(src); !errors.Is(err, core.ErrProtoMapping) {
			t.Fatalf("err = %v, want ErrProtoMapping", err)
		}
	})

	t.Run("QuotaCurrent NaN float and negative binding generation", func(t *testing.T) {
		src := sampleRichQuotaCurrentResponse()
		nan := math.NaN()
		src.Current.Windows[0].DisplayRemainingPercent = &nan
		if _, err := encodeDirectQuotaCurrentResponse(src); !errors.Is(err, core.ErrProtoMapping) {
			t.Fatalf("NaN err = %v, want ErrProtoMapping", err)
		}
		src2 := sampleRichQuotaCurrentResponse()
		src2.Current.Binding.BindingGeneration = -1
		if _, err := encodeDirectQuotaCurrentResponse(src2); !errors.Is(err, core.ErrProtoMapping) {
			t.Fatalf("negative binding generation err = %v, want ErrProtoMapping", err)
		}
	})

	t.Run("QuotaPace Inf float", func(t *testing.T) {
		src := sampleRichQuotaPaceResponse()
		src.Pace.Windows[0].CurrentPoints[0].UsedPercent = math.Inf(1)
		if _, err := encodeDirectQuotaPaceResponse(src); !errors.Is(err, core.ErrProtoMapping) {
			t.Fatalf("Inf err = %v, want ErrProtoMapping", err)
		}
	})
}

func TestDirectCodecCoversAllProtoFields(t *testing.T) {
	t.Parallel()

	msgs := []proto.Message{}
	add := func(m proto.Message, err error) {
		if err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, m)
	}
	u, err := encodeDirectUsageCostResponse(sampleRichUsageCostResponse(t, 10))
	add(u, err)
	d, err := encodeDirectDashboardSummaryResponse(sampleRichDashboardSummaryResponse(t, 10))
	add(d, err)
	q, err := encodeDirectQuotaCurrentResponse(sampleRichQuotaCurrentResponse())
	add(q, err)
	p, err := encodeDirectQuotaPaceResponse(sampleRichQuotaPaceResponse())
	add(p, err)
	s, err := encodeDirectSessionListResponse(sampleRichSessionListResponse(t, 4))
	add(s, err)
	pr, err := encodeDirectProjectListResponse(sampleRichProjectListResponse(t, 4))
	add(pr, err)

	// Collect all message descriptors reachable from the 6 responses and check every field was set at least once.
	allDescriptors := map[protoreflect.FullName]protoreflect.MessageDescriptor{}
	var collectDescriptors func(md protoreflect.MessageDescriptor)
	collectDescriptors = func(md protoreflect.MessageDescriptor) {
		if _, seen := allDescriptors[md.FullName()]; seen {
			return
		}
		allDescriptors[md.FullName()] = md
		fields := md.Fields()
		for i := 0; i < fields.Len(); i++ {
			fd := fields.Get(i)
			if fd.Kind() == protoreflect.MessageKind {
				collectDescriptors(fd.Message())
			}
		}
	}
	for _, msg := range msgs {
		collectDescriptors(msg.ProtoReflect().Descriptor())
	}

	populated := map[protoreflect.FullName]bool{}
	var walkMessage func(m protoreflect.Message)
	walkMessage = func(m protoreflect.Message) {
		m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
			populated[fd.FullName()] = true
			if fd.IsList() && fd.Kind() == protoreflect.MessageKind {
				list := v.List()
				for i := 0; i < list.Len(); i++ {
					walkMessage(list.Get(i).Message())
				}
			} else if !fd.IsMap() && fd.Kind() == protoreflect.MessageKind {
				walkMessage(v.Message())
			}
			return true
		})
	}
	for _, msg := range msgs {
		walkMessage(msg.ProtoReflect())
	}

	var missing []string
	for _, md := range allDescriptors {
		fields := md.Fields()
		for i := 0; i < fields.Len(); i++ {
			fd := fields.Get(i)
			if opts, ok := fd.Options().(*descriptorpb.FieldOptions); ok && opts.GetDeprecated() {
				continue
			}
			if !populated[fd.FullName()] {
				missing = append(missing, string(fd.FullName()))
			}
		}
	}
	if len(missing) > 0 {
		t.Fatalf("direct codec rich samples did not populate proto fields (verify direct_codec.go maps them): %v", missing)
	}
}

func BenchmarkDirectCodec(b *testing.B) {
	usageSrc := sampleRichUsageCostResponse(b, 365)
	dashboardSrc := sampleRichDashboardSummaryResponse(b, 365)
	quotaSrc := sampleRichQuotaCurrentResponse()
	paceSrc := sampleRichQuotaPaceResponse()
	sessionsSrc := sampleRichSessionListResponse(b, 50)
	projectsSrc := sampleRichProjectListResponse(b, 50)

	b.Run("DashboardSummary/Direct", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out, err := encodeDirectDashboardSummaryResponse(dashboardSrc)
			if err != nil || out == nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("DashboardSummary/EncodeResponse", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out := &corev1.DashboardSummaryResponse{}
			if err := core.EncodeResponse(dashboardSrc, out); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("UsageCost/Direct", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out, err := encodeDirectUsageCostResponse(usageSrc)
			if err != nil || out == nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("UsageCost/EncodeResponse", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out := &corev1.UsageCostResponse{}
			if err := core.EncodeResponse(usageSrc, out); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("QuotaCurrent/Direct", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out, err := encodeDirectQuotaCurrentResponse(quotaSrc)
			if err != nil || out == nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("QuotaCurrent/EncodeResponse", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out := &corev1.QuotaCurrentResponse{}
			if err := core.EncodeResponse(quotaSrc, out); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("QuotaPace/Direct", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out, err := encodeDirectQuotaPaceResponse(paceSrc)
			if err != nil || out == nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("QuotaPace/EncodeResponse", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out := &corev1.QuotaPaceResponse{}
			if err := core.EncodeResponse(paceSrc, out); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("ListSessions/Direct", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out, err := encodeDirectSessionListResponse(sessionsSrc)
			if err != nil || out == nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ListSessions/EncodeResponse", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out := &corev1.SessionListResponse{}
			if err := core.EncodeResponse(sessionsSrc, out); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("ListProjects/Direct", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out, err := encodeDirectProjectListResponse(projectsSrc)
			if err != nil || out == nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ListProjects/EncodeResponse", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out := &corev1.ProjectListResponse{}
			if err := core.EncodeResponse(projectsSrc, out); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func assertDirectMatchesEncodeResponse[T proto.Message](t *testing.T, source any, direct T, golden T) {
	t.Helper()
	if err := core.EncodeResponse(source, golden); err != nil {
		t.Fatalf("core.EncodeResponse() golden error = %v", err)
	}
	if !proto.Equal(direct, golden) {
		t.Fatalf("direct codec mismatch:\ngot:\n%s\nwant:\n%s",
			protojson.Format(direct),
			protojson.Format(golden),
		)
	}
}

func mustKnown(tb testing.TB, v int64, u basequery.NumericUnit) basequery.NumericValue {
	tb.Helper()
	n, err := basequery.KnownNumeric(v, u)
	if err != nil {
		tb.Fatal(err)
	}
	return n
}

func mustUnknown(tb testing.TB, u basequery.NumericUnit, r basequery.UnknownReason) basequery.NumericValue {
	tb.Helper()
	n, err := basequery.UnknownNumeric(u, r)
	if err != nil {
		tb.Fatal(err)
	}
	return n
}

func sampleUsageTotals(tb testing.TB, multiplier int64) usagecost.UsageTotals {
	tb.Helper()
	return usagecost.UsageTotals{
		MissingUsageRequestCount: new(int64(1)),
		TurnCount:                mustKnown(tb, 10*multiplier, basequery.NumericCount),
		InputTokens:              mustKnown(tb, 500_000*multiplier, basequery.NumericTokens),
		CachedInputTokens:        mustKnown(tb, 400_000*multiplier, basequery.NumericTokens),
		OutputTokens:             mustKnown(tb, 50_000*multiplier, basequery.NumericTokens),
		ReasoningTokens:          mustUnknown(tb, basequery.NumericTokens, basequery.UnknownNotComputed),
		TotalTokens:              mustKnown(tb, 550_000*multiplier, basequery.NumericTokens),
		EstimatedUSDMicros:       mustKnown(tb, 125_000*multiplier, basequery.NumericMicroUSD),
		PricedTurnCount:          mustKnown(tb, 9*multiplier, basequery.NumericCount),
		UnpricedTurnCount:        mustKnown(tb, 1*multiplier, basequery.NumericCount),
		FirstActivityAtMS:        mustKnown(tb, 1_750_000_000_000, basequery.NumericMilliseconds),
		LastActivityAtMS:         mustKnown(tb, 1_750_086_400_000, basequery.NumericMilliseconds),
	}
}

func sampleZeroUsageTotals(tb testing.TB) usagecost.UsageTotals {
	tb.Helper()
	return usagecost.UsageTotals{
		TurnCount:          mustKnown(tb, 0, basequery.NumericCount),
		InputTokens:        mustKnown(tb, 0, basequery.NumericTokens),
		CachedInputTokens:  mustKnown(tb, 0, basequery.NumericTokens),
		OutputTokens:       mustKnown(tb, 0, basequery.NumericTokens),
		ReasoningTokens:    mustUnknown(tb, basequery.NumericTokens, basequery.UnknownUnavailable),
		TotalTokens:        mustKnown(tb, 0, basequery.NumericTokens),
		EstimatedUSDMicros: mustUnknown(tb, basequery.NumericMicroUSD, basequery.UnknownNotComputed),
		PricedTurnCount:    mustKnown(tb, 0, basequery.NumericCount),
		UnpricedTurnCount:  mustKnown(tb, 0, basequery.NumericCount),
		FirstActivityAtMS:  mustUnknown(tb, basequery.NumericMilliseconds, basequery.UnknownNeverLoaded),
		LastActivityAtMS:   mustUnknown(tb, basequery.NumericMilliseconds, basequery.UnknownNeverLoaded),
	}
}

func sampleRichUsageCostResponse(tb testing.TB, days int) usagecost.UsageCostResponse {
	tb.Helper()
	cursor := "cursor-token-1"
	meta, err := basequery.NewResponseMeta(
		basequery.ResponsePartial,
		&basequery.PageInfo{Limit: 50, HasMore: true, NextCursor: &cursor},
		[]basequery.ErrorCode{basequery.ErrorPartial},
	)
	if err != nil {
		tb.Fatal(err)
	}
	pricingSource := "openai-api"
	currency := "USD"
	degraded := usagecost.DegradedRollupMissing
	reported := mustKnown(tb, 2_500_000, basequery.NumericMicroUSD)
	reportedSource := "cursor.dashboard"
	dataAsOf := mustKnown(tb, 1_760_000_000_000, basequery.NumericMilliseconds)
	cursorFee := mustKnown(tb, 120_000, basequery.NumericMicroUSD)
	modelID := "gpt-6.1-sol"
	modelDisplay := "GPT-6.1 Sol"
	itemCount := int64(42)

	trend := make([]usagecost.TrendPoint, days)
	for i := 0; i < days; i++ {
		trend[i] = usagecost.TrendPoint{
			Key:       fmt.Sprintf("2026-01-%02d", (i%28)+1),
			StartAtMS: mustKnown(tb, 1_760_000_000_000+int64(i)*86_400_000, basequery.NumericMilliseconds),
			EndAtMS:   mustKnown(tb, 1_760_000_000_000+int64(i+1)*86_400_000, basequery.NumericMilliseconds),
			Totals:    sampleUsageTotals(tb, int64(i%5+1)),
		}
	}

	if len(trend) > 0 {
		trend[0].ModelBreakdown = &usagecost.ModelTrendBreakdown{Available: true, Segments: []usagecost.ModelTrendSegment{
			{ModelKey: modelID, DisplayName: &modelDisplay, Tokens: *trend[0].Totals.TotalTokens.Value},
		}}
	}
	models := make([]usagecost.UsageModelItem, 3)
	for i := range models {
		id := fmt.Sprintf("%s-%d", modelID, i)
		disp := fmt.Sprintf("%s %d", modelDisplay, i)
		models[i] = usagecost.UsageModelItem{
			DimensionKey: id,
			Model: usagecost.AttributionValue{
				ID: &id, DisplayName: &disp, Confidence: "high", Source: "provider", Reason: "exact",
			},
			Totals: sampleUsageTotals(tb, int64(i+1)),
			Trend:  trend[:min(len(trend), 7)],
		}
	}

	timeline := make([]usagecost.ActivityTimelinePoint, 24)
	for i := range timeline {
		timeline[i] = usagecost.ActivityTimelinePoint{
			StartAtMS: mustKnown(tb, 1_760_000_000_000+int64(i)*3_600_000, basequery.NumericMilliseconds),
			EndAtMS:   mustKnown(tb, 1_760_000_000_000+int64(i+1)*3_600_000, basequery.NumericMilliseconds),
			Metrics: usagecost.ActivityMetrics{
				TotalTokens:  mustKnown(tb, int64(i*10_000), basequery.NumericTokens),
				SessionCount: mustKnown(tb, int64(i%4), basequery.NumericCount),
			},
		}
	}
	weekdayHours := make([]usagecost.ActivityWeekdayHourPoint, 14)
	for i := range weekdayHours {
		weekdayHours[i] = usagecost.ActivityWeekdayHourPoint{
			Weekday: (i % 7) + 1,
			Hour:    i,
			Metrics: usagecost.ActivityMetrics{
				TotalTokens:  mustKnown(tb, int64((i+1)*5_000), basequery.NumericTokens),
				SessionCount: mustKnown(tb, 1, basequery.NumericCount),
			},
		}
	}
	totalTok := int64(9_900_000)
	avgTok := int64(330_000)
	peakDate := "2026-01-15"
	peakTok := int64(750_000)
	cacheHitRate := 80.0

	return usagecost.UsageCostResponse{
		ProviderContext: agentprovider.Context{
			EffectiveProvider: agentprovider.AGY,
			Sources:           []string{"agy.conversation_steps"},
			Capabilities:      []string{"tokens", "estimated_cost"},
			Coverage: []agentprovider.Coverage{{
				Capability: "tokens", State: "available", Source: "agy.conversation_steps",
				Reason: "exact", ItemCount: &itemCount,
			}},
		},
		Meta:              meta,
		Range:             basequery.UTCTimeRange{StartAtMS: 1_760_000_000_000, EndAtMS: 1_791_536_000_000, TimeZone: "UTC"},
		ReportingTimeZone: "UTC",
		PricingSource:     &pricingSource,
		Currency:          &currency,
		PricingVersions:   []string{"v1", "v2"},
		Totals:            sampleUsageTotals(tb, 10),
		Trend:             trend,
		UnpricedReasons: []usagecost.ReasonCount{{
			Reason: pricing.CostReasonMissingPriceComponent,
			Count:  mustKnown(tb, 3, basequery.NumericCount),
		}},
		DegradedReason: &degraded,
		Models:         models,
		ActivityDistribution: &usagecost.ActivityDistribution{
			TimelineGranularity:   usagecost.TrendHour,
			Timeline:              timeline,
			WeekdayHours:          weekdayHours,
			TimelineBucketMinutes: 60,
		},
		ReportedUSDMicros:       &reported,
		ReportedCostSource:      &reportedSource,
		DataAsOfMS:              &dataAsOf,
		CursorTokenFeeUSDMicros: &cursorFee,
		CursorBilling: &usagecost.CursorBillingSummary{
			BillingCycleStartAtMS: mustKnown(tb, 1_759_000_000_000, basequery.NumericMilliseconds),
			BillingCycleEndAtMS:   mustKnown(tb, 1_761_592_000_000, basequery.NumericMilliseconds),
			TotalSpendUSDMicros:   mustKnown(tb, 12_000_000, basequery.NumericMicroUSD),
			IncludedUSDMicros:     mustKnown(tb, 20_000_000, basequery.NumericMicroUSD),
			BonusUSDMicros:        mustKnown(tb, 0, basequery.NumericMicroUSD),
			RemainingUSDMicros:    mustKnown(tb, 8_000_000, basequery.NumericMicroUSD),
			LimitUSDMicros:        mustKnown(tb, 50_000_000, basequery.NumericMicroUSD),
		},
		CursorUsagePools: []usagecost.CursorUsagePoolSummary{{
			PoolID:                  "cursor.models",
			Totals:                  sampleUsageTotals(tb, 2),
			ReportedUSDMicros:       mustKnown(tb, 1_000_000, basequery.NumericMicroUSD),
			CursorTokenFeeUSDMicros: mustKnown(tb, 50_000, basequery.NumericMicroUSD),
		}},
		ActivitySummary: &usagecost.ActivitySummary{
			ActiveDays:             30,
			CurrentStreakDays:      5,
			LongestStreakDays:      12,
			TotalDays:              int32(days),
			TotalTokens:            &totalTok,
			AverageActiveDayTokens: &avgTok,
			PeakDayDate:            &peakDate,
			PeakDayTokens:          &peakTok,
		},
		CacheHitRate: &cacheHitRate,
	}
}

func sampleMinimalUsageCostResponse(tb testing.TB) usagecost.UsageCostResponse {
	tb.Helper()
	meta, err := basequery.NewResponseMeta(basequery.ResponseComplete, nil, nil)
	if err != nil {
		tb.Fatal(err)
	}
	emptyPtr := ""
	return usagecost.UsageCostResponse{
		Meta:              meta,
		Range:             basequery.UTCTimeRange{StartAtMS: 100, EndAtMS: 200, TimeZone: "UTC"},
		ReportingTimeZone: "UTC",
		PricingSource:     &emptyPtr,
		Totals:            sampleZeroUsageTotals(tb),
	}
}

func sampleRichDashboardSummaryResponse(tb testing.TB, activityDays int) dashboardsummary.Response {
	tb.Helper()
	meta, err := basequery.NewResponseMeta(basequery.ResponseComplete, nil, nil)
	if err != nil {
		tb.Fatal(err)
	}
	meta.Version = dashboardsummary.ContractVersion
	usage := sampleRichUsageCostResponse(tb, 14)
	quota := sampleRichQuotaCurrentResponse()

	providerNames := []string{agentprovider.Codex, agentprovider.Cursor, agentprovider.Grok, agentprovider.DSH, agentprovider.AGY}
	slices := make([]dashboardsummary.ProviderSlice, len(providerNames))
	distribution := make([]dashboardsummary.ProviderShare, len(providerNames))
	quotas := make([]dashboardsummary.QuotaCard, len(providerNames))
	actCov := make([]dashboardsummary.ActivityProviderCoverage, len(providerNames))
	for i, name := range providerNames {
		ctx := usage.ProviderContext
		ctx.EffectiveProvider = name
		slices[i] = dashboardsummary.ProviderSlice{
			Provider:           name,
			ProviderContext:    ctx,
			CoverageState:      dashboardsummary.CoverageComplete,
			Totals:             sampleUsageTotals(tb, int64(i+1)),
			Trend:              usage.Trend[:7],
			Models:             usage.Models,
			ReportedUSDMicros:  usage.ReportedUSDMicros,
			ReportedCostSource: usage.ReportedCostSource,
			DataAsOfMS:         usage.DataAsOfMS,
			DegradedReason:     usage.DegradedReason,
			CostState:          dashboardsummary.CoverageComplete,
			ModelCount:         int32(len(usage.Models)),
		}
		distribution[i] = dashboardsummary.ProviderShare{
			Provider:           name,
			TotalTokens:        mustKnown(tb, int64((i+1)*1_000_000), basequery.NumericTokens),
			EstimatedUSDMicros: mustKnown(tb, int64((i+1)*250_000), basequery.NumericMicroUSD),
		}
		quotas[i] = dashboardsummary.QuotaCard{
			Provider:        name,
			ProviderContext: ctx,
			CoverageState:   dashboardsummary.CoverageComplete,
			Meta:            quota.Meta,
			Current:         quota.Current,
		}
		actCov[i] = dashboardsummary.ActivityProviderCoverage{
			Provider:      name,
			CoverageState: dashboardsummary.CoverageComplete,
		}
	}

	makeTrend := func(n int) []dashboardsummary.TrendPoint {
		pts := make([]dashboardsummary.TrendPoint, n)
		for i := 0; i < n; i++ {
			pts[i] = dashboardsummary.TrendPoint{
				Key:                fmt.Sprintf("2026-%02d-%02d", (i/28)%12+1, (i%28)+1),
				StartAtMS:          mustKnown(tb, 1_760_000_000_000+int64(i)*86_400_000, basequery.NumericMilliseconds),
				EndAtMS:            mustKnown(tb, 1_760_000_000_000+int64(i+1)*86_400_000, basequery.NumericMilliseconds),
				TotalTokens:        mustKnown(tb, int64((i%7+1)*50_000), basequery.NumericTokens),
				EstimatedUSDMicros: mustKnown(tb, int64((i%7+1)*10_000), basequery.NumericMicroUSD),
				Shares:             distribution,
			}
		}
		return pts
	}
	modelID := "gpt-6.1-sol"
	modelName := "GPT-6.1 Sol"
	totalTok := int64(50_000_000)
	avgTok := int64(250_000)
	peakDate := "2026-06-15"
	peakTok := int64(1_200_000)

	return dashboardsummary.Response{
		Meta:              meta,
		Range:             usage.Range,
		ReportingTimeZone: "UTC",
		Coverage: dashboardsummary.Coverage{
			KnownProviderCount:     5,
			KnownCostProviderCount: 5,
			TotalProviderCount:     5,
			TokenState:             dashboardsummary.CoverageComplete,
			CostState:              dashboardsummary.CoverageComplete,
			OverallState:           dashboardsummary.CoverageComplete,
		},
		Totals: dashboardsummary.Totals{
			TotalTokens:         mustKnown(tb, 15_000_000, basequery.NumericTokens),
			EstimatedUSDMicros:  mustKnown(tb, 3_750_000, basequery.NumericMicroUSD),
			ActiveProviderCount: mustKnown(tb, 5, basequery.NumericCount),
		},
		Providers:    slices,
		Trend:        makeTrend(14),
		Distribution: distribution,
		Models: []dashboardsummary.ModelItem{{
			Provider:     agentprovider.Codex,
			DimensionKey: "codex:gpt-6.1-sol",
			Model: usagecost.AttributionValue{
				ID: &modelID, DisplayName: &modelName, Confidence: "high", Source: "codex", Reason: "exact",
			},
			Totals: sampleUsageTotals(tb, 4),
		}},
		Quotas:                   quotas,
		UsageGeneration:          42,
		QuotaGeneration:          19,
		ActivityRange:            usage.Range,
		ActivityCoverageState:    dashboardsummary.CoverageComplete,
		Activity:                 makeTrend(activityDays),
		ActivityProviderCoverage: actCov,
		ActivitySummary: &usagecost.ActivitySummary{
			ActiveDays:             200,
			CurrentStreakDays:      14,
			LongestStreakDays:      45,
			TotalDays:              int32(activityDays),
			TotalTokens:            &totalTok,
			AverageActiveDayTokens: &avgTok,
			PeakDayDate:            &peakDate,
			PeakDayTokens:          &peakTok,
		},
	}
}

func sampleMinimalDashboardSummaryResponse(tb testing.TB) dashboardsummary.Response {
	tb.Helper()
	meta, err := basequery.NewResponseMeta(basequery.ResponseComplete, nil, nil)
	if err != nil {
		tb.Fatal(err)
	}
	return dashboardsummary.Response{
		Meta:              meta,
		Range:             basequery.UTCTimeRange{StartAtMS: 100, EndAtMS: 200, TimeZone: "UTC"},
		ReportingTimeZone: "UTC",
		Totals: dashboardsummary.Totals{
			TotalTokens:         mustKnown(tb, 0, basequery.NumericTokens),
			EstimatedUSDMicros:  mustKnown(tb, 0, basequery.NumericMicroUSD),
			ActiveProviderCount: mustKnown(tb, 0, basequery.NumericCount),
		},
		ActivityRange:         basequery.UTCTimeRange{StartAtMS: 100, EndAtMS: 200, TimeZone: "UTC"},
		ActivityCoverageState: dashboardsummary.CoverageEmpty,
	}
}

func sampleRichQuotaCurrentResponse() runtimeinfo.QuotaCurrentResponse {
	used1 := 35.5
	rem1 := 64.5
	used2 := 100.0
	rem2 := 0.0
	mins5h := int64(300)
	minsWeek := int64(10_080)
	resetFuture := int64(1_760_010_000_000)
	resetPast := int64(1_759_990_000_000)
	evaluatedAt := int64(1_760_000_000_000)
	resetRem := resetFuture - evaluatedAt
	gen := resetFuture
	src := store.QuotaSourceAGYLS
	unknownReas := quotaquery.CurrentUnknownNeverLoaded
	rejReas := store.QuotaReasonResetNotFuture
	failCode := store.SourceFailureHTTP429
	refReas := store.RefreshReasonStartup
	refTrig := store.RefreshTriggerManual
	nameGemini := "Gemini"
	nameClaude := "Claude & GPT"
	scope := "acct-scope-1"
	balance := "12.5"
	hasCredits := true
	unlimited := false
	availCount := int64(2)
	cumRem := int64(7_200_000)
	nextExp := int64(1_760_050_000_000)
	lastFail := int64(1_759_999_000_000)
	itemCount := int64(4)

	resp := runtimeinfo.QuotaCurrentResponse{
		Meta: basequery.ResponseMeta{
			Version: basequery.ContractVersion,
			Status:  basequery.ResponseComplete,
		},
		ProviderContext: agentprovider.Context{
			EffectiveProvider: agentprovider.AGY,
			Sources:           []string{"agy.ls_rpc"},
			Capabilities:      []string{"quota"},
			Coverage: []agentprovider.Coverage{{
				Capability: "quota", State: "available", Source: "agy.ls_rpc",
				Reason: "exact", ItemCount: &itemCount,
			}},
		},
		Current: quotaquery.CurrentResponse{
			Version:       quotaquery.CurrentContractVersion,
			AccountScope:  scope,
			EvaluatedAtMS: evaluatedAt,
			Binding: &store.CodexAccountBinding{
				State:             store.CodexAccountBindingConfirmed,
				AccountScope:      &scope,
				BindingGeneration: 7,
				ObservedAtMS:      evaluatedAt,
				Reason:            store.CodexAccountBindingReasonStable,
			},
			PaidCredits: []creditbalance.View{{
				Snapshot: creditbalance.Snapshot{
					LimitID:      "codex",
					State:        "known",
					Balance:      &balance,
					HasCredits:   &hasCredits,
					Unlimited:    &unlimited,
					ObservedAtMS: evaluatedAt,
				},
				Freshness:        "fresh",
				CheckedAtMS:      evaluatedAt,
				ConsumptionState: "steady",
				History: []creditbalance.Point{{
					ObservedAtMS: evaluatedAt - 86_400_000,
					Balance:      &balance,
					Unlimited:    true,
				}},
			}},
			Windows: []quotaquery.CurrentWindow{
				{
					WindowKind:       store.QuotaWindowPrimary,
					LimitID:          "agy.gemini",
					LimitName:        &nameGemini,
					UsedPercent:      &used1,
					RemainingPercent: &rem1,
					WindowMinutes:    &mins5h,
					ResetsAtMS:       &resetFuture,
					ResetRemainingMS: &resetRem,
					WindowGeneration: &gen,
					SelectedSource:   &src,
					Freshness:        store.QuotaCurrentFresh,
					Conflict:         store.QuotaConflictNone,
					ExplanationCode:  store.QuotaExplanationTrusted,
					LastSuccessAtMS:  &evaluatedAt,
					LastAttemptAtMS:  &evaluatedAt,
					Explanations: []quotaquery.CurrentExplanation{{
						ObservationID:    "obs-1",
						Source:           src,
						UsedPercent:      &used1,
						RemainingPercent: &rem1,
						WindowMinutes:    &mins5h,
						ResetsAtMS:       &resetFuture,
						WindowGeneration: &gen,
						ObservedAtMS:     evaluatedAt,
						Validity:         store.QuotaValidityAccepted,
						Disposition:      store.QuotaEvidenceSelected,
						Reason:           &rejReas,
						ExplanationCode:  store.QuotaExplanationTrusted,
					}},
				},
				{
					WindowKind:       store.QuotaWindowSecondary,
					LimitID:          "agy.claude_gpt",
					LimitName:        &nameClaude,
					UsedPercent:      &used2,
					RemainingPercent: &rem2,
					WindowMinutes:    &minsWeek,
					ResetsAtMS:       &resetPast,
					WindowGeneration: &resetPast,
					SelectedSource:   &src,
					Freshness:        store.QuotaCurrentExpiredUnknown,
					Conflict:         store.QuotaConflictPresent,
					ExplanationCode:  store.QuotaExplanationExpired,
					UnknownReason:    &unknownReas,
					LastSuccessAtMS:  &resetPast,
					LastAttemptAtMS:  &evaluatedAt,
				},
			},
			Sources: []quotaquery.CurrentSource{{
				Source:              quotaquery.CurrentSourceAGYLS,
				LastObservedAtMS:    &evaluatedAt,
				LastSuccessAtMS:     &evaluatedAt,
				LastAttemptAtMS:     &evaluatedAt,
				Freshness:           store.SourceFreshnessCurrent,
				FailureCode:         &failCode,
				SelectedWindowCount: 2,
				ConflictWindowCount: 1,
				UnknownReason:       &unknownReas,
			}},
			NextReset: quotaquery.CurrentNextReset{
				AtMS:               &resetFuture,
				RemainingMS:        &resetRem,
				TrustedWindowCount: 1,
				UnknownReason:      &unknownReas,
			},
			ResetCredits: quotaquery.CurrentResetCredits{
				AvailableCount:        &availCount,
				CumulativeRemainingMS: &cumRem,
				NextExpiresAtMS:       &nextExp,
				LastSuccessAtMS:       &evaluatedAt,
				LastAttemptAtMS:       &evaluatedAt,
				Freshness:             store.SourceFreshnessCurrent,
				FailureCode:           &failCode,
				DetailsState:          store.ResetCreditDetailsComplete,
				UnknownReason:         &unknownReas,
				Items: []quotaquery.CurrentResetCreditItem{{
					Status:       store.ResetCreditAvailable,
					Type:         store.ResetCreditType("earned"),
					GrantedAtMS:  evaluatedAt - 1000,
					ExpiresAtMS:  &nextExp,
					RedeemedAtMS: &evaluatedAt,
					RemainingMS:  &cumRem,
				}},
			},
			Refresh: quotaquery.CurrentRefresh{
				Quota: quotaquery.CurrentRefreshStatus{
					State:            quotaquery.CurrentRefreshScheduled,
					NextDueAtMS:      &resetFuture,
					Reason:           &refReas,
					LastManualAtMS:   &evaluatedAt,
					ActiveTrigger:    &refTrig,
					ClaimStartedAtMS: &evaluatedAt,
					ClaimExpiresAtMS: &resetFuture,
				},
				ResetCredits: quotaquery.CurrentRefreshStatus{
					State:         quotaquery.CurrentRefreshDisabled,
					UnknownReason: &unknownReas,
				},
				Runtime: &quotaquery.RefreshRuntimeStatus{
					State:              "degraded",
					FailureStage:       "fetch",
					FailureReason:      "timeout",
					LastFailureAtMS:    &lastFail,
					DiagnosticsDropped: 3,
				},
			},
		},
	}
	runtimeinfo.NormalizeQuotaCurrentResponse(&resp)
	return resp
}

func sampleMinimalQuotaCurrentResponse() runtimeinfo.QuotaCurrentResponse {
	return runtimeinfo.QuotaCurrentResponse{
		Meta: basequery.ResponseMeta{Version: basequery.ContractVersion, Status: basequery.ResponseComplete},
		Current: quotaquery.CurrentResponse{
			Version: quotaquery.CurrentContractVersion,
			Binding: &store.CodexAccountBinding{State: store.CodexAccountBindingUnknown},
			Refresh: quotaquery.CurrentRefresh{
				Runtime: &quotaquery.RefreshRuntimeStatus{State: "idle"},
			},
		},
	}
}

func sampleRichQuotaPaceResponse() runtimeinfo.QuotaPaceResponse {
	start := int64(1_760_000_000_000)
	reset := start + 300*60_000
	mins := int64(300)
	gen := reset
	used := 42.5
	rem := 57.5
	elapsed := 50.0
	delta := 7.5
	exhaust := start + 240*60_000
	lead := int64(60 * 60_000)
	prevRem := 60.0
	medRem := 55.0
	paceUnknown := quotaquery.PaceUnknownEvidenceSparse
	scope := "acct-1"

	points := make([]quotaquery.PacePoint, 20)
	for i := range points {
		el := float64(i) * 2.5
		u := float64(i) * 2.1
		points[i] = quotaquery.PacePoint{
			ObservedAtMS:     start + int64(i)*300_000,
			ElapsedPercent:   el,
			UsedPercent:      u,
			RemainingPercent: 100 - u,
			LinkedHistory:    i%2 == 0,
		}
	}
	cycle := quotaquery.PaceCycle{
		WindowGeneration: gen - 300*60_000,
		WindowStartAtMS:  start - 300*60_000,
		ResetsAtMS:       start,
		Complete:         true,
		Points:           points[:10],
	}
	band := make([]quotaquery.PaceHistoryBandPoint, 10)
	for i := range band {
		band[i] = quotaquery.PaceHistoryBandPoint{
			ElapsedPercent:   float64(i) * 10,
			MedianRemaining:  100 - float64(i)*8,
			MinimumRemaining: 100 - float64(i)*10,
			MaximumRemaining: 100 - float64(i)*5,
			CycleCount:       4,
		}
	}
	return runtimeinfo.QuotaPaceResponse{
		Meta:            basequery.ResponseMeta{Version: basequery.ContractVersion, Status: basequery.ResponseComplete},
		ProviderContext: agentprovider.CodexContext(),
		Pace: quotaquery.PaceResponse{
			Version:       quotaquery.PaceContractVersion,
			AccountScope:  scope,
			EvaluatedAtMS: start + 150*60_000,
			Binding: &store.CodexAccountBinding{
				State:             store.CodexAccountBindingConfirmed,
				AccountScope:      &scope,
				BindingGeneration: 2,
				ObservedAtMS:      start,
			},
			Windows: []quotaquery.PaceWindow{{
				WindowKind:       store.QuotaWindowPrimary,
				LimitID:          "codex",
				WindowStartAtMS:  &start,
				ResetsAtMS:       &reset,
				WindowMinutes:    &mins,
				WindowGeneration: &gen,
				UsedPercent:      &used,
				RemainingPercent: &rem,
				ElapsedPercent:   &elapsed,
				PaceDeltaPP:      &delta,
				Forecast: quotaquery.PaceForecast{
					State:             quotaquery.PaceForecastAtRisk,
					Method:            quotaquery.PaceForecastMethodRecentTheilSen,
					ExhaustAtMS:       &exhaust,
					LeadBeforeResetMS: &lead,
					EvidenceCount:     20,
					EvidenceSpanMS:    6_000_000,
					UnknownReason:     &paceUnknown,
				},
				CurrentPoints:                   points,
				PreviousCycle:                   &cycle,
				HistoricalCycles:                []quotaquery.PaceCycle{cycle, cycle},
				HistoryBand:                     band,
				HistoryCycleCount:               4,
				PreviousRemainingAtElapsed:      &prevRem,
				HistoryMedianRemainingAtElapsed: &medRem,
				UnknownReason:                   &paceUnknown,
			}},
			UnknownReason: &paceUnknown,
		},
	}
}

func sampleRichSessionListResponse(tb testing.TB, count int) usagecost.SessionListResponse {
	tb.Helper()
	cursor := "next-session-cursor"
	meta, err := basequery.NewResponseMeta(
		basequery.ResponseComplete,
		&basequery.PageInfo{Limit: count, HasMore: true, NextCursor: &cursor},
		nil,
	)
	if err != nil {
		tb.Fatal(err)
	}
	pricingSource := "openai-api"
	currency := "USD"
	degraded := usagecost.DegradedRollupAmbiguous
	items := make([]usagecost.SessionItem, count)
	for i := range items {
		projID := fmt.Sprintf("proj-%d", i%5)
		projName := fmt.Sprintf("Project %d", i%5)
		modID := "gpt-6.1-sol"
		modName := "GPT-6.1 Sol"
		cacheRate := mustKnown(tb, 8_250, basequery.NumericBasisPoints)
		var tp *usagecost.ThroughputStats
		if i%2 == 0 {
			tp = &usagecost.ThroughputStats{
				AverageOutputMilliTPS: mustKnown(tb, 45_200, basequery.NumericMilliTPS),
				OutputTokens:          mustKnown(tb, 50_000, basequery.NumericTokens),
				ActiveDurationMS:      mustKnown(tb, 1_106_000, basequery.NumericMilliseconds),
				IncludedTurns:         mustKnown(tb, 10, basequery.NumericCount),
				ExcludedTurns:         mustKnown(tb, 1, basequery.NumericCount),
				OpenTurns:             mustKnown(tb, 0, basequery.NumericCount),
				UnattributedEvents:    mustKnown(tb, 0, basequery.NumericCount),
				Status:                "known",
				Reason:                "ok",
				DurationSource:        "turn_timestamps",
				Basis:                 "closed_turn_lifetime_output",
			}
		}
		items[i] = usagecost.SessionItem{
			CacheHitRate:    &cacheRate,
			Throughput:      tp,
			SessionID:       fmt.Sprintf("session-%03d", i),
			DisplayTitle:    fmt.Sprintf("Session title %d", i),
			TitleConfidence: "high",
			TitleSource:     "provider_metadata",
			TitleReason:     "role:subagent",
			Project: usagecost.AttributionValue{
				ID: &projID, DisplayName: &projName, Confidence: "high", Source: "workspace", Reason: "path_redacted",
			},
			Model: usagecost.AttributionValue{
				ID: &modID, DisplayName: &modName, Confidence: "high", Source: "provider", Reason: "exact",
			},
			Activity:       "idle",
			LastActivityAt: mustKnown(tb, 1_760_000_000_000+int64(i)*1000, basequery.NumericMilliseconds),
			Totals:         sampleUsageTotals(tb, int64(i%4+1)),
		}
	}
	return usagecost.SessionListResponse{
		ProviderContext: agentprovider.CodexContext(),
		Meta:            meta,
		PricingSource:   &pricingSource,
		Currency:        &currency,
		Items:           items,
		MatchedCount:    mustKnown(tb, int64(count*2), basequery.NumericCount),
		MatchedTotals:   sampleUsageTotals(tb, int64(count*2)),
		PageTotals:      sampleUsageTotals(tb, int64(count)),
		DegradedReason:  &degraded,
	}
}

func sampleMinimalSessionListResponse(tb testing.TB) usagecost.SessionListResponse {
	tb.Helper()
	meta, err := basequery.NewResponseMeta(basequery.ResponseComplete, nil, nil)
	if err != nil {
		tb.Fatal(err)
	}
	return usagecost.SessionListResponse{
		Meta:          meta,
		MatchedCount:  mustKnown(tb, 0, basequery.NumericCount),
		MatchedTotals: sampleZeroUsageTotals(tb),
		PageTotals:    sampleZeroUsageTotals(tb),
	}
}

func sampleRichProjectListResponse(tb testing.TB, count int) usagecost.ProjectListResponse {
	tb.Helper()
	meta, err := basequery.NewResponseMeta(basequery.ResponseComplete, nil, nil)
	if err != nil {
		tb.Fatal(err)
	}
	pricingSource := "openai-api"
	currency := "USD"
	items := make([]usagecost.ProjectItem, count)
	for i := range items {
		projID := fmt.Sprintf("proj-%03d", i)
		projName := fmt.Sprintf("Project %d", i)
		daily := make([]usagecost.ProjectDailyPoint, 7)
		for d := range daily {
			daily[d] = usagecost.ProjectDailyPoint{
				BucketStartAt: mustKnown(tb, 1_760_000_000_000+int64(d)*86_400_000, basequery.NumericMilliseconds),
				Confidence:    "high",
				Source:        "workspace",
				Reason:        "exact",
				Totals:        sampleUsageTotals(tb, int64(d+1)),
			}
		}
		items[i] = usagecost.ProjectItem{
			DimensionKey: projID,
			Project: usagecost.AttributionValue{
				ID: &projID, DisplayName: &projName, Confidence: "high", Source: "workspace", Reason: "path_redacted",
			},
			SessionCount: mustKnown(tb, int64(i+1), basequery.NumericCount),
			Trend:        daily,
			Totals:       sampleUsageTotals(tb, int64(i+1)),
		}
	}
	return usagecost.ProjectListResponse{
		ProviderContext:   agentprovider.CodexContext(),
		Meta:              meta,
		Range:             basequery.UTCTimeRange{StartAtMS: 1_760_000_000_000, EndAtMS: 1_760_604_800_000, TimeZone: "UTC"},
		ReportingTimeZone: "UTC",
		PricingSource:     &pricingSource,
		Currency:          &currency,
		PricingVersions:   []string{"openai-api-2026-10-26"},
		Items:             items,
		MatchedCount:      mustKnown(tb, int64(count), basequery.NumericCount),
		GlobalTotals:      sampleUsageTotals(tb, int64(count*2)),
		MatchedTotals:     sampleUsageTotals(tb, int64(count)),
		PageTotals:        sampleUsageTotals(tb, int64(count)),
	}
}

func sampleMinimalProjectListResponse(tb testing.TB) usagecost.ProjectListResponse {
	tb.Helper()
	meta, err := basequery.NewResponseMeta(basequery.ResponseComplete, nil, nil)
	if err != nil {
		tb.Fatal(err)
	}
	return usagecost.ProjectListResponse{
		Meta:              meta,
		Range:             basequery.UTCTimeRange{StartAtMS: 100, EndAtMS: 200, TimeZone: "UTC"},
		ReportingTimeZone: "UTC",
		MatchedCount:      mustKnown(tb, 0, basequery.NumericCount),
		GlobalTotals:      sampleZeroUsageTotals(tb),
		MatchedTotals:     sampleZeroUsageTotals(tb),
		PageTotals:        sampleZeroUsageTotals(tb),
	}
}

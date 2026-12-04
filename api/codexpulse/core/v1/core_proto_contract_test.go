package corev1_test

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"

	corev1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/core/v1"
)

// 测试 CoreService contract 在迁移场景下暴露完整业务面，并排除桌面平台职责。
func TestCoreProtoExposesExactRPCSurface(t *testing.T) {
	content := readCoreProto(t)
	service := regexp.MustCompile(`(?s)service CoreService\s*\{(.*?)\n\}`).FindStringSubmatch(content)
	if len(service) != 2 {
		t.Fatal("core.proto does not define CoreService")
	}
	matches := regexp.MustCompile(`(?m)^\s*rpc\s+([A-Za-z0-9_]+)\s*\(`).FindAllStringSubmatch(service[1], -1)
	got := make([]string, 0, len(matches))
	for _, match := range matches {
		got = append(got, match[1])
	}
	sort.Strings(got)
	want := []string{
		"APICredentialStatus", "APISubscriptionsCurrent", "AccountSnapshot", "AnalyzeSessionIndexRepair", "Bootstrap", "ConfirmHomeSwitch", "Contracts", "CreateCodexSubscriptionAccount", "DataHealth",
		"ReportingStatus", "PairReporting", "ConfigureReporting", "SyncReportingNow", "FullSyncReporting",
		"ListCodexAccountQuotas", "ClearCodexAccountQuotaHistory", "LinkLegacyQuotaHistory", "UnlinkLegacyQuotaHistory",
		"DashboardSummary", "DeleteCodexSubscriptionAccount",
		"Handshake", "Health", "HealthProjection", "InvocationUsage", "Job", "LinkCodexSubscriptionAccount", "ListCodexSubscriptionAccounts", "ListHealth", "ListJobs", "ListProjects",
		"ListSessions", "ListSources", "MigrationRecoveryCancel", "MigrationRecoveryConfirm",
		"MigrationRecoveryExit", "MigrationRecoveryPrepare", "MigrationRecoveryRetry",
		"MigrationRecoveryState", "NotifyLifecycle", "PlanHomeSwitch", "ProjectDetail", "QuotaCurrent",
		"PricingCatalogCurrent", "QuotaPace", "RecoverHomeSwitch", "RequestProviderRefresh", "RequestQuotaRefresh", "RunRuntimeAction", "SessionDetail", "Settings",
		"Shutdown", "Source", "SubscribeInvalidations", "UnlinkCodexSubscriptionAccount", "UpdateAPICredential", "UpdateCodexSubscriptionAccount", "UpdateSettings", "UsageCost",
	}
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("CoreService RPCs = %v, want %v", got, want)
	}
	for _, forbidden := range []string{
		"CheckForUpdates", "DownloadUpdate", "InstallUpdate", "CancelUpdate", "SkipUpdate", "SnoozeUpdate",
		"Window", "Tray", "Popover",
	} {
		if strings.Contains(service[1], forbidden) {
			t.Fatalf("CoreService unexpectedly exposes desktop concern %q", forbidden)
		}
	}
}

// 测试 NumericValue 在 Protobuf 中独立表达真实零与 unknown，而不是依赖 scalar 默认值。
func TestCoreProtoPreservesPresenceAndContentFreeErrors(t *testing.T) {
	content := readCoreProto(t)
	for _, pattern := range []string{
		`(?s)message NumericValue\s*\{.*optional int64 value\s*=.*optional string unknown_reason\s*=`,
		`(?s)message ResponseMeta\s*\{.*string status\s*=.*repeated Issue issues\s*=`,
		`(?s)message ErrorDetail\s*\{.*string code\s*=.*string message_key\s*=.*optional string field\s*=.*bool retryable\s*=`,
		`(?s)message HandshakeResponse\s*\{.*string contract_version\s*=.*string transport\s*=`,
		`(?s)message QueryInvalidationEvent\s*\{.*string version\s*=.*string domain\s*=.*uint64 sequence\s*=`,
		`(?s)message QueryRequest\s*\{.*optional LocalDateRange time_range\s*=\s*4\s*;.*optional UTCTimeRange exact_time_range\s*=\s*5\s*;`,
		`(?s)message UsageModelItem\s*\{.*string dimension_key\s*=.*AttributionValue model\s*=.*UsageTotals totals\s*=\s*3\s*;.*repeated TrendPoint trend\s*=\s*4\s*;`,
		`(?s)message UsageCostRequest\s*\{.*LocalDateRange range\s*=\s*1\s*;.*string granularity\s*=\s*2\s*;.*optional UTCTimeRange exact_range\s*=\s*3\s*;.*bool include_activity_distribution\s*=\s*4\s*;`,
		`(?s)message ProjectDetailRequest\s*\{.*LocalDateRange range\s*=\s*2\s*;.*optional UTCTimeRange exact_range\s*=\s*5\s*;`,
		`(?s)message ActivityMetrics\s*\{.*NumericValue total_tokens\s*=\s*1\s*;.*NumericValue session_count\s*=\s*2\s*;`,
		`(?s)message ActivityTimelinePoint\s*\{.*NumericValue start_at_ms\s*=\s*1\s*;.*NumericValue end_at_ms\s*=\s*2\s*;.*ActivityMetrics metrics\s*=\s*3\s*;`,
		`(?s)message ActivityWeekdayHourPoint\s*\{.*int32 weekday\s*=\s*1\s*;.*int32 hour\s*=\s*2\s*;.*ActivityMetrics metrics\s*=\s*3\s*;`,
		`(?s)message ActivityDistribution\s*\{.*string timeline_granularity\s*=\s*1\s*;.*repeated ActivityTimelinePoint timeline\s*=\s*2\s*;.*repeated ActivityWeekdayHourPoint weekday_hours\s*=\s*3\s*;.*int32 timeline_bucket_minutes\s*=\s*4\s*;`,
		`(?s)message UsageCostResponse\s*\{.*repeated UsageModelItem models\s*=\s*11\s*;.*ActivityDistribution activity_distribution\s*=\s*12\s*;`,
		`(?s)message DashboardSummaryRequest\s*\{.*LocalDateRange range\s*=\s*1\s*;.*string granularity\s*=\s*2\s*;.*optional UTCTimeRange exact_range\s*=\s*3\s*;.*LocalDateRange activity_range\s*=\s*5\s*;`,
		`(?s)message DashboardSummaryResponse\s*\{.*DashboardSummaryCoverage coverage\s*=\s*4\s*;.*repeated DashboardSummaryProviderSlice providers\s*=\s*6\s*;.*repeated DashboardSummaryQuotaCard quotas\s*=\s*10\s*;.*UTCTimeRange activity_range\s*=\s*13\s*;.*repeated DashboardSummaryTrendPoint activity\s*=\s*15\s*;.*repeated DashboardSummaryActivityProviderCoverage activity_provider_coverage\s*=\s*16\s*;`,
		`(?s)message DashboardSummaryCoverage\s*\{.*int32 known_provider_count\s*=\s*1\s*;.*int32 known_cost_provider_count\s*=\s*6\s*;`,
		`(?s)message DashboardSummaryProviderSlice\s*\{.*string provider\s*=\s*1\s*;.*ProviderContext provider_context\s*=\s*2\s*;.*string coverage_state\s*=\s*3\s*;.*NumericValue reported_usd_micros\s*=\s*7\s*;.*int32 model_count\s*=\s*12\s*;`,
		`(?s)message ContractsResponse\s*\{.*string dashboard_summary_version\s*=\s*10\s*;.*string codex_pro_tier_version\s*=\s*11\s*;.*string codex_subscription_accounts_version\s*=\s*12\s*;.*string provider_control_version\s*=\s*13\s*;`,
		`(?s)message InvocationUsageRequest\s*\{.*UTCTimeRange range\s*=\s*1\s*;.*string source_class\s*=\s*3\s*;.*int32 top_limit\s*=\s*4\s*;`,
		`(?s)message InvocationUsageResponse\s*\{.*InvocationTotals totals\s*=\s*5\s*;.*repeated ToolUsageItem tools\s*=\s*7\s*;.*repeated SkillUsageItem skills\s*=\s*8\s*;.*InvocationCoverage coverage\s*=\s*9\s*;`,
		`(?s)message PricingCatalogCurrentRequest\s*\{.*ProviderScope provider\s*=\s*1\s*;.*\}`,
		`(?s)message ModelReferencePrice\s*\{.*string model_id\s*=\s*1\s*;.*NumericValue input_micros\s*=\s*2\s*;.*NumericValue cached_input_micros\s*=\s*3\s*;.*NumericValue output_micros\s*=\s*4\s*;.*NumericValue cache_write_micros\s*=\s*5\s*;`,
		`(?s)message PricingCatalogCurrentResponse\s*\{.*NumericValue evaluated_at_ms\s*=\s*2\s*;.*string pricing_version\s*=\s*3\s*;.*string basis\s*=\s*6\s*;.*NumericValue unit_tokens\s*=\s*7\s*;.*optional string source_url\s*=\s*10\s*;.*repeated ModelReferencePrice items\s*=\s*11\s*;.*ProviderContext provider_context\s*=\s*12\s*;`,
		`(?s)message SessionDetailResponse\s*\{.*reserved 11\s*;.*reserved "daily"\s*;.*repeated TrendPoint trend\s*=\s*12\s*;.*string trend_granularity\s*=\s*13\s*;`,
		`(?s)message CodexAccountIdentity\s*\{\s*string type\s*=\s*1\s*;\s*optional string email\s*=\s*2\s*;\s*optional string plan_type\s*=\s*3\s*;\s*\}`,
		`(?s)message CodexAccountBinding\s*\{\s*string state\s*=\s*1\s*;\s*optional string account_scope\s*=\s*2\s*;\s*uint64 binding_generation\s*=\s*3\s*;\s*int64 observed_at_ms\s*=\s*4\s*;\s*optional string reason\s*=\s*5\s*;\s*\}`,
		`(?s)enum CodexProTier\s*\{\s*CODEX_PRO_TIER_UNSPECIFIED\s*=\s*0\s*;\s*CODEX_PRO_TIER_5X\s*=\s*1\s*;\s*CODEX_PRO_TIER_20X\s*=\s*2\s*;\s*\}`,
		`(?s)enum CodexProTierState\s*\{\s*CODEX_PRO_TIER_STATE_UNSPECIFIED\s*=\s*0\s*;\s*CODEX_PRO_TIER_STATE_KNOWN\s*=\s*1\s*;\s*CODEX_PRO_TIER_STATE_PRO_UNKNOWN\s*=\s*2\s*;\s*CODEX_PRO_TIER_STATE_CONFLICT\s*=\s*3\s*;\s*CODEX_PRO_TIER_STATE_NOT_APPLICABLE\s*=\s*4\s*;\s*\}`,
		`(?s)message CodexProTierSnapshot\s*\{\s*CodexProTierState state\s*=\s*1\s*;\s*optional CodexProTier tier\s*=\s*2\s*;\s*string reason\s*=\s*3\s*;\s*\}`,
		`(?s)message AccountSnapshotRequest\s*\{\s*ProviderScope provider\s*=\s*1\s*;\s*int64 evaluated_at_ms\s*=\s*2\s*;\s*string time_zone\s*=\s*3\s*;\s*\}`,
		`(?s)message AccountSnapshotResponse\s*\{\s*optional CodexAccountIdentity account\s*=\s*1\s*;\s*optional CodexAccountBinding binding\s*=\s*2\s*;\s*optional CodexProTierSnapshot pro_tier\s*=\s*3\s*;\s*optional CodexSubscriptionAccount subscription\s*=\s*4\s*;\s*\}`,
		`(?s)enum CodexSubscriptionPlan\s*\{\s*CODEX_SUBSCRIPTION_PLAN_UNSPECIFIED\s*=\s*0\s*;.*CODEX_SUBSCRIPTION_PLAN_EDU\s*=\s*9\s*;`,
		`(?s)enum CodexSubscriptionAutomaticPlanState\s*\{\s*CODEX_SUBSCRIPTION_AUTOMATIC_PLAN_STATE_UNSPECIFIED\s*=\s*0\s*;.*CODEX_SUBSCRIPTION_AUTOMATIC_PLAN_STATE_CONFLICT\s*=\s*4\s*;`,
		`(?s)enum CodexSubscriptionValueSource\s*\{\s*CODEX_SUBSCRIPTION_VALUE_SOURCE_UNSPECIFIED\s*=\s*0\s*;.*CODEX_SUBSCRIPTION_VALUE_SOURCE_MANUAL\s*=\s*3\s*;`,
		`(?s)enum CodexSubscriptionDateKind\s*\{\s*CODEX_SUBSCRIPTION_DATE_KIND_UNSPECIFIED\s*=\s*0\s*;.*CODEX_SUBSCRIPTION_DATE_KIND_MEMBERSHIP_EXPIRY\s*=\s*2\s*;`,
		`(?s)enum CodexSubscriptionDateState\s*\{\s*CODEX_SUBSCRIPTION_DATE_STATE_UNSPECIFIED\s*=\s*0\s*;.*CODEX_SUBSCRIPTION_DATE_STATE_NEEDS_UPDATE\s*=\s*4\s*;`,
		`(?s)enum CodexSubscriptionAutomaticSource\s*\{\s*CODEX_SUBSCRIPTION_AUTOMATIC_SOURCE_UNSPECIFIED\s*=\s*0\s*;\s*CODEX_SUBSCRIPTION_AUTOMATIC_SOURCE_ACCOUNT_SANDWICH\s*=\s*1\s*;`,
		`(?s)enum CodexSubscriptionAutomaticDateCapability\s*\{\s*CODEX_SUBSCRIPTION_AUTOMATIC_DATE_CAPABILITY_UNSPECIFIED\s*=\s*0\s*;\s*CODEX_SUBSCRIPTION_AUTOMATIC_DATE_CAPABILITY_MANUAL_ONLY\s*=\s*1\s*;`,
		`(?s)enum CodexSubscriptionMutationResult\s*\{\s*CODEX_SUBSCRIPTION_MUTATION_RESULT_UNSPECIFIED\s*=\s*0\s*;.*CODEX_SUBSCRIPTION_MUTATION_RESULT_CONFLICT\s*=\s*3\s*;`,
		`(?s)message CodexSubscriptionAccount\s*\{\s*string account_id\s*=\s*1\s*;.*optional int64 link_revision\s*=\s*27\s*;`,
		`(?s)message CodexSubscriptionAccountsResponse\s*\{\s*string version\s*=\s*1\s*;.*CodexSubscriptionAutomaticDateCapability automatic_date_capability\s*=\s*4\s*;.*repeated CodexSubscriptionLinkCandidate link_candidates\s*=\s*6\s*;`,
		`(?s)message CodexSubscriptionManualFields\s*\{\s*optional string email\s*=\s*1\s*;.*optional CodexSubscriptionDateKind date_kind\s*=\s*5\s*;`,
		`(?s)message DeleteCodexSubscriptionAccountRequest\s*\{\s*string account_id\s*=\s*1\s*;\s*optional int64 expected_detected_revision\s*=\s*2\s*;\s*optional int64 expected_manual_revision\s*=\s*3\s*;\s*optional int64 expected_link_revision\s*=\s*4\s*;\s*\}`,
		`(?s)message CodexSubscriptionMutationReceipt\s*\{\s*CodexSubscriptionMutationResult result\s*=\s*1\s*;\s*optional string reason\s*=\s*2\s*;\s*optional CodexSubscriptionAccount account\s*=\s*3\s*;`,
		`(?s)message QuotaPaceForecast\s*\{.*string state\s*=\s*1\s*;.*optional int64 exhaust_at_ms\s*=\s*3\s*;.*optional int64 lead_before_reset_ms\s*=\s*4\s*;`,
		`(?s)message QuotaPaceWindow\s*\{.*optional double pace_delta_pp\s*=\s*10\s*;.*QuotaPaceForecast forecast\s*=\s*11\s*;.*repeated QuotaPaceCycle historical_cycles\s*=\s*14\s*;.*repeated QuotaPaceHistoryBandPoint history_band\s*=\s*15\s*;`,
		`(?s)message QuotaCurrentRequest\s*\{.*int64 evaluated_at_ms\s*=\s*1\s*;.*ProviderScope provider\s*=\s*2\s*;`,
		`(?s)message CurrentQuota\s*\{.*CurrentRefresh refresh\s*=\s*8\s*;.*optional CodexAccountBinding binding\s*=\s*9\s*;`,
		`(?s)message CurrentQuotaPace\s*\{.*repeated QuotaPaceWindow windows\s*=\s*4\s*;.*optional CodexAccountBinding binding\s*=\s*5\s*;.*optional string unknown_reason\s*=\s*6\s*;`,
		`(?s)message CurrentResetCredits\s*\{.*repeated CurrentResetCreditItem items\s*=\s*11\s*;.*optional string details_state\s*=\s*12\s*;`,
		`(?s)message CurrentResetCreditItem\s*\{.*int64 granted_at_ms\s*=\s*3\s*;.*optional int64 expires_at_ms\s*=\s*4\s*;`,
		`(?s)message QuotaPaceRequest\s*\{.*int64 evaluated_at_ms\s*=\s*1\s*;.*ProviderScope provider\s*=\s*2\s*;`,
		`(?s)message QuotaPaceResponse\s*\{.*ResponseMeta meta\s*=\s*1\s*;.*CurrentQuotaPace pace\s*=\s*2\s*;.*ProviderContext provider_context\s*=\s*3\s*;`,
		`(?s)message QuotaRefreshRequest\s*\{.*string source\s*=\s*1\s*;.*ProviderScope provider\s*=\s*2\s*;`,
		`(?s)message QuotaRefreshReceipt\s*\{.*string source\s*=\s*1\s*;.*ProviderContext provider_context\s*=\s*5\s*;`,
		`(?s)message ProviderRefreshRequest\s*\{.*string trigger\s*=\s*1\s*;`,
		`(?s)message ProviderRefreshReceipt\s*\{.*string trigger\s*=\s*1\s*;.*repeated ProviderRefreshResult providers\s*=\s*2\s*;`,
		`(?s)message ProviderRefreshResult\s*\{.*string provider\s*=\s*1\s*;.*string status\s*=\s*2\s*;.*repeated ProviderRefreshComponentResult components\s*=\s*3\s*;`,
		`(?s)message ProviderRefreshComponentResult\s*\{.*string component\s*=\s*1\s*;.*string status\s*=\s*2\s*;.*string reason_code\s*=\s*3\s*;.*bool attempted\s*=\s*4\s*;`,
	} {
		if !regexp.MustCompile(pattern).MatchString(content) {
			t.Fatalf("core.proto does not satisfy contract pattern %q", pattern)
		}
	}
	for _, forbidden := range []string{
		"raw_error", "error_message", "stack_trace", "auth_token", "access_token", "refresh_token", "authorization", "accountId", "chatgpt_account_id", "raw_account_id",
	} {
		if regexp.MustCompile(`(?i)\b` + forbidden + `\b`).MatchString(content) {
			t.Fatalf("core.proto exposes forbidden error or credential field %q", forbidden)
		}
	}
}

func TestUsageCostDescriptorExposesCursorUsagePools(t *testing.T) {
	descriptor := (&corev1.UsageCostResponse{}).ProtoReflect().Descriptor()
	field := descriptor.Fields().ByName("cursor_usage_pools")
	if field == nil {
		t.Fatal("UsageCostResponse must expose cursor_usage_pools")
	}
	if field.Cardinality() != protoreflect.Repeated || field.Kind() != protoreflect.MessageKind {
		t.Fatalf("cursor_usage_pools = %v %v, want repeated message", field.Cardinality(), field.Kind())
	}
	pool := field.Message()
	want := map[protoreflect.Name]protoreflect.FieldNumber{
		"pool_id":                     1,
		"totals":                      2,
		"reported_usd_micros":         3,
		"cursor_token_fee_usd_micros": 4,
	}
	for name, number := range want {
		got := pool.Fields().ByName(name)
		if got == nil || got.Number() != number {
			t.Fatalf("CursorUsagePoolSummary.%s = %v, want field %d", name, got, number)
		}
	}
}

// 测试破坏性 Session 趋势演进永久隔离旧 daily wire tag，避免绕过握手时静默错读。
func TestSessionDetailDescriptorReservesLegacyDailyField(t *testing.T) {
	t.Parallel()

	message := (&corev1.SessionDetailResponse{}).ProtoReflect().Descriptor()
	if !message.ReservedRanges().Has(protoreflect.FieldNumber(11)) {
		t.Fatal("SessionDetailResponse field 11 must remain reserved")
	}
	foundDaily := false
	for index := 0; index < message.ReservedNames().Len(); index++ {
		if message.ReservedNames().Get(index) == protoreflect.Name("daily") {
			foundDaily = true
			break
		}
	}
	if !foundDaily {
		t.Fatal(`SessionDetailResponse name "daily" must remain reserved`)
	}
	trend := message.Fields().ByName("trend")
	granularity := message.Fields().ByName("trend_granularity")
	if trend == nil || trend.Number() != 12 ||
		granularity == nil || granularity.Number() != 13 {
		t.Fatalf(
			"SessionDetailResponse adaptive trend fields = trend:%v granularity:%v",
			trend,
			granularity,
		)
	}
}

func TestAPISubscriptionBalancePeriodDescriptorCarriesExactTrendSeries(t *testing.T) {
	t.Parallel()

	period := (&corev1.APISubscriptionBalancePeriod{}).ProtoReflect().Descriptor()
	series := period.Fields().ByName("series")
	if series == nil || series.Number() != 5 || !series.IsList() ||
		series.Message().Name() != "APISubscriptionCurrencyBalanceSeries" {
		t.Fatalf("APISubscriptionBalancePeriod series field = %v", series)
	}
	point := period.ParentFile().Messages().ByName("APISubscriptionBalanceTrendPoint")
	if point == nil || point.Fields().ByName("observed_at_ms").Number() != 1 ||
		point.Fields().ByName("total").Number() != 2 ||
		point.Fields().ByName("granted").Number() != 3 ||
		point.Fields().ByName("topped_up").Number() != 4 {
		t.Fatalf("APISubscriptionBalanceTrendPoint descriptor = %v", point)
	}
}

func TestAPISubscriptionDescriptorCarriesObservedTotalsAndUnifiedCalendar(t *testing.T) {
	t.Parallel()

	change := (&corev1.APISubscriptionCurrencyBalanceChange{}).ProtoReflect().Descriptor()
	if field := change.Fields().ByName("total_recharged"); field == nil || field.Number() != 8 {
		t.Fatalf("total_recharged field = %v", field)
	}
	if field := change.Fields().ByName("total_consumed"); field == nil || field.Number() != 9 {
		t.Fatalf("total_consumed field = %v", field)
	}
	response := (&corev1.APISubscriptionsCurrentResponse{}).ProtoReflect().Descriptor()
	calendar := response.Fields().ByName("activity_calendar")
	if calendar == nil || calendar.Number() != 4 || calendar.Message().Name() != "APISubscriptionActivityCalendar" {
		t.Fatalf("activity_calendar field = %v", calendar)
	}
	day := response.ParentFile().Messages().ByName("APISubscriptionActivityDay")
	if day == nil || day.Fields().ByName("deep_seek") == nil || day.Fields().ByName("open_code_go") == nil {
		t.Fatalf("APISubscriptionActivityDay descriptor = %v", day)
	}
}

func TestNormalizedPresentationProtoFieldsAreAdditive(t *testing.T) {
	t.Parallel()

	currentWindow := (&corev1.CurrentWindow{}).ProtoReflect().Descriptor()
	if f := currentWindow.Fields().ByName("display_remaining_percent"); f == nil || f.Number() != 18 || !f.HasPresence() {
		t.Fatalf("CurrentWindow.display_remaining_percent = %v", f)
	}
	if f := currentWindow.Fields().ByName("is_expired"); f == nil || f.Number() != 19 {
		t.Fatalf("CurrentWindow.is_expired = %v", f)
	}

	quotaCurrent := (&corev1.QuotaCurrentResponse{}).ProtoReflect().Descriptor()
	if f := quotaCurrent.Fields().ByName("display_pools"); f == nil || f.Number() != 4 || !f.IsList() {
		t.Fatalf("QuotaCurrentResponse.display_pools = %v", f)
	}
	if f := quotaCurrent.Fields().ByName("tightest_window_key"); f == nil || f.Number() != 5 || !f.HasPresence() {
		t.Fatalf("QuotaCurrentResponse.tightest_window_key = %v", f)
	}

	pool := (&corev1.QuotaDisplayPool{}).ProtoReflect().Descriptor()
	for name, num := range map[protoreflect.Name]protoreflect.FieldNumber{
		"pool_key": 1, "label": 2, "window_keys": 3, "tightest_window_key": 4,
	} {
		if f := pool.Fields().ByName(name); f == nil || f.Number() != num {
			t.Fatalf("QuotaDisplayPool.%s = %v, want %d", name, f, num)
		}
	}

	activitySummary := (&corev1.ActivitySummary{}).ProtoReflect().Descriptor()
	for name, num := range map[protoreflect.Name]protoreflect.FieldNumber{
		"active_days": 1, "current_streak_days": 2, "longest_streak_days": 3, "total_days": 4,
		"total_tokens": 5, "average_active_day_tokens": 6, "peak_day_date": 7, "peak_day_tokens": 8,
	} {
		if f := activitySummary.Fields().ByName(name); f == nil || f.Number() != num {
			t.Fatalf("ActivitySummary.%s = %v, want %d", name, f, num)
		}
	}

	usageCost := (&corev1.UsageCostResponse{}).ProtoReflect().Descriptor()
	if f := usageCost.Fields().ByName("activity_summary"); f == nil || f.Number() != 20 || !f.HasPresence() {
		t.Fatalf("UsageCostResponse.activity_summary = %v", f)
	}
	if f := usageCost.Fields().ByName("cache_hit_rate"); f == nil || f.Number() != 21 || !f.HasPresence() {
		t.Fatalf("UsageCostResponse.cache_hit_rate = %v", f)
	}

	dashboard := (&corev1.DashboardSummaryResponse{}).ProtoReflect().Descriptor()
	if f := dashboard.Fields().ByName("activity_summary"); f == nil || f.Number() != 17 || !f.HasPresence() {
		t.Fatalf("DashboardSummaryResponse.activity_summary = %v", f)
	}

	price := (&corev1.ModelReferencePrice{}).ProtoReflect().Descriptor()
	if f := price.Fields().ByName("hidden"); f == nil || f.Number() != 6 || !f.HasPresence() {
		t.Fatalf("ModelReferencePrice.hidden = %v", f)
	}
}

func readCoreProto(t testing.TB) string {
	t.Helper()
	content, err := os.ReadFile("core.proto")
	if err != nil {
		t.Fatalf("read core.proto: %v", err)
	}
	return string(content)
}

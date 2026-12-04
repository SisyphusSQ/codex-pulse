package helper

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	corev1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/core/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/apisubscriptions"
	"github.com/SisyphusSQ/codex-pulse/internal/codex/accountquota"
	"github.com/SisyphusSQ/codex-pulse/internal/codex/subscriptionaccounts"
	"github.com/SisyphusSQ/codex-pulse/internal/codex/subscriptiontier"
	"github.com/SisyphusSQ/codex-pulse/internal/core"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/invocationusage"
	"github.com/SisyphusSQ/codex-pulse/internal/query/pricingcatalog"
	"github.com/SisyphusSQ/codex-pulse/internal/query/runtimeinfo"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
)

func TestGRPCServerObservesOnlyAuthenticatedUnaryRequests(t *testing.T) {
	type observation struct {
		method   string
		duration time.Duration
		code     codes.Code
	}
	observed := make(chan observation, 2)
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) {
		config.ObserveRPC = func(method string, duration time.Duration, code codes.Code) {
			observed <- observation{method: method, duration: duration, code: code}
		}
	})
	request := &corev1.HandshakeRequest{ClientName: "swift-tests", ContractVersion: core.ContractVersion}
	if _, err := client.Handshake(t.Context(), request); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unauthenticated Handshake error = %v", err)
	}
	if _, err := client.Handshake(authorize(t.Context()), request); err != nil {
		t.Fatalf("authenticated Handshake error = %v", err)
	}
	select {
	case event := <-observed:
		if event.method != corev1.CoreService_Handshake_FullMethodName || event.code != codes.OK || event.duration < 0 {
			t.Fatalf("observed RPC = %#v", event)
		}
	default:
		t.Fatal("authenticated RPC was not observed")
	}
	select {
	case event := <-observed:
		t.Fatalf("unexpected observed RPC = %#v", event)
	default:
	}
}

// 测试 gRPC server 对所有 unary 调用执行鉴权，并协商精确 contract。
func TestGRPCServerAuthenticatesHandshakeAndNegotiatesContract(t *testing.T) {
	business, err := core.NewService(core.ServiceConfig{
		UsageCost: &helperUsageQueryStub{}, InvocationUsage: &helperInvocationQueryStub{}, PricingCatalog: helperPricingCatalogQueryStub{},
		RuntimeInfo: helperRuntimeQueryStub{},
	})
	if err != nil {
		t.Fatal(err)
	}
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) {
		config.Service = business
	})
	if _, err := client.Handshake(t.Context(), &corev1.HandshakeRequest{
		ClientName: "swift-tests", ContractVersion: core.ContractVersion,
	}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("Handshake(without credentials) error = %v", err)
	}

	response, err := client.Handshake(authorize(t.Context()), &corev1.HandshakeRequest{
		ClientName: "swift-tests", ClientVersion: "test", ContractVersion: core.ContractVersion,
	})
	if err != nil {
		t.Fatalf("Handshake(valid) error = %v", err)
	}
	if response.ContractVersion != core.ContractVersion || response.HelperVersion != "test-helper" ||
		response.QueryVersion != basequery.ContractVersion || response.Transport != transportName {
		t.Fatalf("Handshake(valid) response = %#v", response)
	}

	if _, err := client.Handshake(authorize(t.Context()), &corev1.HandshakeRequest{
		ClientName: "swift-tests", ContractVersion: "core-rpc-v1",
	}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("Handshake(legacy v1) error = %v, want FailedPrecondition", err)
	}

	contracts, err := client.Contracts(
		authorize(t.Context()),
		&corev1.ContractsRequest{},
	)
	if err != nil {
		t.Fatalf("Contracts() error = %v", err)
	}
	if contracts.Version != "core-rpc-v9" ||
		contracts.QueryVersion != basequery.ContractVersion ||
		contracts.UsageCostVersion != "usage-cost-v2" ||
		contracts.RuntimeInfoVersion != runtimeinfo.ContractVersion ||
		contracts.InvocationUsageVersion != "invocation-usage-v1" ||
		contracts.PricingCatalogVersion != "pricing-catalog-v1" ||
		contracts.DashboardSummaryVersion != "dashboard-summary-v2" ||
		contracts.CodexProTierVersion != subscriptiontier.ContractVersion ||
		contracts.CodexSubscriptionAccountsVersion != subscriptionaccounts.ContractVersion ||
		contracts.CodexAccountQuotasVersion != accountquota.ContractVersion ||
		contracts.ProviderControlVersion != core.ProviderControlVersion ||
		len(contracts.Methods) == 0 ||
		len(contracts.CommandMethods) == 0 ||
		contracts.ErrorExample == nil {
		t.Fatalf("Contracts() = %#v", contracts)
	}
	wantContract := business.Contracts()
	fields := contracts.ProtoReflect().Descriptor().Fields()
	if fields.Len() != 14 {
		t.Fatalf("ContractsResponse field count = %d, want 14 (update test when fields change)", fields.Len())
	}
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		if !contracts.ProtoReflect().Has(f) {
			t.Fatalf("ContractsResponse field %q (#%d) is empty/unset", f.Name(), f.Number())
		}
	}
	if contracts.CodexAccountQuotasVersion != wantContract.CodexAccountQuotasVersion {
		t.Fatalf("CodexAccountQuotasVersion = %q, want %q", contracts.CodexAccountQuotasVersion, wantContract.CodexAccountQuotasVersion)
	}
}

func TestGRPCServerMapsProviderScopedQuotaRefresh(t *testing.T) {
	t.Parallel()
	refresh := &helperProviderQuotaRefreshStub{}
	business, err := core.NewService(core.ServiceConfig{
		UsageCost: &helperUsageQueryStub{}, InvocationUsage: &helperInvocationQueryStub{},
		PricingCatalog: helperPricingCatalogQueryStub{}, RuntimeInfo: helperRuntimeQueryStub{},
		ProviderQuotaRefresh: refresh,
	})
	if err != nil {
		t.Fatal(err)
	}
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) {
		config.Service = business
	})
	response, err := client.RequestQuotaRefresh(
		authorize(t.Context()),
		&corev1.QuotaRefreshRequest{
			Source: "quota", Provider: &corev1.ProviderScope{Provider: agentprovider.Cursor},
		},
	)
	if err != nil {
		t.Fatalf("RequestQuotaRefresh() error = %v", err)
	}
	if refresh.scope.Provider != agentprovider.Cursor ||
		response.GetProviderContext().GetEffectiveProvider() != agentprovider.Cursor ||
		response.GetReason() != "manual" {
		t.Fatalf("RequestQuotaRefresh() = %#v, scope = %#v", response, refresh.scope)
	}
}

func TestGRPCServerMapsInvocationUsageRequestAndResponse(t *testing.T) {
	t.Parallel()

	meta, err := basequery.NewResponseMeta(basequery.ResponseComplete, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	count, err := basequery.KnownNumeric(3, basequery.NumericCount)
	if err != nil {
		t.Fatal(err)
	}
	zeroCount, err := basequery.KnownNumeric(0, basequery.NumericCount)
	if err != nil {
		t.Fatal(err)
	}
	zeroMS, err := basequery.KnownNumeric(0, basequery.NumericMilliseconds)
	if err != nil {
		t.Fatal(err)
	}
	query := &helperInvocationQueryStub{response: invocationusage.InvocationUsageResponse{
		Meta: meta,
		Totals: invocationusage.InvocationTotals{
			ToolCallCount: count, DistinctToolCount: count,
			SkillActivityCount: zeroCount, DistinctSkillCount: zeroCount,
			ToolFailureCount: zeroCount, SessionCount: count, AIEditCount: zeroCount,
		},
		Tools: []invocationusage.ToolUsageItem{{
			Name: "exec_command", CallCount: count, SessionCount: count,
			SucceededCount: zeroCount, FailedCount: zeroCount, UnknownCount: count,
			AverageDurationMS: zeroMS, LastSeenAtMS: zeroMS,
		}},
		Coverage: invocationusage.InvocationCoverage{
			StructuredEventCount: zeroCount, DetectedEventCount: count,
		},
	}}
	business, err := core.NewService(core.ServiceConfig{
		UsageCost: &helperUsageQueryStub{}, InvocationUsage: query,
		PricingCatalog: helperPricingCatalogQueryStub{}, RuntimeInfo: helperRuntimeQueryStub{},
	})
	if err != nil {
		t.Fatal(err)
	}
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) { config.Service = business })
	response, err := client.InvocationUsage(authorize(t.Context()), &corev1.InvocationUsageRequest{
		Range:       &corev1.UTCTimeRange{StartAtMs: 100, EndAtMs: 200, TimeZone: "UTC"},
		Granularity: "hour", SourceClass: "detected", TopLimit: 17,
	})
	if err != nil {
		t.Fatalf("InvocationUsage() error = %v", err)
	}
	if query.request.Range.StartAtMS != 100 || query.request.Range.EndAtMS != 200 ||
		query.request.Range.TimeZone != "UTC" || query.request.Granularity != invocationusage.GranularityHour ||
		query.request.SourceClass != invocationusage.SourceClassDetected || query.request.TopLimit != 17 ||
		response.Totals.GetToolCallCount().GetValue() != 3 || len(response.Tools) != 1 ||
		response.Tools[0].Name != "exec_command" {
		t.Fatalf("request = %#v response = %#v", query.request, response)
	}
}

// 测试当前价格目录经 gRPC 保留每百万 Token 单位、真实零和 unknown。
func TestGRPCServerMapsCurrentPricingCatalog(t *testing.T) {
	meta, err := basequery.NewResponseMeta(basequery.ResponseComplete, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	evaluated, err := basequery.KnownNumeric(200, basequery.NumericMilliseconds)
	if err != nil {
		t.Fatal(err)
	}
	unit, err := basequery.KnownNumeric(1_000_000, basequery.NumericTokens)
	if err != nil {
		t.Fatal(err)
	}
	zero, err := basequery.KnownNumeric(0, basequery.NumericMicroUSD)
	if err != nil {
		t.Fatal(err)
	}
	unknown, err := basequery.UnknownNumeric(basequery.NumericMicroUSD, basequery.UnknownUnavailable)
	if err != nil {
		t.Fatal(err)
	}
	pricingQuery := helperPricingCatalogQueryStub{response: pricingcatalog.CurrentResponse{
		ProviderContext: agentprovider.Context{EffectiveProvider: agentprovider.Cursor},
		Meta:            meta, EvaluatedAtMS: evaluated, PricingVersion: "openai-api-test",
		Source: "openai-api", Currency: "USD", Basis: pricingcatalog.BasisStandard,
		UnitTokens: unit, EffectiveFromMS: evaluated, VerifiedAtMS: evaluated,
		Items: []pricingcatalog.ModelReferencePrice{{
			ModelID: "model-a", InputMicros: zero,
			CachedInputMicros: unknown, OutputMicros: zero, CacheWriteMicros: zero,
		}, {ModelID: "hidden-model", Hidden: true, InputMicros: zero, CachedInputMicros: unknown, OutputMicros: zero, CacheWriteMicros: zero}},
	}}
	business, err := core.NewService(core.ServiceConfig{
		UsageCost: &helperUsageQueryStub{}, InvocationUsage: &helperInvocationQueryStub{}, PricingCatalog: pricingQuery,
		RuntimeInfo: helperRuntimeQueryStub{},
	})
	if err != nil {
		t.Fatal(err)
	}
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) {
		config.Service = business
	})

	response, err := client.PricingCatalogCurrent(
		authorize(t.Context()),
		&corev1.PricingCatalogCurrentRequest{
			Provider: &corev1.ProviderScope{Provider: agentprovider.Cursor},
		},
	)
	if err != nil {
		t.Fatalf("PricingCatalogCurrent() error = %v", err)
	}
	if response.PricingVersion != "openai-api-test" || response.UnitTokens.GetValue() != 1_000_000 ||
		response.ProviderContext.GetEffectiveProvider() != agentprovider.Cursor ||
		len(response.Items) != 2 || response.Items[0].Hidden == nil || response.Items[0].GetHidden() ||
		!response.Items[1].GetHidden() || response.Items[0].InputMicros.Value == nil ||
		response.Items[0].InputMicros.GetValue() != 0 ||
		response.Items[0].CacheWriteMicros.GetValue() != 0 ||
		response.Items[0].CachedInputMicros.Value != nil ||
		response.Items[0].CachedInputMicros.GetUnknownReason() != "unavailable" {
		t.Fatalf("PricingCatalogCurrent() = %#v", response)
	}
}

func TestGRPCServerScopesQuotaAndEchoesEffectiveProvider(t *testing.T) {
	quota := &helperAgentQuotaQueryStub{}
	business, err := core.NewService(core.ServiceConfig{
		UsageCost: &helperUsageQueryStub{}, InvocationUsage: &helperInvocationQueryStub{},
		PricingCatalog: helperPricingCatalogQueryStub{}, RuntimeInfo: helperRuntimeQueryStub{},
		QuotaInfo: quota,
	})
	if err != nil {
		t.Fatal(err)
	}
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) {
		config.Service = business
	})
	response, err := client.QuotaCurrent(
		authorize(t.Context()),
		&corev1.QuotaCurrentRequest{
			EvaluatedAtMs: 123,
			Provider:      &corev1.ProviderScope{Provider: agentprovider.Cursor},
		},
	)
	if err != nil {
		t.Fatalf("QuotaCurrent() error = %v", err)
	}
	if quota.scope.Provider != agentprovider.Cursor ||
		response.GetProviderContext().GetEffectiveProvider() != agentprovider.Cursor {
		t.Fatalf("quota scope = %#v, response = %#v", quota.scope, response)
	}
}

func TestGRPCServerMapsAPISubscriptionsWithoutProviderScope(t *testing.T) {
	t.Parallel()

	failure := apisubscriptions.FailureServer
	baselineAtMS := int64(110)
	query := &helperAPISubscriptionsQueryStub{response: apisubscriptions.CurrentSnapshot{
		EvaluatedAtMS: 123,
		DeepSeek: apisubscriptions.DeepSeekSnapshot{
			Status: apisubscriptions.SourceStatus{State: apisubscriptions.StateCurrent},
			Balance: &apisubscriptions.Balance{IsAvailable: true, Balances: []apisubscriptions.CurrencyBalance{{
				Currency: "CNY", Total: "43.60", Granted: "0.00", ToppedUp: "43.60",
			}},
			},
			Periods: []apisubscriptions.BalancePeriod{{
				Kind: apisubscriptions.PeriodMonth, StartsAtMS: 100, BaselineAtMS: &baselineAtMS,
				Changes: []apisubscriptions.CurrencyBalanceChange{{
					Currency: "CNY", StartingTotal: "50.00", TotalDelta: "-6.40",
					StartingGranted: "0.00", GrantedDelta: "0.00",
					StartingToppedUp: "50.00", ToppedUpDelta: "-6.40",
					TotalRecharged: "0.00", TotalConsumed: "6.40",
				}},
				Series: []apisubscriptions.CurrencyBalanceSeries{{
					Currency: "CNY",
					Points: []apisubscriptions.BalanceTrendPoint{{
						ObservedAtMS: 110, Total: "50.00", Granted: "0.00", ToppedUp: "50.00",
					}, {
						ObservedAtMS: 123, Total: "43.60", Granted: "0.00", ToppedUp: "43.60",
					}},
				}},
			}},
		},
		OpenCodeGo: apisubscriptions.OpenCodeGoSnapshot{
			Status: apisubscriptions.SourceStatus{State: apisubscriptions.StateStale, FailureCode: &failure},
			Quota: &apisubscriptions.Quota{Windows: []apisubscriptions.QuotaWindow{{
				Kind: apisubscriptions.WindowFiveHour, Status: apisubscriptions.StatusOK,
				UsedPercent: 25, RemainingPercent: 75, ResetsAtMS: 456,
			}},
			},
		},
		ActivityCalendar: apisubscriptions.APISubscriptionActivityCalendar{
			ReportingTimeZone: "UTC",
			Days: []apisubscriptions.APISubscriptionActivityDay{{
				DateKey: "1970-01-01", StartsAtMS: 1,
				DeepSeek: []apisubscriptions.DeepSeekDailyActivity{{
					Currency: "CNY", TotalRecharged: "0.00", TotalConsumed: "6.40", SampleCount: 2,
				}},
				OpenCodeGo: &apisubscriptions.OpenCodeGoFiveHourDailyActivity{
					MaxFiveHourUsedPercent: 25, LatestFiveHourUsedPercent: 25,
					LatestFiveHourRemainingPercent: 75, SampleCount: 1,
				},
			}},
		},
	}}
	business, err := core.NewService(core.ServiceConfig{
		UsageCost: &helperUsageQueryStub{}, InvocationUsage: &helperInvocationQueryStub{},
		PricingCatalog: helperPricingCatalogQueryStub{}, RuntimeInfo: helperRuntimeQueryStub{},
		APISubscriptions: query,
	})
	if err != nil {
		t.Fatal(err)
	}
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) { config.Service = business })
	response, err := client.APISubscriptionsCurrent(
		authorize(t.Context()),
		&corev1.APISubscriptionsCurrentRequest{EvaluatedAtMs: 123},
	)
	if err != nil {
		t.Fatalf("APISubscriptionsCurrent() error = %v", err)
	}
	if query.atMS != 123 || response.GetDeepSeek().GetBalance().GetBalances()[0].GetTotal() != "43.60" ||
		response.GetDeepSeek().GetPeriods()[0].GetBaselineAtMs() != 110 ||
		response.GetDeepSeek().GetPeriods()[0].GetChanges()[0].GetTotalDelta() != "-6.40" ||
		response.GetDeepSeek().GetPeriods()[0].GetChanges()[0].GetTotalConsumed() != "6.40" ||
		response.GetDeepSeek().GetPeriods()[0].GetSeries()[0].GetPoints()[1].GetTotal() != "43.60" ||
		response.GetDeepSeek().GetPeriods()[0].GetSeries()[0].GetPoints()[1].GetObservedAtMs() != 123 ||
		response.GetOpenCodeGo().GetStatus().GetFailureCode() != apisubscriptions.FailureServer ||
		response.GetOpenCodeGo().GetQuota().GetWindows()[0].GetKind() != apisubscriptions.WindowFiveHour ||
		response.GetActivityCalendar().GetReportingTimeZone() != "UTC" ||
		response.GetActivityCalendar().GetDays()[0].GetOpenCodeGo().GetMaxFiveHourUsedPercent() != 25 {
		t.Fatalf("query at = %d, response = %#v", query.atMS, response)
	}
}

func TestGRPCServerManagesAPICredentialsWithoutReturningSecrets(t *testing.T) {
	t.Parallel()

	credentials := &helperAPICredentialStoreStub{}
	business, err := core.NewService(core.ServiceConfig{
		UsageCost: &helperUsageQueryStub{}, InvocationUsage: &helperInvocationQueryStub{},
		PricingCatalog: helperPricingCatalogQueryStub{}, RuntimeInfo: helperRuntimeQueryStub{},
		APICredentials: credentials,
	})
	if err != nil {
		t.Fatal(err)
	}
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) { config.Service = business })
	statusResponse, err := client.APICredentialStatus(
		authorize(t.Context()),
		&corev1.APICredentialStatusRequest{},
	)
	if err != nil {
		t.Fatalf("APICredentialStatus() error = %v", err)
	}
	if statusResponse.GetDeepSeekConfigured() || statusResponse.GetOpenCodeGoConfigured() {
		t.Fatalf("APICredentialStatus() = %#v", statusResponse)
	}

	updateResponse, err := client.UpdateAPICredential(
		authorize(t.Context()),
		&corev1.UpdateAPICredentialRequest{
			Service: apisubscriptions.ServiceDeepSeek,
			Action: &corev1.UpdateAPICredentialRequest_Secret{
				Secret: []byte("deepseek-secret"),
			},
		},
	)
	if err != nil {
		t.Fatalf("UpdateAPICredential(save) error = %v", err)
	}
	if !updateResponse.GetDeepSeekConfigured() || updateResponse.GetOpenCodeGoConfigured() ||
		credentials.savedService != apisubscriptions.ServiceDeepSeek ||
		string(credentials.savedSecret) != "deepseek-secret" {
		t.Fatalf("UpdateAPICredential(save) = %#v, store = %#v", updateResponse, credentials)
	}

	deleteResponse, err := client.UpdateAPICredential(
		authorize(t.Context()),
		&corev1.UpdateAPICredentialRequest{
			Service: apisubscriptions.ServiceDeepSeek,
			Action:  &corev1.UpdateAPICredentialRequest_Delete{Delete: true},
		},
	)
	if err != nil {
		t.Fatalf("UpdateAPICredential(delete) error = %v", err)
	}
	if deleteResponse.GetDeepSeekConfigured() || credentials.deletedService != apisubscriptions.ServiceDeepSeek {
		t.Fatalf("UpdateAPICredential(delete) = %#v, store = %#v", deleteResponse, credentials)
	}

	_, err = client.UpdateAPICredential(
		authorize(t.Context()),
		&corev1.UpdateAPICredentialRequest{Service: apisubscriptions.ServiceDeepSeek},
	)
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("UpdateAPICredential(missing action) error = %v", err)
	}
}

// 测试 grpcAPI 显式实现每个冻结 RPC，不能落入 generated Unimplemented 默认实现。
func TestGRPCAPIImplementsEveryFrozenRPC(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var source strings.Builder
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		content, readErr := os.ReadFile(filepath.Join(".", entry.Name()))
		if readErr != nil {
			t.Fatal(readErr)
		}
		source.Write(content)
	}
	matches := regexp.MustCompile(`func \(api \*grpcAPI\) ([A-Z][A-Za-z0-9_]*)\s*\(`).FindAllStringSubmatch(source.String(), -1)
	got := make([]string, 0, len(matches))
	for _, match := range matches {
		got = append(got, match[1])
	}
	sort.Strings(got)
	want := []string{
		"ReportingStatus", "PairReporting", "ConfigureReporting", "SyncReportingNow", "FullSyncReporting",
		"APICredentialStatus", "APISubscriptionsCurrent", "AccountSnapshot", "AnalyzeSessionIndexRepair", "Bootstrap", "ClearCodexAccountQuotaHistory", "ConfirmHomeSwitch", "Contracts", "CreateCodexSubscriptionAccount", "DashboardSummary", "DataHealth", "DeleteCodexSubscriptionAccount",
		"Handshake", "Health", "HealthProjection", "InvocationUsage", "Job", "LinkCodexSubscriptionAccount", "LinkLegacyQuotaHistory", "ListCodexAccountQuotas", "ListCodexSubscriptionAccounts", "ListHealth", "ListJobs", "ListProjects",
		"ListSessions", "ListSources", "MigrationRecoveryCancel", "MigrationRecoveryConfirm",
		"MigrationRecoveryExit", "MigrationRecoveryPrepare", "MigrationRecoveryRetry",
		"MigrationRecoveryState", "NotifyLifecycle", "PlanHomeSwitch", "PricingCatalogCurrent", "ProjectDetail", "QuotaCurrent",
		"QuotaPace",
		"RecoverHomeSwitch", "RequestProviderRefresh", "RequestQuotaRefresh", "RunRuntimeAction", "SessionDetail", "Settings",
		"Shutdown", "Source", "SubscribeInvalidations", "UnlinkCodexSubscriptionAccount", "UnlinkLegacyQuotaHistory", "UpdateAPICredential", "UpdateCodexSubscriptionAccount", "UpdateSettings", "UsageCost",
	}
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("grpcAPI handlers = %v, want %v", got, want)
	}
}

// 测试 ListSessions RPC 保留 partial/unknown，并返回 content-free typed validation detail。
func TestGRPCServerMapsBusinessResponseAndTypedError(t *testing.T) {
	unknownCount, err := basequery.UnknownNumeric(basequery.NumericCount, basequery.UnknownNotComputed)
	if err != nil {
		t.Fatal(err)
	}
	unknownTokens, err := basequery.UnknownNumeric(basequery.NumericTokens, basequery.UnknownNotComputed)
	if err != nil {
		t.Fatal(err)
	}
	unknownCost, err := basequery.UnknownNumeric(basequery.NumericMicroUSD, basequery.UnknownNotComputed)
	if err != nil {
		t.Fatal(err)
	}
	unknownTime, err := basequery.UnknownNumeric(basequery.NumericMilliseconds, basequery.UnknownNotComputed)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := basequery.NewResponseMeta(basequery.ResponsePartial, nil, []basequery.ErrorCode{basequery.ErrorPartial})
	if err != nil {
		t.Fatal(err)
	}
	usage := &helperUsageQueryStub{response: usagecost.SessionListResponse{
		Meta: meta, MatchedCount: unknownCount,
		MatchedTotals: helperUsageTotals(unknownCount, unknownTokens, unknownCost, unknownTime),
		PageTotals:    helperUsageTotals(unknownCount, unknownTokens, unknownCost, unknownTime),
	}}
	business, err := core.NewService(core.ServiceConfig{
		UsageCost: usage, InvocationUsage: &helperInvocationQueryStub{}, PricingCatalog: helperPricingCatalogQueryStub{},
		RuntimeInfo: helperRuntimeQueryStub{},
	})
	if err != nil {
		t.Fatal(err)
	}
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) { config.Service = business })
	response, err := client.ListSessions(authorize(t.Context()), &corev1.ListSessionsRequest{
		Query: &corev1.QueryRequest{
			Page: &corev1.PageRequest{Limit: 17},
			ExactTimeRange: &corev1.UTCTimeRange{
				StartAtMs: 1_753_056_000_000, EndAtMs: 1_753_059_600_000, TimeZone: "Asia/Shanghai",
			},
		},
	})
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	if usage.request.Page.Limit != 17 || usage.request.ExactTimeRange == nil ||
		usage.request.ExactTimeRange.StartAtMS != 1_753_056_000_000 ||
		usage.request.ExactTimeRange.EndAtMS != 1_753_059_600_000 ||
		usage.request.ExactTimeRange.TimeZone != "Asia/Shanghai" ||
		response.Meta == nil || response.Meta.Status != "partial" ||
		response.MatchedCount == nil || response.MatchedCount.UnknownReason == nil {
		t.Fatalf("ListSessions() request = %#v, response = %#v", usage.request, response)
	}

	usage.err = basequery.NewValidationFailure("page.limit", nil)
	_, err = client.ListSessions(authorize(t.Context()), &corev1.ListSessionsRequest{})
	grpcStatus, ok := status.FromError(err)
	if !ok || grpcStatus.Code() != codes.InvalidArgument || grpcStatus.Message() != "query request is invalid" {
		t.Fatalf("ListSessions(invalid) error = %v", err)
	}
	details := grpcStatus.Details()
	if len(details) != 1 {
		t.Fatalf("validation details = %#v", details)
	}
	detail, ok := details[0].(*corev1.ErrorDetail)
	if !ok || detail.Code != "validation" || detail.MessageKey == "" || detail.Field == nil || *detail.Field != "page.limit" {
		t.Fatalf("validation detail = %#v", details[0])
	}
}

func TestGRPCServerMapsProviderDisabledError(t *testing.T) {
	t.Parallel()
	usage := &helperUsageQueryStub{err: basequery.NewProviderDisabledFailure(nil)}
	business, err := core.NewService(core.ServiceConfig{
		UsageCost: usage, InvocationUsage: &helperInvocationQueryStub{},
		PricingCatalog: helperPricingCatalogQueryStub{}, RuntimeInfo: helperRuntimeQueryStub{},
	})
	if err != nil {
		t.Fatal(err)
	}
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) { config.Service = business })
	_, err = client.ListSessions(authorize(t.Context()), &corev1.ListSessionsRequest{})
	grpcStatus, ok := status.FromError(err)
	if !ok || grpcStatus.Code() != codes.FailedPrecondition || grpcStatus.Message() != "provider is disabled" {
		t.Fatalf("ListSessions(disabled) error = %v", err)
	}
	details := grpcStatus.Details()
	if len(details) != 1 {
		t.Fatalf("disabled details = %#v", details)
	}
	detail, ok := details[0].(*corev1.ErrorDetail)
	if !ok || detail.Code != "provider_disabled" || detail.MessageKey != "query.error.providerDisabled" || detail.Retryable {
		t.Fatalf("disabled detail = %#v", details[0])
	}
}

func TestGRPCServerStreamsInvalidationsAndAcceptsShutdownOnce(t *testing.T) {
	broker, err := core.NewInvalidationBroker(2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(broker.Close)
	shutdown := &shutdownRequestStub{}
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) {
		config.Broker = broker
		config.Shutdown = shutdown
	})
	unauthenticated, err := client.SubscribeInvalidations(t.Context(), &corev1.SubscribeInvalidationsRequest{})
	if err == nil {
		_, err = unauthenticated.Recv()
	}
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("SubscribeInvalidations(without auth) error = %v", err)
	}
	stream, err := client.SubscribeInvalidations(authorize(t.Context()), &corev1.SubscribeInvalidationsRequest{
		Domains: []string{"quota"},
	})
	if err != nil {
		t.Fatal(err)
	}
	headers, err := stream.Header()
	if err != nil || strings.Join(headers.Get("codex-pulse-stream-ready"), "") != "1" {
		t.Fatalf("stream headers = %v, %v", headers, err)
	}
	if err := broker.Notify(t.Context(), core.InvalidationIndex); err != nil {
		t.Fatal(err)
	}
	if err := broker.Notify(t.Context(), core.InvalidationQuota); err != nil {
		t.Fatal(err)
	}
	event, err := stream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	if event.Domain != "quota" || event.Sequence != 2 || event.Version != core.InvalidationContractVersion {
		t.Fatalf("event = %#v", event)
	}
	first, err := client.Shutdown(authorize(t.Context()), &corev1.ShutdownRequest{Reason: "client_exit"})
	if err != nil || !first.Accepted {
		t.Fatalf("Shutdown(first) = %#v, %v", first, err)
	}
	second, err := client.Shutdown(authorize(t.Context()), &corev1.ShutdownRequest{Reason: "client_restart"})
	if err != nil || second.Accepted {
		t.Fatalf("Shutdown(second) = %#v, %v", second, err)
	}
	if shutdown.reason != "client_exit" {
		t.Fatalf("shutdown reason = %q", shutdown.reason)
	}
}

func startTestGRPCServer(
	t testing.TB,
) (corev1.CoreServiceClient, func(context.Context) context.Context) {
	return startConfiguredTestGRPCServer(t, nil)
}

func TestGRPCServerReturnsOnlyAccountDisplayFields(t *testing.T) {
	email, planType := "person@example.com", "pro"
	tier := subscriptiontier.Tier20X
	account := &helperAccountSnapshotStub{snapshot: core.AccountSnapshot{
		Account: &core.AccountIdentity{Type: "chatgpt", Email: &email, PlanType: &planType},
		ProTier: &subscriptiontier.Snapshot{
			State: subscriptiontier.StateKnown, Tier: &tier, Reason: subscriptiontier.ReasonExact,
		},
	}}
	business, err := core.NewService(core.ServiceConfig{
		UsageCost:       &helperUsageQueryStub{},
		InvocationUsage: &helperInvocationQueryStub{},
		PricingCatalog:  helperPricingCatalogQueryStub{},
		RuntimeInfo:     helperRuntimeQueryStub{},
		AccountSnapshot: account,
	})
	if err != nil {
		t.Fatal(err)
	}
	client, authorize := startConfiguredTestGRPCServer(t, func(config *ServerConfig) {
		config.Service = business
	})

	response, err := client.AccountSnapshot(
		authorize(t.Context()),
		&corev1.AccountSnapshotRequest{Provider: &corev1.ProviderScope{Provider: agentprovider.Cursor}},
	)
	if err != nil {
		t.Fatalf("AccountSnapshot() error = %v", err)
	}
	if response.GetAccount() == nil || response.Account.Type != "chatgpt" ||
		response.Account.Email == nil || response.Account.GetEmail() != email ||
		response.Account.PlanType == nil || response.Account.GetPlanType() != planType ||
		response.GetProTier().GetState() != corev1.CodexProTierState_CODEX_PRO_TIER_STATE_KNOWN ||
		response.GetProTier().GetTier() != corev1.CodexProTier_CODEX_PRO_TIER_20X ||
		account.calls != 1 || account.scope.Provider != agentprovider.Cursor {
		t.Fatalf("AccountSnapshot() = %#v, calls = %d, scope = %#v", response, account.calls, account.scope)
	}
}

// 测试 UsageCost RPC 映射保留精确 UTC 半开区间，不转换成本地自然日。
func TestFromProtoUsageCostRequestPreservesExactRange(t *testing.T) {
	request := fromProtoUsageCostRequest(&corev1.UsageCostRequest{
		Granularity:                 "day",
		IncludeActivityDistribution: true,
		TokenTotalsOnly:             true,
		ExactRange: &corev1.UTCTimeRange{
			StartAtMs: 1_753_056_000_000, EndAtMs: 1_753_059_600_000, TimeZone: "Asia/Shanghai",
		},
	})
	if request.Granularity != usagecost.TrendDay || request.ExactRange == nil ||
		!request.IncludeActivityDistribution || !request.TokenTotalsOnly ||
		request.ExactRange.StartAtMS != 1_753_056_000_000 || request.ExactRange.EndAtMS != 1_753_059_600_000 ||
		request.ExactRange.TimeZone != "Asia/Shanghai" || request.Range != (basequery.LocalDateRange{}) {
		t.Fatalf("mapped exact usage request = %#v", request)
	}
}

func startConfiguredTestGRPCServer(
	t testing.TB,
	configure func(*ServerConfig),
) (corev1.CoreServiceClient, func(context.Context) context.Context) {
	t.Helper()
	rawToken := bytes.Repeat([]byte("g"), 32)
	credential := string(rawToken)
	authenticator, err := NewAuthenticator(rawToken)
	if err != nil {
		t.Fatal(err)
	}
	config := ServerConfig{
		Authenticator: authenticator,
		HelperVersion: "test-helper",
	}
	if configure != nil {
		configure(&config)
	}
	server, err := NewGRPCServer(config)
	if err != nil {
		t.Fatal(err)
	}
	listener := bufconn.Listen(1024 * 1024)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		_ = listener.Close()
	})
	connection, err := grpc.NewClient(
		"passthrough:///codex-pulse-test",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	authorize := func(ctx context.Context) context.Context {
		return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+credential)
	}
	return corev1.NewCoreServiceClient(connection), authorize
}

type helperUsageQueryStub struct {
	request  basequery.Request
	response usagecost.SessionListResponse
	err      error
}

type helperInvocationQueryStub struct {
	request  invocationusage.InvocationUsageRequest
	response invocationusage.InvocationUsageResponse
}

type helperAPISubscriptionsQueryStub struct {
	atMS     int64
	response apisubscriptions.CurrentSnapshot
}

type helperAPICredentialStoreStub struct {
	status         apisubscriptions.CredentialStatus
	savedService   string
	savedSecret    []byte
	deletedService string
}

func (stub *helperAPICredentialStoreStub) Status(context.Context) (apisubscriptions.CredentialStatus, error) {
	return stub.status, nil
}

func (stub *helperAPICredentialStoreStub) Save(_ context.Context, service string, secret []byte) error {
	stub.savedService = service
	stub.savedSecret = append([]byte(nil), secret...)
	switch service {
	case apisubscriptions.ServiceDeepSeek:
		stub.status.DeepSeekConfigured = true
	case apisubscriptions.ServiceOpenCodeGo:
		stub.status.OpenCodeGoConfigured = true
	}
	return nil
}

func (stub *helperAPICredentialStoreStub) Delete(_ context.Context, service string) error {
	stub.deletedService = service
	switch service {
	case apisubscriptions.ServiceDeepSeek:
		stub.status.DeepSeekConfigured = false
	case apisubscriptions.ServiceOpenCodeGo:
		stub.status.OpenCodeGoConfigured = false
	}
	return nil
}

func (stub *helperAPISubscriptionsQueryStub) Current(
	_ context.Context,
	atMS int64,
) (apisubscriptions.CurrentSnapshot, error) {
	stub.atMS = atMS
	return stub.response, nil
}

func (stub *helperInvocationQueryStub) InvocationUsage(
	_ context.Context,
	request invocationusage.InvocationUsageRequest,
) (invocationusage.InvocationUsageResponse, error) {
	stub.request = request
	return stub.response, nil
}

type helperPricingCatalogQueryStub struct {
	response pricingcatalog.CurrentResponse
}

func (stub helperPricingCatalogQueryStub) Current(
	_ context.Context,
	_ agentprovider.Scope,
) (pricingcatalog.CurrentResponse, error) {
	return stub.response, nil
}

type helperAccountSnapshotStub struct {
	snapshot core.AccountSnapshot
	calls    int
	scope    agentprovider.Scope
}

func (stub *helperAccountSnapshotStub) AccountSnapshot(
	_ context.Context,
	query core.AccountSnapshotQuery,
) (core.AccountSnapshot, error) {
	stub.calls++
	stub.scope = query.Scope
	return stub.snapshot, nil
}

type shutdownRequestStub struct {
	mu     sync.Mutex
	reason string
}

func (stub *shutdownRequestStub) RequestShutdown(reason string) bool {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if stub.reason != "" {
		return false
	}
	stub.reason = reason
	return true
}

func (*helperUsageQueryStub) UsageCost(context.Context, usagecost.UsageCostRequest) (usagecost.UsageCostResponse, error) {
	return usagecost.UsageCostResponse{}, nil
}

func (stub *helperUsageQueryStub) ListSessions(
	_ context.Context,
	request basequery.Request,
) (usagecost.SessionListResponse, error) {
	stub.request = request
	return stub.response, stub.err
}

func (*helperUsageQueryStub) SessionDetail(context.Context, usagecost.SessionDetailRequest) (usagecost.SessionDetailResponse, error) {
	return usagecost.SessionDetailResponse{}, nil
}

func (*helperUsageQueryStub) ListProjects(context.Context, basequery.Request) (usagecost.ProjectListResponse, error) {
	return usagecost.ProjectListResponse{}, nil
}

func (*helperUsageQueryStub) ProjectDetail(context.Context, usagecost.ProjectDetailRequest) (usagecost.ProjectDetailResponse, error) {
	return usagecost.ProjectDetailResponse{}, nil
}

type helperRuntimeQueryStub struct{}

func (helperRuntimeQueryStub) QuotaCurrent(context.Context, int64) (runtimeinfo.QuotaCurrentResponse, error) {
	return runtimeinfo.QuotaCurrentResponse{}, nil
}
func (helperRuntimeQueryStub) QuotaPace(context.Context, int64) (runtimeinfo.QuotaPaceResponse, error) {
	return runtimeinfo.QuotaPaceResponse{}, nil
}

type helperAgentQuotaQueryStub struct {
	scope agentprovider.Scope
}

type helperProviderQuotaRefreshStub struct {
	scope agentprovider.Scope
}

func (stub *helperProviderQuotaRefreshStub) RefreshQuota(
	_ context.Context,
	scope agentprovider.Scope,
) (agentprovider.Context, error) {
	stub.scope = scope
	return agentprovider.Context{EffectiveProvider: scope.Provider}, nil
}

func (stub *helperAgentQuotaQueryStub) QuotaCurrent(
	_ context.Context,
	scope agentprovider.Scope,
	_ int64,
) (runtimeinfo.QuotaCurrentResponse, error) {
	stub.scope = scope
	return runtimeinfo.QuotaCurrentResponse{
		ProviderContext: agentprovider.Context{EffectiveProvider: scope.Provider},
	}, nil
}

func (stub *helperAgentQuotaQueryStub) QuotaPace(
	_ context.Context,
	scope agentprovider.Scope,
	_ int64,
) (runtimeinfo.QuotaPaceResponse, error) {
	stub.scope = scope
	return runtimeinfo.QuotaPaceResponse{
		ProviderContext: agentprovider.Context{EffectiveProvider: scope.Provider},
	}, nil
}
func (helperRuntimeQueryStub) ListSources(context.Context, basequery.Request) (runtimeinfo.SourceListResponse, error) {
	return runtimeinfo.SourceListResponse{}, nil
}
func (helperRuntimeQueryStub) Source(context.Context, runtimeinfo.SourceDetailRequest) (runtimeinfo.SourceDetailResponse, error) {
	return runtimeinfo.SourceDetailResponse{}, nil
}
func (helperRuntimeQueryStub) ListJobs(context.Context, basequery.Request) (runtimeinfo.JobListResponse, error) {
	return runtimeinfo.JobListResponse{}, nil
}
func (helperRuntimeQueryStub) Job(context.Context, runtimeinfo.JobDetailRequest) (runtimeinfo.JobDetailResponse, error) {
	return runtimeinfo.JobDetailResponse{}, nil
}
func (helperRuntimeQueryStub) ListHealth(context.Context, basequery.Request) (runtimeinfo.HealthListResponse, error) {
	return runtimeinfo.HealthListResponse{}, nil
}
func (helperRuntimeQueryStub) Health(context.Context, runtimeinfo.HealthDetailRequest) (runtimeinfo.HealthDetailResponse, error) {
	return runtimeinfo.HealthDetailResponse{}, nil
}
func (helperRuntimeQueryStub) DataHealth(context.Context, int64) (runtimeinfo.DataHealthResponse, error) {
	return runtimeinfo.DataHealthResponse{}, nil
}
func (helperRuntimeQueryStub) Settings(context.Context) (runtimeinfo.SettingsResponse, error) {
	return runtimeinfo.SettingsResponse{}, nil
}

func helperUsageTotals(
	count basequery.NumericValue,
	tokens basequery.NumericValue,
	cost basequery.NumericValue,
	timestamp basequery.NumericValue,
) usagecost.UsageTotals {
	return usagecost.UsageTotals{
		TurnCount: count, InputTokens: tokens, CachedInputTokens: tokens, OutputTokens: tokens,
		ReasoningTokens: tokens, TotalTokens: tokens, EstimatedUSDMicros: cost,
		PricedTurnCount: count, UnpricedTurnCount: count,
		FirstActivityAtMS: timestamp, LastActivityAtMS: timestamp,
	}
}

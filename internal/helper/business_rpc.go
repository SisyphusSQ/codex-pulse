package helper

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	corev1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/core/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/apisubscriptions"
	quotaonline "github.com/SisyphusSQ/codex-pulse/internal/codex/quota"
	"github.com/SisyphusSQ/codex-pulse/internal/core"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/dashboardsummary"
	"github.com/SisyphusSQ/codex-pulse/internal/query/invocationusage"
	"github.com/SisyphusSQ/codex-pulse/internal/query/runtimeinfo"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
)

func (api *grpcAPI) Contracts(ctx context.Context, _ *corev1.ContractsRequest) (*corev1.ContractsResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	contract := api.service.Contracts()
	methods := make([]*corev1.MethodInfo, 0, len(contract.Methods))
	for _, method := range contract.Methods {
		methods = append(methods, &corev1.MethodInfo{Name: method.Name, Kind: string(method.Kind)})
	}
	detail := &corev1.ErrorDetail{
		Code: string(contract.ErrorExample.Error.Code), MessageKey: contract.ErrorExample.Error.MessageKey,
		Retryable: contract.ErrorExample.Error.Retryable,
	}
	if contract.ErrorExample.Error.Field != nil {
		field := *contract.ErrorExample.Error.Field
		detail.Field = &field
	}
	return &corev1.ContractsResponse{
		Version: contract.Version, QueryVersion: contract.QueryVersion,
		UsageCostVersion:                 contract.UsageCostVersion,
		InvocationUsageVersion:           contract.InvocationUsageVersion,
		PricingCatalogVersion:            contract.PricingCatalogVersion,
		RuntimeInfoVersion:               contract.RuntimeInfoVersion,
		DashboardSummaryVersion:          contract.DashboardSummaryVersion,
		CodexProTierVersion:              contract.CodexProTierVersion,
		CodexSubscriptionAccountsVersion: contract.CodexSubscriptionAccountsVersion,
		CodexAccountQuotasVersion:        contract.CodexAccountQuotasVersion,
		ProviderControlVersion:           contract.ProviderControlVersion,
		Methods:                          methods, CommandMethods: append([]string(nil), contract.CommandMethods...), ErrorExample: detail,
	}, nil
}

func (api *grpcAPI) AccountSnapshot(
	ctx context.Context,
	request *corev1.AccountSnapshotRequest,
) (*corev1.AccountSnapshotResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.AccountSnapshot(
		ctx,
		core.AccountSnapshotQuery{
			Scope:         agentprovider.Scope{Provider: request.GetProvider().GetProvider()},
			EvaluatedAtMS: request.GetEvaluatedAtMs(),
			TimeZone:      request.GetTimeZone(),
		},
	)
	return encodeRPC(response, &corev1.AccountSnapshotResponse{}, err)
}

func (api *grpcAPI) UsageCost(
	ctx context.Context,
	request *corev1.UsageCostRequest,
) (*corev1.UsageCostResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.UsageCost(ctx, fromProtoUsageCostRequest(request))
	if err != nil {
		return nil, toGRPCError(err)
	}
	target, err := encodeDirectUsageCostResponse(response)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return target, nil
}

func (api *grpcAPI) DashboardSummary(
	ctx context.Context,
	request *corev1.DashboardSummaryRequest,
) (*corev1.DashboardSummaryResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.DashboardSummary(ctx, fromProtoDashboardSummaryRequest(request))
	if err != nil {
		return nil, toGRPCError(err)
	}
	target, err := encodeDirectDashboardSummaryResponse(response)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return target, nil
}

func (api *grpcAPI) InvocationUsage(
	ctx context.Context,
	request *corev1.InvocationUsageRequest,
) (*corev1.InvocationUsageResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.InvocationUsage(ctx, fromProtoInvocationUsageRequest(request))
	return encodeRPC(response, &corev1.InvocationUsageResponse{}, err)
}

func (api *grpcAPI) PricingCatalogCurrent(
	ctx context.Context,
	request *corev1.PricingCatalogCurrentRequest,
) (*corev1.PricingCatalogCurrentResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.PricingCatalogCurrent(
		ctx,
		agentprovider.Scope{Provider: request.GetProvider().GetProvider()},
	)
	return encodeRPC(response, &corev1.PricingCatalogCurrentResponse{}, err)
}

func (api *grpcAPI) SessionDetail(
	ctx context.Context,
	request *corev1.SessionDetailRequest,
) (*corev1.SessionDetailResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	query := usagecost.SessionDetailRequest{
		Provider:  agentprovider.Scope{Provider: request.GetProvider().GetProvider()},
		SessionID: request.GetSessionId(), TurnPage: fromProtoPage(request.GetTurnPage()),
	}
	if request != nil && request.ReportingTimezone != nil {
		timezone := request.GetReportingTimezone()
		query.ReportingTimezone = &timezone
	}
	response, err := api.service.SessionDetail(ctx, query)
	return encodeRPC(response, &corev1.SessionDetailResponse{}, err)
}

func (api *grpcAPI) ListProjects(
	ctx context.Context,
	request *corev1.ListProjectsRequest,
) (*corev1.ProjectListResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.ListProjects(ctx, fromProtoQuery(request.GetQuery()))
	if err != nil {
		return nil, toGRPCError(err)
	}
	target, err := encodeDirectProjectListResponse(response)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return target, nil
}

func (api *grpcAPI) ProjectDetail(
	ctx context.Context,
	request *corev1.ProjectDetailRequest,
) (*corev1.ProjectDetailResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	query := usagecost.ProjectDetailRequest{
		Provider:     agentprovider.Scope{Provider: request.GetProvider().GetProvider()},
		DimensionKey: request.GetDimensionKey(), Range: fromProtoDateRange(request.GetRange()),
		SessionPage: fromProtoPage(request.GetSessionPage()), ModelPage: fromProtoPage(request.GetModelPage()),
	}
	if request.ExactRange != nil {
		rangeValue := fromProtoExactTimeRange(request.GetExactRange())
		query.ExactRange = &rangeValue
	}
	response, err := api.service.ProjectDetail(ctx, query)
	return encodeRPC(response, &corev1.ProjectDetailResponse{}, err)
}

func (api *grpcAPI) QuotaCurrent(
	ctx context.Context,
	request *corev1.QuotaCurrentRequest,
) (*corev1.QuotaCurrentResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.QuotaCurrent(
		ctx,
		agentprovider.Scope{Provider: request.GetProvider().GetProvider()},
		request.GetEvaluatedAtMs(),
	)
	if err != nil {
		return nil, toGRPCError(err)
	}
	target, err := encodeDirectQuotaCurrentResponse(response)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return target, nil
}

func (api *grpcAPI) APISubscriptionsCurrent(
	ctx context.Context,
	request *corev1.APISubscriptionsCurrentRequest,
) (*corev1.APISubscriptionsCurrentResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.APISubscriptionsCurrent(ctx, request.GetEvaluatedAtMs())
	return encodeRPC(response, &corev1.APISubscriptionsCurrentResponse{}, err)
}

func (api *grpcAPI) APICredentialStatus(
	ctx context.Context,
	_ *corev1.APICredentialStatusRequest,
) (*corev1.APICredentialStatusResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	credentialStatus, err := api.service.APICredentialStatus(ctx)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return toProtoAPICredentialStatus(credentialStatus), nil
}

func (api *grpcAPI) UpdateAPICredential(
	ctx context.Context,
	request *corev1.UpdateAPICredentialRequest,
) (*corev1.APICredentialStatusResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	update := core.APICredentialUpdateRequest{}
	if request != nil {
		update.Service = request.GetService()
		switch action := request.GetAction().(type) {
		case *corev1.UpdateAPICredentialRequest_Secret:
			update.Secret = append([]byte(nil), action.Secret...)
			defer clear(update.Secret)
		case *corev1.UpdateAPICredentialRequest_Delete:
			update.Delete = action.Delete
		}
	}
	credentialStatus, err := api.service.UpdateAPICredential(ctx, update)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return toProtoAPICredentialStatus(credentialStatus), nil
}

func toProtoAPICredentialStatus(
	status apisubscriptions.CredentialStatus,
) *corev1.APICredentialStatusResponse {
	return &corev1.APICredentialStatusResponse{
		DeepSeekConfigured:   status.DeepSeekConfigured,
		OpenCodeGoConfigured: status.OpenCodeGoConfigured,
	}
}

func (api *grpcAPI) QuotaPace(
	ctx context.Context,
	request *corev1.QuotaPaceRequest,
) (*corev1.QuotaPaceResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.QuotaPace(
		ctx,
		agentprovider.Scope{Provider: request.GetProvider().GetProvider()},
		request.GetEvaluatedAtMs(),
	)
	if err != nil {
		return nil, toGRPCError(err)
	}
	target, err := encodeDirectQuotaPaceResponse(response)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return target, nil
}

func (api *grpcAPI) RequestQuotaRefresh(
	ctx context.Context,
	request *corev1.QuotaRefreshRequest,
) (*corev1.QuotaRefreshReceipt, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.RequestQuotaRefresh(
		ctx,
		agentprovider.Scope{Provider: request.GetProvider().GetProvider()},
		quotaonline.RefreshSource(request.GetSource()),
	)
	return encodeRPC(response, &corev1.QuotaRefreshReceipt{}, err)
}

func (api *grpcAPI) RequestProviderRefresh(
	ctx context.Context,
	request *corev1.ProviderRefreshRequest,
) (*corev1.ProviderRefreshReceipt, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.RequestProviderRefresh(ctx, request.GetTrigger())
	return encodeRPC(response, &corev1.ProviderRefreshReceipt{}, err)
}

func (api *grpcAPI) ListSources(
	ctx context.Context,
	request *corev1.ListSourcesRequest,
) (*corev1.SourceListResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.ListSources(ctx, fromProtoQuery(request.GetQuery()))
	return encodeRPC(response, &corev1.SourceListResponse{}, err)
}

func (api *grpcAPI) Source(
	ctx context.Context,
	request *corev1.SourceRequest,
) (*corev1.SourceDetailResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.Source(ctx, runtimeinfo.SourceDetailRequest{SourceKey: request.GetSourceKey()})
	return encodeRPC(response, &corev1.SourceDetailResponse{}, err)
}

func (api *grpcAPI) ListJobs(
	ctx context.Context,
	request *corev1.ListJobsRequest,
) (*corev1.JobListResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.ListJobs(ctx, fromProtoQuery(request.GetQuery()))
	return encodeRPC(response, &corev1.JobListResponse{}, err)
}

func (api *grpcAPI) Job(
	ctx context.Context,
	request *corev1.JobRequest,
) (*corev1.JobDetailResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.Job(ctx, runtimeinfo.JobDetailRequest{JobID: request.GetJobId()})
	return encodeRPC(response, &corev1.JobDetailResponse{}, err)
}

func (api *grpcAPI) ListHealth(
	ctx context.Context,
	request *corev1.ListHealthRequest,
) (*corev1.HealthListResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.ListHealth(ctx, fromProtoQuery(request.GetQuery()))
	return encodeRPC(response, &corev1.HealthListResponse{}, err)
}

func (api *grpcAPI) Health(
	ctx context.Context,
	request *corev1.HealthRequest,
) (*corev1.HealthDetailResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.Health(ctx, runtimeinfo.HealthDetailRequest{EventID: request.GetEventId()})
	return encodeRPC(response, &corev1.HealthDetailResponse{}, err)
}

func (api *grpcAPI) HealthProjection(
	ctx context.Context,
	_ *corev1.HealthProjectionRequest,
) (*corev1.HealthProjectionResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.HealthProjection(ctx)
	return encodeRPC(response, &corev1.HealthProjectionResponse{}, err)
}

func (api *grpcAPI) DataHealth(
	ctx context.Context,
	request *corev1.DataHealthRequest,
) (*corev1.DataHealthResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.DataHealth(ctx, request.GetEvaluatedAtMs())
	return encodeRPC(response, &corev1.DataHealthResponse{}, err)
}

func (api *grpcAPI) Settings(
	ctx context.Context,
	_ *corev1.SettingsRequest,
) (*corev1.SettingsResponse, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.Settings(ctx)
	return encodeRPC(response, &corev1.SettingsResponse{}, err)
}

func (api *grpcAPI) UpdateSettings(
	ctx context.Context,
	request *corev1.UpdateSettingsRequest,
) (*corev1.SettingsUpdateReceipt, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	var agyOnlineEnabled *bool
	if request.GetOnline().AgyOnlineEnabled != nil {
		value := request.GetOnline().GetAgyOnlineEnabled()
		agyOnlineEnabled = &value
	}
	var openCodeDatabasePaths *[]string
	if sources := request.GetOpencodeSources(); sources != nil {
		openCodeDatabasePaths = new(sources.GetDatabasePaths())
	}
	response, err := api.service.UpdateSettings(ctx, core.SettingsUpdateRequest{
		OpenCodeDatabasePaths: openCodeDatabasePaths,
		ExpectedRevision:      request.GetExpectedRevision(),
		Providers:             mapSettingsProviderUpdates(request.GetProviders()),
		Online: core.SettingsOnlineUpdate{
			QuotaEnabled:           request.GetOnline().GetQuotaEnabled(),
			ResetCreditsEnabled:    request.GetOnline().GetResetCreditsEnabled(),
			CursorOnlineEnabled:    request.GetOnline().GetCursorOnlineEnabled(),
			GrokQuotaEnabled:       request.GetOnline().GetGrokQuotaEnabled(),
			GrokAutoRefreshEnabled: request.GetOnline().GetGrokAutoRefreshEnabled(),
			AGYOnlineEnabled:       agyOnlineEnabled,
		},
		CodexAccounts: core.SettingsCodexAccountsUpdate{
			RetainQuotaHistory: request.GetCodexAccounts().GetRetainQuotaHistory(),
		},
		Refresh: core.SettingsRefreshUpdate{
			QuotaIntervalSeconds:        request.GetRefresh().GetQuotaIntervalSeconds(),
			ResetCreditsIntervalSeconds: request.GetRefresh().GetResetCreditsIntervalSeconds(),
			ReconcileIntervalSeconds:    request.GetRefresh().GetReconcileIntervalSeconds(),
			JSONLDebounceMilliseconds:   request.GetRefresh().GetJsonlDebounceMilliseconds(),
		},
		Updates: core.SettingsUpdatesUpdate{
			AutoCheckEnabled:     request.GetUpdates().GetAutoCheckEnabled(),
			CheckIntervalSeconds: request.GetUpdates().GetCheckIntervalSeconds(),
			Channel:              request.GetUpdates().GetChannel(),
		},
		UI: core.SettingsUIUpdate{
			LaunchBehavior: request.GetUi().GetLaunchBehavior(),
			OverviewRange:  request.GetUi().GetOverviewRange(),
			Locale:         request.GetUi().GetLocale(),
		},
	})
	return encodeRPC(response, &corev1.SettingsUpdateReceipt{}, err)
}

func (api *grpcAPI) PlanHomeSwitch(
	ctx context.Context,
	request *corev1.PlanHomeSwitchRequest,
) (*corev1.HomeSwitchPlanReceipt, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.PlanHomeSwitch(ctx, core.HomeSwitchPlanRequest{
		TargetPath: request.GetTargetPath(), Strategy: core.HomeSwitchStrategy(request.GetStrategy()),
	})
	return encodeRPC(response, &corev1.HomeSwitchPlanReceipt{}, err)
}

func (api *grpcAPI) ConfirmHomeSwitch(
	ctx context.Context,
	_ *corev1.ConfirmHomeSwitchRequest,
) (*corev1.HomeSwitchReceipt, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.ConfirmHomeSwitch(ctx)
	return encodeRPC(response, &corev1.HomeSwitchReceipt{}, err)
}

func (api *grpcAPI) RecoverHomeSwitch(
	ctx context.Context,
	_ *corev1.RecoverHomeSwitchRequest,
) (*corev1.HomeSwitchReceipt, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.RecoverHomeSwitch(ctx)
	return encodeRPC(response, &corev1.HomeSwitchReceipt{}, err)
}

func (api *grpcAPI) RunRuntimeAction(
	ctx context.Context,
	request *corev1.RuntimeActionRequest,
) (*corev1.RuntimeActionReceipt, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.RunRuntimeAction(ctx, core.RuntimeAction(request.GetAction()))
	return encodeRPC(response, &corev1.RuntimeActionReceipt{}, err)
}

func (api *grpcAPI) AnalyzeSessionIndexRepair(
	ctx context.Context,
	_ *corev1.AnalyzeSessionIndexRepairRequest,
) (*corev1.RepairDryRunReceipt, error) {
	if api == nil || api.service == nil {
		return nil, coreServiceUnavailable()
	}
	response, err := api.service.AnalyzeSessionIndexRepair(ctx)
	return encodeRPC(response, &corev1.RepairDryRunReceipt{}, err)
}

func encodeRPC[T proto.Message](source any, target T, err error) (T, error) {
	if err != nil {
		var zero T
		return zero, toGRPCError(err)
	}
	if err := core.EncodeResponse(source, target); err != nil {
		var zero T
		return zero, toGRPCError(err)
	}
	return target, nil
}

func fromProtoPage(page *corev1.PageRequest) basequery.PageRequest {
	if page == nil {
		return basequery.PageRequest{}
	}
	result := basequery.PageRequest{Limit: int(page.Limit)}
	if page.Cursor != nil {
		cursor := page.GetCursor()
		result.Cursor = &cursor
	}
	return result
}

func fromProtoDateRange(dateRange *corev1.LocalDateRange) basequery.LocalDateRange {
	if dateRange == nil {
		return basequery.LocalDateRange{}
	}
	return basequery.LocalDateRange{
		StartDate: dateRange.StartDate, EndDateExclusive: dateRange.EndDateExclusive, TimeZone: dateRange.TimeZone,
	}
}

func fromProtoExactTimeRange(timeRange *corev1.UTCTimeRange) basequery.UTCTimeRange {
	if timeRange == nil {
		return basequery.UTCTimeRange{}
	}
	return basequery.UTCTimeRange{
		StartAtMS: timeRange.StartAtMs, EndAtMS: timeRange.EndAtMs, TimeZone: timeRange.TimeZone,
	}
}

func fromProtoDashboardSummaryRequest(request *corev1.DashboardSummaryRequest) dashboardsummary.Request {
	if request == nil {
		return dashboardsummary.Request{}
	}
	result := dashboardsummary.Request{
		Range:         fromProtoDateRange(request.GetRange()),
		ActivityRange: fromProtoDateRange(request.GetActivityRange()),
		Granularity:   usagecost.TrendGranularity(request.GetGranularity()),
	}
	if request.ExactRange != nil {
		rangeValue := fromProtoExactTimeRange(request.GetExactRange())
		result.ExactRange = &rangeValue
	}
	if request.EvaluatedAtMs != nil {
		evaluated := request.GetEvaluatedAtMs()
		result.EvaluatedAtMS = &evaluated
	}
	return result
}

func fromProtoUsageCostRequest(request *corev1.UsageCostRequest) usagecost.UsageCostRequest {
	if request == nil {
		return usagecost.UsageCostRequest{}
	}
	result := usagecost.UsageCostRequest{
		Provider: agentprovider.Scope{Provider: request.GetProvider().GetProvider()},
		Range:    fromProtoDateRange(request.GetRange()), Granularity: usagecost.TrendGranularity(request.GetGranularity()),
		IncludeActivityDistribution: request.GetIncludeActivityDistribution(),
		TokenTotalsOnly:             request.GetTokenTotalsOnly(),
	}
	if request.ExactRange != nil {
		result.ExactRange = &basequery.UTCTimeRange{
			StartAtMS: request.ExactRange.StartAtMs,
			EndAtMS:   request.ExactRange.EndAtMs,
			TimeZone:  request.ExactRange.TimeZone,
		}
	}
	return result
}

func fromProtoInvocationUsageRequest(request *corev1.InvocationUsageRequest) invocationusage.InvocationUsageRequest {
	if request == nil {
		return invocationusage.InvocationUsageRequest{}
	}
	return invocationusage.InvocationUsageRequest{
		Provider:    agentprovider.Scope{Provider: request.GetProvider().GetProvider()},
		Range:       fromProtoExactTimeRange(request.GetRange()),
		Granularity: invocationusage.Granularity(request.GetGranularity()),
		SourceClass: invocationusage.SourceClass(request.GetSourceClass()),
		TopLimit:    int(request.GetTopLimit()),
	}
}

func mapSettingsProviderUpdates(values []*corev1.SettingsProviderUpdate) []core.SettingsProviderUpdate {
	mapped := make([]core.SettingsProviderUpdate, 0, len(values))
	for _, value := range values {
		if value == nil {
			continue
		}
		mapped = append(mapped, core.SettingsProviderUpdate{
			Provider: value.GetProvider(), Intent: value.GetIntent().String(),
		})
	}
	return mapped
}

func coreServiceUnavailable() error {
	return status.Error(codes.FailedPrecondition, "core service unavailable")
}

package core

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/apisubscriptions"
	"github.com/SisyphusSQ/codex-pulse/internal/codex/accountquota"
	quotaonline "github.com/SisyphusSQ/codex-pulse/internal/codex/quota"
	"github.com/SisyphusSQ/codex-pulse/internal/codex/subscriptionaccounts"
	"github.com/SisyphusSQ/codex-pulse/internal/codex/subscriptiontier"
	healthmodel "github.com/SisyphusSQ/codex-pulse/internal/health"
	"github.com/SisyphusSQ/codex-pulse/internal/lightindex"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/dashboardsummary"
	"github.com/SisyphusSQ/codex-pulse/internal/query/invocationusage"
	"github.com/SisyphusSQ/codex-pulse/internal/query/pricingcatalog"
	"github.com/SisyphusSQ/codex-pulse/internal/query/runtimeinfo"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

const (
	ContractVersion        = "core-rpc-v9"
	ProviderControlVersion = "provider-control-v1"
)

var (
	ErrService = errors.New("core service is unavailable")
	ErrQuery   = errors.New("core query failed")
)

type usageCostQuery interface {
	UsageCost(context.Context, usagecost.UsageCostRequest) (usagecost.UsageCostResponse, error)
	ListSessions(context.Context, basequery.Request) (usagecost.SessionListResponse, error)
	SessionDetail(context.Context, usagecost.SessionDetailRequest) (usagecost.SessionDetailResponse, error)
	ListProjects(context.Context, basequery.Request) (usagecost.ProjectListResponse, error)
	ProjectDetail(context.Context, usagecost.ProjectDetailRequest) (usagecost.ProjectDetailResponse, error)
}

type invocationUsageQuery interface {
	InvocationUsage(context.Context, invocationusage.InvocationUsageRequest) (invocationusage.InvocationUsageResponse, error)
}

type dashboardSummaryQuery interface {
	DashboardSummary(context.Context, dashboardsummary.Request) (dashboardsummary.Response, error)
}

type runtimeInfoQuery interface {
	QuotaCurrent(context.Context, int64) (runtimeinfo.QuotaCurrentResponse, error)
	QuotaPace(context.Context, int64) (runtimeinfo.QuotaPaceResponse, error)
	ListSources(context.Context, basequery.Request) (runtimeinfo.SourceListResponse, error)
	Source(context.Context, runtimeinfo.SourceDetailRequest) (runtimeinfo.SourceDetailResponse, error)
	ListJobs(context.Context, basequery.Request) (runtimeinfo.JobListResponse, error)
	Job(context.Context, runtimeinfo.JobDetailRequest) (runtimeinfo.JobDetailResponse, error)
	ListHealth(context.Context, basequery.Request) (runtimeinfo.HealthListResponse, error)
	Health(context.Context, runtimeinfo.HealthDetailRequest) (runtimeinfo.HealthDetailResponse, error)
	DataHealth(context.Context, int64) (runtimeinfo.DataHealthResponse, error)
	Settings(context.Context) (runtimeinfo.SettingsResponse, error)
}

type pricingCatalogQuery interface {
	Current(context.Context, agentprovider.Scope) (pricingcatalog.CurrentResponse, error)
}

type agentQuotaQuery interface {
	QuotaCurrent(context.Context, agentprovider.Scope, int64) (runtimeinfo.QuotaCurrentResponse, error)
	QuotaPace(context.Context, agentprovider.Scope, int64) (runtimeinfo.QuotaPaceResponse, error)
}

type quotaRefreshCommand interface {
	RequestQuotaRefreshResult(context.Context, quotaonline.RefreshSource) (store.SourceRefreshSchedule, bool, error)
}

type quotaRefreshStatusReader interface {
	QuotaRefreshStatus() quotaonline.RefreshRuntimeStatus
}

type providerQuotaRefreshCommand interface {
	RefreshQuota(context.Context, agentprovider.Scope) (agentprovider.Context, error)
}

type providerRefreshCommand interface {
	Refresh(context.Context, string) (ProviderRefreshReceipt, error)
}

type ProviderRefreshComponentResult struct {
	Component     string `json:"component"`
	Status        string `json:"status"`
	ReasonCode    string `json:"reasonCode"`
	Attempted     bool   `json:"attempted"`
	CommittedAtMS *int64 `json:"committedAtMs,omitempty"`
	ObservedAtMS  *int64 `json:"observedAtMs,omitempty"`
}

type ProviderRefreshResult struct {
	Provider   string                           `json:"provider"`
	Status     string                           `json:"status"`
	Components []ProviderRefreshComponentResult `json:"components"`
}

type ProviderRefreshReceipt struct {
	Trigger   string                  `json:"trigger"`
	Providers []ProviderRefreshResult `json:"providers"`
}

type accountSnapshotQuery interface {
	AccountSnapshot(context.Context, AccountSnapshotQuery) (AccountSnapshot, error)
}

type apiSubscriptionsQuery interface {
	Current(context.Context, int64) (apisubscriptions.CurrentSnapshot, error)
}

type apiCredentialStore interface {
	Status(context.Context) (apisubscriptions.CredentialStatus, error)
	Save(context.Context, string, []byte) error
	Delete(context.Context, string) error
}

type sessionDeepIndexCommand interface {
	DeepIndexSession(context.Context, string) (lightindex.DeepIndexResult, error)
}

type healthProjectionQuery interface {
	Projection() healthmodel.Projection
}

type QueryObserver interface {
	Observe(time.Duration)
}

type ServiceConfig struct {
	Reporting            reportingControl
	UsageCost            usageCostQuery
	InvocationUsage      invocationUsageQuery
	DashboardSummary     dashboardSummaryQuery
	PricingCatalog       pricingCatalogQuery
	RuntimeInfo          runtimeInfoQuery
	QuotaInfo            agentQuotaQuery
	QuotaRefresh         quotaRefreshCommand
	ProviderQuotaRefresh providerQuotaRefreshCommand
	ProviderRefresh      providerRefreshCommand
	RuntimeControls      runtimeControlCommand
	HealthProjection     healthProjectionQuery
	AccountSnapshot      accountSnapshotQuery
	APISubscriptions     apiSubscriptionsQuery
	APICredentials       apiCredentialStore
	CodexSubscriptions   CodexSubscriptionAccounts
	CodexAccountQuotas   CodexAccountQuotas
	QueryObserver        QueryObserver
	SessionDeepIndex     sessionDeepIndexCommand
}

// Service 是 Go Helper 唯一的业务 facade；未导出依赖阻止 Store、文件系统和凭据原语进入 RPC surface。
type Service struct {
	reportingMu          sync.RWMutex
	reporting            reportingControl
	usageCost            usageCostQuery
	invocationUsage      invocationUsageQuery
	dashboardSummary     dashboardSummaryQuery
	pricingCatalog       pricingCatalogQuery
	runtimeInfo          runtimeInfoQuery
	quotaInfo            agentQuotaQuery
	quotaMu              sync.RWMutex
	quotaRefresh         quotaRefreshCommand
	providerQuotaRefresh providerQuotaRefreshCommand
	providerRefreshMu    sync.RWMutex
	providerRefresh      providerRefreshCommand
	runtimeMu            sync.RWMutex
	runtimeControls      runtimeControlCommand
	deepMu               sync.RWMutex
	sessionDeepIndex     sessionDeepIndexCommand
	healthMu             sync.RWMutex
	healthProjection     healthProjectionQuery
	accountMu            sync.RWMutex
	accountSnapshot      accountSnapshotQuery
	apiSubscriptions     apiSubscriptionsQuery
	apiCredentials       apiCredentialStore
	codexSubscriptions   CodexSubscriptionAccounts
	codexAccountQuotas   CodexAccountQuotas
	queryObserver        QueryObserver
}

func NewService(config ServiceConfig) (*Service, error) {
	if config.UsageCost == nil || config.InvocationUsage == nil || config.PricingCatalog == nil || config.RuntimeInfo == nil {
		return nil, ErrService
	}
	return &Service{
		reporting:            config.Reporting,
		usageCost:            config.UsageCost,
		invocationUsage:      config.InvocationUsage,
		dashboardSummary:     config.DashboardSummary,
		pricingCatalog:       config.PricingCatalog,
		runtimeInfo:          config.RuntimeInfo,
		quotaInfo:            config.QuotaInfo,
		quotaRefresh:         config.QuotaRefresh,
		providerQuotaRefresh: config.ProviderQuotaRefresh,
		providerRefresh:      config.ProviderRefresh,
		runtimeControls:      config.RuntimeControls,
		sessionDeepIndex:     config.SessionDeepIndex,
		queryObserver:        config.QueryObserver,
		healthProjection:     config.HealthProjection,
		accountSnapshot:      config.AccountSnapshot,
		apiSubscriptions:     config.APISubscriptions,
		apiCredentials:       config.APICredentials,
		codexSubscriptions:   config.CodexSubscriptions,
		codexAccountQuotas:   config.CodexAccountQuotas,
	}, nil
}

func (service *Service) bindSessionDeepIndex(command sessionDeepIndexCommand) error {
	if service == nil || command == nil {
		return ErrService
	}
	service.deepMu.Lock()
	defer service.deepMu.Unlock()
	if service.sessionDeepIndex != nil {
		return ErrService
	}
	service.sessionDeepIndex = command
	return nil
}

func (service *Service) bindRuntimeControls(command runtimeControlCommand) error {
	if service == nil || command == nil {
		return ErrService
	}
	service.runtimeMu.Lock()
	defer service.runtimeMu.Unlock()
	if service.runtimeControls != nil {
		return ErrService
	}
	service.runtimeControls = command
	return nil
}

func (service *Service) bindQuotaRefresh(command quotaRefreshCommand) error {
	if service == nil || command == nil {
		return ErrService
	}
	service.quotaMu.Lock()
	defer service.quotaMu.Unlock()
	if service.quotaRefresh != nil {
		return ErrService
	}
	service.quotaRefresh = command
	return nil
}

func (service *Service) bindHealthProjection(query healthProjectionQuery) error {
	if service == nil || query == nil {
		return ErrService
	}
	service.healthMu.Lock()
	defer service.healthMu.Unlock()
	if service.healthProjection != nil {
		return ErrService
	}
	service.healthProjection = query
	return nil
}

func (service *Service) bindAccountSnapshot(query accountSnapshotQuery) error {
	if service == nil || query == nil {
		return ErrService
	}
	service.accountMu.Lock()
	defer service.accountMu.Unlock()
	if service.accountSnapshot != nil {
		return ErrService
	}
	service.accountSnapshot = query
	return nil
}

// BindDependencies attaches runtime capabilities without widening Service's
// exported RPC-shaped method surface. Each capability can be bound once.
func BindDependencies(service *Service, config ServiceConfig) error {
	if service == nil {
		return ErrService
	}
	if config.Reporting != nil {
		if err := service.bindReporting(config.Reporting); err != nil {
			return err
		}
	}
	if config.QuotaRefresh != nil {
		if err := service.bindQuotaRefresh(config.QuotaRefresh); err != nil {
			return err
		}
	}
	if config.RuntimeControls != nil {
		if err := service.bindRuntimeControls(config.RuntimeControls); err != nil {
			return err
		}
	}
	if config.SessionDeepIndex != nil {
		if err := service.bindSessionDeepIndex(config.SessionDeepIndex); err != nil {
			return err
		}
	}
	if config.HealthProjection != nil {
		if err := service.bindHealthProjection(config.HealthProjection); err != nil {
			return err
		}
	}
	if config.AccountSnapshot != nil {
		if err := service.bindAccountSnapshot(config.AccountSnapshot); err != nil {
			return err
		}
	}
	if config.ProviderRefresh != nil {
		if err := service.bindProviderRefresh(config.ProviderRefresh); err != nil {
			return err
		}
	}
	return nil
}

func (service *Service) bindProviderRefresh(command providerRefreshCommand) error {
	if service == nil || command == nil {
		return ErrService
	}
	service.providerRefreshMu.Lock()
	defer service.providerRefreshMu.Unlock()
	if service.providerRefresh != nil {
		return ErrService
	}
	service.providerRefresh = command
	return nil
}

type MethodKind string

const (
	MethodQuery   MethodKind = "query"
	MethodCommand MethodKind = "command"
)

type MethodInfo struct {
	Name string     `json:"name"`
	Kind MethodKind `json:"kind"`
}

type ContractInfo struct {
	Version                          string                  `json:"version"`
	QueryVersion                     string                  `json:"queryVersion"`
	UsageCostVersion                 string                  `json:"usageCostVersion"`
	InvocationUsageVersion           string                  `json:"invocationUsageVersion"`
	PricingCatalogVersion            string                  `json:"pricingCatalogVersion"`
	RuntimeInfoVersion               string                  `json:"runtimeInfoVersion"`
	DashboardSummaryVersion          string                  `json:"dashboardSummaryVersion"`
	CodexProTierVersion              string                  `json:"codexProTierVersion"`
	CodexSubscriptionAccountsVersion string                  `json:"codexSubscriptionAccountsVersion"`
	CodexAccountQuotasVersion        string                  `json:"codexAccountQuotasVersion"`
	ProviderControlVersion           string                  `json:"providerControlVersion"`
	Methods                          []MethodInfo            `json:"methods"`
	CommandMethods                   []string                `json:"commandMethods"`
	ErrorExample                     basequery.ErrorEnvelope `json:"errorExample"`
}

var methodAllowlist = []MethodInfo{
	{Name: "ReportingStatus", Kind: MethodQuery},
	{Name: "PairReporting", Kind: MethodCommand},
	{Name: "ConfigureReporting", Kind: MethodCommand},
	{Name: "SyncReportingNow", Kind: MethodCommand},
	{Name: "FullSyncReporting", Kind: MethodCommand},
	{Name: "Contracts", Kind: MethodQuery},
	{Name: "AccountSnapshot", Kind: MethodQuery},
	{Name: "ListCodexSubscriptionAccounts", Kind: MethodQuery},
	{Name: "ListCodexAccountQuotas", Kind: MethodQuery},
	{Name: "ClearCodexAccountQuotaHistory", Kind: MethodCommand},
	{Name: "CreateCodexSubscriptionAccount", Kind: MethodCommand},
	{Name: "UpdateCodexSubscriptionAccount", Kind: MethodCommand},
	{Name: "LinkCodexSubscriptionAccount", Kind: MethodCommand},
	{Name: "UnlinkCodexSubscriptionAccount", Kind: MethodCommand},
	{Name: "LinkLegacyQuotaHistory", Kind: MethodCommand},
	{Name: "UnlinkLegacyQuotaHistory", Kind: MethodCommand},
	{Name: "DeleteCodexSubscriptionAccount", Kind: MethodCommand},
	{Name: "APISubscriptionsCurrent", Kind: MethodQuery},
	{Name: "APICredentialStatus", Kind: MethodQuery},
	{Name: "UsageCost", Kind: MethodQuery},
	{Name: "DashboardSummary", Kind: MethodQuery},
	{Name: "InvocationUsage", Kind: MethodQuery},
	{Name: "PricingCatalogCurrent", Kind: MethodQuery},
	{Name: "ListSessions", Kind: MethodQuery},
	{Name: "SessionDetail", Kind: MethodQuery},
	{Name: "ListProjects", Kind: MethodQuery},
	{Name: "ProjectDetail", Kind: MethodQuery},
	{Name: "QuotaCurrent", Kind: MethodQuery},
	{Name: "QuotaPace", Kind: MethodQuery},
	{Name: "RequestQuotaRefresh", Kind: MethodCommand},
	{Name: "RequestProviderRefresh", Kind: MethodCommand},
	{Name: "UpdateAPICredential", Kind: MethodCommand},
	{Name: "UpdateSettings", Kind: MethodCommand},
	{Name: "PlanHomeSwitch", Kind: MethodCommand},
	{Name: "ConfirmHomeSwitch", Kind: MethodCommand},
	{Name: "RecoverHomeSwitch", Kind: MethodCommand},
	{Name: "RunRuntimeAction", Kind: MethodCommand},
	{Name: "AnalyzeSessionIndexRepair", Kind: MethodCommand},
	{Name: "ListSources", Kind: MethodQuery},
	{Name: "Source", Kind: MethodQuery},
	{Name: "ListJobs", Kind: MethodQuery},
	{Name: "Job", Kind: MethodQuery},
	{Name: "ListHealth", Kind: MethodQuery},
	{Name: "Health", Kind: MethodQuery},
	{Name: "HealthProjection", Kind: MethodQuery},
	{Name: "DataHealth", Kind: MethodQuery},
	{Name: "Settings", Kind: MethodQuery},
}

func (service *Service) Contracts() ContractInfo {
	return serviceQueryValue(service, func() ContractInfo {
		errorExample, _ := basequery.ErrorEnvelopeFrom(ErrService)
		return ContractInfo{
			Version: ContractVersion, QueryVersion: basequery.ContractVersion,
			UsageCostVersion:                 usagecost.ContractVersion,
			InvocationUsageVersion:           invocationusage.ContractVersion,
			PricingCatalogVersion:            pricingcatalog.ContractVersion,
			RuntimeInfoVersion:               runtimeinfo.ContractVersion,
			DashboardSummaryVersion:          dashboardsummary.ContractVersion,
			CodexProTierVersion:              subscriptiontier.ContractVersion,
			CodexSubscriptionAccountsVersion: subscriptionaccounts.ContractVersion,
			CodexAccountQuotasVersion:        accountquota.ContractVersion,
			ProviderControlVersion:           ProviderControlVersion,
			Methods:                          append([]MethodInfo(nil), methodAllowlist...),
			CommandMethods: []string{
				"PairReporting", "ConfigureReporting", "SyncReportingNow", "FullSyncReporting",
				"RequestQuotaRefresh", "RequestProviderRefresh", "UpdateAPICredential", "UpdateSettings", "PlanHomeSwitch", "ConfirmHomeSwitch",
				"RecoverHomeSwitch", "RunRuntimeAction", "AnalyzeSessionIndexRepair",
				"CreateCodexSubscriptionAccount", "UpdateCodexSubscriptionAccount", "DeleteCodexSubscriptionAccount", "LinkCodexSubscriptionAccount", "UnlinkCodexSubscriptionAccount",
				"LinkLegacyQuotaHistory", "UnlinkLegacyQuotaHistory", "ClearCodexAccountQuotaHistory",
			}, ErrorExample: errorExample,
		}
	})
}

type AccountIdentity struct {
	Type     string  `json:"type"`
	Email    *string `json:"email,omitempty"`
	PlanType *string `json:"planType,omitempty"`
}

type AccountSnapshot struct {
	Account      *AccountIdentity              `json:"account,omitempty"`
	Binding      *store.CodexAccountBinding    `json:"binding,omitempty"`
	ProTier      *subscriptiontier.Snapshot    `json:"proTier,omitempty"`
	Subscription *subscriptionaccounts.Account `json:"-"`
}

func (service *Service) AccountSnapshot(ctx context.Context, query AccountSnapshotQuery) (AccountSnapshot, error) {
	if service == nil {
		return AccountSnapshot{}, newServiceFailure(ErrService)
	}
	provider, err := agentprovider.Normalize(query.Scope.Provider)
	if err != nil {
		return AccountSnapshot{}, newServiceFailure(basequery.NewValidationFailure("provider", err))
	}
	if provider == agentprovider.Codex {
		if err := validateSubscriptionEvaluation(query.EvaluatedAtMS, query.TimeZone); err != nil {
			return AccountSnapshot{}, newServiceFailure(err)
		}
	}
	service.accountMu.RLock()
	accountQuery := service.accountSnapshot
	service.accountMu.RUnlock()
	if accountQuery == nil {
		return AccountSnapshot{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (AccountSnapshot, error) {
		snapshot, err := accountQuery.AccountSnapshot(ctx, query)
		if err != nil {
			return AccountSnapshot{}, err
		}
		if provider != agentprovider.Codex {
			snapshot.Subscription = nil
		}
		return snapshot, nil
	})
}

func (service *Service) APISubscriptionsCurrent(
	ctx context.Context,
	evaluatedAtMS int64,
) (apisubscriptions.CurrentSnapshot, error) {
	if service == nil || service.apiSubscriptions == nil {
		return apisubscriptions.CurrentSnapshot{}, newServiceFailure(ErrService)
	}
	if evaluatedAtMS <= 0 {
		return apisubscriptions.CurrentSnapshot{}, newServiceFailure(
			basequery.NewValidationFailure("evaluatedAtMS", nil),
		)
	}
	return serviceQueryCall(service, func() (apisubscriptions.CurrentSnapshot, error) {
		return service.apiSubscriptions.Current(ctx, evaluatedAtMS)
	})
}

// APICredentialUpdateRequest describes one explicit save or delete operation.
type APICredentialUpdateRequest struct {
	Service string
	Secret  []byte
	Delete  bool
}

func (service *Service) APICredentialStatus(
	ctx context.Context,
) (apisubscriptions.CredentialStatus, error) {
	if service == nil || service.apiCredentials == nil {
		return apisubscriptions.CredentialStatus{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (apisubscriptions.CredentialStatus, error) {
		status, err := service.apiCredentials.Status(ctx)
		if err != nil {
			return apisubscriptions.CredentialStatus{}, basequery.NewUnavailableFailure(err)
		}
		return status, nil
	})
}

func (service *Service) UpdateAPICredential(
	ctx context.Context,
	request APICredentialUpdateRequest,
) (apisubscriptions.CredentialStatus, error) {
	if service == nil || service.apiCredentials == nil {
		return apisubscriptions.CredentialStatus{}, newServiceFailure(ErrService)
	}
	if request.Service != apisubscriptions.ServiceDeepSeek &&
		request.Service != apisubscriptions.ServiceOpenCodeGo {
		return apisubscriptions.CredentialStatus{}, newServiceFailure(
			basequery.NewValidationFailure("service", nil),
		)
	}
	hasSecret := len(bytes.TrimSpace(request.Secret)) > 0
	if hasSecret == request.Delete {
		return apisubscriptions.CredentialStatus{}, newServiceFailure(
			basequery.NewValidationFailure("secret", nil),
		)
	}
	return serviceQueryCall(service, func() (apisubscriptions.CredentialStatus, error) {
		var err error
		if request.Delete {
			err = service.apiCredentials.Delete(ctx, request.Service)
		} else {
			err = service.apiCredentials.Save(ctx, request.Service, request.Secret)
		}
		if errors.Is(err, apisubscriptions.ErrInvalidCredential) {
			return apisubscriptions.CredentialStatus{}, basequery.NewValidationFailure("secret", err)
		}
		if err != nil {
			return apisubscriptions.CredentialStatus{}, basequery.NewUnavailableFailure(err)
		}
		status, err := service.apiCredentials.Status(ctx)
		if err != nil {
			return apisubscriptions.CredentialStatus{}, basequery.NewUnavailableFailure(err)
		}
		return status, nil
	})
}

type QuotaRefreshReceipt struct {
	Source          quotaonline.RefreshSource `json:"source"`
	NextDueAtMS     *int64                    `json:"nextDueAtMs"`
	Reason          store.SourceRefreshReason `json:"reason"`
	LastManualAtMS  *int64                    `json:"lastManualAtMs"`
	ProviderContext agentprovider.Context     `json:"providerContext"`
	Fetched         bool                      `json:"fetched"`
}

func (service *Service) RequestQuotaRefresh(
	ctx context.Context,
	scope agentprovider.Scope,
	source quotaonline.RefreshSource,
) (QuotaRefreshReceipt, error) {
	if service == nil {
		return QuotaRefreshReceipt{}, newServiceFailure(ErrService)
	}
	if source != quotaonline.RefreshSourceQuota && source != quotaonline.RefreshSourceResetCredits {
		return QuotaRefreshReceipt{}, newServiceFailure(
			basequery.NewValidationFailure("source", nil),
		)
	}
	provider, err := agentprovider.Normalize(scope.Provider)
	if err != nil {
		return QuotaRefreshReceipt{}, newServiceFailure(
			basequery.NewValidationFailure("provider", err),
		)
	}
	if provider != agentprovider.Codex && source != quotaonline.RefreshSourceQuota {
		return QuotaRefreshReceipt{}, newServiceFailure(
			basequery.NewValidationFailure("source", nil),
		)
	}
	if provider != agentprovider.Codex {
		if service.providerQuotaRefresh == nil {
			return QuotaRefreshReceipt{}, newServiceFailure(ErrService)
		}
		return serviceCall(func() (QuotaRefreshReceipt, error) {
			providerContext, err := service.providerQuotaRefresh.RefreshQuota(
				ctx, agentprovider.Scope{Provider: provider},
			)
			if err != nil {
				return QuotaRefreshReceipt{}, err
			}
			return QuotaRefreshReceipt{
				Source: source, Reason: store.RefreshReasonManual, ProviderContext: providerContext, Fetched: true,
			}, nil
		})
	}

	service.quotaMu.RLock()
	command := service.quotaRefresh
	service.quotaMu.RUnlock()
	if command == nil {
		return QuotaRefreshReceipt{}, newServiceFailure(ErrService)
	}
	return serviceCall(func() (QuotaRefreshReceipt, error) {
		schedule, fetched, err := command.RequestQuotaRefreshResult(ctx, source)
		if err != nil {
			return QuotaRefreshReceipt{}, err
		}
		return QuotaRefreshReceipt{
			Source: source, NextDueAtMS: cloneInt64(schedule.NextDueAtMS),
			Reason: schedule.Reason, LastManualAtMS: cloneInt64(schedule.LastManualAtMS),
			ProviderContext: agentprovider.CodexContext(),
			Fetched:         fetched,
		}, nil
	})
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func (service *Service) RequestProviderRefresh(
	ctx context.Context,
	trigger string,
) (ProviderRefreshReceipt, error) {
	if service == nil {
		return ProviderRefreshReceipt{}, newServiceFailure(ErrService)
	}
	service.providerRefreshMu.RLock()
	command := service.providerRefresh
	service.providerRefreshMu.RUnlock()
	if command == nil {
		return ProviderRefreshReceipt{}, newServiceFailure(ErrService)
	}
	return serviceCall(func() (ProviderRefreshReceipt, error) {
		return command.Refresh(ctx, trigger)
	})
}

func (service *Service) UsageCost(
	ctx context.Context,
	request usagecost.UsageCostRequest,
) (usagecost.UsageCostResponse, error) {
	if service == nil || service.usageCost == nil {
		return usagecost.UsageCostResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (usagecost.UsageCostResponse, error) {
		response, err := service.usageCost.UsageCost(ctx, request)
		if err != nil {
			return response, err
		}
		response.Trend = usagecost.WithModelBreakdowns(response.Trend, response.Models)
		return response, nil
	})
}

func (service *Service) DashboardSummary(
	ctx context.Context,
	request dashboardsummary.Request,
) (dashboardsummary.Response, error) {
	if service == nil || service.dashboardSummary == nil {
		return dashboardsummary.Response{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (dashboardsummary.Response, error) {
		return service.dashboardSummary.DashboardSummary(ctx, request)
	})
}

func (service *Service) InvocationUsage(
	ctx context.Context,
	request invocationusage.InvocationUsageRequest,
) (invocationusage.InvocationUsageResponse, error) {
	if service == nil || service.invocationUsage == nil {
		return invocationusage.InvocationUsageResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (invocationusage.InvocationUsageResponse, error) {
		return service.invocationUsage.InvocationUsage(ctx, request)
	})
}

func (service *Service) PricingCatalogCurrent(
	ctx context.Context,
	provider agentprovider.Scope,
) (pricingcatalog.CurrentResponse, error) {
	if service == nil || service.pricingCatalog == nil {
		return pricingcatalog.CurrentResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (pricingcatalog.CurrentResponse, error) {
		return service.pricingCatalog.Current(ctx, provider)
	})
}

func (service *Service) ListSessions(
	ctx context.Context,
	request basequery.Request,
) (usagecost.SessionListResponse, error) {
	if service == nil || service.usageCost == nil {
		return usagecost.SessionListResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (usagecost.SessionListResponse, error) {
		return service.usageCost.ListSessions(ctx, request)
	})
}

func (service *Service) SessionDetail(
	ctx context.Context,
	request usagecost.SessionDetailRequest,
) (usagecost.SessionDetailResponse, error) {
	if service == nil || service.usageCost == nil {
		return usagecost.SessionDetailResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (usagecost.SessionDetailResponse, error) {
		response, err := service.readSessionDetail(ctx, request)
		if err == nil {
			response.Trend = usagecost.WithModelBreakdowns(response.Trend, response.Models)
		}
		return response, err
	})
}

func (service *Service) readSessionDetail(ctx context.Context, request usagecost.SessionDetailRequest) (usagecost.SessionDetailResponse, error) {
	response, err := service.usageCost.SessionDetail(ctx, request)
	provider, providerErr := agentprovider.Normalize(request.Provider.Provider)
	if err != nil || providerErr != nil || provider != agentprovider.Codex || len(response.Turns) != 0 {
		return response, err
	}
	service.deepMu.RLock()
	command := service.sessionDeepIndex
	service.deepMu.RUnlock()
	if command == nil {
		return response, nil
	}
	if _, deepErr := command.DeepIndexSession(ctx, request.SessionID); deepErr != nil {
		if errors.Is(deepErr, context.Canceled) || errors.Is(deepErr, context.DeadlineExceeded) {
			return usagecost.SessionDetailResponse{}, deepErr
		}
		return response, nil
	}
	return service.usageCost.SessionDetail(ctx, request)
}

func (service *Service) ListProjects(
	ctx context.Context,
	request basequery.Request,
) (usagecost.ProjectListResponse, error) {
	if service == nil || service.usageCost == nil {
		return usagecost.ProjectListResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (usagecost.ProjectListResponse, error) {
		return service.usageCost.ListProjects(ctx, request)
	})
}

func (service *Service) ProjectDetail(
	ctx context.Context,
	request usagecost.ProjectDetailRequest,
) (usagecost.ProjectDetailResponse, error) {
	if service == nil || service.usageCost == nil {
		return usagecost.ProjectDetailResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (usagecost.ProjectDetailResponse, error) {
		return service.usageCost.ProjectDetail(ctx, request)
	})
}

func (service *Service) QuotaCurrent(
	ctx context.Context,
	scope agentprovider.Scope,
	evaluatedAtMS int64,
) (runtimeinfo.QuotaCurrentResponse, error) {
	if service == nil || service.runtimeInfo == nil {
		return runtimeinfo.QuotaCurrentResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (runtimeinfo.QuotaCurrentResponse, error) {
		decorate := func(response runtimeinfo.QuotaCurrentResponse, err error) (runtimeinfo.QuotaCurrentResponse, error) {
			if err == nil {
				if response.ProviderContext.EffectiveProvider == agentprovider.Codex {
					service.quotaMu.RLock()
					reader, _ := service.quotaRefresh.(quotaRefreshStatusReader)
					service.quotaMu.RUnlock()
					if reader != nil {
						response.Current.Refresh.Runtime = new(reader.QuotaRefreshStatus())
					}
				}
				runtimeinfo.NormalizeQuotaCurrentResponse(&response)
			}
			return response, err
		}
		if service.quotaInfo != nil {
			return decorate(service.quotaInfo.QuotaCurrent(ctx, scope, evaluatedAtMS))
		}
		provider, err := agentprovider.Normalize(scope.Provider)
		if err != nil || provider != agentprovider.Codex {
			return runtimeinfo.QuotaCurrentResponse{}, basequery.NewValidationFailure("provider", err)
		}
		response, err := service.runtimeInfo.QuotaCurrent(ctx, evaluatedAtMS)
		response.ProviderContext = agentprovider.CodexContext()
		return decorate(response, err)
	})
}

func (service *Service) QuotaPace(
	ctx context.Context,
	scope agentprovider.Scope,
	evaluatedAtMS int64,
) (runtimeinfo.QuotaPaceResponse, error) {
	if service == nil || service.runtimeInfo == nil {
		return runtimeinfo.QuotaPaceResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (runtimeinfo.QuotaPaceResponse, error) {
		if service.quotaInfo != nil {
			return service.quotaInfo.QuotaPace(ctx, scope, evaluatedAtMS)
		}
		provider, err := agentprovider.Normalize(scope.Provider)
		if err != nil || provider != agentprovider.Codex {
			return runtimeinfo.QuotaPaceResponse{}, basequery.NewValidationFailure("provider", err)
		}
		response, err := service.runtimeInfo.QuotaPace(ctx, evaluatedAtMS)
		response.ProviderContext = agentprovider.CodexContext()
		return response, err
	})
}

func (service *Service) ListSources(
	ctx context.Context,
	request basequery.Request,
) (runtimeinfo.SourceListResponse, error) {
	if service == nil || service.runtimeInfo == nil {
		return runtimeinfo.SourceListResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (runtimeinfo.SourceListResponse, error) {
		return service.runtimeInfo.ListSources(ctx, request)
	})
}

func (service *Service) Source(
	ctx context.Context,
	request runtimeinfo.SourceDetailRequest,
) (runtimeinfo.SourceDetailResponse, error) {
	if service == nil || service.runtimeInfo == nil {
		return runtimeinfo.SourceDetailResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (runtimeinfo.SourceDetailResponse, error) {
		return service.runtimeInfo.Source(ctx, request)
	})
}

func (service *Service) ListJobs(
	ctx context.Context,
	request basequery.Request,
) (runtimeinfo.JobListResponse, error) {
	if service == nil || service.runtimeInfo == nil {
		return runtimeinfo.JobListResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (runtimeinfo.JobListResponse, error) {
		return service.runtimeInfo.ListJobs(ctx, request)
	})
}

func (service *Service) Job(
	ctx context.Context,
	request runtimeinfo.JobDetailRequest,
) (runtimeinfo.JobDetailResponse, error) {
	if service == nil || service.runtimeInfo == nil {
		return runtimeinfo.JobDetailResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (runtimeinfo.JobDetailResponse, error) {
		return service.runtimeInfo.Job(ctx, request)
	})
}

func (service *Service) ListHealth(
	ctx context.Context,
	request basequery.Request,
) (runtimeinfo.HealthListResponse, error) {
	if service == nil || service.runtimeInfo == nil {
		return runtimeinfo.HealthListResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (runtimeinfo.HealthListResponse, error) {
		return service.runtimeInfo.ListHealth(ctx, request)
	})
}

func (service *Service) Health(
	ctx context.Context,
	request runtimeinfo.HealthDetailRequest,
) (runtimeinfo.HealthDetailResponse, error) {
	if service == nil || service.runtimeInfo == nil {
		return runtimeinfo.HealthDetailResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (runtimeinfo.HealthDetailResponse, error) {
		return service.runtimeInfo.Health(ctx, request)
	})
}

func (service *Service) HealthProjection(ctx context.Context) (HealthProjectionResponse, error) {
	if service == nil {
		return HealthProjectionResponse{}, newServiceFailure(ErrService)
	}
	service.healthMu.RLock()
	query := service.healthProjection
	service.healthMu.RUnlock()
	if query == nil {
		return HealthProjectionResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (HealthProjectionResponse, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		if err := ctx.Err(); err != nil {
			return HealthProjectionResponse{}, err
		}
		projection := query.Projection()
		service.quotaMu.RLock()
		reader, _ := service.quotaRefresh.(quotaRefreshStatusReader)
		service.quotaMu.RUnlock()
		if reader != nil {
			projection = healthWithQuotaRuntime(projection, reader.QuotaRefreshStatus())
		}
		return mapHealthProjection(projection)
	})
}

func (service *Service) DataHealth(ctx context.Context, evaluatedAtMS int64) (runtimeinfo.DataHealthResponse, error) {
	if service == nil || service.runtimeInfo == nil {
		return runtimeinfo.DataHealthResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (runtimeinfo.DataHealthResponse, error) {
		return service.runtimeInfo.DataHealth(ctx, evaluatedAtMS)
	})
}

func (service *Service) Settings(ctx context.Context) (runtimeinfo.SettingsResponse, error) {
	if service == nil || service.runtimeInfo == nil {
		return runtimeinfo.SettingsResponse{}, newServiceFailure(ErrService)
	}
	return serviceQueryCall(service, func() (runtimeinfo.SettingsResponse, error) {
		return service.runtimeInfo.Settings(ctx)
	})
}

func serviceCall[T any](call func() (T, error)) (value T, returnErr error) {
	defer func() {
		if recover() != nil {
			var zero T
			value = zero
			returnErr = newServiceFailure(ErrService)
		}
	}()
	value, returnErr = call()
	if returnErr != nil {
		returnErr = newServiceFailure(returnErr)
	}
	return value, returnErr
}

func serviceQueryCall[T any](service *Service, call func() (T, error)) (T, error) {
	startedAt := time.Now()
	value, err := serviceCall(call)
	observeServiceQuery(service, time.Since(startedAt))
	return value, err
}

func serviceQueryValue[T any](service *Service, call func() T) T {
	startedAt := time.Now()
	value := call()
	observeServiceQuery(service, time.Since(startedAt))
	return value
}

func observeServiceQuery(service *Service, duration time.Duration) {
	if service == nil || service.queryObserver == nil {
		return
	}
	defer func() { _ = recover() }()
	service.queryObserver.Observe(duration)
}

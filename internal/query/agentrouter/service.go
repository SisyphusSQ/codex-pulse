package agentrouter

import (
	"context"
	"errors"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/invocationusage"
	"github.com/SisyphusSQ/codex-pulse/internal/query/runtimeinfo"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
)

var ErrInvalidService = errors.New("agent provider query router is invalid")

type UsageService interface {
	UsageCost(context.Context, usagecost.UsageCostRequest) (usagecost.UsageCostResponse, error)
	ListSessions(context.Context, basequery.Request) (usagecost.SessionListResponse, error)
	SessionDetail(context.Context, usagecost.SessionDetailRequest) (usagecost.SessionDetailResponse, error)
	ListProjects(context.Context, basequery.Request) (usagecost.ProjectListResponse, error)
	ProjectDetail(context.Context, usagecost.ProjectDetailRequest) (usagecost.ProjectDetailResponse, error)
}

type InvocationService interface {
	InvocationUsage(context.Context, invocationusage.InvocationUsageRequest) (invocationusage.InvocationUsageResponse, error)
}

type QuotaService interface {
	QuotaCurrent(context.Context, int64) (runtimeinfo.QuotaCurrentResponse, error)
	QuotaPace(context.Context, int64) (runtimeinfo.QuotaPaceResponse, error)
}

type ProviderQuotaService interface {
	QuotaService
	RefreshQuota(context.Context) error
}

var defaultQuotaContexts = map[string]func() agentprovider.Context{
	agentprovider.Grok: agentprovider.GrokContext,
	agentprovider.AGY:  agentprovider.AGYContext,
}

type QuotaRouter struct {
	quotas      map[string]QuotaService
	refreshable map[string]ProviderQuotaService
	states      providercontrol.StateReader
}

func NewQuota(codex QuotaService, cursor ProviderQuotaService, grok ProviderQuotaService) (*QuotaRouter, error) {
	if codex == nil || cursor == nil || grok == nil {
		return nil, ErrInvalidService
	}
	return &QuotaRouter{
		quotas: map[string]QuotaService{
			agentprovider.Codex:  codex,
			agentprovider.Cursor: cursor,
			agentprovider.Grok:   grok,
		},
		refreshable: map[string]ProviderQuotaService{
			agentprovider.Cursor: cursor,
			agentprovider.Grok:   grok,
		},
	}, nil
}

func (router *QuotaRouter) BindDSH(quota QuotaService) {
	if router == nil {
		return
	}
	if quota == nil {
		delete(router.quotas, agentprovider.DSH)
		return
	}
	router.quotas[agentprovider.DSH] = quota
}

func (router *QuotaRouter) BindAGY(quota ProviderQuotaService) {
	if router == nil {
		return
	}
	if quota == nil {
		delete(router.quotas, agentprovider.AGY)
		delete(router.refreshable, agentprovider.AGY)
		return
	}
	router.quotas[agentprovider.AGY] = quota
	router.refreshable[agentprovider.AGY] = quota
}

func (router *QuotaRouter) BindStates(reader providercontrol.StateReader) {
	if router == nil {
		return
	}
	router.states = reader
}

func (router *QuotaRouter) RefreshQuota(
	ctx context.Context,
	scope agentprovider.Scope,
) (agentprovider.Context, error) {
	provider, opCtx, finish, err := prepareProvider(ctx, router.states, scope)
	if err != nil {
		return agentprovider.Context{}, err
	}
	defer finish()
	if spec, _ := agentprovider.Lookup(provider); !spec.CanRefreshQuota {
		return agentprovider.Context{}, basequery.NewValidationFailure("provider", agentprovider.ErrInvalidProvider)
	}
	backend := router.refreshable[provider]
	if backend == nil {
		return agentprovider.Context{}, basequery.NewUnavailableFailure(nil)
	}
	if err := backend.RefreshQuota(opCtx); err != nil {
		return agentprovider.Context{}, err
	}
	return quotaProviderContext(provider, agentprovider.Context{}), nil
}

func (router *QuotaRouter) QuotaCurrent(
	ctx context.Context,
	scope agentprovider.Scope,
	evaluatedAtMS int64,
) (runtimeinfo.QuotaCurrentResponse, error) {
	provider, opCtx, finish, err := prepareProvider(ctx, router.states, scope)
	if err != nil {
		return runtimeinfo.QuotaCurrentResponse{}, err
	}
	defer finish()
	backend, err := router.quotaBackend(provider)
	if err != nil {
		return runtimeinfo.QuotaCurrentResponse{}, err
	}
	response, err := backend.QuotaCurrent(opCtx, evaluatedAtMS)
	response.ProviderContext = quotaProviderContext(provider, response.ProviderContext)
	return response, err
}

func (router *QuotaRouter) QuotaPace(
	ctx context.Context,
	scope agentprovider.Scope,
	evaluatedAtMS int64,
) (runtimeinfo.QuotaPaceResponse, error) {
	provider, opCtx, finish, err := prepareProvider(ctx, router.states, scope)
	if err != nil {
		return runtimeinfo.QuotaPaceResponse{}, err
	}
	defer finish()
	backend, err := router.quotaBackend(provider)
	if err != nil {
		return runtimeinfo.QuotaPaceResponse{}, err
	}
	response, err := backend.QuotaPace(opCtx, evaluatedAtMS)
	response.ProviderContext = quotaProviderContext(provider, response.ProviderContext)
	return response, err
}

func (router *QuotaRouter) quotaBackend(provider string) (QuotaService, error) {
	if router == nil {
		return nil, basequery.NewUnavailableFailure(nil)
	}
	if backend := router.quotas[provider]; backend != nil {
		return backend, nil
	}
	return nil, basequery.NewUnavailableFailure(nil)
}

func quotaProviderContext(provider string, responseContext agentprovider.Context) agentprovider.Context {
	if provider == agentprovider.Codex {
		return agentprovider.CodexContext()
	}
	if responseContext.EffectiveProvider == "" {
		if fallback, ok := defaultQuotaContexts[provider]; ok {
			return fallback()
		}
	}
	responseContext.EffectiveProvider = provider
	return responseContext
}

type Service struct {
	usage       map[string]UsageService
	invocations map[string]InvocationService
	states      providercontrol.StateReader
}

func New(
	codexUsage UsageService,
	codexInvocation InvocationService,
	cursorUsage UsageService,
	cursorInvocation InvocationService,
	grokUsage UsageService,
	grokInvocation InvocationService,
) (*Service, error) {
	if codexUsage == nil || codexInvocation == nil || cursorUsage == nil || cursorInvocation == nil ||
		grokUsage == nil || grokInvocation == nil {
		return nil, ErrInvalidService
	}
	return &Service{
		usage: map[string]UsageService{
			agentprovider.Codex:  codexUsage,
			agentprovider.Cursor: cursorUsage,
			agentprovider.Grok:   grokUsage,
		},
		invocations: map[string]InvocationService{
			agentprovider.Codex:  codexInvocation,
			agentprovider.Cursor: cursorInvocation,
			agentprovider.Grok:   grokInvocation,
		},
	}, nil
}

func (service *Service) BindDSH(usage UsageService, invocation InvocationService) {
	if service == nil {
		return
	}
	if usage == nil {
		delete(service.usage, agentprovider.DSH)
	} else {
		service.usage[agentprovider.DSH] = usage
	}
	if invocation == nil {
		delete(service.invocations, agentprovider.DSH)
	} else {
		service.invocations[agentprovider.DSH] = invocation
	}
}

func (service *Service) BindAGY(usage UsageService) {
	if service == nil {
		return
	}
	if usage == nil {
		delete(service.usage, agentprovider.AGY)
		return
	}
	service.usage[agentprovider.AGY] = usage
}

func (service *Service) BindStates(reader providercontrol.StateReader) {
	if service == nil {
		return
	}
	service.states = reader
}

func (service *Service) UsageCost(ctx context.Context, request usagecost.UsageCostRequest) (usagecost.UsageCostResponse, error) {
	provider, opCtx, finish, err := prepareProvider(ctx, service.states, request.Provider)
	if err != nil {
		return usagecost.UsageCostResponse{}, err
	}
	defer finish()
	request.Provider.Provider = provider
	backend, err := service.usageBackend(provider)
	if err != nil {
		return usagecost.UsageCostResponse{}, err
	}
	response, err := backend.UsageCost(opCtx, request)
	if provider == agentprovider.Codex {
		response.ProviderContext = agentprovider.CodexContext()
	}
	return response, err
}

func (service *Service) ListSessions(ctx context.Context, request basequery.Request) (usagecost.SessionListResponse, error) {
	provider, opCtx, finish, err := prepareProvider(ctx, service.states, request.Provider)
	if err != nil {
		return usagecost.SessionListResponse{}, err
	}
	defer finish()
	request.Provider.Provider = provider
	backend, err := service.usageBackend(provider)
	if err != nil {
		return usagecost.SessionListResponse{}, err
	}
	response, err := backend.ListSessions(opCtx, request)
	if provider == agentprovider.Codex {
		response.ProviderContext = agentprovider.CodexContext()
	}
	return response, err
}

func (service *Service) SessionDetail(ctx context.Context, request usagecost.SessionDetailRequest) (usagecost.SessionDetailResponse, error) {
	provider, opCtx, finish, err := prepareProvider(ctx, service.states, request.Provider)
	if err != nil {
		return usagecost.SessionDetailResponse{}, err
	}
	defer finish()
	request.Provider.Provider = provider
	backend, err := service.usageBackend(provider)
	if err != nil {
		return usagecost.SessionDetailResponse{}, err
	}
	response, err := backend.SessionDetail(opCtx, request)
	if provider == agentprovider.Codex {
		response.ProviderContext = agentprovider.CodexContext()
	}
	return response, err
}

func (service *Service) ListProjects(ctx context.Context, request basequery.Request) (usagecost.ProjectListResponse, error) {
	provider, opCtx, finish, err := prepareProvider(ctx, service.states, request.Provider)
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	defer finish()
	request.Provider.Provider = provider
	backend, err := service.usageBackend(provider)
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	response, err := backend.ListProjects(opCtx, request)
	if provider == agentprovider.Codex {
		response.ProviderContext = agentprovider.CodexContext()
	}
	return response, err
}

func (service *Service) ProjectDetail(ctx context.Context, request usagecost.ProjectDetailRequest) (usagecost.ProjectDetailResponse, error) {
	provider, opCtx, finish, err := prepareProvider(ctx, service.states, request.Provider)
	if err != nil {
		return usagecost.ProjectDetailResponse{}, err
	}
	defer finish()
	request.Provider.Provider = provider
	backend, err := service.usageBackend(provider)
	if err != nil {
		return usagecost.ProjectDetailResponse{}, err
	}
	response, err := backend.ProjectDetail(opCtx, request)
	if provider == agentprovider.Codex {
		response.ProviderContext = agentprovider.CodexContext()
	}
	return response, err
}

func (service *Service) InvocationUsage(ctx context.Context, request invocationusage.InvocationUsageRequest) (invocationusage.InvocationUsageResponse, error) {
	provider, opCtx, finish, err := prepareProvider(ctx, service.states, request.Provider)
	if err != nil {
		return invocationusage.InvocationUsageResponse{}, err
	}
	defer finish()
	request.Provider.Provider = provider
	backend, err := service.invocationBackend(provider)
	if err != nil {
		return invocationusage.InvocationUsageResponse{}, err
	}
	response, err := backend.InvocationUsage(opCtx, request)
	if provider == agentprovider.Codex {
		response.ProviderContext = agentprovider.CodexContext()
	}
	return response, err
}

func (service *Service) usageBackend(provider string) (UsageService, error) {
	if service == nil {
		return nil, basequery.NewUnavailableFailure(nil)
	}
	if backend := service.usage[provider]; backend != nil {
		return backend, nil
	}
	return nil, basequery.NewUnavailableFailure(nil)
}

func (service *Service) invocationBackend(provider string) (InvocationService, error) {
	if service == nil {
		return nil, basequery.NewUnavailableFailure(nil)
	}
	if backend := service.invocations[provider]; backend != nil {
		return backend, nil
	}
	return nil, basequery.NewUnavailableFailure(nil)
}

func prepareProvider(
	ctx context.Context,
	states providercontrol.StateReader,
	scope agentprovider.Scope,
) (string, context.Context, func(), error) {
	provider, err := normalized(scope)
	if err != nil {
		return "", nil, nil, err
	}
	opCtx, finish, err := beginProviderOperation(ctx, states, provider)
	if err != nil {
		return "", nil, nil, err
	}
	return provider, opCtx, finish, nil
}

func admitProvider(reader providercontrol.StateReader, provider string) error {
	if reader == nil {
		return nil
	}
	snapshot, err := reader.ProviderState(provider)
	if err != nil {
		if errors.Is(err, providercontrol.ErrInvalidProvider) {
			return basequery.NewValidationFailure("provider", err)
		}
		return basequery.NewUnavailableFailure(err)
	}
	switch {
	case errors.Is(providercontrol.QueryFailure(snapshot), providercontrol.ErrDisabled):
		return basequery.NewProviderDisabledFailure(nil)
	case errors.Is(providercontrol.QueryFailure(snapshot), providercontrol.ErrUnavailable):
		return basequery.NewUnavailableFailure(nil)
	default:
		return nil
	}
}

func beginProviderOperation(
	ctx context.Context,
	reader providercontrol.StateReader,
	provider string,
) (context.Context, func(), error) {
	if beginner, ok := reader.(providercontrol.Beginner); ok {
		operation, err := beginner.Begin(ctx, provider)
		if err != nil {
			return nil, nil, providerOperationFailure(err)
		}
		return operation.Context(), operation.Finish, nil
	}
	if err := admitProvider(reader, provider); err != nil {
		return nil, nil, err
	}
	return ctx, func() {}, nil
}

func providerOperationFailure(err error) error {
	switch {
	case errors.Is(err, providercontrol.ErrInvalidProvider):
		return basequery.NewValidationFailure("provider", err)
	case errors.Is(err, providercontrol.ErrDisabled):
		return basequery.NewProviderDisabledFailure(nil)
	case errors.Is(err, providercontrol.ErrUnavailable), errors.Is(err, providercontrol.ErrSealed):
		return basequery.NewUnavailableFailure(err)
	default:
		return err
	}
}

func normalized(scope agentprovider.Scope) (string, error) {
	provider, err := agentprovider.Normalize(scope.Provider)
	if err != nil {
		return "", basequery.NewValidationFailure("provider", err)
	}
	return provider, nil
}

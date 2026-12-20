package app

import (
	"context"

	quotaonline "github.com/SisyphusSQ/codex-pulse/internal/codex/quota"
	"github.com/SisyphusSQ/codex-pulse/internal/providerrefresh"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

type globalRefreshOwner struct {
	runtime *applicationLifecycleRuntime
}

func (owner *globalRefreshOwner) Refresh(ctx context.Context, trigger string) {
	if owner == nil || owner.runtime == nil {
		return
	}
	owner.runtime.refreshGlobal(ctx, trigger)
}

func (runtime *applicationLifecycleRuntime) refreshGlobal(ctx context.Context, trigger string) {
	if runtime == nil || runtime.quota == nil {
		return
	}
	_ = runtime.quota.requestLifecycleRefresh(ctx, providerrefresh.StoreTrigger(trigger))
}

func (runtime *applicationLifecycleRuntime) RefreshLocal(ctx context.Context, interactive bool) providerrefresh.ComponentResult {
	if runtime == nil {
		return providerrefresh.ComponentResult{
			Status: providerrefresh.StatusSkippedUnavailable, ReasonCode: providerrefresh.ReasonUnavailable,
		}
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return providerrefresh.ComponentResult{
				Status: providerrefresh.StatusFailed, ReasonCode: providerrefresh.ReasonCancelled,
			}
		}
	}
	if runtime.triggerLightIndex(interactive) {
		return providerrefresh.ComponentResult{
			Status: providerrefresh.StatusRefreshed, ReasonCode: providerrefresh.StatusRefreshed, Attempted: true,
		}
	}
	return providerrefresh.ComponentResult{
		Status: providerrefresh.StatusSkippedUnavailable, ReasonCode: providerrefresh.ReasonUnavailable,
	}
}

func (runtime *applicationLifecycleRuntime) RequestRefreshResult(
	ctx context.Context,
	source quotaonline.RefreshSource,
	trigger store.SourceRefreshTrigger,
) (store.SourceRefreshSchedule, bool, error) {
	if runtime == nil || runtime.quota == nil {
		return store.SourceRefreshSchedule{}, false, ErrApplicationLifecycleRuntime
	}
	return runtime.quota.RequestRefreshResult(ctx, source, trigger)
}

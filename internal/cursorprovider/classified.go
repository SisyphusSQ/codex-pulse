package cursorprovider

import (
	"context"
	"errors"
)

// OnlineRefreshClass is the settled outcome of one Cursor online collector
// call. Remote is true only when the HTTP client was invoked.
type OnlineRefreshClass struct {
	Attempted bool
	Remote    bool
	Disabled  bool
	Err       error
}

func (collector *DashboardCollector) RefreshClassified(ctx context.Context, interactive bool) OnlineRefreshClass {
	if collector == nil {
		return OnlineRefreshClass{Err: ErrDashboardProtocol}
	}
	minimum := collector.config.MinimumRefresh
	if interactive {
		minimum = min(minimum, dashboardInteractiveRefreshInterval)
	}
	return collector.refreshCore(ctx, minimum, false)
}

func (collector *GrokBotCollector) RefreshClassified(ctx context.Context, interactive bool) OnlineRefreshClass {
	if collector == nil {
		return OnlineRefreshClass{Err: ErrDashboardProtocol}
	}
	minimum := collector.config.MinimumRefresh
	if interactive {
		minimum = min(minimum, dashboardInteractiveRefreshInterval)
	}
	return collector.refreshCore(ctx, minimum, false)
}

func classifyCursorOnlineError(err error) OnlineRefreshClass {
	if err == nil {
		return OnlineRefreshClass{Attempted: true, Remote: true}
	}
	if errors.Is(err, ErrDesktopAuthUnavailable) || errors.Is(err, ErrDesktopAuthExpired) {
		return OnlineRefreshClass{Err: err}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return OnlineRefreshClass{Attempted: false, Err: err}
	}
	return OnlineRefreshClass{Attempted: true, Remote: true, Err: err}
}

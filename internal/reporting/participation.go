package reporting

import (
	"context"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
)

// 未发现且从无事实的自动来源无需等待。暂时不可访问或曾有数据的来源
// 仍然阻塞全量完成，不能凭一次探测失败把历史解释为权威空集。
type participation uint8

const (
	participating participation = iota
	absent
	unavailable
)

func (e *Exporter) WithProviderStates(reader providercontrol.StateReader) *Exporter {
	e.providers = reader
	return e
}

func (e *Exporter) participation(ctx context.Context) (map[string]participation, error) {
	if e.providers == nil {
		return nil, nil
	}
	states := map[string]participation{}
	for _, name := range reportingv1.ProviderIDs() {
		state, err := e.providers.ProviderState(name)
		if err != nil {
			return nil, err
		}
		if state.Intent == preferences.ProviderIntentDisabled || state.Effective == providercontrol.EffectiveEnabled {
			continue
		}
		states[name] = unavailable
		if state.Intent != preferences.ProviderIntentAuto || state.Discovery != providercontrol.DiscoveryMissing || state.Effective != providercontrol.EffectiveUnavailable {
			continue
		}
		if name == "codex" || name == reportingv1.OpenCodeProvider {
			prefs, err := e.preferences.LoadPreferences(ctx)
			if err != nil {
				return nil, err
			}
			configured := name == "codex" && prefs.CodexHome != nil ||
				name == reportingv1.OpenCodeProvider && providercontrol.OpenCodeConfigured(prefs.OpenCodeDatabasePaths)
			if configured || prefs.PendingSwitch != nil || prefs.PendingResume != nil {
				continue
			}
		}
		present, err := e.repository.ReportingHasHistory(ctx, name)
		if err != nil {
			return nil, err
		}
		if present {
			continue
		}
		err = e.state.db.View(ctx, func(_ context.Context, db *gorm.DB) error {
			return db.Raw("SELECT EXISTS(SELECT 1 FROM reporting_checkpoints WHERE provider=?) OR EXISTS(SELECT 1 FROM reporting_account_identities WHERE provider=?)", name, name).Row().Scan(&present)
		})
		if err != nil {
			return nil, err
		}
		if !present {
			states[name] = absent
		}
	}
	return states, nil
}

package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/SisyphusSQ/codex-pulse/internal/apisubscriptions"
	"github.com/SisyphusSQ/codex-pulse/internal/core"
	"github.com/SisyphusSQ/codex-pulse/internal/lightindex"
	"github.com/SisyphusSQ/codex-pulse/internal/metrics"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	"github.com/SisyphusSQ/codex-pulse/internal/reporting"
	factstore "github.com/SisyphusSQ/codex-pulse/internal/store"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

var (
	ErrRuntime = errors.New("application runtime is unavailable")
)

type Config struct {
	Broker           *core.InvalidationBroker
	Store            storesqlite.Config
	PreferencesPath  string
	DefaultCodexHome string
	HelperVersion    string
}

// Runtime owns the business graph behind the RPC transport. It contains no
// window, tray, updater, network listener, or platform UI dependency.
type Runtime struct {
	service   *core.Service
	broker    *core.InvalidationBroker
	recovery  core.MigrationRecoveryService
	lifecycle *LifecycleEventAdapter
	shutdown  *applicationShutdownCoordinator

	stopOnce sync.Once
	stop     chan string
}

func Open(ctx context.Context, config Config) (*Runtime, error) {
	if ctx == nil || config.Broker == nil {
		return nil, ErrRuntime
	}
	database, recoveryController, err := openApplicationStartup(ctx, config.Store)
	if err != nil {
		return nil, fmt.Errorf("%w: open SQLite store", ErrRuntime)
	}
	if recoveryController != nil {
		return openRecoveryRuntime(config.Broker, recoveryController)
	}
	return openNormalRuntime(ctx, config, database)
}

func openRecoveryRuntime(
	broker *core.InvalidationBroker,
	controller *migrationRecoveryController,
) (*Runtime, error) {
	recovery, err := newMigrationRecoveryService(controller)
	if err != nil {
		return nil, errors.Join(ErrRuntime, err)
	}
	runtime := &Runtime{broker: broker, recovery: recovery, stop: make(chan string, 1)}
	if err := controller.bindExit(func() { runtime.RequestStop("migration_exit") }); err != nil {
		return nil, errors.Join(ErrRuntime, err)
	}
	runtime.shutdown, err = newApplicationShutdownCoordinator(
		shutdownComponent{Name: "invalidation", Close: func(context.Context) error { broker.Close(); return nil }},
	)
	if err != nil {
		return nil, errors.Join(ErrRuntime, err)
	}
	return runtime, nil
}

func openNormalRuntime(
	ctx context.Context,
	config Config,
	database *storesqlite.Store,
) (*Runtime, error) {
	metricsRuntime, err := startApplicationMetricsRuntime(ctx, database, metrics.SamplingModeNormal)
	if err != nil {
		_ = database.Close(context.Background())
		return nil, err
	}
	preferenceStore, err := openRuntimePreferences(config.PreferencesPath)
	if err != nil {
		_ = metricsRuntime.Close(context.Background())
		_ = database.Close(context.Background())
		return nil, err
	}
	if _, err := ensureDefaultCodexHomeConfigured(ctx, defaultCodexHomeConfiguration{
		HomePath:            config.DefaultCodexHome,
		TrackerDatabasePath: database.Config().Path,
		Store:               preferenceStore,
	}); err != nil {
		_ = metricsRuntime.Close(context.Background())
		_ = database.Close(context.Background())
		return nil, fmt.Errorf("configure default Codex Home: %w", err)
	}
	controller, err := providercontrol.NewController(
		preferenceStore,
		providercontrol.DefaultProbes(preferenceStore, func() string { return config.DefaultCodexHome }),
	)
	if err != nil {
		_ = metricsRuntime.Close(context.Background())
		_ = database.Close(context.Background())
		return nil, err
	}
	credentialStore, err := apisubscriptions.OpenSQLiteCredentialStore(
		ctx,
		apisubscriptions.SQLiteCredentialStoreConfig{Store: storesqlite.Config{
			Path:               filepath.Join(filepath.Dir(database.Config().Path), "credentials.db"),
			WriteQueueCapacity: 8,
			MaxReadConnections: 1,
		}},
	)
	if err != nil {
		_ = metricsRuntime.Close(context.Background())
		_ = database.Close(context.Background())
		return nil, err
	}
	composition, err := composeCoreGraph(
		database, preferenceStore, metricsRuntime.Observer(), config.Broker, credentialStore, credentialStore,
		controller,
	)
	if err != nil {
		_ = credentialStore.Close(context.Background())
		_ = metricsRuntime.Close(context.Background())
		_ = database.Close(context.Background())
		return nil, err
	}
	service := composition.service
	apiSamplingRuntime, err := startAPISubscriptionSamplingRuntime(ctx, apiSubscriptionSamplingRuntimeConfig{
		Source: composition.apiSubscriptions,
	})
	if err != nil {
		_ = credentialStore.Close(context.Background())
		_ = metricsRuntime.Close(context.Background())
		_ = database.Close(context.Background())
		return nil, err
	}
	credentialStore.SetOnChange(func(changedService string) {
		composition.apiSubscriptions.InvalidateService(changedService)
		apiSamplingRuntime.Trigger()
		notifyQueryInvalidation(composition.invalidation, context.Background(), core.InvalidationSettings)
		notifyQueryInvalidation(composition.invalidation, context.Background(), core.InvalidationQuota)
	})
	controlRuntime, err := startApplicationControlRuntime(ctx, ApplicationControlRuntimeConfig{
		Database: database, repository: composition.repository, Preferences: preferenceStore, Controller: controller,
		Invalidation: config.Broker, LightMetadata: lightindex.LocalMetadataProvider{},
		DefaultCodexHome: config.DefaultCodexHome,
		AGYAccountReader: composition.agyAccountReader,
	})
	if err != nil {
		_ = apiSamplingRuntime.Close(context.Background())
		_ = credentialStore.Close(context.Background())
		_ = metricsRuntime.Close(context.Background())
		_ = database.Close(context.Background())
		return nil, err
	}
	if err := controlRuntime.syncCodexWorker(ctx); err != nil {
		_ = controlRuntime.Close(context.Background())
		_ = apiSamplingRuntime.Close(context.Background())
		_ = credentialStore.Close(context.Background())
		_ = metricsRuntime.Close(context.Background())
		_ = database.Close(context.Background())
		return nil, err
	}
	if composition.runtimeInfo != nil {
		composition.runtimeInfo.BindProviderSources(controlRuntime)
	}
	if composition.providerRefresh != nil {
		controlRuntime.SetGlobalRefresh(composition.providerRefresh)
	}
	err = core.BindDependencies(service, core.ServiceConfig{
		QuotaRefresh: controlRuntime, RuntimeControls: controlRuntime, SessionDeepIndex: controlRuntime,
		AccountSnapshot: controlRuntime,
	})
	if err != nil {
		_ = controlRuntime.Close(context.Background())
		_ = apiSamplingRuntime.Close(context.Background())
		_ = credentialStore.Close(context.Background())
		_ = metricsRuntime.Close(context.Background())
		_ = database.Close(context.Background())
		return nil, err
	}
	healthRuntime, err := startApplicationHealthRuntime(ctx, database)
	if err != nil {
		closeNormalPartial(controlRuntime, apiSamplingRuntime, credentialStore, metricsRuntime, database)
		return nil, err
	}
	if err := core.BindDependencies(service, core.ServiceConfig{HealthProjection: healthRuntime}); err != nil {
		_ = healthRuntime.Close(context.Background())
		closeNormalPartial(controlRuntime, apiSamplingRuntime, credentialStore, metricsRuntime, database)
		return nil, err
	}
	retentionRuntime, err := startApplicationRetentionRuntime(ctx, database)
	if err != nil {
		_ = healthRuntime.Close(context.Background())
		closeNormalPartial(controlRuntime, apiSamplingRuntime, credentialStore, metricsRuntime, database)
		return nil, err
	}

	// Reporting failure is visible through its status but never blocks local statistics.
	reportingRuntime := &reporting.Runtime{}
	reportingState, reportingErr := reporting.OpenState(ctx, filepath.Join(filepath.Dir(database.Config().Path), "reporting.db"))
	if reportingErr == nil {
		reportingRuntime = reporting.StartWithVersion(reportingState, reporting.NewExporter(composition.repository, preferenceStore, reportingState, controlRuntime).WithProviderStates(controller), config.HelperVersion)
		if composition.agyQuota != nil {
			composition.agyQuota.SetObservationNotifier(reportingRuntime.AGYQuotaUpdated)
		}
	}
	if err := core.BindDependencies(service, core.ServiceConfig{Reporting: reportingRuntime}); err != nil {
		_ = reportingRuntime.Close(context.Background())
		_ = retentionRuntime.Close(context.Background())
		_ = healthRuntime.Close(context.Background())
		closeNormalPartial(controlRuntime, apiSamplingRuntime, credentialStore, metricsRuntime, database)
		return nil, err
	}

	components := []shutdownComponent{
		{Name: "center-reporting", Close: reportingRuntime.Close},
		{Name: "scheduler-admission", Close: controlRuntime.BeginDrain},
		{Name: "api-subscription-sampling", Close: apiSamplingRuntime.Close},
		{Name: "invalidation", Close: func(context.Context) error { config.Broker.Close(); return nil }},
		{Name: "retention", Close: retentionRuntime.Close},
		{Name: "health", Close: healthRuntime.Close},
		{Name: "provider-control", Close: controlRuntime.Close},
		{Name: "metrics", Close: metricsRuntime.Close},
		{Name: "api-subscription-credentials", Close: credentialStore.Close},
		{Name: "sqlite", Close: database.Close},
	}
	shutdown, err := newApplicationShutdownCoordinator(components...)
	if err != nil {
		_ = reportingRuntime.Close(context.Background())
		_ = retentionRuntime.Close(context.Background())
		_ = healthRuntime.Close(context.Background())
		closeNormalPartial(controlRuntime, apiSamplingRuntime, credentialStore, metricsRuntime, database)
		return nil, err
	}
	return &Runtime{
		service: service, broker: config.Broker, shutdown: shutdown, stop: make(chan string, 1),
		lifecycle: controlRuntime.adapter,
	}, nil
}

func closeNormalPartial(
	control *applicationControlRuntime,
	apiSampling *apiSubscriptionSamplingRuntime,
	credentialStore *apisubscriptions.SQLiteCredentialStore,
	metricsRuntime *applicationMetricsRuntime,
	database *storesqlite.Store,
) {
	if control != nil {
		_ = control.Close(context.Background())
	}
	if apiSampling != nil {
		_ = apiSampling.Close(context.Background())
	}
	if credentialStore != nil {
		_ = credentialStore.Close(context.Background())
	}
	_ = metricsRuntime.Close(context.Background())
	_ = database.Close(context.Background())
}

func openRuntimePreferences(path string) (*preferences.FileStore, error) {
	if path == "" {
		return openApplicationPreferences()
	}
	return openApplicationPreferencesAt(path)
}

func (runtime *Runtime) Service() *core.Service {
	if runtime == nil {
		return nil
	}
	return runtime.service
}

func (runtime *Runtime) Broker() *core.InvalidationBroker {
	if runtime == nil {
		return nil
	}
	return runtime.broker
}

func (runtime *Runtime) Recovery() core.MigrationRecoveryService {
	if runtime == nil {
		return nil
	}
	return runtime.recovery
}

func (runtime *Runtime) NotifyLifecycle(ctx context.Context, event string) error {
	if runtime == nil || runtime.lifecycle == nil {
		return ErrRuntime
	}
	return runtime.lifecycle.NotifyLifecycle(ctx, event)
}

func (runtime *Runtime) RequestStop(reason string) bool {
	if runtime == nil || runtime.stop == nil || reason == "" {
		return false
	}
	accepted := false
	runtime.stopOnce.Do(func() {
		runtime.stop <- reason
		accepted = true
	})
	return accepted
}

func (runtime *Runtime) RequestShutdown(reason string) bool {
	return runtime.RequestStop(reason)
}

func (runtime *Runtime) StopRequested() <-chan string {
	if runtime == nil {
		return nil
	}
	return runtime.stop
}

func (runtime *Runtime) Close(ctx context.Context) error {
	if runtime == nil || runtime.shutdown == nil || ctx == nil {
		return ErrRuntime
	}
	return runtime.shutdown.Close(ctx)
}

func openApplicationStartup(
	ctx context.Context,
	config storesqlite.Config,
) (*storesqlite.Store, *migrationRecoveryController, error) {
	database, err := storesqlite.Open(ctx, config)
	if err != nil {
		return nil, nil, err
	}
	repository := factstore.NewRepository(database)
	if _, err := repository.MigrateApplicationSchema(ctx); err != nil {
		normalized := database.Config()
		closeErr := database.Close(context.WithoutCancel(ctx))
		failure := migrationFailureFrom(err)
		if failure == nil {
			return nil, nil, errors.Join(err, closeErr)
		}
		recovery, recoveryErr := newMigrationRecoveryController(normalized, failure)
		if recoveryErr != nil {
			return nil, nil, errors.Join(err, closeErr, recoveryErr)
		}
		return nil, recovery, closeErr
	}
	if err := installBuiltinPricingCatalog(ctx, repository); err != nil {
		closeErr := database.Close(context.WithoutCancel(ctx))
		return nil, nil, errors.Join(err, closeErr)
	}
	return database, nil, nil
}

func installBuiltinPricingCatalog(ctx context.Context, repository *factstore.Repository) error {
	for _, catalog := range pricing.BuiltinOpenAICatalog() {
		if err := repository.AddPricingVersion(ctx, catalog); err != nil {
			return err
		}
	}
	return nil
}

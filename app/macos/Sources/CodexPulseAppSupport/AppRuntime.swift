import CodexPulseCoreClient
import CodexPulseProtocolGenerated
import Foundation
import OSLog

private enum ShutdownRequestResult: Equatable, Sendable {
    case accepted
    case failed
    case timedOut
}

private enum InvalidationStreamStartOutcome: Equatable, Sendable {
    case ready
    case sleeping
}

private enum InitialOverviewRefreshState: Equatable, Sendable {
    case idle
    case pending
    case inFlight
    case completed
}

private struct OverviewCacheKey: Hashable, Sendable {
	let provider: AgentProvider
	let range: DateRangePreset
	let accountContext: CodexAccountContextKey?
}

private struct CachedTokenActivity: Sendable {
    let dayKey: String
    let response: Codexpulse_Core_V1_UsageCostResponse
}

public struct RestartBudget: Sendable, Equatable {
    public let maxAttempts: Int
    public let window: Duration
    private var attemptInstants: [ContinuousClock.Instant] = []

    public init(maxAttempts: Int = 3, window: Duration = .seconds(600)) {
        self.maxAttempts = max(0, maxAttempts)
        self.window = window > .zero ? window : .zero
    }

    public mutating func prune(now: ContinuousClock.Instant = ContinuousClock.now) {
        attemptInstants.removeAll { $0.duration(to: now) >= window }
    }

    public mutating func consume(now: ContinuousClock.Instant = ContinuousClock.now) -> Bool {
        prune(now: now)
        guard attemptInstants.count < maxAttempts else { return false }
        attemptInstants.append(now)
        return true
    }

    public mutating func remainingAttempts(now: ContinuousClock.Instant = ContinuousClock.now) -> Int {
        prune(now: now)
        return max(0, maxAttempts - attemptInstants.count)
    }

    public mutating func reset() {
        attemptInstants.removeAll()
    }
}

private enum OverviewSectionResult<Value: Sendable>: Sendable {
    case value(Value)
    case failure(AppNotice)

    var notice: AppNotice? {
        if case .failure(let notice) = self { return notice }
        return nil
    }
}

private func captureOverviewSection<Value: Sendable>(
    _ operation: @Sendable () async throws -> Value
) async -> OverviewSectionResult<Value> {
    do {
        return .value(try await operation())
    } catch {
        return .failure(AppNotice.from(error))
    }
}

private func unavailableMeta() -> Codexpulse_Core_V1_ResponseMeta {
    var meta = Codexpulse_Core_V1_ResponseMeta()
    meta.version = "overview-v1"
    meta.status = "unavailable"
    return meta
}

private func unavailableQuota(
	at date: Date,
	provider: AgentProvider
) -> Codexpulse_Core_V1_QuotaCurrentResponse {
    var response = Codexpulse_Core_V1_QuotaCurrentResponse()
    response.meta = unavailableMeta()
    response.current.evaluatedAtMs = Int64(date.timeIntervalSince1970 * 1_000)
	response.providerContext = providerContext(for: provider)
    return response
}

private func unavailableQuotaPace(
    at date: Date,
	provider: AgentProvider
) -> Codexpulse_Core_V1_QuotaPaceResponse {
    var response = Codexpulse_Core_V1_QuotaPaceResponse()
    response.meta = unavailableMeta()
    response.pace.evaluatedAtMs = Int64(date.timeIntervalSince1970 * 1_000)
	response.providerContext = providerContext(for: provider)
    return response
}

private func providerContext(
    for provider: AgentProvider
) -> Codexpulse_Core_V1_ProviderContext {
    var context = Codexpulse_Core_V1_ProviderContext()
    context.effectiveProvider = provider.rawValue
    return context
}

private func unavailableUsage(
    provider: AgentProvider
) -> Codexpulse_Core_V1_UsageCostResponse {
    var response = Codexpulse_Core_V1_UsageCostResponse()
    response.meta = unavailableMeta()
    response.providerContext = providerContext(for: provider)
    return response
}

private func unavailableUsage(
    for request: Codexpulse_Core_V1_UsageCostRequest,
    provider: AgentProvider
) -> Codexpulse_Core_V1_UsageCostResponse {
    var response = unavailableUsage(provider: provider)
    if request.hasExactRange {
        response.range = request.exactRange
        response.reportingTimeZone = request.exactRange.timeZone
    }
    return response
}

private func unavailableInvocationUsage(
    for request: Codexpulse_Core_V1_InvocationUsageRequest,
    provider: AgentProvider
) -> Codexpulse_Core_V1_InvocationUsageResponse {
    var response = Codexpulse_Core_V1_InvocationUsageResponse()
    response.meta = unavailableMeta()
    response.providerContext = providerContext(for: provider)
    response.range = request.range
    response.granularity = request.granularity
    response.sourceClass = request.sourceClass
    return response
}

private func unavailableSessions(
    provider: AgentProvider
) -> Codexpulse_Core_V1_SessionListResponse {
    var response = Codexpulse_Core_V1_SessionListResponse()
    response.meta = unavailableMeta()
    response.providerContext = providerContext(for: provider)
    return response
}

private func unavailableProjects(
    provider: AgentProvider
) -> Codexpulse_Core_V1_ProjectListResponse {
    var response = Codexpulse_Core_V1_ProjectListResponse()
    response.meta = unavailableMeta()
    response.providerContext = providerContext(for: provider)
    return response
}

private func unavailableHealth() -> Codexpulse_Core_V1_HealthProjectionResponse {
    var response = Codexpulse_Core_V1_HealthProjectionResponse()
    response.failure = "overview_section_unavailable"
    return response
}

private final class OneShot<Value: Sendable>: @unchecked Sendable {
    private let lock = NSLock()
    private var result: Value?
    private var continuation: CheckedContinuation<Value, Never>?

    func wait() async -> Value {
        await withCheckedContinuation { continuation in
            lock.lock()
            if let result {
                lock.unlock()
                continuation.resume(returning: result)
            } else {
                self.continuation = continuation
                lock.unlock()
            }
        }
    }

    func resolve(_ value: Value) {
        lock.lock()
        guard result == nil else {
            lock.unlock()
            return
        }
        result = value
        let continuation = continuation
        self.continuation = nil
        lock.unlock()
        continuation?.resume(returning: value)
    }
}

public enum AppRuntimeError: Error, Equatable, Sendable {
    case alreadyStarted
    case unavailable
    case invalidBootstrap
    case weeklyQuotaRangeUnavailable
	case providerMismatch
}

public enum ShutdownOutcome: Equatable, Sendable {
    case clean
    case forced
    case uncertain
}

public enum AppShutdownReason: Equatable, Sendable {
    case applicationExit
    case updateInstallation

    fileprivate var coreValue: String {
        switch self {
        case .applicationExit: "client_exit"
        case .updateInstallation: "client_restart"
        }
    }
}

public enum AppUpdateInstallPreparation: Equatable, Sendable {
    case ready
    case blocked(ShutdownOutcome)

    public init(shutdownOutcome: ShutdownOutcome) {
        switch shutdownOutcome {
        case .clean: self = .ready
        case .forced, .uncertain: self = .blocked(shutdownOutcome)
        }
    }
}

public actor AppRuntime {
    private static let helperLogger = Logger(subsystem: "com.sisyphus.codexpulse", category: "helper-lifecycle")
    public typealias StateSink = @Sendable (CoreConnectionState) async -> Void
    public typealias InvalidationSink = @Sendable (_ domain: String) async -> Void
    public typealias InvalidationBatchSink = @Sendable (_ domains: Set<String>) async -> Void
    public typealias AccountInvalidationSink = @Sendable () async -> Void
    public typealias SettingsSink = @Sendable (Codexpulse_Core_V1_SettingsResponse) async -> Void
    public typealias CatalogSink = @Sendable (ProviderCatalog) async -> AgentProvider?
    public typealias ClientFactory = @Sendable (RunningHelper) throws -> any AppCoreServing
    public typealias ProcessMonitorFactory = @Sendable (
        _ processID: Int32,
        _ onExit: @escaping @Sendable () -> Void
    ) -> any HelperProcessMonitoring

    private let supervisor: any HelperSupervising
    private let clientFactory: ClientFactory
    private let clientVersion: String
    private let sendLifecycleToHelper: Bool
    private let shutdownRequestTimeout: Duration
    private let invalidationDebounceInterval: Duration
    private let automaticReconnectDelay: Duration
    private let nowProvider: @Sendable () -> Date
    private let processMonitorFactory: ProcessMonitorFactory?
    private var stateSink: StateSink = { _ in }
    private var invalidationSink: InvalidationSink = { _ in }
    private var invalidationBatchSink: InvalidationBatchSink?
    private var accountInvalidationSink: AccountInvalidationSink = {}
    private var settingsSink: SettingsSink = { _ in }
    private var catalogSink: CatalogSink = { catalog in catalog.enabledProviders.first }
    private var client: (any AppCoreServing)?
    private var streamController: InvalidationStreamController?
    private var helperProcessMonitor: (any HelperProcessMonitoring)?
    private var refreshTask: Task<OverviewResponses, any Error>?
    private var refreshTaskGeneration: UInt64?
    private var providerRefreshTask: Task<Codexpulse_Core_V1_ProviderRefreshReceipt, any Error>?
    private var accountRefreshTask: Task<Void, Never>?
    private var invalidationDebounceTask: Task<Void, Never>?
    private var pendingInvalidationDomains: Set<String> = []
    private var settingsInvalidationRevision: UInt64 = 0
    private var lastResponses: OverviewResponses?
    private var lastSnapshot: OverviewSnapshot?
    private var overviewCache: [OverviewCacheKey: OverviewResponses] = [:]
    private var tokenActivityCache: [AgentProvider: CachedTokenActivity] = [:]
    private var lastOverviewContext: [AgentProvider: CodexAccountContextKey?] = [:]
    private var overviewRange: DateRangePreset = .quotaWeek
    private var configuredOverviewRangeRawValue: String?
    private var userSelectedOverviewRangeInSession = false
    private var selectedProvider: AgentProvider?
    private var runtimeGeneration: UInt64 = 0
    private var refreshGeneration: UInt64 = 0
    private var refreshAdmissionGeneration: UInt64?
    private var accountRefreshGeneration: UInt64 = 0
    private var startInFlight = false
    private var shuttingDown = false
    private var restartBudget: RestartBudget
    private var applicationIsActive = true
    private var mainWindowVisible = true
    private var activeFeatureIsOverview = true
    private var overviewDirty = false
    private var overviewDirtyOnlyIndex = false
    private var systemIsSleeping = false
    private var sleepTransitionInFlight = false
    private var wakeAfterSleepPending = false
    private var sleepLifecycleDelivered = false
    private var readyForOverview = false
    private var activeRefreshPending = false
    private var invalidationRefreshPending = false
    private var invalidationRefreshPendingOnlyIndex = false
    private var didScheduleConsistencyRefresh = false
    private var scheduledConsistencyQuotaKey: CodexAccountContextKey?
    private var initialOverviewRefreshState: InitialOverviewRefreshState = .idle
    private var streamHasReachedReady = false
    private var suppressNextStreamReadyRefresh = false

    public init(configuration: AppLaunchConfiguration) {
        self.supervisor = HelperSupervisor(configuration: .init(
            executablePath: configuration.helperExecutablePath,
            runtimeDirectory: configuration.runtimeDirectory
        ))
        self.clientVersion = configuration.clientVersion
        self.sendLifecycleToHelper = configuration.sendLifecycleToHelper
        self.shutdownRequestTimeout = .seconds(5)
        self.invalidationDebounceInterval = .milliseconds(200)
        self.automaticReconnectDelay = .milliseconds(500)
        self.nowProvider = { Date() }
        self.restartBudget = RestartBudget()
        self.processMonitorFactory = { processID, onExit in
            DispatchHelperProcessMonitor(processID: processID, onExit: onExit)
        }
        self.clientFactory = { helper in
            try CoreClient(socketPath: helper.socketPath, bearerToken: helper.bearerToken)
        }
    }

    public init(
        supervisor: any HelperSupervising,
        clientVersion: String = "test",
        sendLifecycleToHelper: Bool = true,
        shutdownRequestTimeout: Duration = .seconds(5),
        invalidationDebounceInterval: Duration = .milliseconds(200),
        restartBudget: RestartBudget = RestartBudget(),
        automaticReconnectDelay: Duration = .milliseconds(500),
        nowProvider: @escaping @Sendable () -> Date = { Date() },
        processMonitorFactory: ProcessMonitorFactory? = nil,
        clientFactory: @escaping ClientFactory
    ) {
        self.supervisor = supervisor
        self.clientVersion = clientVersion
        self.sendLifecycleToHelper = sendLifecycleToHelper
        self.shutdownRequestTimeout = shutdownRequestTimeout
        self.invalidationDebounceInterval = invalidationDebounceInterval
        self.restartBudget = restartBudget
        self.automaticReconnectDelay = automaticReconnectDelay
        self.nowProvider = nowProvider
        self.processMonitorFactory = processMonitorFactory
        self.clientFactory = clientFactory
    }

    public func setStateSink(_ sink: @escaping StateSink) {
        stateSink = sink
    }

    public func setInvalidationSink(_ sink: @escaping InvalidationSink) {
        invalidationSink = sink
    }

    public func setInvalidationBatchSink(_ sink: @escaping InvalidationBatchSink) {
        invalidationBatchSink = sink
    }

    public func setAccountInvalidationSink(_ sink: @escaping AccountInvalidationSink) {
        accountInvalidationSink = sink
    }

    public func setSettingsSink(_ sink: @escaping SettingsSink) {
        settingsSink = sink
    }

    public func setCatalogSink(_ sink: @escaping CatalogSink) {
        catalogSink = sink
    }

    public func setMainWindowVisible(_ visible: Bool) async {
        let changed = mainWindowVisible != visible
        mainWindowVisible = visible
        guard changed, visible, activeFeatureIsOverview else { return }
        await flushDeferredOverviewIfNeeded()
    }

    public func setOverviewActive(_ active: Bool) async {
        let changed = activeFeatureIsOverview != active
        activeFeatureIsOverview = active
        guard changed, active, mainWindowVisible else { return }
        await flushDeferredOverviewIfNeeded()
    }

    public func applyConfiguredOverviewRange(_ rawValue: String, force: Bool = false) async {
        configuredOverviewRangeRawValue = rawValue
        guard force || !userSelectedOverviewRangeInSession,
              let provider = selectedProvider
        else { return }
        let resolved = provider.resolvedOverviewRange(configuredRawValue: rawValue)
        guard resolved != overviewRange else { return }
        overviewRange = resolved
        refreshGeneration &+= 1
        refreshAdmissionGeneration = nil
        invalidationRefreshPending = false
        restorePendingInitialOverviewAfterCancellation()
        abandonRefreshTask()
        cancelAccountRefresh()
        lastResponses = overviewCache[overviewCacheKey(provider: provider, range: overviewRange)]
        lastSnapshot = nil
        if readyForOverview, !systemIsSleeping, !shuttingDown {
            if let lastResponses {
                await publishOverview(lastResponses)
            }
            await refresh(showLoading: lastResponses == nil, forceTokenActivity: false)
        }
    }

    public func currentOverviewRange() -> DateRangePreset {
        overviewRange
    }

    public func start() async {
        guard client == nil, !startInFlight, !shuttingDown else {
            await emit(.unavailable(AppNotice(
                code: "already_started",
                messageKey: "app.error.already_started",
                retryable: false
            )))
            return
        }
        startInFlight = true
        defer { startInFlight = false }
        runtimeGeneration &+= 1
        let generation = runtimeGeneration
        readyForOverview = false
        refreshAdmissionGeneration = nil
        invalidationRefreshPending = false
        didScheduleConsistencyRefresh = false
        scheduledConsistencyQuotaKey = nil
        initialOverviewRefreshState = .idle
        sleepTransitionInFlight = false
        wakeAfterSleepPending = false
        await emit(.starting)
        do {
            let helper = try await supervisor.start()
            try Task.checkCancellation()
            guard generation == runtimeGeneration else { throw CancellationError() }
            installHelperProcessMonitor(processID: helper.processID, generation: generation)
            await emit(.handshaking)
            let connectedClient = try clientFactory(helper)
            client = connectedClient
            _ = try await connectedClient.handshake(
                clientName: "codex-pulse-macos",
                clientVersion: clientVersion,
                retryPolicy: .transportDefault
            )
            guard generation == runtimeGeneration else { throw CancellationError() }
            let bootstrap = try await connectedClient.bootstrap(retryPolicy: .transportDefault)
            guard generation == runtimeGeneration else { throw CancellationError() }
            switch BootstrapState(bootstrap) {
            case .normal:
                readyForOverview = true
                _ = try await activateProviderCatalog(client: connectedClient, generation: generation)
                if selectedProvider != nil {
                    requestInitialOverviewRefresh()
                }
                if systemIsSleeping {
                    await suspendWithoutStream(client: connectedClient, generation: generation)
                    return
                }
                let streamOutcome = try await startInvalidationStream(
                    client: connectedClient,
                    generation: generation
                )
                guard streamOutcome == .ready, !systemIsSleeping else { return }
                guard generation == runtimeGeneration, client != nil else { return }
                await drainInitialOverviewRefresh(showLoading: true)
                guard generation == runtimeGeneration, client != nil else { return }
                if systemIsSleeping {
                    await suspendWithoutStream(client: connectedClient, generation: generation)
                    return
                }
                await deliverPendingActive(client: connectedClient, generation: generation)
            case .recovery(let snapshot):
                readyForOverview = false
                lastResponses = nil
                lastSnapshot = nil
                overviewCache.removeAll()
                tokenActivityCache.removeAll()
                await emit(.recovery(snapshot))
            case .unsupported:
                throw AppRuntimeError.invalidBootstrap
            }
        } catch is CancellationError {
            guard generation == runtimeGeneration else { return }
            await closeFailedStartup()
            await emit(.cancelled)
        } catch {
            guard generation == runtimeGeneration else { return }
            await closeFailedStartup()
            await emit(.unavailable(AppNotice.from(error)))
        }
    }

    public func refresh() async {
        await refresh(showLoading: false, forceTokenActivity: true)
    }

	public func selectProvider(_ provider: AgentProvider?) async {
        await applySelectedProvider(provider, refreshIfReady: true)
	}

    @discardableResult
    private func activateProviderCatalog(
        client: any AppCoreServing,
        generation: UInt64,
        settingsRevision: UInt64? = nil
    ) async throws -> Bool {
        func current() -> Bool {
            generation == runtimeGeneration && (settingsRevision == nil || settingsRevision == settingsInvalidationRevision)
        }
        let settings = try await client.settings(retryPolicy: settingsRevision == nil ? .transportDefault : .none)
        guard current() else { throw CancellationError() }
        let previousConfiguredRange = configuredOverviewRangeRawValue
        configuredOverviewRangeRawValue = settings.snapshot.ui.overviewRange
        await settingsSink(settings)
        guard current() else { throw CancellationError() }
        let chosen = await catalogSink(ProviderCatalog(settings))
        guard current() else { throw CancellationError() }
        let providerChanged = chosen != selectedProvider
        await applySelectedProvider(chosen, refreshIfReady: false)
        guard current() else { throw CancellationError() }
        if !providerChanged,
           let provider = selectedProvider,
           !userSelectedOverviewRangeInSession,
           configuredOverviewRangeRawValue != previousConfiguredRange
        {
            let resolved = provider.resolvedOverviewRange(
                configuredRawValue: configuredOverviewRangeRawValue
            )
            if resolved != overviewRange {
                overviewRange = resolved
                lastResponses = overviewCache[overviewCacheKey(provider: provider, range: overviewRange)]
                lastSnapshot = nil
                return true
            }
        }
        return false
    }

    private func applySelectedProvider(_ provider: AgentProvider?, refreshIfReady: Bool) async {
		guard provider != selectedProvider else { return }
		selectedProvider = provider
		refreshGeneration &+= 1
		refreshAdmissionGeneration = nil
		invalidationRefreshPending = false
        overviewDirty = false
        overviewDirtyOnlyIndex = false
		abandonRefreshTask()
		cancelAccountRefresh()
		guard let provider else {
			lastResponses = nil
            lastSnapshot = nil
			return
		}
		overviewRange = provider.resolvedOverviewRange(
            configuredRawValue: configuredOverviewRangeRawValue
        )
		lastResponses = overviewCache[overviewCacheKey(provider: provider, range: overviewRange)]
        lastSnapshot = nil
		if refreshIfReady, readyForOverview {
			if let lastResponses {
				await publishOverview(lastResponses)
			}
			await refresh(showLoading: lastResponses == nil, forceTokenActivity: false)
		}
	}

    public func refresh(range: DateRangePreset) async {
        guard range != .all else { return }
        userSelectedOverviewRangeInSession = true
        if range != overviewRange {
            overviewRange = range
            refreshGeneration &+= 1
            refreshAdmissionGeneration = nil
            invalidationRefreshPending = false
            restorePendingInitialOverviewAfterCancellation()
            abandonRefreshTask()
            cancelAccountRefresh()
        }
        await refresh(showLoading: false, forceTokenActivity: false)
    }

    public func usageCost(
        _ request: Codexpulse_Core_V1_UsageCostRequest
    ) async throws -> Codexpulse_Core_V1_UsageCostResponse {
        try await performRead { try await $0.usageCost(request, retryPolicy: .transportDefault) }
    }

    public func dashboardSummary(
        _ request: Codexpulse_Core_V1_DashboardSummaryRequest
    ) async throws -> Codexpulse_Core_V1_DashboardSummaryResponse {
        try await performRead { try await $0.dashboardSummary(request, retryPolicy: .transportDefault) }
    }

    public func invocationUsage(
        _ request: Codexpulse_Core_V1_InvocationUsageRequest
    ) async throws -> Codexpulse_Core_V1_InvocationUsageResponse {
        try await performRead { try await $0.invocationUsage(request, retryPolicy: .transportDefault) }
    }

	public func statusOverview(
		provider: AgentProvider
	) async throws -> OverviewResponses {
		try await performRead { client in
			// AGY 账号与概览一起发布，避免每次本地失效通知先显示空账号再补回。
			// 读取沿用有截止时间的 RPC；其余 provider 保留原来的独立账号生命周期。
			async let accountResult = captureOverviewSection {
				guard provider == .agy else {
					return Codexpulse_Core_V1_AccountSnapshotResponse()
				}
				return try await client.accountSnapshot(
					Self.makeAccountSnapshotRequest(provider: provider), retryPolicy: .none)
			}
			let now = Date()
			let requests = OverviewRequestSet.make(provider: provider, now: now)
			let quotaResult = await captureOverviewSection {
				try await client.quotaCurrent(requests.quota, retryPolicy: .transportDefault)
			}
			let quota: Codexpulse_Core_V1_QuotaCurrentResponse
			switch quotaResult {
			case .value(let response): quota = response
			case .failure: quota = unavailableQuota(at: now, provider: provider)
			}
			let evaluatedAt = quota.current.evaluatedAtMs > 0
				? Date(timeIntervalSince1970: Double(quota.current.evaluatedAtMs) / 1_000)
				: now
			let preset = provider.officialPeriodPreset(
				windowMinutes: quota.current.windows.first(where: \.hasWindowMinutes)?.windowMinutes
			)
			let range = OverviewRequestSet.resolveRange(
				preset,
				quota: quota,
				now: evaluatedAt
			)
			let content = OverviewRequestSet.content(range: range, provider: provider)
			let todayRange = OverviewRequestSet.resolveRange(.today, quota: quota, now: evaluatedAt)
			let todayContent = OverviewRequestSet.content(range: todayRange, provider: provider)
			let projectRequest = provider == .cursor
				? nil
				: OverviewRequestSet.periodProjectRanking(range: range, provider: provider)

			async let quotaPaceResult = captureOverviewSection {
				try await client.quotaPace(requests.quotaPace, retryPolicy: .transportDefault)
			}
			async let usageResult = captureOverviewSection {
				try await client.usageCost(content.usage, retryPolicy: .transportDefault)
			}
			async let todayUsageResult = captureOverviewSection {
				guard provider == .cursor || provider == .dsh || provider == .agy else {
					return unavailableUsage(for: todayContent.usage, provider: provider)
				}
				return try await client.usageCost(
					todayContent.usage,
					retryPolicy: .transportDefault
				)
			}
			async let projectsResult = captureOverviewSection {
				guard let projectRequest else {
					return unavailableProjects(provider: provider)
				}
				return try await client.listProjects(
					projectRequest,
					retryPolicy: .transportDefault
				)
			}
			let results = await (
				quotaPaceResult,
				usageResult,
				todayUsageResult,
				projectsResult,
				accountResult
			)
			var account: Codexpulse_Core_V1_AccountSnapshotResponse?
			if provider == .agy {
				switch results.4 {
				case .value(let response): account = response
				case .failure: account = .init()
				}
			}
			let usage: Codexpulse_Core_V1_UsageCostResponse
			switch results.1 {
			case .value(let response): usage = response
			case .failure: usage = unavailableUsage(for: content.usage, provider: provider)
			}
			let invocation = unavailableInvocationUsage(
				for: content.invocationUsage,
				provider: provider
			)
			let todayUsage: Codexpulse_Core_V1_UsageCostResponse
			switch results.2 {
			case .value(let response): todayUsage = response
			case .failure: todayUsage = unavailableUsage(for: todayContent.usage, provider: provider)
			}
			let todayInvocation = unavailableInvocationUsage(
				for: todayContent.invocationUsage,
				provider: provider
			)
			let projects: Codexpulse_Core_V1_ProjectListResponse
			switch results.3 {
			case .value(let response): projects = response
			case .failure: projects = unavailableProjects(provider: provider)
			}
			let quotaPace: Codexpulse_Core_V1_QuotaPaceResponse
			switch results.0 {
			case .value(let response): quotaPace = response
			case .failure: quotaPace = unavailableQuotaPace(at: evaluatedAt, provider: provider)
			}
			guard usage.providerContext.effectiveProvider == provider.rawValue,
				quota.providerContext.effectiveProvider == provider.rawValue,
				quotaPace.providerContext.effectiveProvider == provider.rawValue,
				invocation.providerContext.effectiveProvider == provider.rawValue,
				todayUsage.providerContext.effectiveProvider == provider.rawValue,
				todayInvocation.providerContext.effectiveProvider == provider.rawValue,
				projects.providerContext.effectiveProvider == provider.rawValue
			else { throw AppRuntimeError.providerMismatch }

			return OverviewResponses(
				provider: provider,
				usage: usage,
				quota: quota,
				quotaPace: quotaPace,
				account: account,
				sessions: unavailableSessions(provider: provider),
				projects: projects,
				health: unavailableHealth(),
				rangeResolution: range,
				todayUsage: todayUsage,
				weeklyUsage: usage,
				invocationUsage: invocation,
				todayInvocationUsage: todayInvocation,
				weeklyProjects: projects,
				weeklyProjectRange: range,
				additionalNotices: [
					quotaResult.notice,
					results.0.notice,
					results.1.notice,
					results.2.notice,
					results.3.notice,
				].compactMap { $0 }
			)
		}
	}

	public func accountSnapshot(provider: AgentProvider) async throws -> Codexpulse_Core_V1_AccountSnapshotResponse {
		let preparedRequest = Self.makeAccountSnapshotRequest(provider: provider)
		return try await performRead { try await $0.accountSnapshot(preparedRequest, retryPolicy: .none) }
	}

    public func listCodexSubscriptionAccounts(
        now: Date = Date(),
        timeZone: TimeZone = .current
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionAccountsResponse {
        var request = Codexpulse_Core_V1_CodexSubscriptionAccountsRequest()
        let eval = CodexSubscriptionEvaluationContext.current(now: now, timeZone: timeZone)
        request.evaluatedAtMs = eval.evaluatedAtMs
        request.timeZone = eval.timeZone
        let preparedRequest = request
        return try await performRead {
            try await $0.listCodexSubscriptionAccounts(preparedRequest, retryPolicy: .transportDefault)
        }
    }

    public func listCodexAccountQuotas(
        now: Date = Date(),
        timeZone: TimeZone = .current
    ) async throws -> Codexpulse_Core_V1_CodexAccountQuotasResponse {
        var request = Codexpulse_Core_V1_CodexAccountQuotasRequest()
        let eval = CodexSubscriptionEvaluationContext.current(now: now, timeZone: timeZone)
        request.evaluatedAtMs = eval.evaluatedAtMs
        request.timeZone = eval.timeZone
        let preparedRequest = request
        return try await performRead {
            try await $0.listCodexAccountQuotas(preparedRequest, retryPolicy: .transportDefault)
        }
    }

    public func clearCodexAccountQuotaHistory()
        async throws -> Codexpulse_Core_V1_CodexAccountQuotaHistoryClearReceipt
    {
        try await performMutation { try await $0.clearCodexAccountQuotaHistory() }
    }

    public func createCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_CreateCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await performMutation { try await $0.createCodexSubscriptionAccount(request) }
    }

    public func updateCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_UpdateCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await performMutation { try await $0.updateCodexSubscriptionAccount(request) }
    }

    public func deleteCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_DeleteCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await performMutation { try await $0.deleteCodexSubscriptionAccount(request) }
    }

    public func linkCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_LinkCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await performMutation { try await $0.linkCodexSubscriptionAccount(request) }
    }

    public func unlinkCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_UnlinkCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await performMutation { try await $0.unlinkCodexSubscriptionAccount(request) }
    }

    public func linkLegacyQuotaHistory(
        _ request: Codexpulse_Core_V1_LinkLegacyQuotaHistoryRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await performMutation { try await $0.linkLegacyQuotaHistory(request) }
    }

    public func unlinkLegacyQuotaHistory(
        _ request: Codexpulse_Core_V1_UnlinkLegacyQuotaHistoryRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await performMutation { try await $0.unlinkLegacyQuotaHistory(request) }
    }

    private static func makeAccountSnapshotRequest(
        provider: AgentProvider,
        now: Date = Date(),
        timeZone: TimeZone = .current
    ) -> Codexpulse_Core_V1_AccountSnapshotRequest {
        var request = Codexpulse_Core_V1_AccountSnapshotRequest()
        request.provider.provider = provider.rawValue
        let eval = CodexSubscriptionEvaluationContext.current(now: now, timeZone: timeZone)
        request.evaluatedAtMs = eval.evaluatedAtMs
        request.timeZone = eval.timeZone
        return request
    }

    public func pricingCatalogCurrent(
		_ request: Codexpulse_Core_V1_PricingCatalogCurrentRequest
    ) async throws -> Codexpulse_Core_V1_PricingCatalogCurrentResponse {
        try await performRead {
			try await $0.pricingCatalogCurrent(request, retryPolicy: .transportDefault)
        }
    }

    public func quotaCurrent(
        _ request: Codexpulse_Core_V1_QuotaCurrentRequest
    ) async throws -> Codexpulse_Core_V1_QuotaCurrentResponse {
        try await performRead { try await $0.quotaCurrent(request, retryPolicy: .transportDefault) }
    }

    public func apiSubscriptionsCurrent(
        now: Date = Date()
    ) async throws -> Codexpulse_Core_V1_APISubscriptionsCurrentResponse {
        var request = Codexpulse_Core_V1_APISubscriptionsCurrentRequest()
        request.evaluatedAtMs = Int64(now.timeIntervalSince1970 * 1_000)
        let preparedRequest = request
        return try await performRead {
            try await $0.apiSubscriptionsCurrent(preparedRequest, retryPolicy: .transportDefault)
        }
    }

    public func apiCredentialStatus() async throws -> APISubscriptionCredentialStatus {
        let response = try await performRead {
            try await $0.apiCredentialStatus(
                Codexpulse_Core_V1_APICredentialStatusRequest(),
                retryPolicy: .transportDefault
            )
        }
        return APISubscriptionCredentialStatus(response)
    }

    public func updateAPICredential(
        service: APISubscriptionCredentialService,
        key: String?
    ) async throws -> APISubscriptionCredentialStatus {
        var request = Codexpulse_Core_V1_UpdateAPICredentialRequest()
        request.service = service.rawValue
        if let key {
            request.secret = Data(key.trimmingCharacters(in: .whitespacesAndNewlines).utf8)
        } else {
            request.delete = true
        }
        let preparedRequest = request
        let response = try await performMutation {
            try await $0.updateAPICredential(preparedRequest)
        }
        return APISubscriptionCredentialStatus(response)
    }

    public func quotaPace(
        _ request: Codexpulse_Core_V1_QuotaPaceRequest
    ) async throws -> Codexpulse_Core_V1_QuotaPaceResponse {
        try await performRead { try await $0.quotaPace(request, retryPolicy: .transportDefault) }
    }

    public func requestQuotaRefresh(
        source: String,
		provider: AgentProvider
    ) async throws -> Codexpulse_Core_V1_QuotaRefreshReceipt {
        guard source == "quota" || source == "reset_credits" else {
            throw AppRuntimeError.unavailable
        }
		guard source == "quota" || provider.supportsResetCredits else {
			throw AppRuntimeError.unavailable
		}
        var request = Codexpulse_Core_V1_QuotaRefreshRequest()
        request.source = source
		request.provider = provider.scope
        let preparedRequest = request
        return try await performMutation { try await $0.requestQuotaRefresh(preparedRequest) }
    }

    public func requestProviderRefresh(
        trigger: String
    ) async throws -> Codexpulse_Core_V1_ProviderRefreshReceipt {
        if let existing = providerRefreshTask {
            return try await existing.value
        }
        let task = Task<Codexpulse_Core_V1_ProviderRefreshReceipt, any Error> {
            var request = Codexpulse_Core_V1_ProviderRefreshRequest()
            request.trigger = trigger
            let preparedRequest = request
            return try await self.performMutation { try await $0.requestProviderRefresh(preparedRequest) }
        }
        providerRefreshTask = task
        defer { providerRefreshTask = nil }
        return try await task.value
    }

    public func runRuntimeAction(
        _ action: RuntimeControlAction
    ) async throws -> Codexpulse_Core_V1_RuntimeActionReceipt {
        var request = Codexpulse_Core_V1_RuntimeActionRequest()
        request.action = action.rawValue
        let preparedRequest = request
        return try await performMutation { try await $0.runRuntimeAction(preparedRequest) }
    }

    public func listSessions(
        _ request: Codexpulse_Core_V1_ListSessionsRequest
    ) async throws -> Codexpulse_Core_V1_SessionListResponse {
        try await performRead { try await $0.listSessions(request, retryPolicy: .transportDefault) }
    }

    public func sessionDetail(
        _ request: Codexpulse_Core_V1_SessionDetailRequest
    ) async throws -> Codexpulse_Core_V1_SessionDetailResponse {
        try await performRead { try await $0.sessionDetail(request, retryPolicy: .transportDefault) }
    }

    public func listProjects(
        _ request: Codexpulse_Core_V1_ListProjectsRequest
    ) async throws -> Codexpulse_Core_V1_ProjectListResponse {
        try await performRead { try await $0.listProjects(request, retryPolicy: .transportDefault) }
    }

    public func projectDetail(
        _ request: Codexpulse_Core_V1_ProjectDetailRequest
    ) async throws -> Codexpulse_Core_V1_ProjectDetailResponse {
        try await performRead { try await $0.projectDetail(request, retryPolicy: .transportDefault) }
    }

    public func listSources(
        _ request: Codexpulse_Core_V1_ListSourcesRequest
    ) async throws -> Codexpulse_Core_V1_SourceListResponse {
        try await performRead { try await $0.listSources(request, retryPolicy: .transportDefault) }
    }

    public func source(
        key: String
    ) async throws -> Codexpulse_Core_V1_SourceDetailResponse {
        guard !key.isEmpty else { throw AppRuntimeError.unavailable }
        var request = Codexpulse_Core_V1_SourceRequest()
        request.sourceKey = key
        let preparedRequest = request
        return try await performRead { try await $0.source(preparedRequest, retryPolicy: .transportDefault) }
    }

    public func listJobs(
        _ request: Codexpulse_Core_V1_ListJobsRequest
    ) async throws -> Codexpulse_Core_V1_JobListResponse {
        try await performRead { try await $0.listJobs(request, retryPolicy: .transportDefault) }
    }

    public func job(
        id: String
    ) async throws -> Codexpulse_Core_V1_JobDetailResponse {
        guard !id.isEmpty else { throw AppRuntimeError.unavailable }
        var request = Codexpulse_Core_V1_JobRequest()
        request.jobID = id
        let preparedRequest = request
        return try await performRead { try await $0.job(preparedRequest, retryPolicy: .transportDefault) }
    }

    public func listHealth(
        _ request: Codexpulse_Core_V1_ListHealthRequest
    ) async throws -> Codexpulse_Core_V1_HealthListResponse {
        try await performRead { try await $0.listHealth(request, retryPolicy: .transportDefault) }
    }

    public func health(
        eventID: String
    ) async throws -> Codexpulse_Core_V1_HealthDetailResponse {
        guard !eventID.isEmpty else { throw AppRuntimeError.unavailable }
        var request = Codexpulse_Core_V1_HealthRequest()
        request.eventID = eventID
        let preparedRequest = request
        return try await performRead { try await $0.health(preparedRequest, retryPolicy: .transportDefault) }
    }

    public func healthProjection() async throws -> Codexpulse_Core_V1_HealthProjectionResponse {
        try await performRead { try await $0.healthProjection(retryPolicy: .transportDefault) }
    }

    public func dataHealth(
        _ request: Codexpulse_Core_V1_DataHealthRequest
    ) async throws -> Codexpulse_Core_V1_DataHealthResponse {
        try await performRead { try await $0.dataHealth(request, retryPolicy: .transportDefault) }
    }

    public func settings() async throws -> Codexpulse_Core_V1_SettingsResponse {
        try await performRead { try await $0.settings(retryPolicy: .transportDefault) }
    }

    public func reportingStatus() async throws -> Codexpulse_Core_V1_ReportingStatusResponse {
        try await performRead { try await $0.reportingStatus(retryPolicy: .transportDefault) }
    }

    public func pairReporting(_ request: Codexpulse_Core_V1_PairReportingRequest) async throws -> Codexpulse_Core_V1_ReportingStatusResponse {
        try await performMutation { try await $0.pairReporting(request) }
    }

    public func configureReporting(_ request: Codexpulse_Core_V1_ConfigureReportingRequest) async throws -> Codexpulse_Core_V1_ReportingStatusResponse {
        try await performMutation { try await $0.configureReporting(request) }
    }

    public func syncReportingNow() async throws -> Codexpulse_Core_V1_ReportingStatusResponse {
        try await performMutation { try await $0.syncReportingNow() }
    }
    public func fullSyncReporting() async throws -> Codexpulse_Core_V1_ReportingStatusResponse {
        try await performMutation { try await $0.fullSyncReporting() }
    }

    public func updateSettings(
        _ request: Codexpulse_Core_V1_UpdateSettingsRequest
    ) async throws -> Codexpulse_Core_V1_SettingsUpdateReceipt {
        try await performMutation { try await $0.updateSettings(request) }
    }

    public func primaryPagesSmoke(
        now: Date = Date(),
        calendar: Calendar = .current
    ) async throws -> PrimaryPagesSmokeSummary {
        var step = "usage"
        do {
            var unavailableSteps: [String] = []
            var usage: Codexpulse_Core_V1_UsageCostResponse?
            do {
                usage = try await usageCost(FeatureRequestFactory.usage(range: .sevenDays, now: now, calendar: calendar))
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "dashboard_summary"
            var dashboard: Codexpulse_Core_V1_DashboardSummaryResponse?
            do {
                dashboard = try await dashboardSummary(
                    FeatureRequestFactory.dashboardSummary(range: .sevenDays, now: now, calendar: calendar)
                )
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "invocation_usage"
            var invocation: Codexpulse_Core_V1_InvocationUsageResponse?
            do {
                invocation = try await invocationUsage(FeatureRequestFactory.invocationUsage(
                    range: .sevenDays,
                    sourceClass: "all",
                    now: now,
                    calendar: calendar
                ))
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "quota"
            var quota: Codexpulse_Core_V1_QuotaCurrentResponse?
            do {
                quota = try await quotaCurrent(FeatureRequestFactory.quota(now: now))
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "quota_pace"
            var paceResponse: Codexpulse_Core_V1_QuotaPaceResponse?
            do {
                paceResponse = try await quotaPace(FeatureRequestFactory.quotaPace(now: now))
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "api_subscriptions"
            var apiSubscriptions = "unavailable"
            do {
                let response = try await apiSubscriptionsCurrent(now: now)
                apiSubscriptions = "deepseek_\(response.deepSeek.status.state)"
                    + "+opencode_go_\(response.openCodeGo.status.state)"
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "sessions"
            var sessions: Codexpulse_Core_V1_SessionListResponse?
            do {
                sessions = try await listSessions(FeatureRequestFactory.sessions(options: .init(), limit: 20, now: now, calendar: calendar))
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "projects"
            var projects: Codexpulse_Core_V1_ProjectListResponse?
            do {
                projects = try await listProjects(FeatureRequestFactory.projects(options: .init(), limit: 20, now: now, calendar: calendar))
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "sources"
            var sources: Codexpulse_Core_V1_SourceListResponse?
            do {
                sources = try await listSources(FeatureRequestFactory.sources(options: .init(), limit: 20))
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "jobs"
            var jobs: Codexpulse_Core_V1_JobListResponse?
            do {
                jobs = try await listJobs(FeatureRequestFactory.jobs(options: .init(), limit: 20))
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "health_events"
            var healthEvents: Codexpulse_Core_V1_HealthListResponse?
            do {
                healthEvents = try await listHealth(FeatureRequestFactory.health(options: .init(), limit: 20))
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "health_projection"
            do {
                _ = try await healthProjection()
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }
            step = "data_health"
            do {
                _ = try await dataHealth(FeatureRequestFactory.dataHealth(now: now))
            } catch {
                unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
            }

            var detailsRead = 0
            var projectDetailCostKnown = false
            var projectDetailModels = 0
            if let item = sessions?.items.first {
                step = "session_detail"
                do {
                    _ = try await sessionDetail(FeatureRequestFactory.sessionDetail(sessionID: item.sessionID))
                    detailsRead += 1
                } catch {
                    unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
                }
            }
            if let item = projects?.items.first {
                step = "project_detail"
                do {
                    let detail = try await projectDetail(FeatureRequestFactory.projectDetail(
                        dimensionKey: item.dimensionKey,
                        range: .thirtyDays,
                        now: now,
                        calendar: calendar
                    ))
                    projectDetailCostKnown = detail.item.totals.estimatedUsdMicros.hasValue
                    projectDetailModels = detail.models.count
                    detailsRead += 1
                } catch {
                    unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
                }
            }
            if let item = sources?.items.first {
                step = "source_detail"
                do {
                    _ = try await source(key: item.sourceKey)
                    detailsRead += 1
                } catch {
                    unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
                }
            }
            if let item = jobs?.items.first {
                step = "job_detail"
                do {
                    _ = try await job(id: item.jobID)
                    detailsRead += 1
                } catch {
                    unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
                }
            }
            if let item = healthEvents?.items.first {
                step = "health_detail"
                do {
                    _ = try await health(eventID: item.eventID)
                    detailsRead += 1
                } catch {
                    unavailableSteps.append(try acceptedSmokeFailure(step: step, error: error))
                }
            }

            step = "settings"
            return PrimaryPagesSmokeSummary(
                sessions: sessions?.items.count ?? 0,
                projects: projects?.items.count ?? 0,
                sources: sources?.items.count ?? 0,
                jobs: jobs?.items.count ?? 0,
                healthEvents: healthEvents?.items.count ?? 0,
                usageTrend: usage?.trend.count ?? 0,
                usageModels: usage?.models.count ?? 0,
                usageModelTrend: usage?.models.reduce(0) { $0 + $1.trend.count } ?? 0,
                usageModelReconciled: usage.map {
                    UsageModelTrendResolver.buckets($0).count(where: \.breakdownAvailable)
                } ?? 0,
                usageCostKnown: usage?.totals.estimatedUsdMicros.hasValue == true,
                dashboardProviders: dashboard?.providers.count ?? 0,
                dashboardKnownProviders: dashboard?.coverage.knownProviderCount ?? 0,
                dashboardTotalTokens: dashboard?.totals.totalTokens.hasValue == true
                    ? dashboard?.totals.totalTokens.value
                    : nil,
                invocationToolCalls: invocation?.totals.toolCallCount.value ?? 0,
                invocationSkillActivity: invocation?.totals.skillActivityCount.value ?? 0,
                quotaWindows: quota?.current.windows.count ?? 0,
                quotaPaceWindows: paceResponse?.pace.windows.count ?? 0,
                apiSubscriptions: apiSubscriptions,
                projectDetailCostKnown: projectDetailCostKnown,
                projectDetailModels: projectDetailModels,
                detailsRead: detailsRead,
                settingsMutation: try await settingsMutationSmoke(),
                unavailableSteps: unavailableSteps
            )
        } catch let error as PrimaryPagesSmokeError {
            throw error
        } catch {
            throw PrimaryPagesSmokeError(step: step)
        }
    }

    private func acceptedSmokeFailure(step: String, error: any Error) throws -> String {
        let notice = AppNotice.from(error)
        guard ["not_found", "partial", "unavailable", "deadline_exceeded"].contains(notice.code) else {
            throw PrimaryPagesSmokeError(step: step)
        }
        return "\(step)_\(notice.code)"
    }

    private func settingsMutationSmoke() async throws -> String {
        var step = "settings_read"
        do {
            let original = try await settings()
            let originalDraft = SettingsDraft(original)
            var changedDraft = originalDraft
            let editable = original.editableFields.filter(\.editable)
            var hasChange = false

            if let field = editable.first(where: { $0.key == "ui.launchBehavior" }),
               let alternate = field.options.first(where: { $0 != originalDraft.launchBehavior }) {
                changedDraft.launchBehavior = alternate
                hasChange = true
            } else if let field = editable.first(where: { $0.key == "ui.overviewRange" }),
                      let alternate = field.options.first(where: { $0 != originalDraft.overviewRange }) {
                changedDraft.overviewRange = alternate
                hasChange = true
            } else if editable.contains(where: { $0.key == "online.quotaEnabled" }) {
                changedDraft.quotaEnabled.toggle()
                hasChange = true
            }

            guard hasChange else { return "readback_only" }
            step = "settings_apply"
            let appliedReceipt = try await updateSettings(changedDraft.makeRequest(authoritative: original))
            step = "settings_apply_readback"
            var authoritative = try await settings()
            guard authoritative.snapshot.revision == appliedReceipt.revision,
                  SettingsDraft(authoritative) == changedDraft
            else {
                try? await restoreSettings(originalDraft, authoritative: authoritative)
                throw AppRuntimeError.invalidBootstrap
            }

            step = "settings_conflict"
            var conflictObserved = false
            do {
                _ = try await updateSettings(originalDraft.makeRequest(authoritative: original))
                authoritative = try await settings()
            } catch {
                conflictObserved = true
                step = "settings_conflict_readback"
                authoritative = try await settings()
            }

            step = "settings_restore"
            try await restoreSettings(originalDraft, authoritative: authoritative)
            step = "settings_restore_readback"
            let restored = try await settings()
            guard SettingsDraft(restored) == originalDraft, conflictObserved else {
                throw AppRuntimeError.invalidBootstrap
            }
            return "receipt+readback+conflict+restored"
        } catch let error as PrimaryPagesSmokeError {
            throw error
        } catch {
            throw PrimaryPagesSmokeError(step: step)
        }
    }

    private func restoreSettings(
        _ original: SettingsDraft,
        authoritative: Codexpulse_Core_V1_SettingsResponse
    ) async throws {
        let receipt = try await updateSettings(original.makeRequest(authoritative: authoritative))
        let readback = try await settings()
        guard readback.snapshot.revision == receipt.revision, SettingsDraft(readback) == original else {
            throw AppRuntimeError.invalidBootstrap
        }
    }

    public func cancelRefresh() async {
        refreshGeneration &+= 1
        refreshAdmissionGeneration = nil
        invalidationRefreshPending = false
        restorePendingInitialOverviewAfterCancellation()
        abandonRefreshTask()
        cancelAccountRefresh()
        await emit(.cancelled)
    }

    private func performRead<Value: Sendable>(
        _ operation: @Sendable (any AppCoreServing) async throws -> Value
    ) async throws -> Value {
        guard readyForOverview, !shuttingDown, let client else {
            throw AppRuntimeError.unavailable
        }
        let generation = runtimeGeneration
        try Task.checkCancellation()
        let value = try await operation(client)
        try Task.checkCancellation()
        guard generation == runtimeGeneration, readyForOverview, !shuttingDown else {
            throw CancellationError()
        }
        return value
    }

    private func performMutation<Value: Sendable>(
        _ operation: @Sendable (any AppCoreServing) async throws -> Value
    ) async throws -> Value {
        guard readyForOverview, !shuttingDown, let client else {
            throw AppRuntimeError.unavailable
        }
        let generation = runtimeGeneration
        try Task.checkCancellation()
        let value = try await operation(client)
        try Task.checkCancellation()
        guard generation == runtimeGeneration, readyForOverview, !shuttingDown else {
            throw CancellationError()
        }
        return value
    }

    public func applicationWillResignActive() {
        applicationIsActive = false
        activeRefreshPending = false
    }

    public func applicationDidBecomeActive() async {
        applicationIsActive = true
        guard !shuttingDown, !systemIsSleeping else {
            activeRefreshPending = true
            return
        }
        guard readyForOverview, let client else {
            activeRefreshPending = true
            return
        }
        let generation = runtimeGeneration
        await notifyActiveAndRefresh(client: client, generation: generation)
    }

    public func prepareForSleep() async {
        systemIsSleeping = true
        sleepTransitionInFlight = true
        refreshGeneration &+= 1
        refreshAdmissionGeneration = nil
        invalidationRefreshPending = false
        cancelPendingInvalidations()
        restorePendingInitialOverviewAfterCancellation()
        abandonRefreshTask()
        cancelAccountRefresh()
        let generation = runtimeGeneration
        guard let streamController else {
            if readyForOverview, let client {
                await suspendWithoutStream(client: client, generation: generation)
            }
            await finishSleepTransition(generation: generation)
            return
        }
        do {
            try await streamController.prepareForSleep(sendLifecycle: sendLifecycleToHelper)
            guard generation == runtimeGeneration, !shuttingDown else { return }
            sleepLifecycleDelivered = sendLifecycleToHelper
            await finishSleepTransition(generation: generation)
        } catch {
            guard generation == runtimeGeneration, !shuttingDown else { return }
            sleepLifecycleDelivered = false
            await emitRefreshFailure(error)
            await finishSleepTransition(generation: generation)
        }
    }

    public func resumeAfterWake() async {
        guard !shuttingDown, systemIsSleeping else { return }
        if sleepTransitionInFlight {
            wakeAfterSleepPending = true
            return
        }
        await resumeAfterWakeNow()
    }

    private func resumeAfterWakeNow() async {
        systemIsSleeping = false
        let generation = runtimeGeneration
        guard let streamController else {
            guard readyForOverview, let client else {
                sleepLifecycleDelivered = false
                return
            }
            do {
                if sendLifecycleToHelper, sleepLifecycleDelivered {
                    _ = try await client.notifyLifecycle(.systemDidWake)
                    guard generation == runtimeGeneration, !shuttingDown else { return }
                }
                sleepLifecycleDelivered = false
                let streamOutcome = try await startInvalidationStream(
                    client: client,
                    generation: generation
                )
                guard streamOutcome == .ready, !systemIsSleeping else { return }
                guard generation == runtimeGeneration, !shuttingDown else { return }
                await refreshAfterStreamReady(showLoading: lastResponses == nil, forceTokenActivity: true)
                guard generation == runtimeGeneration, !shuttingDown else { return }
                await deliverPendingActive(client: client, generation: generation)
            } catch {
                guard generation == runtimeGeneration, !shuttingDown else { return }
                await emitRefreshFailure(error)
            }
            return
        }
        do {
            let needsFullResync = await streamController.requiresFullResyncOnWake()
            suppressNextStreamReadyRefresh = true
            try await streamController.resumeAfterWake(sendLifecycle: sendLifecycleToHelper)
            guard generation == runtimeGeneration, !shuttingDown else { return }
            try await streamController.waitUntilReady()
            guard generation == runtimeGeneration, !shuttingDown else { return }
            sleepLifecycleDelivered = false
            await refreshAfterStreamReady(
                showLoading: lastResponses == nil,
                forceTokenActivity: needsFullResync
            )
            guard generation == runtimeGeneration, !shuttingDown, let client else { return }
            await deliverPendingActive(client: client, generation: generation)
        } catch {
            guard generation == runtimeGeneration, !shuttingDown else { return }
            suppressNextStreamReadyRefresh = false
            await emitRefreshFailure(error)
        }
    }

    public func retryRecovery() async {
        guard !shuttingDown, let client else {
            await emit(.unavailable(AppNotice(
                code: "core_unavailable",
                messageKey: "app.error.core_unavailable",
                retryable: true
            )))
            return
        }
        let generation = runtimeGeneration
        do {
            let receipt = try await client.migrationRecoveryRetry()
            guard generation == runtimeGeneration, !shuttingDown else { return }
            if RecoveryTransition(receipt) == .restartRequired {
                await emit(.restartRequired)
                return
            }
            let bootstrap = try await client.bootstrap(retryPolicy: .transportDefault)
            guard generation == runtimeGeneration, !shuttingDown else { return }
            switch BootstrapState(bootstrap) {
            case .recovery(let snapshot):
                readyForOverview = false
                await emit(.recovery(snapshot))
            case .normal:
                readyForOverview = true
                _ = try await activateProviderCatalog(client: client, generation: generation)
                if selectedProvider != nil {
                    requestInitialOverviewRefresh()
                }
                if systemIsSleeping {
                    await suspendWithoutStream(client: client, generation: generation)
                    return
                }
                let streamOutcome = try await startInvalidationStream(
                    client: client,
                    generation: generation
                )
                guard streamOutcome == .ready, !systemIsSleeping else { return }
                guard generation == runtimeGeneration, !shuttingDown else { return }
                await drainInitialOverviewRefresh(showLoading: true)
                guard generation == runtimeGeneration, !shuttingDown else { return }
                if systemIsSleeping {
                    await suspendWithoutStream(client: client, generation: generation)
                    return
                }
                await deliverPendingActive(client: client, generation: generation)
            case .unsupported: throw AppRuntimeError.invalidBootstrap
            }
        } catch {
            guard generation == runtimeGeneration, !shuttingDown else { return }
            await emitRefreshFailure(error)
        }
    }

    public func restart() async {
        guard !startInFlight, !shuttingDown else { return }
        restartBudget.reset()
        runtimeGeneration &+= 1
        _ = await stopCurrentCore(reason: "client_restart")
        await start()
    }

    public func shutdown(
        reason: AppShutdownReason = .applicationExit
    ) async -> ShutdownOutcome {
        guard !shuttingDown else { return .uncertain }
        shuttingDown = true
        runtimeGeneration &+= 1
        readyForOverview = false
        activeRefreshPending = false
        sleepTransitionInFlight = false
        wakeAfterSleepPending = false
        sleepLifecycleDelivered = false
        refreshGeneration &+= 1
        refreshAdmissionGeneration = nil
        invalidationRefreshPending = false
        overviewDirty = false
        overviewDirtyOnlyIndex = false
        cancelPendingInvalidations()
        abandonRefreshTask()
        cancelAccountRefresh()
        await emit(.shuttingDown)
        let outcome = await stopCurrentCore(reason: reason.coreValue)
        shuttingDown = false
        await emit(.stopped)
        return outcome
    }

    private static func tokenActivityDayKey(
        now: Date,
        timeZone: TimeZone = .current
    ) -> String {
        let dateText = FormatterPool.shared.formatDate(
            now,
            format: "yyyy-MM-dd",
            locale: Locale(identifier: "en_US_POSIX"),
            timeZone: timeZone
        )
        return "\(timeZone.identifier)|\(dateText)"
    }

    private func refresh(
        showLoading: Bool,
        reuseAccountOnIndex: Bool = false,
        forceTokenActivity: Bool = false
    ) async {
        guard readyForOverview, !systemIsSleeping, !shuttingDown, let client else { return }
        guard let provider = selectedProvider else { return }
        if let refreshTask {
            _ = try? await refreshTask.value
            return
        }
        guard refreshAdmissionGeneration == nil else { return }
        if !(reuseAccountOnIndex && accountRefreshTask != nil) {
            cancelAccountRefresh()
        }
        overviewDirty = false
        overviewDirtyOnlyIndex = false
        refreshGeneration &+= 1
        let generation = refreshGeneration
        let admittedRuntimeGeneration = runtimeGeneration
        refreshAdmissionGeneration = generation
        if showLoading || lastResponses == nil { await emit(.loadingOverview) }
        guard refreshAdmissionGeneration == generation,
              generation == refreshGeneration,
              admittedRuntimeGeneration == runtimeGeneration,
              readyForOverview,
              !systemIsSleeping,
              !shuttingDown,
              self.client != nil
        else {
            if refreshAdmissionGeneration == generation {
                refreshAdmissionGeneration = nil
            }
            return
        }
        let now = nowProvider()
        let requests = OverviewRequestSet.make(provider: provider, now: now)
        let requestedRange = overviewRange
        let previousAccount = lastResponses?.account
        let previousQuotaKey = lastResponses?.codexAccountContextKey
        let currentDayKey = Self.tokenActivityDayKey(now: now)
        let cachedTokenActivity: Codexpulse_Core_V1_UsageCostResponse? = {
            guard !forceTokenActivity,
                  let cached = tokenActivityCache[provider],
                  cached.dayKey == currentDayKey,
                  cached.response.meta.status != "unavailable"
            else { return nil }
            return cached.response
        }()
        if initialOverviewRefreshState == .pending {
            initialOverviewRefreshState = .inFlight
        }
		let task = Task<OverviewResponses, any Error> {
			let quotaResult = await captureOverviewSection {
				return try await client.quotaCurrent(requests.quota, retryPolicy: .transportDefault)
			}
            let quotaResponse: Codexpulse_Core_V1_QuotaCurrentResponse
            switch quotaResult {
            case .value(let response): quotaResponse = response
            case .failure: quotaResponse = unavailableQuota(at: now, provider: provider)
            }
            let quotaNow = quotaResponse.current.evaluatedAtMs > 0
                ? Date(timeIntervalSince1970: TimeInterval(quotaResponse.current.evaluatedAtMs) / 1_000)
                : now
			let rangeNow = [.quotaWeek, .quotaMonth].contains(requestedRange) ? quotaNow : now
            let range = OverviewRequestSet.resolveRange(
                requestedRange, quota: quotaResponse, now: rangeNow)
            let weeklyProjectRange = OverviewRequestSet.resolveRange(
                .quotaWeek, quota: quotaResponse, now: quotaNow)
			let content = OverviewRequestSet.content(range: range, provider: provider)
            let sharesWeeklyUsage = !weeklyProjectRange.fellBackFromQuotaWeek
                && range.startAtMS == weeklyProjectRange.startAtMS
                && range.endAtMS == weeklyProjectRange.endAtMS
                && range.timeZone == weeklyProjectRange.timeZone
                && range.granularity == weeklyProjectRange.granularity
			let weeklyUsageRequest = sharesWeeklyUsage || provider == .cursor || provider == .agy
				? nil
				: OverviewRequestSet.weeklyUsageRequest(quota: quotaResponse, provider: provider)
			let weeklyProjectRequest = OverviewRequestSet.weeklyProjectRanking(
				range: weeklyProjectRange, provider: provider)
			let tokenActivityRequest = OverviewRequestSet.tokenActivityRequest(
                provider: provider,
                now: now
            )
			let todayRange = OverviewRequestSet.resolveRange(.today, quota: quotaResponse, now: rangeNow)
			let todayContent = OverviewRequestSet.content(range: todayRange, provider: provider)
			async let quotaPaceResult = captureOverviewSection {
				return try await client.quotaPace(
                    requests.quotaPace, retryPolicy: .transportDefault)
            }
            async let usageResult = captureOverviewSection {
                try await client.usageCost(content.usage, retryPolicy: .transportDefault)
            }
            async let sessionResult = captureOverviewSection {
                try await client.listSessions(content.sessions, retryPolicy: .transportDefault)
            }
            async let projectResult = captureOverviewSection {
                try await client.listProjects(content.projects, retryPolicy: .transportDefault)
            }
            async let weeklyProjectResult = captureOverviewSection {
                guard let weeklyProjectRequest else {
                    return unavailableProjects(provider: provider)
                }
                return try await client.listProjects(
                    weeklyProjectRequest, retryPolicy: .transportDefault)
            }
            async let weeklyUsageResult = captureOverviewSection {
                guard let weeklyUsageRequest else {
                    return unavailableUsage(provider: provider)
                }
                return try await client.usageCost(
                    weeklyUsageRequest, retryPolicy: .transportDefault)
            }
            async let healthResult = captureOverviewSection {
                try await client.healthProjection(retryPolicy: .transportDefault)
            }
            async let tokenActivityResult: OverviewSectionResult<Codexpulse_Core_V1_UsageCostResponse> = {
                if let cachedTokenActivity {
                    return .value(cachedTokenActivity)
                }
                return await captureOverviewSection {
                    try await client.usageCost(
                        tokenActivityRequest, retryPolicy: .transportDefault)
                }
            }()
            async let invocationUsageResult = captureOverviewSection {
				guard provider.supportsInvocationStatistics else {
					return unavailableInvocationUsage(
						for: content.invocationUsage,
						provider: provider
					)
				}
				return try await client.invocationUsage(
                    content.invocationUsage, retryPolicy: .transportDefault)
            }
			async let todayUsageResult = captureOverviewSection {
				guard provider == .cursor || provider == .dsh || provider == .agy else {
					return unavailableUsage(for: todayContent.usage, provider: provider)
				}
				return try await client.usageCost(
					todayContent.usage, retryPolicy: .transportDefault)
			}
			async let todayInvocationResult = captureOverviewSection {
				guard (provider == .cursor || provider == .dsh), provider.supportsInvocationStatistics else {
					return unavailableInvocationUsage(
						for: todayContent.invocationUsage, provider: provider)
				}
				return try await client.invocationUsage(
					todayContent.invocationUsage, retryPolicy: .transportDefault)
			}
            let sectionResults = await (
                quotaPaceResult,
                usageResult, sessionResult, projectResult, weeklyProjectResult,
                weeklyUsageResult, healthResult, tokenActivityResult, invocationUsageResult)
			let cursorTodayResults = await (todayUsageResult, todayInvocationResult)
			let mandatoryNotices = [
				provider == .codex ? quotaResult.notice : nil,
                sectionResults.1.notice,
                sectionResults.2.notice,
                sectionResults.3.notice,
                sectionResults.6.notice,
            ].compactMap { $0 }
            guard mandatoryNotices.count < 5 else { throw AppRuntimeError.unavailable }
            let notices = mandatoryNotices

            let usageResponse: Codexpulse_Core_V1_UsageCostResponse
            switch sectionResults.1 {
            case .value(let response): usageResponse = response
            case .failure: usageResponse = unavailableUsage(provider: provider)
            }
            let sessionResponse: Codexpulse_Core_V1_SessionListResponse
            switch sectionResults.2 {
            case .value(let response): sessionResponse = response
            case .failure: sessionResponse = unavailableSessions(provider: provider)
            }
            let projectResponse: Codexpulse_Core_V1_ProjectListResponse
            switch sectionResults.3 {
            case .value(let response): projectResponse = response
            case .failure: projectResponse = unavailableProjects(provider: provider)
            }
            let weeklyProjectResponse: Codexpulse_Core_V1_ProjectListResponse
            switch sectionResults.4 {
            case .value(let response): weeklyProjectResponse = response
            case .failure: weeklyProjectResponse = unavailableProjects(provider: provider)
            }
            let weeklyUsageResponse: Codexpulse_Core_V1_UsageCostResponse
			if sharesWeeklyUsage || provider == .cursor || provider == .agy {
                weeklyUsageResponse = usageResponse
            } else {
                switch sectionResults.5 {
                case .value(let response): weeklyUsageResponse = response
                case .failure: weeklyUsageResponse = unavailableUsage(provider: provider)
                }
            }
            let healthResponse: Codexpulse_Core_V1_HealthProjectionResponse
            switch sectionResults.6 {
            case .value(let response): healthResponse = response
            case .failure: healthResponse = unavailableHealth()
            }
            let tokenActivityResponse: Codexpulse_Core_V1_UsageCostResponse
            switch sectionResults.7 {
            case .value(let response): tokenActivityResponse = response
            case .failure:
                tokenActivityResponse = unavailableUsage(
                    for: tokenActivityRequest,
                    provider: provider
                )
            }
            let quotaPaceResponse: Codexpulse_Core_V1_QuotaPaceResponse
            switch sectionResults.0 {
            case .value(let response): quotaPaceResponse = response
            case .failure: quotaPaceResponse = unavailableQuotaPace(at: quotaNow, provider: provider)
            }
            let invocationUsageResponse: Codexpulse_Core_V1_InvocationUsageResponse
            switch sectionResults.8 {
            case .value(let response): invocationUsageResponse = response
            case .failure:
                invocationUsageResponse = unavailableInvocationUsage(
                    for: content.invocationUsage,
                    provider: provider
                )
            }
			let todayUsageResponse: Codexpulse_Core_V1_UsageCostResponse
			switch cursorTodayResults.0 {
			case .value(let response): todayUsageResponse = response
			case .failure:
				todayUsageResponse = unavailableUsage(
					for: todayContent.usage,
					provider: provider
				)
			}
			let todayInvocationResponse: Codexpulse_Core_V1_InvocationUsageResponse
			switch cursorTodayResults.1 {
			case .value(let response): todayInvocationResponse = response
			case .failure:
				todayInvocationResponse = unavailableInvocationUsage(
					for: todayContent.invocationUsage,
					provider: provider
				)
			}
            let assembledAccount = CodexAccountContext.reusableAccount(
                provider: provider,
                quota: quotaResponse,
                previousAccount: previousAccount
            )
			return OverviewResponses(
				provider: provider,
                usage: usageResponse,
                quota: quotaResponse,
                quotaPace: quotaPaceResponse,
                account: assembledAccount,
                sessions: sessionResponse,
                projects: projectResponse,
                health: healthResponse,
                rangeResolution: range,
				todayUsage: todayUsageResponse,
                weeklyUsage: weeklyUsageResponse,
                tokenActivityUsage: tokenActivityResponse,
                invocationUsage: invocationUsageResponse,
				todayInvocationUsage: todayInvocationResponse,
                weeklyProjects: weeklyProjectResponse,
                weeklyProjectRange: weeklyProjectRange,
                additionalNotices: notices
            )
        }
        refreshTask = task
        refreshTaskGeneration = generation
        refreshAdmissionGeneration = nil
        do {
			var responses = try await task.value
			if reuseAccountOnIndex, provider == .codex, responses.account == nil,
				let currentAccount = lastResponses?.account,
				let reused = CodexAccountContext.reusableAccount(
					provider: provider, quota: responses.quota, previousAccount: currentAccount
				)
			{
				responses = responses.replacingAccount(reused)
			}
			guard generation == refreshGeneration, refreshTaskGeneration == generation, !shuttingDown,
				responses.provider == selectedProvider,
				responses.usage.providerContext.effectiveProvider == selectedProvider?.rawValue,
				responses.sessions.providerContext.effectiveProvider == selectedProvider?.rawValue,
				responses.projects.providerContext.effectiveProvider == selectedProvider?.rawValue,
				responses.invocationUsage.providerContext.effectiveProvider == selectedProvider?.rawValue,
				responses.todayUsage.providerContext.effectiveProvider == selectedProvider?.rawValue,
				responses.todayInvocationUsage.providerContext.effectiveProvider == selectedProvider?.rawValue,
				responses.quota.providerContext.effectiveProvider == selectedProvider?.rawValue,
				responses.quotaPace.providerContext.effectiveProvider == selectedProvider?.rawValue
			else { throw AppRuntimeError.providerMismatch }
            clearOwnedRefreshTask(generation)
            if cachedTokenActivity == nil,
               responses.tokenActivityUsage.meta.status != "unavailable"
            {
                tokenActivityCache[provider] = CachedTokenActivity(
                    dayKey: currentDayKey,
                    response: responses.tokenActivityUsage
                )
            }
            await publishOverview(responses)
            completeInitialOverviewRefreshIfNeeded()
            await drainPendingInvalidationRefresh()
            guard generation == refreshGeneration, !shuttingDown else { return }
            // Account data is optional and has its own bounded RPC/task lifecycle,
            // so it cannot delay the primary Overview publication above.
            let quotaKey = responses.codexAccountContextKey
            let reusedAccount = responses.account?.hasAccount == true
                && quotaKey != nil && CodexAccountContext.key(fromAccount: responses.account) == quotaKey
            // An index update can carry a new binding without an account notification.
            // Keep the existing read for the same binding, but replace a read for an old binding.
            let needsIndexAccount = quotaKey != nil && !reusedAccount
                && (accountRefreshTask == nil || quotaKey != previousQuotaKey)
            if !reuseAccountOnIndex || provider != .codex || needsIndexAccount {
				startAccountRefresh(
					client: client,
					provider: provider,
					runtimeGeneration: runtimeGeneration,
					overviewGeneration: generation
				)
			}
        } catch is CancellationError {
            if generation != refreshGeneration {
                clearOwnedRefreshTask(generation)
                await drainPendingInvalidationRefresh()
                return
            }
            clearOwnedRefreshTask(generation)
            restorePendingInitialOverviewAfterCancellation()
            await emit(.cancelled)
            await drainPendingInvalidationRefresh()
        } catch {
            if generation != refreshGeneration {
                clearOwnedRefreshTask(generation)
                await drainPendingInvalidationRefresh()
                return
            }
            clearOwnedRefreshTask(generation)
            await emitRefreshFailure(error)
            completeInitialOverviewRefreshIfNeeded()
            await drainPendingInvalidationRefresh()
        }
    }

    private func startAccountRefresh(
        client: any AppCoreServing,
		provider: AgentProvider,
        runtimeGeneration: UInt64,
        overviewGeneration: UInt64
    ) {
        guard !shuttingDown, readyForOverview,
              runtimeGeneration == self.runtimeGeneration,
              overviewGeneration == refreshGeneration
        else { return }
        cancelAccountRefresh()
        let generation = accountRefreshGeneration
        accountRefreshTask = Task { [weak self] in
            do {
				let request = Self.makeAccountSnapshotRequest(provider: provider)
				let response = try await client.accountSnapshot(request, retryPolicy: .none)
                try Task.checkCancellation()
                await self?.finishAccountRefresh(
                    response,
                    generation: generation,
                    runtimeGeneration: runtimeGeneration
                )
            } catch {
                await self?.finishAccountRefresh(
                    nil,
                    generation: generation,
                    runtimeGeneration: runtimeGeneration
                )
            }
        }
    }

    private func finishAccountRefresh(
        _ response: Codexpulse_Core_V1_AccountSnapshotResponse?,
        generation: UInt64,
        runtimeGeneration: UInt64
    ) async {
        guard generation == accountRefreshGeneration,
              runtimeGeneration == self.runtimeGeneration,
              !shuttingDown,
              readyForOverview,
			  lastResponses?.provider == selectedProvider
        else { return }
        accountRefreshTask = nil
        guard let response, let responses = lastResponses else { return }
        let mixed = responses.replacingAccount(response)
        await publishOverview(mixed)
        if refreshTask == nil { await drainPendingInvalidationRefresh() }
    }

    private func cancelAccountRefresh() {
        accountRefreshGeneration &+= 1
        accountRefreshTask?.cancel()
        accountRefreshTask = nil
    }

    private func abandonRefreshTask() {
        refreshTask?.cancel()
        refreshTask = nil
        refreshTaskGeneration = nil
    }

    private func clearOwnedRefreshTask(_ generation: UInt64) {
        guard refreshTaskGeneration == generation else { return }
        refreshTask = nil
        refreshTaskGeneration = nil
    }

    private func publishOverview(_ responses: OverviewResponses) async {
        let validated = CodexAccountContext.validatePublishedOverview(responses)
        let quotaKey = validated.responses.codexAccountContextKey
        if validated.needsConsistencyRefresh {
            if !didScheduleConsistencyRefresh || scheduledConsistencyQuotaKey != quotaKey {
                didScheduleConsistencyRefresh = true
                scheduledConsistencyQuotaKey = quotaKey
                markInvalidationRefreshPending()
            }
        } else if responses.account?.hasAccount == true || scheduledConsistencyQuotaKey != quotaKey {
            // Publishing quota before its asynchronous account read is not a successful reconciliation.
            didScheduleConsistencyRefresh = false
            scheduledConsistencyQuotaKey = nil
        }
        lastResponses = validated.responses
        lastOverviewContext[validated.responses.provider] = validated.responses.codexAccountContextKey
        let requestedRange = validated.responses.rangeResolution?.requestedPreset ?? overviewRange
        overviewCache[overviewCacheKey(
            provider: validated.responses.provider,
            range: requestedRange
        )] = validated.responses
        let presentation = OverviewPresentation(validated.responses)
        let snapshot = OverviewSnapshot(
            responses: validated.responses,
            presentation: presentation
        )
        lastSnapshot = snapshot
        if presentation.isPartial {
            await emit(.partial(snapshot, presentation.notices))
        } else {
            await emit(.normal(snapshot))
        }
    }

    private func overviewCacheKey(
        provider: AgentProvider,
        range: DateRangePreset
    ) -> OverviewCacheKey {
        OverviewCacheKey(
            provider: provider,
            range: range,
            accountContext: lastOverviewContext[provider] ?? nil
        )
    }

    private func startInvalidationStream(
        client: any AppCoreServing,
        generation: UInt64
    ) async throws -> InvalidationStreamStartOutcome {
        guard streamController == nil, generation == runtimeGeneration else { return .ready }
        let runtime = self
        streamHasReachedReady = false
        suppressNextStreamReadyRefresh = false
        let controller = InvalidationStreamController(
            domains: [
                "index", "quota", "quota_codex", "quota_cursor", "quota_grok", "quota_agy",
                "account", "health", "settings",
            ],
            consumeInvalidations: { domains, afterSequence, onReady, onEvent in
                try await client.consumeInvalidations(
                    domains: domains,
                    afterSequence: afterSequence,
                    onReady: onReady,
                    onEvent: onEvent
                )
            },
            notifyLifecycle: { event in
                _ = try await client.notifyLifecycle(event)
            },
            onReady: {
                await runtime.handleInvalidationStreamReady(generation: generation)
            },
            onTerminalFailure: {
                await runtime.handleRuntimeFailure(
                    generation: generation,
                    streamIsAlreadyTerminal: true,
                    code: "invalidation_stream_failed"
                )
            },
            onEvent: { event in await runtime.enqueueInvalidation(domain: event.domain) }
        )
        streamController = controller
        await controller.start()
        do {
            try await controller.waitUntilReady()
            return .ready
        } catch InvalidationStreamError.suspendedForSleep {
            guard generation == runtimeGeneration,
                  systemIsSleeping,
                  streamController != nil
            else {
                if generation == runtimeGeneration, streamController != nil {
                    streamController = nil
                    streamHasReachedReady = false
                    suppressNextStreamReadyRefresh = false
                    await controller.stop()
                }
                throw InvalidationStreamError.suspendedForSleep
            }
            return .sleeping
        } catch {
            if generation == runtimeGeneration, streamController != nil {
                streamController = nil
                streamHasReachedReady = false
                suppressNextStreamReadyRefresh = false
                await controller.stop()
            }
            throw error
        }
    }

    private func handleInvalidationStreamReady(generation: UInt64) async {
        guard generation == runtimeGeneration, streamController != nil, !shuttingDown else { return }
        let isReconnect = streamHasReachedReady
        streamHasReachedReady = true
        if suppressNextStreamReadyRefresh {
            suppressNextStreamReadyRefresh = false
            return
        }
        guard isReconnect, readyForOverview, !systemIsSleeping, client != nil else { return }
        switch initialOverviewRefreshState {
        case .idle, .pending:
            requestInitialOverviewRefresh()
            return
        case .inFlight:
            markInvalidationRefreshPending()
            return
        case .completed:
            break
        }
        if refreshTask != nil {
            markInvalidationRefreshPending()
            return
        }
        await refresh(showLoading: false, forceTokenActivity: false)
    }

    private static func quotaInvalidationDomain(for provider: AgentProvider) -> String? {
        switch provider {
        case .codex: "quota_codex"
        case .cursor: "quota_cursor"
        case .grok: "quota_grok"
        case .agy: "quota_agy"
        case .dsh: nil
        }
    }

    private func enqueueInvalidation(domain: String) async {
        guard !shuttingDown, readyForOverview, client != nil else { return }
        if domain == "settings" { settingsInvalidationRevision &+= 1 }
        if domain == "account" {
            cancelAccountRefresh()
            overviewCache = overviewCache.filter { $0.key.provider != .codex }
            tokenActivityCache.removeValue(forKey: .codex)
            lastOverviewContext[.codex] = nil
            didScheduleConsistencyRefresh = false
            scheduledConsistencyQuotaKey = nil
            if lastResponses?.provider == .codex {
                lastResponses = lastResponses?.replacingAccount(nil)
                lastSnapshot = nil
            }
            if selectedProvider == .codex {
                refreshGeneration &+= 1
                refreshAdmissionGeneration = nil
                if let refreshTask {
                    refreshTask.cancel()
                    markInvalidationRefreshPending()
                }
            }
            await accountInvalidationSink()
        }
        pendingInvalidationDomains.insert(domain)
        if invalidationDebounceInterval <= .zero {
            let generation = runtimeGeneration
            let domains = drainPendingInvalidationDomains()
            guard !domains.isEmpty else { return }
            await handleInvalidationBatch(domains: domains, generation: generation)
            return
        }
        guard invalidationDebounceTask == nil else { return }
        let generation = runtimeGeneration
        let interval = invalidationDebounceInterval
        invalidationDebounceTask = Task { [weak self] in
            try? await Task.sleep(for: interval)
            guard !Task.isCancelled else { return }
            await self?.flushPendingInvalidations(generation: generation)
        }
    }

    private func flushPendingInvalidations(generation: UInt64) async {
        invalidationDebounceTask = nil
        guard generation == runtimeGeneration, !shuttingDown else {
            pendingInvalidationDomains.removeAll()
            return
        }
        let domains = drainPendingInvalidationDomains()
        guard !domains.isEmpty else { return }
        await handleInvalidationBatch(domains: domains, generation: generation)
    }

    private func drainPendingInvalidationDomains() -> Set<String> {
        let domains = pendingInvalidationDomains
        pendingInvalidationDomains.removeAll()
        return domains
    }

    private func cancelPendingInvalidations() {
        settingsInvalidationRevision &+= 1
        invalidationDebounceTask?.cancel()
        invalidationDebounceTask = nil
        pendingInvalidationDomains.removeAll()
    }

    private func notifyInvalidationSinks(domains: Set<String>) async {
        if let invalidationBatchSink {
            await invalidationBatchSink(domains)
            return
        }
        for domain in domains.sorted() {
            await invalidationSink(domain)
        }
    }

    private func handleInvalidationBatch(domains: Set<String>, generation: UInt64) async {
        guard generation == runtimeGeneration, !shuttingDown, !domains.isEmpty else { return }
        guard domains.contains("settings"), let client else {
            await applyInvalidationBatch(domains, generation: generation)
            return
        }

        let revision = settingsInvalidationRevision
        var remaining = domains
        for attempt in 1...2 {
            let previousSelection = selectedProvider
            do {
                let rangeChanged = try await activateProviderCatalog(
                    client: client, generation: generation, settingsRevision: revision
                )
                let selectionChanged = selectedProvider != nil && (selectedProvider != previousSelection || rangeChanged)
                await applyInvalidationBatch(remaining, generation: generation, settingsChangedSelection: selectionChanged)
                return
            } catch {
                // Deliver unrelated changes even if catalog settings are temporarily unreadable.
                guard attempt == 1 else { return }
                remaining.remove("settings")
                await applyInvalidationBatch(remaining, generation: generation)
                remaining = ["settings"]
                try? await Task.sleep(for: invalidationDebounceInterval)
                guard generation == runtimeGeneration, revision == settingsInvalidationRevision,
                      !shuttingDown, !systemIsSleeping, !Task.isCancelled else { return }
            }
        }
    }

    private func applyInvalidationBatch(
        _ domains: Set<String>, generation: UInt64, settingsChangedSelection: Bool = false
    ) async {
        guard !domains.isEmpty, generation == runtimeGeneration, !shuttingDown else { return }
        await notifyInvalidationSinks(domains: domains)
        guard !systemIsSleeping, generation == runtimeGeneration, !shuttingDown, readyForOverview else {
            return
        }

        let hasAccount = domains.contains("account") && selectedProvider == .codex
        let hasIndex = domains.contains("index")
        let hasHealth = domains.contains("health")
        let hasGenericQuota = domains.contains("quota")
        let matchingQuotaDomain = selectedProvider.flatMap(Self.quotaInvalidationDomain(for:))
        let hasProviderQuota = matchingQuotaDomain.map { domains.contains($0) } ?? false
        let hasQuota = hasGenericQuota || hasProviderQuota
        guard hasAccount || hasIndex || hasHealth || hasQuota || settingsChangedSelection else {
            return
        }

        let onlyIndex = hasIndex && !hasAccount && !hasQuota && !hasHealth && !settingsChangedSelection
        if lastResponses != nil,
           !mainWindowVisible || !activeFeatureIsOverview,
           !hasAccount,
           !settingsChangedSelection,
           !hasQuota,
           hasIndex || hasHealth
        {
            overviewDirtyOnlyIndex = overviewDirty
                ? (overviewDirtyOnlyIndex && onlyIndex)
                : onlyIndex
            overviewDirty = true
            return
        }

        if settingsChangedSelection, !hasIndex, !hasAccount, !hasQuota, !hasHealth {
            if refreshTask != nil {
                markInvalidationRefreshPending()
                return
            }
            await refresh(showLoading: lastResponses == nil, forceTokenActivity: false)
            return
        }

        if refreshTask != nil {
            markInvalidationRefreshPending(reuseAccountOnIndex: onlyIndex)
            return
        }

        if hasHealth, !hasIndex, !hasAccount, !hasQuota, !settingsChangedSelection, lastResponses != nil {
            await refreshOverviewHealth()
            return
        }

        if hasProviderQuota, !hasGenericQuota, !hasIndex, !hasAccount, !hasHealth, !settingsChangedSelection,
           lastResponses != nil,
           overviewRange != .quotaWeek, overviewRange != .quotaMonth
        {
            await refreshOverviewQuota()
            return
        }

        await refresh(
            showLoading: false,
            reuseAccountOnIndex: onlyIndex,
            forceTokenActivity: false
        )
    }

    private func flushDeferredOverviewIfNeeded() async {
        guard overviewDirty,
              mainWindowVisible,
              activeFeatureIsOverview,
              readyForOverview,
              !systemIsSleeping,
              !shuttingDown,
              client != nil
        else { return }
        let reuseAccountOnIndex = overviewDirtyOnlyIndex
        overviewDirty = false
        overviewDirtyOnlyIndex = false
        if refreshTask != nil {
            markInvalidationRefreshPending(reuseAccountOnIndex: reuseAccountOnIndex)
            return
        }
        await refresh(
            showLoading: false,
            reuseAccountOnIndex: reuseAccountOnIndex,
            forceTokenActivity: false
        )
    }

    private func refreshOverviewQuota() async {
        guard readyForOverview, !shuttingDown, let client,
              let provider = selectedProvider, let responses = lastResponses
        else { return }
        let admittedRuntime = runtimeGeneration
        let admittedRefresh = refreshGeneration
        let requests = OverviewRequestSet.make(provider: provider)
        async let quotaResult = captureOverviewSection {
            try await client.quotaCurrent(requests.quota, retryPolicy: .transportDefault)
        }
        async let paceResult = captureOverviewSection {
            try await client.quotaPace(requests.quotaPace, retryPolicy: .transportDefault)
        }
        let (quota, pace) = await (quotaResult, paceResult)
        guard admittedRuntime == runtimeGeneration,
              admittedRefresh == refreshGeneration,
              !systemIsSleeping, !shuttingDown, selectedProvider == provider
        else { return }
        guard case .value(let quotaResponse) = quota,
              case .value(let paceResponse) = pace,
              quotaResponse.providerContext.effectiveProvider == provider.rawValue,
              paceResponse.providerContext.effectiveProvider == provider.rawValue
        else {
            if let notice = quota.notice ?? pace.notice { await emitRefreshFailure(notice) }
            return
        }
        let currentResponses = lastResponses ?? responses
        await publishOverview(currentResponses.replacingQuota(quotaResponse, pace: paceResponse))
        if provider == .codex {
            startAccountRefresh(
                client: client, provider: provider,
                runtimeGeneration: runtimeGeneration,
                overviewGeneration: refreshGeneration
            )
        }
        await drainPendingInvalidationRefresh()
    }

    // Health/job notifications do not change usage, project rankings or the annual activity.
    private func refreshOverviewHealth() async {
        guard readyForOverview, !shuttingDown, let client else { return }
        let admittedRuntime = runtimeGeneration
        let admittedRefresh = refreshGeneration
        let result = await captureOverviewSection {
            try await client.healthProjection(retryPolicy: .transportDefault)
        }
        guard admittedRuntime == runtimeGeneration,
              admittedRefresh == refreshGeneration,
              !systemIsSleeping, !shuttingDown,
              let responses = lastResponses
        else { return }
        let health: Codexpulse_Core_V1_HealthProjectionResponse
        switch result {
        case .value(let response): health = response
        case .failure: health = unavailableHealth()
        }
        guard health != responses.health else { return }
        await publishOverview(responses.replacingHealth(health))
    }

    private func drainPendingInvalidationRefresh() async {
        guard invalidationRefreshPending else { return }
        let reuseAccountOnIndex = invalidationRefreshPendingOnlyIndex
        invalidationRefreshPending = false
        invalidationRefreshPendingOnlyIndex = false
        guard readyForOverview, !systemIsSleeping, !shuttingDown, client != nil else { return }
        await refresh(showLoading: false, reuseAccountOnIndex: reuseAccountOnIndex)
    }

    private func markInvalidationRefreshPending(reuseAccountOnIndex: Bool = false) {
        invalidationRefreshPendingOnlyIndex = invalidationRefreshPending
            ? invalidationRefreshPendingOnlyIndex && reuseAccountOnIndex
            : reuseAccountOnIndex
        invalidationRefreshPending = true
    }

    private func requestInitialOverviewRefresh() {
        if initialOverviewRefreshState == .idle {
            initialOverviewRefreshState = .pending
        }
    }

    private func refreshAfterStreamReady(
        showLoading: Bool,
        forceTokenActivity: Bool = false
    ) async {
        if initialOverviewRefreshState == .completed {
            await refresh(showLoading: showLoading, forceTokenActivity: forceTokenActivity)
            return
        }
        await drainInitialOverviewRefresh(showLoading: showLoading)
    }

    private func drainInitialOverviewRefresh(showLoading: Bool) async {
        requestInitialOverviewRefresh()
        guard initialOverviewRefreshState == .pending else { return }
        await refresh(showLoading: showLoading, forceTokenActivity: false)
    }

    private func completeInitialOverviewRefreshIfNeeded() {
        guard initialOverviewRefreshState == .inFlight else { return }
        initialOverviewRefreshState = .completed
    }

    private func restorePendingInitialOverviewAfterCancellation() {
        guard initialOverviewRefreshState == .inFlight else { return }
        initialOverviewRefreshState = .pending
    }

    private func finishSleepTransition(generation: UInt64) async {
        guard generation == runtimeGeneration, !shuttingDown else { return }
        sleepTransitionInFlight = false
        guard wakeAfterSleepPending else { return }
        wakeAfterSleepPending = false
        await resumeAfterWakeNow()
    }

    private func notifyActiveAndRefresh(
        client: any AppCoreServing,
        generation: UInt64
    ) async {
        if sendLifecycleToHelper {
            do {
                _ = try await client.notifyLifecycle(.applicationDidBecomeActive)
                guard generation == runtimeGeneration, !shuttingDown, readyForOverview else { return }
            } catch {
                guard generation == runtimeGeneration, !shuttingDown else { return }
                await emitRefreshFailure(error)
                return
            }
        }
        await notifyInvalidationSinks(domains: ["lifecycle"])
        if lastResponses == nil {
            await refresh(showLoading: true, forceTokenActivity: false)
        } else if overviewDirty, mainWindowVisible, activeFeatureIsOverview {
            await flushDeferredOverviewIfNeeded()
        }
    }

    private func deliverPendingActive(
        client: any AppCoreServing,
        generation: UInt64
    ) async {
        guard activeRefreshPending, applicationIsActive, !systemIsSleeping,
              generation == runtimeGeneration, readyForOverview
        else { return }
        activeRefreshPending = false
        await notifyActiveAndRefresh(client: client, generation: generation)
    }

    private func suspendWithoutStream(
        client: any AppCoreServing,
        generation: UInt64
    ) async {
        guard systemIsSleeping, generation == runtimeGeneration, !shuttingDown else { return }
        do {
            if sendLifecycleToHelper, !sleepLifecycleDelivered {
                _ = try await client.notifyLifecycle(.systemWillSleep)
                guard generation == runtimeGeneration, systemIsSleeping, !shuttingDown else { return }
                sleepLifecycleDelivered = true
            }
            await emit(.cancelled)
        } catch {
            guard generation == runtimeGeneration, !shuttingDown else { return }
            await emitRefreshFailure(error)
        }
    }

    private func installHelperProcessMonitor(processID: Int32, generation: UInt64) {
        guard let processMonitorFactory else { return }
        let runtime = self
        helperProcessMonitor?.cancel()
        helperProcessMonitor = processMonitorFactory(processID) {
            Task {
                await runtime.handleRuntimeFailure(
                    generation: generation,
                    streamIsAlreadyTerminal: false,
                    code: "helper_exited"
                )
            }
        }
    }

    private func handleRuntimeFailure(
        generation: UInt64,
        streamIsAlreadyTerminal: Bool,
        code: String
    ) async {
        guard generation == runtimeGeneration, !shuttingDown else { return }
        let exitStatus = code == "helper_exited"
            ? try? await supervisor.waitForExit(timeout: .seconds(1))
            : nil
        guard generation == runtimeGeneration, !shuttingDown else { return }
        Self.helperLogger.error("helper runtime failure code=\(code, privacy: .public) exit_status=\(exitStatus ?? -1)")
        runtimeGeneration &+= 1
        let failureGeneration = runtimeGeneration
        readyForOverview = false
        activeRefreshPending = applicationIsActive
        sleepTransitionInFlight = false
        wakeAfterSleepPending = false
        sleepLifecycleDelivered = false
        streamHasReachedReady = false
        suppressNextStreamReadyRefresh = false
        refreshGeneration &+= 1
        refreshAdmissionGeneration = nil
        invalidationRefreshPending = false
        overviewDirty = false
        overviewDirtyOnlyIndex = false
        initialOverviewRefreshState = .idle
        cancelPendingInvalidations()
        abandonRefreshTask()
        cancelAccountRefresh()
        tokenActivityCache.removeAll()
        helperProcessMonitor?.cancel()
        helperProcessMonitor = nil
        if let streamController {
            self.streamController = nil
            if !streamIsAlreadyTerminal { await streamController.stop() }
        }
        if let client {
            self.client = nil
            Task { await client.closeTransport() }
        }
        await supervisor.stop(mode: .terminate)
        guard failureGeneration == runtimeGeneration, !shuttingDown else { return }
        await emitRefreshFailure(AppNotice(
            code: code,
            messageKey: "app.error.core_unavailable",
            retryable: true,
            detail: exitStatus.map { "本地服务意外退出（状态码 \($0)）" }
        ))
        guard !startInFlight, !systemIsSleeping, restartBudget.consume() else { return }
        if automaticReconnectDelay > .zero {
            try? await Task.sleep(for: automaticReconnectDelay)
        }
        guard failureGeneration == runtimeGeneration, !shuttingDown, !startInFlight else { return }
        await start()
    }

    private func emitRefreshFailure(_ error: any Error) async {
        await emitRefreshFailure(AppNotice.from(error))
    }

    private func emitRefreshFailure(_ notice: AppNotice) async {
        if let lastResponses {
            let snapshot = lastSnapshot ?? OverviewSnapshot(responses: lastResponses)
            await emit(.stale(snapshot, notice))
        } else if notice.code == "cancelled" {
            await emit(.cancelled)
        } else {
            await emit(.unavailable(notice))
        }
    }

    private func stopCurrentCore(reason: String) async -> ShutdownOutcome {
        readyForOverview = false
        sleepTransitionInFlight = false
        wakeAfterSleepPending = false
        sleepLifecycleDelivered = false
        streamHasReachedReady = false
        suppressNextStreamReadyRefresh = false
        helperProcessMonitor?.cancel()
        helperProcessMonitor = nil
        refreshGeneration &+= 1
        refreshAdmissionGeneration = nil
        invalidationRefreshPending = false
        overviewDirty = false
        overviewDirtyOnlyIndex = false
        initialOverviewRefreshState = .idle
        cancelPendingInvalidations()
        abandonRefreshTask()
        cancelAccountRefresh()
        if let streamController {
            await streamController.stop()
            self.streamController = nil
        }
        lastResponses = nil
        lastSnapshot = nil
        overviewCache.removeAll()
        tokenActivityCache.removeAll()

        guard let client else {
            await supervisor.stop(mode: .terminate)
            return .clean
        }
        self.client = nil
        let shutdownResult = await boundedShutdownRequest(client: client, reason: reason)
        if shutdownResult == .accepted {
            do {
                let status = try await supervisor.waitForExit(timeout: .seconds(10))
                Task { await client.closeTransport() }
                return status == 0 ? .clean : .uncertain
            } catch {
                // Fall through to the forced bounded shutdown path.
            }
        }
        Task { await client.closeTransport() }
        await supervisor.stop(mode: .terminate)
        do {
            _ = try await supervisor.waitForExit(timeout: .seconds(1))
            return .forced
        } catch {
            await supervisor.stop(mode: .kill)
            do {
                _ = try await supervisor.waitForExit(timeout: .seconds(1))
                return .forced
            } catch {
                return .uncertain
            }
        }
    }

    private func boundedShutdownRequest(
        client: any AppCoreServing,
        reason: String
    ) async -> ShutdownRequestResult {
        let completion = OneShot<ShutdownRequestResult>()
        let requestTask = Task {
            do {
                try await client.shutdown(reason: reason)
                completion.resolve(.accepted)
            } catch {
                completion.resolve(.failed)
            }
        }
        let timeout = shutdownRequestTimeout
        let timeoutComponents = timeout.components
        let timeoutSeconds = max(
            0,
            Double(timeoutComponents.seconds)
                + Double(timeoutComponents.attoseconds) / 1e18
        )
        DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + timeoutSeconds) {
            completion.resolve(.timedOut)
        }
        let result = await completion.wait()
        requestTask.cancel()
        if result != .timedOut {
            _ = await requestTask.result
        }
        return result
    }

    private func closeFailedStartup() async {
        runtimeGeneration &+= 1
        readyForOverview = false
        sleepTransitionInFlight = false
        wakeAfterSleepPending = false
        sleepLifecycleDelivered = false
        streamHasReachedReady = false
        suppressNextStreamReadyRefresh = false
        helperProcessMonitor?.cancel()
        helperProcessMonitor = nil
        if let client {
            self.client = nil
            Task { await client.closeTransport() }
        }
        if let streamController {
            await streamController.stop()
            self.streamController = nil
        }
        refreshGeneration &+= 1
        refreshAdmissionGeneration = nil
        invalidationRefreshPending = false
        overviewDirty = false
        overviewDirtyOnlyIndex = false
        initialOverviewRefreshState = .idle
        cancelPendingInvalidations()
        abandonRefreshTask()
        cancelAccountRefresh()
        lastSnapshot = nil
        tokenActivityCache.removeAll()
        await supervisor.stop(mode: .terminate)
    }

    private func emit(_ state: CoreConnectionState) async {
        await stateSink(state)
    }
}

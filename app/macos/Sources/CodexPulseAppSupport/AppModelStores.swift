import CodexPulseProtocolGenerated
import Combine
import Foundation

/// A Combine-backed property wrapper that exposes `$property` as an `AnyPublisher`
/// without triggering the enclosing `ObservableObject`'s `objectWillChange`.
@propertyWrapper
@MainActor
public final class IsolatedPublished<Value> {
    private let subject: CurrentValueSubject<Value, Never>

    public init(wrappedValue: Value) {
        self.subject = CurrentValueSubject(wrappedValue)
    }

    public var wrappedValue: Value {
        get { subject.value }
        set { subject.send(newValue) }
    }

    public var projectedValue: AnyPublisher<Value, Never> {
        subject.eraseToAnyPublisher()
    }
}

/// Minimal connection phase needed by the menu bar status item when no cached
/// `OverviewPresentation` is available yet. Decouples the status bar from full
/// main-window `AppViewState` updates.
public enum StatusBarFallbackPhase: Equatable, Sendable {
    case idle
    case loading
    case recovery
    case unavailable
    case ready

    public init(viewState: AppViewState) {
        switch viewState {
        case .loading:
            self = .loading
        case .recovery, .restartRequired:
            self = .recovery
        case .unavailable:
            self = .unavailable
        case .readyWithoutProvider, .overview, .partial, .stale:
            self = .ready
        case .idle, .cancelled, .shuttingDown, .stopped:
            self = .idle
        }
    }
}

@MainActor
public final class StatusOverviewStore: ObservableObject {
    @Published public internal(set) var statusProvider: AgentProvider?
    @Published public internal(set) var statusOverviewState:
        FeatureLoadState<OverviewPresentation> = .idle
    @Published public internal(set) var statusUsageState:
        FeatureLoadState<Codexpulse_Core_V1_UsageCostResponse> = .idle
    @Published public internal(set) var statusInvocationState:
        FeatureLoadState<Codexpulse_Core_V1_InvocationUsageResponse> = .idle
    @Published public internal(set) var fallbackPhase: StatusBarFallbackPhase = .idle

    public init() {}
}

@MainActor
public final class CodexAccountCardStore: ObservableObject {
    @Published public internal(set) var snapshot: Codexpulse_Core_V1_AccountSnapshotResponse?
    @Published public internal(set) var isLoading = false

    public init() {}
}

@MainActor
public final class DashboardFeatureStore: ObservableObject {
    @Published public internal(set) var dashboardRange: DateRangePreset = .today
    @Published public internal(set) var dashboardTrendMode: DashboardTrendMode = .total
    @Published public internal(set) var dashboardSummaryState:
        FeatureLoadState<Codexpulse_Core_V1_DashboardSummaryResponse> = .idle

    public init() {}
}

@MainActor
public final class SessionsProjectsFeatureStore: ObservableObject {
    @Published public var sessionOptions = SessionQueryOptions()
    @Published public internal(set) var sessionsState:
        FeatureLoadState<Codexpulse_Core_V1_SessionListResponse> = .idle
    @Published public internal(set) var sessionDetailState:
        FeatureLoadState<Codexpulse_Core_V1_SessionDetailResponse> = .idle
    @Published public internal(set) var selectedSessionID: String?

    @Published public var projectOptions = ProjectQueryOptions()
    @Published public internal(set) var projectsState:
        FeatureLoadState<Codexpulse_Core_V1_ProjectListResponse> = .idle
    @Published public internal(set) var projectDetailState:
        FeatureLoadState<Codexpulse_Core_V1_ProjectDetailResponse> = .idle
    @Published public internal(set) var selectedProjectKey: String?

    public init() {}
}

@MainActor
public final class QuotaUsageFeatureStore: ObservableObject {
    @Published public var usageRange: DateRangePreset = .sevenDays
    @Published public internal(set) var usageState:
        FeatureLoadState<Codexpulse_Core_V1_UsageCostResponse> = .idle
    @Published public internal(set) var pricingCatalogState:
        FeatureLoadState<Codexpulse_Core_V1_PricingCatalogCurrentResponse> = .idle
    @Published public internal(set) var quotaState:
        FeatureLoadState<Codexpulse_Core_V1_QuotaCurrentResponse> = .idle
    @Published public internal(set) var quotaAccountState:
        FeatureLoadState<Codexpulse_Core_V1_AccountSnapshotResponse> = .idle
    @Published public internal(set) var quotaPaceState:
        FeatureLoadState<Codexpulse_Core_V1_QuotaPaceResponse> = .idle
    @Published public internal(set) var codexAccountQuotasState:
        FeatureLoadState<Codexpulse_Core_V1_CodexAccountQuotasResponse> = .idle
    @Published public internal(set) var codexAccountQuotaClearState: ActionState = .idle
    @Published public internal(set) var quotaRefreshState: ActionState = .idle
    @Published public internal(set) var resetCreditsRefreshState: ActionState = .idle

    public init() {}
}

@MainActor
public final class APISubscriptionsFeatureStore: ObservableObject {
    @Published public internal(set) var apiSubscriptionsState:
        FeatureLoadState<Codexpulse_Core_V1_APISubscriptionsCurrentResponse> = .idle
    @Published public internal(set) var apiCredentialStatus: APISubscriptionCredentialStatus?
    @Published public internal(set) var apiCredentialActionState: ActionState = .idle
    @Published public var deepSeekAPIKeyDraft = ""
    @Published public var openCodeGoAPIKeyDraft = ""

    public init() {}
}

@MainActor
public final class LocalStatusFeatureStore: ObservableObject {
    @Published public var healthOptions = RuntimeQueryOptions(firstField: "active", firstValues: ["true"])
    @Published public internal(set) var runtimeActionState: ActionState = .idle
    @Published public internal(set) var healthProjectionState:
        FeatureLoadState<Codexpulse_Core_V1_HealthProjectionResponse> = .idle
    @Published public internal(set) var dataHealthState:
        FeatureLoadState<Codexpulse_Core_V1_DataHealthResponse> = .idle
    @Published public internal(set) var healthState:
        FeatureLoadState<Codexpulse_Core_V1_HealthListResponse> = .idle
    @Published public internal(set) var healthDetailState:
        FeatureLoadState<Codexpulse_Core_V1_HealthDetailResponse> = .idle
    @Published public internal(set) var selectedHealthEventID: String?

    public init() {}
}

@MainActor
public final class SourcesJobsFeatureStore: ObservableObject {
    @Published public var sourceOptions = RuntimeQueryOptions()
    @Published public internal(set) var sourcesState:
        FeatureLoadState<Codexpulse_Core_V1_SourceListResponse> = .idle
    @Published public internal(set) var sourceDetailState:
        FeatureLoadState<Codexpulse_Core_V1_SourceDetailResponse> = .idle
    @Published public internal(set) var selectedSourceKey: String?

    @Published public var jobOptions = RuntimeQueryOptions()
    @Published public internal(set) var jobsState:
        FeatureLoadState<Codexpulse_Core_V1_JobListResponse> = .idle
    @Published public internal(set) var jobDetailState:
        FeatureLoadState<Codexpulse_Core_V1_JobDetailResponse> = .idle
    @Published public internal(set) var selectedJobID: String?

    public init() {}
}

@MainActor
public final class SettingsFeatureStore: ObservableObject {
    @Published public internal(set) var settingsState:
        FeatureLoadState<Codexpulse_Core_V1_SettingsResponse> = .idle
    @Published public var settingsDraft: SettingsDraft?
    @Published public internal(set) var settingsSaveState: SettingsSaveState = .idle
    @Published public internal(set) var codexSubscriptionAccountsState:
        FeatureLoadState<Codexpulse_Core_V1_CodexSubscriptionAccountsResponse> = .idle
    @Published public internal(set) var codexSubscriptionActionState:
        CodexSubscriptionActionState = .idle

    public init() {}
}

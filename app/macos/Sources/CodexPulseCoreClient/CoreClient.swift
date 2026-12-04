import CodexPulseProtocolGenerated
import GRPCCore
import GRPCNIOTransportHTTP2
import GRPCProtobuf

public enum CoreClientError: Error, Equatable, Sendable {
    case incompatibleContract(expected: String, actual: String)
    case incompatibleTransport(expected: String, actual: String)
    case shutdownRejected
}

public enum LifecycleEvent: String, Sendable {
    case systemWillSleep = "system_will_sleep"
    case systemDidWake = "system_did_wake"
    case applicationDidBecomeActive = "application_did_become_active"
}

public enum CoreClientCallContext {
    @TaskLocal public static var unaryTimeout: Duration?
}

public actor CoreClient {
    public static let defaultUnaryTimeout: Duration = .seconds(30)

    private let grpcClient: GRPCClient<HTTP2ClientTransport.Posix>
    private let service: Codexpulse_Core_V1_CoreService.Client<HTTP2ClientTransport.Posix>
    private let metadata: Metadata
    private let defaultUnaryTimeout: Duration
    private var connectionTask: Task<Void, any Error>?

    public init(
        socketPath: String,
        bearerToken: String,
        defaultUnaryTimeout: Duration = CoreClient.defaultUnaryTimeout
    ) throws {
        let transport = try HTTP2ClientTransport.Posix(
            target: .unixDomainSocket(path: socketPath),
            transportSecurity: .plaintext,
            serviceConfig: CodexPulseTransportContract.clientServiceConfig
        )
        let grpcClient = GRPCClient(transport: transport)
        self.grpcClient = grpcClient
        self.service = Codexpulse_Core_V1_CoreService.Client(wrapping: grpcClient)
        self.metadata = ["authorization": "Bearer \(bearerToken)"]
        self.defaultUnaryTimeout = defaultUnaryTimeout
        self.connectionTask = Task { try await grpcClient.runConnections() }
    }

    public nonisolated static func unaryCallOptions(
        timeout: Duration? = nil,
        defaultTimeout: Duration = CoreClient.defaultUnaryTimeout
    ) -> CallOptions {
        var options = CallOptions.defaults
        options.timeout = timeout ?? CoreClientCallContext.unaryTimeout ?? defaultTimeout
        return options
    }

    private func unaryOptions(timeout: Duration? = nil) -> CallOptions {
        Self.unaryCallOptions(timeout: timeout, defaultTimeout: defaultUnaryTimeout)
    }

    public func handshake(
        clientName: String = "codex-pulse-macos",
        clientVersion: String,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_HandshakeResponse {
        var requestBuilder = Codexpulse_Core_V1_HandshakeRequest()
        requestBuilder.clientName = clientName
        requestBuilder.clientVersion = clientVersion
        requestBuilder.contractVersion = CodexPulseTransportContract.version
        let request = requestBuilder
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        let response = try await retryPolicy.execute {
            try await service.handshake(request, metadata: metadata, options: options)
        }
        try CodexPulseTransportContract.validateHandshake(response)
        return response
    }

    public func bootstrap(
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_BootstrapResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.bootstrap(
                Codexpulse_Core_V1_BootstrapRequest(),
                metadata: metadata,
                options: options
            )
        }
    }

    public func accountSnapshot(
        _ request: Codexpulse_Core_V1_AccountSnapshotRequest,
        retryPolicy: ReadRetryPolicy = .none
    ) async throws -> Codexpulse_Core_V1_AccountSnapshotResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions(timeout: .seconds(5))
        return try await retryPolicy.execute {
            try await service.accountSnapshot(
                request,
                metadata: metadata,
                options: options
            )
        }
    }

    public func listCodexSubscriptionAccounts(
        _ request: Codexpulse_Core_V1_CodexSubscriptionAccountsRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionAccountsResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.listCodexSubscriptionAccounts(
                request,
                metadata: metadata,
                options: options
            )
        }
    }

    public func listCodexAccountQuotas(
        _ request: Codexpulse_Core_V1_CodexAccountQuotasRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_CodexAccountQuotasResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.listCodexAccountQuotas(
                request,
                metadata: metadata,
                options: options
            )
        }
    }

    public func clearCodexAccountQuotaHistory()
        async throws -> Codexpulse_Core_V1_CodexAccountQuotaHistoryClearReceipt
    {
        try await service.clearCodexAccountQuotaHistory(
            Codexpulse_Core_V1_ClearCodexAccountQuotaHistoryRequest(),
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func createCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_CreateCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await service.createCodexSubscriptionAccount(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func updateCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_UpdateCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await service.updateCodexSubscriptionAccount(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func deleteCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_DeleteCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await service.deleteCodexSubscriptionAccount(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func linkCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_LinkCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await service.linkCodexSubscriptionAccount(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func unlinkCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_UnlinkCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await service.unlinkCodexSubscriptionAccount(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func linkLegacyQuotaHistory(
        _ request: Codexpulse_Core_V1_LinkLegacyQuotaHistoryRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await service.linkLegacyQuotaHistory(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func unlinkLegacyQuotaHistory(
        _ request: Codexpulse_Core_V1_UnlinkLegacyQuotaHistoryRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        try await service.unlinkLegacyQuotaHistory(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func usageCost(
        _ request: Codexpulse_Core_V1_UsageCostRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_UsageCostResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.usageCost(request, metadata: metadata, options: options)
        }
    }

    public func dashboardSummary(
        _ request: Codexpulse_Core_V1_DashboardSummaryRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_DashboardSummaryResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.dashboardSummary(request, metadata: metadata, options: options)
        }
    }

    public func invocationUsage(
        _ request: Codexpulse_Core_V1_InvocationUsageRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_InvocationUsageResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.invocationUsage(request, metadata: metadata, options: options)
        }
    }

    public func pricingCatalogCurrent(
        _ request: Codexpulse_Core_V1_PricingCatalogCurrentRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_PricingCatalogCurrentResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.pricingCatalogCurrent(
                request,
                metadata: metadata,
                options: options
            )
        }
    }

    public func quotaCurrent(
        _ request: Codexpulse_Core_V1_QuotaCurrentRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_QuotaCurrentResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.quotaCurrent(request, metadata: metadata, options: options)
        }
    }

    public func apiSubscriptionsCurrent(
        _ request: Codexpulse_Core_V1_APISubscriptionsCurrentRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_APISubscriptionsCurrentResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.apiSubscriptionsCurrent(request, metadata: metadata, options: options)
        }
    }

    public func apiCredentialStatus(
        _ request: Codexpulse_Core_V1_APICredentialStatusRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_APICredentialStatusResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.apiCredentialStatus(request, metadata: metadata, options: options)
        }
    }

    public func updateAPICredential(
        _ request: Codexpulse_Core_V1_UpdateAPICredentialRequest
    ) async throws -> Codexpulse_Core_V1_APICredentialStatusResponse {
        try await service.updateAPICredential(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func quotaPace(
        _ request: Codexpulse_Core_V1_QuotaPaceRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_QuotaPaceResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.quotaPace(request, metadata: metadata, options: options)
        }
    }

    public func requestQuotaRefresh(
        _ request: Codexpulse_Core_V1_QuotaRefreshRequest
    ) async throws -> Codexpulse_Core_V1_QuotaRefreshReceipt {
        try await service.requestQuotaRefresh(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func requestProviderRefresh(
        _ request: Codexpulse_Core_V1_ProviderRefreshRequest
    ) async throws -> Codexpulse_Core_V1_ProviderRefreshReceipt {
        try await service.requestProviderRefresh(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func runRuntimeAction(
        _ request: Codexpulse_Core_V1_RuntimeActionRequest
    ) async throws -> Codexpulse_Core_V1_RuntimeActionReceipt {
        try await service.runRuntimeAction(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func listSessions(
        _ request: Codexpulse_Core_V1_ListSessionsRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_SessionListResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.listSessions(request, metadata: metadata, options: options)
        }
    }

    public func sessionDetail(
        _ request: Codexpulse_Core_V1_SessionDetailRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_SessionDetailResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.sessionDetail(request, metadata: metadata, options: options)
        }
    }

    public func listProjects(
        _ request: Codexpulse_Core_V1_ListProjectsRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_ProjectListResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.listProjects(request, metadata: metadata, options: options)
        }
    }

    public func projectDetail(
        _ request: Codexpulse_Core_V1_ProjectDetailRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_ProjectDetailResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.projectDetail(request, metadata: metadata, options: options)
        }
    }

    public func listSources(
        _ request: Codexpulse_Core_V1_ListSourcesRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_SourceListResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.listSources(request, metadata: metadata, options: options)
        }
    }

    public func source(
        _ request: Codexpulse_Core_V1_SourceRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_SourceDetailResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.source(request, metadata: metadata, options: options)
        }
    }

    public func listJobs(
        _ request: Codexpulse_Core_V1_ListJobsRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_JobListResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.listJobs(request, metadata: metadata, options: options)
        }
    }

    public func job(
        _ request: Codexpulse_Core_V1_JobRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_JobDetailResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.job(request, metadata: metadata, options: options)
        }
    }

    public func listHealth(
        _ request: Codexpulse_Core_V1_ListHealthRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_HealthListResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.listHealth(request, metadata: metadata, options: options)
        }
    }

    public func health(
        _ request: Codexpulse_Core_V1_HealthRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_HealthDetailResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.health(request, metadata: metadata, options: options)
        }
    }

    public func healthProjection(
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_HealthProjectionResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.healthProjection(
                Codexpulse_Core_V1_HealthProjectionRequest(),
                metadata: metadata,
                options: options
            )
        }
    }

    public func dataHealth(
        _ request: Codexpulse_Core_V1_DataHealthRequest,
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_DataHealthResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.dataHealth(request, metadata: metadata, options: options)
        }
    }

    public func reportingStatus(
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_ReportingStatusResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.reportingStatus(
                Codexpulse_Core_V1_Empty(),
                metadata: metadata,
                options: options
            )
        }
    }

    // One-time pairing is deliberately not retried: an interrupted response may
    // have consumed the code. The user can revoke/re-pair through the center.
    public func pairReporting(
        _ request: Codexpulse_Core_V1_PairReportingRequest
    ) async throws -> Codexpulse_Core_V1_ReportingStatusResponse {
        try await service.pairReporting(
            request,
            metadata: metadata,
            options: unaryOptions(timeout: .seconds(20))
        )
    }

    public func configureReporting(
        _ request: Codexpulse_Core_V1_ConfigureReportingRequest
    ) async throws -> Codexpulse_Core_V1_ReportingStatusResponse {
        try await service.configureReporting(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func syncReportingNow() async throws -> Codexpulse_Core_V1_ReportingStatusResponse {
        try await service.syncReportingNow(
            Codexpulse_Core_V1_Empty(),
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func fullSyncReporting() async throws -> Codexpulse_Core_V1_ReportingStatusResponse {
        try await service.fullSyncReporting(
            Codexpulse_Core_V1_Empty(),
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func settings(
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_SettingsResponse {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.settings(
                Codexpulse_Core_V1_SettingsRequest(),
                metadata: metadata,
                options: options
            )
        }
    }

    public func updateSettings(
        _ request: Codexpulse_Core_V1_UpdateSettingsRequest
    ) async throws -> Codexpulse_Core_V1_SettingsUpdateReceipt {
        try await service.updateSettings(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func notifyLifecycle(
        _ event: LifecycleEvent
    ) async throws -> Codexpulse_Core_V1_LifecycleNotificationReceipt {
        var request = Codexpulse_Core_V1_LifecycleNotificationRequest()
        request.event = event.rawValue
        return try await service.notifyLifecycle(
            request,
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func migrationRecoveryState(
        retryPolicy: ReadRetryPolicy = .transportDefault
    ) async throws -> Codexpulse_Core_V1_MigrationRecoverySnapshot {
        let service = service
        let metadata = metadata
        let options = unaryOptions()
        return try await retryPolicy.execute {
            try await service.migrationRecoveryState(
                Codexpulse_Core_V1_MigrationRecoveryStateRequest(),
                metadata: metadata,
                options: options
            )
        }
    }

    public func migrationRecoveryRetry() async throws -> Codexpulse_Core_V1_MigrationRecoveryReceipt {
        try await service.migrationRecoveryRetry(
            Codexpulse_Core_V1_MigrationRecoveryRetryRequest(),
            metadata: metadata,
            options: unaryOptions()
        )
    }

    public func consumeInvalidations(
        domains: [String],
        afterSequence: UInt64 = 0,
        onReady: @Sendable @escaping () async -> Void = {},
        onEvent: @Sendable @escaping (Codexpulse_Core_V1_QueryInvalidationEvent) async throws -> Void
    ) async throws {
        var request = Codexpulse_Core_V1_SubscribeInvalidationsRequest()
        request.domains = domains
        request.afterSequence = afterSequence
        try await service.subscribeInvalidations(request, metadata: metadata) { response in
            await onReady()
            for try await event in response.messages {
                try Task.checkCancellation()
                try await onEvent(event)
            }
        }
    }

    public func shutdown(reason: String = "client_exit") async throws {
        var request = Codexpulse_Core_V1_ShutdownRequest()
        request.reason = reason
        let response = try await service.shutdown(
            request,
            metadata: metadata,
            options: unaryOptions(timeout: .seconds(5))
        )
        guard response.accepted else { throw CoreClientError.shutdownRejected }
        grpcClient.beginGracefulShutdown()
        if let connectionTask {
            _ = try await connectionTask.value
            self.connectionTask = nil
        }
    }

    public func closeTransport() async {
        grpcClient.beginGracefulShutdown()
        if let connectionTask {
            _ = try? await connectionTask.value
            self.connectionTask = nil
        }
    }
}

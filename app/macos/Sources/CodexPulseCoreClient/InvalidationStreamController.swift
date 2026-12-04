import CodexPulseProtocolGenerated
import Foundation

public enum InvalidationStreamError: Error, Equatable, Sendable {
    case invalidContractVersion(String)
    case invalidTransition
    case readinessTimeout
    case suspendedForSleep
}

public enum InvalidationStreamState: Equatable, Sendable {
    case stopped
    case connecting
    case ready
    case suspending
    case sleeping
    case waking
    case reconnecting
    case failed
}

public struct InvalidationStreamMetrics: Equatable, Sendable {
    public var reconnectCount: Int = 0
    public var sequenceGapCount: Int = 0
    public var lastReconnectMilliseconds: Double?

    public init() {}
}

public actor InvalidationStreamController {
    public typealias EventHandler = @Sendable (Codexpulse_Core_V1_QueryInvalidationEvent) async -> Void
    public typealias ReadyHandler = @Sendable () async -> Void
    public typealias StreamConsumer = @Sendable (
        _ domains: [String],
        _ afterSequence: UInt64,
        _ onReady: @Sendable @escaping () async -> Void,
        _ onEvent: @Sendable @escaping (Codexpulse_Core_V1_QueryInvalidationEvent) async throws -> Void
    ) async throws -> Void
    public typealias LifecycleNotifier = @Sendable (_ event: LifecycleEvent) async throws -> Void
    public typealias TerminalFailureHandler = @Sendable () async -> Void

    private let domains: [String]
    private let eventHandler: EventHandler
    private let readyHandler: ReadyHandler
    private let streamConsumer: StreamConsumer
    private let lifecycleNotifier: LifecycleNotifier
    private let terminalFailureHandler: TerminalFailureHandler
    private let maximumReconnectAttempts: Int
    private let stableConnectionDuration: Duration
    private var streamTask: Task<Void, Never>?
    private var stabilityResetTask: Task<Void, Never>?
    private var streamGeneration: UInt64 = 0
    private var readyGeneration: UInt64 = 0
    private var desiredRunning = false
    private var reconnectAttempts = 0
    private var reconnectStartedAt: ContinuousClock.Instant?
    private var lastSequence: UInt64 = 0
    private var needsFullResyncOnWake = false
    private var state: InvalidationStreamState = .stopped
    private var metrics = InvalidationStreamMetrics()

    public init(
        client: CoreClient,
        domains: [String],
        maximumReconnectAttempts: Int = 3,
        stableConnectionDuration: Duration = .seconds(5),
        onReady: @escaping ReadyHandler = {},
        onTerminalFailure: @escaping TerminalFailureHandler = {},
        onEvent: @escaping EventHandler
    ) {
        self.domains = domains
        self.maximumReconnectAttempts = max(0, maximumReconnectAttempts)
        self.stableConnectionDuration = stableConnectionDuration
        self.eventHandler = onEvent
        self.readyHandler = onReady
        self.terminalFailureHandler = onTerminalFailure
        self.streamConsumer = { domains, afterSequence, onReady, onEvent in
            try await client.consumeInvalidations(
                domains: domains,
                afterSequence: afterSequence,
                onReady: onReady,
                onEvent: onEvent
            )
        }
        self.lifecycleNotifier = { event in
            _ = try await client.notifyLifecycle(event)
        }
    }

    public init(
        domains: [String],
        maximumReconnectAttempts: Int = 3,
        stableConnectionDuration: Duration = .seconds(5),
        consumeInvalidations: @escaping StreamConsumer,
        notifyLifecycle: @escaping LifecycleNotifier = { _ in },
        onReady: @escaping ReadyHandler = {},
        onTerminalFailure: @escaping TerminalFailureHandler = {},
        onEvent: @escaping EventHandler
    ) {
        self.domains = domains
        self.maximumReconnectAttempts = max(0, maximumReconnectAttempts)
        self.stableConnectionDuration = stableConnectionDuration
        self.eventHandler = onEvent
        self.readyHandler = onReady
        self.streamConsumer = consumeInvalidations
        self.lifecycleNotifier = notifyLifecycle
        self.terminalFailureHandler = onTerminalFailure
    }

    public func start() {
        guard !desiredRunning, state == .stopped || state == .failed else { return }
        desiredRunning = true
        reconnectAttempts = 0
        needsFullResyncOnWake = false
        state = .connecting
        streamGeneration &+= 1
        launchStream(generation: streamGeneration)
    }

    public func stop() {
        desiredRunning = false
        streamGeneration &+= 1
        stabilityResetTask?.cancel()
        stabilityResetTask = nil
        streamTask?.cancel()
        streamTask = nil
        needsFullResyncOnWake = false
        state = .stopped
    }

    public func prepareForSleep(sendLifecycle: Bool = true) async throws {
        let canSuspend = (desiredRunning && (state == .connecting || state == .ready || state == .reconnecting))
            || (!desiredRunning && state == .failed)
        guard canSuspend else { throw InvalidationStreamError.invalidTransition }
        desiredRunning = false
        streamGeneration &+= 1
        let generation = streamGeneration
        stabilityResetTask?.cancel()
        stabilityResetTask = nil
        streamTask?.cancel()
        streamTask = nil
        state = .suspending
        do {
            if sendLifecycle {
                try await lifecycleNotifier(.systemWillSleep)
            }
            guard generation == streamGeneration, state == .suspending else {
                throw InvalidationStreamError.invalidTransition
            }
            state = .sleeping
        } catch InvalidationStreamError.invalidTransition {
            throw InvalidationStreamError.invalidTransition
        } catch {
            // Even when systemWillSleep fails (for example, socket drops as the machine sleeps),
            // converge to .sleeping and require a full resync on wake instead of deadlocking in .failed.
            if generation == streamGeneration, state == .suspending {
                state = .sleeping
                needsFullResyncOnWake = true
            }
            throw error
        }
    }

    public func resumeAfterWake(sendLifecycle: Bool = true) async throws {
        guard (state == .sleeping || state == .failed), !desiredRunning else {
            throw InvalidationStreamError.invalidTransition
        }
        let previousState = state
        streamGeneration &+= 1
        let generation = streamGeneration
        state = .waking
        do {
            if sendLifecycle {
                try await lifecycleNotifier(.systemDidWake)
            }
            guard generation == streamGeneration, state == .waking else {
                throw InvalidationStreamError.invalidTransition
            }
        } catch {
            if generation == streamGeneration, state == .waking {
                state = previousState == .failed ? .failed : .sleeping
            }
            throw error
        }
        if needsFullResyncOnWake || previousState == .failed {
            lastSequence = 0
            needsFullResyncOnWake = false
        }
        reconnectStartedAt = ContinuousClock().now
        metrics.reconnectCount += 1
        reconnectAttempts = 0
        desiredRunning = true
        state = .reconnecting
        launchStream(generation: generation)
    }

    public func requiresFullResyncOnWake() -> Bool {
        needsFullResyncOnWake
    }

    public func waitUntilReady(timeout: Duration = .seconds(5)) async throws {
        let clock = ContinuousClock()
        let deadline = clock.now.advanced(by: timeout)
        while clock.now < deadline {
            if state == .ready { return }
            if state == .failed { throw InvalidationStreamError.readinessTimeout }
            if state == .suspending || state == .sleeping {
                throw InvalidationStreamError.suspendedForSleep
            }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        throw InvalidationStreamError.readinessTimeout
    }

    public func snapshot() -> (InvalidationStreamState, InvalidationStreamMetrics) {
        (state, metrics)
    }

    private func launchStream(generation: UInt64) {
        let streamConsumer = streamConsumer
        let domains = domains
        let afterSequence = lastSequence
        let controller = self
        streamTask = Task {
            do {
                try await streamConsumer(
                    domains,
                    afterSequence,
                    { await controller.streamBecameReady(generation: generation) },
                    { event in try await controller.accept(event, generation: generation) }
                )
                await controller.streamEnded(error: nil, generation: generation)
            } catch {
                await controller.streamEnded(error: error, generation: generation)
            }
        }
    }

    private func streamBecameReady(generation: UInt64) async {
        guard desiredRunning, generation == streamGeneration else { return }
        state = .ready
        if let reconnectStartedAt {
            metrics.lastReconnectMilliseconds = milliseconds(
                from: reconnectStartedAt,
                to: ContinuousClock().now
            )
            self.reconnectStartedAt = nil
        }
        stabilityResetTask?.cancel()
        stabilityResetTask = nil
        readyGeneration &+= 1
        let currentReadyGeneration = readyGeneration
        if stableConnectionDuration <= .zero {
            reconnectAttempts = 0
        } else {
            let delay = stableConnectionDuration
            stabilityResetTask = Task { [weak self] in
                try? await Task.sleep(for: delay)
                await self?.resetReconnectAttemptsIfStable(
                    generation: generation,
                    readyGeneration: currentReadyGeneration
                )
            }
        }
        await readyHandler()
    }

    private func resetReconnectAttemptsIfStable(
        generation: UInt64,
        readyGeneration: UInt64
    ) {
        guard desiredRunning,
              generation == streamGeneration,
              readyGeneration == self.readyGeneration,
              state == .ready
        else { return }
        reconnectAttempts = 0
        stabilityResetTask = nil
    }

    private func accept(
        _ event: Codexpulse_Core_V1_QueryInvalidationEvent,
        generation: UInt64
    ) async throws {
        guard desiredRunning, generation == streamGeneration else { throw CancellationError() }
        guard event.version == CodexPulseTransportContract.invalidationVersion else {
            throw InvalidationStreamError.invalidContractVersion(event.version)
        }
        if lastSequence > 0, event.sequence > lastSequence + 1 {
            metrics.sequenceGapCount += 1
        }
        if event.sequence > lastSequence { lastSequence = event.sequence }
        await eventHandler(event)
    }

    private func streamEnded(error: (any Error)?, generation: UInt64) async {
        guard generation == streamGeneration else { return }
        stabilityResetTask?.cancel()
        stabilityResetTask = nil
        streamTask = nil
        guard desiredRunning else { return }
        if error is InvalidationStreamError {
            desiredRunning = false
            state = .failed
            await terminalFailureHandler()
            return
        }
        guard reconnectAttempts < maximumReconnectAttempts else {
            desiredRunning = false
            state = .failed
            await terminalFailureHandler()
            return
        }
        reconnectAttempts += 1
        metrics.reconnectCount += 1
        reconnectStartedAt = ContinuousClock().now
        state = .reconnecting
        try? await Task.sleep(nanoseconds: UInt64(50 * reconnectAttempts) * 1_000_000)
        guard desiredRunning, generation == streamGeneration else { return }
        launchStream(generation: generation)
    }

    private func milliseconds(
        from start: ContinuousClock.Instant,
        to end: ContinuousClock.Instant
    ) -> Double {
        let components = start.duration(to: end).components
        return Double(components.seconds) * 1_000 + Double(components.attoseconds) / 1e15
    }
}

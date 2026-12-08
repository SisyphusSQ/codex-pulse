import AppKit
import Charts
import CodexPulseAppSupport
import CodexPulseProtocolGenerated
import Combine
import SwiftUI

// The observer is registered on the main queue. Keep Notification and NSMenu
// on that synchronous callback while making the actor assumption explicit.
private final class MenuTrackingNotificationHandlerBox: @unchecked Sendable {
    let handler: (NSMenu) -> Void

    init(_ handler: @escaping (NSMenu) -> Void) {
        self.handler = handler
    }

    func call(_ notification: Notification) {
        MainActor.preconditionIsolated()
        guard let menu = notification.object as? NSMenu else { return }
        handler(menu)
    }
}

@MainActor
final class StatusItemController: NSObject, NSPopoverDelegate {
    private let statusItem: NSStatusItem
    private let statusBarView = StatusBarQuotaContentView()
    private let popover = NSPopover()
    private var makePopoverContent: (() -> NSViewController)?
    private let model: AppModel
    private let displayPreferences = StatusBarDisplayPreferences()
    private let captureSource = PopoverCaptureSource()
    private let nativeAcceptanceEnabled: Bool
    private let cursorProviderSmokeEnabled: Bool
    private let dismissSession: PopoverDismissMonitorSession
    private var resignObserver: NSObjectProtocol?
    private var menuTrackingObserver: NSObjectProtocol?
    private var cancellables: Set<AnyCancellable> = []
    private var smokeFocusedControl: PopoverFocusTarget?
    private var smokeActionResults: [PopoverQuickActionKind: PopoverQuickActionResult] = [:]
    private var smokeOpenedProjectURL: URL?
	private var smokeCursorUsageSummary = "cursor_requests=unknown cursor_tokens=unknown cursor_reported_cost=unknown cursor_estimated_cost=unknown cursor_spending=unknown cursor_data_as_of=unknown cursor_dashboard=missing"
    private var lastPopoverCaptureFailure = "none"
    private var suppressNextShow = false
    private var leftoverSuppressLocalMonitor: Any?
    private var leftoverSuppressGlobalMonitor: Any?
    private var reopenSuppressionDepth = 0
    private(set) var isSuppressingMainWindowReopen = false

    init(
        model: AppModel,
        nativeAcceptanceEnabled: Bool = false,
        cursorProviderSmokeEnabled: Bool = true,
        eventMonitor: any PopoverEventMonitoring = SystemPopoverEventMonitor(),
        onOpenOverview: @escaping @MainActor () -> Void,
        onOpenSettings: @escaping @MainActor () -> Void,
        onQuit: @escaping @MainActor () -> Void
    ) {
        self.model = model
        self.nativeAcceptanceEnabled = nativeAcceptanceEnabled
        self.cursorProviderSmokeEnabled = cursorProviderSmokeEnabled
        self.statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        self.dismissSession = PopoverDismissMonitorSession(eventMonitor: eventMonitor)
        super.init()

        if let button = statusItem.button {
            button.image = nil
            button.title = ""
            statusBarView.translatesAutoresizingMaskIntoConstraints = false
            button.addSubview(statusBarView)
            NSLayoutConstraint.activate([
                statusBarView.leadingAnchor.constraint(equalTo: button.leadingAnchor),
                statusBarView.trailingAnchor.constraint(equalTo: button.trailingAnchor),
                statusBarView.topAnchor.constraint(equalTo: button.topAnchor),
                statusBarView.bottomAnchor.constraint(equalTo: button.bottomAnchor),
            ])
            button.target = self
            button.action = #selector(togglePopover(_:))
            button.sendAction(on: [.leftMouseUp])
        }
        updateStatusBarView()

        popover.behavior = .applicationDefined
        popover.animates = true
        popover.delegate = self
        let popoverContentSize = MenuBarPopoverLayout.contentSize(
            availableScreenHeight: statusItem.button?.window?.screen?.visibleFrame.height
                ?? NSScreen.main?.visibleFrame.height
                ?? 720
        )
        makePopoverContent = { [weak self] in
            guard let self else { return NSViewController() }
            return NSHostingController(rootView: MenuBarPopoverView(
                model: model,
                statusStore: model.statusStore,
                accountStore: model.codexCardAccountStore,
                preferences: displayPreferences,
                captureSource: captureSource,
                contentSize: popoverContentSize,
                capturePopoverPNG: { [weak self] in
                    guard let self else { return nil }
                    return await self.captureCurrentPopoverPNG()
                },
                openProjectURL: { [weak self] url in
                    guard let self else { return false }
                    if self.nativeAcceptanceEnabled {
                        self.smokeOpenedProjectURL = url
                        return true
                    }
                    return NSWorkspace.shared.open(url)
                },
                onQuickActionResult: { [weak self] action, result in
                    guard self?.nativeAcceptanceEnabled == true else { return }
                    self?.smokeActionResults[action] = result
                },
                onPopoverFocusChanged: { [weak self] control in
                    guard self?.nativeAcceptanceEnabled == true else { return }
                    self?.smokeFocusedControl = control
                },
                onOpenOverview: { [weak self] in
                    self?.closePopover()
                    onOpenOverview()
                },
                onOpenSettings: { [weak self] in
                    self?.closePopover()
                    onOpenSettings()
                },
                onQuit: onQuit
            ))
        }
        popover.contentSize = popoverContentSize

        model.statusStore.$fallbackPhase
            .receive(on: RunLoop.main)
            .sink { [weak self] _ in
                self?.updateStatusBarView()
            }
            .store(in: &cancellables)

		model.$statusProvider
			.combineLatest(model.$statusOverviewState)
			.receive(on: RunLoop.main)
			.sink { [weak self] _ in self?.updateStatusBarView() }
			.store(in: &cancellables)

        model.$localization
            .removeDuplicates()
            .receive(on: RunLoop.main)
            .sink { [weak self] _ in
                self?.updateStatusBarView()
            }
            .store(in: &cancellables)

        displayPreferences.$style
            .removeDuplicates()
            .receive(on: RunLoop.main)
            .sink { [weak self] _ in self?.updateStatusBarView() }
            .store(in: &cancellables)
    }

    private func updateStatusBarView() {
        let summary = model.statusPresentation.flatMap(StatusBarQuotaPresentation.init)
        let title = model.statusItemTitle(summary: summary)
        statusBarView.update(
            summary: summary,
            fallbackText: title,
            style: displayPreferences.style,
            provider: model.statusProvider
        )
        statusItem.length = statusBarView.preferredWidth
        let summaryLabel = (summary?.accessibilityLabel ?? title)
            + (model.statusPresentation?.quotaRefreshNotice.map { " · " + $0 } ?? "")
        statusItem.button?.toolTip = "Codex Pulse · \(summaryLabel)"
        statusItem.button?.setAccessibilityLabel("Codex Pulse · \(summaryLabel)")
    }

    @objc private func togglePopover(_ sender: Any?) {
        withMainWindowReopenSuppressed {
            guard statusItem.button != nil else { return }
            if popover.isShown {
                closePopover()
                return
            }
            if consumeSuppressNextShow() {
                return
            }
            showPopover()
        }
    }

    private func showPopover() {
        withMainWindowReopenSuppressed {
            guard !popover.isShown else { return }
            guard let button = statusItem.button else { return }
            popover.contentViewController = makePopoverContent?()
            popover.show(relativeTo: button.bounds, of: button, preferredEdge: .minY)
            model.ensureStatusAccountCard()
            if NSApp.isActive {
                popover.contentViewController?.view.window?.makeKey()
            }
            removeDismissMonitors()
            guard installDismissMonitors() else {
                closePopover()
                return
            }
        }
    }

    private func closePopover() {
        withMainWindowReopenSuppressed {
            if popover.isShown {
                let animates = popover.animates
                popover.animates = false
                popover.close()
                popover.animates = animates
            }
            // AppKit's delegate callback is asynchronous in the native smoke path;
            // closePopover is the synchronous ownership boundary for the monitors.
            removeDismissMonitors()
        }
    }

    private func withMainWindowReopenSuppressed(_ body: () -> Void) {
        reopenSuppressionDepth += 1
        isSuppressingMainWindowReopen = true
        body()
        DispatchQueue.main.async { [weak self] in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.reopenSuppressionDepth = max(0, self.reopenSuppressionDepth - 1)
                if self.reopenSuppressionDepth == 0 {
                    self.isSuppressingMainWindowReopen = false
                }
            }
        }
    }

    func popoverDidClose(_ notification: Notification) {
        guard !popover.isShown else { return }
        popover.contentViewController = nil
        removeDismissMonitors()
    }

    func teardownPopoverMonitors() {
        closePopover()
        removeDismissMonitors()
        removeLeftoverSuppressClear()
        suppressNextShow = false
    }

    private func installDismissMonitors() -> Bool {
        guard dismissSession.install(
            localMask: PopoverDismissRule.localEventMask,
            globalMask: PopoverDismissRule.globalEventMask,
            localHandler: { [weak self] event in
                guard let self else { return event }
                return self.handleLocalEvent(event)
            },
            globalHandler: { [weak self] event in
                self?.handleGlobalEvent(event)
            }
        ) else {
            return false
        }
        if resignObserver == nil {
            resignObserver = NotificationCenter.default.addObserver(
                forName: NSApplication.didResignActiveNotification,
                object: nil,
                queue: .main
            ) { [weak self] _ in
                MainActor.assumeIsolated {
                    self?.handleResignActive()
                }
            }
        }
        if menuTrackingObserver == nil {
            let handlerBox = MenuTrackingNotificationHandlerBox { [weak self] menu in
                self?.handleMenuDidBeginTracking(menu)
            }
            menuTrackingObserver = NotificationCenter.default.addObserver(
                forName: NSMenu.didBeginTrackingNotification,
                object: nil,
                queue: .main
            ) { notification in
                handlerBox.call(notification)
            }
        }
        return true
    }

    private func removeDismissMonitors() {
        dismissSession.remove()
        if let resignObserver {
            NotificationCenter.default.removeObserver(resignObserver)
            self.resignObserver = nil
        }
        if let menuTrackingObserver {
            NotificationCenter.default.removeObserver(menuTrackingObserver)
            self.menuTrackingObserver = nil
        }
    }

    private func handleLocalEvent(_ event: NSEvent) -> NSEvent? {
        switch event.type {
        case .leftMouseDown, .rightMouseDown, .otherMouseDown:
            let decision = PopoverDismissRule.decideLocalMouse(
                origin: currentEventOrigin(event),
                isRightOrOther: event.type != .leftMouseDown
            )
            applyDismissDecision(decision)
            return decision == .dismissAndConsume ? nil : event
        case .keyDown:
            let isEscape = event.keyCode == PopoverDismissRule.escapeKeyCode
                && currentEventOrigin(event) == .popoverWindow
            let decision = PopoverDismissRule.decideLocalKey(isEscape: isEscape)
            applyDismissDecision(decision)
            return decision == .dismissAndConsume ? nil : event
        default:
            return event
        }
    }

    private func handleGlobalEvent(_ event: NSEvent) {
        applyDismissDecision(
            PopoverDismissRule.decideGlobalMouse(hitsStatusItem: hitsStatusItem(event))
        )
    }

    private func handleMenuDidBeginTracking(_ menu: NSMenu) {
        applyDismissDecision(
            PopoverDismissRule.decideMenuTracking(
                belongsToApplicationMainMenu: belongsToApplicationMainMenu(menu)
            )
        )
    }

    private func handleResignActive() {
        applyDismissDecision(
            PopoverDismissRule.decideResignActive(
                hasModalSession: NSApp.modalWindow != nil,
                isNativeAcceptanceSmoke: nativeAcceptanceEnabled
            )
        )
    }

    private func applyDismissDecision(_ decision: PopoverDismissDecision) {
        if PopoverDismissRule.shouldSuppressNextShow(
            decision: decision,
            isStatusItemClickInProgress: isStatusItemClickInProgress()
        ) {
            armSuppressNextShow()
        }
        switch decision {
        case .ignore:
            break
        case .dismiss, .dismissAndConsume:
            closePopover()
        }
    }

    private func currentEventOrigin(_ event: NSEvent) -> PopoverEventOrigin {
        PopoverDismissRule.origin(
            eventWindow: event.window,
            popoverWindow: popover.contentViewController?.view.window,
            statusItemWindow: statusItem.button?.window,
            hitsStatusItem: hitsStatusItem(event)
        )
    }

    private func hitsStatusItem(_ event: NSEvent) -> Bool {
        guard let frame = statusItemScreenFrame() else { return false }
        return PopoverDismissRule.hitsStatusItem(
            screenPoint: screenPoint(for: event),
            statusItemFrame: frame
        )
    }

    private func isStatusItemClickInProgress() -> Bool {
        guard NSEvent.pressedMouseButtons & (1 << 0) != 0 else { return false }
        guard let frame = statusItemScreenFrame() else { return false }
        return PopoverDismissRule.hitsStatusItem(
            screenPoint: NSEvent.mouseLocation,
            statusItemFrame: frame
        )
    }

    private func statusItemScreenFrame() -> NSRect? {
        guard let button = statusItem.button, let window = button.window else { return nil }
        return window.convertToScreen(button.convert(button.bounds, to: nil))
    }

    private func screenPoint(for event: NSEvent) -> NSPoint {
        guard let window = event.window else { return event.locationInWindow }
        let rect = NSRect(origin: event.locationInWindow, size: .zero)
        return window.convertToScreen(rect).origin
    }

    private func armSuppressNextShow() {
        suppressNextShow = true
        installLeftoverSuppressClear()
    }

    @discardableResult
    private func consumeSuppressNextShow() -> Bool {
        guard suppressNextShow else { return false }
        suppressNextShow = false
        removeLeftoverSuppressClear()
        return true
    }

    private func installLeftoverSuppressClear() {
        removeLeftoverSuppressClear()
        leftoverSuppressLocalMonitor = NSEvent.addLocalMonitorForEvents(matching: .leftMouseUp) { [weak self] event in
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    self?.clearLeftoverSuppress()
                }
            }
            return event
        }
        leftoverSuppressGlobalMonitor = NSEvent.addGlobalMonitorForEvents(matching: .leftMouseUp) { [weak self] _ in
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    self?.clearLeftoverSuppress()
                }
            }
        }
    }

    private func clearLeftoverSuppress() {
        suppressNextShow = false
        removeLeftoverSuppressClear()
    }

    private func removeLeftoverSuppressClear() {
        if let leftoverSuppressLocalMonitor {
            NSEvent.removeMonitor(leftoverSuppressLocalMonitor)
            self.leftoverSuppressLocalMonitor = nil
        }
        if let leftoverSuppressGlobalMonitor {
            NSEvent.removeMonitor(leftoverSuppressGlobalMonitor)
            self.leftoverSuppressGlobalMonitor = nil
        }
    }

    private func belongsToApplicationMainMenu(_ menu: NSMenu) -> Bool {
        guard let mainMenu = NSApp.mainMenu else { return false }
        var candidate: NSMenu? = menu
        while let current = candidate {
            if current === mainMenu {
                return true
            }
            candidate = current.supermenu
        }
        return false
    }

    private func captureCurrentPopoverPNG() async -> Data? {
        lastPopoverCaptureFailure = "none"
        guard popover.isShown else {
            lastPopoverCaptureFailure = "popover_hidden"
            return nil
        }
        captureSource.setPrivacyHidden(true)
        defer { captureSource.setPrivacyHidden(false) }

        guard await captureSource.waitUntilPrivacyRendered(true) else {
            lastPopoverCaptureFailure = "privacy_render"
            return nil
        }
        guard popover.isShown else {
            lastPopoverCaptureFailure = "popover_closed"
            return nil
        }
        guard let rootView = popover.contentViewController?.view else {
            lastPopoverCaptureFailure = "root_view"
            return nil
        }
        guard let scrollView = captureSource.resolveScrollView(in: rootView) else {
            lastPopoverCaptureFailure = "scroll_view"
            return nil
        }

        rootView.layoutSubtreeIfNeeded()
        rootView.displayIfNeeded()
        guard let png = PopoverFullPageCapture.renderPNG(
            rootView: rootView,
            scrollView: scrollView,
            onFailure: { [weak self] reason in
                self?.lastPopoverCaptureFailure = "bitmap_\(reason)"
            }
        ) else {
            if lastPopoverCaptureFailure == "none" {
                lastPopoverCaptureFailure = "bitmap_unknown"
            }
            return nil
        }
        return png
    }

    // 针对真实 Home 的局部原生验收，不运行无关页面或触碰剪贴板。
    func verifyAGYAccountForSmoke() async -> (passed: Bool, summary: String) {
        guard nativeAcceptanceEnabled else { return (false, "disabled") }
        model.selectStatusProvider(.agy)
        guard await waitForNativeSmoke({
            self.model.statusAccountCardSummary?.planText == "Google AI Ultra 5×"
                && !self.model.statusOverviewState.isLoading
        }, maximumAttempts: 1_500) else { return (false, "initial_plan_unavailable") }
        showPopover()
        // 局部验收保持弹窗可见，外部查看证据不作为退出弹窗交互测试。
        removeDismissMonitors()
        defer { closePopover() }
        guard let view = popover.contentViewController?.view,
              let window = view.window,
              let account = model.statusAccountCardSummary
        else { return (false, "popover_unavailable") }
        view.layoutSubtreeIfNeeded()
        let initialFrame = window.frame
        var missingAccount = 0
        var changedAccount = 0
        var frameChanges = 0
        var samples = 0
        let observer = model.$statusOverviewState.sink { state in
            guard let value = state.value, value.provider == .agy else { return }
            let next = value.popoverAccountSummary
            if next.availability != .available { missingAccount += 1 }
            if next.planText != account.planText || next.emailText != account.emailText {
                changedAccount += 1
            }
        }
        defer { observer.cancel() }
        func capture(_ name: String) throws {
            guard let path = ProcessInfo.processInfo.environment["CODEX_PULSE_AGY_ACCEPTANCE_DIR"] else { return }
            view.layoutSubtreeIfNeeded()
            guard let bitmap = view.bitmapImageRepForCachingDisplay(in: view.bounds) else {
                throw CocoaError(.fileWriteUnknown)
            }
            view.cacheDisplay(in: view.bounds, to: bitmap)
            guard let png = bitmap.representation(using: .png, properties: [:]) else {
                throw CocoaError(.fileWriteUnknown)
            }
            let url = URL(fileURLWithPath: path).appendingPathComponent(name + ".png")
            try png.write(to: url, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
        }
        do { try capture("popover-before") } catch { return (false, "capture_failed") }
        // 两轮显式刷新，加一段后台更新观察；全程保留真实原生窗口。
        for cycle in 0..<3 {
            if cycle < 2 { model.refreshStatusProvider() }
            for tick in 0..<300 {
                try? await Task.sleep(nanoseconds: 100_000_000)
                samples += 1
                view.layoutSubtreeIfNeeded()
                guard popover.isShown && window.isVisible else { return (false, "popover_closed") }
                if window.frame != initialFrame { frameChanges += 1 }
                if tick >= (cycle == 2 ? 159 : 79),
                    !model.statusOverviewState.isLoading && !model.isGlobalRefreshing { break }
            }
            guard !model.statusOverviewState.isLoading && !model.isGlobalRefreshing else {
                return (false, "refresh_incomplete samples=\(samples) missing=\(missingAccount) label_changes=\(changedAccount) frame_changes=\(frameChanges)")
            }
        }
        do { try capture("popover-after") } catch { return (false, "capture_failed") }
        let passed = missingAccount == 0 && changedAccount == 0 && frameChanges == 0
            && model.statusAccountCardSummary?.planText == "Google AI Ultra 5×"
        return (passed, "ultra_5x samples=\(samples) missing=\(missingAccount) label_changes=\(changedAccount) frame_changes=\(frameChanges) manual_refreshes=2")
    }

    func verifyNativeSurfacesForSmoke(
        requireSummary: Bool
    ) async -> (passed: Bool, summary: String) {
		if requireSummary {
			guard await waitForNativeSmoke({ self.model.statusPresentation != nil }) else {
				return (false, "unavailable step=status_overview")
			}
		}
        updateStatusBarView()
        guard let button = statusItem.button,
              statusBarView.superview === button,
              statusBarView.preferredWidth > 0
        else { return (false, "unavailable step=native_surface") }
        if requireSummary && !statusBarView.hasSummary {
            return (false, "unavailable step=status_summary")
        }
        guard nativeAcceptanceEnabled,
              model.presentation != nil
        else { return (false, "unavailable step=acceptance_fixture") }

        smokeFocusedControl = nil
        smokeActionResults.removeAll()
        smokeOpenedProjectURL = nil
        showPopover()
        defer { closePopover() }

        guard await ensurePopoverForNativeSmoke() else {
            return (false, "unavailable step=popover_focus")
        }
        guard await moveNativeSmokeFocus(to: .openProject),
              sendNativeSmokeKey("\r", keyCode: 36),
              await waitForNativeSmoke({
                  self.smokeActionResults[.openProject] != nil
              }),
              smokeOpenedProjectURL?.absoluteString
                  == "https://github.com/SisyphusSQ/codex-pulse",
              smokeActionResults[.openProject]?.isFailure == false
        else {
            return (false, "unavailable step=project_keyboard_action")
        }

        guard await ensurePopoverForNativeSmoke() else {
            return (false, "unavailable step=popover_after_project")
        }
        guard await moveNativeSmokeFocus(to: .copyPopoverScreenshot) else {
            return (false, "unavailable step=clipboard_keyboard_focus")
        }
        guard sendNativeSmokeKey(" ", keyCode: 49) else {
            return (false, "unavailable step=clipboard_keyboard_event")
        }
        guard await waitForNativeSmoke({
            self.smokeActionResults[.copyPopoverScreenshot] != nil
        }) else {
            return (false, "unavailable step=clipboard_keyboard_result")
        }
        guard let screenshotResult =
            smokeActionResults[.copyPopoverScreenshot]
        else {
            return (false, "unavailable step=clipboard_capture_result")
        }
        guard screenshotResult.isFailure == false else {
            if screenshotResult.message
                == "Popover 截图生成失败，未写入剪贴板。"
            {
                return (
                    false,
                    "unavailable step=clipboard_capture_\(lastPopoverCaptureFailure)"
                )
            }
            return (false, "unavailable step=clipboard_capture_write")
        }
        guard verifyGeneralPasteboardForSmoke() else {
            return (false, "unavailable step=clipboard_payload")
        }

        guard await ensurePopoverForNativeSmoke() else {
            return (false, "unavailable step=popover_before_focus_chain")
        }
        guard await moveNativeSmokeFocus(to: .resetCredits),
              await moveNativeSmokeFocus(to: .settings),
              await moveNativeSmokeFocus(to: .quit),
              await moveNativeSmokeFocus(to: .settings, backward: true),
              await moveNativeSmokeFocus(to: .resetCredits, backward: true),
              await moveNativeSmokeFocus(to: .copyPopoverScreenshot, backward: true),
              await moveNativeSmokeFocus(to: .openProject, backward: true),
              await moveNativeSmokeFocus(to: .openOverview, backward: true),
              await moveNativeSmokeFocus(to: .refresh, backward: true),
              popover.isShown
        else {
            return (false, "unavailable step=keyboard_focus_chain")
        }
		var summary =
			"window+status_item+popover actions=project+copy "
				+ "keyboard=tab+shift-tab+return+space "
				+ "focus_escape=open-overview+refresh+reset-credits+settings+quit "
				+ "clipboard=single_item_string+png"
		if requireSummary, model.statusProvider == .codex,
			model.statusPresentation?.codexAccountContextKey != nil {
			_ = await waitForNativeSmoke({
				self.model.statusAccountCardSummary?.availability == .available
			}, maximumAttempts: 2_500)
		}
		let codexAccountCard = model.statusProvider == .codex
			&& model.statusAccountCardSummary?.availability == .available
			? "available" : "unavailable"
		summary += " codex_account_card=\(codexAccountCard)"
		if cursorProviderSmokeEnabled {
			closePopover()
			guard await verifyCursorStatusProviderForSmoke() else {
				return (false, "unavailable step=cursor_status_provider")
			}
			summary +=
				" status_provider=cursor status_label=verified cursor_account=available cursor_popover=captured "
					+ smokeCursorUsageSummary
        }
        closePopover()

		return (true, summary)
    }

    private func ensurePopoverForNativeSmoke() async -> Bool {
        if !popover.isShown {
            showPopover()
        }
        return await waitForNativeSmoke({
            self.popover.isShown && self.popover.contentViewController?.view.window != nil
        })
    }

	private func verifyCursorStatusProviderForSmoke() async -> Bool {
		let originalProvider = model.statusProvider
		model.selectStatusProvider(.cursor)
		defer {
            if let originalProvider {
                model.selectStatusProvider(originalProvider)
            }
			updateStatusBarView()
		}
		guard await waitForNativeSmoke({
			self.model.statusUsageState.value?.providerContext.effectiveProvider
				== AgentProvider.cursor.rawValue
				&& self.model.statusPresentation?.account.availability == .available
		}, maximumAttempts: 3_000) else { return false }
		if let usage = model.statusUsageState.value {
			let dashboard = usage.providerContext.coverage.first { $0.source == "cursor.dashboard" }
			let dashboardState = dashboard?.state == "available" ? "available"
				: dashboard == nil ? "missing" : "unavailable"
			smokeCursorUsageSummary = [
				"cursor_requests=\(usage.totals.turnCount.hasValue ? "known" : "unknown")",
				"cursor_tokens=\(usage.totals.totalTokens.hasValue ? "known" : "unknown")",
				"cursor_reported_cost=\(usage.hasReportedUsdMicros && usage.reportedUsdMicros.hasValue ? "known" : "unknown")",
				"cursor_estimated_cost=\(usage.totals.estimatedUsdMicros.hasValue ? "known" : "unknown")",
				"cursor_spending=\(usage.hasCursorBilling && usage.cursorBilling.totalSpendUsdMicros.hasValue ? "known" : "unknown")",
				"cursor_data_as_of=\(usage.hasDataAsOfMs && usage.dataAsOfMs.hasValue ? "known" : "unknown")",
				"cursor_dashboard=\(dashboardState)",
			].joined(separator: " ")
		}
		updateStatusBarView()
		guard let summary = model.statusPresentation.flatMap(StatusBarQuotaPresentation.init),
			summary.remainingText.hasPrefix("月剩 "),
			summary.remainingText.contains(" · "),
			summary.usageText.hasPrefix("已用 "),
			summary.compactTextOmitsProviderNames,
			statusItem.button?.accessibilityLabel()
				== "Codex Pulse · \(summary.accessibilityLabel)",
			statusBarView.hasSummary,
			statusItem.button != nil
		else { return false }
		guard await waitForNativeSmoke({ !self.popover.isShown }) else { return false }
		showPopover()
		guard await ensurePopoverForNativeSmoke(),
			let rootView = popover.contentViewController?.view
		else { return false }
		rootView.layoutSubtreeIfNeeded()
		rootView.displayIfNeeded()
		guard rootView.bounds.width > 0, rootView.bounds.height > 0,
			let png = await captureCurrentPopoverPNG(),
			PopoverPasteboardPayload.write(
				text: PopoverScreenshotClipboardText.plainText,
				png: png,
				to: .general
			)
		else { return false }
		closePopover()
		return true
	}

    private func moveNativeSmokeFocus(
        to target: PopoverFocusTarget,
        backward: Bool = false,
        maximumSteps: Int = 16
    ) async -> Bool {
        let modifierFlags: NSEvent.ModifierFlags = backward ? [.shift] : []
        for _ in 0..<maximumSteps {
            guard sendNativeSmokeKey(
                "\t",
                keyCode: 48,
                modifierFlags: modifierFlags
            ) else { return false }
            try? await Task.sleep(nanoseconds: 40_000_000)
            if smokeFocusedControl == target { return true }
        }
        return false
    }

    private func sendNativeSmokeKey(
        _ characters: String,
        keyCode: UInt16,
        modifierFlags: NSEvent.ModifierFlags = []
    ) -> Bool {
        guard let window = popover.contentViewController?.view.window,
              let keyDown = NSEvent.keyEvent(
                  with: .keyDown,
                  location: .zero,
                  modifierFlags: modifierFlags,
                  timestamp: ProcessInfo.processInfo.systemUptime,
                  windowNumber: window.windowNumber,
                  context: nil,
                  characters: characters,
                  charactersIgnoringModifiers: characters,
                  isARepeat: false,
                  keyCode: keyCode
              ),
              let keyUp = NSEvent.keyEvent(
                  with: .keyUp,
                  location: .zero,
                  modifierFlags: modifierFlags,
                  timestamp: ProcessInfo.processInfo.systemUptime,
                  windowNumber: window.windowNumber,
                  context: nil,
                  characters: characters,
                  charactersIgnoringModifiers: characters,
                  isARepeat: false,
                  keyCode: keyCode
              )
        else { return false }

        window.makeKey()
        window.sendEvent(keyDown)
        window.sendEvent(keyUp)
        return true
    }

    private func waitForNativeSmoke(
		_ predicate: @escaping @MainActor () -> Bool,
		maximumAttempts: Int = 100
    ) async -> Bool {
		for _ in 0..<maximumAttempts {
            if predicate() { return true }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        return false
    }

    private func verifyGeneralPasteboardForSmoke() -> Bool {
        guard let items = NSPasteboard.general.pasteboardItems,
              items.count == 1,
              items[0].types.contains(.string),
              items[0].types.contains(.png),
              items[0].string(forType: .string)
                  == PopoverScreenshotClipboardText.plainText,
              let png = items[0].data(forType: .png),
              png.starts(with: Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A])),
              let bitmap = NSBitmapImageRep(data: png),
              bitmap.pixelsHigh > bitmap.pixelsWide
        else { return false }
        return true
    }
}

@MainActor
private final class PopoverCaptureSource: ObservableObject {
    @Published private(set) var isPrivacyHidden = false
    private weak var documentAnchor: NSView?
    private var renderedPrivacyHidden = false

    func setPrivacyHidden(_ hidden: Bool) {
        isPrivacyHidden = hidden
    }

    func registerDocumentAnchor(_ view: NSView) {
        documentAnchor = view
    }

    func registerPrivacyRendered(_ hidden: Bool) {
        renderedPrivacyHidden = hidden
    }

    func waitUntilPrivacyRendered(_ hidden: Bool) async -> Bool {
        for _ in 0..<50 {
            if renderedPrivacyHidden == hidden { return true }
            try? await Task.sleep(nanoseconds: 1_000_000)
        }
        return false
    }

    func resolveScrollView(in rootView: NSView) -> NSScrollView? {
        var ancestor = documentAnchor
        while let view = ancestor {
            if let scrollView = view as? NSScrollView,
               scrollView.isDescendant(of: rootView)
            {
                return scrollView
            }
            ancestor = view.superview
        }
        return descendantScrollViews(of: rootView)
            .filter { $0.documentView != nil }
            .max {
                ($0.documentView?.bounds.height ?? 0)
                    < ($1.documentView?.bounds.height ?? 0)
            }
    }

    private func descendantScrollViews(of view: NSView) -> [NSScrollView] {
        view.subviews.flatMap { child in
            var matches = descendantScrollViews(of: child)
            if let scrollView = child as? NSScrollView {
                matches.append(scrollView)
            }
            return matches
        }
    }
}

@MainActor
private struct PopoverCaptureDocumentProbe: NSViewRepresentable {
    let source: PopoverCaptureSource

    func makeNSView(context: Context) -> NSView {
        let view = NSView()
        source.registerDocumentAnchor(view)
        return view
    }

    func updateNSView(_ nsView: NSView, context: Context) {
        source.registerDocumentAnchor(nsView)
    }
}

@MainActor
private struct PopoverPrivacyRenderProbe: NSViewRepresentable {
    let source: PopoverCaptureSource
    let isPrivacyHidden: Bool

    func makeNSView(context: Context) -> NSView {
        source.registerPrivacyRendered(isPrivacyHidden)
        return NSView()
    }

    func updateNSView(_ nsView: NSView, context: Context) {
        source.registerPrivacyRendered(isPrivacyHidden)
    }
}

private struct MenuBarPopoverView: View {
    @ObservedObject var model: AppModel
    @ObservedObject var statusStore: StatusOverviewStore
    @ObservedObject var accountStore: CodexAccountCardStore
    @ObservedObject var preferences: StatusBarDisplayPreferences
    @ObservedObject var captureSource: PopoverCaptureSource
    let contentSize: NSSize
    let capturePopoverPNG: @MainActor () async -> Data?
    let openProjectURL: @MainActor (URL) -> Bool
    let onQuickActionResult:
        @MainActor (PopoverQuickActionKind, PopoverQuickActionResult) -> Void
    let onPopoverFocusChanged: @MainActor (PopoverFocusTarget?) -> Void
    let onOpenOverview: @MainActor () -> Void
    let onOpenSettings: @MainActor () -> Void
    let onQuit: @MainActor () -> Void
    @State private var route: PopoverRoute = .main
    @State private var selectedDailyTrendKey: String?
    @State private var quickActionResult: PopoverQuickActionResult?
    @State private var screenshotFeedback: PopoverScreenshotFeedback = .idle
    @State private var isCapturingScreenshot = false
    @FocusState private var focusedControl: PopoverFocusTarget?

    var body: some View {
        ZStack {
            NativePopoverBackdrop()

            switch route {
            case .main:
                mainContent
            case .resetCredits:
				ResetCreditsDetailView(overview: model.statusPresentation) { route = .main }
            case .displaySettings:
                StatusDisplaySettingsView(
                    preferences: preferences,
                    localization: model.localization,
                    onBack: { route = .main },
                    onOpenSettings: onOpenSettings
                )
            }
        }
        .foregroundStyle(.primary)
        .frame(width: contentSize.width, height: contentSize.height)
        .id(model.localization.preference.rawValue)
        .environment(\.locale, model.localization.locale)
        .alert(
            quickActionResult?.title ?? "",
            isPresented: Binding(
                get: { quickActionResult != nil },
                set: { isPresented in
                    if !isPresented { quickActionResult = nil }
                }
            )
        ) {
            Button("好", role: .cancel) { quickActionResult = nil }
        } message: {
            Text(quickActionResult?.message ?? "")
        }
    }

    private var mainContent: some View {
        VStack(spacing: 0) {
            PopoverHeader(
				selectedProvider: model.statusProvider,
                enabledProviders: model.enabledProviders,
				onSelectProvider: model.selectStatusProvider,
				accountSummary: model.statusAccountCardSummary,
                accountFallbackText: model.statusAccountCardFallbackText,
                captureSource: captureSource,
                isPrivacyHidden: captureSource.isPrivacyHidden,
                maskAccountEmail: preferences.maskAccountEmail,
                screenshotFeedback: screenshotFeedback,
                onOpenProject: openProject,
                onCopyPopoverScreenshot: copyPopoverScreenshot,
                focusedControl: $focusedControl,
				onOpen: onOpenOverview,
				onRefresh: model.refreshStatusProvider,
				canRefresh: model.canRefreshOrRestart && model.statusProvider != nil,
				isRefreshing: model.statusOverviewState.isLoading
            )

            ScrollView {
				providerContent
            }
            .scrollIndicators(.hidden)

            PopoverFooter(
				onSettings: { route = .displaySettings },
				onQuit: onQuit,
				focusedControl: $focusedControl
			)
        }
        .onChange(of: focusedControl) { _, control in
			onPopoverFocusChanged(control)
		}
    }

	@ViewBuilder
	private var providerContent: some View {
		switch model.statusProvider {
		case .cursor:
			cursorContent
		case .grok:
			grokContent
		case .dsh:
			dshContent
		case .agy:
			agyContent
		case .codex:
			if let overview = model.statusPresentation {
                    VStack(alignment: .leading, spacing: 18) {
                        quotaSection(overview)
                        dailyTrendSection(overview)
                        resetCreditsSection(overview)
                        if preferences.showCostSummary { costSection(overview) }
                        if preferences.showProjectRanking { projectRankingSection(overview) }
                    }
                    .padding(.horizontal, 18)
                    .padding(.vertical, 16)
                    .background(
                        PopoverCaptureDocumentProbe(source: captureSource)
                            .allowsHitTesting(false)
                    )
			} else {
				statusLoadingContent
			}
        case .none, .opencode:
            VStack(spacing: 16) {
                ContentUnavailableView {
                    Label("尚未启用客户端", systemImage: "switch.2")
                } description: {
                    Text("打开设置后可以启用 Codex、Cursor、Grok、DSH 或 Antigravity。")
                } actions: {
                    Button("打开设置") { onOpenSettings() }
                        .accessibilityIdentifier("popover.empty-providers.open-settings")
                }
            }
            .frame(maxWidth: .infinity, minHeight: 440)
            .accessibilityIdentifier("popover.empty-providers")
		}
	}

	private var statusLoadingContent: some View {
		VStack(spacing: 12) {
			ProgressView()
			Text(model.statusItemTitle).foregroundStyle(.secondary)
		}
		.frame(maxWidth: .infinity, minHeight: 440)
	}

    @ViewBuilder
    private var agyContent: some View {
        if let overview = model.statusPresentation {
            VStack(alignment: .leading, spacing: 18) {
                agyQuotaSection(overview)
                dailyTrendSection(overview, copy: .lastSevenDays)
                if preferences.showCostSummary { costSection(overview) }
                if preferences.showProjectRanking {
                    projectRankingSection(overview, copy: .lastSevenDays)
                }
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 16)
            .background(PopoverCaptureDocumentProbe(source: captureSource).allowsHitTesting(false))
        } else {
            statusLoadingContent
        }
    }

    private func agyQuotaSection(_ overview: OverviewPresentation) -> some View {
        let localization = model.localization
        let pools = AGYQuotaPoolResolver.groupPools(overview.quotaWindows, displayPools: overview.quotaDisplayPools)
        return VStack(alignment: .leading, spacing: 12) {
            PopoverSectionTitle(
                title: "多池配额",
                systemImage: "gauge.with.dots.needle.67percent",
                localization: localization
            )
            if let notice = overview.quotaRefreshNotice {
                Label(notice, systemImage: "exclamationmark.triangle")
                    .font(.caption)
                    .foregroundStyle(.orange)
                    .accessibilityIdentifier("popover.quota.refresh-status")
            }
            if pools.isEmpty {
                PulseCard {
                    Text(localization.textValue("尚未取得可信额度数据"))
                        .foregroundStyle(.secondary)
                }
            } else {
                ForEach(pools) { pool in
                    PulseCard {
                        VStack(alignment: .leading, spacing: 10) {
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                Text(pool.displayName)
                                    .font(.system(size: 14, weight: .semibold))
                                Spacer()
                                if pool.isStale {
                                    Text(
                                        pool.lastSuccessAtMS.map {
                                            localization.format("上次观测 %@", cursorStatusDateText($0))
                                        } ?? localization.textValue("上次观测")
                                    )
                                    .font(.caption2.weight(.medium))
                                    .foregroundStyle(.orange)
                                    .padding(.horizontal, 6)
                                    .padding(.vertical, 2)
                                    .background(Color.orange.opacity(0.14), in: Capsule())
                                    .accessibilityIdentifier("popover.agy.pool.stale.\(pool.limitID)")
                                }
                            }
                            if let primary = pool.primaryWindow {
                                agyPopoverWindowRow(
                                    window: primary,
                                    label: "5h",
                                    overview: overview,
                                    localization: localization
                                )
                            }
                            if pool.primaryWindow != nil && pool.secondaryWindow != nil {
                                Divider()
                            }
                            if let secondary = pool.secondaryWindow {
                                agyPopoverWindowRow(
                                    window: secondary,
                                    label: localization.textValue("周额度"),
                                    overview: overview,
                                    localization: localization
                                )
                            }
                        }
                    }
                    .accessibilityIdentifier("popover.agy.pool.\(pool.limitID)")
                }
            }
        }
    }

    private func agyPopoverWindowRow(
        window: QuotaWindowPresentation,
        label: String,
        overview: OverviewPresentation,
        localization: AppLocalization
    ) -> some View {
        let reset = QuotaResetPresentation(
            resetsAtMS: window.resetsAtMS,
            resetRemainingMS: window.resetRemainingMS
        )
        let progress = QuotaProgressPresentation(
            remainingPercent: window.isExpired ? nil : window.displayRemainingPercent,
            localization: localization
        )
        return VStack(alignment: .leading, spacing: 5) {
            HStack(alignment: .firstTextBaseline) {
                Text(label)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
                Spacer()
                Text(progress.percentText)
                    .font(.system(size: 13, weight: .bold, design: .rounded))
                    .monospacedDigit()
                    .foregroundStyle(quotaLevelColor(progress.level))
            }
            GeometryReader { geometry in
                ZStack(alignment: .leading) {
                    Capsule().fill(.quaternary)
                    Capsule()
                        .fill(quotaLevelColor(progress.level))
                        .frame(width: geometry.size.width * CGFloat(progress.fraction))
                }
            }
            .frame(height: 7)
            .accessibilityLabel(label)
            .accessibilityValue(progress.accessibilityValue)
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                if let pace = overview.quotaPaceWindows.first(where: { $0.id == window.id }) {
                    Text(pace.forecastText)
                        .fontWeight(.medium)
                        .foregroundStyle(pace.forecastState == "at_risk" ? .orange : .secondary)
                        .lineLimit(1)
                        .minimumScaleFactor(0.8)
                }
                Spacer(minLength: 4)
                Text(localization.format("距离重置：%@", reset.remainingText))
                    .lineLimit(1)
            }
            .font(.caption2)
            .foregroundStyle(.secondary)
            if let message = window.unknownMessage {
                Text(message)
                    .font(.caption2)
                    .foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    @ViewBuilder
    private var dshContent: some View {
        if let overview = model.statusPresentation {
            VStack(alignment: .leading, spacing: 18) {
                dailyTrendSection(overview, copy: .currentPeriod)
                if preferences.showCostSummary { costSection(overview) }
                if preferences.showProjectRanking {
                    projectRankingSection(overview, copy: .currentPeriod)
                }
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 16)
            .background(PopoverCaptureDocumentProbe(source: captureSource).allowsHitTesting(false))
        } else {
            statusLoadingContent
        }
    }

    @ViewBuilder
    private var grokContent: some View {
        if let overview = model.statusPresentation {
            VStack(alignment: .leading, spacing: 18) {
                quotaSection(overview)
                dailyTrendSection(overview, copy: grokDailyTrendCopy(overview))
                if preferences.showCostSummary { costSection(overview) }
                if preferences.showProjectRanking {
                    projectRankingSection(overview, copy: grokProjectRankingCopy(overview))
                }
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 16)
            .background(PopoverCaptureDocumentProbe(source: captureSource).allowsHitTesting(false))
        } else {
            statusLoadingContent
        }
    }

	private func grokDailyTrendCopy(_ overview: OverviewPresentation) -> DailyTrendCopy {
		if overview.requestedRange == .quotaMonth, overview.effectiveRange == .quotaMonth {
			return .monthly
		}
		if overview.requestedRange == .quotaWeek, overview.effectiveRange == .quotaWeek, !overview.fellBackFromQuotaWeek {
			return .weekly
		}
		return .currentPeriod
	}

	private func grokProjectRankingCopy(
		_ overview: OverviewPresentation
	) -> ProjectRankingCopy {
		if overview.requestedRange == .quotaMonth, overview.effectiveRange == .quotaMonth {
			return .monthly
		}
		if overview.requestedRange == .quotaWeek,
			overview.effectiveRange == .quotaWeek,
			!overview.fellBackFromQuotaWeek
		{
			return .weekly
		}
		return .currentPeriod
	}

	@ViewBuilder
	private var cursorContent: some View {
		if let overview = model.statusPresentation {
			let summary = CursorOverviewSummaryPresentation(overview)
			VStack(alignment: .leading, spacing: 18) {
				quotaSection(overview)
				cursorTodaySection(summary)
				dailyTrendSection(overview, copy: .monthly)
				if summary.usesLastKnownTodayData, let dataAsOf = summary.dataAsOfMS {
					Label(
						"今日数据截至 \(cursorStatusDateText(dataAsOf))",
						systemImage: "clock"
					)
					.font(.caption)
					.foregroundStyle(.secondary)
				}
			}
			.padding(.horizontal, 18)
			.padding(.vertical, 16)
			.background(PopoverCaptureDocumentProbe(source: captureSource).allowsHitTesting(false))
		} else {
			statusLoadingContent
		}
	}

	private func cursorTodaySection(_ summary: CursorOverviewSummaryPresentation) -> some View {
		VStack(alignment: .leading, spacing: 10) {
			PopoverSectionTitle(
				title: "今日使用",
				systemImage: "clock",
				localization: model.localization
			)
			PulseCard {
				HStack(spacing: 0) {
					cursorMetric(title: "请求", value: metricText(summary.todayRequestCount))
					Divider().frame(height: 42).padding(.horizontal, 14)
					cursorMetric(
						title: "Token",
						value: metricText(summary.todayTotalTokens)
					)
				}
			}
		}
	}

	private func cursorMetric(title: String, value: String) -> some View {
		VStack(alignment: .leading, spacing: 3) {
			Text(title).font(.caption).foregroundStyle(.secondary)
			Text(value == "--" ? "数据源未提供" : value)
				.font(.system(size: value == "--" ? 12 : 18, weight: .semibold, design: .rounded))
				.monospacedDigit()
				.lineLimit(1)
		}
		.frame(maxWidth: .infinity, alignment: .leading)
	}

	private func cursorStatusDateText(_ milliseconds: Int64) -> String {
        FormatterPool.shared.formatDate(
            Date(timeIntervalSince1970: Double(milliseconds) / 1_000),
            format: "M-d HH:mm", locale: model.localization.locale
        )
	}

    private func openProject() {
        let result = PopoverQuickActions.openProject(using: openProjectURL)
        onQuickActionResult(.openProject, result)
        if result.isFailure { quickActionResult = result }
    }

    private func copyPopoverScreenshot() {
        guard !isCapturingScreenshot else { return }
        isCapturingScreenshot = true
        Task { @MainActor in
			let png = model.statusPresentation == nil ? nil : await capturePopoverPNG()
            let result = PopoverQuickActions.copyPopoverScreenshot(
                png: png,
                writeClipboard: writePopoverScreenshotClipboard
            )
            onQuickActionResult(.copyPopoverScreenshot, result)
            screenshotFeedback = result.isFailure ? .failed : .copied
            isCapturingScreenshot = false
            if result.isFailure { quickActionResult = result }
            let feedback = screenshotFeedback
            try? await Task.sleep(nanoseconds: 2_000_000_000)
            if screenshotFeedback == feedback {
                screenshotFeedback = .idle
            }
        }
    }

    private func quotaSection(_ overview: OverviewPresentation) -> some View {
        let localization = AppLocalizationRegistry.shared.current
        return VStack(alignment: .leading, spacing: 12) {
            if overview.provider == .codex {
                ForEach(overview.paidCredits, id: \.limitID) { credit in
                    HStack {
                        Text(credit.freshness == "fresh" ? "Credits" : localization.textValue("Credits（最后观测）"))
                        Spacer()
                        Text(PaidCreditsPresentation.balance(credit, localization: localization) + " credits")
                            .monospacedDigit()
                    }
                    .accessibilityIdentifier("popover.credits.balance")
                }
            }
            PopoverSectionTitle(
                title: "配额",
                systemImage: "gauge.with.dots.needle.67percent",
                localization: model.localization
            )
            if let notice = overview.quotaRefreshNotice {
                Label(notice, systemImage: "exclamationmark.triangle")
                    .font(.caption)
                    .foregroundStyle(.orange)
                    .accessibilityIdentifier("popover.quota.refresh-status")
            }
            if overview.quotaWindows.isEmpty {
                PulseCard { Text("尚未取得可信额度数据").foregroundStyle(.secondary) }
            } else {
                let windows = overview.provider == .cursor
                    ? overview.quotaWindows
                    : Array(overview.quotaWindows.prefix(2))
                ForEach(windows) { window in
                    let reset = QuotaResetPresentation(
                        resetsAtMS: window.resetsAtMS,
                        resetRemainingMS: window.resetRemainingMS
                    )
                    let progress = QuotaProgressPresentation(
                        remainingPercent: window.isExpired ? nil : window.displayRemainingPercent,
                        localization: localization
                    )
                    VStack(alignment: .leading, spacing: 8) {
                        HStack(alignment: .firstTextBaseline) {
                            Text(window.title).font(.system(size: 15, weight: .semibold))
                            Spacer()
                            Text(progress.percentText)
                                .font(.system(size: 14, weight: .bold, design: .rounded))
                                .monospacedDigit()
                                .foregroundStyle(quotaLevelColor(progress.level))
                        }
                        GeometryReader { geometry in
                            ZStack(alignment: .leading) {
                                Capsule().fill(.quaternary)
                                Capsule()
                                    .fill(quotaLevelColor(progress.level))
                                    .frame(width: geometry.size.width * CGFloat(progress.fraction))
                            }
                        }
                        .frame(height: 9)
                        .accessibilityLabel(localization.textValue("剩余"))
                        .accessibilityValue(progress.accessibilityValue)
                        VStack(alignment: .leading, spacing: 2) {
                            HStack(alignment: .firstTextBaseline) {
                                Text(localization.format(
                                    "%@ 剩余", progress.percentText
                                ))
                                Spacer(minLength: 12)
                                Text(localization.format("距离重置：%@", reset.remainingText))
                                    .lineLimit(1)
                            }
                            HStack(alignment: .firstTextBaseline, spacing: 12) {
                                if let pace = overview.quotaPaceWindows.first(where: { $0.id == window.id }) {
                                    Text(pace.forecastText)
                                        .fontWeight(.medium)
                                        .foregroundStyle(pace.forecastState == "at_risk" ? .orange : .secondary)
                                        .lineLimit(1)
                                        .minimumScaleFactor(0.75)
                                        .layoutPriority(1)
                                        .accessibilityIdentifier("popover.quota.pace.\(window.id)")
                                }
                                Spacer(minLength: 0)
                                Text(localization.format("重置时间：%@", reset.resetTimeText))
                                    .foregroundStyle(.secondary)
                                    .lineLimit(1)
                                    .fixedSize(horizontal: true, vertical: false)
                                    .accessibilityIdentifier("popover.quota.reset.\(window.id)")
                            }
                        }
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        if let message = window.unknownMessage {
                            Text(message)
                                .font(.caption)
                                .foregroundStyle(.orange)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }
            }
        }
    }

    private func resetCreditsSection(_ overview: OverviewPresentation) -> some View {
        let localization = model.localization
        let credits = overview.resetCredits
        return VStack(alignment: .leading, spacing: 10) {
            PopoverSectionTitle(
                title: "重置次数",
                systemImage: "clock.arrow.circlepath",
                localization: localization
            )
            Button { route = .resetCredits } label: {
                PulseCard {
                    VStack(alignment: .leading, spacing: 7) {
                        HStack {
                            Text(verbatim: localization.format(
                                "当前可用 %@",
                                optionalCount(credits.availableCount, localization: localization)
                            ))
                                .font(.system(size: 15, weight: .semibold))
                            Spacer()
                            Image(systemName: "chevron.right").foregroundStyle(.tertiary)
                        }
                        HStack {
                            Text("总剩余：\(durationText(credits.cumulativeRemainingMS))")
                            Spacer()
                            Text(nextExpiryText(credits))
                        }
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    }
                }
            }
            .contentShape(RoundedRectangle(cornerRadius: PopoverInteractionMetrics.cardCornerRadius, style: .continuous))
            .buttonStyle(InteractiveCardButtonStyle())
            .accessibilityIdentifier("popover.reset-credits")
            .focusable(true)
            .focused($focusedControl, equals: .resetCredits)
        }
    }

    private func dailyTrendSection(
		_ overview: OverviewPresentation,
		copy: DailyTrendCopy = .weekly
	) -> some View {
        let buckets = overview.weeklyUsageModelTrend
        let modelNames = dailyTrendModelNames(buckets)
        let colors = dailyTrendColors(count: modelNames.count)
        let selectedBucket = buckets.first { $0.key == selectedDailyTrendKey }
        return VStack(alignment: .leading, spacing: 10) {
            PopoverSectionTitle(
				title: copy.title,
                systemImage: "chart.bar.fill",
                localization: model.localization
            )
            PulseCard {
                if !overview.weeklyUsageAvailable {
					Text(verbatim: model.localization.textValue(copy.unavailableText))
                        .foregroundStyle(.secondary)
                } else if buckets.isEmpty {
					Text(verbatim: model.localization.textValue(copy.emptyText))
                        .foregroundStyle(.secondary)
                } else {
                    VStack(alignment: .leading, spacing: 10) {
                        HStack(alignment: .firstTextBaseline) {
                            Text(overview.weeklyUsageRangeLabel)
                            Spacer()
                            if buckets.contains(where: { !$0.breakdownAvailable }) {
                                Text("部分日期仅有总计")
                            }
                        }
                        .font(.caption2)
                        .foregroundStyle(.secondary)

                        Chart {
                                ForEach(buckets) { bucket in
                                    ForEach(bucket.segments) { segment in
                                        BarMark(
                                            x: .value("日期", segment.bucketKey),
                                            y: .value("Token", segment.tokens)
                                        )
                                        .foregroundStyle(by: .value("模型", segment.modelName))
                                        .opacity(
                                            selectedBucket == nil || selectedBucket?.key == bucket.key
                                                ? 1 : 0.3)
                                        .cornerRadius(2)
                                        .accessibilityLabel(
                                            "\(compactDailyTrendDate(segment.bucketKey)) · \(segment.modelName)"
                                        )
                                        .accessibilityValue(
                                            TokenQuantityFormatter.stringWithUnit(segment.tokens)
                                        )
                                    }
                                    if bucket.totalTokens > 0 {
                                        PointMark(
                                            x: .value("日期", bucket.key),
                                            y: .value("总计", bucket.totalTokens)
                                        )
                                        .foregroundStyle(.clear)
                                        .symbolSize(0)
                                        .annotation(position: .top, spacing: 3) {
                                            Text(TokenQuantityFormatter.compactString(bucket.totalTokens))
                                                .font(.system(size: 9, weight: .semibold, design: .rounded))
                                                .monospacedDigit()
                                                .foregroundStyle(.secondary)
                                        }
                                        .accessibilityHidden(true)
                                    }
                                }
                                if let selectedBucket {
                                    RuleMark(x: .value("选中日期", selectedBucket.key))
                                        .foregroundStyle(Color.secondary.opacity(0.55))
                                        .lineStyle(StrokeStyle(lineWidth: 1, dash: [4, 4]))
                                        .accessibilityHidden(true)
                                }
                        }
                        .chartForegroundStyleScale(domain: modelNames, range: colors)
                        .chartYAxis {
                            AxisMarks(position: .trailing, values: .automatic(desiredCount: 3)) { value in
                                AxisGridLine().foregroundStyle(.quaternary)
                                AxisValueLabel {
                                    if let value = value.as(Int64.self) {
                                        Text(TokenQuantityFormatter.compactString(value))
                                    }
                                }
                            }
                        }
                        .chartXAxis {
                            AxisMarks(values: buckets.map(\.key)) { value in
                                AxisValueLabel {
                                    if let value = value.as(String.self) {
                                        Text(compactDailyTrendDate(value))
                                    }
                                }
                            }
                        }
                        .chartLegend(.hidden)
                        .chartXSelection(value: $selectedDailyTrendKey)
                        .chartOverlay { proxy in
                            GeometryReader { geometry in
                                Rectangle()
                                    .fill(.clear)
                                    .contentShape(Rectangle())
                                    .onContinuousHover { phase in
                                        switch phase {
                                        case .active(let location):
                                            guard let plotFrame = proxy.plotFrame else {
                                                selectedDailyTrendKey = nil
                                                return
                                            }
                                            let plotRect = geometry[plotFrame]
                                            guard plotRect.contains(location) else {
                                                selectedDailyTrendKey = nil
                                                return
                                            }
                                            selectedDailyTrendKey = proxy.value(
                                                atX: location.x - plotRect.origin.x,
                                                as: String.self
                                            )
                                        case .ended:
                                            selectedDailyTrendKey = nil
                                        }
                                    }
                            }
                        }
                        .frame(height: 142)

                        if let selectedBucket {
                            dailyTrendHoverDetail(
                                selectedBucket,
                                modelNames: modelNames,
                                colors: colors
                            )
                            .allowsHitTesting(false)
                            .transition(.opacity)
                        } else {
                            LazyVGrid(
								columns: [GridItem(.flexible())],
                                alignment: .leading,
                                spacing: 6
                            ) {
                                ForEach(Array(modelNames.enumerated()), id: \.element) { index, name in
                                    HStack(spacing: 5) {
										Circle()
											.fill(colors[index])
											.frame(width: 7, height: 7)
                                        Text(name)
                                            .font(.caption2)
                                            .foregroundStyle(.secondary)
                                            .lineLimit(1)
											.minimumScaleFactor(0.8)
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("popover.daily-trend")
    }

    private func dailyTrendModelNames(_ buckets: [UsageModelTrendBucket]) -> [String] {
        var names: [String] = []
        var seen = Set<String>()
        for bucket in buckets {
            for segment in bucket.segments where seen.insert(segment.modelName).inserted {
                names.append(segment.modelName)
            }
        }
        return names
    }

    private func dailyTrendColors(count: Int) -> [Color] {
        let palette: [Color] = [.blue, .green, .orange, .purple, .pink, .teal, .indigo, .mint]
        return (0..<count).map { palette[$0 % palette.count] }
    }

    private func dailyTrendHoverDetail(
        _ bucket: UsageModelTrendBucket,
        modelNames: [String],
        colors: [Color]
    ) -> some View {
        let shape = RoundedRectangle(cornerRadius: 10, style: .continuous)
        let localization = AppLocalizationRegistry.shared.current
        let totalText = TokenQuantityFormatter.stringWithUnit(
            bucket.totalTokens, compact: true, localization: localization
        )
        return VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(compactDailyTrendDate(bucket.key))
                    .font(.system(size: 12, weight: .bold))
                Spacer(minLength: 12)
                Text(localization.format("token.total", totalText))
                    .font(.caption2.monospacedDigit())
                    .foregroundStyle(.secondary)
            }
            Divider()
            TokenBreakdownView(tokens: bucket.tokenBreakdown, style: .compact)
            Divider()
            LazyVGrid(
                columns: [GridItem(.flexible()), GridItem(.flexible())],
                alignment: .leading,
                spacing: 7
            ) {
                ForEach(bucket.segments) { segment in
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 5) {
                            Image(systemName: "circle.fill")
                                .font(.system(size: 6))
                                .foregroundStyle(dailyTrendColor(
                                    for: segment.modelName,
                                    modelNames: modelNames,
                                    colors: colors
                                ))
                            Text(segment.modelName)
                                .font(.caption2)
                                .lineLimit(1)
                        }
                        Text(
                            "\(TokenQuantityFormatter.compactString(segment.tokens)) · "
                                + dailyTrendShareText(segment.tokens, total: bucket.totalTokens)
                        )
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(.secondary)
                        .padding(.leading, 11)
                    }
                }
            }
        }
        .padding(9)
        .frame(maxWidth: .infinity)
        .background(.primary.opacity(0.035), in: shape)
        .overlay(shape.strokeBorder(.primary.opacity(0.1), lineWidth: 1))
        .accessibilityElement(children: .combine)
        .accessibilityLabel(
            localization.format(
                "token.activity.total",
                compactDailyTrendDate(bucket.key),
                TokenQuantityFormatter.stringWithUnit(
                    bucket.totalTokens, localization: localization
                )
            )
        )
    }

    private func dailyTrendColor(
        for modelName: String,
        modelNames: [String],
        colors: [Color]
    ) -> Color {
        guard let index = modelNames.firstIndex(of: modelName), colors.indices.contains(index) else {
            return .secondary
        }
        return colors[index]
    }

    private func dailyTrendShareText(_ tokens: Int64, total: Int64) -> String {
        let localization = AppLocalizationRegistry.shared.current
        guard total > 0 else { return localization.percent(0) }
        return localization.percent(
            Double(tokens) / Double(total) * 100
        )
    }

    private func compactDailyTrendDate(_ key: String) -> String {
        let parts = key.split(separator: "-")
        guard parts.count == 3, let month = Int(parts[1]), let day = Int(parts[2]) else {
            return key
        }
        return "\(month)/\(day)"
    }

    private func costSection(_ overview: OverviewPresentation) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            PopoverSectionTitle(
                title: "API 等价成本",
                systemImage: "dollarsign.circle",
                localization: model.localization
            )
            PulseCard {
                VStack(alignment: .leading, spacing: 6) {
                    HStack(alignment: .firstTextBaseline) {
                        Text(metricText(overview.estimatedCost, cost: true))
                            .font(.system(size: 20, weight: .bold, design: .rounded))
                            .monospacedDigit()
                        Spacer()
                        Text(overview.usageRangeLabel).font(.caption).foregroundStyle(.secondary)
                    }
                    TokenBreakdownView(tokens: overview.tokenBreakdown, style: .compact)
                    Text("本地会话估算")
                        .font(.caption2)
                        .foregroundStyle(.tertiary)
                }
            }
        }
    }

    private func projectRankingSection(
		_ overview: OverviewPresentation,
		copy: ProjectRankingCopy = .weekly
	) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            PopoverSectionTitle(
                title: copy.title,
                systemImage: "chart.bar.xaxis",
                localization: model.localization
            )
            PulseCard(padding: 0) {
                if !overview.weeklyProjectRankingAvailable {
					Text(verbatim: model.localization.textValue(copy.unavailableText))
                        .foregroundStyle(.secondary)
                        .padding(12)
                } else if overview.weeklyProjectRanking.isEmpty {
					Text(verbatim: model.localization.textValue(copy.emptyText))
                        .foregroundStyle(.secondary)
                        .padding(12)
                } else {
                    VStack(spacing: 0) {
                        ForEach(Array(overview.weeklyProjectRanking.enumerated()), id: \.element.id) { index, project in
                            HStack(spacing: 10) {
                                Text("\(index + 1)")
                                    .font(.caption.bold())
                                    .foregroundStyle(.secondary)
                                    .frame(width: 18)
                                VStack(alignment: .leading, spacing: 3) {
                                    Text(project.title).font(.system(size: 13, weight: .semibold)).lineLimit(1)
									Text(verbatim: model.localization.textValue(copy.periodLabel))
                                        .font(.caption2)
                                        .foregroundStyle(.secondary)
                                        .lineLimit(1)
                                }
                                Spacer(minLength: 8)
                                Text(metricText(project.tokens))
                                    .font(.caption.weight(.semibold))
                                    .monospacedDigit()
                                    .foregroundStyle(.secondary)
                            }
                            .padding(.horizontal, 12)
                            .padding(.vertical, 9)
                            if index < overview.weeklyProjectRanking.count - 1 {
                                Divider().padding(.leading, 29)
                            }
                        }
                    }
                }
            }
        }
    }

    private func nextExpiryText(_ credits: ResetCreditsPresentation) -> String {
        let localization = AppLocalizationRegistry.shared.current
        return credits.nextExpiresAtMS == nil
            ? localization.textValue("无近期到期")
            : localization.format("最近到期 %@", minimumRemainingText(credits))
    }
}

private struct DailyTrendCopy {
	let title: String
	let unavailableText: String
	let emptyText: String

	static let weekly = Self(
		title: "本周每日 Token",
		unavailableText: "本周用量趋势暂时不可用",
		emptyText: "本周还没有每日用量"
	)
	static let monthly = Self(
		title: "本月每日 Token",
		unavailableText: "本月用量趋势暂时不可用",
		emptyText: "本月还没有每日用量"
	)
	static let lastSevenDays = Self(
		title: "近 7 天每日 Token",
		unavailableText: "近 7 天用量趋势暂时不可用",
		emptyText: "近 7 天还没有每日用量"
	)
	static let currentPeriod = Self(
		title: "每日 Token",
		unavailableText: "当前额度周期用量趋势暂时不可用",
		emptyText: "当前额度周期还没有每日用量"
	)
}

private struct ProjectRankingCopy {
	let title: String
	let periodLabel: String
	let unavailableText: String
	let emptyText: String

	static let weekly = Self(
		title: "本周项目 Token 排行",
		periodLabel: "周额度周期",
		unavailableText: "周额度项目排行暂时不可用",
		emptyText: "本周暂无已归类项目用量"
	)
	static let monthly = Self(
		title: "本月项目 Token 排行",
		periodLabel: "月额度周期",
		unavailableText: "月额度项目排行暂时不可用",
		emptyText: "本月暂无已归类项目用量"
	)
	static let lastSevenDays = Self(
		title: "近 7 天项目 Token 排行",
		periodLabel: "近 7 天",
		unavailableText: "近 7 天项目排行暂时不可用",
		emptyText: "近 7 天暂无已归类项目用量"
	)
	static let currentPeriod = Self(
		title: "项目 Token 排行",
		periodLabel: "当前额度周期",
		unavailableText: "当前额度周期项目排行暂时不可用",
		emptyText: "当前额度周期暂无已归类项目用量"
	)
}

private enum PopoverRoute {
    case main
    case resetCredits
    case displaySettings
}

private enum PopoverFocusTarget: Hashable {
    case openOverview
    case refresh
    case openProject
    case copyPopoverScreenshot
    case resetCredits
    case settings
    case quit
}

private enum PopoverScreenshotFeedback: Equatable {
    case idle
    case copied
    case failed

    var systemImage: String {
        switch self {
        case .idle: "camera"
        case .copied: "checkmark"
        case .failed: "exclamationmark.triangle"
        }
    }

    var title: String {
        switch self {
        case .idle: "复制 Popover 完整截图"
        case .copied: "Popover 完整截图已复制"
        case .failed: "复制失败，请重试"
        }
    }
}

private struct RefreshArrowSymbol: View {
    let isAnimating: Bool

    var body: some View {
        TimelineView(.animation(minimumInterval: 1 / 30, paused: !isAnimating)) { context in
            Image(systemName: "arrow.triangle.2.circlepath")
                .rotationEffect(.degrees(rotationAngle(at: context.date)))
        }
    }

    private func rotationAngle(at date: Date) -> Double {
        guard isAnimating else { return 0 }
        let duration = 0.8
        return date.timeIntervalSinceReferenceDate
            .truncatingRemainder(dividingBy: duration) / duration * 360
    }
}

private struct PopoverHeader: View {
	let selectedProvider: AgentProvider?
    let enabledProviders: [AgentProvider]
	let onSelectProvider: (AgentProvider) -> Void
    let accountSummary: PopoverAccountSummaryPresentation?
    let accountFallbackText: String
    let captureSource: PopoverCaptureSource
    let isPrivacyHidden: Bool
    let maskAccountEmail: Bool
    let screenshotFeedback: PopoverScreenshotFeedback
    let onOpenProject: @MainActor () -> Void
    let onCopyPopoverScreenshot: @MainActor () -> Void
    let focusedControl: FocusState<PopoverFocusTarget?>.Binding
    let onOpen: @MainActor () -> Void
    let onRefresh: @MainActor () -> Void
    let canRefresh: Bool
    let isRefreshing: Bool

    var body: some View {
		HStack(alignment: .top, spacing: 0) {
			VStack(alignment: .leading, spacing: 6) {
                if enabledProviders.isEmpty {
                    Text("尚未启用客户端")
                        .font(.headline)
                        .accessibilityIdentifier("popover.provider-empty")
                } else {
				Picker("客户端", selection: Binding(
					get: { selectedProvider },
					set: { provider in
                        if let provider {
                            onSelectProvider(provider)
                        }
                    }
				)) {
					ForEach(enabledProviders) { provider in
						Text(provider.title).tag(Optional(provider))
					}
				}
				.labelsHidden()
				.pickerStyle(.menu)
				.controlSize(.small)
				.fixedSize()
				.accessibilityIdentifier("popover.provider-picker")
                }
                if selectedProvider != nil {
				PopoverAccountCapsule(
					summary: accountSummary,
					fallbackText: accountFallbackText,
					captureSource: captureSource,
					isPrivacyHidden: isPrivacyHidden,
					maskAccountEmail: maskAccountEmail
				)
                }
			}
            Spacer(minLength: 12)
            HStack(spacing: 4) {
                PopoverHeaderButton(
                    title: "打开 GitHub 项目主页",
                    identifier: "popover.open-project",
                    target: .openProject,
                    focusedControl: focusedControl,
                    action: onOpenProject
                ) {
                    GitHubMarkShape().fill(.primary)
                }

                Rectangle()
                    .fill(Color.primary.opacity(0.14))
                    .frame(
                        width: 1,
                        height: PopoverInteractionMetrics.headerDividerHeight
                    )
                    .padding(.horizontal, 2)
                    .accessibilityHidden(true)

                PopoverHeaderButton(
                    title: screenshotFeedback.title,
                    identifier: "popover.copy-screenshot",
                    target: .copyPopoverScreenshot,
                    focusedControl: focusedControl,
                    action: onCopyPopoverScreenshot
                ) {
                    Image(systemName: screenshotFeedback.systemImage)
                }

                PopoverHeaderButton(
                    title: isRefreshing ? "正在刷新本地数据" : "刷新本地数据",
                    identifier: "popover.refresh",
                    target: .refresh,
                    focusedControl: focusedControl,
                    isEnabled: canRefresh,
                    action: onRefresh
                ) {
                    RefreshArrowSymbol(isAnimating: isRefreshing)
                }

                PopoverHeaderButton(
                    title: "打开主窗口",
                    identifier: "popover.open-overview",
                    target: .openOverview,
                    focusedControl: focusedControl,
                    action: onOpen
                ) {
                    Image(systemName: "rectangle.split.2x1")
                }
            }
        }
        .padding(.horizontal, 18)
        .padding(.vertical, 12)
        .nativeGlass(in: Rectangle())
    }
}

private struct PopoverAccountCapsule: View {
    let summary: PopoverAccountSummaryPresentation?
    let fallbackText: String
    let captureSource: PopoverCaptureSource
    let isPrivacyHidden: Bool
    let maskAccountEmail: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            if let summary, summary.availability == .available {
                HStack(spacing: 4) {
                    Text(summary.planText)
                    if summary.emailText != "--" && !summary.emailText.isEmpty {
                        Text(
                            maskAccountEmail
                                ? PopoverAccountEmailMasker.mask(summary.emailText)
                                : summary.emailText
                        )
                        .lineLimit(1)
                        .truncationMode(.middle)
                    }
                }
            } else {
                Text(summary?.accessibilityLabel ?? fallbackText)
            }
            if let secondary = summary?.secondaryText {
                Text(secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
        }
        .opacity(isPrivacyHidden ? 0 : 1)
        .overlay {
            if isPrivacyHidden {
                Image(systemName: "eye.slash")
                    .accessibilityHidden(true)
            }
        }
        .font(.caption)
        .foregroundStyle(.orange)
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .background(Color.orange.opacity(0.14), in: Capsule())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(
            isPrivacyHidden
                ? localizedCopy("截图中账号、套餐与订阅日期信息已隐藏")
                : summary?.accessibilityLabel ?? fallbackText
        )
        .accessibilityIdentifier("popover.account-summary")
        .background(
            PopoverPrivacyRenderProbe(
                source: captureSource,
                isPrivacyHidden: isPrivacyHidden
            )
            .allowsHitTesting(false)
        )
    }
}

private struct ResetCreditsDetailView: View {
    let overview: OverviewPresentation?
    let onBack: () -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                PopoverBackButton(onBack: onBack)
                if let credits = overview?.resetCredits {
                    HStack(alignment: .firstTextBaseline) {
                        VStack(alignment: .leading, spacing: 3) {
                            Text("重置次数").font(.title2.bold())
                            Text("更新于 \(credits.lastSuccessAtMS.map(relativeTimestamp) ?? "--")")
                                .font(.caption).foregroundStyle(.secondary)
                        }
                        Spacer()
                        VStack(alignment: .trailing, spacing: 2) {
                            Text(optionalCount(credits.availableCount))
                                .font(.title2.bold().monospacedDigit())
                            Text("当前可用").font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible())], spacing: 10) {
                        SummaryTile(label: "可用", value: optionalCount(credits.availableCount), color: .green)
                        SummaryTile(label: "总剩余", value: durationText(credits.cumulativeRemainingMS), color: .blue)
                        SummaryTile(label: "最近到期", value: minimumRemainingText(credits), color: .orange)
                    }
                    PulseCard {
                        Text("接口仅提供当前库存；已使用的次数可能不再出现在后续响应中。")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    VStack(alignment: .leading, spacing: 10) {
                        Text("次数").font(.headline)
                        switch credits.inventoryState {
                        case .unknown:
                            PulseCard { Text("重置次数暂时无法获取。").foregroundStyle(.orange) }
                        case .empty:
                            PulseCard { Text("当前没有可用重置次数").foregroundStyle(.secondary) }
                        case .available:
                            ForEach(Array(credits.items.enumerated()), id: \.element.id) { index, item in
                                PulseCard {
                                    HStack(alignment: .top) {
                                        VStack(alignment: .leading, spacing: 4) {
                                            Text("次数 \(index + 1)").font(.system(size: 13, weight: .semibold))
                                            Text(item.expiresAtMS.map { "到期：\(absoluteTimestamp($0))" } ?? "到期：--")
                                                .font(.caption).foregroundStyle(.secondary)
                                        }
                                        Spacer()
                                        VStack(alignment: .trailing, spacing: 4) {
                                            StatusCapsule(status: item.status)
                                            Text(item.remainingMS.map(durationText) ?? "--")
                                                .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                                        }
                                    }
                                }
                            }
                        }
                    }
                } else {
                    Text("重置次数").font(.title2.bold())
                    ProgressView().frame(maxWidth: .infinity, minHeight: 480)
                }
            }
            .padding(18)
        }
        .scrollIndicators(.hidden)
    }
}

private struct StatusDisplaySettingsView: View {
    @ObservedObject var preferences: StatusBarDisplayPreferences
    let localization: AppLocalization
    let onBack: () -> Void
    let onOpenSettings: () -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                PopoverBackButton(onBack: onBack)
                VStack(alignment: .leading, spacing: 3) {
                    Text("显示设置").font(.title2.bold())
                    Text("状态栏与弹窗内容").font(.caption).foregroundStyle(.secondary)
                }
                VStack(alignment: .leading, spacing: 10) {
                    Text("状态栏样式").font(.headline)
                    Picker("状态栏样式", selection: $preferences.style) {
                        ForEach(StatusBarStyle.allCases) { style in
                            Text(verbatim: style.title(localization: localization)).tag(style)
                        }
                    }
                    .pickerStyle(.menu)
                    .labelsHidden()
                    .frame(maxWidth: .infinity, minHeight: PopoverInteractionMetrics.minimumHitTarget, alignment: .leading)
                    .contentShape(Rectangle())
                    .accessibilityIdentifier("popover.status-style")
                    Text("三种样式均显示真实额度周期剩余与同周期 Token；范围无法对齐时用量显示 --。")
                        .font(.caption).foregroundStyle(.secondary)
                }
                PulseCard {
                    VStack(alignment: .leading, spacing: 14) {
                        SettingsToggle(identifier: "cost-summary", title: "显示 API 成本摘要", subtitle: "当前周额度周期的本地 API 等价估算", value: $preferences.showCostSummary)
                        Divider()
                        SettingsToggle(identifier: "project-ranking", title: "显示项目排行", subtitle: "按当前额度周期展示 Token 前 5 的已归类项目", value: $preferences.showProjectRanking)
                        Divider()
                        SettingsToggle(identifier: "mask-account-email", title: "隐藏账号邮箱", subtitle: "在弹窗顶部账号胶囊中对邮箱地址进行脱敏显示", value: $preferences.maskAccountEmail)
                    }
                }
                Button(action: onOpenSettings) {
                    Label("打开完整设置", systemImage: "gearshape")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(NativeGlassButtonStyle())
                .accessibilityIdentifier("popover.open-settings")
            }
            .padding(18)
        }
        .scrollIndicators(.hidden)
    }
}

private struct SettingsToggle: View {
    let identifier: String
    let title: String
    let subtitle: String
    @Binding var value: Bool

    var body: some View {
        Toggle(isOn: $value) {
            VStack(alignment: .leading, spacing: 3) {
                Text(localizedCopy(title)).font(.system(size: 13, weight: .semibold))
                Text(localizedCopy(subtitle)).font(.caption).foregroundStyle(.secondary)
            }
        }
        .toggleStyle(.switch)
        .padding(.vertical, 4)
        .frame(maxWidth: .infinity, minHeight: PopoverInteractionMetrics.minimumHitTarget, alignment: .leading)
        .contentShape(Rectangle())
        .accessibilityIdentifier("popover.toggle.\(identifier)")
    }
}

private struct PopoverBackButton: View {
    let onBack: () -> Void

    var body: some View {
        Button(action: onBack) { Label("返回", systemImage: "chevron.left") }
            .buttonStyle(NativeGlassButtonStyle())
            .accessibilityIdentifier("popover.back")
    }
}

private struct PopoverFooter: View {
    let onSettings: () -> Void
    let onQuit: @MainActor () -> Void
    let focusedControl: FocusState<PopoverFocusTarget?>.Binding

    var body: some View {
        HStack {
            Button(action: onSettings) { Label("设置", systemImage: "slider.horizontal.3") }
                .accessibilityIdentifier("popover.settings")
                .focusable(true)
                .focused(focusedControl, equals: .settings)
            Spacer()
            Button(action: onQuit) { Label("退出", systemImage: "power") }
                .accessibilityIdentifier("popover.quit")
                .focusable(true)
                .focused(focusedControl, equals: .quit)
        }
        .buttonStyle(NativeGlassButtonStyle())
        .padding(.horizontal, 18)
        .padding(.vertical, 12)
        .nativeGlass(in: Rectangle())
    }
}

private struct PopoverSectionTitle: View {
    let title: String
    let systemImage: String
    let localization: AppLocalization

    var body: some View {
        Label {
            Text(verbatim: localization.textValue(title))
        } icon: {
            Image(systemName: systemImage)
        }
            .font(.system(size: 14, weight: .bold))
    }
}

private struct PulseCard<Content: View>: View {
    @Environment(\.controlActiveState) private var controlActiveState
    let padding: CGFloat
    @ViewBuilder let content: Content

    init(padding: CGFloat = 12, @ViewBuilder content: () -> Content) {
        self.padding = padding
        self.content = content()
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: PopoverInteractionMetrics.cardCornerRadius, style: .continuous)
        content
            .padding(padding)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(cardFill, in: shape)
            .nativeGlass(in: shape)
            .overlay(shape.strokeBorder(cardBorder, lineWidth: 1))
            .contentShape(shape)
    }

    private var cardFill: Color {
        .primary.opacity(controlActiveState == .inactive ? 0.065 : 0.03)
    }

    private var cardBorder: Color {
        .primary.opacity(controlActiveState == .inactive ? 0.18 : 0.1)
    }
}

private struct SummaryTile: View {
    let label: String
    let value: String
    let color: Color

    var body: some View {
        PulseCard {
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 6) {
                    Circle().fill(color).frame(width: 7, height: 7)
                    Text(localizedCopy(label))
                }
                    .font(.caption).foregroundStyle(.secondary)
                Text(value).font(.system(size: 15, weight: .bold, design: .rounded)).monospacedDigit()
            }
        }
    }
}

private struct StatusCapsule: View {
    let status: String

    var body: some View {
        Text(localizedCopy(statusTitle))
            .font(.caption2.bold())
            .padding(.horizontal, 7)
            .padding(.vertical, 3)
            .background(statusColor.opacity(0.2), in: Capsule())
            .foregroundStyle(statusColor)
    }

    private var statusTitle: String {
        switch status {
        case "available": "可用"
        case "redeemed", "used": "已使用"
        case "expired": "已过期"
        default: "未知"
        }
    }

    private var statusColor: Color {
        status == "available" ? .green : (status == "expired" ? .secondary : .orange)
    }
}

private struct PopoverHeaderButton<Label: View>: View {
    let title: String
    let identifier: String
    let target: PopoverFocusTarget
    let focusedControl: FocusState<PopoverFocusTarget?>.Binding
    let isEnabled: Bool
    let action: @MainActor () -> Void
    let label: Label
    @State private var isHovered = false

    init(
        title: String,
        identifier: String,
        target: PopoverFocusTarget,
        focusedControl: FocusState<PopoverFocusTarget?>.Binding,
        isEnabled: Bool = true,
        action: @escaping @MainActor () -> Void,
        @ViewBuilder label: () -> Label
    ) {
        self.title = title
        self.identifier = identifier
        self.target = target
        self.focusedControl = focusedControl
        self.isEnabled = isEnabled
        self.action = action
        self.label = label()
    }

    var body: some View {
        let localizedTitle = localizedCopy(title)
        Button(action: action) {
            label
                .frame(
                    width: PopoverInteractionMetrics.headerIconSize,
                    height: PopoverInteractionMetrics.headerIconSize
                )
        }
        .buttonStyle(PopoverHeaderButtonStyle(
            isHovered: isHovered,
            isFocused: focusedControl.wrappedValue == target
        ))
        .disabled(!isEnabled)
        .opacity(isEnabled ? 1 : 0.35)
        .frame(
            width: PopoverInteractionMetrics.minimumHitTarget,
            height: PopoverInteractionMetrics.minimumHitTarget
        )
        .contentShape(Circle())
        .padding(-PopoverInteractionMetrics.headerHitSlop)
        .onHover { isHovered = $0 }
        .help(localizedTitle)
        .accessibilityLabel(localizedTitle)
        .accessibilityIdentifier(identifier)
        .focusable(true)
        .focused(focusedControl, equals: target)
        .focusEffectDisabled()
        .onKeyPress(.return) {
            guard isEnabled else { return .ignored }
            action()
            return .handled
        }
        .onKeyPress(.space) {
            guard isEnabled else { return .ignored }
            action()
            return .handled
        }
    }
}

private struct PopoverHeaderButtonStyle: ButtonStyle {
    let isHovered: Bool
    let isFocused: Bool

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .frame(
                width: PopoverInteractionMetrics.headerButtonDiameter,
                height: PopoverInteractionMetrics.headerButtonDiameter
            )
            .background {
                Circle()
                    .fill(Color.primary.opacity(backgroundOpacity(
                        pressed: configuration.isPressed
                    )))
            }
            .overlay {
                if isFocused {
                    Circle()
                        .strokeBorder(Color.primary.opacity(0.42), lineWidth: 1)
                }
            }
            .contentShape(Circle())
    }

    private func backgroundOpacity(pressed: Bool) -> Double {
        if pressed { return 0.16 }
        if isFocused { return 0.1 }
        return isHovered ? 0.08 : 0
    }
}

private struct GitHubMarkShape: Shape {
    func path(in rect: CGRect) -> Path {
        let scale = min(rect.width / 98, rect.height / 96)
        let origin = CGPoint(
            x: rect.midX - 49 * scale,
            y: rect.midY - 48 * scale
        )
        func point(_ x: CGFloat, _ y: CGFloat) -> CGPoint {
            CGPoint(x: origin.x + x * scale, y: origin.y + y * scale)
        }

        var path = Path()
        path.move(to: point(41.4395, 69.3848))
        path.addCurve(
            to: point(19.9062, 46.9902),
            control1: point(28.8066, 67.8535),
            control2: point(19.9062, 58.7617)
        )
        path.addCurve(
            to: point(24.5, 33.5918),
            control1: point(19.9062, 42.2051),
            control2: point(21.6289, 37.0371)
        )
        path.addCurve(
            to: point(24.8828, 20.959),
            control1: point(23.2559, 30.4336),
            control2: point(23.4473, 23.7344)
        )
        path.addCurve(
            to: point(36.9414, 25.2656),
            control1: point(28.7109, 20.4805),
            control2: point(33.8789, 22.4902)
        )
        path.addCurve(
            to: point(49.0957, 23.543),
            control1: point(40.5781, 24.1172),
            control2: point(44.4062, 23.543)
        )
        path.addCurve(
            to: point(61.0586, 25.1699),
            control1: point(53.7852, 23.543),
            control2: point(57.6133, 24.1172)
        )
        path.addCurve(
            to: point(73.1172, 20.959),
            control1: point(64.0254, 22.4902),
            control2: point(69.2891, 20.4805)
        )
        path.addCurve(
            to: point(73.4043, 33.4961),
            control1: point(74.457, 23.543),
            control2: point(74.6484, 30.2422)
        )
        path.addCurve(
            to: point(78.0937, 46.9902),
            control1: point(76.4668, 37.1328),
            control2: point(78.0937, 42.0137)
        )
        path.addCurve(
            to: point(56.3691, 69.2891),
            control1: point(78.0937, 58.7617),
            control2: point(69.1934, 67.6621)
        )
        path.addCurve(
            to: point(61.8242, 81.252),
            control1: point(59.623, 71.3945),
            control2: point(61.8242, 75.9883)
        )
        path.addLine(to: point(61.8242, 91.2051))
        path.addCurve(
            to: point(67.0879, 94.5547),
            control1: point(61.8242, 94.0762),
            control2: point(64.2168, 95.7031)
        )
        path.addCurve(
            to: point(98, 49.1914),
            control1: point(84.4102, 87.9512),
            control2: point(98, 70.6289)
        )
        path.addCurve(
            to: point(48.9043, 0),
            control1: point(98, 22.1074),
            control2: point(75.9883, 0)
        )
        path.addCurve(
            to: point(0, 49.1914),
            control1: point(21.8203, 0),
            control2: point(0, 22.1074)
        )
        path.addCurve(
            to: point(31.6777, 94.6504),
            control1: point(0, 70.4375),
            control2: point(13.4941, 88.0469)
        )
        path.addCurve(
            to: point(36.75, 91.3008),
            control1: point(34.2617, 95.6074),
            control2: point(36.75, 93.8848)
        )
        path.addLine(to: point(36.75, 83.6445))
        path.addCurve(
            to: point(32.1562, 84.6016),
            control1: point(35.4102, 84.2188),
            control2: point(33.6875, 84.6016)
        )
        path.addCurve(
            to: point(19.4277, 74.7441),
            control1: point(25.8398, 84.6016),
            control2: point(22.1074, 81.1563)
        )
        path.addCurve(
            to: point(15.0254, 70.3418),
            control1: point(18.375, 72.1602),
            control2: point(17.2266, 70.6289)
        )
        path.addCurve(
            to: point(13.4941, 69.1934),
            control1: point(13.877, 70.2461),
            control2: point(13.4941, 69.7676)
        )
        path.addCurve(
            to: point(17.3223, 67.1836),
            control1: point(13.4941, 68.0449),
            control2: point(15.4082, 67.1836)
        )
        path.addCurve(
            to: point(24.9785, 72.4473),
            control1: point(20.0977, 67.1836),
            control2: point(22.4902, 68.9063)
        )
        path.addCurve(
            to: point(31.2949, 76.4668),
            control1: point(26.8926, 75.2227),
            control2: point(28.9023, 76.4668)
        )
        path.addCurve(
            to: point(37.4199, 73.4043),
            control1: point(33.6875, 76.4668),
            control2: point(35.2187, 75.6055)
        )
        path.addCurve(
            to: point(41.4395, 69.3848),
            control1: point(39.0469, 71.7773),
            control2: point(40.291, 70.3418)
        )
        path.closeSubpath()
        return path
    }
}

private struct NativeGlassButtonStyle: ButtonStyle {
    @Environment(\.controlActiveState) private var controlActiveState
    @Environment(\.isEnabled) private var isEnabled

    func makeBody(configuration: Configuration) -> some View {
        let shape = RoundedRectangle(cornerRadius: 8, style: .continuous)
        configuration.label
            .font(.system(size: 13, weight: .medium))
            .padding(.horizontal, 10)
            .frame(height: PopoverInteractionMetrics.compactButtonVisualHeight)
            .foregroundStyle(.primary)
            .background(buttonFill, in: shape)
            .nativeGlass(in: shape)
            .overlay(shape.fill(configuration.isPressed ? Color.primary.opacity(0.08) : .clear))
            .overlay(shape.strokeBorder(buttonBorder, lineWidth: 1))
            .scaleEffect(configuration.isPressed ? 0.97 : 1)
            .opacity(isEnabled ? (configuration.isPressed ? 0.76 : 1) : 0.5)
            .frame(minHeight: PopoverInteractionMetrics.minimumHitTarget)
            .contentShape(Rectangle())
            .padding(.vertical, -PopoverInteractionMetrics.compactButtonHitSlop)
            .animation(.easeOut(duration: 0.08), value: configuration.isPressed)
    }

    private var buttonFill: Color {
        .primary.opacity(controlActiveState == .inactive ? 0.075 : 0.04)
    }

    private var buttonBorder: Color {
        .primary.opacity(controlActiveState == .inactive ? 0.22 : 0.12)
    }
}

private struct InteractiveCardButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .modifier(InteractiveFeedbackModifier(
                shape: RoundedRectangle(cornerRadius: PopoverInteractionMetrics.cardCornerRadius, style: .continuous),
                isPressed: configuration.isPressed
            ))
    }
}

private struct InteractiveFeedbackModifier<S: InsettableShape>: ViewModifier {
    @Environment(\.isEnabled) private var isEnabled
    let shape: S
    let isPressed: Bool

    func body(content: Content) -> some View {
        content
            .overlay(shape.fill(isPressed ? Color.primary.opacity(0.08) : .clear))
            .contentShape(shape)
            .scaleEffect(isPressed ? 0.995 : 1)
            .opacity(isEnabled ? 1 : 0.55)
            .animation(.easeOut(duration: 0.08), value: isPressed)
    }
}

private struct NativePopoverBackdrop: View {
    @Environment(\.controlActiveState) private var controlActiveState

    var body: some View {
        Rectangle()
            .fill(Color.primary.opacity(controlActiveState == .inactive ? 0.025 : 0))
            .nativeGlass(in: Rectangle())
            .ignoresSafeArea()
    }
}

private enum PopoverInteractionMetrics {
    static let minimumHitTarget: CGFloat = 44
    static let headerButtonDiameter: CGFloat = 30
    static let headerIconSize: CGFloat = 16
    static let headerDividerHeight: CGFloat = 18
    static let headerHitSlop = (minimumHitTarget - headerButtonDiameter) / 2
    static let compactButtonVisualHeight: CGFloat = 28
    static let compactButtonHitSlop = (minimumHitTarget - compactButtonVisualHeight) / 2
    static let cardCornerRadius: CGFloat = 12
}

private struct NativeGlassModifier<S: Shape>: ViewModifier {
    let shape: S

    @ViewBuilder
    func body(content: Content) -> some View {
        if #available(macOS 26.0, *) {
            content.glassEffect(.regular, in: shape)
        } else {
            content.background(.ultraThinMaterial, in: shape)
        }
    }
}

private extension View {
    func nativeGlass<S: Shape>(in shape: S) -> some View {
        modifier(NativeGlassModifier(shape: shape))
    }
}

@MainActor
private func writePopoverScreenshotClipboard(_ text: String, _ png: Data) -> Bool {
    PopoverPasteboardPayload.write(text: text, png: png, to: .general)
}

private func optionalCount(
    _ value: Int64?,
    localization: AppLocalization = AppLocalizationRegistry.shared.current
) -> String {
    value.map { localization.number($0) } ?? "--"
}

private func durationText(_ milliseconds: Int64?) -> String {
    guard let milliseconds, milliseconds >= 0 else { return "--" }
    return ProductCopy.duration(
        milliseconds: milliseconds, localization: AppLocalizationRegistry.shared.current
    )
}

private func relativeTimestamp(_ milliseconds: Int64) -> String {
    guard milliseconds > 0 else {
        return AppLocalizationRegistry.shared.current.textValue("时间未知")
    }
    let formatter = RelativeDateTimeFormatter()
    formatter.unitsStyle = .short
    formatter.locale = AppLocalizationRegistry.shared.current.locale
    return formatter.localizedString(for: Date(timeIntervalSince1970: Double(milliseconds) / 1_000), relativeTo: Date())
}

private func absoluteTimestamp(_ milliseconds: Int64) -> String {
    guard milliseconds > 0 else { return "--" }
    return Date(timeIntervalSince1970: Double(milliseconds) / 1_000).formatted(
        .dateTime.year().month().day().hour().minute()
            .locale(AppLocalizationRegistry.shared.current.locale)
    )
}

private func minimumRemainingText(_ credits: ResetCreditsPresentation) -> String {
    credits.items.compactMap(\.remainingMS).min().map(durationText) ?? "--"
}

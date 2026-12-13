import AppKit
import Combine
import CodexPulseAppSupport
import CodexPulseCoreClient
import CodexPulseProtocolGenerated
import CodexPulseUpdater
import Foundation
import SwiftUI

private enum TestFailure: Error, CustomStringConvertible, Sendable {
    case mismatch(String)

    var description: String {
        switch self {
        case .mismatch(let message): message
        }
    }
}

private enum FakeFailure: Error, Sendable {
    case unavailable
}

private struct SessionPagePlan: Sendable {
    let delay: Duration
    let response: Codexpulse_Core_V1_SessionListResponse
    let fails: Bool

    init(
        delay: Duration,
        response: Codexpulse_Core_V1_SessionListResponse,
        fails: Bool = false
    ) {
        self.delay = delay
        self.response = response
        self.fails = fails
    }
}

private struct SessionDetailPlan: Sendable {
    let delay: Duration
    let response: Codexpulse_Core_V1_SessionDetailResponse
    let fails: Bool

    init(
        delay: Duration,
        response: Codexpulse_Core_V1_SessionDetailResponse,
        fails: Bool = false
    ) {
        self.delay = delay
        self.response = response
        self.fails = fails
    }
}

private struct ProjectDetailPlan: Sendable {
    let response: Codexpulse_Core_V1_ProjectDetailResponse
    let fails: Bool
}

private struct SourceDetailPlan: Sendable {
    let response: Codexpulse_Core_V1_SourceDetailResponse
    let fails: Bool
}

private struct JobDetailPlan: Sendable {
    let response: Codexpulse_Core_V1_JobDetailResponse
    let fails: Bool
}

private struct HealthDetailPlan: Sendable {
    let delay: Duration
    let response: Codexpulse_Core_V1_HealthDetailResponse
    let fails: Bool

    init(
        delay: Duration = .zero,
        response: Codexpulse_Core_V1_HealthDetailResponse,
        fails: Bool = false
    ) {
        self.delay = delay
        self.response = response
        self.fails = fails
    }
}

private struct CodexSubscriptionListPlan: Sendable {
    let delay: Duration
    let response: Codexpulse_Core_V1_CodexSubscriptionAccountsResponse
    let fails: Bool

    init(
        delay: Duration = .zero,
        response: Codexpulse_Core_V1_CodexSubscriptionAccountsResponse,
        fails: Bool = false
    ) {
        self.delay = delay
        self.response = response
        self.fails = fails
    }
}

private func expect(_ condition: @autoclosure () -> Bool, _ message: String) throws {
    guard condition() else { throw TestFailure.mismatch(message) }
}

private func testPrimaryPagesSmokeSummaryIncludesProjectDetailEvidence() throws {
    let summary = PrimaryPagesSmokeSummary(
        sessions: 0,
        projects: 0,
        sources: 0,
        jobs: 0,
        healthEvents: 0,
        usageTrend: 0,
        usageModels: 0,
        usageModelTrend: 0,
        usageModelReconciled: 0,
        usageCostKnown: false,
        dashboardProviders: 3,
        dashboardKnownProviders: 2,
        dashboardTotalTokens: 0,
        invocationToolCalls: 0,
        invocationSkillActivity: 0,
        quotaWindows: 0,
        quotaPaceWindows: 0,
        apiSubscriptions: "deepseek_unconfigured+opencode_go_unconfigured",
        detailsRead: 0,
        settingsMutation: "skipped",
        unavailableSteps: []
    )
    try expect(
        summary.stableDescription.contains(
            "invocation_tools=0 invocation_skills=0 quota_pace_windows=0 "
                + "api_subscriptions=deepseek_unconfigured+opencode_go_unconfigured "
                + "project_detail_cost=unknown project_detail_models=0"),
        "primary-page smoke summary must expose pace, API subscription, and project detail evidence"
    )
    try expect(
        summary.stableDescription.contains(
            "dashboard_providers=3 dashboard_known_providers=2 dashboard_tokens=0"
        ),
        "primary-page smoke summary must expose cross-client dashboard evidence"
    )
}

private func mainWindowSource(_ fileName: String) throws -> String {
    let packageRoot = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
    let fileURL =
        packageRoot
        .appendingPathComponent("Sources/CodexPulseApp", isDirectory: true)
        .appendingPathComponent(fileName)
    return try String(contentsOf: fileURL, encoding: .utf8)
}

private func appSupportSource(_ fileName: String) throws -> String {
    let packageRoot = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
    let fileURL =
        packageRoot
        .appendingPathComponent("Sources/CodexPulseAppSupport", isDirectory: true)
        .appendingPathComponent(fileName)
    return try String(contentsOf: fileURL, encoding: .utf8)
}

private func appSupportLocalization(_ language: String) throws -> String {
    let packageRoot = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
    let fileURL = packageRoot
        .appendingPathComponent("Sources/CodexPulseAppSupport/Resources", isDirectory: true)
        .appendingPathComponent("\(language).lproj", isDirectory: true)
        .appendingPathComponent("Localizable.strings")
    return try String(contentsOf: fileURL, encoding: .utf8)
}

private func updaterSource(_ fileName: String) throws -> String {
    let packageRoot = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
    let fileURL =
        packageRoot
        .appendingPathComponent("Sources/CodexPulseUpdater", isDirectory: true)
        .appendingPathComponent(fileName)
    return try String(contentsOf: fileURL, encoding: .utf8)
}

private func testMainWindowCopyDoesNotExposeImplementationLanguage() throws {
    let files = [
        "RootView.swift",
        "FeatureViewSupport.swift",
        "SessionsProjectsViews.swift",
        "QuotaHealthViews.swift",
        "SourcesJobsSettingsViews.swift",
        "CodexAccountsSettingsView.swift",
        "DashboardSummaryView.swift",
    ]
    let forbiddenFragments = [
        "\"估算值",
        "\"来自 Helper",
        "\"Helper ",
        "\"Helper未",
        "\"Core ",
        "\"CoreService",
        "\"RPC",
        "\"Revision",
        "\"revision conflict",
        "\"reconcile_required",
        "\"provider",
        "\"JSONL",
        "\"SQLite",
        "\"contract",
        "KeyValueRow(key: \"新鲜度\"",
        "? \"unknown\"",
        "StatusPill(text: \"stale\")",
        "核心组件",
        "可信",
        "事实",
        "采样",
        "已索引",
        "退化",
        "错误代码",
        "恢复入口",
        "归属 key",
        "任务 ID",
        "会话 ID",
        "契约",
        "归因",
        "调度器",
        "\"调度",
        "诊断",
        "项目标识",
        "模型标识",
        "归属准确度",
    ]

    for file in files {
        let source = try mainWindowSource(file)
        for fragment in forbiddenFragments {
            try expect(
                !source.contains(fragment),
                "main-window copy in \(file) still exposes implementation fragment: \(fragment)"
            )
        }
    }
}

private func testInvocationUsageRequestUsesExactBoundedRange() throws {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "Asia/Shanghai")!
    let now = ISO8601DateFormatter().date(from: "2026-08-07T07:43:00Z")!
    let request = FeatureRequestFactory.invocationUsage(
        range: .sevenDays,
        sourceClass: "detected",
        now: now,
        calendar: calendar
    )
    try expect(request.range.timeZone == "Asia/Shanghai", "invocation request must carry IANA timezone")
    try expect(request.range.endAtMs == Int64(now.timeIntervalSince1970 * 1_000), "invocation range must end at now")
    try expect(request.granularity == "day", "seven-day invocation range must use daily buckets")
    try expect(request.sourceClass == "detected", "invocation source filter must be preserved")
    try expect(request.topLimit == 10, "invocation ranking must stay bounded to Top 10")
}

private func testInvocationUsageRequestUsesAuthoritativeQuotaWeek() throws {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "Asia/Shanghai")!
    var quotaWeek = Codexpulse_Core_V1_UTCTimeRange()
    quotaWeek.startAtMs = 1_753_059_600_000 - 10_080 * 60_000
    quotaWeek.endAtMs = 1_753_056_000_000
    quotaWeek.timeZone = "Asia/Shanghai"

    let request = FeatureRequestFactory.invocationUsage(
        range: .quotaWeek,
        sourceClass: "all",
        quotaCycleRange: quotaWeek,
        calendar: calendar
    )
    try expect(request.range == quotaWeek, "invocation quota week must use the authoritative range")
    try expect(request.granularity == "day", "invocation quota week must use daily buckets")
    try expect(request.topLimit == 10, "invocation quota week ranking must stay Top 10")

    var quotaMonth = Codexpulse_Core_V1_UTCTimeRange()
    quotaMonth.startAtMs = 1_750_377_600_000
    quotaMonth.endAtMs = 1_753_056_000_000
    quotaMonth.timeZone = "Asia/Shanghai"
    let monthlyRequest = FeatureRequestFactory.invocationUsage(
        range: .quotaMonth,
        sourceClass: "all",
        quotaCycleRange: quotaMonth,
        calendar: calendar
    )
    try expect(
        monthlyRequest.range == quotaMonth,
        "invocation monthly quota must use the authoritative billing-cycle range"
    )
    try expect(monthlyRequest.granularity == "day", "invocation monthly quota must use daily buckets")
}

private func testInvocationTrendBuildsOverlaidBarsForEachTimeBucket() throws {
    var point = Codexpulse_Core_V1_InvocationTrendPoint()
    point.key = "2026-08-07"
    point.startAtMs.value = 1_786_048_200_000
    point.toolCallCount.value = 120
    point.skillActivityCount.value = 8

    var response = Codexpulse_Core_V1_InvocationUsageResponse()
    response.trend = [point]

    let overviewBars = InvocationTrendBarPresentation.bars(
        response: response,
        includesTools: true,
        includesSkills: true
    )
    try expect(overviewBars.count == 2, "overview must render one Tool bar and one Skill bar per bucket")
    try expect(
        overviewBars.map(\.series) == [.tool, .skill],
        "overview bars must retain separate Tool and Skill grouping keys"
    )
    try expect(
        overviewBars.map(\.count) == [120, 8]
            && overviewBars[0].date == overviewBars[1].date,
        "overlaid bars must preserve both values on the same time bucket"
    )

    let skillBars = InvocationTrendBarPresentation.bars(
        response: response,
        includesTools: false,
        includesSkills: true
    )
    try expect(
        skillBars.map(\.series) == [.skill] && skillBars.map(\.count) == [8],
        "Skill mode must exclude Tool bars without merging their counts"
    )
    try expect(
        InvocationTrendBarPresentation.barWidth(for: .today) == 7
            && InvocationTrendBarPresentation.barWidth(for: .sevenDays) == 28
            && InvocationTrendBarPresentation.barWidth(for: .quotaWeek) == 28
            && InvocationTrendBarPresentation.barWidth(for: .quotaMonth) == 7
            && InvocationTrendBarPresentation.barWidth(for: .thirtyDays) == 7,
        "bar width must stay readable across hourly, weekly, and monthly ranges"
    )
}

private func testOverviewInvocationProfilePreservesBoundedHelperRankings() throws {
    let response = makeInvocationProfileResponse(status: "partial", itemCount: 7)
    let presentation = OverviewInvocationProfilePresentation(response)

    try expect(
        presentation.availability == .partial,
        "overview invocation profile must preserve partial response semantics"
    )
    try expect(
        presentation.tools.map(\.name) == ["tool-1", "tool-2", "tool-3", "tool-4", "tool-5"]
            && presentation.skills.map(\.name)
                == ["skill-1", "skill-2", "skill-3", "skill-4", "skill-5"],
        "overview invocation profile must preserve Helper order and expose only Top 5 per column"
    )
    try expect(
        presentation.toolCallCount == .known(1_248, unit: "count")
            && presentation.skillActivityCount == .known(86, unit: "count")
            && presentation.toolFailureCount == .known(3, unit: "count"),
        "overview invocation profile must preserve summary counts without recomputing them"
    )
    try expect(
        presentation.tools.first?.averageDurationMS == .known(850, unit: "milliseconds")
            && presentation.skills.first?.explicitCount == .known(30, unit: "count"),
        "overview invocation rows must retain bounded hover-detail facts"
    )
}

private func testOverviewInvocationProfileUsesResponsiveIndependentRankings() throws {
    let source = try mainWindowSource("RootView.swift")
    try expect(
        source.contains("OverviewInvocationProfileCard(")
            && source.contains("overview.invocation-profile"),
        "overview must append an invocation profile summary card"
    )
    try expect(
        source.contains("Text(localization.textValue(\"常用 Tool\"))")
            && source.contains("Text(localization.textValue(\"常用 Skill\"))")
            && source.contains("ViewThatFits(in: .horizontal)"),
        "overview invocation rankings must adapt between independent Tool and Skill columns"
    )
    try expect(
        source.contains("Array(repeating: GridItem(.flexible(), spacing: 12), count: 4)")
            && source.contains("GridItem(.adaptive(minimum: 145), spacing: 12)"),
        "overview invocation summary must fill wide rows with four equal cards and wrap on narrow widths"
    )
    try expect(
        source.contains("geometry.size.width * fraction")
            && source.contains("maximum: maximum"),
        "each invocation ranking must scale bars against its own maximum"
    )
}

@MainActor
private func testRemovedInvocationPageRestoresOverview() async throws {
    let suiteName = "CodexPulseAppTests.InvocationDeepLink.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("invocation deep link defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    defaults.set("invocationUsage", forKey: "CodexPulse.selectedFeature")
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in
            FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
        }),
        providerDefaults: defaults
    )
    try expect(model.selectedFeature == .overview,
        "removed invocation page preference must restore the overview")
    _ = await model.shutdown()
}

private func testReferencePriceFormattingPreservesPrecisionAndUnknown() throws {
    var response = Codexpulse_Core_V1_PricingCatalogCurrentResponse()
    response.currency = "USD"
    response.sourceURL = "https://developers.openai.com/api/docs/pricing"
    var price = Codexpulse_Core_V1_ModelReferencePrice()
    price.modelID = "gpt-5.4-mini"
    price.inputMicros.value = 750_000
    price.inputMicros.unit = "micro_usd"
    price.cachedInputMicros.value = 75_000
    price.cachedInputMicros.unit = "micro_usd"
    price.outputMicros.unknownReason = "unavailable"
    price.outputMicros.unit = "micro_usd"
    response.items = [price]

    try expect(
        ReferencePriceFormatter.rate(price.inputMicros, currency: "USD") == "$0.75",
        "reference input price must retain two-decimal display"
    )
    try expect(
        ReferencePriceFormatter.rate(price.cachedInputMicros, currency: "USD") == "$0.075",
        "reference cached input price must retain three-decimal precision"
    )
    try expect(
        ReferencePriceFormatter.rate(price.outputMicros, currency: "USD") == "暂无",
        "unknown reference price must not become zero"
    )
    var wrongUnit = price.inputMicros
    wrongUnit.unit = "tokens"
    try expect(
        ReferencePriceFormatter.rate(wrongUnit, currency: "USD") == "暂无",
        "non-currency numeric values must fail closed"
    )
    try expect(
        ReferencePriceFormatter.sourceURL(response)?.host == "developers.openai.com",
        "official HTTPS source URL must remain linkable"
    )
	response.sourceURL = "https://cursor.com/docs/models-and-pricing"
	try expect(
		ReferencePriceFormatter.sourceURL(response)?.host == "cursor.com",
		"official Cursor pricing source URL must remain linkable"
	)
	response.sourceURL = "https://docs.x.ai/developers/pricing"
	try expect(
		ReferencePriceFormatter.sourceURL(response)?.host == "docs.x.ai",
		"official xAI pricing source URL must remain linkable"
	)
    for hiddenModel in [
        "gpt-5",
        "gpt-5-codex",
        "gpt-5.1-codex-max",
        "gpt-5.2-codex",
        "gpt-5.2-codex-max",
        "gpt-5.3",
        "gpt-5.3-codex",
        "gpt-5.3-codex-spark",
        "gpt-5.4",
        "gpt-5.4-mini",
        "GPT-5.4-MINI",
        "gpt-5.5",
        "gpt-5.6",
    ] {
        try expect(
            !ReferencePriceFormatter.shouldDisplay(modelID: hiddenModel),
            "\(hiddenModel) must stay in pricing history without appearing in the reference table"
        )
    }
    for visibleModel in [
        "gpt-5.6-luna",
        "gpt-5.6-sol",
        "gpt-5.6-terra",
        "gpt-5.10-codex",
        "gpt-6-astra",
        "gpt-6-sol",
        "gpt-6-luna",
        "gpt-6.1-sol",
        "gpt-6.1-terra",
    ] {
        try expect(
            ReferencePriceFormatter.shouldDisplay(modelID: visibleModel),
            "\(visibleModel) must remain visible in the reference table"
        )
    }
    var item = Codexpulse_Core_V1_ModelReferencePrice()
    item.modelID = "gpt-6.1-sol"
    item.hidden = true
    try expect(!ReferencePriceFormatter.shouldDisplay(item, usesPublishedCatalog: true),
               "all catalogs must honor the Helper's explicit hidden flag")
    item.modelID = "gpt-5"
    item.hidden = false
    try expect(ReferencePriceFormatter.shouldDisplay(item), "explicit visible overrides the legacy name filter")
    item.clearHidden()
    try expect(!ReferencePriceFormatter.shouldDisplay(item) && ReferencePriceFormatter.shouldDisplay(item, usesPublishedCatalog: true),
               "legacy rows retain their provider's previous visibility rules")
}

private func testQuotaUsageShowsIndependentReferencePriceCatalogAndBillingBoundary() throws {
    let source = try mainWindowSource("QuotaHealthViews.swift")
    try expect(
        source.contains("pricingSection")
            && source.contains("Table(rows)")
            && source.contains("ReferencePriceFormatter.shouldDisplay($0, usesPublishedCatalog: usesPublishedCatalog)")
            && source.contains(".tableStyle(.inset(alternatesRowBackgrounds: false))")
            && source.contains(".scrollContentBackground(.hidden)")
            && !source.contains("DisclosureGroup")
            && !source.contains("当前 API 参考价（每 100 万 Token）")
            && source.contains("仅用于 API 等价折算，不是 Codex 订阅账单。")
            && source.contains("缓存写入费用未计入")
            && source.contains("长上下文、Batch、Flex、Fast mode（原 Priority）和区域处理"),
        "quota usage page must expose the independent catalog and its billing boundary"
    )
    let notice = "仅用于 API 等价折算，不是 Codex 订阅账单。按 Standard 基础文本估算，缓存写入费用未计入；长上下文、Batch、Flex、Fast mode（原 Priority）和区域处理等可能适用不同费率。"
    let english = AppLocalization(preference: .englishUS).textValue(notice)
    try expect(
        english.contains("Standard base text rates") && english.contains("exclude cache-write charges")
            && AppLocalization(preference: .chineseSimplified).textValue(notice) == notice,
        "reference pricing boundary must be complete in both languages"
    )
}

private func testQuotaUsageShowsResponsiveCurrentCodexAccountCard() throws {
    let source = try mainWindowSource("QuotaHealthViews.swift")
    let appModel = try appSupportSource("AppModel.swift")
    try expect(
        source.contains("ViewThatFits(in: .horizontal)")
            && source.contains("QuotaCurrentAccountCard")
            && source.contains("model.quotaAccountCardSummary")
            && source.contains("model.selectedProvider == .codex")
            && source.contains("model.navigate(to: .settings)")
            && source.contains("quota.current-account")
            && !source.contains("codexSubscriptionAccountsState"),
        "quota header must show only the confirmed current Codex account and link to Settings"
    )
    try expect(
        appModel.contains("quotaAccountState")
            && appModel.contains("runtime.accountSnapshot(provider: provider)")
            && appModel.contains("CodexQuotaAccountSummaryCopy.summary"),
        "quota account card must validate the shared snapshot against the current quota"
    )
}

private func testOverviewUsesOneNavigationAndARealTrendChart() throws {
    let source = try mainWindowSource("RootView.swift")
    try expect(
        !source.contains("private var navigationSection"),
        "overview must not duplicate sidebar navigation")
    try expect(
        !source.contains(".frame(maxWidth: 1_240)"),
        "overview must expand with a wide detail pane instead of leaving a fixed-width blank column")
    try expect(source.contains("import Charts"), "overview trend must use Swift Charts")
    try expect(source.contains("AreaMark("), "overview trend must use a quiet area chart")
    try expect(source.contains("LineMark("), "overview trend must retain a readable trend line")
    try expect(
        source.contains("RectangleMark("),
        "current-range activity must render each real time bucket without replacing the Token trend")
    try expect(source.contains("PointMark("), "overview trend must expose each selectable point")
    try expect(source.contains("RuleMark("), "overview trend must highlight the selected time")
    try expect(
        source.contains("overflowResolution: .init(x: .fit(to: .chart), y: .disabled)"),
        "overview detail must stay inside the chart without padding either scale")
    try expect(
        source.contains(".chartXSelection(value: $selectedTrendDate)"),
        "overview trend must bind pointer selection to its horizontal domain")
    try expect(
        !source.contains(".chartGesture { proxy in"),
        "overview trend must preserve the macOS hover selection gesture")
    try expect(
        !source.contains("DragGesture(minimumDistance: 0)"),
        "overview trend must not require a click before showing details")
    try expect(
        source.contains("TrendSelectionResolver.nearest"),
        "overview trend must snap a continuous chart selection to the nearest real point")
    try expect(
        source.contains("AxisValueLabel {\n                            if let value = value.as(Int64.self)"),
        "overview Token axis must use the same Chinese magnitude units as project metrics")
    try expect(
        source.contains("Picker(\"概览范围\""),
        "overview must expose the approved range selector")
    try expect(
        source.contains("Text(\"Token 总量\")"),
        "overview summary must promote total Token usage as the primary metric")
    try expect(
        source.contains("private func usageBreakdownMetric(")
            && source.contains("title: \"输入\"")
            && source.contains("title: \"输出\""),
        "overview summary must place input and output breakdowns below the total")
    try expect(
        !source.contains("TokenBreakdownView(tokens: overview.tokenBreakdown)"),
        "overview summary must not render input, output, and total as equal columns")
    try expect(
        source.contains(
            ".frame(maxWidth: .infinity, alignment: .leading)\n\n            Divider()\n\n            VStack(alignment: .leading"
        ),
        "overview summary must separate Token usage and place API equivalent cost at the top-left")
    try expect(
        source.range(of: #"\busageSummary\s+\.fixedSize\(horizontal: false, vertical: true\)"#, options: .regularExpression) != nil,
        "overview summary must keep its intrinsic height instead of absorbing project-ranking height")
    try expect(
        !source.contains("按公开 API 价格换算，不代表实际账单"),
        "overview summary must keep API equivalent cost free of redundant explanatory copy")
    try expect(source.contains("项目消耗"), "overview must explain where usage went by project")
    try expect(
        !source.contains("if let other = overview.otherProjectTokens"),
        "overview must render the already-merged project breakdown instead of appending another Other row")
    try expect(
        source.contains("if project.isOther"),
        "the merged Other row must render as a summary instead of a project link")
    try expect(
        !source.contains(".disabled(project.id.isEmpty)"),
        "the merged Other row must not be dimmed as a disabled project button")
    try expect(source.contains("高消耗会话"), "overview must rank high-consumption sessions")
    try expect(
        source.contains("Picker(\"活动指标\"")
            && source.contains("OverviewActivityMetric.allCases"),
        "activity distribution must expose the approved Chinese metric selector")
    try expect(
        source.contains("ViewThatFits(in: .horizontal)")
            && source.contains("activityDistributionCard"),
        "activity distribution and top sessions must adapt between two columns and a vertical stack")
    try expect(
        source.contains("Text(\"时段活动\")")
            && !source.contains("metricColor.gradient")
            && source.contains("activityHeatmapColor(")
            && source.contains("range: .plotDimension(startPadding: 24, endPadding: 32)")
            && source.contains(".fixedSize(horizontal: true, vertical: false)"),
        "activity visuals must use restrained columns and the shared heatmap palette")
    try expect(
        source.contains("maxHeight: fillsProposedHeight ? .infinity : nil")
            && source.contains(".padding(.vertical, 8)"),
        "the five session rows must distribute through the equal-height ranking card")
    try expect(
        source.contains("onSelectProject") && source.contains("onSelectSession"),
        "overview rankings must navigate to their details")
}

private func testCursorOverviewTrendAnnotationDoesNotResizeConsumptionCard() throws {
	let source = try mainWindowSource("RootView.swift")
	let cursorSource = source.components(separatedBy: "private struct OverviewTrendChart").last ?? ""
	try expect(
		cursorSource.contains("overflowResolution: .init(x: .fit(to: .chart), y: .disabled)"),
		"Cursor trend selection detail must fit inside the chart instead of resizing the consumption card"
	)
}

private func testCursorOverviewOmitsDataStatusCard() throws {
	let source = try mainWindowSource("RootView.swift")
	guard let cursorStart = source.range(of: "private struct OverviewContentView"),
		let codexStart = source.range(of: "private extension OverviewContentView")
	else {
		throw TestFailure.mismatch("overview provider sections are unavailable")
	}
	let cursorSource = source[cursorStart.lowerBound..<codexStart.lowerBound]
	try expect(
		!cursorSource.contains("coverageSection(")
			&& !cursorSource.contains("SectionCard(title: \"数据状态\")"),
		"Cursor overview must not render the data status card"
	)
	try expect(
		cursorSource.contains("title: \"Cursor Models\"")
			&& cursorSource.contains("value: summary.cursorModelsCost")
			&& cursorSource.contains("title: \"Other Models\"")
			&& cursorSource.contains("value: summary.otherModelsCost")
			&& !cursorSource.contains("Cursor 上报费用"),
		"Cursor overview must render separate Cursor Models and Other Models costs"
	)
}

private func testCursorQuotaSurfacesUseOfficialMonthlyWindows() throws {
	let overview = try mainWindowSource("RootView.swift")
	let quota = try mainWindowSource("QuotaHealthViews.swift")
	try expect(
		overview.contains("cursorQuotaStatusStrip")
			&& overview.contains("Text(\"剩余\")")
			&& !overview.contains("billingStatusStrip")
			&& !overview.contains("cursor.overview.billing"),
		"Cursor Overview must use official model percentages instead of a spending-limit bar"
	)
	try expect(
		overview.contains("overview.requestedRange == .quotaMonth")
			&& overview.contains("当前显示最近 30 天"),
		"Cursor Overview must disclose when the authoritative monthly cycle falls back to 30 days"
	)
	try expect(
		quota.contains("Cursor 额度与用量")
			&& quota.contains("provider: model.selectedProvider")
			&& quota.contains("quotaUsageLabel")
			&& quota.contains("if provider == .codex")
			&& quota.contains("case .grok:")
			&& quota.contains("case .cursor: \"额度窗口\"")
			&& !quota.contains("月度额度")
			&& quota.contains("presentation.unknownMessage")
			&& !quota.contains("if model.selectedProvider == .codex {\n\t\t\t\t\tquotaSection"),
		"Quota detail must share the Codex layout, support mixed Cursor windows, and hide Codex-only reset controls"
	)
	let popover = try mainWindowSource("StatusItemController.swift")
	try expect(
		popover.contains("overview.provider == .cursor")
			&& popover.contains("? overview.quotaWindows")
			&& popover.contains("overview.quotaWindows.prefix(2)"),
		"Cursor popover must keep every quota window while Codex/Grok may still cap the compact strip"
	)
}

private func testQuotaRefreshControlsCoverEveryProvider() throws {
	let source = try mainWindowSource("QuotaHealthViews.swift")
	try expect(
		source.contains("if provider.supportsResetCredits")
			&& source.contains("Menu(\"刷新数据\", systemImage: \"arrow.clockwise\")")
			&& source.contains("Button(\"刷新额度\", systemImage: \"arrow.clockwise\")")
			&& source.contains("refreshStatus(title: \"额度\", state: quotaRefreshState)"),
		"Codex must keep its refresh menu while Cursor and Grok expose a direct quota refresh button"
	)
}

private func testToolbarSeparatesCurrentReloadFromGlobalReload() throws {
    let source = try mainWindowSource("RootView.swift")
    try expect(
        source.contains("Label(currentReloadTitle, systemImage: \"arrow.clockwise\")"),
        "toolbar must describe the primary action as reloading the selected page"
    )
    try expect(
        source.contains("Menu {")
            && source.contains("\"重新加载所有页面\",")
            && source.contains("systemImage: \"arrow.triangle.2.circlepath\"")
            && source.contains("Label(\"更多重新加载选项\", systemImage: \"ellipsis.circle\")"),
        "global reload must live in a clearly named secondary menu"
    )
    try expect(
        !source.contains(
            "Label(\"刷新全部页面\", systemImage: \"arrow.triangle.2.circlepath\")"
        ),
        "toolbar must not present two adjacent refresh symbols"
    )
}

private func testWeeklyOverviewTrendUsesDailyAxisAndRangeCopy() throws {
    let weekly = OverviewPresentation(makeResponses())
    try expect(
        weekly.usageRangeLabel == "自 7月14日 · 按天",
        "weekly overview range copy must not expose an hourly boundary"
    )
    try expect(
        weekly.weeklyUsageRangeLabel == "自 7月14日 · 按天",
        "popover weekly range copy must use the same daily unit"
    )

    let base = makeResponses()
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: base.usage.range.timeZone)!
    let todayResolution = OverviewRequestSet.resolveRange(
        .today,
        quota: base.quota,
        now: Date(timeIntervalSince1970: Double(base.usage.range.endAtMs) / 1_000),
        calendar: calendar
    )
    let today = OverviewPresentation(OverviewResponses(
        usage: base.usage,
        quota: base.quota,
        sessions: base.sessions,
        projects: base.projects,
        health: base.health,
        rangeResolution: todayResolution
    ))
    try expect(
        today.usageRangeLabel == "自 7月14日 09:00",
        "non-week overview range copy must preserve its existing time boundary"
    )
    try expect(
        today.weeklyUsageRangeLabel == "自 7月14日 · 按天",
        "independent popover weekly copy must remain daily when the main range is hourly"
    )

    let source = try mainWindowSource("RootView.swift")
    try expect(
        source.contains("if selectedRange == .quotaWeek")
            && source.contains("AxisMarks(values: .stride(by: .day))")
            && source.contains("trendPointDateText"),
        "weekly overview x-axis must stride and label by date"
    )
}

private func testUsageChartStacksModelsWithLocalizedHoverDetails() throws {
    let source = try mainWindowSource("QuotaHealthViews.swift")
    guard let chartStart = source.range(of: "private struct UsageTrendView:") else {
        throw TestFailure.mismatch("usage trend needs an independent SwiftUI view")
    }
    let page = source[..<chartStart.lowerBound]
    let chart = source[chartStart.upperBound...]
    try expect(
        page.contains("UsageTrendView(response: response, preset: preset)")
            && !page.contains("selectedTrendDate")
            && chart.contains("@State private var selectedTrendDate")
            && chart.contains(".onContinuousHover"),
        "hover selection must only invalidate the chart, leaving model rows and usage cards intact"
    )
    try expect(
        source.contains("UsageModelTrendResolver.buckets")
            && source.contains("foregroundStyle(by: .value(\"模型\"")
            && source.contains("response.models"),
        "usage chart must stack real model buckets instead of repeating the overall total")
    try expect(
        source.contains("TokenQuantityFormatter.compactString")
            && source.contains("AxisValueLabel {"),
        "usage chart axis must use localized Token units instead of scientific notation")
    try expect(
        source.contains(".chartXSelection(value: $selectedTrendDate)")
            && source.contains("selectedTrendDetail")
            && source.contains("RuleMark(")
            && source.contains(".chartXScale(domain: chartPresentation.domain)"),
        "usage chart must expose pointer-selected per-model details")
    try expect(
        source.contains("width: .fixed(preset == .sevenDays ? 96 : 24)"),
        "seven-day usage charts must use an explicit readable width on the continuous date axis")
    try expect(
        source.contains("anchor: .top"),
        "usage chart date labels must center on their corresponding time bucket")
}

private func testUsageTrendChartPresentationAdaptsRangeAndDensity() throws {
    var calendar = Calendar(identifier: .gregorian)
    guard let timeZone = TimeZone(identifier: "Asia/Shanghai") else {
        throw TestFailure.mismatch("Asia/Shanghai timezone was unavailable")
    }
    calendar.timeZone = timeZone
    guard let start = calendar.date(from: DateComponents(
        year: 2026, month: 7, day: 1, hour: 0
    )), let todayEnd = calendar.date(from: DateComponents(
        year: 2026, month: 7, day: 1, hour: 14, minute: 30
    )), let thirtyDayEnd = calendar.date(byAdding: .day, value: 29, to: todayEnd) else {
        throw TestFailure.mismatch("test range dates were unavailable")
    }

    var todayRange = Codexpulse_Core_V1_UTCTimeRange()
    todayRange.startAtMs = Int64(start.timeIntervalSince1970 * 1_000)
    todayRange.endAtMs = Int64(todayEnd.timeIntervalSince1970 * 1_000)
    todayRange.timeZone = "Asia/Shanghai"
    guard let hourly = UsageTrendChartPresentation(preset: .today, range: todayRange) else {
        throw TestFailure.mismatch("today usage chart presentation was rejected")
    }
    try expect(hourly.sectionTitle == "每小时趋势", "today must use an hourly chart title")
    try expect(
        hourly.rangeLabel == "自 7月1日 00:00 · 按小时",
        "today must show its real start time and hourly granularity"
    )
    try expect(
        hourly.axisTicks.map { hourly.axisText(for: $0) }
            == ["00:00", "04:00", "08:00", "12:00", "16:00", "20:00"],
        "today must expose a readable 24-hour axis"
    )
    try expect(
        hourly.domain.lowerBound == calendar.date(byAdding: .minute, value: -30, to: start)
            && hourly.domain.upperBound == calendar.date(byAdding: .minute, value: 30, to: calendar.date(
                byAdding: .hour, value: 23, to: start
            )!),
        "today must leave half an hour at either edge so hourly columns are not clipped"
    )

    var thirtyDayRange = todayRange
    thirtyDayRange.endAtMs = Int64(thirtyDayEnd.timeIntervalSince1970 * 1_000)
    guard let daily = UsageTrendChartPresentation(preset: .thirtyDays, range: thirtyDayRange) else {
        throw TestFailure.mismatch("thirty-day usage chart presentation was rejected")
    }
    try expect(daily.sectionTitle == "每日趋势", "multi-day ranges must remain daily")
    try expect(
        daily.rangeLabel == "自 7月1日 · 按天",
        "multi-day ranges must show their real start date and daily granularity"
    )
    try expect(
        daily.axisTicks.count <= 7 && daily.axisTicks.first == start,
        "thirty-day charts must cap date labels while retaining the first day"
    )
    try expect(
        daily.domain.lowerBound == calendar.date(byAdding: .hour, value: -12, to: start)
            && daily.domain.upperBound == calendar.date(byAdding: .hour, value: 12, to: calendar.date(
                byAdding: .day, value: 29, to: start
            )!),
        "daily charts must leave half a day at either edge without creating an extra date"
    )

    let requestNow = Date(timeIntervalSince1970: 1_785_137_400)
    try expect(
        FeatureRequestFactory.usage(range: .today, now: requestNow, calendar: calendar).granularity == "hour",
        "today usage requests must ask the helper for hourly buckets"
    )
    try expect(
        FeatureRequestFactory.usage(range: .thirtyDays, now: requestNow, calendar: calendar).granularity == "day",
        "thirty-day usage requests must remain daily"
    )

    let previousLocalization = AppLocalizationRegistry.shared.current
    defer { AppLocalizationRegistry.shared.update(previousLocalization) }
    AppLocalizationRegistry.shared.update(.englishUS)
    try expect(
        hourly.rangeLabel == "Since Jul 1 00:00 · hourly",
        "English hourly range labels must not retain Chinese date glyphs"
    )
    try expect(
        daily.rangeLabel == "Since Jul 1 · daily",
        "English daily range labels must use the localized date format"
    )
}

private func testSessionTrendPresentationAdaptsGranularityAndReportingTimezone() throws {
    let point = Date(timeIntervalSince1970: 1_785_114_000)
    guard let hourly = UsageTrendPresentation(
        granularity: "hour",
        reportingTimeZone: "Asia/Shanghai"
    ) else {
        throw TestFailure.mismatch("hourly trend presentation was rejected")
    }
    try expect(hourly.sectionTitle == "每小时趋势", "same-day sessions must use an hourly title")
    try expect(
        hourly.axisText(for: point) == "09:00",
        "ordinary hourly trend axes must omit the redundant local offset"
    )
    try expect(
        hourly.detailText(for: point) == "2026年7月27日 09:00",
        "ordinary hourly trend details must omit the redundant local offset"
    )

    guard let repeatedHour = UsageTrendPresentation(
        granularity: "hour",
        reportingTimeZone: "America/New_York"
    ) else {
        throw TestFailure.mismatch("DST repeated-hour trend presentation was rejected")
    }
    let firstOneAM = Date(timeIntervalSince1970: 1_793_509_200)
    let secondOneAM = Date(timeIntervalSince1970: 1_793_512_800)
    let ordinaryHour = Date(timeIntervalSince1970: 1_793_516_400)
    try expect(
        repeatedHour.axisText(for: ordinaryHour) == "02:00",
        "ordinary hours in a DST-observing timezone must still omit the offset"
    )
    try expect(
        repeatedHour.axisText(for: firstOneAM) == "01:00 -04:00",
        "first repeated wall-clock hour must retain the daylight offset"
    )
    try expect(
        repeatedHour.axisText(for: secondOneAM) == "01:00 -05:00",
        "second repeated wall-clock hour must retain the standard offset"
    )
    try expect(
        repeatedHour.detailText(for: firstOneAM) == "2026年11月1日 01:00 -04:00",
        "first repeated-hour detail must retain the daylight offset"
    )
    try expect(
        repeatedHour.detailText(for: secondOneAM) == "2026年11月1日 01:00 -05:00",
        "second repeated-hour detail must retain the standard offset"
    )

    guard let daily = UsageTrendPresentation(
        granularity: "day",
        reportingTimeZone: "Asia/Shanghai"
    ) else {
        throw TestFailure.mismatch("daily trend presentation was rejected")
    }
    try expect(daily.sectionTitle == "每日趋势", "cross-day sessions must use a daily title")
    try expect(daily.axisText(for: point) == "7月27日", "daily trend axis must show the local date")
    try expect(
        daily.detailText(for: point) == "2026年7月27日",
        "daily trend detail must omit the hour"
    )
    try expect(
        UsageTrendPresentation(granularity: "week", reportingTimeZone: "Asia/Shanghai") == nil,
        "unknown session trend granularities must fail closed"
    )
    try expect(
        UsageTrendPresentation(granularity: "", reportingTimeZone: "Asia/Shanghai") == nil,
        "missing fallback trend granularity must stay unavailable"
    )
    try expect(
        UsageTrendPresentation(granularity: "hour", reportingTimeZone: "Local") == nil,
        "invalid reporting timezones must fail closed"
    )
}

private func testSessionAndProjectDetailsShareResponsiveThirdWidthSplit() throws {
    let wide = SessionsProjectsSplitLayout.initialDividerPosition(
        availableWidth: 1_200,
        listMinimumWidth: 300,
        dividerThickness: 1
    )
    try expect(
        wide == 799,
        "a wide sessions/projects split must reserve one third for detail"
    )

    let compact = SessionsProjectsSplitLayout.initialDividerPosition(
        availableWidth: 900,
        listMinimumWidth: 320,
        dividerThickness: 1
    )
    try expect(
        compact == 559,
        "a compact sessions/projects split must preserve the readable detail minimum"
    )
    try expect(
        SessionsProjectsSplitLayout.initialDividerPosition(
            availableWidth: 660,
            listMinimumWidth: 320,
            dividerThickness: 1
        ) == nil,
        "an over-constrained split must preserve native narrow-window fallback sizing"
    )

    let source = try mainWindowSource("SessionsProjectsViews.swift")
    try expect(
        source.components(
            separatedBy: "SessionsProjectsSplitView(listMinimumWidth:"
        ).count == 3,
        "sessions and projects must both use the shared split layout"
    )
    try expect(
        source.components(separatedBy: "SessionsProjectsNativeSplitView(").count == 2,
        "sessions and projects must share one native draggable split implementation"
    )
    try expect(
        source.contains("private final class SessionsProjectsNativeSplitView")
            && source.contains("NSSplitViewDelegate")
            && source.contains("private var appliedInitialPosition = false")
            && source.contains("DispatchQueue.main.async")
            && source.contains("setPosition(CGFloat(position), ofDividerAt: 0)")
            && source.contains("constrainMinCoordinate")
            && source.contains("constrainMaxCoordinate")
            && !source.contains("idealWidth: 480"),
        "the shared native split must set a responsive default and retain draggable bounds"
    )
}

@MainActor
private final class NativeContentIdentityRecorder {
    private(set) var views: [NSView] = []

    func record(_ view: NSView) {
        views.append(view)
    }
}

@MainActor
private struct NativeContentIdentityProbe: NSViewRepresentable {
    let recorder: NativeContentIdentityRecorder

    func makeNSView(context: Context) -> NSView {
        let view = NSView()
        recorder.record(view)
        return view
    }

    func updateNSView(_ nsView: NSView, context: Context) {}
}

@MainActor
private func testFeatureRefreshRetainsNativeContentIdentity() async throws {
    let recorder = NativeContentIdentityRecorder()
    let notice = AppNotice(
        code: "content_invalidated",
        messageKey: "app.notice.content_invalidated.index",
        retryable: true
    )
    func stateView(
        _ state: FeatureLoadState<Int>
    ) -> FeatureStateView<Int, NativeContentIdentityProbe> {
        FeatureStateView(
            state: state,
            emptyTitle: "empty",
            emptySystemImage: "tray"
        ) { _ in
            NativeContentIdentityProbe(recorder: recorder)
        }
    }

    let hostingView = NSHostingView(rootView: stateView(.ready(1)))
    hostingView.frame = NSRect(x: 0, y: 0, width: 900, height: 600)
    let window = NSWindow(
        contentRect: hostingView.frame,
        styleMask: [.borderless],
        backing: .buffered,
        defer: false
    )
    window.contentView = hostingView

    for _ in 0..<20 where recorder.views.isEmpty {
        hostingView.layoutSubtreeIfNeeded()
        try await sleepForTest(.milliseconds(1))
    }
    try expect(recorder.views.count == 1, "initial feature content must create one native view")
    let initialView = recorder.views[0]

    let refreshStates: [FeatureLoadState<Int>] = [
        .stale(1, notice: notice),
        .loading(previous: 1),
        .partial(1, notices: [notice]),
        .ready(2),
    ]
    for state in refreshStates {
        hostingView.rootView = stateView(state)
        hostingView.needsLayout = true
        for _ in 0..<3 {
            hostingView.layoutSubtreeIfNeeded()
            try await sleepForTest(.milliseconds(1))
        }
    }

    try expect(
        recorder.views.count == 1 && recorder.views[0] === initialView,
        "content-bearing refresh states must retain one native view identity"
    )
    window.contentView = nil
}

private func testEveryTokenChartUsesLocalizedAxisAndAccessibilityUnits() throws {
    let chartSources = [
        ("RootView.swift", try mainWindowSource("RootView.swift")),
        ("QuotaHealthViews.swift", try mainWindowSource("QuotaHealthViews.swift")),
        ("SessionsProjectsViews.swift", try mainWindowSource("SessionsProjectsViews.swift")),
    ]
    for (file, source) in chartSources {
        try expect(
            source.contains(".chartYAxis {") && source.contains("TokenQuantityFormatter."),
            "\(file) Token chart must use localized Chinese magnitude units on its Y axis"
        )
        try expect(
            source.contains(".accessibilityValue(")
                && source.contains("TokenQuantityFormatter.string"),
            "\(file) Token chart must expose its unit through accessibility values"
        )
    }
}

private func testEveryTokenSurfaceUsesInputOutputBreakdown() throws {
    let support = try mainWindowSource("FeatureViewSupport.swift")
    try expect(
        support.contains("struct TokenBreakdownView")
            && support.contains("localization.textValue(\"输入\")")
            && support.contains("token.breakdown.cached")
            && support.contains("localization.textValue(\"输出\")")
            && support.contains("token.breakdown.reasoning")
            && support.contains("localization.textValue(\"总量\")"),
        "the shared Token component must expose input, cached input, output, reasoning, and total"
    )

    for file in [
        "RootView.swift",
        "SessionsProjectsViews.swift",
        "QuotaHealthViews.swift",
        "StatusItemController.swift",
    ] {
        let source = try mainWindowSource(file)
        try expect(
            source.contains("TokenBreakdownView"),
            "\(file) must use the shared input/output Token breakdown"
        )
    }

    let statusItem = try mainWindowSource("StatusItemController.swift")
    try expect(
        statusItem.contains("Text(metricText(project.tokens))"),
        "the narrow status popover ranking must keep its original total-only value"
    )

    let quotaUsage = try mainWindowSource("QuotaHealthViews.swift")
    guard let usageSummaryStart = quotaUsage.range(of: "title: \"Token 用量\""),
          let costSummaryStart = quotaUsage.range(
              of: "title: \"API 折算成本\"",
              range: usageSummaryStart.upperBound..<quotaUsage.endIndex
          )
    else {
        throw TestFailure.mismatch("quota usage summary cards were unavailable")
    }
    let tokenSummary = quotaUsage[usageSummaryStart.lowerBound..<costSummaryStart.lowerBound]
    try expect(
        tokenSummary.contains("numericText(response.totals.totalTokens)")
            && !tokenSummary.contains("TokenBreakdownView"),
        "quota usage summary must show only the total Token value"
    )
}

private func testStatusPopoverShowsLocalizedModelDailyTrend() throws {
    let source = try mainWindowSource("StatusItemController.swift")
    guard let quota = source.range(of: "quotaSection(overview)"),
          let trend = source.range(of: "dailyTrendSection(overview)"),
          let credits = source.range(of: "resetCreditsSection(overview)")
    else {
        throw TestFailure.mismatch("popover sections were unavailable")
    }
    try expect(
        quota.lowerBound < trend.lowerBound && trend.lowerBound < credits.lowerBound,
        "popover daily trend must sit between quota and reset credits"
    )
    try expect(
        source.contains("import Charts")
            && source.contains("BarMark(")
            && source.contains("foregroundStyle(by: .value(\"模型\"")
            && source.contains("overview.weeklyUsageModelTrend")
            && source.contains("overview.weeklyUsageRangeLabel"),
        "popover daily trend must render the reconciled per-model buckets with Swift Charts"
    )
    try expect(
        source.contains("TokenQuantityFormatter.stringWithUnit")
            && source.contains(".accessibilityValue(")
            && source.contains("token.total")
            && source.contains("token.activity.total"),
        "popover daily trend must localize visible and accessibility Token units"
    )
    try expect(
        source.contains(".accessibilityIdentifier(\"popover.daily-trend\")"),
        "popover daily trend must expose a stable native accessibility surface"
    )
    if let toggleStart = source.range(of: "@objc private func togglePopover"),
       let showStart = source.range(
           of: "private func showPopover",
           range: toggleStart.upperBound..<source.endIndex
       ) {
        let toggleSource = source[toggleStart.lowerBound..<showStart.lowerBound]
        try expect(
            !toggleSource.contains("refreshOrRestart"),
            "opening the status popover must not trigger a redundant Overview refresh"
        )
    } else {
        throw TestFailure.mismatch("popover toggle source was unavailable")
    }
    try expect(
        source.contains("@State private var selectedDailyTrendKey")
            && source.contains(".chartXSelection(value: $selectedDailyTrendKey)")
            && source.contains(".onContinuousHover")
            && source.contains("RuleMark(")
            && source.contains("dailyTrendHoverDetail"),
        "popover daily trend must expose hover selection with a visible per-model detail"
    )
}

private func testStatusPopoversOnlyShowSupportedProjectRankings() throws {
    let source = try mainWindowSource("StatusItemController.swift")
    guard let grokStart = source.range(of: "private var grokContent"),
          let cursorStart = source.range(
              of: "private var cursorContent",
              range: grokStart.upperBound..<source.endIndex
          )
    else {
        throw TestFailure.mismatch("Grok popover content was unavailable")
    }
    let grokContent = source[grokStart.lowerBound..<cursorStart.lowerBound]
    guard let quota = grokContent.range(of: "quotaSection(overview)"),
          let trend = grokContent.range(
              of: "dailyTrendSection(overview, copy: grokDailyTrendCopy(overview))"
          ),
          let projects = grokContent.range(of: "projectRankingSection(overview")
    else {
        throw TestFailure.mismatch(
            "Grok popover must expose quota, daily Token trend, and project Token ranking"
        )
    }
	try expect(
		quota.lowerBound < trend.lowerBound && trend.lowerBound < projects.lowerBound,
		"Grok popover must place the two period Token cards below quota in reading order"
	)

	let cursorContent = source[cursorStart.lowerBound..<source.endIndex]
	guard let cursorTodayStart = cursorContent.range(of: "private func cursorTodaySection"),
		let cursorQuota = cursorContent.range(of: "quotaSection(overview)"),
		let cursorTrend = cursorContent.range(of: "dailyTrendSection(overview, copy: .monthly)")
	else {
		throw TestFailure.mismatch(
			"Cursor popover must expose quota and its monthly Token trend"
		)
	}
	try expect(
		cursorQuota.lowerBound < cursorTrend.lowerBound
			&& cursorTrend.upperBound < cursorTodayStart.lowerBound
			&& !cursorContent[cursorTrend.upperBound..<cursorTodayStart.lowerBound]
				.contains("projectRankingSection"),
		"Cursor popover must omit project ranking when complete Token attribution is unavailable"
	)
}

private func testPopoverHeaderMatchesSessionNestLayoutAndNeutralFocus() throws {
    let source = try mainWindowSource("StatusItemController.swift")
    let regularSize = MenuBarPopoverLayout.contentSize(availableScreenHeight: 900)
    let compactSize = MenuBarPopoverLayout.contentSize(availableScreenHeight: 680)
    try expect(
        regularSize.width == 460
            && regularSize.height == 680
            && compactSize.width == 460
            && compactSize.height == 640
            && source.contains("HStack(alignment: .top, spacing: 0)")
            && source.contains("HStack(spacing: 4)"),
        "Popover must gain visible height on regular screens without overflowing compact screens"
    )
    try expect(
        source.contains("GitHubMarkShape().fill(.primary)")
            && source.contains("headerDividerHeight")
            && source.contains("case .idle: \"camera\"")
            && source.contains("Image(systemName: screenshotFeedback.systemImage)")
            && source.contains("Image(systemName: \"arrow.triangle.2.circlepath\")")
            && source.contains("Image(systemName: \"rectangle.split.2x1\")"),
        "Popover header must preserve the SessionNest icon group and ordering"
    )
    try expect(
        source.contains("headerButtonDiameter: CGFloat = 30")
            && source.contains("headerIconSize: CGFloat = 16")
            && source.contains("minimumHitTarget: CGFloat = 44")
            && source.contains(".focusEffectDisabled()")
            && source.contains("isFocused: focusedControl.wrappedValue == target"),
        "Popover header controls must keep 44-point hit targets with neutral visible keyboard focus"
    )
    try expect(
        source.contains("private struct PopoverAccountCapsule")
            && source.contains(".background(Color.orange.opacity(0.14), in: Capsule())")
            && !source.contains("case accountSummary")
            && !source.contains("focusedControl = .accountSummary"),
        "account and plan must be a non-interactive orange capsule without the regressed selection frame"
    )
}

@MainActor
private final class FakePopoverEventMonitor: PopoverEventMonitoring {
    private(set) var localInstallCount = 0
    private(set) var globalInstallCount = 0
    private(set) var removeCount = 0
    private(set) var duplicateRemoveCount = 0
    var failNextLocalInstall = false
    var failNextGlobalInstall = false
    private var nextID = 1
    private var live: Set<Int> = []

    func addLocal(
        matching mask: NSEvent.EventTypeMask,
        handler: @escaping (NSEvent) -> NSEvent?
    ) -> Any? {
        localInstallCount += 1
        if failNextLocalInstall {
            failNextLocalInstall = false
            return nil
        }
        return allocate()
    }

    func addGlobal(
        matching mask: NSEvent.EventTypeMask,
        handler: @escaping (NSEvent) -> Void
    ) -> Any? {
        globalInstallCount += 1
        if failNextGlobalInstall {
            failNextGlobalInstall = false
            return nil
        }
        return allocate()
    }

    func remove(_ token: Any) {
        removeCount += 1
        if let id = token as? Int {
            if live.remove(id) == nil {
                duplicateRemoveCount += 1
            }
        }
    }

    var liveCount: Int { live.count }

    private func allocate() -> Int {
        let id = nextID
        nextID += 1
        live.insert(id)
        return id
    }
}

private func testPopoverDismissRuleCoversEveryEventOrigin() throws {
    let mouseCases: [(PopoverEventOrigin, Bool, PopoverDismissDecision)] = [
        (.popoverWindow, false, .ignore),
        (.popoverWindow, true, .ignore),
        (.statusItemWindow, false, .ignore),
        (.statusItemWindow, true, .dismiss),
        (.otherApplicationWindow, false, .dismiss),
        (.otherApplicationWindow, true, .dismiss),
        (.unknownWindow, false, .ignore),
        (.unknownWindow, true, .ignore),
    ]
    for (origin, isRightOrOther, expected) in mouseCases {
        try expect(
            PopoverDismissRule.decideLocalMouse(
                origin: origin,
                isRightOrOther: isRightOrOther
            ) == expected,
            "local mouse origin=\(origin) isRightOrOther=\(isRightOrOther) must be \(expected)"
        )
    }
    try expect(
        PopoverDismissRule.decideLocalKey(isEscape: true) == .dismissAndConsume,
        "Escape must dismiss and consume"
    )
    try expect(
        PopoverDismissRule.decideLocalKey(isEscape: false) == .ignore,
        "non-Escape keys must not be swallowed"
    )
    try expect(
        PopoverDismissRule.decideGlobalMouse() == .dismiss,
        "global mouse must dismiss"
    )
    try expect(
        PopoverDismissRule.decideGlobalMouse(hitsStatusItem: true) == .ignore,
        "global mouse on the status item must not dismiss"
    )
    try expect(
        PopoverDismissRule.origin(
            eventWindow: nil,
            popoverWindow: nil,
            statusItemWindow: nil,
            hitsStatusItem: true
        ) == .statusItemWindow,
        "screen-frame status item hits must win over a missing event window"
    )
    try expect(
        PopoverDismissRule.hitsStatusItem(
            screenPoint: NSPoint(x: 12, y: 12),
            statusItemFrame: NSRect(x: 0, y: 0, width: 40, height: 24)
        ) && !PopoverDismissRule.hitsStatusItem(
            screenPoint: NSPoint(x: 80, y: 12),
            statusItemFrame: NSRect(x: 0, y: 0, width: 40, height: 24)
        ),
        "status item hit testing must use the screen frame"
    )
    try expect(
        PopoverDismissRule.decideMenuTracking(
            belongsToApplicationMainMenu: true
        ) == .dismiss,
        "application main-menu tracking must dismiss"
    )
    try expect(
        PopoverDismissRule.decideMenuTracking(
            belongsToApplicationMainMenu: false
        ) == .ignore,
        "popover and contextual menu tracking must remain interactive"
    )
}

private func testPopoverDismissRuleKeepsModalAndSmokePopoverOpen() throws {
    try expect(
        PopoverDismissRule.decideResignActive(
            hasModalSession: true,
            isNativeAcceptanceSmoke: false
        ) == .ignore,
        "modal sessions must not dismiss the popover via resign-active"
    )
    try expect(
        PopoverDismissRule.decideResignActive(
            hasModalSession: false,
            isNativeAcceptanceSmoke: true
        ) == .ignore,
        "native acceptance smoke must not dismiss the popover via resign-active"
    )
    try expect(
        PopoverDismissRule.decideResignActive(
            hasModalSession: true,
            isNativeAcceptanceSmoke: true
        ) == .ignore,
        "modal plus smoke must still keep the popover open"
    )
    try expect(
        PopoverDismissRule.decideResignActive(
            hasModalSession: false,
            isNativeAcceptanceSmoke: false
        ) == .dismiss,
        "ordinary resign-active must dismiss the popover"
    )
}

private func testPopoverDismissRuleSuppressesShowAfterStatusItemDismiss() throws {
    try expect(
        PopoverDismissRule.shouldSuppressNextShow(
            decision: .dismiss,
            isStatusItemClickInProgress: true
        ),
        "dismissing during a status item click must suppress the following show"
    )
    try expect(
        PopoverDismissRule.shouldSuppressNextShow(
            decision: .dismissAndConsume,
            isStatusItemClickInProgress: true
        ),
        "consumed dismiss during a status item click must also suppress the following show"
    )
    try expect(
        !PopoverDismissRule.shouldSuppressNextShow(
            decision: .dismiss,
            isStatusItemClickInProgress: false
        ),
        "outside dismiss must not suppress the next status item open"
    )
    try expect(
        !PopoverDismissRule.shouldSuppressNextShow(
            decision: .ignore,
            isStatusItemClickInProgress: true
        ),
        "ignored status item mouse-down must leave toggle free to close on mouse-up"
    )
}

private func testPopoverMonitorLifecycleStaysBalancedAcrossRepeatedToggles() async throws {
    try await MainActor.run {
        let monitor = FakePopoverEventMonitor()
        let session = PopoverDismissMonitorSession(eventMonitor: monitor)
        let localHandler: (NSEvent) -> NSEvent? = { $0 }
        let globalHandler: (NSEvent) -> Void = { _ in }
        let show: @MainActor () -> Void = {
            _ = session.install(
                localMask: PopoverDismissRule.localEventMask,
                globalMask: PopoverDismissRule.globalEventMask,
                localHandler: localHandler,
                globalHandler: globalHandler
            )
        }
        let close: @MainActor () -> Void = {
            session.remove()
        }

        show()
        close()
        show()
        close()
        try expect(
            monitor.localInstallCount == 2 && monitor.globalInstallCount == 2,
            "show/close/show/close must install each monitor twice"
        )
        try expect(
            monitor.removeCount == 4 && monitor.liveCount == 0 && session.liveTokenCount == 0,
            "each installed token must be removed exactly once after paired closes"
        )

        show()
        show()
        show()
        try expect(
            monitor.liveCount == 2 && session.liveTokenCount == 2,
            "repeated show must replace tokens instead of stacking them"
        )
        close()
        try expect(
            monitor.localInstallCount == monitor.globalInstallCount
                && monitor.localInstallCount + monitor.globalInstallCount == monitor.removeCount
                && monitor.liveCount == 0
                && session.liveTokenCount == 0
                && monitor.duplicateRemoveCount == 0,
            "install and remove counts must stay paired with zero live tokens"
        )
    }
}

private func testPopoverMonitorInstallFailureRollsBackAtomically() async throws {
    try await MainActor.run {
        let localHandler: (NSEvent) -> NSEvent? = { $0 }
        let globalHandler: (NSEvent) -> Void = { _ in }

        let localFailureMonitor = FakePopoverEventMonitor()
        localFailureMonitor.failNextLocalInstall = true
        let localFailureSession = PopoverDismissMonitorSession(
            eventMonitor: localFailureMonitor
        )
        let localInstallSucceeded = localFailureSession.install(
            localMask: PopoverDismissRule.localEventMask,
            globalMask: PopoverDismissRule.globalEventMask,
            localHandler: localHandler,
            globalHandler: globalHandler
        )
        localFailureSession.remove()
        try expect(
            !localInstallSucceeded
                && localFailureMonitor.localInstallCount == 1
                && localFailureMonitor.globalInstallCount == 0
                && localFailureMonitor.removeCount == 0
                && localFailureMonitor.liveCount == 0
                && localFailureSession.liveTokenCount == 0,
            "a local monitor registration failure must leave the session empty"
        )

        let globalFailureMonitor = FakePopoverEventMonitor()
        globalFailureMonitor.failNextGlobalInstall = true
        let globalFailureSession = PopoverDismissMonitorSession(
            eventMonitor: globalFailureMonitor
        )
        let globalInstallSucceeded = globalFailureSession.install(
            localMask: PopoverDismissRule.localEventMask,
            globalMask: PopoverDismissRule.globalEventMask,
            localHandler: localHandler,
            globalHandler: globalHandler
        )
        globalFailureSession.remove()
        try expect(
            !globalInstallSucceeded
                && globalFailureMonitor.localInstallCount == 1
                && globalFailureMonitor.globalInstallCount == 1
                && globalFailureMonitor.removeCount == 1
                && globalFailureMonitor.liveCount == 0
                && globalFailureSession.liveTokenCount == 0
                && globalFailureMonitor.duplicateRemoveCount == 0,
            "a global monitor registration failure must roll back the local token exactly once"
        )
    }
}

private func testPopoverDoesNotRegisterGlobalKeyboardMonitor() throws {
    let source = try mainWindowSource("StatusItemController.swift")
    let support = try appSupportSource("PopoverDismissal.swift")
    try expect(
        !source.contains("addGlobalMonitorForEvents(matching: [.keyDown")
            && !support.contains("addGlobalMonitorForEvents(matching: [.keyDown"),
        "must not register a global keyboard monitor"
    )
    try expect(
        source.contains("PopoverDismissRule.globalEventMask")
            && !PopoverDismissRule.globalEventMask.contains(.keyDown)
            && PopoverDismissRule.globalEventMask.contains(.leftMouseDown)
            && PopoverDismissRule.globalEventMask.contains(.rightMouseDown)
            && PopoverDismissRule.globalEventMask.contains(.otherMouseDown),
        "global dismiss mask must contain only the three mouse-down events"
    )
    try expect(
        PopoverDismissRule.localEventMask.contains(.keyDown),
        "Escape handling must stay on the local monitor"
    )
}

private func testStatusItemClickOrderingKeepsDownAndUpSeparated() throws {
    let source = try mainWindowSource("StatusItemController.swift")
    try expect(
        source.contains("sendAction(on: [.leftMouseUp])"),
        "status item must keep toggle on leftMouseUp"
    )
    guard let toggleStart = source.range(of: "@objc private func togglePopover"),
          let showStart = source.range(
              of: "private func showPopover",
              range: toggleStart.upperBound..<source.endIndex
          )
    else {
        throw TestFailure.mismatch("popover toggle source was unavailable")
    }
    let toggleSource = source[toggleStart.lowerBound..<showStart.lowerBound]
    try expect(
        !toggleSource.contains("installDismissMonitors")
            && !toggleSource.contains("removeDismissMonitors")
            && toggleSource.contains("closePopover()")
            && toggleSource.contains("consumeSuppressNextShow()"),
        "toggle must not install or remove monitors; down closes elsewhere, up toggles or consumes a suppressed show"
    )
}

private func testStatusItemPopoverDoesNotFrontMainWindow() throws {
    let source = try mainWindowSource("StatusItemController.swift")
    let delegate = try mainWindowSource("AppDelegate.swift")
    guard let showStart = source.range(of: "private func showPopover"),
          let closeStart = source.range(
              of: "private func closePopover",
              range: showStart.upperBound..<source.endIndex
          )
    else {
        throw TestFailure.mismatch("popover show source was unavailable")
    }
    let showSource = source[showStart.lowerBound..<closeStart.lowerBound]
    try expect(
        !showSource.contains("NSApp.activate")
            && !showSource.contains("ignoringOtherApps")
            && !showSource.contains("showOverviewWindow")
            && !showSource.contains("onOpenOverview")
            && !showSource.contains("presentMainWindow")
            && !showSource.contains("clickCount"),
        "showing the status popover must not activate the app or open the main window"
    )
    try expect(
        showSource.contains("if NSApp.isActive")
            && showSource.contains("makeKey()"),
        "an already-active app may still make the popover key"
    )
    guard let toggleStart = source.range(of: "@objc private func togglePopover"),
          let showFromToggle = source.range(
              of: "private func showPopover",
              range: toggleStart.upperBound..<source.endIndex
          )
    else {
        throw TestFailure.mismatch("popover toggle source was unavailable")
    }
    let toggleSource = source[toggleStart.lowerBound..<showFromToggle.lowerBound]
    try expect(
        !toggleSource.contains("onOpenOverview")
            && !toggleSource.contains("showOverviewWindow")
            && !toggleSource.contains("presentMainWindow")
            && !toggleSource.contains("clickCount")
            && toggleSource.contains("withMainWindowReopenSuppressed")
            && toggleSource.contains("consumeSuppressNextShow()"),
        "status-item toggle must keep TOO-351 dismiss semantics and must not open the main window"
    )
    guard let reopenStart = delegate.range(of: "func applicationShouldHandleReopen"),
          let reopenEnd = delegate.range(
              of: "private func installApplicationMenu",
              range: reopenStart.upperBound..<delegate.endIndex
          )
    else {
        throw TestFailure.mismatch("applicationShouldHandleReopen source was unavailable")
    }
    let reopenSource = delegate[reopenStart.lowerBound..<reopenEnd.lowerBound]
    try expect(
        reopenSource.contains("isSuppressingMainWindowReopen")
            && reopenSource.contains("return false")
            && reopenSource.contains("presentMainWindow(.revealCurrent, sender: sender)"),
        "Dock reopen must still show the main window, but status-item interaction must suppress it"
    )
    try expect(
        source.contains("isSuppressingMainWindowReopen")
            && !source.contains("NSApp.activate"),
        "status item controller must own reopen suppression and must not activate the app"
    )
}

private func testPopoverUsesApplicationDefinedBehaviorWithDelegateClose() throws {
    let source = try mainWindowSource("StatusItemController.swift")
    try expect(
        source.contains("behavior = .applicationDefined")
            && source.contains("popover.delegate = self")
            && source.contains("func popoverDidClose")
            && source.contains("guard installDismissMonitors() else {")
            && source.contains("NSMenu.didBeginTrackingNotification")
            && source.contains("belongsToApplicationMainMenu")
            && source.contains("closePopover()")
            && source.contains("decideGlobalMouse(hitsStatusItem:")
            && source.contains("consumeSuppressNextShow()"),
        "popover must own event and main-menu dismissal, fail closed on setup, suppress status-item reopen, and unload on did-close"
    )
    try expect(
        !source.contains(".transient"),
        "StatusItemController must not keep transient popover behavior"
    )
}

private func testPopoverAccountSummaryShowsSessionNestAccountFieldsOnly() throws {
    let overview = OverviewPresentation(makeResponses(
        accountScope: "account-token-/Users/private/example@example.com"
    ))
    let summary = overview.popoverAccountSummary

    try expect(summary.availability == .available, "account/read facts must be available")
    try expect(summary.planText == "Pro", "account plan type must use SessionNest product copy")
    try expect(summary.emailText == "person@example.com", "account email must remain user-visible")
    try expect(
        !summary.accessibilityLabel.contains("account-token")
            && !summary.accessibilityLabel.contains("/Users/private"),
        "account summary must not fall back to the unrelated quota account scope"
    )
}

private func testCursorPopoverShowsLocalAccountAndOmitsTodayActivity() throws {
	var account = Codexpulse_Core_V1_AccountSnapshotResponse()
	account.account.type = "cursor"
	account.account.email = "person@example.com"
	account.account.planType = "pro_plus"
	let summary = PopoverAccountSummaryPresentation(account: CodexAccountPresentation(account))
	try expect(summary.availability == .available, "Cursor account facts must be available")
	try expect(summary.planText == "Pro+", "Cursor membership type must use the shared plan badge")
	try expect(summary.emailText == "person@example.com", "Cursor email must remain user-visible")

	let source = try mainWindowSource("StatusItemController.swift")
	try expect(
		!source.contains("cursorActivitySection") && !source.contains("今日活动"),
		"Cursor popover must omit the redundant today activity section"
	)
	try expect(
		!source.contains("cursorBillingSection") && !source.contains("本账期消费"),
		"Cursor popover must omit the billing-cycle spending section"
	)
	try expect(
		!source.contains("accountSummary: model.statusProvider == .codex")
			&& !source.contains("if selectedProvider == .codex {\n\t\t\t\t\tPopoverAccountCapsule"),
		"the account capsule must be available for Cursor as well as Codex"
	)
}

private func testGrokPopoverShowsAccountAndSubscriptionPlan() throws {
	var account = Codexpulse_Core_V1_AccountSnapshotResponse()
	account.account.type = "grok"
	account.account.email = "person@example.com"
	account.account.planType = "GrokPro"
	let summary = PopoverAccountSummaryPresentation(account: CodexAccountPresentation(account))
	try expect(summary.availability == .available, "Grok account facts must be available")
	try expect(summary.planText == "Grok Pro", "Grok subscription tier must use product copy")
	try expect(summary.emailText == "person@example.com", "Grok email must remain user-visible")
}

private func testPopoverAccountSummaryDistinguishesEmptyAndUnavailableData() throws {
    let empty = OverviewPresentation(makeResponses(includeAccountIdentity: false))
        .popoverAccountSummary
    try expect(empty.availability == .empty, "a successful empty account/read response must remain empty")
    try expect(
        empty.planText == "--" && empty.emailText == "--",
        "an empty account/read response must retain the SessionNest placeholders"
    )

    let unavailable = OverviewPresentation(makeResponses(includeAccountResponse: false))
        .popoverAccountSummary
    try expect(unavailable.availability == .unavailable, "a failed account/read response must stay unavailable")
    try expect(
        unavailable.accessibilityLabel.contains("暂不可用"),
        "an unavailable account/read response must expose a user-facing unavailable state"
    )
}

private func testPopoverScreenshotClipboardTextHidesAccountAndPlan() throws {
    let text = PopoverScreenshotClipboardText.plainText
    try expect(
        text == """
        Codex Pulse Popover 完整截图
        账号、套餐与订阅日期信息已隐藏
        """,
        "Popover screenshot must expose one deterministic privacy notice"
    )
    for canary in [
        "Pro",
        "person@example.com",
        "private-account-marker",
        "alias-canary",
        "Pro 20×",
        "2099-12-31",
        "剩余 999 天",
    ] {
        try expect(
            !text.contains(canary),
            "Popover screenshot clipboard text must exclude account canary \(canary)"
        )
    }
}

private func testPopoverProjectActionUsesExactPublicRepositoryURL() throws {
    var openedURL: URL?
    let result = PopoverQuickActions.openProject { url in
        openedURL = url
        return true
    }

    try expect(
        openedURL?.absoluteString == "https://github.com/SisyphusSQ/codex-pulse",
        "project action must open the approved public repository"
    )
    try expect(
        result == .success(title: "已打开项目主页", message: "已交给默认浏览器处理。"),
        "project action must expose a user-visible success result"
    )
}

private func testPopoverProjectActionMakesSystemOpenFailureVisible() throws {
    let result = PopoverQuickActions.openProject { _ in false }

    try expect(
        result == .failure(
            title: "无法打开项目主页",
            message: "系统未能打开 GitHub 项目主页，请稍后再试。"
        ),
        "project action must expose a precise user-visible system open failure"
    )
}

private func testPopoverDoesNotRetainLegacyReleaseLinkUpdater() throws {
    let popoverSource = try mainWindowSource("StatusItemController.swift")
    let mainWindowSource = try mainWindowSource("RootView.swift")

    try expect(
        !popoverSource.contains("model.updateReminder")
            && !popoverSource.contains("PopoverQuickActions.openUpdate")
            && !mainWindowSource.contains("updateReminder"),
        "Sparkle must replace the legacy GitHub release-link reminder"
    )
}

private func testPopoverCopyActionStopsWhenSafeScreenshotIsUnavailable() throws {
    var clipboardWriteCount = 0

    let result = PopoverQuickActions.copyPopoverScreenshot(
        png: nil,
        writeClipboard: { _, _ in
            clipboardWriteCount += 1
            return true
        }
    )

    try expect(clipboardWriteCount == 0, "render failure must not write any clipboard fallback")
    try expect(
        result == .failure(
            title: "无法复制 Popover 完整截图",
            message: "Popover 截图生成失败，未写入剪贴板。"
        ),
        "render failure must be visible and privacy preserving"
    )
}

private func testPopoverCopyActionReportsClipboardFailureWithoutRawFallback() throws {
    let result = PopoverQuickActions.copyPopoverScreenshot(
        png: Data([0x89, 0x50, 0x4E, 0x47]),
        writeClipboard: { _, _ in false }
    )

    try expect(
        result == .failure(
            title: "无法复制 Popover 完整截图",
            message: "剪贴板写入失败，未复制任何数据。"
        ),
        "clipboard failure must not claim success or fall back to raw data"
    )
}

private func testPopoverCopyActionWritesOneSafeImageAndTextPayload() throws {
    let expectedPNG = Data([0x89, 0x50, 0x4E, 0x47])
    var writtenText: String?
    var writtenPNG: Data?

    let result = PopoverQuickActions.copyPopoverScreenshot(
        png: expectedPNG,
        writeClipboard: { text, png in
            writtenText = text
            writtenPNG = png
            return true
        }
    )

    try expect(
        writtenText == PopoverScreenshotClipboardText.plainText,
        "copy action must write the reviewed privacy-safe text"
    )
    try expect(writtenPNG == expectedPNG, "copy action must write the rendered safe screenshot")
    try expect(
        result == .success(
            title: "已复制 Popover 完整截图",
            message: "Popover 全部内容已复制，账号、套餐与订阅日期信息已隐藏。"
        ),
        "copy action must expose a user-visible success result"
    )
}

@MainActor
private func testPopoverPasteboardWriterUsesOneRealItemForTextAndPNG() throws {
    let pasteboard = NSPasteboard(
        name: NSPasteboard.Name(
            "com.sisyphussq.codex-pulse.tests.popover.\(UUID().uuidString)"
        )
    )
    defer { pasteboard.clearContents() }
    let text = PopoverScreenshotClipboardText.plainText
    let png = Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A])

    try expect(
        PopoverPasteboardPayload.write(text: text, png: png, to: pasteboard),
        "the production pasteboard writer must accept a real macOS pasteboard"
    )
    guard let items = pasteboard.pasteboardItems else {
        throw TestFailure.mismatch("the real pasteboard must expose written items")
    }
    try expect(items.count == 1, "text and PNG must be written as one pasteboard item")
    try expect(
        items[0].types.contains(.string) && items[0].types.contains(.png),
        "the same pasteboard item must advertise both .string and .png"
    )
    try expect(
        items[0].string(forType: .string) == text,
        "the real pasteboard item must retain the reviewed safe text"
    )
    try expect(
        items[0].data(forType: .png) == png,
        "the real pasteboard item must retain the rendered PNG"
    )
}

@MainActor
private final class PopoverCaptureBandView: NSView {
    let colors: [NSColor]

    init(frame: NSRect, colors: [NSColor]) {
        self.colors = colors
        super.init(frame: frame)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) is unavailable")
    }

    override var isFlipped: Bool { true }

    override func draw(_ dirtyRect: NSRect) {
        let bandHeight = bounds.height / CGFloat(colors.count)
        for (index, color) in colors.enumerated() {
            color.setFill()
            NSRect(
                x: bounds.minX,
                y: bounds.minY + CGFloat(index) * bandHeight,
                width: bounds.width,
                height: bandHeight
            ).fill()
        }
    }
}

@MainActor
private func testPopoverFullPageCaptureUsesLiveScrollableViewAndRestoresOffset() throws {
    let root = NSView(frame: NSRect(x: 0, y: 0, width: 120, height: 100))
    let header = PopoverCaptureBandView(
        frame: NSRect(x: 0, y: 80, width: 120, height: 20),
        colors: [.darkGray]
    )
    let footer = PopoverCaptureBandView(
        frame: NSRect(x: 0, y: 0, width: 120, height: 20),
        colors: [.lightGray]
    )
    let scrollView = NSScrollView(frame: NSRect(x: 10, y: 20, width: 100, height: 60))
    scrollView.hasVerticalScroller = false
    scrollView.drawsBackground = false
    let document = PopoverCaptureBandView(
        frame: NSRect(x: 0, y: 0, width: 100, height: 180),
        colors: [.systemRed, .systemGreen, .systemBlue]
    )
    scrollView.documentView = document
    root.addSubview(header)
    root.addSubview(scrollView)
    root.addSubview(footer)
    let window = NSWindow(
        contentRect: root.frame,
        styleMask: [.borderless],
        backing: .buffered,
        defer: false
    )
    window.contentView = root
    window.setFrameOrigin(NSPoint(x: -10_000, y: -10_000))
    window.orderFront(nil)
    defer {
        window.orderOut(nil)
        window.contentView = nil
    }
    root.layoutSubtreeIfNeeded()
    root.displayIfNeeded()

    scrollView.contentView.scroll(to: NSPoint(x: 0, y: 37))
    scrollView.reflectScrolledClipView(scrollView.contentView)
    let originalOrigin = scrollView.contentView.bounds.origin
    guard let directBitmap = root.bitmapImageRepForCachingDisplay(in: root.bounds) else {
        throw TestFailure.mismatch("the live test view must support AppKit bitmap capture")
    }
    root.cacheDisplay(in: root.bounds, to: directBitmap)
    let directColors = stride(
        from: 0,
        to: directBitmap.pixelsHigh,
        by: max(1, directBitmap.pixelsHigh / 40)
    ).compactMap {
        directBitmap.colorAt(
            x: directBitmap.pixelsWide / 2,
            y: $0
        )?.usingColorSpace(.deviceRGB)
    }
    try expect(
        directColors.contains { $0.redComponent > 0 || $0.greenComponent > 0 || $0.blueComponent > 0 },
        "the live test view must draw non-black content before full-page stitching"
    )

    guard let png = PopoverFullPageCapture.renderPNG(
        rootView: root,
        scrollView: scrollView
    ), let bitmap = NSBitmapImageRep(data: png)
    else {
        throw TestFailure.mismatch("live Popover full-page capture must produce PNG data")
    }

    try expect(
        abs(bitmap.size.width - 120) < 1 && abs(bitmap.size.height - 220) < 1,
        "full-page capture must retain the wider Popover frame, one header, "
            + "all 180 points of content, and one footer"
    )
    try expect(
        bitmap.colorAt(x: 0, y: 0)?.alphaComponent == 1,
        "full-page capture must flatten native material transparency onto "
            + "the current system window background"
    )
    try expect(
        abs(scrollView.contentView.bounds.origin.y - originalOrigin.y) < 0.5,
        "full-page capture must restore the user's original scroll offset"
    )

    let sampledColors = stride(from: 0, to: bitmap.pixelsHigh, by: max(1, bitmap.pixelsHigh / 80))
        .compactMap { bitmap.colorAt(x: bitmap.pixelsWide / 2, y: $0)?.usingColorSpace(.deviceRGB) }
    let hasRed = sampledColors.contains { $0.redComponent > 0.7 && $0.greenComponent < 0.45 }
    let hasGreen = sampledColors.contains { $0.greenComponent > 0.7 && $0.blueComponent < 0.45 }
    let hasBlue = sampledColors.contains { $0.blueComponent > 0.7 && $0.redComponent < 0.45 }
    let channelRanges = sampledColors.reduce(
        (red: CGFloat.zero, green: CGFloat.zero, blue: CGFloat.zero)
    ) { ranges, color in
        (
            max(ranges.red, color.redComponent),
            max(ranges.green, color.greenComponent),
            max(ranges.blue, color.blueComponent)
        )
    }
    try expect(
        hasRed && hasGreen && hasBlue,
        "full-page capture must include the top, middle, and bottom of the real document view "
            + "(matched red=\(hasRed) green=\(hasGreen) blue=\(hasBlue); "
            + "max=\(channelRanges))"
    )
    let pixelScale = CGFloat(bitmap.pixelsHigh) / bitmap.size.height
    func color(atPointY y: CGFloat) -> NSColor? {
        bitmap.colorAt(
            x: bitmap.pixelsWide / 2,
            y: min(bitmap.pixelsHigh - 1, max(0, Int(y * pixelScale)))
        )?.usingColorSpace(.deviceRGB)
    }
    let topBand = color(atPointY: 50)
    let middleBand = color(atPointY: 110)
    let bottomBand = color(atPointY: 170)
    try expect(
        topBand.map { $0.redComponent > 0.7 && $0.greenComponent < 0.45 } == true
            && middleBand.map { $0.greenComponent > 0.7 && $0.blueComponent < 0.45 } == true
            && bottomBand.map { $0.blueComponent > 0.7 && $0.redComponent < 0.45 } == true,
        "full-page capture must preserve the document's visual top-to-bottom order "
            + "(top=\(String(describing: topBand)), "
            + "middle=\(String(describing: middleBand)), "
            + "bottom=\(String(describing: bottomBand)))"
    )
}

private func testPopoverScreenshotUsesLiveViewAndRedactsAccountCapsule() throws {
    let source = try mainWindowSource("StatusItemController.swift")
    try expect(
        source.contains("PopoverFullPageCapture.renderPNG(")
            && source.contains("resolveScrollView(in: rootView)")
            && source.contains("PopoverCaptureDocumentProbe(source: captureSource)"),
        "Popover screenshot must capture the currently presented native scroll view"
    )
    try expect(
        source.contains(".opacity(isPrivacyHidden ? 0 : 1)")
            && source.contains("Image(systemName: \"eye.slash\")")
            && source.contains("截图中账号、套餐与订阅日期信息已隐藏")
            && source.contains("waitUntilPrivacyRendered(true)")
            && source.contains("PopoverPrivacyRenderProbe")
            && source.contains("summary?.secondaryText")
            && source.contains(".opacity(isPrivacyHidden ? 0 : 1)"),
        "Popover screenshot must wait for the live account and plan capsule to be hidden"
    )
    try expect(
        !source.contains("ImageRenderer(content: PopoverPrivacySnapshotView")
            && !source.contains("private struct PopoverPrivacySnapshotView"),
        "Popover screenshot must not reconstruct a separate summary card"
    )
}

private func testPopoverWeeklyTrendDoesNotFollowOverviewRange() throws {
    func trendPoint(_ key: String, tokens: Int64) -> Codexpulse_Core_V1_TrendPoint {
        var point = Codexpulse_Core_V1_TrendPoint()
        point.key = key
        point.totals.totalTokens.value = tokens
        point.totals.totalTokens.unit = "tokens"
        return point
    }

    let base = makeResponses()
    var todayUsage = base.usage
    todayUsage.trend = [trendPoint("2026-07-24T14", tokens: 25)]
    var todayModel = Codexpulse_Core_V1_UsageModelItem()
    todayModel.dimensionKey = "gpt-5.6"
    todayModel.model.displayName = "GPT-5.6"
    todayModel.trend = [trendPoint("2026-07-24T14", tokens: 25)]
    todayUsage.models = [todayModel]

    var weeklyUsage = base.usage
    weeklyUsage.trend = [
        trendPoint("2026-07-23", tokens: 60),
        trendPoint("2026-07-24", tokens: 100),
    ]
    var weeklyModel = Codexpulse_Core_V1_UsageModelItem()
    weeklyModel.dimensionKey = "gpt-5.6"
    weeklyModel.model.displayName = "GPT-5.6"
    weeklyModel.trend = [
        trendPoint("2026-07-23", tokens: 60),
        trendPoint("2026-07-24", tokens: 100),
    ]
    weeklyUsage.models = [weeklyModel]

    let overview = OverviewPresentation(OverviewResponses(
        usage: todayUsage,
        quota: base.quota,
        sessions: base.sessions,
        projects: base.projects,
        health: base.health,
        weeklyUsage: weeklyUsage,
        weeklyProjects: base.weeklyProjects
    ))
    try expect(
        overview.usageModelTrend.map(\.key) == ["2026-07-24T14"],
        "main overview must preserve its selected hourly range"
    )
    try expect(
        overview.weeklyUsageModelTrend.map(\.key) == ["2026-07-23", "2026-07-24"]
            && overview.weeklyUsageModelTrend.allSatisfy(\.breakdownAvailable)
            && overview.weeklyUsageModelTrend[0].segments.map(\.modelName) == ["GPT-5.6"],
        "status popover must preserve the independent weekly daily trend"
    )
}

private func testTrendSelectionSnapsToNearestRealPoint() throws {
    func presentation(_ id: String, startAtMS: Int64) -> TrendPresentation {
        var point = Codexpulse_Core_V1_TrendPoint()
        point.key = id
        point.startAtMs.value = startAtMS
        point.startAtMs.unit = "unix_ms"
        point.totals.totalTokens.value = startAtMS
        point.totals.totalTokens.unit = "tokens"
        return TrendPresentation(point)
    }

    let points = [
        presentation("early", startAtMS: 1_000),
        presentation("middle", startAtMS: 2_000),
        presentation("late", startAtMS: 4_000),
    ]
    try expect(
        TrendSelectionResolver.nearest(to: Date(timeIntervalSince1970: 3.1), in: points)?.id
            == "late",
        "chart selection must choose the nearest real point")
    try expect(
        TrendSelectionResolver.nearest(to: Date(timeIntervalSince1970: 3.0), in: points)?.id
            == "middle",
        "equal-distance chart selection must deterministically prefer the earlier point")
    try expect(
        TrendSelectionResolver.nearest(to: nil, in: points) == nil,
        "clearing chart selection must clear point details")
}

private func testSidebarSettingsUsesSystemRowSpacing() throws {
    let source = try mainWindowSource("RootView.swift")
    let sessionsProjectsSource = try mainWindowSource("SessionsProjectsViews.swift")
    let settingsSource = try mainWindowSource("SourcesJobsSettingsViews.swift")
    try expect(
        source.contains("ForEach([AppFeature.localStatus, .sourcesJobs, .settings])")
            && source.contains("Section(localization.text(\"sidebar.section.summary\"))")
            && source.contains("Section(localization.text(\"sidebar.section.usage\"))")
            && source.contains("Section(localization.text(\"sidebar.section.system\"))")
            && source.contains("section.title(localization: localization)")
            && source.contains(".tag(AppFeature.dashboardSummary)")
            && source.contains("accessibilityIdentifier(\"sidebar.dashboard-summary\")"),
        "sidebar rows and section titles must share the explicit App localization"
    )
    try expect(
        sessionsProjectsSource.contains(
            "AppFeature.sessions.title(localization: model.localization)"
        )
            && sessionsProjectsSource.contains(
                "AppFeature.projects.title(localization: model.localization)"
            )
            && settingsSource.contains(
                "AppFeature.settings.title(localization: model.localization)"
            ),
        "top-level page titles must share the sidebar's explicit App localization"
    )
}

private func testUsageSidebarOrdersInvocationBeforeQuota() throws {
    try expect(
        AppFeature.usageFeatures(for: .codex)
            == [.overview, .sessions, .projects, .quotaUsage, .accountQuotas],
        "usage sidebar must place invocation statistics immediately before quota usage"
    )
	try expect(
		AppFeature.usageFeatures(for: .grok)
			== [.overview, .sessions, .projects, .quotaUsage],
		"Grok usage sidebar must omit invocation statistics"
	)
	try expect(
		!AppFeature.usageFeatures(for: .codex).contains(.apiSubscriptions)
			&& AppFeature.allCases.contains(.apiSubscriptions)
			&& !AppFeature.usageFeatures(for: .codex).contains(.dashboardSummary)
			&& AppFeature.allCases.contains(.dashboardSummary),
		"API 与订阅 must be an independent feature outside the AgentProvider usage list"
	)
}

@MainActor
private func testDashboardSummaryIsIndependentOfProviderSelector() async throws {
    let appModelSource = try appSupportSource("AppModel.swift")
    try expect(
        appModelSource.contains(".statusOverview, .statusAccount, .codexCardAccount, .dashboardSummary"),
        "changing the provider must not cancel the provider-independent summary request"
    )
    let suiteName = "CodexPulseAppTests.DashboardSummaryNav.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("dashboard summary defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    let newUser = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in
            FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
        }),
        providerDefaults: defaults
    )
    try expect(
        newUser.selectedFeature == .dashboardSummary
            && AgentProvider.allCases.map(\.rawValue) == ["codex", "cursor", "grok", "dsh", "agy", "opencode"]
            && !AgentProvider.allCases.map(\.rawValue).contains("all"),
        "new users must land on the summary page and all six providers must remain scoped"
    )
    newUser.navigate(to: .projects)
    try expect(
        defaults.string(forKey: "CodexPulse.selectedFeature") == AppFeature.projects.rawValue,
        "navigating away from summary must persist the selected feature"
    )
    _ = await newUser.shutdown()

    defaults.set(AgentProvider.cursor.rawValue, forKey: "CodexPulse.selectedProvider")
    let existing = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in
            FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
        }),
        providerDefaults: defaults
    )
    try expect(
        existing.selectedFeature == .projects && existing.selectedProvider == .cursor,
        "persisted navigation must not be overwritten by the new-user summary default"
    )
    existing.openMainWindowProvider(.grok)
    try expect(
        existing.selectedFeature == .overview && existing.selectedProvider == .grok,
        "summary provider cards must drill into the matching client overview"
    )
    _ = await existing.shutdown()
}

private func testDashboardSummaryCopyAndAccessibilityAreLocalized() throws {
    let source = try mainWindowSource("DashboardSummaryView.swift")
    let appModelSource = try appSupportSource("AppModelStores.swift")
    let english = try appSupportLocalization("en")
    let chinese = try appSupportLocalization("zh-Hans")
    try expect(
        source.contains("accessibilityIdentifier(\"page.dashboard-summary\")")
            && source.contains("accessibilityIdentifier(\"dashboard.summary.range\")")
            && source.contains("accessibilityID: \"dashboard.summary.distribution\"")
            && source.contains("accessibilityIdentifier(\"dashboard.summary.activity\")")
            && source.contains("accessibilityIdentifier(\"dashboard.summary.activity-scope\")")
            && source.contains("presentation.distribution")
            && source.contains(".keyboardShortcut(shortcut(for: card.provider)")
            && source.contains("localization.quantity(\"copy.count.client\""),
        "summary page must expose range, keyboard drill-down, and VoiceOver identifiers"
    )
    try expect(
        source.contains("VStack(spacing: 0)")
            && source.contains(".font(.title.bold())")
            && source.contains("ViewThatFits(in: .horizontal)")
            && source.contains("ProgressView(value:")
            && source.contains("SectorMark(")
            && source.contains("DashboardUsageCompositionBar(")
            && source.contains("AnnualActivityHeatmapView(")
            && source.contains("DashboardActivityMetricStrip(metrics: card.metrics)")
            && source.contains("accessibilityIdentifier(\"dashboard.summary.activity-metrics\")")
            && source.contains("presentation.tokenActivity(provider:")
            && source.contains("hoveredTrendKey")
            && source.contains("hoveredItemID")
            && source.contains(".onContinuousHover")
            && source.contains("width: .fixed(trendBarWidth)")
            && source.contains(".frame(height: 28)")
            && !source.contains("private var providerCards")
            && appModelSource.contains(
                "dashboardTrendMode: DashboardTrendMode = .total"
            ),
        "summary page must reuse the native hierarchy for responsive donut, composition, and annual heatmap cards"
    )
    try expect(
        english.contains("\"feature.dashboardSummary\" = \"Summary\";")
            && english.contains("\"copy.count.client.one\" = \"%lld client\";")
            && english.contains("\"copy.count.client.other\" = \"%lld clients\";")
            && english.contains("\"copy.count.model.other\" = \"%lld models\";")
            && english.contains("\"部分数据\" = \"Partial data\";")
            && english.contains("\"工具分布\" = \"Client distribution\";")
            && english.contains("\"模型分布\" = \"Model distribution\";")
            && english.contains(
                "\"跨 Codex、Cursor 和 Grok 查看 Token、成本与额度\" = \"Review tokens, cost, and quota across Codex, Cursor, and Grok\";"
            )
            && chinese.contains("\"feature.dashboardSummary\" = \"汇总\";")
            && chinese.contains(
                "\"跨 Codex、Cursor 和 Grok 查看 Token、成本与额度\" = \"跨 Codex、Cursor 和 Grok 查看 Token、成本与额度\";"
            )
            && chinese.contains("\"copy.count.client.other\" = \"%lld 个客户端\";")
            && chinese.contains("\"copy.count.model.other\" = \"%lld 个模型\";"),
        "summary copy must exist in English and Chinese with English plural rules"
    )
    let englishLocalization = AppLocalization(preference: .englishUS)
    try expect(
        englishLocalization.quantity("copy.count.client", count: 1) == "1 client"
            && englishLocalization.quantity("copy.count.client", count: 2) == "2 clients"
            && englishLocalization.quantity("copy.count.model", count: 1) == "1 model"
            && englishLocalization.quantity("copy.count.model", count: 2) == "2 models",
        "English client and model count copy must keep singular and plural forms"
    )
}

private func testDashboardSummaryPresentationPreservesCoverageAndDisplayRange() throws {
    var response = Codexpulse_Core_V1_DashboardSummaryResponse()
    response.meta = completeMeta()
    response.range.startAtMs = 1_000
    response.range.endAtMs = 86_401_000
    response.range.timeZone = "UTC"
    response.reportingTimeZone = "UTC"
    response.coverage.knownProviderCount = 3
    response.coverage.knownCostProviderCount = 2
    response.coverage.totalProviderCount = 3
    response.coverage.tokenState = "complete"
    response.coverage.costState = "partial"
    response.coverage.overallState = "partial"
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "UTC")!
    let activityStart = calendar.date(from: DateComponents(year: 2025, month: 3, day: 6))!
    let activityEnd = calendar.date(from: DateComponents(year: 2026, month: 3, day: 6))!
    response.activityRange.startAtMs = Int64(activityStart.timeIntervalSince1970 * 1_000)
    response.activityRange.endAtMs = Int64(activityEnd.timeIntervalSince1970 * 1_000)
    response.activityRange.timeZone = "UTC"
    response.activityCoverageState = "complete"
    var share = Codexpulse_Core_V1_DashboardSummaryProviderShare()
    share.provider = "cursor"
    share.totalTokens.value = 42
    share.totalTokens.unit = "tokens"
    response.distribution = [share]
    var activityProvider = Codexpulse_Core_V1_DashboardSummaryActivityProviderCoverage()
    activityProvider.provider = "cursor"
    activityProvider.coverageState = "complete"
    response.activityProviderCoverage = [activityProvider]
    var activityPoint = Codexpulse_Core_V1_DashboardSummaryTrendPoint()
    activityPoint.key = "2026-03-05"
    activityPoint.startAtMs.value = Int64(activityEnd.addingTimeInterval(-86_400).timeIntervalSince1970 * 1_000)
    activityPoint.startAtMs.unit = "milliseconds"
    activityPoint.endAtMs.value = Int64(activityEnd.timeIntervalSince1970 * 1_000)
    activityPoint.endAtMs.unit = "milliseconds"
    activityPoint.totalTokens.value = 42
    activityPoint.totalTokens.unit = "tokens"
    activityPoint.shares = [share]
    response.activity = [activityPoint]

    let presentation = DashboardSummaryPresentation(response)
    try expect(
        presentation.coverage.knownProviderCount == 3
            && presentation.coverage.knownCostProviderCount == 2
            && presentation.isPartial
            && presentation.distribution.first?.provider == .cursor,
        "summary presentation must preserve independent token/cost coverage and distribution"
    )
    let displayedEndMS = presentation.rangeEnd.map {
        Int64(($0.timeIntervalSince1970 * 1_000).rounded())
    }
    try expect(
        displayedEndMS == response.range.endAtMs - 1,
        "summary caption must display the final included instant, not the exclusive next day"
    )
    let cursorActivity = presentation.tokenActivity(provider: .cursor)
    try expect(
        cursorActivity.availability == .available
            && cursorActivity.days.count == 365
            && cursorActivity.days.first?.tokens == 0
            && cursorActivity.days.last?.tokens == 42,
        "summary activity must preserve the independent 365-day range and fill known-zero days"
    )

    var partialOpenCode = response
    partialOpenCode.activityProviderCoverage[0].provider = "opencode"
    partialOpenCode.activityProviderCoverage[0].coverageState = "partial"
    partialOpenCode.activity[0].shares[0].provider = "opencode"
    var unknownDay = activityPoint
    unknownDay.key = "2026-03-04"
    unknownDay.shares[0].provider = "opencode"
    unknownDay.shares[0].totalTokens.clearValue()
    partialOpenCode.activity.insert(unknownDay, at: 0)
    let openCodeActivity = DashboardSummaryPresentation(partialOpenCode).tokenActivity(provider: .opencode)
    try expect(
        openCodeActivity.availability == .partial
            && openCodeActivity.totalTokens == 42
            && openCodeActivity.days.first(where: { $0.dateKey == "2026-03-04" })?.tokens == nil
            && openCodeActivity.days.last?.tokens == 42,
        "an unknown OpenCode day must not suppress the observed activity subtotal or become zero"
    )
    partialOpenCode.activity = [unknownDay]
    try expect(
        DashboardSummaryPresentation(partialOpenCode).tokenActivity(provider: .opencode).totalTokens == nil,
        "an entirely unknown OpenCode activity range must not report zero"
    )

    var malformed = response
    malformed.meta = completeMeta()
    malformed.coverage.tokenState = "complete"
    malformed.coverage.costState = "complete"
    malformed.coverage.overallState = "complete"
    var unknownProvider = Codexpulse_Core_V1_DashboardSummaryProviderSlice()
    unknownProvider.provider = "future-client"
    malformed.providers = [unknownProvider]
    let malformedPresentation = DashboardSummaryPresentation(malformed)
    try expect(
        malformedPresentation.providers.isEmpty && malformedPresentation.isPartial,
        "an unknown client identity must be dropped and surfaced as partial, never relabeled as Codex"
    )
}

private func testDashboardDSHRecordedUsageCoverage() throws {
    var slice = Codexpulse_Core_V1_DashboardSummaryProviderSlice()
    slice.provider = "dsh"
    slice.coverageState = "partial"
    slice.totals.totalTokens.value = 75
    slice.totals.totalTokens.unit = "tokens"
    slice.totals.missingUsageRequestCount = 1
    let localization = AppLocalization(preference: .chineseSimplified)
    let total = DisplayMetric.known(100, unit: "tokens")
    guard let card = DashboardSummaryPresentation.ProviderCard(slice) else {
        throw TestFailure.mismatch("DSH provider card is missing")
    }
    try expect(card.tokenShare(of: total) == 0.75
        && card.usageCoverageNote(localization: localization) == "1 次请求缺少用量",
        "DSH must show its recorded share alongside the missing request count")
    slice.totals.clearTotalTokens()
    slice.totals.clearMissingUsageRequestCount()
    guard let unknown = DashboardSummaryPresentation.ProviderCard(slice) else {
        throw TestFailure.mismatch("DSH provider card is missing")
    }
    try expect(unknown.tokenShare(of: total) == nil && unknown.missingUsageRequestCount == nil,
        "unknown usage must not produce a zero share or a fabricated missing count")
}

private func testDashboardSummarySeparatesPartialEstimateFromCursorReportedCost() throws {
    var response = Codexpulse_Core_V1_DashboardSummaryResponse()
    response.coverage.knownCostProviderCount = 3
    response.coverage.totalProviderCount = 3
    response.coverage.costState = "partial"
    response.totals.estimatedUsdMicros.value = 400_000
    response.totals.estimatedUsdMicros.unit = "usd_micros"

    var cursor = Codexpulse_Core_V1_DashboardSummaryProviderSlice()
    cursor.provider = "cursor"
    cursor.costState = "partial"
    cursor.totals.estimatedUsdMicros.value = 400_000
    cursor.totals.estimatedUsdMicros.unit = "usd_micros"
    cursor.reportedUsdMicros.value = 4_940_000
    cursor.reportedUsdMicros.unit = "usd_micros"
    cursor.reportedCostSource = "cursor.dashboard"
    response.providers = [cursor]

    let localization = AppLocalization(preference: .chineseSimplified)
    let presentation = DashboardSummaryPresentation(response)
    try expect(
        presentation.costCoverageCaption(localization: localization)
            == "部分可估算 · 覆盖 3 / 3 个客户端",
        "summary KPI must identify a known partial API-equivalent subtotal"
    )
    guard let cursorCard = presentation.providers.first else {
        throw TestFailure.mismatch("Cursor summary provider is missing")
    }
    let cursorCost = cursorCard.costDetails(localization: localization)
    try expect(
        cursorCost.estimatedText == "$0.40 · 部分可估算"
            && cursorCost.reportedText == "实际上报 $4.94",
        "Cursor partial estimate and official reported charge must remain visibly separate"
    )
    let english = AppLocalization(preference: .englishUS)
    let englishCost = cursorCard.costDetails(localization: english)
    try expect(
        presentation.costCoverageCaption(localization: english)
            == "Partial estimate · 3 / 3 clients covered"
            && englishCost.estimatedText == "$0.40 · Partial estimate"
            && englishCost.reportedText == "Reported $4.94",
        "partial estimate and reported cost copy must remain explicit in English"
    )

    cursor.provider = "codex"
    cursor.costState = "complete"
    response.providers = [cursor]
    guard let codexCard = DashboardSummaryPresentation(response).providers.first else {
        throw TestFailure.mismatch("Codex summary provider is missing")
    }
    let codexCost = codexCard.costDetails(localization: localization)
    try expect(
        codexCost.estimatedText == "$0.40" && codexCost.reportedText == nil,
        "reported charge copy must stay Cursor-specific"
    )
}

private func testDashboardSummaryRequestUsesSharedLocalDayRange() throws {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "America/New_York")!
    let now = calendar.date(from: DateComponents(timeZone: calendar.timeZone, year: 2026, month: 3, day: 5, hour: 15))!
    let today = FeatureRequestFactory.dashboardSummary(range: .today, now: now, calendar: calendar)
    let week = FeatureRequestFactory.dashboardSummary(range: .sevenDays, now: now, calendar: calendar)
    try expect(
        today.range.timeZone == "America/New_York"
            && today.granularity == "hour"
            && today.range.startDate == "2026-03-05"
            && today.range.endDateExclusive == "2026-03-06"
            && today.activityRange.timeZone == "America/New_York"
            && today.activityRange.startDate == "2025-03-06"
            && today.activityRange.endDateExclusive == "2026-03-06"
            && week.granularity == "day"
            && week.range.startDate == "2026-02-27"
            && week.range.endDateExclusive == "2026-03-06"
            && week.activityRange == today.activityRange,
        "summary Today/7D/30D must share one IANA timezone range and an independent trailing 365-day activity range"
    )
}

private func testDashboardSummaryTrendLayoutKeepsEndpointBarsInsidePlot() throws {
    let viewSource = try mainWindowSource("DashboardSummaryView.swift")
    let cases: [(DateRangePreset, Double, Double)] = [
        (.today, 24, 16),
        (.sevenDays, 64, 36),
        (.thirtyDays, 20, 14),
    ]
    for (range, expectedBarWidth, expectedPadding) in cases {
        let layout = DashboardSummaryTrendChartLayout(range: range)
        try expect(
            layout.barWidth == expectedBarWidth
                && layout.horizontalPlotPadding == expectedPadding,
            "dashboard trend layout must preserve the reviewed density for \(range.rawValue)"
        )
        try expect(
            layout.horizontalPlotPadding > layout.barWidth / 2,
            "dashboard trend endpoint bars must fit inside the plot for \(range.rawValue)"
        )
    }

    try expect(
        DashboardSummaryTrendChartLayout(range: .sevenDays).axisTickIndices(pointCount: 7)
            == [0, 1, 2, 3, 4, 5, 6],
        "seven-day trend labels must use every real daily bucket, including both endpoints"
    )
    try expect(
        DashboardSummaryTrendChartLayout(range: .thirtyDays).axisTickIndices(pointCount: 30)
            == [0, 5, 10, 15, 19, 24, 29],
        "thirty-day trend labels must stay sparse while retaining both endpoints"
    )
    try expect(
        DashboardSummaryTrendChartLayout(range: .today).axisTickIndices(pointCount: 19)
            == [0, 4, 7, 11, 14, 18],
        "today trend labels must sample real hourly buckets while retaining both endpoints"
    )
    try expect(
        DashboardSummaryTrendChartLayout(range: .sevenDays).axisTickIndices(pointCount: 0).isEmpty
            && DashboardSummaryTrendChartLayout(range: .sevenDays).axisTickIndices(pointCount: 1) == [0],
        "trend label selection must handle empty and single-point series"
    )
    try expect(
        viewSource.contains("AxisMarks(values: trendAxisTicks)")
            && viewSource.contains("AxisValueLabel(anchor: .top)"),
        "dashboard trend date labels must be centered on explicit real-bucket ticks"
    )
}

private func testAPISubscriptionsPageKeepsIndependentProductScope() throws {
    let rootSource = try mainWindowSource("RootView.swift")
    let pageSource = try mainWindowSource("APISubscriptionsView.swift")
    let settingsSource = try mainWindowSource("SourcesJobsSettingsViews.swift")
    let credentialSource = try appSupportSource("APISubscriptionCredentials.swift")
    let runtimeSource = try appSupportSource("AppRuntime.swift")
    let heatmapSource = try mainWindowSource("APISubscriptionActivityHeatmapView.swift")
    let english = try appSupportLocalization("en")
    let chinese = try appSupportLocalization("zh-Hans")
    try expect(
        rootSource.contains("Section(localization.text(\"sidebar.section.apiSubscriptions\"))")
            && rootSource.contains("case .apiSubscriptions:")
            && rootSource.contains("model.selectedFeature == .apiSubscriptions"),
        "API 与订阅 must have an independent sidebar row, page, and title"
    )
    try expect(
        pageSource.contains("deepSeekCard(response.deepSeek)")
            && pageSource.contains("openCodeGoCard(response.openCodeGo)")
            && pageSource.contains("APISubscriptionActivityHeatmapView(")
            && pageSource.contains("import Charts")
            && pageSource.contains("VStack(alignment: .leading, spacing: 16) {")
            && pageSource.contains("Picker(localization.textValue(\"余额周期\")")
            && pageSource.contains("localization.textValue(\"余额趋势\")")
            && pageSource.contains("LineMark(")
            && pageSource.contains(".interpolationMethod(.stepEnd)")
            && pageSource.contains("RuleMark(y:")
            && pageSource.contains(".chartXScale(range: .plotDimension(")
            && pageSource.contains(".onContinuousHover")
            && pageSource.contains("localization.textValue(\"期初记录\")")
            && pageSource.contains("localization.textValue(\"当前余额\")")
            && pageSource.contains("localization.textValue(\"余额变化\")")
            && pageSource.contains("localization.textValue(\"总充值（采样估算）\")")
            && pageSource.contains("localization.textValue(\"总消耗（采样估算）\")")
            && pageSource.contains("localization.format(\"本周期首次记录于 %@\"")
            && !pageSource.contains("HStack(alignment: .top, spacing: 16)")
            && pageSource.contains("case \"five_hour\": localization.textValue(\"5 小时额度\")")
            && pageSource.contains("case \"weekly\": localization.textValue(\"周额度\")")
            && pageSource.contains("case \"monthly\": localization.textValue(\"月额度\")")
            && pageSource.contains("failureTitle(status.failureCode)")
            && pageSource.contains("localization.format(\"更新于 %@\"")
            && !pageSource.contains("Session")
            && !pageSource.contains("Token"),
        "API 与订阅 must use full-width provider rows and show DeepSeek natural-period balance changes"
    )
    try expect(
        heatmapSource.contains("APISubscriptionActivityCalendarPresentation(")
            && heatmapSource.contains("activityHeatmapColor(for: day.intensity, tint: .blue)")
            && heatmapSource.contains(".onContinuousHover")
            && heatmapSource.contains("DeepSeek 总充值")
            && heatmapSource.contains("OpenCode Go 5 小时峰值已用")
            && !heatmapSource.contains("净变化")
            && !heatmapSource.contains("Text(\"Token")
            && !heatmapSource.contains("localization.textValue(\"Token"),
        "all API and subscription activity must share one Codex-blue heatmap without net-change or Token copy"
    )
    try expect(
        settingsSource.contains("SecureField(localizedCopy(\"输入新 key\")")
            && settingsSource.contains("service: .deepSeek")
            && settingsSource.contains("service: .openCodeGo")
            && settingsSource.contains("localizedCopy(\"密钥保存在本机私有凭据库中")
            && credentialSource.contains("Codexpulse_Core_V1_APICredentialStatusResponse")
            && credentialSource.contains("response.deepSeekConfigured")
            && credentialSource.contains("response.openCodeGoConfigured")
            && !credentialSource.contains("import Security")
            && !credentialSource.contains("Keychain")
            && runtimeSource.contains("$0.apiCredentialStatus")
            && runtimeSource.contains("$0.updateAPICredential")
            && !runtimeSource.contains("KeychainAPISubscriptionCredentialStore")
            && !runtimeSource.contains("secretsProvider")
            && english.contains("\"网络连接失败\" = \"Network connection failed\";")
            && english.contains("\"5 小时额度\" = \"5-hour quota\";")
            && chinese.contains("\"网络连接失败\" = \"网络连接失败\";")
            && chinese.contains("\"5 小时额度\" = \"5 小时额度\";"),
        "API keys must be managed through the Helper-owned private credential database"
    )
}

private func testAPISubscriptionBalanceTrendPresentationKeepsContinuousExactSamples() throws {
    var series = Codexpulse_Core_V1_APISubscriptionCurrencyBalanceSeries()
    series.currency = "CNY"
    for sample in [
        (1_000 as Int64, "50.00", "0.00", "50.00"),
        (4_000 as Int64, "43.60", "0.00", "43.60"),
    ] {
        var point = Codexpulse_Core_V1_APISubscriptionBalanceTrendPoint()
        point.observedAtMs = sample.0
        point.total = sample.1
        point.granted = sample.2
        point.toppedUp = sample.3
        series.points.append(point)
    }

    guard let presentation = APISubscriptionBalanceTrendPresentation(series: series) else {
        throw TestFailure.mismatch("valid exact balance samples must build a trend presentation")
    }
    try expect(
        presentation.currency == "CNY"
            && presentation.points.map(\.totalText) == ["50.00", "43.60"]
            && presentation.points.map(\.date) == [
                Date(timeIntervalSince1970: 1),
                Date(timeIntervalSince1970: 4),
            ],
        "trend presentation must preserve exact labels and every sample across time gaps"
    )
    try expect(
        presentation.direction == .decrease
            && abs(presentation.yDomain.lowerBound - 42.96) < 0.000_001
            && abs(presentation.yDomain.upperBound - 50.64) < 0.000_001,
        "trend presentation must derive direction and a readable adaptive y-domain"
    )
    try expect(
        presentation.nearest(to: Date(timeIntervalSince1970: 2.5))?.observedAtMs == 1_000,
        "equal-distance trend selection must prefer the earlier sample"
    )

    series.points[1].total = "invalid"
    try expect(
        APISubscriptionBalanceTrendPresentation(series: series) == nil,
        "invalid decimal geometry must not render as a misleading balance trend"
    )
}

private func testAPISubscriptionActivityCalendarUsesSharedBlueIntensityLevels() throws {
    var response = Codexpulse_Core_V1_APISubscriptionActivityCalendar()
    response.reportingTimeZone = "UTC"
    for sample in [
        ("2026-08-15", nil as String?, nil as Double?),
        ("2026-08-16", "1.00", 10),
        ("2026-08-17", "2.00", 62.5),
        ("2026-08-18", "4.00", 40),
        ("2026-08-19", "8.00", 80),
    ] {
        var day = Codexpulse_Core_V1_APISubscriptionActivityDay()
        day.dateKey = sample.0
        day.startsAtMs = Int64(DateFormatter.apiSubscriptionTest.date(from: sample.0)!.timeIntervalSince1970 * 1_000)
        if let consumption = sample.1 {
            var activity = Codexpulse_Core_V1_DeepSeekDailyActivity()
            activity.currency = "CNY"
            activity.totalRecharged = "0.00"
            activity.totalConsumed = consumption
            activity.sampleCount = 2
            day.deepSeek = [activity]
        }
        if let usedPercent = sample.2 {
            var activity = Codexpulse_Core_V1_OpenCodeGoFiveHourDailyActivity()
            activity.maxFiveHourUsedPercent = usedPercent
            activity.latestFiveHourUsedPercent = usedPercent
            activity.latestFiveHourRemainingPercent = 100 - usedPercent
            activity.sampleCount = 2
            day.openCodeGo = activity
        }
        response.days.append(day)
    }

    guard let presentation = APISubscriptionActivityCalendarPresentation(
        response,
        currency: "CNY"
    ) else {
        throw TestFailure.mismatch("valid unified activity facts must build a calendar presentation")
    }
    let levels = Dictionary(uniqueKeysWithValues: presentation.days.map { ($0.id, $0.intensity) })
    try expect(
        presentation.currency == "CNY"
            && levels["2026-08-15"] == .unknown
            && levels["2026-08-16"] == .low
            && levels["2026-08-17"] == .high
            && levels["2026-08-18"] == .high
            && levels["2026-08-19"] == .veryHigh,
        "API subscription activity must reuse Codex intensity levels and let either provider drive one cell"
    )
    let selected = presentation.days.last
    try expect(
        selected?.deepSeekTotalConsumed == "8.00"
            && selected?.deepSeekTotalRecharged == "0.00"
            && selected?.openCodeGoMaxUsedPercent == 80,
        "selected-day details must keep DeepSeek and OpenCode Go facts separate from cell color"
    )
}

private extension DateFormatter {
    static let apiSubscriptionTest: DateFormatter = {
        let formatter = DateFormatter()
        formatter.calendar = Calendar(identifier: .gregorian)
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.timeZone = TimeZone(identifier: "UTC")
        formatter.dateFormat = "yyyy-MM-dd"
        return formatter
    }()
}

private func testAPISubscriptionCredentialStatusMapsRPCBooleans() throws {
    var response = Codexpulse_Core_V1_APICredentialStatusResponse()
    response.deepSeekConfigured = true
    response.openCodeGoConfigured = false
    let status = APISubscriptionCredentialStatus(response)
    try expect(status.deepSeekConfigured, "DeepSeek credential status")
    try expect(!status.openCodeGoConfigured, "OpenCode Go credential status")
}

private func testOverviewHeaderAndBreakdownStayLocaleStable() throws {
    let source = try mainWindowSource("RootView.swift")
    try expect(
        source.contains(".labelsHidden()")
            && source.contains("Picker(\"活动指标\"")
            && source.contains(".fixedSize(horizontal: false, vertical: true)")
            && source.contains(".id(model.localization.preference.rawValue)")
            && source.contains(
                "Text(verbatim: localization.textValue(range.title)).tag(range)"
            ),
        "overview range and activity controls must keep stable dimensions in every language"
    )
    try expect(
        source.contains("Text(localization.textValue(title))")
            && source.contains("localization.textValue(detailTitle)")
            && source.contains("localization.textValue(\"悬停柱体查看详情\")")
            && source.contains("let localization: AppLocalization")
            && source.contains("localization: localization"),
        "dynamic overview labels and idle hints must use the explicit App localization"
    )
}

private func testLocaleSensitiveControlsAndPopoverCopyStayStable() throws {
    let quotaSource = try mainWindowSource("QuotaHealthViews.swift")
    try expect(
        quotaSource.contains("Text(\"用量范围\")")
            && quotaSource.contains("Picker(\"用量范围\"")
            && quotaSource.contains("Picker(\"严重性\"")
            && quotaSource.components(separatedBy: ".labelsHidden()").count >= 4,
        "quota and status filters must reserve picker width for values in both languages"
    )

    let settingsSource = try mainWindowSource("SourcesJobsSettingsViews.swift")
    try expect(
        settingsSource.contains(".id(model.localization.preference.rawValue)")
            && settingsSource.contains(
                "ProductCopy.settingOption($0, localization: model.localization)"
            )
            && settingsSource.contains("Text(verbatim:"),
        "native settings pickers must rebuild and render options with the selected App language"
    )

    let popoverSource = try mainWindowSource("StatusItemController.swift")
    try expect(
        popoverSource.contains(".id(model.localization.preference.rawValue)")
            && popoverSource.contains("\"当前可用 %@\"")
            && !popoverSource.contains("credits.totalCount")
            && !popoverSource.contains("credits.redeemedCount")
            && !popoverSource.contains("unavailableCount(credits)")
            && !popoverSource.contains(
                "Text(\"\\(optionalCount(credits.availableCount)) 可用"
            )
            && popoverSource.contains("Text(verbatim: localization.textValue(title))"),
        "popover sections and reset-credit counts must rerender without mixed-language copy"
    )
}

private func testSettingsOverviewRangeFallbackMatchesProductOptions() throws {
    let source = try mainWindowSource("SourcesJobsSettingsViews.swift")
    try expect(
        source.contains(
            "fallback: [\"quota_week\", \"today\", \"seven_days\", \"thirty_days\"]"),
        "settings fallback must expose the same overview ranges as the product")
}

private func testSettingsExplainsAutomaticDefaultHome() throws {
    let source = try mainWindowSource("SourcesJobsSettingsViews.swift")
    try expect(
        source.contains(
            "response.snapshot.home.configured ? \"已配置\" : \"未配置 Codex Home\""),
        "settings must distinguish an unconfigured Codex Home from a failed launch")
    try expect(
        source.contains("没有 Codex Home 时，Cursor、Grok、DSH、Antigravity 和设置仍然可用。"),
        "settings must keep Cursor, Grok, DSH, Antigravity, and Settings available without a Codex Home")
}

private enum FakeLoginItemServiceError: Error {
    case privatePlatformDetails
}

@MainActor
private final class FakeLoginItemService: LoginItemServiceManaging {
    var status: LoginItemRegistrationStatus
    var statusAfterRegister: LoginItemRegistrationStatus = .enabled
    var statusAfterUnregister: LoginItemRegistrationStatus = .notRegistered
    var registerFails = false
    var unregisterFails = false
    private(set) var statusReadCount = 0
    private(set) var registerCount = 0
    private(set) var unregisterCount = 0
    private(set) var openSystemSettingsCount = 0

    init(status: LoginItemRegistrationStatus) {
        self.status = status
    }

    func readStatus() -> LoginItemRegistrationStatus {
        statusReadCount += 1
        return status
    }

    func register() throws {
        registerCount += 1
        status = statusAfterRegister
        if registerFails {
            throw FakeLoginItemServiceError.privatePlatformDetails
        }
    }

    func unregister() throws {
        unregisterCount += 1
        status = statusAfterUnregister
        if unregisterFails {
            throw FakeLoginItemServiceError.privatePlatformDetails
        }
    }

    func openSystemSettings() {
        openSystemSettingsCount += 1
    }
}

@MainActor
private func testLoginItemDefaultsToSystemStatusWithoutRegistration() throws {
    let service = FakeLoginItemService(status: .notRegistered)
    let settings = LoginItemSettingsModel(service: service)

    try expect(!settings.isRequested, "not-registered system status must render the toggle off")
    try expect(service.statusReadCount == 1, "initialization must read the real system status once")
    try expect(service.registerCount == 0, "initialization must never silently register the app")
    try expect(service.unregisterCount == 0, "initialization must never mutate the login item")
}

@MainActor
private func testLoginItemRegistrationAndExternalStatusDrift() throws {
    let service = FakeLoginItemService(status: .notRegistered)
    let settings = LoginItemSettingsModel(service: service)

    settings.setRequested(true)
    try expect(service.registerCount == 1, "turning the toggle on must register exactly once")
    try expect(settings.status == .enabled, "successful registration must use enabled readback")
    try expect(settings.isRequested, "enabled system status must render the toggle on")
    try expect(settings.actionFailure == nil, "successful registration must clear action failures")

    settings.setRequested(false)
    try expect(service.unregisterCount == 1, "turning the toggle off must unregister exactly once")
    try expect(
        settings.status == .notRegistered && !settings.isRequested,
        "successful unregistration must use not-registered readback"
    )

    service.status = .enabled
    settings.refreshStatus()
    try expect(
        settings.status == .enabled && settings.isRequested,
        "an external registration must replace the displayed state with current system status"
    )

    service.status = .notFound
    settings.refreshStatus()
    try expect(
        settings.status == .notFound && !settings.isRequested,
        "not-found system status must stay distinct from successful registration"
    )
}

@MainActor
private func testLoginItemRequiresApprovalUsesRegisteredIntent() throws {
    let service = FakeLoginItemService(status: .notRegistered)
    service.statusAfterRegister = .requiresApproval
    service.registerFails = true
    let settings = LoginItemSettingsModel(service: service)

    settings.setRequested(true)
    try expect(
        settings.status == .requiresApproval && settings.isRequested,
        "requires-approval readback must keep the registered intent visible"
    )
    try expect(
        settings.actionFailure == nil,
        "requires-approval system status must explain the outcome instead of showing a false failure"
    )

    settings.openSystemSettings()
    try expect(
        service.openSystemSettingsCount == 1,
        "approval guidance must use the injected System Settings opener"
    )

    settings.setRequested(false)
    try expect(
        service.unregisterCount == 1
            && settings.status == .notRegistered
            && !settings.isRequested,
        "requires-approval state must remain cancellable through system unregistration"
    )
}

@MainActor
private func testLoginItemFailuresRestoreAuthoritativeState() throws {
    let registrationService = FakeLoginItemService(status: .notRegistered)
    registrationService.statusAfterRegister = .notRegistered
    registrationService.registerFails = true
    let registrationSettings = LoginItemSettingsModel(service: registrationService)

    registrationSettings.setRequested(true)
    try expect(
        registrationSettings.status == .notRegistered && !registrationSettings.isRequested,
        "failed registration must restore the toggle from system readback"
    )
    try expect(
        registrationSettings.actionFailure == .registrationFailed,
        "failed registration must expose only the stable registration failure"
    )

    let unregistrationService = FakeLoginItemService(status: .enabled)
    unregistrationService.statusAfterUnregister = .enabled
    unregistrationService.unregisterFails = true
    let unregistrationSettings = LoginItemSettingsModel(service: unregistrationService)

    unregistrationSettings.setRequested(false)
    try expect(
        unregistrationSettings.status == .enabled && unregistrationSettings.isRequested,
        "failed unregistration must restore the toggle from system readback"
    )
    try expect(
        unregistrationSettings.actionFailure == .unregistrationFailed,
        "failed unregistration must expose only the stable unregistration failure"
    )

    unregistrationService.status = .notRegistered
    unregistrationSettings.refreshStatus()
    try expect(
        unregistrationSettings.actionFailure == nil,
        "a later external status change must clear the obsolete action failure"
    )
}

private func testLoginItemServiceManagementWiringAndCopy() throws {
    let adapterSource = try mainWindowSource("MainAppLoginItemService.swift")
    try expect(
        adapterSource.contains("SMAppService = .mainApp")
            && adapterSource.contains("try service.register()")
            && adapterSource.contains("try service.unregister()"),
        "the platform adapter must use SMAppService.mainApp registration APIs"
    )
    for status in [".notRegistered", ".enabled", ".requiresApproval", ".notFound"] {
        try expect(
            adapterSource.contains(status),
            "the platform adapter must map every SMAppService status: \(status)"
        )
    }

    let delegateSource = try mainWindowSource("AppDelegate.swift")
    try expect(
        delegateSource.contains(
            "func applicationDidBecomeActive(_ notification: Notification) {\n"
                + "        guard !configuration.smokeMode else { return }\n"
                + "        loginItemSettings.refreshStatus()"),
        "application activation must refresh the login-item system status"
    )

    let settingsSource = try mainWindowSource("SourcesJobsSettingsViews.swift")
    try expect(
        settingsSource.contains(".onAppear { loginItemSettings.refreshStatus() }"),
        "re-entering Settings must refresh the login-item system status"
    )
    try expect(
        settingsSource.contains("settings.login-at-launch")
            && settingsSource.contains("等待系统批准")
            && settingsSource.contains("登录项不可用")
            && settingsSource.contains("打开系统登录项设置")
            && settingsSource.contains("无需点击“保存更改”")
            && settingsSource.contains(
                "loginItemSettings.isChanging || loginItemSettings.status == .notFound"
            ),
        "Settings must expose stable controls and copy for every actionable login-item state"
    )
    try expect(
        !settingsSource.contains("localizedDescription")
            && !adapterSource.contains("localizedDescription"),
        "login-item UI must not expose raw platform error text"
    )
}

private func testStatusPillUsesProductCopy() throws {
    let source = try mainWindowSource("FeatureViewSupport.swift")
    try expect(
        source.contains("ProductCopy.status"), "status pills must map raw states to product copy")
    try expect(
        !source.contains("if value.hasID"),
        "attribution copy must not fall back to raw backend identifiers")
    try expect(
        source.contains("return \"其他\"") && !source.contains("return \"暂未归类\""),
        "unclassified project usage must use the approved Other label")
    try expect(ProductCopy.status("not_configured") == "未配置", "setup states must use product copy")
    try expect(
        ProductCopy.settingOption("future_channel") == "其他选项",
        "unknown setting options must not expose raw backend values")

    let healthSource = try mainWindowSource("QuotaHealthViews.swift")
    try expect(
        healthSource.contains("ProductCopy.impact(response.primary.impact)"),
        "health impact must map raw values to product copy")
    try expect(
        healthSource.contains("ProductCopy.protection(response.primary.protection)"),
        "health protection must map raw values to product copy")
    try expect(
        healthSource.contains("ProductCopy.reason(component.reason)"),
        "health reasons must map raw values to product copy")
}

private func testQuotaResetPresentationFormatsTrustedCurrentYearReset() throws {
    let presentation = QuotaResetPresentation(
        resetsAtMS: 1_785_911_400_000,
        resetRemainingMS: 534_600_000,
        referenceDate: Date(timeIntervalSince1970: 1_785_376_800),
        timeZone: TimeZone(identifier: "Asia/Shanghai")!
    )

    try expect(
        presentation.remainingText == "6 天 4 小时",
        "trusted quota countdown must retain the existing compact duration"
    )
    try expect(
        presentation.resetTimeText == "8月5日 14:30",
        "a reset in the reference year must omit the year and use the injected timezone"
    )
    try expect(
        presentation.compactText == "6 天 4 小时后 · 8月5日 14:30",
        "compact quota copy must combine the countdown with the authoritative reset timestamp"
    )
}

private func testQuotaResetPresentationRejectsMissingAndUntrustedFacts() throws {
    let referenceDate = Date(timeIntervalSince1970: 1_785_376_800)
    let timeZone = TimeZone(identifier: "Asia/Shanghai")!
    let missing = QuotaResetPresentation(
        resetsAtMS: nil,
        resetRemainingMS: nil,
        referenceDate: referenceDate,
        timeZone: timeZone
    )
    try expect(
        missing.remainingText == "--"
            && missing.resetTimeText == "--"
            && missing.compactText == "重置时间待定",
        "missing reset facts must use one stable unavailable fallback"
    )

    for remainingMS in [Int64(0), -1] {
        let presentation = QuotaResetPresentation(
            resetsAtMS: 1_785_911_400_000,
            resetRemainingMS: remainingMS,
            referenceDate: referenceDate,
            timeZone: timeZone
        )
        try expect(
            presentation.remainingText == "--"
                && presentation.resetTimeText == "--"
                && presentation.compactText == "重置时间待定",
            "zero or negative reset countdowns must not expose a reset timestamp"
        )
    }

    let missingTimestamp = QuotaResetPresentation(
        resetsAtMS: nil,
        resetRemainingMS: 3_600_000,
        referenceDate: referenceDate,
        timeZone: timeZone
    )
    try expect(
        missingTimestamp.remainingText == "1 小时"
            && missingTimestamp.resetTimeText == "--"
            && missingTimestamp.compactText == "1 小时后 · --",
        "a trusted countdown may remain visible when the absolute timestamp is unavailable"
    )

    for invalidResetAtMS in [Int64(0), 1_785_373_200_000] {
        let inconsistent = QuotaResetPresentation(
            resetsAtMS: invalidResetAtMS,
            resetRemainingMS: 3_600_000,
            referenceDate: referenceDate,
            timeZone: timeZone
        )
        try expect(
            inconsistent.remainingText == "--"
                && inconsistent.resetTimeText == "--"
                && inconsistent.compactText == "重置时间待定",
            "an invalid or expired reset timestamp must invalidate its contradictory countdown"
        )
    }
}

private func testQuotaResetPresentationUsesTimezoneForYearBoundary() throws {
    let referenceDate = Date(timeIntervalSince1970: 1_798_729_200)
    let resetAtMS: Int64 = 1_798_738_200_000
    let remainingMS: Int64 = 9_000_000

    let shanghai = QuotaResetPresentation(
        resetsAtMS: resetAtMS,
        resetRemainingMS: remainingMS,
        referenceDate: referenceDate,
        timeZone: TimeZone(identifier: "Asia/Shanghai")!
    )
    try expect(
        shanghai.resetTimeText == "2027年1月1日 01:30",
        "a reset crossing the injected timezone's year boundary must include the year"
    )

    let utc = QuotaResetPresentation(
        resetsAtMS: resetAtMS,
        resetRemainingMS: remainingMS,
        referenceDate: referenceDate,
        timeZone: TimeZone(secondsFromGMT: 0)!
    )
    try expect(
        utc.resetTimeText == "12月31日 17:30",
        "the same instant must use the injected timezone before deciding whether to show the year"
    )
}

private func testQuotaResetPresentationIsUsedByEveryQuotaSurface() throws {
    let root = try mainWindowSource("RootView.swift")
    try expect(
        root.contains("QuotaResetPresentation(")
            && root.contains("reset.compactText")
            && root.contains("overview.quota.reset.\\(window.id)"),
        "Overview quota windows must show the shared reset copy on a stable accessibility surface"
    )

    let popover = try mainWindowSource("StatusItemController.swift")
    try expect(
        popover.contains("QuotaResetPresentation(")
            && popover.contains("距离重置：%@")
            && popover.contains("重置时间：%@")
            && popover.contains("popover.quota.reset.\\(window.id)"),
        "the status popover must expose separate countdown and reset-time rows"
    )

    let quotaDetail = try mainWindowSource("QuotaHealthViews.swift")
    try expect(
        quotaDetail.contains("QuotaResetPresentation(")
            && quotaDetail.contains("key: \"重置时间\"")
            && quotaDetail.contains("value: reset.resetTimeText")
            && quotaDetail.contains("quota.window.reset-time.\\(presentation.id)"),
        "quota detail cards must expose the shared reset timestamp below the countdown"
    )
}

private func testStatusItemRefreshReadsCommittedState() throws {
    let source = try mainWindowSource("StatusItemController.swift")
    try expect(
        source.contains("model.statusStore.$fallbackPhase\n            .receive(on: RunLoop.main)\n            .sink"),
        "status item refresh must run after Published state has committed"
    )
    try expect(
        source.contains(
            "displayPreferences.$style\n            .removeDuplicates()\n            .receive(on: RunLoop.main)\n            .sink"),
        "status item style refresh must run after Published preference has committed"
    )
    try expect(
        source.contains(
            "func verifyNativeSurfacesForSmoke(\n        requireSummary: Bool\n"
				+ "    ) async -> (passed: Bool, summary: String) {"
        )
			&& source.contains("await waitForNativeSmoke({ self.model.statusPresentation != nil })")
			&& source.contains("updateStatusBarView()")
            && source.contains("statusBarView.superview === button")
            && source.contains("statusBarView.preferredWidth > 0")
            && source.contains("if requireSummary && !statusBarView.hasSummary {"),
        "native surface smoke must accept empty Home fallback but require summary when quota data exists"
    )
    let contentSource = try mainWindowSource("StatusBarQuotaContentView.swift")
    try expect(
        contentSource.contains("var hasSummary: Bool { summary != nil }")
            && contentSource.contains("guard let summary else {")
            && contentSource.contains("textWidth(fallbackText, font: fallbackFont)"),
        "status bar view must distinguish summary readiness while keeping a deterministic fallback width"
    )
    let delegateSource = try mainWindowSource("AppDelegate.swift")
    try expect(
        delegateSource.contains("let surfaces = await nativeSurfaceSmokeSummary(")
            && delegateSource.contains("requireStatusSummary: !overview.quotaWindows.isEmpty"),
        "native surface smoke must derive summary strictness from authoritative overview quota data"
    )
    try expect(
        contentSource.contains("QuotaLevel(remainingPercent: summary.remainingPercent)")
            && contentSource.contains("case .healthy: return NSColor.systemGreen")
            && contentSource.contains("case .warning: return NSColor.systemYellow")
            && contentSource.contains("case .critical: return NSColor.systemRed"),
        "status bar progress must use semantic green, yellow, and red remaining-quota colors"
    )
}

private func testApplicationMenuRegistersNativeCommands() throws {
    let source = try mainWindowSource("AppDelegate.swift")
    try expect(
        source.contains(
            "NSMenuItem(\n            title: \"关于 Codex Pulse\",\n            action: #selector(showAboutPanel(_:))"
        ),
        "application menu must register the native About command"
    )
    try expect(
        source.contains(
            "NSMenuItem(\n            title: \"设置…\",\n            action: #selector(showSettings(_:)),\n            keyEquivalent: \",\""
        ),
        "application menu must register Settings with the standard Command-comma shortcut"
    )
    try expect(
        source.contains(
            "NSMenuItem(\n            title: \"检查更新…\",\n            action: #selector(checkForUpdates(_:))"
        ),
        "application menu must register the Check for Updates command"
    )
    try expect(
        source.contains("NSApp.orderFrontStandardAboutPanel(sender)"),
        "About must use the native standard About panel"
    )
}

@MainActor
private func testNativeEditMenuRoutesPasteThroughTheResponderChain() throws {
    let editItem = NativeEditMenu.make(localization: .englishUS)
    guard let editMenu = editItem.submenu,
          let pasteItem = editMenu.items.first(where: {
              $0.action == #selector(NSText.paste(_:))
          })
    else {
        throw TestFailure.mismatch("Edit menu must register the standard paste: command")
    }
    try expect(editMenu.title == "Edit", "Edit menu title must be localized")
    try expect(pasteItem.target == nil, "Paste must route through the current first responder")
    try expect(pasteItem.keyEquivalent == "v", "Paste must use the V key equivalent")
    try expect(
        pasteItem.keyEquivalentModifierMask == .command,
        "Paste must use the standard Command-V shortcut"
    )
}

private func testApplicationMenuSettingsShowsTheExistingSettingsPage() throws {
    let source = try mainWindowSource("AppDelegate.swift")
    guard let settingsAction = source.range(of: "@objc private func showSettings"),
          let updateAction = source.range(
              of: "@objc private func checkForUpdates",
              range: settingsAction.upperBound..<source.endIndex
          )
    else {
        throw TestFailure.mismatch("application menu settings action was unavailable")
    }
    let settingsSource = source[settingsAction.lowerBound..<updateAction.lowerBound]
    try expect(
        settingsSource.contains("presentMainWindow(.open(.settings), sender: sender)"),
        "Settings must navigate through AppModel and reveal the existing main window"
    )
}

private func testMainWindowReopenPreservesTheCurrentFeature() throws {
    let request = MainWindowNavigationRequest.revealCurrent

    try expect(
        request.navigationTarget == nil,
        "reopening the main window must not request a navigation change"
    )
}

private func testExplicitMainWindowNavigationUsesTheRequestedFeature() throws {
    try expect(
        MainWindowNavigationRequest.open(.overview).navigationTarget == .overview,
        "the explicit Overview action must still open Overview"
    )
    try expect(
        MainWindowNavigationRequest.open(.settings).navigationTarget == .settings,
        "the explicit Settings action must finish on Settings"
    )
}

private func testApplicationMenuUpdateUsesSparkleAndObservedHelperPolicy() throws {
    let source = try mainWindowSource("AppDelegate.swift")
    try expect(
        source.contains("import CodexPulseUpdater")
            && source.contains("private var updater: SparkleAppUpdater?")
            && source.contains("updater.checkForUpdates()"),
        "Check for Updates must use the embedded Sparkle updater"
    )
    try expect(
        source.contains("model.$updatePolicy")
            && source.contains("self?.updater?.apply(policy)"),
        "Sparkle must observe the Helper-owned update policy"
    )
    try expect(
        !source.contains("releasesURLString")
            && !source.contains("openExternalURL(releasesURL)"),
        "the legacy browser-only update path must be removed"
    )
}

private func testSparkleStartsWithoutRacingTheHelperOwnedPolicy() throws {
    let source = try updaterSource("SparkleAppUpdater.swift")
    guard let disableChecks = source.range(
        of: "engine.automaticallyChecksForUpdates = policy.automaticallyChecks"
    ),
          let startUpdater = source.range(
              of: "standardController.startUpdater()"
          )
    else {
        throw TestFailure.mismatch(
            "Sparkle startup policy ordering was unavailable"
        )
    }
    try expect(
        disableChecks.lowerBound < startUpdater.lowerBound,
        "Sparkle must stay offline until the Helper-owned policy is applied"
    )
}

private func testUpdateInstallationBlocksTerminationAfterUncleanHelperShutdown() throws {
    let source = try mainWindowSource("AppDelegate.swift")
    try expect(
        source.contains("updater?.installationInProgress == true")
            && source.contains("await model.prepareForUpdateInstallation()")
            && source.contains("case .blocked(let outcome):")
            && source.contains("sender.reply(toApplicationShouldTerminate: false)"),
        "Sparkle installation must not replace the bundle after a forced or uncertain Helper stop"
    )
    try expect(
        !source.contains("updater?.resetBlockedInstallation()")
            && source.contains("model.start()")
            && source.contains("presentUpdateInstallationBlocked(outcome)"),
        "a blocked install must retain Sparkle's scheduled intent, restart the model, and explain the failure"
    )
}

private func testApplicationMenuIsSkippedForSmokeLaunches() throws {
    let source = try mainWindowSource("AppDelegate.swift")
    guard let normalLaunch = source.range(
        of: "        } else {\n            NSApp.setActivationPolicy(.regular)"
    ),
          let modelStart = source.range(
              of: "        model.start()",
              range: normalLaunch.upperBound..<source.endIndex
          )
    else {
        throw TestFailure.mismatch("application launch branches were unavailable")
    }
    let smokeLaunchSource = source[..<normalLaunch.lowerBound]
    let normalLaunchSource = source[normalLaunch.lowerBound..<modelStart.lowerBound]
    try expect(
        !smokeLaunchSource.contains("installApplicationMenu()")
            && normalLaunchSource.contains("installApplicationMenu()"),
        "application menu must install only on the normal App launch path"
    )
}

private func testInitialWindowUsesScreenAwarePreferredLayout() throws {
    let source = try mainWindowSource("AppDelegate.swift")
    try expect(
        source.contains("MainWindowLayout.initialContentSize(")
            && source.contains("screen.visibleFrame.width")
            && source.contains("screen.visibleFrame.height"),
        "initial window must fit the preferred layout inside the active screen"
    )
    try expect(
        !source.contains("window.setContentSize(NSSize(width: 1_080, height: 720))"),
        "initial window must not retain the clipped 1080x720 fixed size"
    )
}

private func testNativeSmokeForcesOverviewTransitionLast() throws {
    let source = try mainWindowSource("AppDelegate.swift")
    try expect(
        source.contains(
            "let renderOrder = AppFeature.allCases.filter { $0 != .overview } + [.overview]"
        ),
        "native smoke must finish with a real overview route transition"
    )
    try expect(
        source.contains("for feature in renderOrder"),
        "native smoke must render every route in the transition-safe order"
    )
}

private func testPopoverUsesWeeklyProjectTokenRanking() throws {
    let source = try mainWindowSource("StatusItemController.swift")
    try expect(
        source.contains("title: \"本周项目 Token 排行\"")
            && source.contains("overview.weeklyProjectRanking")
            && source.contains("Text(metricText(project.tokens))")
            && !source.contains("tokens: project.tokenBreakdown"),
        "popover must render the weekly project Token ranking with total-only values"
    )
    try expect(
        !source.contains("title: \"最近会话\"")
            && !source.contains("overview.sessions.prefix(5)"),
        "popover must replace recent sessions instead of adding a second long list"
    )

    let preferences = try mainWindowSource("StatusBarDisplayPreferences.swift")
    try expect(
        preferences.contains("showProjectRanking")
            && !preferences.contains("showRecentSessions")
            && !preferences.contains("showSessionCost"),
        "popover settings must describe the project ranking instead of retired session controls"
    )
}

private func testSettingsIntervalsUseAuthoritativeBounds() throws {
    let source = try mainWindowSource("SourcesJobsSettingsViews.swift")
    try expect(source.contains("hasMinimum"), "settings intervals must read their minimum from editable fields")
    try expect(source.contains("hasMaximum"), "settings intervals must read their maximum from editable fields")
}

private func testOverviewRangeIncludesQuotaWeek() throws {
	try expect(
		DateRangePreset.allCases.map(\.rawValue).contains("quota_month"),
		"overview ranges must expose a distinct Cursor monthly quota preset"
	)
	try expect(
		DateRangePreset.quotaMonth.title == "月额度"
			&& ProductCopy.settingOption("quota_month") == "月额度",
		"Cursor monthly quota range must use the same user-facing copy everywhere"
	)
    guard let quotaWeek = DateRangePreset.allCases.first(where: { $0.rawValue == "quota_week" }) else {
        throw TestFailure.mismatch("overview ranges must include quota_week")
    }
    try expect(quotaWeek.title == "周额度", "quota_week title must be user-facing")
    try expect(
        ProductCopy.settingOption("quota_week") == "周额度",
        "settings must use the same quota-week copy as overview"
    )
}

private func waitUntil(
    _ context: String,
    timeout: Duration = .seconds(2),
    condition: @escaping @Sendable () async -> Bool
) async throws {
    let clock = ContinuousClock()
    let deadline = clock.now.advanced(by: timeout)
    while clock.now < deadline {
        if await condition() { return }
        try await sleepForTest(.milliseconds(10))
    }
    throw TestFailure.mismatch("timed out: \(context)")
}

private actor StateRecorder {
    private var phases: [String] = []

    func append(_ state: CoreConnectionState) {
        switch state {
        case .idle: phases.append("idle")
        case .starting: phases.append("starting")
        case .handshaking: phases.append("handshaking")
        case .loadingOverview: phases.append("loading_overview")
        case .readyWithoutProvider: phases.append("ready_without_provider")
        case .normal: phases.append("normal")
        case .partial: phases.append("partial")
        case .recovery: phases.append("recovery")
        case .restartRequired: phases.append("restart_required")
        case .stale: phases.append("stale")
        case .unavailable: phases.append("unavailable")
        case .cancelled: phases.append("cancelled")
        case .shuttingDown: phases.append("shutting_down")
        case .stopped: phases.append("stopped")
        }
    }

    func snapshot() -> [String] { phases }
}

private actor LoadingStateBarrier {
    private var isBlockingLoading = false
    private var loadingReleased = false
    private var loadingEntryCount = 0
    private var loadingWaiters: [CheckedContinuation<Void, Never>] = []

    func accept(_ state: CoreConnectionState) async {
        guard case .loadingOverview = state else { return }
        loadingEntryCount += 1
        isBlockingLoading = true
        guard !loadingReleased else { return }
        await withCheckedContinuation { continuation in
            loadingWaiters.append(continuation)
        }
    }

    func isBlocking() -> Bool {
        isBlockingLoading && !loadingReleased
    }

    func entryCount() -> Int {
        loadingEntryCount
    }

    func release() {
        loadingReleased = true
        let waiters = loadingWaiters
        loadingWaiters.removeAll()
        waiters.forEach { $0.resume() }
    }
}

private actor CompletionFlag {
    private var completed = false

    func markCompleted() {
        completed = true
    }

    func isCompleted() -> Bool {
        completed
    }
}

private actor ForegroundSurfaceRecorder {
    private var overviewTimestamps: [Int64] = []
    private var unavailableCount = 0

    func append(_ state: AppViewState) {
        switch state {
        case .overview(let overview), .partial(let overview), .stale(let overview, _):
            overviewTimestamps.append(overview.evaluatedAtMS)
        case .unavailable:
            unavailableCount += 1
        default:
            break
        }
    }

    func appendStatusPhase(_ phase: StatusBarFallbackPhase) {
        if phase == .unavailable { unavailableCount += 1 }
    }

    func appendStatusOverview(_ overview: OverviewPresentation?) {
        if let overview { overviewTimestamps.append(overview.evaluatedAtMS) }
    }

    func observedUnavailable() -> Bool {
        unavailableCount > 0
    }

    func unavailableCountValue() -> Int {
        unavailableCount
    }

    func latestOverviewTimestamp() -> Int64? {
        overviewTimestamps.last
    }
}

private func sleepForTest(_ duration: Duration) async throws {
    let components = duration.components
    let seconds = max(
        0,
        Double(components.seconds) + Double(components.attoseconds) / 1e18
    )
    try await Task.sleep(nanoseconds: UInt64(seconds * 1e9))
}

private actor FakeSupervisor: HelperSupervising {
    private var starts = 0
    private var stops = 0
    private let startFailure: Bool
    private let startDelay: Duration

    init(startFailure: Bool = false, startDelay: Duration = .zero) {
        self.startFailure = startFailure
        self.startDelay = startDelay
    }

    func start() async throws -> RunningHelper {
        starts += 1
        if startDelay != .zero { try await sleepForTest(startDelay) }
        if startFailure { throw FakeFailure.unavailable }
        return RunningHelper(
            processID: 42,
            socketPath: "/private/tmp/cp-test/core.sock",
            databasePath: "/private/tmp/cp-test/data/test.db",
            preferencesPath: "/private/tmp/cp-test/preferences.json",
            bearerToken: "test-only"
        )
    }

    func waitForExit(timeout: Duration) async throws -> Int32 { 0 }

    func stop(mode: HelperStopMode) async { stops += 1 }

    func counts() -> (Int, Int) { (starts, stops) }
}

private actor FakeCore: AppCoreServing {
    private var bootstrapResponse: Codexpulse_Core_V1_BootstrapResponse
    private var recoveryReceipt: Codexpulse_Core_V1_MigrationRecoveryReceipt
    private var responses: OverviewResponses
    private var failOverview = false
    private var failOverviewProjects = false
    private var failTokenActivity = false
    private var failOverviewInvocation = false
    private var failAccount = false
    private var accountOverride: Codexpulse_Core_V1_AccountSnapshotResponse?
    private var handshakeFailure = false
    private var handshakeError: CoreClientError?
    private var overviewDelay: Duration = .zero
    private var cursorQuota: Codexpulse_Core_V1_QuotaCurrentResponse?
    private var cursorQuotaDelay: Duration = .zero
    private var accountDelay: Duration = .zero
    private var handshakeDelay: Duration = .zero
    private var bootstrapDelay: Duration = .zero
    private var shutdownDelay: Duration = .zero
    private var calls: [String] = []
    private var usageRequests: [Codexpulse_Core_V1_UsageCostRequest] = []
    private var quotaRequests: [Codexpulse_Core_V1_QuotaCurrentRequest] = []
    private var tokenActivityRequests: [Codexpulse_Core_V1_UsageCostRequest] = []
    private var invocationRequests: [Codexpulse_Core_V1_InvocationUsageRequest] = []
    private var sessionRequests: [Codexpulse_Core_V1_ListSessionsRequest] = []
    private var projectRequests: [Codexpulse_Core_V1_ListProjectsRequest] = []
    private var featureSessionPlans: [SessionPagePlan] = []
    private var featureSessionDetailPlans: [SessionDetailPlan] = []
    private var featureProjectDetailPlans: [ProjectDetailPlan] = []
    private var featureSourceDetailPlans: [SourceDetailPlan] = []
    private var featureJobDetailPlans: [JobDetailPlan] = []
    private var featureHealthDetailPlans: [HealthDetailPlan] = []
    private var invalidationDomain: String?
    private var invalidationDelay: Duration = .zero
    private var quotaRefreshDelay: Duration = .zero
    private var quotaRefreshFetched = true
    private var settingsReadFailuresRemaining = 0
    private var settingsResponses: [Codexpulse_Core_V1_SettingsResponse] = []
    private var hasServedCatalogSettings = false
    private var pricingCatalogResponse = Codexpulse_Core_V1_PricingCatalogCurrentResponse()
    private var pricingCatalogCalls = 0
    private var settingsUpdateFailure = false
    private var settingsReadDelay: Duration = .zero
    private var settingsUpdateDelay: Duration = .zero
    private var subscriptionListPlans: [CodexSubscriptionListPlan] = []
    private var subscriptionMutationReceipt = Codexpulse_Core_V1_CodexSubscriptionMutationReceipt()
    private var subscriptionMutationFails = false
    private var subscriptionListRequests: [Codexpulse_Core_V1_CodexSubscriptionAccountsRequest] = []
    private var accountSnapshotRequests: [Codexpulse_Core_V1_AccountSnapshotRequest] = []
    private var overviewBarrierClosed = false
    private var overviewBarrierWaiters: [CheckedContinuation<Void, Never>] = []
    private var invalidationHandler:
        (@Sendable (Codexpulse_Core_V1_QueryInvalidationEvent) async throws -> Void)?
    private var nextInvalidationSequence: UInt64 = 1
    private var activeUsageCalls = 0
    private var completedUsageCalls = 0
    private var maximumConcurrentUsageCalls = 0
    private var invalidationStreamCalls = 0
    private var holdInitialStreamReadiness = false
    private var initialStreamReadinessReleased = false
    private var initialStreamReadinessWaiters: [CheckedContinuation<Void, Never>] = []
    private var disconnectInitialStreamAfterReady = false
    private var initialStreamDisconnectReleased = false
    private var initialStreamDisconnectWaiters: [CheckedContinuation<Void, Never>] = []
    private var holdReconnectStreamReadiness = false
    private var reconnectStreamReadinessReleased = false
    private var reconnectStreamReadinessWaiters: [CheckedContinuation<Void, Never>] = []
    private var reconnectReadySignalCount = 1
    private var blockSystemWillSleep = false
    private var systemWillSleepReleased = false
    private var systemWillSleepWaiters: [CheckedContinuation<Void, Never>] = []
    private var readyInvalidationStreamCalls = 0
    private var completedAccountCalls = 0

    init(
        bootstrap: Codexpulse_Core_V1_BootstrapResponse,
        recoveryReceipt: Codexpulse_Core_V1_MigrationRecoveryReceipt = .init(),
        responses: OverviewResponses
    ) {
        self.bootstrapResponse = bootstrap
        self.recoveryReceipt = recoveryReceipt
        self.responses = responses
    }

    func setOverviewFailure(_ value: Bool) { failOverview = value }
    func setOverviewProjectFailure(_ value: Bool) { failOverviewProjects = value }
    func setTokenActivityFailure(_ value: Bool) { failTokenActivity = value }
    func setOverviewInvocationFailure(_ value: Bool) { failOverviewInvocation = value }
    func setAccountFailure(_ value: Bool) { failAccount = value }
    func setResponses(_ value: OverviewResponses) { responses = value }
    func setAccountOverride(_ value: Codexpulse_Core_V1_AccountSnapshotResponse?) {
        accountOverride = value
    }
    func setHandshakeFailure(_ value: Bool) { handshakeFailure = value }
    func setHandshakeError(_ value: CoreClientError?) { handshakeError = value }
    func setOverviewDelay(_ value: Duration) { overviewDelay = value }
    func setCursorQuota(_ value: Codexpulse_Core_V1_QuotaCurrentResponse?) { cursorQuota = value }
    func setCursorQuotaDelay(_ value: Duration) { cursorQuotaDelay = value }
    func setAccountDelay(_ value: Duration) { accountDelay = value }
    func setHandshakeDelay(_ value: Duration) { handshakeDelay = value }
    func setBootstrapDelay(_ value: Duration) { bootstrapDelay = value }
    func setShutdownDelay(_ value: Duration) { shutdownDelay = value }
    func setFeatureSessionPlans(_ plans: [SessionPagePlan]) { featureSessionPlans = plans }
    func setFeatureSessionDetailPlans(_ plans: [SessionDetailPlan]) {
        featureSessionDetailPlans = plans
    }
    func setFeatureProjectDetailPlans(_ plans: [ProjectDetailPlan]) {
        featureProjectDetailPlans = plans
    }
    func setFeatureSourceDetailPlans(_ plans: [SourceDetailPlan]) {
        featureSourceDetailPlans = plans
    }
    func setFeatureJobDetailPlans(_ plans: [JobDetailPlan]) {
        featureJobDetailPlans = plans
    }
    func setFeatureHealthDetailPlans(_ plans: [HealthDetailPlan]) {
        featureHealthDetailPlans = plans
    }
    func setInvalidation(domain: String?, delay: Duration = .zero) {
        invalidationDomain = domain
        invalidationDelay = delay
    }
    func setQuotaRefreshDelay(_ value: Duration) { quotaRefreshDelay = value }
    func setQuotaRefreshFetched(_ value: Bool) { quotaRefreshFetched = value }
    func setSettingsReadFailures(_ count: Int) { settingsReadFailuresRemaining = count }
    func setSettingsReadDelay(_ value: Duration) { settingsReadDelay = value }
    func setSettingsUpdateDelay(_ value: Duration) { settingsUpdateDelay = value }
    func setSettingsResponses(_ values: [Codexpulse_Core_V1_SettingsResponse], updateFailure: Bool) {
        settingsResponses = values
        settingsUpdateFailure = updateFailure
    }
    func setCodexSubscriptionListPlans(_ plans: [CodexSubscriptionListPlan]) {
        subscriptionListPlans = plans
    }
    func setCodexSubscriptionMutation(
        result: Codexpulse_Core_V1_CodexSubscriptionMutationResult = .applied,
        reason: String? = nil,
        fails: Bool = false
    ) {
        var receipt = Codexpulse_Core_V1_CodexSubscriptionMutationReceipt()
        receipt.result = result
        if let reason {
            receipt.reason = reason
        }
        subscriptionMutationReceipt = receipt
        subscriptionMutationFails = fails
    }
    func setPricingCatalogResponse(_ value: Codexpulse_Core_V1_PricingCatalogCurrentResponse) {
        pricingCatalogResponse = value
    }
    func prepareUnavailableOverviewRecovery() {
        failOverview = true
        overviewBarrierClosed = true
    }
    func prepareOverviewBarrier() {
        overviewBarrierClosed = true
    }
    func prepareInitialStreamReadinessBarrier() {
        holdInitialStreamReadiness = true
        initialStreamReadinessReleased = false
    }
    func releaseInitialStreamReadinessBarrier() {
        initialStreamReadinessReleased = true
        let waiters = initialStreamReadinessWaiters
        initialStreamReadinessWaiters.removeAll()
        waiters.forEach { $0.resume() }
    }
    func prepareReconnectWithoutInvalidationReplay() {
        disconnectInitialStreamAfterReady = true
        initialStreamDisconnectReleased = false
        holdReconnectStreamReadiness = true
        reconnectStreamReadinessReleased = false
    }
    func disconnectInitialInvalidationStream() {
        initialStreamDisconnectReleased = true
        let waiters = initialStreamDisconnectWaiters
        initialStreamDisconnectWaiters.removeAll()
        waiters.forEach { $0.resume() }
    }
    func releaseReconnectStreamReadiness() {
        reconnectStreamReadinessReleased = true
        let waiters = reconnectStreamReadinessWaiters
        reconnectStreamReadinessWaiters.removeAll()
        waiters.forEach { $0.resume() }
    }
    func setReconnectReadySignalCount(_ count: Int) {
        reconnectReadySignalCount = max(1, count)
    }
    func prepareSystemWillSleepBarrier() {
        blockSystemWillSleep = true
        systemWillSleepReleased = false
    }
    func releaseSystemWillSleepBarrier() {
        systemWillSleepReleased = true
        let waiters = systemWillSleepWaiters
        systemWillSleepWaiters.removeAll()
        waiters.forEach { $0.resume() }
    }
    func publishOverviewInvalidations(
        count: Int,
        recovered: Bool,
        domain: String = "index"
    ) async {
        if recovered { failOverview = false }
        guard let invalidationHandler else { return }
        for _ in 0..<count {
            var event = Codexpulse_Core_V1_QueryInvalidationEvent()
            event.version = CodexPulseTransportContract.invalidationVersion
            event.domain = domain
            event.sequence = nextInvalidationSequence
            nextInvalidationSequence += 1
            try? await invalidationHandler(event)
        }
    }
    func releaseOverviewBarrier() {
        overviewBarrierClosed = false
        let waiters = overviewBarrierWaiters
        overviewBarrierWaiters.removeAll()
        waiters.forEach { $0.resume() }
    }
    func releaseNextOverviewBarrierWaiter() {
        guard !overviewBarrierWaiters.isEmpty else { return }
        overviewBarrierWaiters.removeFirst().resume()
    }
    func overviewBarrierWaiterCount() -> Int { overviewBarrierWaiters.count }
    func overviewRecoveryStats() -> (
        usageCalls: Int,
        completedUsageCalls: Int,
        maximumConcurrentUsageCalls: Int
    ) {
        (usageRequests.count, completedUsageCalls, maximumConcurrentUsageCalls)
    }
    func invalidationStreamCallCount() -> Int { invalidationStreamCalls }
    func initialStreamReadinessWaiterCount() -> Int { initialStreamReadinessWaiters.count }
    func initialStreamDisconnectWaiterCount() -> Int { initialStreamDisconnectWaiters.count }
    func reconnectStreamReadinessWaiterCount() -> Int { reconnectStreamReadinessWaiters.count }
    func systemWillSleepWaiterCount() -> Int { systemWillSleepWaiters.count }
    func readyInvalidationStreamCallCount() -> Int { readyInvalidationStreamCalls }
    func overviewCoreCallCount() -> Int {
        calls.filter {
            $0 == "quota"
                || $0 == "quota-pace"
                || $0 == "usage"
                || $0 == "sessions"
                || $0 == "projects"
                || $0 == "health"
        }.count
    }
    func overviewBatchCallCount() -> Int {
        calls.filter { $0 == "quota" }.count
    }
    func recordedCalls() -> [String] { calls }
    func recordedUsageRequests() -> [Codexpulse_Core_V1_UsageCostRequest] { usageRequests }
    func recordedQuotaRequests() -> [Codexpulse_Core_V1_QuotaCurrentRequest] { quotaRequests }
    func recordedTokenActivityRequests() -> [Codexpulse_Core_V1_UsageCostRequest] {
        tokenActivityRequests
    }
    func recordedInvocationRequests() -> [Codexpulse_Core_V1_InvocationUsageRequest] {
        invocationRequests
    }
    func recordedSessionRequests() -> [Codexpulse_Core_V1_ListSessionsRequest] { sessionRequests }
    func recordedProjectRequests() -> [Codexpulse_Core_V1_ListProjectsRequest] { projectRequests }
    func recordedCompletedAccountCalls() -> Int { completedAccountCalls }
    func recordedPricingCatalogCalls() -> Int { pricingCatalogCalls }
    func recordedAccountSnapshotRequests() -> [Codexpulse_Core_V1_AccountSnapshotRequest] {
        accountSnapshotRequests
    }
    func recordedCodexSubscriptionListRequests() -> [Codexpulse_Core_V1_CodexSubscriptionAccountsRequest] {
        subscriptionListRequests
    }

    func handshake(
        clientName: String,
        clientVersion: String,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_HandshakeResponse {
        calls.append("handshake")
        if handshakeDelay != .zero { try await sleepForTest(handshakeDelay) }
        if let handshakeError { throw handshakeError }
        if handshakeFailure { throw FakeFailure.unavailable }
        var response = Codexpulse_Core_V1_HandshakeResponse()
        response.contractVersion = CodexPulseTransportContract.version
        response.transport = CodexPulseTransportContract.transport
        return response
    }

    func bootstrap(
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_BootstrapResponse {
        calls.append("bootstrap")
        if bootstrapDelay != .zero { try await sleepForTest(bootstrapDelay) }
        return bootstrapResponse
    }

    func usageCost(
        _ request: Codexpulse_Core_V1_UsageCostRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_UsageCostResponse {
        if request.hasExactRange,
           request.exactRange.endAtMs - request.exactRange.startAtMs > 300 * 86_400_000 {
            calls.append("token-activity")
            tokenActivityRequests.append(request)
            let shouldFail = failOverview || failTokenActivity
            await waitForOverviewBarrier()
            if overviewDelay != .zero { try await sleepForTest(overviewDelay) }
            if shouldFail { throw FakeFailure.unavailable }
            var response = responses.tokenActivityUsage
            response.providerContext.effectiveProvider = request.provider.provider
            return response
        }
        calls.append("usage")
        usageRequests.append(request)
        let shouldFail = failOverview
        activeUsageCalls += 1
        maximumConcurrentUsageCalls = max(maximumConcurrentUsageCalls, activeUsageCalls)
        defer {
            activeUsageCalls -= 1
            completedUsageCalls += 1
        }
        await waitForOverviewBarrier()
        if overviewDelay != .zero { try await sleepForTest(overviewDelay) }
        if shouldFail { throw FakeFailure.unavailable }
        var response = responses.usage
        response.providerContext.effectiveProvider = request.provider.provider
        return response
    }

    func invocationUsage(
        _ request: Codexpulse_Core_V1_InvocationUsageRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_InvocationUsageResponse {
        calls.append("invocation")
        invocationRequests.append(request)
        let shouldFail = failOverview || (request.topLimit == 5 && failOverviewInvocation)
        await waitForOverviewBarrier()
        if overviewDelay != .zero { try await sleepForTest(overviewDelay) }
        if shouldFail { throw FakeFailure.unavailable }
        var response = responses.invocationUsage
        response.providerContext.effectiveProvider = request.provider.provider
        return response
    }

    func pricingCatalogCurrent(
		_ request: Codexpulse_Core_V1_PricingCatalogCurrentRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_PricingCatalogCurrentResponse {
        pricingCatalogCalls += 1
		var response = pricingCatalogResponse
		response.providerContext.effectiveProvider = request.provider.provider
		return response
    }

    func quotaCurrent(
        _ request: Codexpulse_Core_V1_QuotaCurrentRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_QuotaCurrentResponse {
        calls.append("quota")
        quotaRequests.append(request)
        let shouldFail = failOverview
        await waitForOverviewBarrier()
        if overviewDelay != .zero { try await sleepForTest(overviewDelay) }
        let isCursor = request.provider.provider == AgentProvider.cursor.rawValue
        if isCursor, cursorQuotaDelay != .zero { try await sleepForTest(cursorQuotaDelay) }
        if shouldFail { throw FakeFailure.unavailable }
		var response = isCursor ? (cursorQuota ?? responses.quota) : responses.quota
		response.providerContext.effectiveProvider = request.provider.provider
		return response
    }

    func quotaPace(
        _ request: Codexpulse_Core_V1_QuotaPaceRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_QuotaPaceResponse {
        calls.append("quota-pace")
        let shouldFail = failOverview
        await waitForOverviewBarrier()
        if overviewDelay != .zero { try await sleepForTest(overviewDelay) }
        if shouldFail { throw FakeFailure.unavailable }
		var response = responses.quotaPace
		response.providerContext.effectiveProvider = request.provider.provider
		return response
    }

    func accountSnapshot(
		_ request: Codexpulse_Core_V1_AccountSnapshotRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_AccountSnapshotResponse {
        calls.append("account")
        accountSnapshotRequests.append(request)
        defer { completedAccountCalls += 1 }
        if accountDelay != .zero { try await sleepForTest(accountDelay) }
        if failAccount { throw FakeFailure.unavailable }
        return accountOverride ?? responses.account ?? .init()
    }

    func listCodexSubscriptionAccounts(
        _ request: Codexpulse_Core_V1_CodexSubscriptionAccountsRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionAccountsResponse {
        calls.append("codex_subscription_list")
        subscriptionListRequests.append(request)
        guard !subscriptionListPlans.isEmpty else { throw FakeFailure.unavailable }
        let plan = subscriptionListPlans.removeFirst()
        if plan.delay != .zero { try await sleepForTest(plan.delay) }
        if plan.fails { throw FakeFailure.unavailable }
        return plan.response
    }

    func createCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_CreateCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        calls.append("codex_subscription_create:\(request.manualEntryID)")
        if subscriptionMutationFails { throw FakeFailure.unavailable }
        return subscriptionMutationReceipt
    }

    func updateCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_UpdateCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        calls.append("codex_subscription_update:\(request.accountID)")
        if subscriptionMutationFails { throw FakeFailure.unavailable }
        return subscriptionMutationReceipt
    }

    func deleteCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_DeleteCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        calls.append("codex_subscription_delete:\(request.accountID)")
        if subscriptionMutationFails { throw FakeFailure.unavailable }
        return subscriptionMutationReceipt
    }

    func linkCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_LinkCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        calls.append("codex_subscription_link:\(request.detectedAccountID)")
        if subscriptionMutationFails { throw FakeFailure.unavailable }
        return subscriptionMutationReceipt
    }

    func unlinkCodexSubscriptionAccount(
        _ request: Codexpulse_Core_V1_UnlinkCodexSubscriptionAccountRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        calls.append("codex_subscription_unlink:\(request.detectedAccountID)")
        if subscriptionMutationFails { throw FakeFailure.unavailable }
        return subscriptionMutationReceipt
    }

    func linkLegacyQuotaHistory(
        _ request: Codexpulse_Core_V1_LinkLegacyQuotaHistoryRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        calls.append("legacy_quota_history_link:\(request.detectedAccountID)")
        if subscriptionMutationFails { throw FakeFailure.unavailable }
        return subscriptionMutationReceipt
    }

    func unlinkLegacyQuotaHistory(
        _ request: Codexpulse_Core_V1_UnlinkLegacyQuotaHistoryRequest
    ) async throws -> Codexpulse_Core_V1_CodexSubscriptionMutationReceipt {
        calls.append("legacy_quota_history_unlink:\(request.detectedAccountID)")
        if subscriptionMutationFails { throw FakeFailure.unavailable }
        return subscriptionMutationReceipt
    }

    func listSessions(
        _ request: Codexpulse_Core_V1_ListSessionsRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_SessionListResponse {
        calls.append("sessions")
        sessionRequests.append(request)
        let isOverviewRequest = request.query.page.limit == 5
            && request.query.sort.first?.field == "totalTokens"
            && request.query.hasExactTimeRange
        if !isOverviewRequest, !featureSessionPlans.isEmpty {
            let plan = featureSessionPlans.removeFirst()
            if plan.delay != .zero { try await sleepForTest(plan.delay) }
            if plan.fails { throw FakeFailure.unavailable }
            return plan.response
        }
        let shouldFail = failOverview
        await waitForOverviewBarrier()
        if overviewDelay != .zero { try await sleepForTest(overviewDelay) }
        if shouldFail { throw FakeFailure.unavailable }
        var response = responses.sessions
        response.providerContext.effectiveProvider = request.query.provider.provider
        return response
    }

    func sessionDetail(
        _ request: Codexpulse_Core_V1_SessionDetailRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_SessionDetailResponse {
        calls.append("session-detail:\(request.sessionID)")
        guard !featureSessionDetailPlans.isEmpty else { throw FakeFailure.unavailable }
        let plan = featureSessionDetailPlans.removeFirst()
        if plan.delay != .zero { try await sleepForTest(plan.delay) }
        if plan.fails { throw FakeFailure.unavailable }
        return plan.response
    }

    func listProjects(
        _ request: Codexpulse_Core_V1_ListProjectsRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_ProjectListResponse {
        calls.append("projects")
        projectRequests.append(request)
        let shouldFail = failOverview
        await waitForOverviewBarrier()
        if overviewDelay != .zero { try await sleepForTest(overviewDelay) }
        if request.query.page.limit == 5, failOverviewProjects { throw FakeFailure.unavailable }
        if shouldFail { throw FakeFailure.unavailable }
        if request.query.filters.contains(where: { $0.field == "confidence" }) {
            var response = responses.weeklyProjects
            response.providerContext.effectiveProvider = request.query.provider.provider
            return response
        }
        var response = Codexpulse_Core_V1_ProjectListResponse()
        response.meta = completeMeta()
        response.providerContext = responses.projects.providerContext
        response.providerContext.effectiveProvider = request.query.provider.provider
        return response
    }

    func projectDetail(
        _ request: Codexpulse_Core_V1_ProjectDetailRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_ProjectDetailResponse {
        calls.append("project-detail:\(request.dimensionKey)")
        guard !featureProjectDetailPlans.isEmpty else { throw FakeFailure.unavailable }
        let plan = featureProjectDetailPlans.removeFirst()
        if plan.fails { throw FakeFailure.unavailable }
        return plan.response
    }

    func source(
        _ request: Codexpulse_Core_V1_SourceRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_SourceDetailResponse {
        calls.append("source-detail:\(request.sourceKey)")
        guard !featureSourceDetailPlans.isEmpty else { throw FakeFailure.unavailable }
        let plan = featureSourceDetailPlans.removeFirst()
        if plan.fails { throw FakeFailure.unavailable }
        return plan.response
    }

    func job(
        _ request: Codexpulse_Core_V1_JobRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_JobDetailResponse {
        calls.append("job-detail:\(request.jobID)")
        guard !featureJobDetailPlans.isEmpty else { throw FakeFailure.unavailable }
        let plan = featureJobDetailPlans.removeFirst()
        if plan.fails { throw FakeFailure.unavailable }
        return plan.response
    }

    func health(
        _ request: Codexpulse_Core_V1_HealthRequest,
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_HealthDetailResponse {
        calls.append("health-detail:\(request.eventID)")
        guard !featureHealthDetailPlans.isEmpty else { throw FakeFailure.unavailable }
        let plan = featureHealthDetailPlans.removeFirst()
        if plan.fails { throw FakeFailure.unavailable }
        return plan.response
    }

    func runRuntimeAction(
        _ request: Codexpulse_Core_V1_RuntimeActionRequest
    ) async throws -> Codexpulse_Core_V1_RuntimeActionReceipt {
        calls.append("runtime_action:\(request.action)")
        var receipt = Codexpulse_Core_V1_RuntimeActionReceipt()
        receipt.action = request.action
        receipt.pauseScope = request.action == "pause_all" ? "all" : "none"
        receipt.sourceState = "ready"
        receipt.transition = "applied"
        return receipt
    }

    func requestQuotaRefresh(
        _ request: Codexpulse_Core_V1_QuotaRefreshRequest
    ) async throws -> Codexpulse_Core_V1_QuotaRefreshReceipt {
        calls.append("quota_refresh:\(request.provider.provider):\(request.source)")
        if quotaRefreshDelay != .zero { try await sleepForTest(quotaRefreshDelay) }
        var receipt = Codexpulse_Core_V1_QuotaRefreshReceipt()
        receipt.source = request.source
        receipt.reason = quotaRefreshFetched ? "manual" : "normal_interval"
        receipt.fetched = quotaRefreshFetched
		receipt.providerContext.effectiveProvider = request.provider.provider
        return receipt
    }

    func requestProviderRefresh(
        _ request: Codexpulse_Core_V1_ProviderRefreshRequest
    ) async throws -> Codexpulse_Core_V1_ProviderRefreshReceipt {
        calls.append("provider_refresh:\(request.trigger)")
        var receipt = Codexpulse_Core_V1_ProviderRefreshReceipt()
        receipt.trigger = request.trigger
        for provider in ["codex", "cursor", "grok", "dsh", "agy"] {
            var result = Codexpulse_Core_V1_ProviderRefreshResult()
            result.provider = provider
            result.status = "skipped_unavailable"
            var component = Codexpulse_Core_V1_ProviderRefreshComponentResult()
            component.component = "local"
            component.status = "skipped_unavailable"
            component.reasonCode = "unavailable"
            result.components = [component]
            receipt.providers.append(result)
        }
        return receipt
    }

    func settings(
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_SettingsResponse {
        calls.append("settings")
        if settingsReadFailuresRemaining > 0 {
            settingsReadFailuresRemaining -= 1
            throw FakeFailure.unavailable
        }
        if settingsReadDelay != .zero { try await sleepForTest(settingsReadDelay) }
        if !hasServedCatalogSettings {
            hasServedCatalogSettings = true
            if let first = settingsResponses.first {
                return first
            }
            return makeSettingsResponse(revision: "revision-1", quotaEnabled: true)
        }
        if settingsResponses.isEmpty {
            return makeSettingsResponse(revision: "revision-1", quotaEnabled: true)
        }
        if settingsResponses.count == 1 { return settingsResponses[0] }
        return settingsResponses.removeFirst()
    }

    func updateSettings(
        _ request: Codexpulse_Core_V1_UpdateSettingsRequest
    ) async throws -> Codexpulse_Core_V1_SettingsUpdateReceipt {
        calls.append("settings_update:\(request.expectedRevision)")
        if settingsUpdateDelay != .zero { try await sleepForTest(settingsUpdateDelay) }
        if settingsUpdateFailure { throw FakeFailure.unavailable }
        var receipt = Codexpulse_Core_V1_SettingsUpdateReceipt()
        receipt.result = "applied"
        receipt.revision = settingsResponses.last?.snapshot.revision ?? request.expectedRevision
        return receipt
    }

    func healthProjection(
        retryPolicy: ReadRetryPolicy
    ) async throws -> Codexpulse_Core_V1_HealthProjectionResponse {
        calls.append("health")
        let shouldFail = failOverview
        await waitForOverviewBarrier()
        if overviewDelay != .zero { try await sleepForTest(overviewDelay) }
        if shouldFail { throw FakeFailure.unavailable }
        return responses.health
    }

    func migrationRecoveryRetry() async throws -> Codexpulse_Core_V1_MigrationRecoveryReceipt {
        calls.append("recovery_retry")
        return recoveryReceipt
    }

    func notifyLifecycle(
        _ event: LifecycleEvent
    ) async throws -> Codexpulse_Core_V1_LifecycleNotificationReceipt {
        calls.append("lifecycle:\(event.rawValue)")
        if event == .systemWillSleep, blockSystemWillSleep, !systemWillSleepReleased {
            await withCheckedContinuation { continuation in
                systemWillSleepWaiters.append(continuation)
            }
        }
        var response = Codexpulse_Core_V1_LifecycleNotificationReceipt()
        response.event = event.rawValue
        response.accepted = true
        return response
    }

    func consumeInvalidations(
        domains: [String],
        afterSequence: UInt64,
        onReady: @Sendable @escaping () async -> Void,
        onEvent: @Sendable @escaping (Codexpulse_Core_V1_QueryInvalidationEvent) async throws -> Void
    ) async throws {
        calls.append("stream:\(domains.joined(separator: ","))")
        invalidationStreamCalls += 1
        let streamCall = invalidationStreamCalls
        invalidationHandler = onEvent
        defer { invalidationHandler = nil }
        if streamCall == 1, holdInitialStreamReadiness, !initialStreamReadinessReleased {
            await withCheckedContinuation { continuation in
                initialStreamReadinessWaiters.append(continuation)
            }
            try Task.checkCancellation()
        }
        if streamCall == 2, holdReconnectStreamReadiness, !reconnectStreamReadinessReleased {
            await withCheckedContinuation { continuation in
                reconnectStreamReadinessWaiters.append(continuation)
            }
            try Task.checkCancellation()
        }
        let readySignalCount = streamCall == 2 ? reconnectReadySignalCount : 1
        for _ in 0..<readySignalCount {
            await onReady()
            readyInvalidationStreamCalls += 1
        }
        if streamCall == 1,
           disconnectInitialStreamAfterReady,
           !initialStreamDisconnectReleased
        {
            await withCheckedContinuation { continuation in
                initialStreamDisconnectWaiters.append(continuation)
            }
            throw FakeFailure.unavailable
        }
        if let invalidationDomain {
            if invalidationDelay != .zero { try await sleepForTest(invalidationDelay) }
            var event = Codexpulse_Core_V1_QueryInvalidationEvent()
            event.version = CodexPulseTransportContract.invalidationVersion
            event.domain = invalidationDomain
            event.sequence = 1
            try await onEvent(event)
        }
        let idleStream = AsyncStream<Void>.makeStream()
        for await _ in idleStream.stream {}
        try Task.checkCancellation()
    }

    private func waitForOverviewBarrier() async {
        guard overviewBarrierClosed else { return }
        await withCheckedContinuation { continuation in
            overviewBarrierWaiters.append(continuation)
        }
    }

    func shutdown(reason: String) async throws {
        calls.append("shutdown:\(reason)")
        if shutdownDelay != .zero { try await sleepForTest(shutdownDelay) }
    }
    func closeTransport() async { calls.append("close_transport") }
}

private func completeMeta() -> Codexpulse_Core_V1_ResponseMeta {
    var meta = Codexpulse_Core_V1_ResponseMeta()
    meta.version = "test-v1"
    meta.status = "complete"
    return meta
}

private func makePricingCatalogResponse() -> Codexpulse_Core_V1_PricingCatalogCurrentResponse {
    var response = Codexpulse_Core_V1_PricingCatalogCurrentResponse()
    response.meta = completeMeta()
    response.pricingVersion = "openai-api-test"
    response.source = "openai-api"
    response.currency = "USD"
    response.basis = "openai_api_standard_short_context_text"
    response.unitTokens.value = 1_000_000
    response.unitTokens.unit = "tokens"
    response.verifiedAtMs.value = 1_785_254_400_000
    response.verifiedAtMs.unit = "milliseconds"
    response.sourceURL = "https://developers.openai.com/api/docs/pricing"
    var item = Codexpulse_Core_V1_ModelReferencePrice()
    item.modelID = "gpt-5.4-mini"
    item.inputMicros.value = 750_000
    item.inputMicros.unit = "micro_usd"
    item.cachedInputMicros.value = 75_000
    item.cachedInputMicros.unit = "micro_usd"
    item.outputMicros.value = 4_500_000
    item.outputMicros.unit = "micro_usd"
    response.items = [item]
    return response
}

private func makeTokenActivityResponse() -> Codexpulse_Core_V1_UsageCostResponse {
    var response = Codexpulse_Core_V1_UsageCostResponse()
    response.meta = completeMeta()
    response.reportingTimeZone = "Asia/Shanghai"
    response.range.startAtMs = 1_753_632_000_000
    response.range.endAtMs = 1_785_137_400_000
    response.range.timeZone = "Asia/Shanghai"
    return response
}

private func makeInvocationProfileResponse(
    status: String = "complete",
    itemCount: Int = 2
) -> Codexpulse_Core_V1_InvocationUsageResponse {
    var response = Codexpulse_Core_V1_InvocationUsageResponse()
    response.meta = completeMeta()
    response.meta.status = status
    response.sourceClass = "all"
    response.granularity = "day"
    response.totals.toolCallCount.value = 1_248
    response.totals.toolCallCount.unit = "count"
    response.totals.distinctToolCount.value = 23
    response.totals.distinctToolCount.unit = "count"
    response.totals.skillActivityCount.value = 86
    response.totals.skillActivityCount.unit = "count"
    response.totals.distinctSkillCount.value = 12
    response.totals.distinctSkillCount.unit = "count"
    response.totals.sessionCount.value = 42
    response.totals.sessionCount.unit = "count"
    response.totals.toolFailureCount.value = 3
    response.totals.toolFailureCount.unit = "count"
    response.tools = (0..<itemCount).map { index in
        var item = Codexpulse_Core_V1_ToolUsageItem()
        item.name = "tool-\(index + 1)"
        item.callCount.value = Int64(500 - index * 40)
        item.callCount.unit = "count"
        item.sessionCount.value = Int64(30 - index)
        item.sessionCount.unit = "count"
        item.succeededCount.value = Int64(200 - index * 10)
        item.succeededCount.unit = "count"
        item.failedCount.value = Int64(index == 0 ? 3 : 0)
        item.failedCount.unit = "count"
        item.unknownCount.value = Int64(297 - index * 30)
        item.unknownCount.unit = "count"
        item.averageDurationMs.value = 850 + Int64(index * 100)
        item.averageDurationMs.unit = "milliseconds"
        item.lastSeenAtMs.value = 1_786_048_200_000 - Int64(index * 60_000)
        item.lastSeenAtMs.unit = "unix_ms"
        item.sources = ["response_function"]
        return item
    }
    response.skills = (0..<itemCount).map { index in
        var item = Codexpulse_Core_V1_SkillUsageItem()
        item.name = "skill-\(index + 1)"
        item.activityCount.value = Int64(80 - index * 7)
        item.activityCount.unit = "count"
        item.sessionCount.value = Int64(20 - index)
        item.sessionCount.unit = "count"
        item.explicitCount.value = Int64(30 - index * 2)
        item.explicitCount.unit = "count"
        item.fileLoadedCount.value = Int64(50 - index * 5)
        item.fileLoadedCount.unit = "count"
        item.lastSeenAtMs.value = 1_786_048_200_000 - Int64(index * 60_000)
        item.lastSeenAtMs.unit = "unix_ms"
        return item
    }
    return response
}

private func makeTokenActivityPoint(
    date: String,
    tokens: Int64,
    turns: Int64
) -> Codexpulse_Core_V1_TrendPoint {
    var point = Codexpulse_Core_V1_TrendPoint()
    point.key = date
    point.totals.totalTokens.value = tokens
    point.totals.totalTokens.unit = "tokens"
    point.totals.turnCount.value = turns
    point.totals.turnCount.unit = "count"
    return point
}

private func makeNormalBootstrap() -> Codexpulse_Core_V1_BootstrapResponse {
    var response = Codexpulse_Core_V1_BootstrapResponse()
    response.mode = "normal"
    return response
}

private func makeProviderContext(
    _ provider: AgentProvider = .codex
) -> Codexpulse_Core_V1_ProviderContext {
    var context = Codexpulse_Core_V1_ProviderContext()
    context.effectiveProvider = provider.rawValue
    return context
}

private func makeCursorMixedQuotaResponse(
    evaluatedAtMS: Int64 = 1_753_056_000_000,
    grokBotUsedPercent: Double? = 20,
    grokBotUnknownReason: String? = nil,
    grokBotWindowMinutes: Int64 = 8_640
) -> Codexpulse_Core_V1_QuotaCurrentResponse {
    var models = Codexpulse_Core_V1_CurrentWindow()
    models.windowKind = "primary"
    models.limitID = "cursor.models"
    models.limitName = "Cursor Models"
    models.windowMinutes = 44_640
    models.usedPercent = 10
    models.remainingPercent = 90
    models.resetsAtMs = evaluatedAtMS + 20 * 24 * 60 * 60 * 1_000
    models.freshness = "fresh"

    var other = Codexpulse_Core_V1_CurrentWindow()
    other.windowKind = "secondary"
    other.limitID = "cursor.other_models"
    other.limitName = "Other Models"
    other.windowMinutes = 43_200
    other.usedPercent = 0
    other.remainingPercent = 100
    other.resetsAtMs = models.resetsAtMs
    other.freshness = "fresh"

    var grokBot = Codexpulse_Core_V1_CurrentWindow()
    grokBot.windowKind = "additional:grok_bot"
    grokBot.limitID = "cursor.grok_bot"
    grokBot.limitName = "Grok Bot"
    grokBot.windowMinutes = grokBotWindowMinutes
    grokBot.resetsAtMs = evaluatedAtMS + 3 * 24 * 60 * 60 * 1_000
    grokBot.freshness = grokBotUnknownReason == "never_loaded" ? "never_loaded" : "fresh"
    if let grokBotUsedPercent {
        grokBot.usedPercent = grokBotUsedPercent
        grokBot.remainingPercent = 100 - grokBotUsedPercent
    }
    if let grokBotUnknownReason {
        grokBot.unknownReason = grokBotUnknownReason
    }

    var quota = Codexpulse_Core_V1_QuotaCurrentResponse()
    quota.meta = completeMeta()
    quota.providerContext = makeProviderContext(.cursor)
    quota.current.evaluatedAtMs = evaluatedAtMS
    quota.current.windows = [models, other, grokBot]
    return quota
}

private func makeCodexBinding(
    scope: String,
    generation: UInt64,
    state: String = "confirmed"
) -> Codexpulse_Core_V1_CodexAccountBinding {
    var binding = Codexpulse_Core_V1_CodexAccountBinding()
    binding.state = state
    if state == "confirmed" {
        binding.accountScope = scope
    }
    binding.bindingGeneration = generation
    binding.observedAtMs = 1_784_000_000_000
    return binding
}

private func makeResponses(
    partial: Bool = false,
    includeWeeklyQuota: Bool = true,
    quotaPace: Codexpulse_Core_V1_QuotaPaceResponse = .init(),
    accountScope: String = "default",
    quotaStatus: String = "complete",
    includeAccountResponse: Bool = true,
    includeAccountIdentity: Bool = true,
    accountType: String = "chatgpt",
    accountEmail: String? = "person@example.com",
    accountPlanType: String? = "pro",
    accountBindingScope: String? = nil,
    accountBindingGeneration: UInt64 = 1,
    accountBindingState: String = "confirmed",
    quotaRemainingPercent: Double = 0
) -> OverviewResponses {
    let providerContext = makeProviderContext()
    var accountResponse: Codexpulse_Core_V1_AccountSnapshotResponse?
    if includeAccountResponse {
        var response = Codexpulse_Core_V1_AccountSnapshotResponse()
        if includeAccountIdentity {
            var account = Codexpulse_Core_V1_CodexAccountIdentity()
            account.type = accountType
            if let accountEmail { account.email = accountEmail }
            if let accountPlanType { account.planType = accountPlanType }
            response.account = account
        }
        accountResponse = response
    }
    var usage = Codexpulse_Core_V1_UsageCostResponse()
    usage.meta = completeMeta()
    usage.providerContext = providerContext
    usage.totals.totalTokens.value = 0
    usage.totals.totalTokens.unit = "tokens"
    usage.totals.estimatedUsdMicros.unknownReason = "pricing_missing"
    usage.totals.estimatedUsdMicros.unit = "usd_micros"
    usage.range.startAtMs = 1_753_059_600_000 - 10_080 * 60_000
    usage.range.endAtMs = 1_753_056_000_000
    usage.range.timeZone = "Asia/Shanghai"
    var point = Codexpulse_Core_V1_TrendPoint()
    point.key = "2026-07-21"
    point.startAtMs.value = 1_753_046_400_000
    point.startAtMs.unit = "unix_ms"
    point.totals.totalTokens.value = 0
    point.totals.totalTokens.unit = "tokens"
    usage.trend = [point]

    var primary = Codexpulse_Core_V1_CurrentWindow()
    primary.windowKind = "primary"
    primary.limitID = "codex"
    primary.windowMinutes = 10_080
    primary.remainingPercent = quotaRemainingPercent
    primary.resetsAtMs = 1_753_059_600_000
    primary.resetRemainingMs = 3_600_000
    primary.freshness = "fresh"
    var secondary = Codexpulse_Core_V1_CurrentWindow()
    secondary.windowKind = "secondary"
    secondary.limitID = "codex"
    secondary.freshness = "unknown"
    secondary.unknownReason = "not_observed"
    var quota = Codexpulse_Core_V1_QuotaCurrentResponse()
    quota.meta = completeMeta()
    quota.meta.status = quotaStatus
    quota.current.accountScope = accountScope
    quota.current.windows = includeWeeklyQuota ? [primary, secondary] : []
    quota.current.evaluatedAtMs = 1_753_056_000_000
    quota.current.resetCredits.availableCount = 1
    quota.current.resetCredits.cumulativeRemainingMs = 3_600_000
    quota.current.resetCredits.nextExpiresAtMs = 1_753_059_600_000
    quota.current.resetCredits.freshness = "fresh"
    var availableCredit = Codexpulse_Core_V1_CurrentResetCreditItem()
    availableCredit.status = "available"
    availableCredit.type = "codex_rate_limits"
    availableCredit.grantedAtMs = 1_753_050_000_000
    availableCredit.expiresAtMs = 1_753_059_600_000
    availableCredit.remainingMs = 3_600_000
    quota.current.resetCredits.items = [availableCredit]

    var boundPace = quotaPace
    if let accountBindingScope {
        let binding = makeCodexBinding(
            scope: accountBindingScope,
            generation: accountBindingGeneration,
            state: accountBindingState
        )
        quota.current.accountScope = accountBindingScope
        quota.current.binding = binding
        boundPace.pace.accountScope = accountBindingScope
        boundPace.pace.binding = binding
        if var account = accountResponse {
            account.binding = binding
            accountResponse = account
        }
    }

    var sessions = Codexpulse_Core_V1_SessionListResponse()
    sessions.meta = completeMeta()
    sessions.providerContext = providerContext
    var session = Codexpulse_Core_V1_SessionItem()
    session.sessionID = "session-test"
    session.displayTitle = "真实生成类型会话"
    session.activity = "completed"
    session.totals.totalTokens.value = 0
    session.totals.totalTokens.unit = "tokens"
    session.totals.estimatedUsdMicros.value = 1_250_000
    session.totals.estimatedUsdMicros.unit = "usd_micros"
    session.project.displayName = "Codex Pulse"
    sessions.items = [session]
    if partial {
        sessions.meta.status = "partial"
        var issue = Codexpulse_Core_V1_Issue()
        issue.code = "index_incomplete"
        issue.messageKey = "core.issue.index_incomplete"
        issue.retryable = true
        sessions.meta.issues = [issue]
    }

    var projects = Codexpulse_Core_V1_ProjectListResponse()
    projects.meta = completeMeta()
    projects.providerContext = providerContext
    var project = Codexpulse_Core_V1_ProjectItem()
    project.project.id = "project-test"
    project.project.displayName = "Codex Pulse"
    project.dimensionKey = "project-test"
    project.totals.totalTokens.value = 60
    project.totals.totalTokens.unit = "tokens"
    projects.items = [project]
    projects.matchedTotals.totalTokens.value = 100
    projects.matchedTotals.totalTokens.unit = "tokens"

    var health = Codexpulse_Core_V1_HealthProjectionResponse()
    health.hasValue_p = true
    health.level = "healthy"

    var tokenActivity = makeTokenActivityResponse()
    tokenActivity.providerContext = providerContext
    tokenActivity.totals.totalTokens.value = 0
    tokenActivity.totals.totalTokens.unit = "tokens"

    var invocationUsage = makeInvocationProfileResponse()
    invocationUsage.providerContext = providerContext

    return OverviewResponses(
        usage: usage,
        quota: quota,
        quotaPace: boundPace,
        account: accountResponse,
        sessions: sessions,
        projects: projects,
        health: health,
        tokenActivityUsage: tokenActivity,
        invocationUsage: invocationUsage
    )
}

private func makeSessionPage(
    id: String,
    title: String,
    nextCursor: String? = nil
) -> Codexpulse_Core_V1_SessionListResponse {
    var response = Codexpulse_Core_V1_SessionListResponse()
    response.meta = completeMeta()
    response.providerContext = makeProviderContext()
    var item = Codexpulse_Core_V1_SessionItem()
    item.sessionID = id
    item.displayTitle = title
    item.totals.totalTokens.value = 0
    response.items = [item]
    response.meta.page.limit = 50
    if let nextCursor {
        response.meta.page.hasMore_p = true
        response.meta.page.nextCursor = nextCursor
    }
    return response
}

private func makeSessionDetail(
    id: String,
    title: String
) -> Codexpulse_Core_V1_SessionDetailResponse {
    var response = Codexpulse_Core_V1_SessionDetailResponse()
    response.meta = completeMeta()
    response.providerContext = makeProviderContext()
    response.item.sessionID = id
    response.item.displayTitle = title
    return response
}

private func makeProjectDetail(
    key: String
) -> Codexpulse_Core_V1_ProjectDetailResponse {
    var response = Codexpulse_Core_V1_ProjectDetailResponse()
    response.meta = completeMeta()
    response.providerContext = makeProviderContext()
    response.item.dimensionKey = key
    return response
}

private func makeSourceDetail(
    key: String
) -> Codexpulse_Core_V1_SourceDetailResponse {
    var response = Codexpulse_Core_V1_SourceDetailResponse()
    response.meta = completeMeta()
    response.item.sourceKey = key
    return response
}

private func makeJobDetail(
    id: String
) -> Codexpulse_Core_V1_JobDetailResponse {
    var response = Codexpulse_Core_V1_JobDetailResponse()
    response.meta = completeMeta()
    response.item.jobID = id
    return response
}

private func makeHealthDetail(
    id: String
) -> Codexpulse_Core_V1_HealthDetailResponse {
    var response = Codexpulse_Core_V1_HealthDetailResponse()
    response.meta = completeMeta()
    response.item.eventID = id
    return response
}

private func makeProviderSnapshot(
    _ provider: AgentProvider,
    intent: Codexpulse_Core_V1_ProviderIntent = .enabled,
    discovery: Codexpulse_Core_V1_ProviderDiscoveryState = .available,
    effective: Codexpulse_Core_V1_ProviderEffectiveState = .enabled,
    reasonCode: String = "available",
    generation: String = "1"
) -> Codexpulse_Core_V1_SettingsProviderSnapshot {
    var snapshot = Codexpulse_Core_V1_SettingsProviderSnapshot()
    snapshot.provider = provider.rawValue
    snapshot.intent = intent
    snapshot.discoveryState = discovery
    snapshot.effectiveState = effective
    snapshot.reasonCode = reasonCode
    snapshot.generation = generation
    return snapshot
}

private func makeEditableField(_ key: String) -> Codexpulse_Core_V1_EditableField {
    var field = Codexpulse_Core_V1_EditableField()
    field.key = key
    field.editable = true
    return field
}

private func makeSettingsResponse(
    revision: String,
    quotaEnabled: Bool,
    providers: [Codexpulse_Core_V1_SettingsProviderSnapshot]? = nil
) -> Codexpulse_Core_V1_SettingsResponse
{
    var response = Codexpulse_Core_V1_SettingsResponse()
    response.meta = completeMeta()
    response.snapshot.revision = revision
    response.snapshot.online.quotaEnabled = quotaEnabled
    response.snapshot.online.resetCreditsEnabled = true
    response.snapshot.online.cursorOnlineEnabled = true
    response.snapshot.online.grokQuotaEnabled = true
    response.snapshot.online.grokAutoRefreshEnabled = true
    response.snapshot.online.agyOnlineEnabled = true
    response.snapshot.refresh.quotaIntervalSeconds = 300
    response.snapshot.refresh.resetCreditsIntervalSeconds = 600
    response.snapshot.refresh.reconcileIntervalSeconds = 900
    response.snapshot.refresh.jsonlDebounceMilliseconds = 250
    response.snapshot.updates.autoCheckEnabled = true
    response.snapshot.updates.checkIntervalSeconds = 3_600
    response.snapshot.ui.launchBehavior = "main_window"
    response.snapshot.ui.overviewRange = "7d"
    response.snapshot.providers = providers ?? [
        makeProviderSnapshot(.codex),
        makeProviderSnapshot(.cursor),
        makeProviderSnapshot(.grok),
        makeProviderSnapshot(.dsh),
        makeProviderSnapshot(.agy),
    ]
    response.editableFields = [
        makeEditableField("online.quotaEnabled"),
        makeEditableField("online.resetCreditsEnabled"),
        makeEditableField("online.cursorOnlineEnabled"),
        makeEditableField("online.grokQuotaEnabled"),
        makeEditableField("online.grokAutoRefreshEnabled"),
        makeEditableField("online.agyOnlineEnabled"),
        makeEditableField("providers.codex.intent"),
        makeEditableField("providers.cursor.intent"),
        makeEditableField("providers.grok.intent"),
        makeEditableField("providers.dsh.intent"),
        makeEditableField("providers.agy.intent"),
    ]
    return response
}

private func testFeatureRequestsStateAndMerge() throws {
    var calendar = Calendar(identifier: .buddhist)
    calendar.timeZone = TimeZone(secondsFromGMT: 0)!
    let now = Date(timeIntervalSince1970: 1_753_056_000)
    var options = SessionQueryOptions()
    options.range = .sevenDays
    options.activity = "active"
    options.projectID = "project-1"
    options.modelKey = "model-1"
    options.sortField = "totalTokens"
    options.sortDirection = "asc"
    let request = FeatureRequestFactory.sessions(
        options: options,
        cursor: "opaque-cursor",
        limit: 500,
        now: now,
        calendar: calendar
    )
    try expect(
        request.query.page.limit == 100, "feature page limit must be bounded by provider maximum")
    try expect(
        request.query.page.cursor == "opaque-cursor", "opaque cursor must pass through unchanged")
    try expect(
        request.query.sort.first?.field == "totalTokens", "provider sort field must remain explicit")
    try expect(
        request.query.sort.first?.direction == "asc", "provider sort direction must remain explicit")
    try expect(
        request.query.filters.count == 3, "session filters must be composed, not shadow-searched")
    try expect(
        request.query.filters.allSatisfy { $0.operator == "eq" }, "single-value filters must use eq")
    try expect(
        request.query.timeRange.startDate == "2025-07-15", "feature dates must remain Gregorian")

    var exactRange = Codexpulse_Core_V1_UTCTimeRange()
    exactRange.startAtMs = 3_600_000
    exactRange.endAtMs = 7_200_000
    exactRange.timeZone = "UTC"
    var exactSessionOptions = SessionQueryOptions()
    exactSessionOptions.range = .quotaWeek
    exactSessionOptions.exactRange = exactRange
    let exactSessions = FeatureRequestFactory.sessions(options: exactSessionOptions)
    try expect(
        exactSessions.query.hasExactTimeRange && !exactSessions.query.hasTimeRange,
        "overview session navigation must retain the exact quota range")
    var exactProjectOptions = ProjectQueryOptions()
    exactProjectOptions.range = .quotaWeek
    exactProjectOptions.exactRange = exactRange
    let exactProjects = FeatureRequestFactory.projects(options: exactProjectOptions)
    try expect(
        exactProjects.query.hasExactTimeRange && !exactProjects.query.hasTimeRange,
        "overview project navigation must retain the exact quota range")
    let exactProjectDetail = FeatureRequestFactory.projectDetail(
        dimensionKey: "project-a", range: .quotaWeek, exactRange: exactRange)
    try expect(
        exactProjectDetail.hasExactRange && !exactProjectDetail.hasRange,
        "project detail must retain the exact quota range")
    try expect(
        RuntimeControlAction.allCases.map(\.rawValue) == [
            "pause_backfill", "pause_all", "resume", "reconcile",
        ],
        "runtime controls must expose only the RunRuntimeAction allowlist"
    )
    try expect(
        RuntimeControlAction(commandKey: "repair") == nil,
        "high-risk repair must not become a runtime action")

    let first = makeSessionPage(id: "session-a", title: "first", nextCursor: "cursor-2")
    var second = makeSessionPage(id: "session-b", title: "second")
    second.items.insert(first.items[0], at: 0)
    let merged = FeatureResponseMerge.sessions(first, second, append: true)
    try expect(
        merged.items.map(\.sessionID) == ["session-a", "session-b"],
        "pagination merge must be stable and deduplicated")
    try expect(pageHasMore(first.meta), "has_more requires an opaque next cursor")
    try expect(!pageHasMore(second.meta), "missing cursor must stop pagination")

    var previousProject = Codexpulse_Core_V1_ProjectDetailResponse()
    var previousSession = Codexpulse_Core_V1_ProjectSessionItem()
    previousSession.sessionID = "session-complete"
    previousProject.sessions = [previousSession]
    previousProject.sessionPage.hasMore_p = false
    var previousModel = Codexpulse_Core_V1_ProjectModelItem()
    previousModel.dimensionKey = "model-a"
    previousProject.models = [previousModel]
    previousProject.modelPage.hasMore_p = true
    previousProject.modelPage.nextCursor = "model-cursor"
    var nextProject = Codexpulse_Core_V1_ProjectDetailResponse()
    var repeatedFirstPageSession = Codexpulse_Core_V1_ProjectSessionItem()
    repeatedFirstPageSession.sessionID = "session-first-page-again"
    nextProject.sessions = [repeatedFirstPageSession]
    var nextModel = Codexpulse_Core_V1_ProjectModelItem()
    nextModel.dimensionKey = "model-b"
    nextProject.models = [nextModel]
    let mergedProject = FeatureResponseMerge.projectDetail(
        previousProject,
        nextProject,
        append: true,
        appendSessions: false,
        appendModels: true
    )
    try expect(
        mergedProject.sessions.map(\.sessionID) == ["session-complete"],
        "completed Project session page must not reset while models continue"
    )
    try expect(
        mergedProject.models.map(\.dimensionKey) == ["model-a", "model-b"],
        "independent Project model page must append"
    )

    var partialMeta = completeMeta()
    partialMeta.status = "partial"
    var issue = Codexpulse_Core_V1_Issue()
    issue.code = "bounded_partial"
    issue.retryable = true
    partialMeta.issues = [issue]
    if case .partial(_, let notices) = loadState(value: first, meta: partialMeta, isEmpty: false) {
        try expect(
            notices.first?.code == "bounded_partial", "partial issue semantics must remain recursive")
    } else {
        throw TestFailure.mismatch("partial response was normalized to ready")
    }
    var unavailableMeta = completeMeta()
    unavailableMeta.status = "unavailable"
    if case .unavailable = loadState(value: first, meta: unavailableMeta, isEmpty: false) {
        // Provider explicitly declined to provide a trustworthy value.
    } else {
        throw TestFailure.mismatch("unavailable response was presented as partial value")
    }
    var unknownMeta = completeMeta()
    unknownMeta.status = "future_status"
    if case .unavailable(let notice) = loadState(value: first, meta: unknownMeta, isEmpty: false) {
        try expect(!notice.retryable, "unknown response status must fail closed")
    } else {
        throw TestFailure.mismatch("unknown response status did not fail closed")
    }
    if case .empty = loadState(value: second, meta: completeMeta(), isEmpty: true) {
        // Expected zero state.
    } else {
        throw TestFailure.mismatch("complete zero result must become empty")
    }
    if case .stale(let previous, _) = failedLoadState(previous: first, error: FakeFailure.unavailable) {
        try expect(
            previous.items.first?.sessionID == "session-a",
            "failed refresh must retain the previous page as stale")
    } else {
        throw TestFailure.mismatch("failed refresh discarded its previous value")
    }
    if case .cancelled(let previous) = failedLoadState(previous: first, error: CancellationError()) {
        try expect(
            previous?.items.first?.sessionID == "session-a",
            "cancelled refresh must retain its bounded previous value")
    } else {
        throw TestFailure.mismatch("cancellation was presented as unavailable")
    }
}

@MainActor
private func testPricingCatalogLoadsWithoutUsageModels() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setPricingCatalogResponse(makePricingCatalogResponse())
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    )
    model.start()
    try await waitUntil("pricing catalog overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .quotaUsage)
    try await waitUntil("pricing catalog current response") {
        await MainActor.run {
            model.pricingCatalogState.value?.items.first?.modelID == "gpt-5.4-mini"
        }
    }
    try expect(
        model.usageState.value?.models.isEmpty == true,
        "pricing catalog test requires an empty usage-model result"
    )
    let pricingCatalogCalls = await core.recordedPricingCatalogCalls()
    try expect(
        pricingCatalogCalls == 1,
        "quota usage navigation must load the current pricing catalog once"
    )
    _ = await model.shutdown()
}

@MainActor
private func testInvalidationRefreshesActivePage() async throws {
    let suiteName = "CodexPulseAppTests.InvalidationRefresh.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("invalidation refresh defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSessionPlans([
        SessionPagePlan(delay: .zero, response: makeSessionPage(id: "before", title: "before")),
        SessionPagePlan(delay: .zero, response: makeSessionPage(id: "after", title: "after")),
    ])
    await core.setInvalidation(domain: "index", delay: .milliseconds(150))
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    let model = AppModel(runtime: runtime, providerDefaults: defaults)
    model.start()
    try await waitUntil("overview before invalidation") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .sessions)
    try await waitUntil("initial sessions page") {
        await MainActor.run { model.sessionsState.value?.items.first?.sessionID == "before" }
    }
    try await waitUntil("index invalidation reloads active sessions") {
        await MainActor.run { model.sessionsState.value?.items.first?.sessionID == "after" }
    }
    if case .idle = model.sessionDetailState {
        // No detail was selected, so an index invalidation must not invent a detail error.
    } else {
        throw TestFailure.mismatch("unselected session detail became unavailable after invalidation")
    }
    let calls = await core.recordedCalls()
    try expect(
        calls.contains(where: { $0 == "stream:index,quota,quota_codex,quota_cursor,quota_grok,quota_agy,account,health,settings" }),
        "invalidation stream must subscribe to account, settings, and data domains"
    )
    _ = await model.shutdown()
}

@MainActor
private func testIndexInvalidationRefreshesSelectedSessionDetail() async throws {
    let suiteName = "CodexPulseAppTests.SelectedSessionInvalidation.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("selected session invalidation defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSessionPlans([
        SessionPagePlan(
            delay: .zero,
            response: makeSessionPage(id: "selected", title: "before")
        ),
        SessionPagePlan(
            delay: .zero,
            response: makeSessionPage(id: "selected", title: "after")
        ),
    ])
    await core.setFeatureSessionDetailPlans([
        SessionDetailPlan(
            delay: .milliseconds(500),
            response: makeSessionDetail(id: "selected", title: "too late")
        ),
        SessionDetailPlan(
            delay: .zero,
            response: makeSessionDetail(id: "selected", title: "recovered")
        ),
    ])
    await core.setInvalidation(domain: "index", delay: .milliseconds(250))
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )

    model.start()
    try await waitUntil("selected-detail overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .sessions)
    try await waitUntil("selected-detail initial page") {
        await MainActor.run {
            model.sessionsState.value?.items.first?.sessionID == "selected"
        }
    }
    model.selectSession("selected")
    try await waitUntil("selected-detail initial request") {
        await core.recordedCalls().filter { $0 == "session-detail:selected" }.count == 1
    }

    try await waitUntil("selected-detail list recovers after invalidation") {
        await MainActor.run {
            model.sessionsState.value?.items.first?.displayTitle == "after"
        }
    }
    try await waitUntil("selected detail recovers without another click") {
        await MainActor.run {
            model.sessionDetailState.value?.item.displayTitle == "recovered"
        }
    }
    try expect(
        model.selectedSessionID == "selected",
        "successful recovery must preserve the selected Session"
    )
    let detailCalls = await core.recordedCalls().filter { $0 == "session-detail:selected" }
    try expect(
        detailCalls.count == 2,
        "one invalidation must replace the cancelled detail request exactly once"
    )
    _ = await model.shutdown()
}

@MainActor
private func testForegroundRecoveryRefreshesSelectedSessionOnce() async throws {
    let suiteName = "CodexPulseAppTests.ForegroundRecovery.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("foreground recovery defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSessionPlans([
        SessionPagePlan(
            delay: .zero,
            response: makeSessionPage(id: "selected", title: "before")
        ),
        SessionPagePlan(
            delay: .zero,
            response: makeSessionPage(id: "selected", title: "after")
        ),
        SessionPagePlan(
            delay: .zero,
            response: makeSessionPage(id: "selected", title: "duplicate")
        ),
    ])
    await core.setFeatureSessionDetailPlans([
        SessionDetailPlan(
            delay: .zero,
            response: makeSessionDetail(id: "selected", title: "before")
        ),
        SessionDetailPlan(
            delay: .zero,
            response: makeSessionDetail(id: "selected", title: "after")
        ),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )

    model.start()
    try await waitUntil("foreground overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .sessions)
    try await waitUntil("foreground initial page") {
        await MainActor.run {
            model.sessionsState.value?.items.first?.displayTitle == "before"
        }
    }
    model.selectSession("selected")
    try await waitUntil("foreground initial detail") {
        await MainActor.run {
            model.sessionDetailState.value?.item.displayTitle == "before"
        }
    }
    let sessionRequestsBefore = await core.recordedSessionRequests().count

    model.applicationDidBecomeActive()

    try expect(
        model.sessionDetailState.value?.item.displayTitle == "before",
        "foreground activation must not clear the selected detail before lifecycle recovery begins"
    )
    try await waitUntil("foreground lifecycle reaches Core") {
        await core.recordedCalls().contains("lifecycle:application_did_become_active")
    }
    try await waitUntil("foreground selected detail recovers") {
        await MainActor.run {
            model.sessionDetailState.value?.item.displayTitle == "after"
        }
    }
    let sessionRequestsAfter = await core.recordedSessionRequests().count
    try expect(
        sessionRequestsAfter == sessionRequestsBefore + 1,
        "foreground recovery must refresh the Sessions page through lifecycle exactly once"
    )
    try expect(
        model.selectedSessionID == "selected",
        "foreground recovery must preserve the selected Session"
    )
    _ = await model.shutdown()
}

@MainActor
private func testLoadingActiveSessionsRetriesUnavailableSelectedDetail() async throws {
    let suiteName = "CodexPulseAppTests.ActiveSessions.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("active sessions defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSessionPlans([
        SessionPagePlan(
            delay: .zero,
            response: makeSessionPage(id: "selected", title: "selected")
        )
    ])
    await core.setFeatureSessionDetailPlans([
        SessionDetailPlan(
            delay: .zero,
            response: makeSessionDetail(id: "selected", title: "unavailable"),
            fails: true
        ),
        SessionDetailPlan(
            delay: .zero,
            response: makeSessionDetail(id: "selected", title: "recovered")
        ),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )

    model.start()
    try await waitUntil("active-load overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .sessions)
    try await waitUntil("active-load sessions") {
        await MainActor.run {
            model.sessionsState.value?.items.first?.sessionID == "selected"
        }
    }
    model.selectSession("selected")
    try await waitUntil("active-load unavailable detail") {
        await MainActor.run {
            if case .unavailable = model.sessionDetailState { return true }
            return false
        }
    }

    model.load(.sessions)

    try await waitUntil("active load retries selected detail without reselection") {
        await MainActor.run {
            model.sessionDetailState.value?.item.displayTitle == "recovered"
        }
    }
    let detailCalls = await core.recordedCalls().filter { $0 == "session-detail:selected" }
    try expect(
        detailCalls.count == 2,
        "loading the active page must retry only the unavailable selected detail"
    )
    _ = await model.shutdown()
}

@MainActor
private func testLoadingActiveProjectsRetriesUnavailableSelectedDetail() async throws {
    let suiteName = "CodexPulseAppTests.ActiveProjects.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("active projects defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureProjectDetailPlans([
        ProjectDetailPlan(response: makeProjectDetail(key: "project"), fails: true),
        ProjectDetailPlan(response: makeProjectDetail(key: "project"), fails: false),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )

    model.start()
    try await waitUntil("active-project overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.selectProject("project")
    try await waitUntil("active-project unavailable detail") {
        await MainActor.run {
            if case .unavailable = model.projectDetailState { return true }
            return false
        }
    }

    model.load(.projects)

    try await waitUntil("active project load retries selected detail") {
        await MainActor.run {
            model.projectDetailState.value?.item.dimensionKey == "project"
        }
    }
    let detailCalls = await core.recordedCalls().filter { $0 == "project-detail:project" }
    try expect(
        detailCalls.count == 2,
        "loading the active Projects page must retry only the unavailable selected detail"
    )
    _ = await model.shutdown()
}

@MainActor
private func testRefreshingProjectsRetriesUnavailableSelectedDetail() async throws {
    let suiteName = "CodexPulseAppTests.RefreshProjects.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("refresh projects defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureProjectDetailPlans([
        ProjectDetailPlan(response: makeProjectDetail(key: "project"), fails: true),
        ProjectDetailPlan(response: makeProjectDetail(key: "project"), fails: false),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )

    model.start()
    try await waitUntil("refresh-project overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.selectProject("project")
    try await waitUntil("refresh-project unavailable detail") {
        await MainActor.run {
            if case .unavailable = model.projectDetailState { return true }
            return false
        }
    }

    model.refresh(.projects)

    try await waitUntil("project refresh retries selected detail") {
        await MainActor.run {
            model.projectDetailState.value?.item.dimensionKey == "project"
        }
    }
    let detailCalls = await core.recordedCalls().filter { $0 == "project-detail:project" }
    try expect(
        detailCalls.count == 2,
        "refreshing Projects must retry the selected detail exactly once"
    )
    _ = await model.shutdown()
}

@MainActor
private func testRefreshingSourcesAndJobsRetriesUnavailableSelectedDetails() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSourceDetailPlans([
        SourceDetailPlan(response: makeSourceDetail(key: "source"), fails: true),
        SourceDetailPlan(response: makeSourceDetail(key: "source"), fails: false),
    ])
    await core.setFeatureJobDetailPlans([
        JobDetailPlan(response: makeJobDetail(id: "job"), fails: true),
        JobDetailPlan(response: makeJobDetail(id: "job"), fails: false),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    )

    model.start()
    try await waitUntil("refresh-sources-jobs overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.selectSource("source")
    model.selectJob("job")
    try await waitUntil("refresh-sources-jobs unavailable details") {
        await MainActor.run {
            guard case .unavailable = model.sourceDetailState else { return false }
            guard case .unavailable = model.jobDetailState else { return false }
            return true
        }
    }

    model.refresh(.sourcesJobs)

    try await waitUntil("sources and jobs refresh selected details") {
        await MainActor.run {
            model.sourceDetailState.value?.item.sourceKey == "source"
                && model.jobDetailState.value?.item.jobID == "job"
        }
    }
    let calls = await core.recordedCalls()
    try expect(
        calls.filter { $0 == "source-detail:source" }.count == 2,
        "refreshing Sources and Jobs must retry the selected Source exactly once"
    )
    try expect(
        calls.filter { $0 == "job-detail:job" }.count == 2,
        "refreshing Sources and Jobs must retry the selected Job exactly once"
    )
    _ = await model.shutdown()
}

@MainActor
private func testLoadingActiveSourcesAndJobsRetriesUnavailableSelectedDetails() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSourceDetailPlans([
        SourceDetailPlan(response: makeSourceDetail(key: "source"), fails: true),
        SourceDetailPlan(response: makeSourceDetail(key: "source"), fails: false),
    ])
    await core.setFeatureJobDetailPlans([
        JobDetailPlan(response: makeJobDetail(id: "job"), fails: true),
        JobDetailPlan(response: makeJobDetail(id: "job"), fails: false),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    )

    model.start()
    try await waitUntil("load-sources-jobs overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.selectSource("source")
    model.selectJob("job")
    try await waitUntil("load-sources-jobs unavailable details") {
        await MainActor.run {
            guard case .unavailable = model.sourceDetailState else { return false }
            guard case .unavailable = model.jobDetailState else { return false }
            return true
        }
    }

    model.load(.sourcesJobs)

    try await waitUntil("active sources and jobs load selected details") {
        await MainActor.run {
            model.sourceDetailState.value?.item.sourceKey == "source"
                && model.jobDetailState.value?.item.jobID == "job"
        }
    }
    let calls = await core.recordedCalls()
    try expect(
        calls.filter { $0 == "source-detail:source" }.count == 2,
        "loading active Sources and Jobs must retry the selected Source exactly once"
    )
    try expect(
        calls.filter { $0 == "job-detail:job" }.count == 2,
        "loading active Sources and Jobs must retry the selected Job exactly once"
    )
    _ = await model.shutdown()
}

@MainActor
private func testRefreshingLocalStatusRetriesUnavailableSelectedHealthDetail() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureHealthDetailPlans([
        HealthDetailPlan(response: makeHealthDetail(id: "health"), fails: true),
        HealthDetailPlan(response: makeHealthDetail(id: "health"), fails: false),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    )

    model.start()
    try await waitUntil("refresh-health overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.selectHealthEvent("health")
    try await waitUntil("refresh-health unavailable detail") {
        await MainActor.run {
            if case .unavailable = model.healthDetailState { return true }
            return false
        }
    }

    model.refresh(.localStatus)

    try await waitUntil("local status refresh retries selected health detail") {
        await MainActor.run {
            model.healthDetailState.value?.item.eventID == "health"
        }
    }
    let detailCalls = await core.recordedCalls().filter { $0 == "health-detail:health" }
    try expect(
        detailCalls.count == 2,
        "refreshing Local Status must retry the selected Health event exactly once"
    )
    _ = await model.shutdown()
}

@MainActor
private func testLoadingActiveLocalStatusRetriesUnavailableSelectedHealthDetail() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureHealthDetailPlans([
        HealthDetailPlan(response: makeHealthDetail(id: "health"), fails: true),
        HealthDetailPlan(response: makeHealthDetail(id: "health"), fails: false),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    )

    model.start()
    try await waitUntil("load-health overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.selectHealthEvent("health")
    try await waitUntil("load-health unavailable detail") {
        await MainActor.run {
            if case .unavailable = model.healthDetailState { return true }
            return false
        }
    }

    model.load(.localStatus)

    try await waitUntil("active local status load retries selected health detail") {
        await MainActor.run {
            model.healthDetailState.value?.item.eventID == "health"
        }
    }
    let detailCalls = await core.recordedCalls().filter { $0 == "health-detail:health" }
    try expect(
        detailCalls.count == 2,
        "loading active Local Status must retry the selected Health event exactly once"
    )
    _ = await model.shutdown()
}

@MainActor
private func testRefreshAllRetriesEveryUnavailableSelectedDetail() async throws {
    let suiteName = "CodexPulseAppTests.RefreshAll.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("refresh all defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSessionDetailPlans([
        SessionDetailPlan(
            delay: .zero,
            response: makeSessionDetail(id: "session", title: "unavailable"),
            fails: true
        ),
        SessionDetailPlan(
            delay: .zero,
            response: makeSessionDetail(id: "session", title: "recovered")
        ),
    ])
    await core.setFeatureProjectDetailPlans([
        ProjectDetailPlan(response: makeProjectDetail(key: "project"), fails: true),
        ProjectDetailPlan(response: makeProjectDetail(key: "project"), fails: false),
    ])
    await core.setFeatureSourceDetailPlans([
        SourceDetailPlan(response: makeSourceDetail(key: "source"), fails: true),
        SourceDetailPlan(response: makeSourceDetail(key: "source"), fails: false),
    ])
    await core.setFeatureJobDetailPlans([
        JobDetailPlan(response: makeJobDetail(id: "job"), fails: true),
        JobDetailPlan(response: makeJobDetail(id: "job"), fails: false),
    ])
    await core.setFeatureHealthDetailPlans([
        HealthDetailPlan(response: makeHealthDetail(id: "health"), fails: true),
        HealthDetailPlan(response: makeHealthDetail(id: "health"), fails: false),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )

    model.start()
    try await waitUntil("refresh-all overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.selectSession("session")
    model.selectProject("project")
    model.selectSource("source")
    model.selectJob("job")
    model.selectHealthEvent("health")
    try await waitUntil("refresh-all unavailable details") {
        await MainActor.run {
            guard case .unavailable = model.sessionDetailState else { return false }
            guard case .unavailable = model.projectDetailState else { return false }
            guard case .unavailable = model.sourceDetailState else { return false }
            guard case .unavailable = model.jobDetailState else { return false }
            guard case .unavailable = model.healthDetailState else { return false }
            return true
        }
    }

    model.refreshAllFeatures()

    try await waitUntil("refresh all retries every selected detail") {
        await MainActor.run {
            model.sessionDetailState.value?.item.sessionID == "session"
                && model.projectDetailState.value?.item.dimensionKey == "project"
                && model.sourceDetailState.value?.item.sourceKey == "source"
                && model.jobDetailState.value?.item.jobID == "job"
                && model.healthDetailState.value?.item.eventID == "health"
        }
    }
    let calls = await core.recordedCalls()
    try expect(
        calls.filter { $0 == "session-detail:session" }.count == 2,
        "Refresh All must retry the selected Session exactly once"
    )
    try expect(
        calls.filter { $0 == "project-detail:project" }.count == 2,
        "Refresh All must retry the selected Project exactly once"
    )
    try expect(
        calls.filter { $0 == "source-detail:source" }.count == 2,
        "Refresh All must retry the selected Source exactly once"
    )
    try expect(
        calls.filter { $0 == "job-detail:job" }.count == 2,
        "Refresh All must retry the selected Job exactly once"
    )
    try expect(
        calls.filter { $0 == "health-detail:health" }.count == 2,
        "Refresh All must retry the selected Health event exactly once"
    )
    _ = await model.shutdown()
}

@MainActor
private func testRefreshAllReportsGlobalProgressUntilEveryReadCompletes() async throws {
    let suiteName = "CodexPulseAppTests.RefreshAllProgress.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("refresh all progress defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSessionPlans([
        SessionPagePlan(
            delay: .milliseconds(150),
            response: makeSessionPage(id: "session", title: "refreshed")
        )
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )

    model.start()
    try await waitUntil("refresh-all progress overview") {
        await MainActor.run { model.presentation != nil }
    }

    model.refreshAllFeatures()

    try expect(model.isRefreshingAll, "Refresh All must expose global progress immediately")
    try await waitUntil("refresh-all page read after global refresh") {
        await MainActor.run { model.sessionsState.isLoading || model.sessionsState.value != nil }
    }
    try expect(
        model.isRefreshingAll || model.sessionsState.isLoading,
        "Refresh All progress must remain visible while the delayed page read is still running"
    )
    try await waitUntil("refresh-all progress completion") {
        await MainActor.run { !model.isRefreshingAll }
    }
    try expect(
        model.sessionsState.value?.items.first?.sessionID == "session",
        "Refresh All must clear global progress only after the last page read completes"
    )
    _ = await model.shutdown()
}

private func testIndexInvalidationRefreshesStatusWhileApplicationIsInactive() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setInvalidation(domain: "index", delay: .milliseconds(250))
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })

    await runtime.start()
    try await waitUntil("initial status overview") {
        await core.recordedCalls().filter { $0 == "usage" }.count == 1
    }
    await runtime.applicationWillResignActive()

    try await waitUntil("inactive index invalidation refreshes status overview") {
        await core.recordedCalls().filter { $0 == "usage" }.count >= 2
    }
    _ = await runtime.shutdown()
}

@MainActor
private func testIndexInvalidationReusesMatchingCodexAccount() async throws {
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(accountBindingScope: testCodexScopeA)
    )
    let model = AppModel(runtime: AppRuntime(
        supervisor: FakeSupervisor(), clientFactory: { _ in core }
    ))
    model.start()
    try await waitUntil("initial confirmed overview accounts") {
        await MainActor.run {
            model.presentation?.account.availability == .available
                && model.statusPresentation?.account.availability == .available
        }
    }
    model.navigate(to: .quotaUsage)
    try await waitUntil("confirmed quota page account card") {
        await MainActor.run {
            model.quotaAccountCardSummary?.availability == .available
                && model.quotaAccountState.value != nil
                && !model.quotaAccountState.isLoading
        }
    }
    let initialAccounts = await core.recordedAccountSnapshotRequests().count
    let initialQuota = await core.recordedQuotaRequests().count
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "index")
    try await waitUntil("visible quota page keeps its main overview deferred while status refreshes") {
        await core.recordedQuotaRequests().count > initialQuota
    }
    let refreshedAccounts = await core.recordedAccountSnapshotRequests().count
    let refreshedQuota = await core.recordedQuotaRequests().count
    try expect(
        refreshedAccounts == initialAccounts,
        "index-only refresh account calls = \(refreshedAccounts), initial = \(initialAccounts)"
    )
    try expect(
        refreshedQuota == initialQuota + 1,
        "index-only refresh must read only the status quota while the main overview is hidden"
    )
    try expect(
        model.presentation?.account.availability == .available
            && model.statusPresentation?.account.availability == .available
            && model.quotaAccountCardSummary?.availability == .available,
        "reused account must remain available in both overviews and the quota card"
    )
    _ = await model.shutdown()
}

@MainActor
private func testIndexInvalidationRequeriesChangedCodexAccount() async throws {
    let initial = makeResponses(accountEmail: "a@example.com", accountBindingScope: testCodexScopeA)
    let next = makeResponses(
        accountEmail: "b@example.com", accountBindingScope: testCodexScopeB, accountBindingGeneration: 2
    )
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: initial)
    let model = AppModel(runtime: AppRuntime(
        supervisor: FakeSupervisor(), clientFactory: { _ in core }
    ))
    model.navigate(to: .overview)
    var initialAccountPublications = 0
    let initialAccountObserver = model.codexCardAccountStore.$snapshot.sink { value in
        if value?.account.email == "a@example.com" { initialAccountPublications += 1 }
    }
    model.start()
    try await waitUntil("initial A account") {
        await MainActor.run {
            model.presentation?.account.emailText == "a@example.com"
                && model.statusPresentation?.account.emailText == "a@example.com"
        }
    }

    initialAccountObserver.cancel()
    try expect(initialAccountPublications == 1, "the main snapshot and its status projection must publish the same account only once")

    let nextKey = next.codexAccountContextKey
    var publishedWrongIdentity = false
    func inspect(_ presentation: OverviewPresentation?) {
        if let presentation, presentation.codexAccountContextKey == nextKey,
           presentation.account.emailText == "a@example.com" {
            publishedWrongIdentity = true
        }
    }
    var observers = Set<AnyCancellable>()
    model.$state.sink { state in
        switch state {
        case .overview(let value), .partial(let value), .stale(let value, _): inspect(value)
        default: break
        }
    }.store(in: &observers)
    model.$statusOverviewState.sink { inspect($0.value) }.store(in: &observers)
    let initialAccounts = await core.recordedCompletedAccountCalls()
    let initialQuotaReads = await core.recordedQuotaRequests().count
    await core.setResponses(next)
    await core.setAccountOverride(initial.account)
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "index")
    try await waitUntil("index alone detects B quota and rechecks the account") {
        let calls = await core.recordedCompletedAccountCalls()
        return await MainActor.run {
            calls > initialAccounts && model.presentation?.codexAccountContextKey == nextKey
                && model.statusPresentation?.codexAccountContextKey == nextKey
        }
    }
    try expect(model.statusAccountCardSummary == nil, "B quota must hide the A account card")
    try await waitUntil("one verification read for mismatched snapshots") {
        await core.recordedQuotaRequests().count >= initialQuotaReads + 2
    }
    try await sleepForTest(.milliseconds(100))
    let totalQuotaReads = await core.recordedQuotaRequests().count
    try expect(totalQuotaReads == initialQuotaReads + 2, "a persistent mismatch must not continuously reread the overview")

    await core.setAccountOverride(nil)
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "index")
    try await waitUntil("matching B identity reaches both overviews after an index update") {
        await MainActor.run {
            model.presentation?.account.emailText == "b@example.com"
                && model.statusPresentation?.account.emailText == "b@example.com"
        }
    }
    try expect(!publishedWrongIdentity, "no B quota publication may carry the A identity")
    _ = await model.shutdown()
}

@MainActor
private func testRepeatedCursorStopsPagination() async throws {
    let suiteName = "CodexPulseAppTests.RepeatedCursor.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("repeated cursor defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSessionPlans([
        SessionPagePlan(
            delay: .zero, response: makeSessionPage(id: "page-1", title: "page 1", nextCursor: "repeat")),
        SessionPagePlan(
            delay: .zero, response: makeSessionPage(id: "page-2", title: "page 2", nextCursor: "repeat")),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults)
    model.start()
    try await waitUntil("pagination overview") { await MainActor.run { model.presentation != nil } }
    model.loadSessions(reset: true)
    try await waitUntil("pagination first page") {
        await MainActor.run { model.sessionsState.value?.items.first?.sessionID == "page-1" }
    }
    model.loadSessions(reset: false)
    try await waitUntil("pagination second page") {
        await MainActor.run { model.sessionsState.value?.items.count == 2 }
    }
    model.loadSessions(reset: false)
    try expect(
        model.sessionsState.value?.meta.page.hasMore_p == false,
        "repeated cursor must terminate pagination")
    if case .partial(_, let notices) = model.sessionsState {
        try expect(
            notices.first?.code == "pagination_cursor_repeated", "cursor loop must remain visible")
    } else {
        throw TestFailure.mismatch("cursor loop did not produce a bounded partial state")
    }
    _ = await model.shutdown()
}

@MainActor
private func testTransientCursorFailureCanRetry() async throws {
    let suiteName = "CodexPulseAppTests.TransientCursor.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("transient cursor defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSessionPlans([
        SessionPagePlan(
            delay: .zero, response: makeSessionPage(id: "page-1", title: "page 1", nextCursor: "retry")),
        SessionPagePlan(
            delay: .zero, response: makeSessionPage(id: "failed", title: "failed"), fails: true),
        SessionPagePlan(delay: .zero, response: makeSessionPage(id: "page-2", title: "page 2")),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults)
    model.start()
    try await waitUntil("cursor retry overview") { await MainActor.run { model.presentation != nil } }
    model.loadSessions(reset: true)
    try await waitUntil("cursor retry first page") {
        await MainActor.run { model.sessionsState.value?.items.first?.sessionID == "page-1" }
    }
    model.loadSessions(reset: false)
    try await waitUntil("cursor retry transient failure") {
        await MainActor.run {
            if case .stale = model.sessionsState { return true }
            return false
        }
    }
    model.loadSessions(reset: false)
    try await waitUntil("cursor retry succeeds") {
        await MainActor.run {
            model.sessionsState.value?.items.map(\.sessionID) == ["page-1", "page-2"]
        }
    }
    _ = await model.shutdown()
}

@MainActor
private func testGlobalRefreshMapsFourProviderReceipt() async throws {
    let suiteName = "CodexPulseAppTests.GlobalRefreshMap.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("global refresh map defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("global refresh map overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.refreshAllFeatures()
    try await waitUntil("global refresh mapped") {
        await MainActor.run { model.globalRefreshPresentation?.providers.count == 5 }
    }
    let presentation = model.globalRefreshPresentation
    try expect(presentation?.providers.map(\.provider) == ["codex", "cursor", "grok", "dsh", "agy"], "receipt must keep stable provider order")
    try expect(presentation?.skippedCount == 5, "expected skip summary must not clear presentation")
    try expect(!(model.state.isUnavailable), "skipped providers must not mark the app unavailable")
    _ = await model.shutdown()
}

private extension AppViewState {
    var isUnavailable: Bool {
        if case .unavailable = self { return true }
        return false
    }
}

@MainActor
private func testGlobalRefreshEntriesShareInFlightState() async throws {
    let suiteName = "CodexPulseAppTests.GlobalRefreshSingleFlight.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("global refresh single-flight defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("global refresh single-flight overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.refresh(.sessions)
    model.refreshAllFeatures()
    model.refreshStatusProvider()
    try await waitUntil("global refresh single-flight done") {
        await MainActor.run { !model.isGlobalRefreshing && !model.isRefreshingAll }
    }
    let calls = await core.recordedCalls().filter { $0 == "provider_refresh:manual" }
    try expect(calls.count == 1, "toolbar, reload-all, and status refresh must share one in-flight global refresh")
    _ = await model.shutdown()
}

@MainActor
private func testProviderSwitchDoesNotRequestGlobalRefresh() async throws {
    let suiteName = "CodexPulseAppTests.ProviderSwitchNoGlobalRefresh.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("provider switch global refresh defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("provider switch overview") {
        await MainActor.run { model.presentation != nil }
    }
    let before = await core.recordedCalls().filter { $0.hasPrefix("provider_refresh:") }
    model.selectProvider(.cursor)
    model.selectStatusProvider(.grok)
    try await Task.sleep(for: .milliseconds(80))
    let after = await core.recordedCalls().filter { $0.hasPrefix("provider_refresh:") }
    try expect(before == after, "provider switch must not request a global refresh")
    _ = await model.shutdown()
}

private func testFailedSettingsReadPreservesCoalescedHealthInvalidation() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    let delivered = CompletionFlag()
    await runtime.setInvalidationBatchSink { domains in
        if domains.contains("health") { await delivered.markCompleted() }
    }
    await runtime.start()
    var settings = makeSettingsResponse(revision: "changed", quotaEnabled: true)
    settings.snapshot.ui.overviewRange = DateRangePreset.thirtyDays.rawValue
    await core.setSettingsResponses([settings], updateFailure: false)
    await core.setSettingsReadFailures(1)
    let before = await core.recordedCalls()
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "settings")
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "health")
    try await waitUntil("runtime adopts the saved range after one failed settings notification") {
        await runtime.currentOverviewRange() == .thirtyDays
    }
    let relevant = await core.recordedCalls().dropFirst(before.count).filter { $0 == "health" || $0 == "settings" }
    let healthDelivered = await delivered.isCompleted()
    try expect(healthDelivered, "other domains must reach feature subscribers")
    try expect(relevant.prefix(3).elementsEqual(["settings", "health", "settings"]),
               "health must be processed before the bounded settings retry")

    let beforeSuperseded = await core.recordedCalls().filter { $0 == "settings" }.count
    await core.setSettingsReadFailures(1)
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "settings")
    try await waitUntil("older settings notification reached the first failed read") {
        await core.recordedCalls().filter { $0 == "settings" }.count == beforeSuperseded + 1
    }
    settings.snapshot.ui.overviewRange = DateRangePreset.today.rawValue
    await core.setSettingsResponses([settings], updateFailure: false)
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "settings")
    try await waitUntil("new settings notification supersedes the older retry") {
        await runtime.currentOverviewRange() == .today
    }
    let afterSuperseded = await core.recordedCalls().filter { $0 == "settings" }.count
    try expect(afterSuperseded == beforeSuperseded + 2, "superseded settings must not consume an extra request")

    let beforePermanentFailure = await core.recordedCalls().filter { $0 == "settings" }.count
    await core.setSettingsReadFailures(10)
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "settings")
    try await waitUntil("one settings retry after persistent failure") {
        await core.recordedCalls().filter { $0 == "settings" }.count >= beforePermanentFailure + 2
    }
    try await sleepForTest(.milliseconds(350))
    let afterPermanentFailure = await core.recordedCalls().filter { $0 == "settings" }.count
    try expect(afterPermanentFailure == beforePermanentFailure + 2, "a single notification must stop after one retry")
    _ = await runtime.shutdown()
}

private func testHealthInvalidationDoesNotReloadUsage() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    let recorder = StateRecorder()
    await runtime.setStateSink { state in await recorder.append(state) }
    await runtime.start()
    await runtime.refresh()
    let before = await core.recordedCalls()
    await core.publishOverviewInvalidations(count: 3, recovered: false, domain: "health")
    try await waitUntil("coalesced health refresh") {
        await core.recordedCalls().filter { $0 == "health" }.count > before.filter { $0 == "health" }.count
    }
    let after = await core.recordedCalls()
    try expect(
        after.filter { $0 == "health" }.count == before.filter { $0 == "health" }.count + 1,
        "health invalidations must still read fresh health")
    let phasesBefore = await recorder.snapshot()
    await core.setOverviewFailure(true)
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "health")
    try await waitUntil("partial health refresh") { await recorder.snapshot().last == "partial" }
    let failedPhases = await recorder.snapshot()
    try expect(failedPhases.count == phasesBefore.count + 1 && failedPhases.last == "partial",
        "failed health read must publish partial overview without discarding usage")
    await core.setOverviewFailure(false)
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "health")
    try await waitUntil("recovered health refresh") { await recorder.snapshot().count > failedPhases.count }
    let recoveredPhases = await recorder.snapshot()
    try expect(recoveredPhases.count == failedPhases.count + 1,
        "health recovery must publish updated overview")
    let afterRecovery = await core.recordedCalls()
    try expect(afterRecovery.filter { $0 == "usage" }.count == before.filter { $0 == "usage" }.count,
        "health failure and recovery must not reload usage")
    let usageBefore = await core.overviewRecoveryStats().usageCalls
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "index")
    try await waitUntil("coalesced index refresh") { await core.overviewRecoveryStats().usageCalls > usageBefore }
    let usageAfter = await core.overviewRecoveryStats().usageCalls
    try expect(usageAfter > usageBefore, "index invalidation must still reload usage")
    try expect(
        after.filter { $0 == "usage" }.count == before.filter { $0 == "usage" }.count,
        "health invalidations must not reload usage")
    _ = await runtime.shutdown()
}

@MainActor
private func testInvalidationDoesNotRequestGlobalRefresh() async throws {
    let suiteName = "CodexPulseAppTests.InvalidationNoGlobalRefresh.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("invalidation global refresh defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setInvalidation(domain: "index", delay: .milliseconds(40))
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("invalidation overview") {
        await MainActor.run { model.presentation != nil }
    }
    try await Task.sleep(for: .milliseconds(120))
    let calls = await core.recordedCalls().filter { $0.hasPrefix("provider_refresh:") }
    try expect(calls.isEmpty, "invalidation readback must not start a global refresh")
    _ = await model.shutdown()
}

@MainActor
private func testQuotaMutationIsSingleFlight() async throws {
    let suiteName = "CodexPulseAppTests.QuotaSingleFlight.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("quota single flight defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setQuotaRefreshDelay(.milliseconds(100))
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults)
    model.start()
    try await waitUntil("quota singleflight overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.requestQuotaRefresh(source: "quota")
    model.requestQuotaRefresh(source: "quota")
    try await waitUntil("quota singleflight receipt") {
        await MainActor.run {
            if case .succeeded = model.quotaRefreshState { return true }
            return false
        }
    }
    let calls = await core.recordedCalls().filter {
		$0.hasPrefix("quota_refresh:") && $0.hasSuffix(":quota")
	}
    try expect(calls.count == 1, "quota mutation must not be cancelled and replayed")
    _ = await model.shutdown()
}

@MainActor
private func testQuotaMutationCarriesSelectedProviderAndSwitchClearsState() async throws {
	let suiteName = "CodexPulseAppTests.ProviderQuotaRefresh.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("provider quota refresh defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.cursor.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	await core.setQuotaRefreshDelay(.milliseconds(150))
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults)
	model.start()
	try await waitUntil("provider quota refresh overview") {
		await MainActor.run { model.presentation != nil }
	}
	model.requestQuotaRefresh(source: "quota")
	try await waitUntil("provider quota refresh running") {
		await MainActor.run {
			if case .running = model.quotaRefreshState { return true }
			return false
		}
	}
	try await waitUntil("provider quota refresh sent") {
		await core.recordedCalls().contains("quota_refresh:cursor:quota")
	}
	model.selectProvider(.grok)
	try expect(model.quotaRefreshState == .idle, "provider switch must clear the previous refresh state")
	model.requestQuotaRefresh(source: "quota")
	try await waitUntil("Grok refresh result") {
		await MainActor.run {
			if case .succeeded = model.quotaRefreshState { return true }
			return false
		}
	}
	try await Task.sleep(for: .milliseconds(100))
	model.selectProvider(.cursor)
	try await waitUntil("Cursor refresh result after returning") {
		await MainActor.run {
			if case .succeeded = model.quotaRefreshState { return true }
			return false
		}
	}
	let calls = await core.recordedCalls().filter { $0 == "quota_refresh:cursor:quota" }
	try expect(calls.count == 1, "quota mutation must carry the selected Cursor provider")
	let providerCalls = await core.recordedCalls()
	try expect(providerCalls.contains("quota_refresh:grok:quota"), "Grok refresh must run without cancelling Cursor")
	_ = await model.shutdown()
}

@MainActor
private func testQuotaRefreshSkippedReceiptIsNotShownAsStarted() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setQuotaRefreshFetched(false)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("quota skipped overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.requestQuotaRefresh(source: "quota")
    try await waitUntil("quota skipped receipt") {
        await MainActor.run {
            if case .skipped = model.quotaRefreshState { return true }
            return false
        }
    }
    if case .skipped(let message) = model.quotaRefreshState {
        try expect(message.contains("本次未更新"), "skipped receipt must report no fetch")
    }
    _ = await model.shutdown()
}

@MainActor
private func testLifecycleInvalidationPreservesMutation() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setQuotaRefreshDelay(.milliseconds(300))
    await core.setInvalidation(domain: "lifecycle", delay: .milliseconds(120))
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("lifecycle mutation overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.requestQuotaRefresh(source: "quota")
    try await waitUntil("lifecycle mutation receipt") {
        await MainActor.run {
            if case .succeeded = model.quotaRefreshState { return true }
            return false
        }
    }
    let calls = await core.recordedCalls().filter {
		$0.hasPrefix("quota_refresh:") && $0.hasSuffix(":quota")
	}
    try expect(calls.count == 1, "active/wake invalidation must not cancel an in-flight mutation")
    _ = await model.shutdown()
}

@MainActor
private func testSettingsConflictPreservesDraft() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [
            makeSettingsResponse(revision: "revision-1", quotaEnabled: false),
            makeSettingsResponse(revision: "revision-2", quotaEnabled: false),
        ], updateFailure: true)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("settings conflict overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.loadSettings()
    try await waitUntil("settings authoritative load") {
        await MainActor.run { model.settingsState.value?.snapshot.revision == "revision-1" }
    }
    guard var draft = model.settingsDraft else {
        throw TestFailure.mismatch("settings draft missing")
    }
    draft.quotaEnabled = true
    model.settingsDraft = draft
    model.saveSettings()
    model.saveSettings()
    try await waitUntil("settings revision conflict") {
        await MainActor.run {
            if case .conflict = model.settingsSaveState { return true }
            return false
        }
    }
    try expect(
        model.settingsState.value?.snapshot.revision == "revision-2",
        "conflict must retain authoritative readback")
    try expect(
        model.settingsDraft?.quotaEnabled == true, "conflict must preserve the user's pending draft")
    let updates = await core.recordedCalls().filter { $0 == "settings_update:revision-1" }
    try expect(updates.count == 1, "Settings mutation must remain single-flight")
    _ = await model.shutdown()
}

@MainActor
private func testSettingsEditDuringSaveIsPreserved() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [
            makeSettingsResponse(revision: "revision-1", quotaEnabled: false),
            makeSettingsResponse(revision: "revision-2", quotaEnabled: true),
        ], updateFailure: false)
    await core.setSettingsUpdateDelay(.milliseconds(120))
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("settings edit overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.loadSettings()
    try await waitUntil("settings edit authoritative load") {
        await MainActor.run { model.settingsState.value?.snapshot.revision == "revision-1" }
    }
    guard var submitted = model.settingsDraft else {
        throw TestFailure.mismatch("settings draft missing")
    }
    submitted.quotaEnabled = true
    model.settingsDraft = submitted
    model.saveSettings()
    try await waitUntil("settings update starts") {
        await core.recordedCalls().contains("settings_update:revision-1")
    }
    var edited = submitted
    edited.quotaEnabled = false
    model.settingsDraft = edited
    try await waitUntil("settings save readback") {
        await MainActor.run { model.settingsState.value?.snapshot.revision == "revision-2" }
    }
    try expect(
        model.settingsDraft?.quotaEnabled == false,
        "an edit made during save must survive receipt/readback")
    if case .idle = model.settingsSaveState {
        // The preserved edit remains pending against the authoritative readback.
    } else {
        throw TestFailure.mismatch("a pending post-submit edit must return Settings to idle")
    }
    _ = await model.shutdown()
}

@MainActor
private func testSettingsEditDuringRefreshIsPreserved() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [
            makeSettingsResponse(revision: "revision-1", quotaEnabled: false),
            makeSettingsResponse(revision: "revision-1", quotaEnabled: false),
        ], updateFailure: false)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("settings refresh overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.loadSettings()
    try await waitUntil("settings refresh initial load") {
        await MainActor.run { model.settingsState.value?.snapshot.revision == "revision-1" }
    }
    await core.setSettingsReadDelay(.milliseconds(120))
    model.loadSettings()
    try await sleepForTest(.milliseconds(20))
    guard var edited = model.settingsDraft else {
        throw TestFailure.mismatch("settings draft missing")
    }
    edited.quotaEnabled = true
    model.settingsDraft = edited
    try await waitUntil("settings refresh completes") {
        await MainActor.run { !model.settingsState.isLoading }
    }
    try expect(
        model.settingsDraft?.quotaEnabled == true, "an edit made during refresh must not be overwritten"
    )
    _ = await model.shutdown()
}

private func makeCodexSubscriptionAccount(
    id: String,
    current: Bool = false,
    detected: Bool = true,
    hasManual: Bool = false,
    linked: Bool = false,
    email: String? = nil,
    alias: String? = nil,
    plan: Codexpulse_Core_V1_CodexSubscriptionPlan? = nil,
    membershipDate: String? = nil,
    dateKind: Codexpulse_Core_V1_CodexSubscriptionDateKind? = nil,
    dateState: Codexpulse_Core_V1_CodexSubscriptionDateState = .unavailable,
    dayDelta: Int32? = nil,
    manualRevision: Int64? = nil
) -> Codexpulse_Core_V1_CodexSubscriptionAccount {
    var account = Codexpulse_Core_V1_CodexSubscriptionAccount()
    account.accountID = id
    account.current = current
    account.detected = detected
    account.hasManual_p = hasManual
    account.linked = linked
    if detected {
        account.detectedAccountID = id
    }
    if hasManual {
        account.manualEntryID = id
    }
    if let email {
        account.displayEmail = email
        if hasManual {
            account.manualEmail = email
        }
    }
    if let alias {
        account.alias = alias
    }
    if let plan {
        account.resolvedPlan = plan
        account.manualPlan = plan
    }
    if let membershipDate {
        account.membershipDate = membershipDate
    }
    if let dateKind {
        account.dateKind = dateKind
    }
    account.dateState = dateState
    if let dayDelta {
        account.dayDelta = dayDelta
    }
    if let manualRevision {
        account.manualRevision = manualRevision
    }
    return account
}

private func makeCodexSubscriptionListResponse(
    accounts: [Codexpulse_Core_V1_CodexSubscriptionAccount],
    candidates: [Codexpulse_Core_V1_CodexSubscriptionLinkCandidate] = []
) -> Codexpulse_Core_V1_CodexSubscriptionAccountsResponse {
    var response = Codexpulse_Core_V1_CodexSubscriptionAccountsResponse()
    response.version = "codex-subscription-accounts-v2"
    response.evaluatedAtMs = 1_784_000_000_000
    response.timeZone = "Asia/Shanghai"
    response.automaticDateCapability = .manualOnly
    response.accounts = accounts
    response.linkCandidates = candidates
    return response
}

private func testCodexSubscriptionCivilDateAndDayBoundaryHelpers() throws {
    try expect(
        CodexSubscriptionCivilDate.format(
            CodexSubscriptionCivilDate.parse("2099-12-31") ?? DateComponents()
        ) == "2099-12-31",
        "civil dates must round-trip as YYYY-MM-DD"
    )
    try expect(
        CodexSubscriptionCivilDate.parse("2026-02-29") == nil
            && CodexSubscriptionCivilDate.parse("2026-04-31") == nil
            && CodexSubscriptionCivilDate.parse("２０２６-01-01") == nil,
        "civil dates must reject invalid calendars and non-ASCII shapes"
    )
    try expect(
        CodexSubscriptionCivilDate.dayOfMonth(from: "2099-12-31") == 31
            && CodexSubscriptionCivilDate.monthlyRenewalAnchor(dayOfMonth: 31) == "2000-01-31"
            && CodexSubscriptionCivilDate.monthlyRenewalAnchor(dayOfMonth: 0).isEmpty,
        "monthly renewal helpers must preserve only a valid day of month"
    )
    let losAngeles = TimeZone(identifier: "America/Los_Angeles")!
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = losAngeles
    let now = calendar.date(
        from: DateComponents(year: 2026, month: 3, day: 8, hour: 1, minute: 30)
    )!
    let next = CodexSubscriptionCalendar.nextLocalDayBoundary(now: now, timeZone: losAngeles)
    let expected = calendar.date(
        byAdding: .day,
        value: 1,
        to: calendar.startOfDay(for: now)
    )!
    try expect(next == expected, "the next local day boundary must use Gregorian date math")
}

@MainActor
private func testCodexSubscriptionDayBoundarySchedulerIsIdempotent() throws {
    let scheduler = CodexSubscriptionDayBoundaryScheduler()
    let firstBoundary = Date(timeIntervalSinceNow: 3_600)
    let nextBoundary = firstBoundary.addingTimeInterval(86_400)

    try expect(
        scheduler.schedule(
            at: firstBoundary,
            timeZoneIdentifier: "Asia/Shanghai",
            action: {}
        ),
        "the first day-boundary schedule must install a timer"
    )
    try expect(
        !scheduler.schedule(
            at: firstBoundary,
            timeZoneIdentifier: "Asia/Shanghai",
            action: {}
        ),
        "the same boundary and time zone must keep the existing timer"
    )
    try expect(
        scheduler.schedule(
            at: nextBoundary,
            timeZoneIdentifier: "Asia/Shanghai",
            action: {}
        ),
        "a new day boundary must replace the existing timer"
    )
    try expect(
        scheduler.schedule(
            at: nextBoundary,
            timeZoneIdentifier: "UTC",
            action: {}
        ),
        "a time-zone change must replace the existing timer"
    )
    scheduler.cancel()
    try expect(
        scheduler.deadline == nil && scheduler.timeZoneIdentifier == nil,
        "cancel must clear the scheduled boundary"
    )
}

@MainActor
private final class CodexCardAccountRetryProbe {
    var fired = false
    var remainedScheduledDuringAction = false
}

@MainActor
private func testCodexCardAccountRetrySchedulerRetainsOwnershipUntilActionReturns() async throws {
    let scheduler = CodexCardAccountRetryScheduler()
    let probe = CodexCardAccountRetryProbe()

    try expect(
        scheduler.schedule(after: 0.01) {
            probe.remainedScheduledDuringAction = scheduler.isScheduled
            probe.fired = true
        },
        "the first account-card retry must install a timer"
    )
    try await waitUntil("account-card retry fires") {
        await MainActor.run { probe.fired }
    }
    try expect(
        probe.remainedScheduledDuringAction,
        "the retry scheduler must retain ownership until its action returns"
    )
    try expect(!scheduler.isScheduled, "the retry scheduler must release ownership after its action returns")
}

private func testCodexSubscriptionRowPresentationKeepsServerOrderAndUnknownPlaceholders() throws {
    let current = makeCodexSubscriptionAccount(
        id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
        current: true,
        email: "current@example.com",
        plan: .pro20X,
        membershipDate: "2099-12-31",
        dateKind: .nextRenewal,
        dateState: .future,
        dayDelta: 999
    )
    let unknown = makeCodexSubscriptionAccount(
        id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
        detected: false,
        hasManual: true
    )
    let currentRow = CodexSubscriptionAccountRowPresentation(
        current,
        localization: .chineseSimplified
    )
    let unknownRow = CodexSubscriptionAccountRowPresentation(
        unknown,
        localization: .chineseSimplified
    )
    try expect(currentRow.title == "current@example.com", "title must prefer display email")
    try expect(currentRow.planText == "Pro 20×", "resolved plan must use generated enum copy")
    try expect(
        currentRow.dateKindText == "每月续费" && currentRow.dateText == "每月 31 日",
        "monthly renewal must display a recurring day instead of the anchor date"
    )
    let currentEnglishRow = CodexSubscriptionAccountRowPresentation(
        current,
        localization: .englishUS
    )
    try expect(
        currentEnglishRow.dateKindText == "Monthly renewal"
            && currentEnglishRow.dateText == "Day 31 of each month",
        "monthly renewal must be localized without exposing the anchor date"
    )
    try expect(currentRow.remainingText == "剩余 999 天", "remaining days must come from the server delta")
    try expect(currentRow.badges == [.current, .detected], "current detected badges must stay distinct")
    try expect(!currentRow.canDelete, "the current account must not expose deletion")
    try expect(unknownRow.canDelete, "a non-current account must expose deletion")
    try expect(
        unknownRow.title == "--" && unknownRow.planText == "--" && unknownRow.dateText == "--"
            && unknownRow.remainingText == "--",
        "unknown fields must render as --"
    )
}

private func testCodexSubscriptionEditorCarriesDetectedFactsWithoutPersistingFallbacks() throws {
    var account = Codexpulse_Core_V1_CodexSubscriptionAccount()
    account.accountID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
    account.detected = true
    account.detectedAccountID = account.accountID
    account.displayEmail = "detected@example.com"
    account.detectedEmail = "detected@example.com"
    account.automaticPlan = .pro20X
    account.automaticPlanState = .known
    account.resolvedPlan = .pro20X
    account.resolvedPlanSource = .automatic

    var draft = CodexSubscriptionManualDraft(account: account)
    try expect(draft.email == "detected@example.com", "editor must display the detected email")
    try expect(draft.plan == .pro20X, "editor must display the automatic plan")
    let untouched = draft.makeFields()
    try expect(
        !untouched.hasEmail && !untouched.hasPlan,
        "saving another field must not copy untouched automatic facts into manual storage"
    )

    draft.email = "manual@example.com"
    draft.plan = .plus
    let overridden = draft.makeFields()
    try expect(
        overridden.hasEmail && overridden.email == "manual@example.com"
            && overridden.hasPlan && overridden.plan == .plus,
        "editing an automatic fact must create an explicit manual override"
    )

    var refreshedAccount = account
    refreshedAccount.detectedEmail = "refreshed@example.com"
    refreshedAccount.displayEmail = "refreshed@example.com"
    refreshedAccount.automaticPlan = .team
    refreshedAccount.resolvedPlan = .team
    let refreshed = CodexSubscriptionManualDraft(account: account)
        .rebasedAutomaticValues(on: refreshedAccount)
    try expect(
        refreshed.email == "refreshed@example.com" && refreshed.plan == .team,
        "conflict rebase must refresh automatic values that the user did not edit"
    )
    let preserved = draft.rebasedAutomaticValues(on: refreshedAccount)
    try expect(
        preserved.email == "manual@example.com" && preserved.plan == .plus,
        "conflict rebase must preserve explicit manual edits"
    )
}

private func testCodexAccountsSettingsSourceContract() throws {
    let source = try mainWindowSource("CodexAccountsSettingsView.swift")
    let settings = try mainWindowSource("SourcesJobsSettingsViews.swift")
    try expect(
        source.contains("Codex 账号与订阅")
            && source.contains("自动识别账号与手动记录保存在本机；续费日与到期日仅支持手动维护")
            && source.contains("邮箱相同不代表同一身份")
            && source.contains("Calendar(identifier: .gregorian)")
            && source.contains("CodexSubscriptionCivilDate.isoString")
            && source.contains(".popover(isPresented: $isDatePickerPresented)")
            && source.contains(".datePickerStyle(.graphical)")
            && source.contains("Image(systemName: \"calendar\")")
            && source.contains("CodexSubscriptionCivilDate.displayString")
            && source.contains("Picker(localizedCopy(\"续费日\")")
            && source.contains("CodexSubscriptionCivilDate.monthlyRenewalAnchor")
            && source.contains("manualEntryID: session.id")
            && source.contains("current.rebased(on: response.accounts)")
            && source.contains("let detected = accounts.first")
            && source.contains("确认删除账号")
            && source.contains("settings.codex-accounts.delete.")
            && source.contains("恢复历史配额曲线？")
            && source.contains("model.linkLegacyQuotaHistory(account)")
            && source.contains("model.unlinkLegacyQuotaHistory(account)")
            && source.contains("不会修改当前配额、刷新状态或原始观测")
            && source.contains("本机原始观测不会被删除")
            && source.contains("case .idle, .running, .applied, .noop:")
            && !source.contains("Label(localizedCopy(\"已保存\")")
            && !source.contains("Label(localizedCopy(\"正在保存…\")")
            && !source.contains("settingsDraft")
            && !source.contains("dayDelta +")
            && !source.contains("86400"),
        "Settings must own the account list, keep successful actions silent, and show only actionable failures"
    )
    try expect(
        settings.contains("CodexAccountsSettingsSection(model: model)")
            && settings.contains("localizedCopy(\"API 凭据\")")
            && !settings.contains("Section(localizedCopy(\"API 与订阅\"))"),
        "Settings must keep API credentials separate from the Codex account list"
    )
}

private func testCodexAccountQuotaPageUsesOneRowForCurrentAndHistory() throws {
    let source = try mainWindowSource("CodexAccountQuotasView.swift")
    let accountCard = try mainWindowSource("CodexAccountQuotaCard.swift")
    let settings = try mainWindowSource("SourcesJobsSettingsViews.swift")
    try expect(
        source.contains("CodexAccountQuotaCard(")
            && source.contains("title: \"以前使用过的账号\"")
            && source.contains("GridItem(.adaptive(minimum: 300, maximum: 340)")
            && source.contains("Label(\"刷新当前账号\", systemImage: \"arrow.clockwise\")")
            && !source.contains("ScrollView([.vertical, .horizontal])")
            && !source.contains("短周期剩余")
            && !source.contains("周额度剩余")
            && accountCard.contains("Text(account.current ? \"当前账号\" : \"历史快照\")")
            && accountCard.contains("CodexAccountQuotaWindowDisplayResolver.displayWindows")
            && accountCard.contains(".frame(maxWidth: 340, alignment: .leading)")
            && accountCard.contains("SectionCard(title: presentation.title)")
            && accountCard.contains(".stroke(.primary.opacity(0.08), lineWidth: 1)")
            && !accountCard.contains("Color.accentColor.opacity(0.28)")
            && accountCard.contains("KeyValueRow(key: \"重置时间\"")
            && accountCard.contains("ProgressView(value: progress.fraction)"),
        "current and historical ChatGPT accounts must share compact adaptive account cards"
    )
    try expect(
        settings.contains("保留切换后的账号额度记录")
            && settings.contains("清除已有历史账号额度记录")
            && settings.contains("codexAccounts.retainQuotaHistory")
            && settings.contains("Sessions、Tokens、项目或费用归属"),
        "Settings must expose only the future retention policy and explicit history cleanup boundary"
    )
}

private func testCodexAccountQuotaWindowCardsUseActualWindows() throws {
    func window(
        kind: String,
        limitID: String = "codex",
        minutes: Int64? = nil,
        remaining: Double? = 50,
        freshness: String = "fresh",
        collectedAtMS: Int64 = 2_000
    ) -> Codexpulse_Core_V1_CodexAccountQuotaWindow {
        var value = Codexpulse_Core_V1_CodexAccountQuotaWindow()
        value.windowKind = kind
        value.limitID = limitID
        if let minutes { value.windowMinutes = minutes }
        if let remaining { value.remainingPercent = remaining }
        value.freshness = freshness
        value.lastCollectedAtMs = collectedAtMS
        return value
    }

    let sevenDayPrimary = window(kind: "primary", minutes: 7 * 24 * 60)
    let weeklyOnly = CodexAccountQuotaWindowDisplayResolver.displayWindows([sevenDayPrimary])
    let weeklyPresentation = QuotaWindowPresentation(weeklyOnly[0])
    try expect(
        weeklyOnly.count == 1 && weeklyOnly[0].windowMinutes == 10_080
            && weeklyPresentation.windowMinutes == 10_080,
        "a lone seven-day primary window must render as one actual-duration card"
    )

    let fiveHourPrimary = window(kind: "primary", minutes: 5 * 60)
    let sevenDaySecondary = window(kind: "secondary", minutes: 7 * 24 * 60)
    let bothPeriods = CodexAccountQuotaWindowDisplayResolver.displayWindows([
        fiveHourPrimary, sevenDaySecondary,
    ])
    try expect(
        bothPeriods.map(\.windowMinutes) == [300, 10_080],
        "every distinct actual duration must remain visible in ascending order"
    )

    let modelSpecificWeekly = window(
        kind: "secondary", limitID: "codex_spark", minutes: 7 * 24 * 60
    )
    let multipleLimits = CodexAccountQuotaWindowDisplayResolver.displayWindows([
        modelSpecificWeekly, fiveHourPrimary,
    ])
    try expect(
        multipleLimits.map(\.limitID) == ["codex", "codex_spark"],
        "general and active model-specific limits must remain separate actual cards"
    )

    let staleDuplicate = window(
        kind: "secondary", minutes: 7 * 24 * 60,
        remaining: 30, freshness: "stale", collectedAtMS: 1_000
    )
    let freshDuplicate = window(
        kind: "primary", minutes: 7 * 24 * 60,
        remaining: 65, freshness: "fresh", collectedAtMS: 3_000
    )
    let deduplicated = CodexAccountQuotaWindowDisplayResolver.displayWindows([
        staleDuplicate, freshDuplicate,
    ])
    try expect(
        deduplicated.count == 1 && deduplicated[0].remainingPercent == 65,
        "the more trustworthy equivalent window must win without duplicating the card"
    )

    var historicalWindow = sevenDayPrimary
    historicalWindow.resetsAtMs = 900
    let history = CodexAccountQuotaWindowCardPresentation(
        historicalWindow,
        current: false,
        evaluatedAtMS: 1_000,
        timeZoneIdentifier: "Asia/Shanghai",
        localization: .chineseSimplified
    )
    try expect(
        history.metricTitle == "最后记录剩余"
            && history.resetRemainingText == nil
            && history.resetTimeText.contains("已结束"),
        "historical snapshots must show absolute ended state without a live countdown"
    )
}

@MainActor
private func testAccountSnapshotSendsEvaluationContext() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("account snapshot request") {
        !(await core.recordedAccountSnapshotRequests()).isEmpty
    }
    let requests = await core.recordedAccountSnapshotRequests()
    try expect(!requests.isEmpty, "overview must request AccountSnapshot")
    try expect(
        requests.allSatisfy { $0.evaluatedAtMs > 0 && $0.timeZone != "Local" && !$0.timeZone.isEmpty },
        "AccountSnapshot must send the current evaluation time and IANA time zone"
    )
    _ = await model.shutdown()
}

@MainActor
private func testCodexSubscriptionMutationRequiresAuthoritativeReadback() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [makeSettingsResponse(revision: "revision-1", quotaEnabled: false)],
        updateFailure: false
    )
    let initial = makeCodexSubscriptionListResponse(accounts: [
        makeCodexSubscriptionAccount(
            id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
            email: "first@example.com"
        )
    ])
    let readback = makeCodexSubscriptionListResponse(accounts: [
        makeCodexSubscriptionAccount(
            id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
            email: "first@example.com"
        ),
        makeCodexSubscriptionAccount(
            id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
            detected: false,
            hasManual: true,
            email: "manual@example.com"
        )
    ])
    await core.setCodexSubscriptionListPlans([
        CodexSubscriptionListPlan(response: initial),
        CodexSubscriptionListPlan(response: readback),
    ])
    await core.setCodexSubscriptionMutation(result: .applied)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("subscription mutation overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .settings)
    try await waitUntil("subscription mutation initial list") {
        await MainActor.run {
            model.codexSubscriptionAccountsState.value?.accounts.count == 1
        }
    }
    let draftBefore = model.settingsDraft
    model.createCodexSubscriptionAccount(
        CodexSubscriptionManualDraft(email: "manual@example.com"),
        manualEntryID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
    )
    try await waitUntil("subscription mutation applied") {
        await MainActor.run {
            if case .applied = model.codexSubscriptionActionState { return true }
            return false
        }
    }
    try expect(
        model.codexSubscriptionAccountsState.value?.accounts.count == 2,
        "success must come from the authoritative list readback"
    )
    try expect(model.settingsDraft == draftBefore, "account mutations must not touch settingsDraft")
    let calls = await core.recordedCalls()
    try expect(
        calls.filter { $0.hasPrefix("codex_subscription_create:") }.count == 1
            && calls.filter { $0 == "codex_subscription_list" }.count >= 2,
        "create must be followed by a list readback"
    )
    _ = await model.shutdown()
}

@MainActor
private func testLegacyQuotaHistoryMutationRequiresAuthoritativeReadback() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [makeSettingsResponse(revision: "revision-1", quotaEnabled: false)],
        updateFailure: false
    )
    var available = makeCodexSubscriptionAccount(
        id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
        email: "current@example.com"
    )
    available.detectedAccountID = available.accountID
    available.detected = true
    available.current = true
    available.detectedRevision = 7
    available.legacyQuotaHistory.state = .available
    available.legacyQuotaHistory.observationCount = 11_401
    available.legacyQuotaHistory.cycleCount = 8
    var linked = available
    linked.legacyQuotaHistory.state = .linked
    linked.legacyQuotaHistory.associationRevision = 3
    await core.setCodexSubscriptionListPlans([
        CodexSubscriptionListPlan(
            response: makeCodexSubscriptionListResponse(accounts: [available])
        ),
        CodexSubscriptionListPlan(
            response: makeCodexSubscriptionListResponse(accounts: [linked])
        ),
        CodexSubscriptionListPlan(
            response: makeCodexSubscriptionListResponse(accounts: [available])
        ),
    ])
    await core.setCodexSubscriptionMutation(result: .applied)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("legacy history mutation overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .settings)
    try await waitUntil("legacy history available") {
        await MainActor.run {
            model.codexSubscriptionAccountsState.value?.accounts.first?
                .legacyQuotaHistory.state == .available
        }
    }

    model.linkLegacyQuotaHistory(available)
    try await waitUntil("legacy history linked readback") {
        await MainActor.run {
            model.codexSubscriptionAccountsState.value?.accounts.first?
                .legacyQuotaHistory.state == .linked
        }
    }
    model.unlinkLegacyQuotaHistory(linked)
    try await waitUntil("legacy history unlinked readback") {
        await MainActor.run {
            model.codexSubscriptionAccountsState.value?.accounts.first?
                .legacyQuotaHistory.state == .available
        }
    }
    let calls = await core.recordedCalls()
    try expect(
        calls.contains("legacy_quota_history_link:aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
            && calls.contains("legacy_quota_history_unlink:aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
            && calls.filter { $0 == "codex_subscription_list" }.count == 3,
        "legacy history link and unlink must each require an authoritative account-list readback"
    )
    _ = await model.shutdown()
}

@MainActor
private func testCodexSubscriptionDeleteRequiresAuthoritativeAbsenceReadback() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [makeSettingsResponse(revision: "revision-1", quotaEnabled: false)],
        updateFailure: false
    )
    var account = makeCodexSubscriptionAccount(
        id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
        hasManual: true,
        linked: true,
        email: "old@example.com",
        manualRevision: 3
    )
    account.detectedAccountID = account.accountID
    account.manualEntryID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
    account.detectedRevision = 2
    account.linkRevision = 4
    await core.setCodexSubscriptionListPlans([
        CodexSubscriptionListPlan(
            response: makeCodexSubscriptionListResponse(accounts: [account])
        ),
        CodexSubscriptionListPlan(
            response: makeCodexSubscriptionListResponse(accounts: [])
        ),
    ])
    await core.setCodexSubscriptionMutation(result: .applied)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("subscription delete overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .settings)
    try await waitUntil("subscription delete initial list") {
        await MainActor.run {
            model.codexSubscriptionAccountsState.value?.accounts.count == 1
        }
    }
    model.deleteCodexSubscriptionAccount(account)
    try await waitUntil("subscription delete applied") {
        await MainActor.run {
            if case .applied = model.codexSubscriptionActionState { return true }
            return false
        }
    }
    try expect(
        model.codexSubscriptionAccountsState.value?.accounts.isEmpty == true,
        "delete success must come from an authoritative list without the account"
    )
    let calls = await core.recordedCalls()
    try expect(
        calls.filter {
            $0 == "codex_subscription_delete:aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
        }.count == 1 && calls.filter { $0 == "codex_subscription_list" }.count >= 2,
        "delete must be followed by a list readback"
    )
    _ = await model.shutdown()
}

@MainActor
private func testCodexSubscriptionReadbackFailureDoesNotShowSuccess() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [makeSettingsResponse(revision: "revision-1", quotaEnabled: false)],
        updateFailure: false
    )
    let initial = makeCodexSubscriptionListResponse(accounts: [
        makeCodexSubscriptionAccount(id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
    ])
    await core.setCodexSubscriptionListPlans([
        CodexSubscriptionListPlan(response: initial),
        CodexSubscriptionListPlan(response: initial, fails: true),
    ])
    await core.setCodexSubscriptionMutation(result: .applied)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("subscription readback overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .settings)
    try await waitUntil("subscription readback initial list") {
        await MainActor.run {
            model.codexSubscriptionAccountsState.value?.accounts.count == 1
        }
    }
    model.createCodexSubscriptionAccount(
        CodexSubscriptionManualDraft(email: "manual@example.com"),
        manualEntryID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
    )
    try await waitUntil("subscription readback failure") {
        await MainActor.run {
            if case .unavailable = model.codexSubscriptionActionState { return true }
            return false
        }
    }
    try expect(
        {
            if case .applied = model.codexSubscriptionActionState { return false }
            return true
        }(),
        "a failed authoritative readback must not display success"
    )
    _ = await model.shutdown()
}

@MainActor
private func testCodexSubscriptionReadbackMismatchDoesNotShowSuccess() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [makeSettingsResponse(revision: "revision-1", quotaEnabled: false)],
        updateFailure: false
    )
    let unchanged = makeCodexSubscriptionListResponse(accounts: [
        makeCodexSubscriptionAccount(id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
    ])
    await core.setCodexSubscriptionListPlans([
        CodexSubscriptionListPlan(response: unchanged),
        CodexSubscriptionListPlan(response: unchanged),
    ])
    await core.setCodexSubscriptionMutation(result: .applied)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("subscription mismatch overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .settings)
    try await waitUntil("subscription mismatch initial list") {
        await MainActor.run { model.codexSubscriptionAccountsState.value != nil }
    }
    model.createCodexSubscriptionAccount(
        CodexSubscriptionManualDraft(email: "manual@example.com"),
        manualEntryID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
    )
    try await waitUntil("subscription mismatch rejected") {
        await MainActor.run {
            if case .unavailable = model.codexSubscriptionActionState { return true }
            return false
        }
    }
    try expect(
        model.codexSubscriptionAccountsState.value?.accounts.count == 1,
        "an applied receipt must not be shown as success when readback misses the target state"
    )
    _ = await model.shutdown()
}

@MainActor
private func testCodexSubscriptionCreateRetryReusesManualEntryID() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [makeSettingsResponse(revision: "revision-1", quotaEnabled: false)],
        updateFailure: false
    )
    await core.setCodexSubscriptionListPlans([
        CodexSubscriptionListPlan(response: makeCodexSubscriptionListResponse(accounts: []))
    ])
    await core.setCodexSubscriptionMutation(fails: true)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("subscription retry overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .settings)
    try await waitUntil("subscription retry initial list") {
        await MainActor.run { model.codexSubscriptionAccountsState.value != nil }
    }
    let id = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
    let draft = CodexSubscriptionManualDraft(email: "manual@example.com")
    model.createCodexSubscriptionAccount(draft, manualEntryID: id)
    try await waitUntil("subscription first create failure") {
        await MainActor.run {
            if case .unavailable = model.codexSubscriptionActionState { return true }
            return false
        }
    }
    model.createCodexSubscriptionAccount(draft, manualEntryID: id)
    try await waitUntil("subscription second create failure") {
        await core.recordedCalls().filter { $0 == "codex_subscription_create:\(id)" }.count == 2
    }
    let calls = await core.recordedCalls()
    try expect(
        calls.filter { $0 == "codex_subscription_create:\(id)" }.count == 2,
        "a create retry must reuse the editor session UUID"
    )
    _ = await model.shutdown()
}

@MainActor
private func testCodexSubscriptionStaleListIsDiscardedAfterAccountInvalidation() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [makeSettingsResponse(revision: "revision-1", quotaEnabled: false)],
        updateFailure: false
    )
    let stale = makeCodexSubscriptionListResponse(accounts: [
        makeCodexSubscriptionAccount(
            id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
            email: "stale@example.com"
        )
    ])
    let fresh = makeCodexSubscriptionListResponse(accounts: [
        makeCodexSubscriptionAccount(
            id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
            email: "fresh@example.com"
        )
    ])
    await core.setCodexSubscriptionListPlans([
        CodexSubscriptionListPlan(delay: .milliseconds(150), response: stale),
        CodexSubscriptionListPlan(response: fresh),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("subscription stale overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .settings)
    try await waitUntil("subscription stale list starts") {
        await core.recordedCalls().contains("codex_subscription_list")
    }
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "account")
    try await waitUntil("subscription fresh list") {
        await MainActor.run {
            model.codexSubscriptionAccountsState.value?.accounts.first?.displayEmail
                == "fresh@example.com"
        }
    }
    try await sleepForTest(.milliseconds(200))
    try expect(
        model.codexSubscriptionAccountsState.value?.accounts.first?.displayEmail
            == "fresh@example.com",
        "a stale list response must not replace the newer generation"
    )
    _ = await model.shutdown()
}

@MainActor
private func testCodexSubscriptionTimezoneChangeReloadsList() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [makeSettingsResponse(revision: "revision-1", quotaEnabled: false)],
        updateFailure: false
    )
    let first = makeCodexSubscriptionListResponse(accounts: [
        makeCodexSubscriptionAccount(id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", dayDelta: 2)
    ])
    let second = makeCodexSubscriptionListResponse(accounts: [
        makeCodexSubscriptionAccount(id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", dayDelta: 1)
    ])
    await core.setCodexSubscriptionListPlans([
        CodexSubscriptionListPlan(response: first),
        CodexSubscriptionListPlan(response: second),
    ])
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("subscription timezone overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .settings)
    try await waitUntil("subscription timezone initial list") {
        await MainActor.run {
            model.codexSubscriptionAccountsState.value?.accounts.first?.dayDelta == 2
        }
    }
    model.handleSystemTimeZoneChange()
    try await waitUntil("subscription timezone reload") {
        await MainActor.run {
            model.codexSubscriptionAccountsState.value?.accounts.first?.dayDelta == 1
        }
    }
    _ = await model.shutdown()
}

private func testPopoverAccountSummaryShowsSubscriptionDateLine() throws {
    var snapshot = Codexpulse_Core_V1_AccountSnapshotResponse()
    snapshot.account.type = "chatgpt"
    snapshot.account.email = "person@example.com"
    snapshot.account.planType = "pro"
    snapshot.binding = makeCodexBinding(scope: testCodexScopeA, generation: 1)
    let subscription = makeCodexSubscriptionAccount(
        id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
        current: true,
        email: "person@example.com",
        alias: "alias-canary",
        plan: .pro20X,
        membershipDate: "2099-12-31",
        dateKind: .nextRenewal,
        dateState: .future,
        dayDelta: 999
    )
    snapshot.subscription = subscription
    let summary = PopoverAccountSummaryPresentation(
        account: CodexAccountPresentation(snapshot),
        snapshot: snapshot
    )
    try expect(summary.availability == .available, "confirmed current subscription must stay available")
    try expect(summary.planText == "Pro 20×", "popover plan must use the resolved subscription plan")
    try expect(summary.emailText == "person@example.com", "popover email must stay visible outside capture")
    try expect(summary.dateText == "每月 31 日", "popover must show the recurring renewal day")
    try expect(summary.remainingText == "剩余 999 天", "popover remaining text must use the server delta")
    try expect(
        summary.secondaryText == "每月 31 日 · 剩余 999 天",
        "popover must combine date and remaining days on the second line"
    )
}

private func testQuotaAccountSummaryRequiresMatchingQuotaBinding() throws {
    let responses = makeResponses(
        accountEmail: "person@example.com",
        accountBindingScope: testCodexScopeA,
        accountBindingGeneration: 1
    )
    guard var snapshot = responses.account else {
        throw TestFailure.mismatch("quota account snapshot fixture missing")
    }
    snapshot.subscription = makeCodexSubscriptionAccount(
        id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
        current: true,
        email: "person@example.com",
        plan: .pro20X,
        membershipDate: "2000-01-11",
        dateKind: .nextRenewal,
        dateState: .future,
        dayDelta: 25
    )
    let matching = CodexQuotaAccountSummaryCopy.summary(
        quota: responses.quota,
        snapshot: snapshot
    )
    try expect(
        matching?.planText == "Pro 20×"
            && matching?.emailText == "person@example.com"
            && matching?.secondaryText == "每月 11 日 · 剩余 25 天",
        "matching quota and account contexts must publish the current account summary"
    )

    snapshot.binding = makeCodexBinding(scope: testCodexScopeB, generation: 2)
    try expect(
        CodexQuotaAccountSummaryCopy.summary(quota: responses.quota, snapshot: snapshot) == nil,
        "a mismatched account must not publish beside another account's quota"
    )
}

private func testPopoverAccountSummaryShowsMembershipExpiryNeedsUpdate() throws {
    var snapshot = Codexpulse_Core_V1_AccountSnapshotResponse()
    snapshot.account.type = "chatgpt"
    snapshot.account.email = "person@example.com"
    snapshot.binding = makeCodexBinding(scope: testCodexScopeA, generation: 1)
    snapshot.subscription = makeCodexSubscriptionAccount(
        id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
        current: true,
        plan: .plus,
        membershipDate: "2026-01-01",
        dateKind: .membershipExpiry,
        dateState: .needsUpdate,
        dayDelta: -14
    )
    let summary = PopoverAccountSummaryPresentation(
        account: CodexAccountPresentation(snapshot),
        snapshot: snapshot
    )
    try expect(
        summary.dateText == "到期 2026年1月1日"
            && summary.secondaryText == "到期 2026年1月1日 · 已过 14 天 · 需要更新",
        "membership expiry must keep the exact date and elapsed day count"
    )
}

private func testPopoverAccountSummaryRejectsNonCurrentSubscription() throws {
    var snapshot = Codexpulse_Core_V1_AccountSnapshotResponse()
    snapshot.account.type = "chatgpt"
    snapshot.account.email = "person@example.com"
    snapshot.binding = makeCodexBinding(scope: testCodexScopeA, generation: 1)
    snapshot.subscription = makeCodexSubscriptionAccount(
        id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
        current: false,
        email: "other@example.com",
        plan: .pro20X
    )
    let summary = PopoverAccountSummaryPresentation(
        account: CodexAccountPresentation(snapshot),
        snapshot: snapshot
    )
    try expect(
        summary.availability == .unavailable && summary.dateText == nil,
        "popover must not display a non-current subscription"
    )
}

private func testPopoverPrivacyPayloadHidesSubscriptionCanaries() throws {
    let text = PopoverScreenshotClipboardText.plainText
    let png = Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A])
    for canary in [
        "person@example.com",
        "alias-canary",
        "Pro 20×",
        "2099-12-31",
        "剩余 999 天",
    ] {
        try expect(!text.contains(canary), "clipboard text must hide canary \(canary)")
        try expect(
            png.range(of: Data(canary.utf8)) == nil,
            "PNG payload must hide canary \(canary)"
        )
    }
}

private func testSettingsRevisionRequest() throws {
    var response = Codexpulse_Core_V1_SettingsResponse()
    response.meta = completeMeta()
    response.snapshot.revision = "revision-1"
    response.snapshot.online.quotaEnabled = false
    response.snapshot.online.resetCreditsEnabled = true
    response.snapshot.online.cursorOnlineEnabled = true
    response.snapshot.online.grokAutoRefreshEnabled = true
    response.snapshot.codexAccounts.retainQuotaHistory = true
    response.snapshot.refresh.quotaIntervalSeconds = 300
    response.snapshot.refresh.resetCreditsIntervalSeconds = 600
    response.snapshot.refresh.reconcileIntervalSeconds = 900
    response.snapshot.refresh.jsonlDebounceMilliseconds = 250
    response.snapshot.updates.autoCheckEnabled = true
    response.snapshot.updates.checkIntervalSeconds = 3_600
    response.snapshot.updates.channel = "stable"
    response.snapshot.ui.launchBehavior = "main_window"
    response.snapshot.ui.overviewRange = "7d"
    response.snapshot.ui.locale = "system"
    var editable = Codexpulse_Core_V1_EditableField()
    editable.key = "online.quotaEnabled"
    editable.editable = true
    var updateChannelEditable = Codexpulse_Core_V1_EditableField()
    updateChannelEditable.key = "updates.channel"
    updateChannelEditable.editable = true
    updateChannelEditable.options = ["stable", "prerelease"]
    var localeEditable = Codexpulse_Core_V1_EditableField()
    localeEditable.key = "ui.locale"
    localeEditable.editable = true
    localeEditable.options = ["system", "zh-CN", "en-US"]
    var grokAutoRefreshEditable = Codexpulse_Core_V1_EditableField()
    grokAutoRefreshEditable.key = "online.grokAutoRefreshEnabled"
    grokAutoRefreshEditable.editable = true
    var quotaHistoryEditable = Codexpulse_Core_V1_EditableField()
    quotaHistoryEditable.key = "codexAccounts.retainQuotaHistory"
    quotaHistoryEditable.editable = true
    response.editableFields = [
        editable, updateChannelEditable, localeEditable, grokAutoRefreshEditable,
        quotaHistoryEditable,
    ]

    var draft = SettingsDraft(response)
    draft.quotaEnabled = true
    draft.grokAutoRefreshEnabled = false
    draft.resetCreditsEnabled = false
    draft.quotaIntervalSeconds = 1
    draft.updateChannel = "prerelease"
    draft.locale = "en-US"
    draft.retainCodexAccountQuotaHistory = false
    let request = draft.makeRequest(authoritative: response)
    try expect(
        request.expectedRevision == "revision-1", "settings write must carry authoritative revision")
    try expect(request.online.quotaEnabled, "editable field must carry the draft")
    try expect(
        !request.online.grokAutoRefreshEnabled,
        "editable Grok auto-refresh field must carry the user's explicit opt-out")
    try expect(
        request.online.resetCreditsEnabled, "non-editable field must preserve authoritative truth")
    try expect(
        request.refresh.quotaIntervalSeconds == 300,
        "non-editable numeric field must not be shadow-edited")
    try expect(
        request.updates.channel == "prerelease",
        "editable update channel must carry the user's stable or prerelease selection")
    try expect(
        request.ui.locale == "en-US",
        "editable locale must carry the user's explicit language selection")
    try expect(
        request.providers.map(\.provider) == ["codex", "cursor", "grok", "dsh", "agy"],
        "settings writes must send every provider exactly once")
    try expect(
        request.providers.map(\.intent) == [.auto, .auto, .auto, .auto, .auto],
        "non-editable provider intents must preserve the authoritative auto default")
    try expect(
        request.online.cursorOnlineEnabled,
        "non-editable Cursor online field must preserve authoritative truth")
    try expect(
        !request.codexAccounts.retainQuotaHistory,
        "editable account quota retention must carry the user's future-switch policy")
}

private func testProviderCatalogResolvesEnabledSelection() throws {
    let catalog = ProviderCatalog(
        makeSettingsResponse(
            revision: "revision-1",
            quotaEnabled: true,
            providers: [
                makeProviderSnapshot(
                    .codex,
                    intent: .disabled,
                    effective: .disabled,
                    reasonCode: "disabled"
                ),
                makeProviderSnapshot(.cursor),
                makeProviderSnapshot(
                    .grok,
                    intent: .disabled,
                    effective: .disabled,
                    reasonCode: "disabled"
                ),
            ]
        )
    )
    try expect(catalog.enabledProviders == [.cursor], "only effective enabled providers are selectable")
    try expect(
        catalog.resolvedSelection(preferred: .codex) == .cursor,
        "a disabled preferred provider must fall back in Codex, Cursor, Grok order")
    try expect(
        catalog.resolvedSelection(preferred: .cursor) == .cursor,
        "an enabled preferred provider must be retained")
}

private func testProviderCatalogAllDisabledHasNoSelection() throws {
    let catalog = ProviderCatalog(
        makeSettingsResponse(
            revision: "revision-1",
            quotaEnabled: true,
            providers: AgentProvider.allCases.map {
                makeProviderSnapshot(
                    $0,
                    intent: .disabled,
                    effective: .disabled,
                    reasonCode: "disabled"
                )
            }
        )
    )
    try expect(catalog.enabledProviders.isEmpty, "all-disabled catalog must expose no enabled providers")
    try expect(
        catalog.resolvedSelection(preferred: .codex) == nil,
        "all-disabled catalog must clear the active selection")
}

private func testProviderMasterSwitchUsesDraftIntent() throws {
    let catalog = ProviderCatalog(
        makeSettingsResponse(
            revision: "revision-1",
            quotaEnabled: true,
            providers: [makeProviderSnapshot(.codex, intent: .auto)]
        )
    )
    guard let enabledState = catalog.state(for: .codex) else {
        throw TestFailure.mismatch("Codex provider state missing")
    }
    try expect(
        !SettingsDraft.masterSwitchOn(intent: .disabled, state: enabledState),
        "an explicit disabled draft must turn off an enabled Provider toggle"
    )
    try expect(
        SettingsDraft.masterSwitchOn(intent: .enabled, state: enabledState),
        "an explicit enabled draft must turn on a Provider toggle"
    )
    try expect(
        SettingsDraft.masterSwitchOn(intent: .auto, state: enabledState),
        "auto intent must reflect effective availability"
    )
}

private func testMainWindowAndPopoverUseEnabledProviderCatalog() throws {
    let root = try mainWindowSource("RootView.swift")
    let popover = try mainWindowSource("StatusItemController.swift")
    let settings = try mainWindowSource("SourcesJobsSettingsViews.swift")
    try expect(
        root.contains("ForEach(model.enabledProviders)")
            && root.contains("NoEnabledProviderView")
            && root.contains("尚未启用客户端")
            && root.contains("打开设置"),
        "main window picker and empty state must consume the enabled catalog")
    try expect(
        popover.contains("ForEach(enabledProviders)")
            && popover.contains("popover.empty-providers")
            && popover.contains("尚未启用客户端"),
        "popover picker and empty state must consume the enabled catalog")
    try expect(
        settings.contains("providerSection(.codex")
            && settings.contains("providerSection(.cursor")
            && settings.contains("providerSection(.grok")
            && settings.contains("启用在线数据采集")
            && !settings.contains("~/.grok/auth.json"),
        "settings must group provider controls without exposing credential paths")
}

private func testAppLocalizationResolvesSystemAndFormatsBothLanguages() throws {
    let english = AppLocalization(preference: .system, preferredLanguages: ["en-US"])
    let chinese = AppLocalization(preference: .system, preferredLanguages: ["zh-Hans"])
    let fallback = AppLocalization(preference: .system, preferredLanguages: ["fr-FR"])

    try expect(english.language == .englishUS, "system English must resolve to the English resource")
    try expect(chinese.language == .chineseSimplified, "system Chinese must resolve to the Chinese resource")
    try expect(fallback.language == .chineseSimplified, "unsupported system languages must use Chinese fallback")
    try expect(english.textValue("正常") == "Normal", "English resources must translate shared status copy")
    try expect(chinese.textValue("正常") == "正常", "Chinese resources must preserve Chinese shared status copy")
    try expect(
        english.text("sidebar.section.usage") == "Usage"
            && english.text("sidebar.section.summary") == "Summary"
            && AppFeature.overview.title(localization: english) == "Overview"
            && AppFeature.dashboardSummary.title(localization: english) == "Summary"
            && AppFeature.dashboardSummary.title(localization: chinese) == "汇总"
            && AppFeature.settings.title(localization: chinese) == "设置",
        "sidebar and feature titles must use the explicit language resource")
    try expect(
        ProductCopy.status("healthy", localization: english) == "Normal",
        "ProductCopy must render status values in the requested language")
    try expect(
        ProductCopy.settingOption("stable", localization: english) == "Stable"
            && ProductCopy.settingOption("quota_week", localization: english) == "Quota week"
            && ProductCopy.settingOption("stable", localization: chinese) == "稳定版"
            && ProductCopy.settingOption("quota_week", localization: chinese) == "周额度",
        "settings options must follow the explicitly selected language"
    )
    try expect(
        StatusBarStyle.gaugeSummary.title(localization: english) == "Gauge arc"
            && StatusBarStyle.gaugeSummary.title(localization: chinese) == "仪表弧",
        "status-bar style options must follow the explicitly selected language"
    )
    try expect(
        ProductCopy.duration(milliseconds: 7_200_000, localization: english) == "2 hours",
        "ProductCopy must format durations using the requested language")
    try expect(
        ProductCopy.duration(milliseconds: 3_600_000, localization: english) == "1 hour",
        "English duration formatting must preserve singular grammar")
    try expect(
        english.quantity("copy.count.session", count: 1) == "1 session"
            && english.quantity("copy.count.session", count: 2) == "2 sessions",
        "English count formatting must select singular and plural copy")
    try expect(
        english.textValue("输入") == "Input"
            && english.textValue("输出") == "Output"
            && english.textValue("缓存") == "Cache"
            && english.textValue("推理") == "Reasoning",
        "English token breakdown labels must not retain Chinese source copy"
    )
    try expect(
        TokenQuantityFormatter.compactString(23_000_000, localization: english) == "23M",
        "token compact formatting must use English K/M/B magnitude units")
    try expect(
        TokenQuantityFormatter.stringWithUnit(1, localization: english) == "1 token"
            && TokenQuantityFormatter.stringWithUnit(2, localization: english) == "2 tokens"
            && TokenQuantityFormatter.stringWithUnit(
                23_000_000, compact: true, localization: english
            ) == "23M tokens",
        "English Token copy must preserve singular, plural, and compact units")
    try expect(
        english.format("token.breakdown.cached", "1.2K") == "Cached 1.2K",
        "English token breakdown templates must resolve from the resource bundle")
    try expect(
        english.format("当前可用 %@", "1") == "1 currently available"
            && chinese.format("当前可用 %@", "1") == "当前可用 1",
        "reset-credit inventory summaries must preserve locale-specific word order"
    )
    try expect(
        chinese.format("token.breakdown.cachedReasoning", "1", "2") == "缓存 1 · 推理 2",
        "Chinese token breakdown templates must preserve the Chinese resource")
    try expect(
        english.format("activity.heatmap.cell", "Monday", 9) == "Monday 9:00",
        "English accessibility templates must format hour labels")
    try expect(
        english.textValue("周一") == "Mon"
            && english.textValue("周日") == "Sun"
            && chinese.textValue("周一") == "周一",
        "weekday heatmap labels must fit the compact row header in both languages"
    )
    try expect(
        english.textValue(DateRangePreset.quotaWeek.title) == "Quota week"
            && english.textValue(DateRangePreset.sevenDays.title) == "Last 7 days"
            && chinese.textValue(DateRangePreset.sevenDays.title) == "近 7 天",
        "dynamic overview range values must follow the explicitly selected language"
    )
    try expect(
        english.textValue("Grok Bot") == "Grok Bot"
            && english.textValue("这项额度不适用于当前套餐。")
            == "This quota does not apply to the current plan."
            && english.textValue("这项额度尚未加载。") == "This quota has not loaded yet."
            && chinese.textValue("Grok Bot") == "Grok Bot"
            && chinese.textValue("这项额度不适用于当前套餐。") == "这项额度不适用于当前套餐。",
        "Grok Bot weekly quota copy must stay distinct from the independent Grok client"
    )
    try expect(
        AppViewState(.starting, localization: english) == .loading("Starting core components…"),
        "connection state copy must use the requested language")

    let source = try appSupportSource("AppLocalization.swift")
    let mainLookup = source.range(of: "in: .main")
    let packageLookup = source.range(of: "swiftPMLanguageBundle")
    try expect(
        mainLookup != nil && packageLookup != nil
            && mainLookup!.lowerBound < packageLookup!.lowerBound
            && !source.contains("Bundle.module"),
        "packaged App localization must prefer Bundle.main without linking a local build path")
}

private func testUpdateChannelsMapToSparkleAllowedChannels() throws {
    try expect(
        AppUpdateChannel.stable.sparkleAllowedChannels.isEmpty,
        "stable updates must use Sparkle's default channel"
    )
    try expect(
        AppUpdateChannel.prerelease.sparkleAllowedChannels == ["prerelease"],
        "prerelease updates must opt into prerelease while retaining Sparkle's default channel"
    )
}

private func testUpdateInstallationRequiresCleanClientRestartShutdown() async throws {
    let cleanCore = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let cleanRuntime = AppRuntime(
        supervisor: FakeSupervisor(),
        clientFactory: { _ in cleanCore }
    )
    await cleanRuntime.start()
    let cleanOutcome = await cleanRuntime.shutdown(reason: .updateInstallation)
    try expect(
        AppUpdateInstallPreparation(shutdownOutcome: cleanOutcome) == .ready,
        "an update may replace the bundle only after a clean Helper shutdown"
    )
    let cleanCalls = await cleanCore.recordedCalls()
    try expect(
        cleanCalls.contains("shutdown:client_restart"),
        "update installation must identify the shutdown as a client restart"
    )

    let delayedCore = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await delayedCore.setShutdownDelay(.seconds(60))
    let forcedRuntime = AppRuntime(
        supervisor: FakeSupervisor(),
        shutdownRequestTimeout: .milliseconds(40),
        clientFactory: { _ in delayedCore }
    )
    await forcedRuntime.start()
    let forcedOutcome = await forcedRuntime.shutdown(reason: .updateInstallation)
    try expect(
        AppUpdateInstallPreparation(shutdownOutcome: forcedOutcome) == .blocked(.forced),
        "a forced or uncertain Helper shutdown must block bundle replacement"
    )
}

@MainActor
private final class FakeSparkleUpdaterEngine: SparkleUpdaterEngine {
    var automaticallyChecksForUpdates = false
    var automaticallyDownloadsUpdates = false
    var updateCheckInterval: TimeInterval = 0
    var canCheckForUpdates = true
    private(set) var checkCount = 0
    private(set) var resetCount = 0

    func checkForUpdates() {
        checkCount += 1
    }

    func resetUpdateCycle() {
        resetCount += 1
    }
}

@MainActor
private func testSparkleUpdaterAppliesPolicyAndTracksInstallation() throws {
    let engine = FakeSparkleUpdaterEngine()
    let updater = SparkleAppUpdater(engine: engine)
    let policy = AppUpdatePolicy(
        automaticallyChecks: true,
        automaticallyDownloads: false,
        channel: .prerelease,
        checkIntervalSeconds: 7_200
    )

    updater.apply(policy)
    try expect(engine.automaticallyChecksForUpdates, "Sparkle must inherit automatic checks")
    try expect(!engine.automaticallyDownloadsUpdates, "Sparkle must preserve check-only policy")
    try expect(engine.updateCheckInterval == 7_200, "Sparkle must inherit the check interval")
    try expect(
        updater.allowedChannels == ["prerelease"],
        "Sparkle must receive the configured prerelease channel"
    )
    try expect(engine.resetCount == 1, "a policy change must reset Sparkle's update cycle")

    updater.checkForUpdates()
    try expect(engine.checkCount == 1, "manual checks must be delegated to Sparkle")

    updater.noteUpdateWillInstall()
    try expect(updater.installationInProgress, "Sparkle install intent must be observable")
    updater.noteUpdateDidAbort()
    try expect(!updater.installationInProgress, "an aborted install must clear stale intent")

    updater.noteUpdateWillInstall()
    try expect(
        updater.installationInProgress,
        "a scheduled install must remain observable until Sparkle aborts it"
    )
}

private func testSparkleBundleConfigurationRequiresHTTPSAndEd25519Key() throws {
    let publicKey = Data(repeating: 7, count: 32).base64EncodedString()
    try expect(
        SparkleBundleConfiguration(
            feedURLString: "https://updates.example.com/codex-pulse/appcast.xml",
            publicEDKey: publicKey
        ) != nil,
        "a release bundle must accept an HTTPS appcast and a 32-byte Ed25519 public key"
    )
    try expect(
        SparkleBundleConfiguration(
            feedURLString: "http://updates.example.com/appcast.xml",
            publicEDKey: publicKey
        ) == nil,
        "an insecure appcast URL must not enable the updater"
    )
    try expect(
        SparkleBundleConfiguration(
            feedURLString: "https://user@updates.example.com/appcast.xml",
            publicEDKey: publicKey
        ) == nil,
        "a feed URL containing credentials must not enable the updater"
    )
    try expect(
        SparkleBundleConfiguration(
            feedURLString: "https://updates.example.com/appcast.xml",
            publicEDKey: "not-a-key"
        ) == nil,
        "an invalid Ed25519 public key must not enable the updater"
    )
}

@MainActor
private func testAppModelPublishesConfiguredUpdatePolicyForSparkle() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    var settings = makeSettingsResponse(revision: "revision-1", quotaEnabled: true)
    settings.snapshot.updates.autoCheckEnabled = true
    settings.snapshot.updates.autoDownloadEnabled = true
    settings.snapshot.updates.channel = "prerelease"
    settings.snapshot.updates.checkIntervalSeconds = 7_200
    await core.setSettingsResponses([settings], updateFailure: false)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        observesUpdatePolicy: true
    )

    model.start()
    let expected = AppUpdatePolicy(
        automaticallyChecks: true,
        automaticallyDownloads: true,
        channel: .prerelease,
        checkIntervalSeconds: 7_200
    )
    try await waitUntil("configured Sparkle update policy") {
        await MainActor.run { model.updatePolicy == expected }
    }
    try expect(
        model.updatePolicy == expected,
        "normal startup must publish the Helper-owned update policy for Sparkle")
    _ = await model.shutdown()
}

@MainActor
private func testFeatureGenerationPreventsStaleOverwrite() async throws {
    let suiteName = "CodexPulseAppTests.FeatureGeneration.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("feature generation defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSessionPlans([
        SessionPagePlan(
            delay: .milliseconds(120), response: makeSessionPage(id: "old", title: "old request")),
        SessionPagePlan(delay: .zero, response: makeSessionPage(id: "new", title: "new request")),
    ])
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    let model = AppModel(runtime: runtime, providerDefaults: defaults)
    model.start()
    try await waitUntil("AppModel reaches overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.loadSessions(reset: true)
    try await sleepForTest(.milliseconds(20))
    model.sessionOptions.projectID = "replacement"
    model.sessionFiltersChanged()
    try await waitUntil("replacement feature result") {
        await MainActor.run { model.sessionsState.value?.items.first?.sessionID == "new" }
    }
    try await sleepForTest(.milliseconds(140))
    try expect(
        model.sessionsState.value?.items.first?.sessionID == "new",
        "cancelled old generation overwrote replacement")
    _ = await model.shutdown()
}

@MainActor
private func testAgentProviderScopesAndIndependentPersistence() async throws {
    let usage = FeatureRequestFactory.usage(range: .today, provider: .cursor)
	let pricing = FeatureRequestFactory.pricingCatalog(provider: .cursor)
	let quota = FeatureRequestFactory.quota(provider: .cursor)
	let quotaPace = FeatureRequestFactory.quotaPace(provider: .cursor)
    var options = SessionQueryOptions()
    options.range = .today
    let sessions = FeatureRequestFactory.sessions(options: options, provider: .cursor)
    try expect(
        usage.provider.provider == AgentProvider.cursor.rawValue
			&& pricing.provider.provider == AgentProvider.cursor.rawValue
			&& quota.provider.provider == AgentProvider.cursor.rawValue
			&& quotaPace.provider.provider == AgentProvider.cursor.rawValue
            && sessions.query.provider.provider == AgentProvider.cursor.rawValue,
        "every provider-owned request must carry an explicit Cursor scope"
    )
	let grokUsage = FeatureRequestFactory.usage(range: .today, provider: .grok)
	try expect(
		AgentProvider.allCases.map(\.rawValue) == ["codex", "cursor", "grok", "dsh", "agy", "opencode"]
			&& AgentProvider.grok.title == "Grok"
			&& AgentProvider.agy.title == "Antigravity"
			&& grokUsage.provider.provider == AgentProvider.grok.rawValue,
		"Grok and Antigravity must be explicit independent clients"
	)

    let suiteName = "CodexPulseAppTests.Provider.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("provider defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.cursor.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let runtime = AppRuntime(
        supervisor: FakeSupervisor(),
        clientFactory: { _ in FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses()) }
    )
    let model = AppModel(runtime: runtime, providerDefaults: defaults)
    try expect(
        model.selectedProvider == .cursor
            && model.statusProvider == .codex
			&& model.overviewRange == .quotaMonth,
		"Cursor main-window overview must restore with its monthly quota range while the menu bar stays independent"
    )
    model.selectStatusProvider(.cursor)
    try expect(
        model.selectedProvider == .cursor && model.statusProvider == .cursor,
        "temporarily selecting the menu-bar provider must not mutate the main-window provider"
    )
    model.selectProvider(.codex)
    try expect(
        model.selectedProvider == .codex && model.statusProvider == .cursor,
        "main-window switching must not change the pinned menu-bar provider"
    )
	model.navigate(to: .quotaUsage)
	model.selectProvider(.cursor)
	try expect(
		model.selectedProvider == .cursor && model.selectedFeature == .quotaUsage,
		"provider switching must preserve the supported quota page context"
	)

    defaults.set(AgentProvider.dsh.rawValue, forKey: "CodexPulse.selectedProvider")
    let dshModel = AppModel(runtime: runtime, providerDefaults: defaults)
    try expect(dshModel.selectedProvider == .dsh && dshModel.overviewRange == .sevenDays,
        "DSH launch must restore a supported calendar range")

    defaults.set(AgentProvider.cursor.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.cursor.rawValue, forKey: "CodexPulse.statusProvider")
    let smokeModel = AppModel(
        runtime: AppRuntime(
            supervisor: FakeSupervisor(),
            clientFactory: { _ in FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses()) }
        ),
        providerDefaults: defaults,
        persistsProviderSelection: false
    )
    try expect(
        smokeModel.selectedProvider == .codex && smokeModel.statusProvider == .codex,
        "smoke validation must start from Codex without inheriting user provider preferences"
    )
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    smokeModel.selectProvider(.cursor)
    smokeModel.selectStatusProvider(.cursor)
    try expect(
		defaults.string(forKey: "CodexPulse.selectedProvider") == AgentProvider.codex.rawValue
			&& defaults.string(forKey: "CodexPulse.statusProvider") == AgentProvider.codex.rawValue,
        "smoke-only provider changes must not rewrite user preferences"
    )
}

private func testAppRuntimeLoadsCatalogBeforeOverview() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.start()
    let calls = await core.recordedCalls()
    guard let settings = calls.firstIndex(of: "settings"),
          let usage = calls.firstIndex(of: "usage")
    else {
        throw TestFailure.mismatch("catalog and overview calls were not delivered")
    }
    try expect(settings < usage, "Provider catalog must load before any Overview query")
    _ = await runtime.shutdown()
}

private func testDisabledProvidersSkipOverviewQueries() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [
            makeSettingsResponse(
                revision: "revision-1",
                quotaEnabled: true,
                providers: AgentProvider.allCases.map {
                    makeProviderSnapshot(
                        $0,
                        intent: .disabled,
                        effective: .disabled,
                        reasonCode: "disabled"
                    )
                }
            )
        ],
        updateFailure: false
    )
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.start()
    let calls = await core.recordedCalls()
    try expect(calls.contains("settings"), "startup must still read the provider catalog")
    try expect(!calls.contains("usage"), "all-disabled providers must not issue Overview queries")
    try expect(!calls.contains("quota"), "all-disabled providers must not issue quota queries")
    _ = await runtime.shutdown()
}

@MainActor
private func testAppModelClearsSelectionWhenAllProvidersDisabled() async throws {
    let suiteName = "CodexPulseAppTests.AllDisabled.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("all-disabled defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses(
        [
            makeSettingsResponse(
                revision: "revision-1",
                quotaEnabled: true,
                providers: AgentProvider.allCases.map {
                    makeProviderSnapshot(
                        $0,
                        intent: .disabled,
                        effective: .disabled,
                        reasonCode: "disabled"
                    )
                }
            )
        ],
        updateFailure: false
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("all-disabled catalog applied") {
        await MainActor.run { model.selectedProvider == nil && model.statusProvider == nil }
    }
    try expect(
        model.enabledProviders.isEmpty
            && defaults.object(forKey: "CodexPulse.selectedProvider") == nil
            && defaults.object(forKey: "CodexPulse.statusProvider") == nil,
        "all-disabled providers must clear the active selection and persisted preference"
    )
    _ = await model.shutdown()
}

@MainActor
private func testStatusProviderRejectsLateResponseFromPreviousSelection() async throws {
	let suiteName = "CodexPulseAppTests.StatusRace.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("status race defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults
	)
	model.start()
	try await waitUntil("initial overview before status provider race") {
		await MainActor.run { model.presentation != nil }
	}

	await core.prepareOverviewBarrier()
	model.selectStatusProvider(.cursor)
	try await waitUntil("blocked Cursor status requests") {
		await core.overviewBarrierWaiterCount() >= 1
	}
	model.selectStatusProvider(.codex)
	await core.releaseOverviewBarrier()
	try await sleepForTest(.milliseconds(80))

	try expect(
		model.statusProvider == .codex
			&& model.statusUsageState.value == nil
			&& model.statusInvocationState.value == nil,
		"a late Cursor status response must not repopulate the Codex status selection"
	)
	_ = await model.shutdown()
}

@MainActor
private func testPageProviderSwitchDoesNotReloadIndependentCursorStatus() async throws {
	let suiteName = "CodexPulseAppTests.PageStatusIsolation.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("page status isolation defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults
	)
	model.start()
	try await waitUntil("initial Codex overview before independent status load") {
		await MainActor.run { model.presentation?.provider == .codex }
	}
	model.selectStatusProvider(.cursor)
	try await waitUntil("independent Cursor status load") {
		await MainActor.run {
			model.statusUsageState.value != nil
		}
	}

	model.selectProvider(.cursor)
	try await waitUntil("Cursor page after independent status load") {
		await MainActor.run { model.presentation?.provider == .cursor }
	}
	try await sleepForTest(.milliseconds(40))
	let cursorTodayRequests = await core.recordedUsageRequests().filter { request in
		guard request.provider.provider == AgentProvider.cursor.rawValue,
			request.hasExactRange
		else { return false }
		let span = request.exactRange.endAtMs - request.exactRange.startAtMs
		return span > 0 && span < 2 * 86_400_000
	}
	try expect(
		cursorTodayRequests.count == 2,
		"page switching must issue its own today request without reloading the completed status snapshot"
	)
	_ = await model.shutdown()
}

@MainActor
private func testCodexStatusRequestsRemainIndependentFromCursorPage() async throws {
	let suiteName = "CodexPulseAppTests.StatusProvider.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("status provider defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.cursor.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults
	)
	model.start()
	try await waitUntil("Cursor page overview") {
		await MainActor.run { model.presentation?.provider == .cursor }
	}
	try await waitUntil("independent Codex status quota request") {
		await core.recordedQuotaRequests().contains {
			$0.provider.provider == AgentProvider.codex.rawValue
		}
	}
	let providers = Set(await core.recordedQuotaRequests().map(\.provider.provider))
	try expect(
		providers == Set([AgentProvider.codex.rawValue, AgentProvider.cursor.rawValue]),
		"Cursor page and Codex status must each issue an explicitly scoped quota request"
	)
	_ = await model.shutdown()
}

@MainActor
private func testProviderSwitchDiscardsInFlightOverview() async throws {
    let suiteName = "CodexPulseAppTests.ProviderSwitch.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("provider switch defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("initial Codex provider overview") {
        await MainActor.run { model.presentation?.provider == .codex }
    }
    await core.setOverviewDelay(.milliseconds(120))
    model.selectProvider(.cursor)
    try await sleepForTest(.milliseconds(15))
    model.selectProvider(.codex)
    try await waitUntil("replacement Codex provider overview") {
        await MainActor.run {
            model.selectedProvider == .codex && model.presentation?.provider == .codex
        }
    }
    try await sleepForTest(.milliseconds(160))
    try expect(
        model.selectedProvider == .codex && model.presentation?.provider == .codex,
        "a cancelled Cursor response must not overwrite the restored Codex context"
    )
    _ = await model.shutdown()
}

@MainActor
private func testOpenCodeOnlyStartupReachesReadyWithoutProviderOverview() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses([
        makeSettingsResponse(revision: "opencode-only", quotaEnabled: false,
                             providers: [makeProviderSnapshot(.opencode)]),
    ], updateFailure: false)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: .standard,
        persistsProviderSelection: false
    )
    model.start()
    try await waitUntil("OpenCode-only runtime ready") {
        await MainActor.run { model.state == .readyWithoutProvider }
    }
    let quotaRequests = await core.recordedQuotaRequests()
    try expect(model.selectedProvider == nil && quotaRequests.isEmpty,
               "OpenCode-only startup must not select a provider overview or request quota")
    _ = await model.shutdown()
}

private func testRuntimeCursorSwitchRequestsMonthlyOverviewAndIndependentTodaySummary() async throws {
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
	await runtime.start()
	await runtime.selectProvider(.cursor)

	let cursorUsageRequests = await core.recordedUsageRequests().filter {
		$0.provider.provider == AgentProvider.cursor.rawValue
	}
	try expect(
		cursorUsageRequests.count == 2,
		"Cursor overview must request one selected range and one independent today summary"
	)
	let spans = cursorUsageRequests.map { $0.exactRange.endAtMs - $0.exactRange.startAtMs }
	try expect(
		spans.contains(where: { $0 > 28 * 86_400_000 })
			&& spans.contains(where: { $0 > 0 && $0 < 2 * 86_400_000 }),
		"Cursor provider switch must keep a monthly overview while today remains independently scoped"
	)
	let quotaCalls = await core.recordedCalls().filter { $0 == "quota" }
	let paceCalls = await core.recordedCalls().filter { $0 == "quota-pace" }
	try expect(
		quotaCalls.count >= 2 && paceCalls.count >= 2,
		"Cursor provider switch must load both official quota windows and monthly pace"
	)
	_ = await runtime.shutdown()
}

@MainActor
private func testGrokProviderDoesNotExposeOrRequestInvocationStatistics() async throws {
	let suiteName = "CodexPulseAppTests.GrokInvocationStatistics.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("Grok invocation statistics defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults
	)

	model.start()
	try await waitUntil("initial Codex overview before Grok invocation removal") {
		await MainActor.run { model.presentation?.provider == .codex }
	}
	model.navigate(to: .overview)
	model.selectProvider(.grok)
	try await waitUntil("Grok overview without invocation statistics") {
		await MainActor.run { model.presentation?.provider == .grok }
	}
	model.navigate(to: .overview)
	try await sleepForTest(.milliseconds(40))

	let grokInvocationRequests = await core.recordedInvocationRequests().filter {
		$0.provider.provider == AgentProvider.grok.rawValue
	}
	try expect(
		model.selectedFeature == .overview && grokInvocationRequests.isEmpty,
		"Grok must return to its overview and never request invocation statistics"
	)
	_ = await model.shutdown()
}

@MainActor
private func testCursorProviderDoesNotExposeOrRequestInvocationStatistics() async throws {
	let suiteName = "CodexPulseAppTests.CursorInvocationStatistics.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("Cursor invocation statistics defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults
	)

	model.start()
	try await waitUntil("initial Codex overview before Cursor invocation removal") {
		await MainActor.run { model.presentation?.provider == .codex }
	}
	model.navigate(to: .overview)
	model.selectProvider(.cursor)
	try await waitUntil("Cursor overview without invocation statistics") {
		await MainActor.run { model.presentation?.provider == .cursor }
	}
	model.navigate(to: .overview)
	try await sleepForTest(.milliseconds(40))

	let cursorInvocationRequests = await core.recordedInvocationRequests().filter {
		$0.provider.provider == AgentProvider.cursor.rawValue
	}
	try expect(
		model.selectedFeature == .overview && cursorInvocationRequests.isEmpty,
		"Cursor must return to its overview and never request invocation statistics"
	)
	_ = await model.shutdown()
}

private func testDSHOverviewSkipsInvocationQueries() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    await runtime.start()
    await runtime.selectProvider(.dsh)

    let usage = await core.recordedUsageRequests()
    let invocations = await core.recordedInvocationRequests()
    try expect(usage.contains { $0.provider.provider == AgentProvider.dsh.rawValue },
        "DSH overview must still request recorded usage")
    try expect(!invocations.contains { $0.provider.provider == AgentProvider.dsh.rawValue },
        "DSH overview must skip both selected-range and today invocation statistics")
    _ = await runtime.shutdown()
}

private func testCursorStatusOverviewSkipsProjectAndInvocationQueries() async throws {
	let base = makeResponses()
	var quota = base.quota
	var monthly = quota.current.windows[0]
	monthly.windowKind = "monthly"
	monthly.limitID = "cursor.models"
	monthly.windowMinutes = 30 * 24 * 60
	monthly.resetsAtMs = quota.current.evaluatedAtMs + 3_600_000
	quota.current.windows = [monthly]
	let responses = OverviewResponses(
		provider: .cursor,
		usage: base.usage,
		quota: quota,
		quotaPace: base.quotaPace,
		account: base.account,
		sessions: base.sessions,
		projects: base.projects,
		health: base.health,
		tokenActivityUsage: base.tokenActivityUsage,
		invocationUsage: base.invocationUsage,
		weeklyProjects: base.weeklyProjects
	)
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: responses)
	let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
	await runtime.start()
	let invocationBefore = await core.recordedInvocationRequests().count
	let projectsBefore = await core.recordedProjectRequests().count

	_ = try await runtime.statusOverview(provider: .cursor)

	let invocationAfter = await core.recordedInvocationRequests().count
	let projectsAfter = await core.recordedProjectRequests().count
	try expect(
		invocationAfter == invocationBefore && projectsAfter == projectsBefore,
		"Cursor status overview must skip unsupported project and invocation statistics"
	)
	_ = await runtime.shutdown()
}

@MainActor
private func testGrokStatusPeriodChangeLoadsNewOfficialRange() async throws {
    let suite = "CodexPulseAppTests.GrokPeriodSwitch." + UUID().uuidString
    guard let defaults = UserDefaults(suiteName: suite) else { throw TestFailure.mismatch("Grok defaults unavailable") }
    defer { defaults.removePersistentDomain(forName: suite) }
    defaults.set("grok", forKey: "CodexPulse.selectedProvider")
    defaults.set("grok", forKey: "CodexPulse.statusProvider")
    defaults.set(AppFeature.overview.rawValue, forKey: "CodexPulse.selectedFeature")
    let base = makeResponses()
    func grokResponse(windowMinutes: Int64) -> OverviewResponses {
        var quota = base.quota
        var window = quota.current.windows[0]
        window.limitID = "grok.included_credits"
        window.windowKind = windowMinutes == 10080 ? "weekly" : "monthly"
        window.windowMinutes = windowMinutes
        window.resetsAtMs = quota.current.evaluatedAtMs + 3_600_000
        quota.current.windows = [window]
        return OverviewResponses(provider: .grok, usage: base.usage, quota: quota, quotaPace: base.quotaPace,
                                 sessions: base.sessions, projects: base.projects, health: base.health)
    }
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: grokResponse(windowMinutes: 10_080))
    let model = AppModel(runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }), providerDefaults: defaults)
    model.start()
    try await waitUntil("weekly Grok overviews ready") {
        await MainActor.run { model.presentation?.requestedRange == .quotaWeek && model.statusPresentation?.requestedRange == .quotaWeek }
    }
    await core.setResponses(grokResponse(windowMinutes: 43_200))
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "quota_grok")
    try await waitUntil("status switches to the new monthly Grok period independently") {
        await MainActor.run { model.presentation?.requestedRange == .quotaWeek && model.statusPresentation?.requestedRange == .quotaMonth }
    }
    await core.setResponses(grokResponse(windowMinutes: 10_080))
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "quota_grok")
    try await waitUntil("status returns to the current weekly Grok period") {
        await MainActor.run { model.presentation?.requestedRange == .quotaWeek && model.statusPresentation?.requestedRange == .quotaWeek }
    }
    _ = await model.shutdown()
}

private func testGrokStatusOverviewLoadsMonthlyPeriodProjectRanking() async throws {
    let base = makeResponses()
    var quota = base.quota
    let evaluatedAtMS = quota.current.evaluatedAtMs
    let resetAtMS = evaluatedAtMS + 3_600_000
    var monthly = quota.current.windows[0]
    monthly.windowKind = "monthly"
    monthly.limitID = "grok.included_credits"
    monthly.windowMinutes = 30 * 24 * 60
    monthly.resetsAtMs = resetAtMS
    quota.current.windows = [monthly]
    let responses = OverviewResponses(
        provider: .grok,
        usage: base.usage,
        quota: quota,
        quotaPace: base.quotaPace,
        account: base.account,
        sessions: base.sessions,
        projects: base.projects,
        health: base.health,
        tokenActivityUsage: base.tokenActivityUsage,
        invocationUsage: base.invocationUsage,
        weeklyProjects: base.weeklyProjects
    )
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: responses)
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    await runtime.start()

    let overview = try await runtime.statusOverview(provider: .grok)
    let rankingRequests = await core.recordedProjectRequests().filter {
        $0.query.provider.provider == AgentProvider.grok.rawValue
            && $0.query.filters.contains { $0.field == "confidence" }
    }
    let expectedStartAtMS = resetAtMS - monthly.windowMinutes * 60_000
    try expect(
        rankingRequests.count == 1
            && rankingRequests[0].query.exactTimeRange.startAtMs == expectedStartAtMS
            && rankingRequests[0].query.exactTimeRange.endAtMs == evaluatedAtMS,
        "Grok monthly status must query the project ranking over the same official period"
    )
    try expect(
        !OverviewPresentation(overview).weeklyProjectRanking.isEmpty,
        "Grok monthly status must publish the returned period project ranking"
    )
    _ = await runtime.shutdown()
}

@MainActor
private func testStatusProviderReusesTargetCacheWhileRefreshing() async throws {
	let suiteName = "CodexPulseAppTests.StatusProviderCache.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("status provider cache defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults
	)
	model.start()
	try await waitUntil("initial Codex status cache") {
		await MainActor.run { model.statusPresentation?.provider == .codex }
	}
	model.selectStatusProvider(.cursor)
	try await waitUntil("Cursor status cache") {
		await MainActor.run { model.statusPresentation?.provider == .cursor }
	}

	await core.prepareOverviewBarrier()
	model.selectStatusProvider(.codex)
	try await sleepForTest(.milliseconds(40))
	let reusedTargetCache = model.statusPresentation?.provider == .codex
	await core.releaseOverviewBarrier()
	try expect(
		reusedTargetCache,
		"switching status Provider must reuse that Provider's last successful snapshot while refresh is pending"
	)
	_ = await model.shutdown()
}

@MainActor
private func testPageProviderSwitchLoadsSelectedFeatureBeforeOverviewCompletes() async throws {
	let suiteName = "CodexPulseAppTests.PageProviderParallel.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("page provider parallel defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	var cursorPage = makeSessionPage(id: "cursor-page", title: "Cursor page")
	cursorPage.providerContext.effectiveProvider = AgentProvider.cursor.rawValue
	await core.setFeatureSessionPlans([
		SessionPagePlan(delay: .zero, response: makeSessionPage(id: "codex-page", title: "Codex page")),
		SessionPagePlan(delay: .zero, response: cursorPage),
	])
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults
	)
	model.start()
	try await waitUntil("overview before page Provider switch") {
		await MainActor.run { model.presentation?.provider == .codex }
	}
	model.navigate(to: .sessions)
	try await waitUntil("initial Codex Sessions page") {
		await MainActor.run { model.sessionsState.value?.items.first?.sessionID == "codex-page" }
	}

	await core.prepareOverviewBarrier()
	model.selectProvider(.cursor)
	try await sleepForTest(.milliseconds(80))
	let pageLoadedBeforeOverview = model.sessionsState.value?.items.first?.sessionID == "cursor-page"
	await core.releaseOverviewBarrier()
	try expect(
		pageLoadedBeforeOverview,
		"switching Provider on a detail page must load that page without waiting for the full Overview"
	)
	_ = await model.shutdown()
}

@MainActor
private func testMainProviderReusesTargetOverviewWhileRefreshing() async throws {
	let suiteName = "CodexPulseAppTests.MainProviderCache.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("main provider cache defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults
	)
	model.start()
	try await waitUntil("initial Codex Overview cache") {
		await MainActor.run {
			model.presentation?.provider == .codex && model.statusPresentation?.provider == .codex
		}
	}
	model.selectProvider(.cursor)
	try await waitUntil("Cursor Overview cache") {
		await MainActor.run { model.presentation?.provider == .cursor }
	}

	await core.prepareOverviewBarrier()
	model.selectProvider(.codex)
	try await sleepForTest(.milliseconds(40))
	let reusedTargetCache = model.presentation?.provider == .codex
	await core.releaseOverviewBarrier()
	try expect(
		reusedTargetCache,
		"switching main Provider must reuse that Provider's last successful Overview while refresh is pending"
	)
	_ = await model.shutdown()
}

@MainActor
private func testLateCursorGrokBotQuotaDoesNotOverwriteSwitchedProvider() async throws {
	let suiteName = "CodexPulseAppTests.LateGrokBot.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("late Grok Bot defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	await core.setCursorQuota(makeCursorMixedQuotaResponse())
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults
	)
	model.start()
	try await waitUntil("initial Codex overview before Cursor Grok Bot") {
		await MainActor.run {
			model.presentation?.provider == .codex
				&& model.presentation?.quotaWindows.contains(where: { $0.limitID == "cursor.grok_bot" }) != true
		}
	}
	model.selectProvider(.cursor)
	try await waitUntil("Cursor overview includes Grok Bot") {
		await MainActor.run {
			model.presentation?.provider == .cursor
				&& model.presentation?.quotaWindows.contains(where: { $0.limitID == "cursor.grok_bot" }) == true
		}
	}
	model.navigate(to: .quotaUsage)
	try await waitUntil("Cursor quota page includes Grok Bot") {
		await MainActor.run {
			model.quotaState.value?.current.windows.contains(where: { $0.limitID == "cursor.grok_bot" }) == true
		}
	}
	await core.setCursorQuotaDelay(.milliseconds(250))
	model.loadQuota()
	try await sleepForTest(.milliseconds(40))
	model.selectProvider(.codex)
	try await waitUntil("Codex overview after leaving Cursor") {
		await MainActor.run { model.presentation?.provider == .codex }
	}
	try await sleepForTest(.milliseconds(300))
	try expect(
		model.presentation?.quotaWindows.contains(where: { $0.limitID == "cursor.grok_bot" }) != true,
		"a late Cursor Grok Bot quota must not overwrite the switched Codex overview"
	)
	try expect(
		model.quotaState.value?.current.windows.contains(where: { $0.limitID == "cursor.grok_bot" }) != true,
		"a late Cursor Grok Bot quota must not overwrite the switched Codex quota page"
	)
	_ = await model.shutdown()
}

private func testRequestFactoryAndPresentation() throws {
    let now = Date(timeIntervalSince1970: 1_753_056_000)
    let requests = OverviewRequestSet.make(now: now)
    try expect(requests.sessions.query.page.limit == 5, "overview sessions must stay bounded")
    try expect(
        requests.quota.evaluatedAtMs == Int64(now.timeIntervalSince1970 * 1_000), "quota clock")

    let presentation = OverviewPresentation(makeResponses(partial: true))
    try expect(presentation.isPartial, "partial response meta must remain partial")
    try expect(
        presentation.trend.first?.startAtMS == 1_753_046_400_000,
        "trend presentation must preserve its actual bucket time")
    try expect(
        presentation.projects.first?.id == "project-test",
        "overview must preserve the project detail key")
    try expect(
        presentation.otherProjectTokens == .known(40, unit: "tokens"),
        "overview must expose the remainder outside the top projects")

    var unclassifiedProject = Codexpulse_Core_V1_ProjectItem()
    unclassifiedProject.dimensionKey = "unknown|unknown|missing|missing"
    try expect(
        ProjectPresentation(unclassifiedProject).title == "其他",
        "scratch and unclassified usage must use the product-facing Other label")

    let base = makeResponses()
    var unavailableProjects = base.projects
    unavailableProjects.meta.status = "unavailable"
    let degraded = OverviewPresentation(OverviewResponses(
        usage: base.usage,
        quota: base.quota,
        sessions: base.sessions,
        projects: unavailableProjects,
        health: base.health
    ))
    try expect(!degraded.projectsAvailable, "project query failure must not look like empty data")
    try expect(
        presentation.notices.first?.code == "index_incomplete", "stable issue must survive mapping")
    try expect(presentation.quotaWindows[0].remainingPercent == 0, "real zero remaining must survive")
    try expect(
        presentation.quotaWindows[1].remainingPercent == nil, "unknown quota must not become zero")
    try expect(
        presentation.quotaWindows[0].resetRemainingMS == 3_600_000, "quota reset countdown must survive"
    )
    try expect(presentation.resetCredits.availableCount == 1, "reset credit summary must survive")
    try expect(
        presentation.resetCredits.items.first?.remainingMS == 3_600_000,
        "reset credit detail must survive")
    try expect(
        presentation.usageRangeLabel == "自 7月14日 · 按天",
        "usage range label must show the daily weekly start")
    try expect(presentation.sessions.first?.project == "Codex Pulse", "session project must survive")
    try expect(
        presentation.sessions.first?.estimatedCost == .known(1_250_000, unit: "usd_micros"),
        "session cost must survive"
    )
    try expect(presentation.totalTokens == .known(0, unit: "tokens"), "real zero token total")
    try expect(
        presentation.estimatedCost == .unknown(reason: "pricing_missing", unit: "usd_micros"),
        "unknown cost must keep reason"
    )

	var cursorUsage = base.usage
	cursorUsage.providerContext = makeProviderContext(.cursor)
	cursorUsage.reportedUsdMicros.value = 1_500_000
	cursorUsage.reportedUsdMicros.unit = "usd_micros"
	cursorUsage.reportedCostSource = "cursor.dashboard"
	cursorUsage.dataAsOfMs.value = 1_753_056_000_000
	cursorUsage.dataAsOfMs.unit = "milliseconds"
	let cursorPresentation = OverviewPresentation(OverviewResponses(
		provider: .cursor,
		usage: cursorUsage,
		quota: base.quota,
		sessions: base.sessions,
		projects: base.projects,
		health: base.health
	))
	try expect(
		cursorPresentation.reportedCost == .known(1_500_000, unit: "usd_micros")
			&& cursorPresentation.reportedCostSource == "cursor.dashboard"
			&& cursorPresentation.dataAsOfMS == 1_753_056_000_000,
		"Cursor reported cost and last-known timestamp must remain separate from estimated cost"
	)
    if case .partial = AppViewState(.normal(makeResponses(partial: true))) {
        // Expected: state mapper refuses to present partial data as fully normal.
    } else {
        throw TestFailure.mismatch(
            "normal runtime response with partial meta was presented as complete")
    }
}

private func testCursorOverviewSummarySeparatesTodayFromSelectedRange() throws {
    var rangeUsage = Codexpulse_Core_V1_UsageCostResponse()
    rangeUsage.meta = completeMeta()
    rangeUsage.providerContext = makeProviderContext(.cursor)
	var dashboardCoverage = Codexpulse_Core_V1_ProviderCoverage()
	dashboardCoverage.capability = "exact_token_usage"
	dashboardCoverage.state = "available"
	dashboardCoverage.source = "cursor.dashboard"
	dashboardCoverage.reason = "reported_usage"
	rangeUsage.providerContext.coverage = [dashboardCoverage]
    rangeUsage.totals.turnCount.value = 18
    rangeUsage.totals.turnCount.unit = "count"
    rangeUsage.totals.totalTokens.value = 1_200_000
    rangeUsage.totals.totalTokens.unit = "tokens"
    rangeUsage.totals.lastActivityAtMs.value = 1_786_778_340_000
    rangeUsage.totals.lastActivityAtMs.unit = "unix_ms"
    rangeUsage.reportedUsdMicros.value = 420_000
    rangeUsage.reportedUsdMicros.unit = "usd_micros"
	rangeUsage.totals.estimatedUsdMicros.value = 900_000
	rangeUsage.totals.estimatedUsdMicros.unit = "usd_micros"
	var cursorModelsPool = Codexpulse_Core_V1_CursorUsagePoolSummary()
	cursorModelsPool.poolID = "cursor.models"
	cursorModelsPool.totals.totalTokens.value = 320_000_000
	cursorModelsPool.totals.totalTokens.unit = "tokens"
	cursorModelsPool.reportedUsdMicros.value = 120_000
	cursorModelsPool.reportedUsdMicros.unit = "usd_micros"
	var otherModelsPool = Codexpulse_Core_V1_CursorUsagePoolSummary()
	otherModelsPool.poolID = "cursor.other_models"
	otherModelsPool.totals.totalTokens.value = 530_000_000
	otherModelsPool.totals.totalTokens.unit = "tokens"
	otherModelsPool.reportedUsdMicros.value = 300_000
	otherModelsPool.reportedUsdMicros.unit = "usd_micros"
	otherModelsPool.cursorTokenFeeUsdMicros.value = 10_000
	otherModelsPool.cursorTokenFeeUsdMicros.unit = "usd_micros"
	var unclassifiedPool = Codexpulse_Core_V1_CursorUsagePoolSummary()
	unclassifiedPool.poolID = "cursor.unknown"
	unclassifiedPool.totals.totalTokens.value = 5_000_000
	unclassifiedPool.totals.totalTokens.unit = "tokens"
	rangeUsage.cursorUsagePools = [cursorModelsPool, otherModelsPool, unclassifiedPool]
    rangeUsage.dataAsOfMs.value = 1_786_778_400_000
    rangeUsage.dataAsOfMs.unit = "unix_ms"
    rangeUsage.cursorBilling.totalSpendUsdMicros.value = 2_500_000
    rangeUsage.cursorBilling.totalSpendUsdMicros.unit = "usd_micros"
	rangeUsage.cursorBilling.limitUsdMicros.value = 5_000_000
	rangeUsage.cursorBilling.limitUsdMicros.unit = "usd_micros"
    var lowerModel = Codexpulse_Core_V1_UsageModelItem()
    lowerModel.dimensionKey = "model-low"
    lowerModel.model.displayName = "Model Low"
    lowerModel.totals.totalTokens.value = 100
    lowerModel.totals.totalTokens.unit = "tokens"
    var higherModel = Codexpulse_Core_V1_UsageModelItem()
    higherModel.dimensionKey = "model-high"
    higherModel.model.displayName = "Model High"
    higherModel.totals.totalTokens.value = 900
    higherModel.totals.totalTokens.unit = "tokens"
    rangeUsage.models = [lowerModel, higherModel]

    var todayUsage = Codexpulse_Core_V1_UsageCostResponse()
	todayUsage.meta.status = "partial"
    todayUsage.providerContext = makeProviderContext(.cursor)
    todayUsage.totals.turnCount.value = 0
    todayUsage.totals.turnCount.unit = "count"
    todayUsage.totals.totalTokens.value = 0
    todayUsage.totals.totalTokens.unit = "tokens"
    todayUsage.reportedUsdMicros.value = 0
    todayUsage.reportedUsdMicros.unit = "usd_micros"

    var rangeInvocation = Codexpulse_Core_V1_InvocationUsageResponse()
    rangeInvocation.meta = completeMeta()
    rangeInvocation.providerContext = makeProviderContext(.cursor)
    rangeInvocation.totals.toolCallCount.value = 32
    rangeInvocation.totals.toolCallCount.unit = "count"
    rangeInvocation.totals.aiEditCount.value = 11
    rangeInvocation.totals.aiEditCount.unit = "count"
    var todayInvocation = Codexpulse_Core_V1_InvocationUsageResponse()
    todayInvocation.meta = completeMeta()
    todayInvocation.providerContext = makeProviderContext(.cursor)
    todayInvocation.totals.toolCallCount.value = 0
    todayInvocation.totals.toolCallCount.unit = "count"
    todayInvocation.totals.aiEditCount.value = 0
    todayInvocation.totals.aiEditCount.unit = "count"

    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "Asia/Shanghai")!
    let range = OverviewRequestSet.resolveRange(
        .sevenDays,
        quota: .init(),
        now: Date(timeIntervalSince1970: 1_786_780_800),
        calendar: calendar
    )
    let overview = OverviewPresentation(OverviewResponses(
        provider: .cursor,
        usage: rangeUsage,
        quota: .init(),
        sessions: .init(),
        projects: .init(),
        health: .init(),
        rangeResolution: range,
        todayUsage: todayUsage,
        invocationUsage: rangeInvocation,
        todayInvocationUsage: todayInvocation
    ))
    let summary = CursorOverviewSummaryPresentation(overview)

    try expect(
        summary.todayRequestCount == .known(0, unit: "count")
            && summary.todayTotalTokens == .known(0, unit: "tokens")
            && summary.todayToolCallCount == .known(0, unit: "count")
            && summary.todayAIEditCount == .known(0, unit: "count"),
        "Cursor Overview top cards must use the independent today responses"
    )
    try expect(
        summary.rangeRequestCount == .known(18, unit: "count")
            && summary.rangeTotalTokens == .known(1_200_000, unit: "tokens")
            && summary.selectedRange == .sevenDays,
        "Cursor Overview body must retain the selected seven-day range"
    )
    try expect(
        summary.recentActivityAtMS == 1_786_778_340_000
			&& summary.showsRecentActivityFallback
			&& !summary.usesLastKnownTodayData,
		"an empty partial today backed by an available Dashboard must explain recent activity without claiming that synchronization failed"
    )
    try expect(
        summary.billing?.totalSpend == .known(2_500_000, unit: "usd_micros")
            && summary.models.map(\.title) == ["Model High", "Model Low"],
        "Cursor Overview must preserve billing and rank model usage from the selected range"
    )
	try expect(
		summary.rangePrimaryCost == .known(420_000, unit: "usd_micros")
			&& summary.rangeCostBasis == .reported,
		"Cursor Overview must prefer Dashboard reported cost without treating spending as quota progress"
	)
	try expect(
		summary.cursorModelsCost == .known(120_000, unit: "usd_micros")
			&& summary.otherModelsCost == .known(300_000, unit: "usd_micros")
			&& summary.cursorModelsTokens == .known(320_000_000, unit: "tokens")
			&& summary.otherModelsTokens == .known(530_000_000, unit: "tokens")
			&& summary.unclassifiedTokens == .known(5_000_000, unit: "tokens"),
		"Cursor Overview must expose separate Cursor Models and Other Models costs and tokens"
	)

	todayUsage.totals.turnCount.value = 1
	todayUsage.totals.totalTokens.value = 162_000
	let activeTodayOverview = OverviewPresentation(OverviewResponses(
		provider: .cursor,
		usage: rangeUsage,
		quota: .init(),
		sessions: .init(),
		projects: .init(),
		health: .init(),
		rangeResolution: range,
		todayUsage: todayUsage,
		invocationUsage: rangeInvocation,
		todayInvocationUsage: todayInvocation
	))
	let activeTodaySummary = CursorOverviewSummaryPresentation(activeTodayOverview)
	try expect(
		!activeTodaySummary.showsRecentActivityFallback,
		"known non-zero today usage must not be contradicted by an empty-activity fallback notice"
	)
}

private func testResetCreditsInventoryStateSeparatesUnknownFromKnownEmpty() throws {
    let unknown = ResetCreditsPresentation(Codexpulse_Core_V1_CurrentResetCredits())
    try expect(
        unknown.inventoryState == .unknown,
        "missing reset-credit inventory must remain unknown"
    )

    var emptyCredits = Codexpulse_Core_V1_CurrentResetCredits()
    emptyCredits.availableCount = 0
    let empty = ResetCreditsPresentation(emptyCredits)
    try expect(
        empty.inventoryState == .empty,
        "explicit zero reset-credit inventory must remain known empty"
    )

    var availableCredits = Codexpulse_Core_V1_CurrentResetCredits()
    availableCredits.availableCount = 1
    var item = Codexpulse_Core_V1_CurrentResetCreditItem()
    item.status = "available"
    availableCredits.items = [item]
    let available = ResetCreditsPresentation(availableCredits)
    try expect(
        available.inventoryState == .available,
        "non-empty reset-credit inventory must remain available"
    )
}

private func testResetCreditsDetailUsesInventoryState() throws {
    let source = try mainWindowSource("StatusItemController.swift")
    try expect(
        source.contains("switch credits.inventoryState")
            && source.contains("case .unknown:")
            && source.contains("Text(\"重置次数暂时无法获取。\")")
            && source.contains("case .empty:")
            && source.contains("Text(\"当前没有可用重置次数\")"),
        "reset-credit detail must distinguish unknown inventory from known empty inventory"
    )
}

private func testTokenActivityRequestUsesAnIndependentRollingYear() throws {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "Asia/Shanghai")!
    let now = Date(timeIntervalSince1970: 1_785_137_400)

    let request = OverviewRequestSet.tokenActivityRequest(now: now, calendar: calendar)

    try expect(request.granularity == "day", "Token activity must request daily buckets")
    try expect(request.hasExactRange, "Token activity must use one exact rolling-year range")
    try expect(
        request.exactRange.startAtMs == 1_753_632_000_000,
        "Token activity must include 365 local calendar days including today")
    try expect(
        request.exactRange.endAtMs == 1_785_137_400_000,
        "Token activity must end at its own evaluation time")
    try expect(
        request.exactRange.timeZone == "Asia/Shanghai",
        "Token activity must preserve the reporting timezone")
    try expect(
        !request.includeActivityDistribution,
        "the independent annual request must not scan the current-range activity distribution")
    try expect(
        request.tokenTotalsOnly,
        "the annual heatmap request must skip pricing and model breakdowns")
}

private func testOverviewActivityPresentationBuildsTimelineAndCompleteHeatmap() throws {
    let rangeStart: Int64 = 1_753_056_000_000
    let firstStart = rangeStart + 3_600_000
    let secondStart = rangeStart + 7_200_000
    let rangeEnd = rangeStart + 86_400_000
    var response = Codexpulse_Core_V1_UsageCostResponse()
    response.meta = completeMeta()
    response.range.startAtMs = rangeStart
    response.range.endAtMs = rangeEnd
    response.range.timeZone = "UTC"
    response.reportingTimeZone = "UTC"
    response.totals.totalTokens.value = 100
    response.totals.totalTokens.unit = "tokens"
    response.activityDistribution.timelineGranularity = "hour"
    response.activityDistribution.timelineBucketMinutes = 60

    func metrics(tokens: Int64, sessions: Int64) -> Codexpulse_Core_V1_ActivityMetrics {
        var value = Codexpulse_Core_V1_ActivityMetrics()
        value.totalTokens.value = tokens
        value.totalTokens.unit = "tokens"
        value.sessionCount.value = sessions
        value.sessionCount.unit = "count"
        return value
    }
    func timeline(
        start: Int64,
        tokens: Int64,
        sessions: Int64
    ) -> Codexpulse_Core_V1_ActivityTimelinePoint {
        var point = Codexpulse_Core_V1_ActivityTimelinePoint()
        point.startAtMs.value = start
        point.startAtMs.unit = "milliseconds"
        point.endAtMs.value = start + 3_600_000
        point.endAtMs.unit = "milliseconds"
        point.metrics = metrics(tokens: tokens, sessions: sessions)
        return point
    }
    func weekdayHour(
        weekday: Int32,
        hour: Int32,
        tokens: Int64,
        sessions: Int64
    ) -> Codexpulse_Core_V1_ActivityWeekdayHourPoint {
        var point = Codexpulse_Core_V1_ActivityWeekdayHourPoint()
        point.weekday = weekday
        point.hour = hour
        point.metrics = metrics(tokens: tokens, sessions: sessions)
        return point
    }
    response.activityDistribution.timeline = [
        timeline(start: firstStart, tokens: 40, sessions: 2),
        timeline(start: secondStart, tokens: 60, sessions: 1),
    ]
    response.activityDistribution.weekdayHours = [
        weekdayHour(weekday: 1, hour: 1, tokens: 40, sessions: 2),
        weekdayHour(weekday: 1, hour: 2, tokens: 60, sessions: 1),
    ]

    let presentation = OverviewActivityPresentation(response)

    try expect(
        OverviewActivityMetric.allCases.map(\.title) == ["Token 消耗", "会话数量"],
        "activity metric options must use the approved Chinese wording")
    try expect(
        presentation.availability == .available
            && presentation.timelineGranularity == .hour
            && presentation.timelineBucketMinutes == 60
            && presentation.timeline.count == 2,
        "a reconciled activity response must expose its ordered hourly timeline")
    try expect(
        presentation.heatmap.count == 7 * 24,
        "a complete activity response must expose every weekday-hour cell")
    try expect(
        presentation.heatmap.first(where: { $0.weekday == 1 && $0.hour == 1 })?.totalTokens
            == .known(40, unit: "tokens"),
        "an observed weekday-hour cell must preserve Token consumption")
    try expect(
        presentation.heatmap.first(where: { $0.weekday == 7 && $0.hour == 23 })?.sessionCount
            == .known(0, unit: "count"),
        "a missing cell in reconciled facts must be a known zero")
    try expect(
        presentation.timeline.first?.sessionCount == .known(2, unit: "count"),
        "timeline buckets must preserve distinct session counts")
}

private func testOverviewActivityHeatmapRenderPlanPrecomputesOrderedCellIntensity() throws {
    let rangeStart: Int64 = 1_753_056_000_000
    let values: [(weekday: Int32, hour: Int32, tokens: Int64)] = [
        (1, 1, 10),
        (1, 2, 20),
        (1, 3, 40),
        (1, 4, 80),
    ]
    var response = Codexpulse_Core_V1_UsageCostResponse()
    response.meta = completeMeta()
    response.range.startAtMs = rangeStart
    response.range.endAtMs = rangeStart + 86_400_000
    response.range.timeZone = "UTC"
    response.reportingTimeZone = "UTC"
    response.totals.totalTokens.value = 150
    response.totals.totalTokens.unit = "tokens"
    response.activityDistribution.timelineGranularity = "hour"
    response.activityDistribution.timelineBucketMinutes = 60
    response.activityDistribution.timeline = values.enumerated().map { index, value in
        var point = Codexpulse_Core_V1_ActivityTimelinePoint()
        point.startAtMs.value = rangeStart + Int64(index) * 3_600_000
        point.startAtMs.unit = "milliseconds"
        point.endAtMs.value = point.startAtMs.value + 3_600_000
        point.endAtMs.unit = "milliseconds"
        point.metrics.totalTokens.value = value.tokens
        point.metrics.totalTokens.unit = "tokens"
        point.metrics.sessionCount.value = 1
        point.metrics.sessionCount.unit = "count"
        return point
    }
    response.activityDistribution.weekdayHours = values.map { value in
        var point = Codexpulse_Core_V1_ActivityWeekdayHourPoint()
        point.weekday = value.weekday
        point.hour = value.hour
        point.metrics.totalTokens.value = value.tokens
        point.metrics.totalTokens.unit = "tokens"
        point.metrics.sessionCount.value = 1
        point.metrics.sessionCount.unit = "count"
        return point
    }

    let plan = OverviewActivityHeatmapRenderPlan(
        cells: OverviewActivityPresentation(response).heatmap,
        metric: .tokenConsumption
    )

    try expect(
        plan.rows.map(\.weekday) == Array(1...7)
            && plan.rows.allSatisfy { $0.cells.count == 24 },
        "the render plan must group the complete heatmap into seven ordered 24-hour rows"
    )
    let intensities = Dictionary(uniqueKeysWithValues: plan.rows.flatMap(\.cells).map {
        ($0.id, $0.intensity)
    })
    try expect(
        intensities["1-0"] == TokenActivityIntensity.none
            && intensities["1-1"] == .low
            && intensities["1-2"] == .medium
            && intensities["1-3"] == .high
            && intensities["1-4"] == .veryHigh,
        "the render plan must precompute zero and four relative intensity levels once per metric"
    )
}

private func testOverviewActivityAxisTicksKeepDateOnlyAtDayBoundaries() throws {
    let hour: Int64 = 3_600_000
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "Asia/Shanghai")!
    let dayOne = Int64(calendar.date(
        from: DateComponents(year: 2026, month: 7, day: 26)
    )!.timeIntervalSince1970 * 1_000)
    let starts = [0, 6, 12, 18, 24, 30, 36, 42].map { dayOne + Int64($0) * hour }
    let points = starts.map { start in
        OverviewActivityTimelinePoint(
            id: start,
            startAtMS: start,
            endAtMS: start + hour,
            totalTokens: .known(1, unit: "tokens"),
            sessionCount: .known(1, unit: "count")
        )
    }

    let ticks = OverviewActivityTimelineResolver.axisTicks(
        points: points,
        granularity: .hour,
        timeZoneID: "Asia/Shanghai",
        maximumCount: 8
    )

    try expect(
        ticks.map(\.label) == [
            "7月26日\n0时", "6时", "12时", "18时",
            "7月27日\n0时", "6时", "12时", "18时",
        ],
        "hourly activity axis must stack the date at each local day boundary")
}

private func testOverviewActivityAxisTicksUseElapsedTimeAcrossSparseClusters() throws {
    let hour: Int64 = 3_600_000
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "Asia/Shanghai")!
    let rangeStart = Int64(calendar.date(
        from: DateComponents(year: 2026, month: 7, day: 29, hour: 14)
    )!.timeIntervalSince1970 * 1_000)
    let activeHourOffsets = [
        0, 1, 2, 3, 4,
        9, 10,
        18, 19, 20, 21, 22, 23, 24,
    ]
    let points = activeHourOffsets.map { offset in
        let start = rangeStart + Int64(offset) * hour
        return OverviewActivityTimelinePoint(
            id: start,
            startAtMS: start,
            endAtMS: start + hour,
            totalTokens: .known(1, unit: "tokens"),
            sessionCount: .known(1, unit: "count")
        )
    }

    let ticks = OverviewActivityTimelineResolver.axisTicks(
        points: points,
        granularity: .hour,
        timeZoneID: "Asia/Shanghai"
    )

    try expect(
        ticks.map(\.label) == [
            "7月29日\n14时", "18时", "22时",
            "7月30日\n2时", "6时", "10时", "14时",
        ],
        "hourly activity axis must distribute ticks by elapsed time instead of sparse point indexes"
    )
    try expect(
        ticks.map { Int64($0.date.timeIntervalSince1970 * 1_000) }
            == [0, 4, 8, 12, 16, 20, 24].map { rangeStart + Int64($0) * hour },
        "hourly activity axis must keep a uniform temporal gap across empty buckets"
    )
}

private func testOverviewActivityAxisTicksStayInsidePartialHourDomain() throws {
    let minute: Int64 = 60_000
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "Asia/Shanghai")!
    let rangeStart = Int64(calendar.date(
        from: DateComponents(year: 2026, month: 7, day: 29, hour: 14, minute: 30)
    )!.timeIntervalSince1970 * 1_000)
    let lastStart = rangeStart + 270 * minute
    let points = [
        OverviewActivityTimelinePoint(
            id: rangeStart,
            startAtMS: rangeStart,
            endAtMS: rangeStart + 30 * minute,
            totalTokens: .known(1, unit: "tokens"),
            sessionCount: .known(1, unit: "count")
        ),
        OverviewActivityTimelinePoint(
            id: lastStart,
            startAtMS: lastStart,
            endAtMS: lastStart + 60 * minute,
            totalTokens: .known(1, unit: "tokens"),
            sessionCount: .known(1, unit: "count")
        ),
    ]

    let ticks = OverviewActivityTimelineResolver.axisTicks(
        points: points,
        granularity: .hour,
        timeZoneID: "Asia/Shanghai"
    )
    let timestamps = ticks.map { Int64($0.date.timeIntervalSince1970 * 1_000) }

    try expect(
        timestamps.first == rangeStart && timestamps.last == lastStart,
        "hourly activity axis must preserve exact partial-range boundaries"
    )
    try expect(
        timestamps.allSatisfy { $0 >= rangeStart && $0 <= lastStart },
        "hourly activity axis must not round a tick outside its plotted time domain"
    )
}

private func testOverviewActivityAxisTicksDeduplicateRoundedPartialHours() throws {
    let minute: Int64 = 60_000
    let rangeStart: Int64 = 1_753_800_600_000
    let lastStart = rangeStart + 126 * minute
    let points = [
        OverviewActivityTimelinePoint(
            id: rangeStart,
            startAtMS: rangeStart,
            endAtMS: rangeStart + 30 * minute,
            totalTokens: .known(1, unit: "tokens"),
            sessionCount: .known(1, unit: "count")
        ),
        OverviewActivityTimelinePoint(
            id: lastStart,
            startAtMS: lastStart,
            endAtMS: lastStart + 60 * minute,
            totalTokens: .known(1, unit: "tokens"),
            sessionCount: .known(1, unit: "count")
        ),
    ]

    let ticks = OverviewActivityTimelineResolver.axisTicks(
        points: points,
        granularity: .hour,
        timeZoneID: "Asia/Shanghai"
    )
    let timestamps = ticks.map { Int64($0.date.timeIntervalSince1970 * 1_000) }

    try expect(
        Set(timestamps).count == timestamps.count,
        "hourly activity axis must not emit duplicate marks after snapping partial buckets"
    )
}

private func testOverviewActivityTimelineResolverSelectsContainingBucketThenNearest() throws {
    let hour: Int64 = 3_600_000
    let start: Int64 = 1_753_488_000_000
    let points = [0, 1, 2].map { offset in
        let bucketStart = start + Int64(offset) * hour
        return OverviewActivityTimelinePoint(
            id: bucketStart,
            startAtMS: bucketStart,
            endAtMS: bucketStart + hour,
            totalTokens: .known(Int64(offset + 1), unit: "tokens"),
            sessionCount: .known(1, unit: "count")
        )
    }

    let insideSecond = Date(
        timeIntervalSince1970: Double(start + hour + 15 * 60_000) / 1_000
    )
    let afterLast = Date(timeIntervalSince1970: Double(start + 4 * hour) / 1_000)

    try expect(
        OverviewActivityTimelineResolver.nearest(to: insideSecond, in: points)?.id
            == start + hour,
        "hovering anywhere inside an activity bucket must select that bucket")
    try expect(
        OverviewActivityTimelineResolver.nearest(to: afterLast, in: points)?.id
            == start + 2 * hour,
        "hovering outside the buckets must fall back to the nearest bucket center")
    try expect(
        OverviewActivityTimelineResolver.nearest(to: nil, in: points) == nil,
        "ending chart hover must clear the selected activity bucket")
}

private func testOverviewActivityTimelineResolverInsetsBarsSymmetrically() throws {
    let point = OverviewActivityTimelinePoint(
        id: 0,
        startAtMS: 0,
        endAtMS: 1_000,
        totalTokens: .known(1, unit: "tokens"),
        sessionCount: .known(1, unit: "count")
    )

    let range = OverviewActivityTimelineResolver.visibleRange(for: point)

    try expect(
        range.map {
            abs($0.lowerBound.timeIntervalSince1970 - 0.28) < 0.000_001
                && abs($0.upperBound.timeIntervalSince1970 - 0.72) < 0.000_001
        } == true,
        "activity bars must reserve a stable symmetric gap between adjacent time buckets")
}

private func testTokenActivityPresentationBuildsCalendarAndStreakStatistics() throws {
    var response = makeTokenActivityResponse()
    response.trend = [
        makeTokenActivityPoint(date: "2026-07-22", tokens: 10, turns: 1),
        makeTokenActivityPoint(date: "2026-07-23", tokens: 20, turns: 2),
        makeTokenActivityPoint(date: "2026-07-25", tokens: 40, turns: 4),
        makeTokenActivityPoint(date: "2026-07-26", tokens: 50, turns: 5),
    ]
    response.totals.totalTokens.value = 120
    response.totals.totalTokens.unit = "tokens"

    let presentation = TokenActivityPresentation(
        response,
        now: Date(timeIntervalSince1970: 1_785_137_400)
    )

    try expect(
        presentation.availability == .available,
        "a complete annual response must remain available")
    try expect(
        presentation.days.count == 365
            && presentation.days.first?.dateKey == "2025-07-28"
            && presentation.days.last?.dateKey == "2026-07-27",
        "Token activity must expose exactly 365 ordered local calendar days")
    try expect(
        presentation.days.first(where: { $0.dateKey == "2026-07-24" })?.tokens == 0,
        "a missing day in a complete response must mean known zero activity")
    try expect(
        presentation.totalTokens == 120
            && presentation.peakDailyTokens == 50
            && presentation.activeDays == 4,
        "Token activity statistics must use the complete daily facts")
    try expect(
        presentation.currentStreakDays == 2,
        "an inactive in-progress today must preserve the streak ending yesterday")
    try expect(
        presentation.longestStreakDays == 2,
        "Token activity must find the longest consecutive active-day run")
}

private func testTokenActivityPresentationSummarizesKnownLocalFactsFromPartialResponse() throws {
    var response = makeTokenActivityResponse()
    response.meta.status = "partial"
    response.trend = [makeTokenActivityPoint(date: "2026-07-26", tokens: 50, turns: 5)]
    response.totals.totalTokens.value = 50
    response.totals.totalTokens.unit = "tokens"

    let presentation = TokenActivityPresentation(
        response,
        now: Date(timeIntervalSince1970: 1_785_137_400)
    )

    try expect(
        presentation.availability == .partial,
        "a partial annual response must not look complete")
    try expect(
        presentation.days.first(where: { $0.dateKey == "2026-07-24" })?.tokens == nil,
        "a missing day in a partial response must stay unknown instead of becoming zero")
    try expect(
        presentation.totalTokens == 50
            && presentation.peakDailyTokens == 50
            && presentation.activeDays == 1
            && presentation.currentStreakDays == 1
            && presentation.longestStreakDays == 1,
        "a partial response with reconciled Token facts must summarize the local data it knows")
}

private func testTokenActivityPresentationAnchorsToTheResponseRange() throws {
    var response = makeTokenActivityResponse()
    response.range.endAtMs = 1_767_544_200_000
    response.totals.totalTokens.value = 0
    response.totals.totalTokens.unit = "tokens"

    let presentation = TokenActivityPresentation(response)

    try expect(
        presentation.days.last?.dateKey == "2026-01-05",
        "retained annual data must stay anchored to its response range instead of drifting with wall time")
}

private func testTokenActivityPresentationRejectsFactsOutsideItsVisibleYear() throws {
    var response = makeTokenActivityResponse()
    response.trend = [makeTokenActivityPoint(date: "2025-07-27", tokens: 10, turns: 1)]
    response.totals.totalTokens.value = 10
    response.totals.totalTokens.unit = "tokens"

    let presentation = TokenActivityPresentation(
        response,
        now: Date(timeIntervalSince1970: 1_785_137_400)
    )

    try expect(
        presentation.availability == .partial
            && presentation.totalTokens == nil
            && presentation.activeDays == nil,
        "out-of-range daily facts must not produce complete summary values that the heatmap cannot show")
}

private func testTokenActivityCalendarAlignsWeeksAndMonthLabels() throws {
    var response = makeTokenActivityResponse()
    response.totals.totalTokens.value = 0
    response.totals.totalTokens.unit = "tokens"
    let activity = TokenActivityPresentation(
        response,
        now: Date(timeIntervalSince1970: 1_785_137_400)
    )

    let calendar = TokenActivityCalendarPresentation(activity)

    try expect(calendar.weeks.count == 53, "365 daily cells must align into 53 calendar weeks")
    try expect(
        calendar.weeks.first?.days.first??.day.dateKey == "2025-07-28",
        "the annual calendar must align its first Monday to the first row")
    try expect(
        calendar.weeks.last?.days.first??.day.dateKey == "2026-07-27"
            && calendar.weeks.last?.days.dropFirst().allSatisfy { $0 == nil } == true,
        "the current partial week must end with non-data padding cells")
    try expect(
        calendar.monthLabels.first
            == TokenActivityMonthLabel(id: "2025-08", title: "8月", weekIndex: 0)
            && calendar.monthLabels.last?.title == "7月",
        "month labels must follow visible month boundaries without labeling a partial prior month")

    let englishCalendar = TokenActivityCalendarPresentation(
        activity,
        localization: .englishUS
    )
    try expect(
        englishCalendar.monthLabels.first?.title == "8"
            && englishCalendar.monthLabels.last?.title == "7",
        "month labels must use the explicitly selected App language"
    )
}

private func testTokenActivityCalendarSeparatesUnknownZeroAndRelativeIntensity() throws {
    let thresholds = ActivityIntensityScale.thresholds(for: [10, 20, 40, 80])
    try expect(
        ActivityIntensityScale.intensity(for: nil, thresholds: thresholds) == .unknown
            && ActivityIntensityScale.intensity(for: 0, thresholds: thresholds) == .none
            && ActivityIntensityScale.intensity(for: 10, thresholds: thresholds) == .low
            && ActivityIntensityScale.intensity(for: 20, thresholds: thresholds) == .medium
            && ActivityIntensityScale.intensity(for: 40, thresholds: thresholds) == .high
            && ActivityIntensityScale.intensity(for: 80, thresholds: thresholds) == .veryHigh,
        "shared activity scale must keep unknown, zero, and four non-zero levels distinct")

    var response = makeTokenActivityResponse()
    response.trend = [
        makeTokenActivityPoint(date: "2026-07-22", tokens: 10, turns: 1),
        makeTokenActivityPoint(date: "2026-07-23", tokens: 20, turns: 2),
        makeTokenActivityPoint(date: "2026-07-24", tokens: 40, turns: 4),
        makeTokenActivityPoint(date: "2026-07-25", tokens: 80, turns: 8),
    ]
    response.totals.totalTokens.value = 150
    response.totals.totalTokens.unit = "tokens"
    let complete = TokenActivityCalendarPresentation(TokenActivityPresentation(
        response,
        now: Date(timeIntervalSince1970: 1_785_137_400)
    ))

    let levels = Dictionary(uniqueKeysWithValues: complete.weeks.flatMap(\.days).compactMap {
        $0.map { ($0.day.dateKey, $0.intensity) }
    })
    try expect(
        levels["2026-07-21"] == TokenActivityIntensity.none
            && levels["2026-07-22"] == .low
            && levels["2026-07-23"] == .medium
            && levels["2026-07-24"] == .high
            && levels["2026-07-25"] == .veryHigh,
        "the heatmap must reserve zero for no activity and order four non-zero intensity levels")

    response.meta.status = "partial"
    let partial = TokenActivityCalendarPresentation(TokenActivityPresentation(
        response,
        now: Date(timeIntervalSince1970: 1_785_137_400)
    ))
    let partialLevels = Dictionary(uniqueKeysWithValues: partial.weeks.flatMap(\.days).compactMap {
        $0.map { ($0.day.dateKey, $0.intensity) }
    })
    try expect(
        partialLevels["2026-07-21"] == .unknown
            && partialLevels["2026-07-25"] == .veryHigh,
        "partial heatmaps must distinguish missing unknown days from known activity")
}

private func testTokenActivityCardPresentsFiveBoundedMetricsAndDayDetails() throws {
    var response = makeTokenActivityResponse()
    response.trend = [
        makeTokenActivityPoint(date: "2026-07-22", tokens: 10, turns: 1),
        makeTokenActivityPoint(date: "2026-07-23", tokens: 20, turns: 2),
        makeTokenActivityPoint(date: "2026-07-25", tokens: 40, turns: 4),
        makeTokenActivityPoint(date: "2026-07-26", tokens: 23_032_305, turns: 5),
    ]
    response.totals.totalTokens.value = 23_032_375
    response.totals.totalTokens.unit = "tokens"
    let activity = TokenActivityPresentation(
        response,
        now: Date(timeIntervalSince1970: 1_785_137_400)
    )

    let card = TokenActivityCardPresentation(activity)

    try expect(
        card.title == "Token 活动" && card.scope == "过去 365 天",
        "the annual card must state its independent scope")
    try expect(
        card.metrics.map(\.title) == [
            "近 365 天 Token", "峰值日 Token", "活跃天数", "当前连续天数", "最长连续天数",
        ] && card.metrics.map(\.value) == ["2303.2万", "2303.2万", "4 天", "2 天", "2 天"],
        "the annual card must present the five approved bounded metrics in order")
    guard let peakDay = card.calendar.weeks.flatMap(\.days).compactMap({ $0 }).first(where: {
        $0.day.dateKey == "2026-07-26"
    }) else {
        throw TestFailure.mismatch("annual card omitted a known peak day")
    }
    try expect(
        card.dayDetail(peakDay) == "2026年7月26日 · 2303.2万 Token · 5 轮",
        "a heatmap cell must expose an exact localized hover and accessibility description")

    let englishCard = TokenActivityCardPresentation(activity, localization: .englishUS)
    try expect(
        englishCard.title == "Token activity"
            && englishCard.scope == "Last 365 days"
            && englishCard.metrics.first?.value == "23M",
        "the annual card must rebuild its labels and units in the explicitly selected language"
    )
}

private func testTokenActivityCardLabelsReconciledPartialFactsAsLocalData() throws {
    var response = makeTokenActivityResponse()
    response.meta.status = "partial"
    response.trend = [makeTokenActivityPoint(date: "2026-07-26", tokens: 50, turns: 5)]
    response.totals.totalTokens.value = 50
    response.totals.totalTokens.unit = "tokens"

    let card = TokenActivityCardPresentation(TokenActivityPresentation(
        response,
        now: Date(timeIntervalSince1970: 1_785_137_400)
    ))

    try expect(
        card.notice == "仅统计本机现有数据"
            && card.metrics.map(\.value) == ["50", "50", "1 天", "1 天", "1 天"],
        "reconciled partial facts must show local summary values with an honest scope notice")
}

private func testTokenActivityHoverStateTracksOnlyTheCurrentCell() throws {
    var hover = TokenActivityHoverState()

    hover.update(isHovering: true, dayID: "2026-07-27")
    try expect(
        hover.isHovered(dayID: "2026-07-27"),
        "entering an activity cell must immediately expose its explicit hover state")

    hover.update(isHovering: false, dayID: "2026-07-26")
    try expect(
        hover.isHovered(dayID: "2026-07-27"),
        "leaving a stale cell must not dismiss the currently hovered day")

    hover.update(isHovering: false, dayID: "2026-07-27")
    try expect(
        !hover.isHovered(dayID: "2026-07-27"),
        "leaving the current activity cell must dismiss its hover detail")
}

private func testActivityHeatmapGridLayoutMapsCellsAndRejectsSpacingGaps() throws {
    let layout = ActivityHeatmapGridLayout(
        availableWidth: 105,
        columnCount: 4,
        rowCount: 2,
        horizontalSpacing: 5,
        verticalSpacing: 3,
        minimumCellSize: 6,
        maximumCellSize: 22
    )

    let lastFrame = layout.cellFrame(column: 3, row: 1)
    try expect(
        layout.cellSize == 22
            && layout.contentSize == CGSize(width: 103, height: 47)
            && lastFrame == CGRect(x: 81, y: 25, width: 22, height: 22),
        "the Canvas layout must fit complete rows without stretching cells past their cap"
    )
    try expect(
        layout.position(at: CGPoint(x: 92, y: 36))
            == ActivityHeatmapGridPosition(column: 3, row: 1),
        "the Canvas hit test must resolve a point inside a heatmap cell"
    )
    try expect(
        layout.position(at: CGPoint(x: 24, y: 11)) == nil
            && layout.position(at: CGPoint(x: 104, y: 11)) == nil,
        "the Canvas hit test must reject inter-cell spacing and unused trailing width"
    )
}

private func testActivityHeatmapSelectionMovesWithoutHundredsOfAccessibilityChildren() throws {
    let ids = ["first", "middle", "last"]

    try expect(
        ActivityHeatmapSelectionResolver.move(
            from: nil,
            orderedIDs: ids,
            direction: .increment
        ) == "first"
            && ActivityHeatmapSelectionResolver.move(
                from: nil,
                orderedIDs: ids,
                direction: .decrement
            ) == "last",
        "an adjustable heatmap must enter from the nearest edge"
    )
    try expect(
        ActivityHeatmapSelectionResolver.move(
            from: "middle",
            orderedIDs: ids,
            direction: .increment
        ) == "last"
            && ActivityHeatmapSelectionResolver.move(
                from: "middle",
                orderedIDs: ids,
                direction: .decrement
            ) == "first",
        "an adjustable heatmap must expose every cell in visual order"
    )
    try expect(
        ActivityHeatmapSelectionResolver.move(
            from: "last",
            orderedIDs: ids,
            direction: .increment
        ) == "last",
        "an adjustable heatmap must clamp at its final cell"
    )
}

@MainActor
private func testAppRuntimeLoadsTokenActivityThroughAnIndependentAnnualRequest() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))

    model.start()
    try await waitUntil("annual Token activity overview") {
        await MainActor.run {
            model.presentation?.tokenActivity.availability == .available
        }
    }

    let requests = await core.recordedTokenActivityRequests()
    try expect(requests.count == 1, "overview must issue one independent annual activity request")
    try expect(
        requests[0].granularity == "day"
            && requests[0].tokenTotalsOnly
            && requests[0].exactRange.endAtMs - requests[0].exactRange.startAtMs
                > 300 * 86_400_000,
        "the annual activity request must stay daily and independent of the selected overview range")
    _ = await model.shutdown()
}

@MainActor
private func testAppRuntimeKeepsTokenActivityFailureLocal() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setTokenActivityFailure(true)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))

    model.start()
    try await waitUntil("locally unavailable Token activity") {
        await MainActor.run { model.presentation != nil }
    }

    try expect(
        model.presentation?.tokenActivity.availability == .unavailable,
        "a failed annual activity request must stay unavailable in its own card")
    try expect(
        model.presentation?.usageAvailable == true
            && model.presentation?.quotaAvailable == true
            && model.presentation?.isPartial == false,
        "annual activity failure must not downgrade quota or current-range usage")
    _ = await model.shutdown()
}

@MainActor
private func testAppRuntimeLoadsOverviewInvocationProfileForTheExactContentRange() async throws {
	let suiteName = "CodexPulseAppTests.CodexOverviewInvocation.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("Codex overview invocation defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults
	)

    model.start()
    try await waitUntil("overview invocation profile") {
        await MainActor.run {
            model.presentation?.invocationProfile.availability == .available
        }
    }

    let invocationRequests = await core.recordedInvocationRequests()
    let usageRequests = await core.recordedUsageRequests()
    guard let matchedRequest = invocationRequests.first(where: { invocationRequest in
        usageRequests.contains(where: { usageRequest in
            invocationRequest.range == usageRequest.exactRange
                && invocationRequest.granularity == usageRequest.granularity
        })
    }) else {
        throw TestFailure.mismatch(
            "overview must issue a range-aligned invocation profile request beside current-range usage")
    }
    try expect(
        usageRequests.contains(where: {
            matchedRequest.range == $0.exactRange
                && matchedRequest.granularity == $0.granularity
        }),
        "overview invocation profile must use the exact authoritative content range"
    )
    try expect(
        matchedRequest.sourceClass == "all" && matchedRequest.topLimit == 5,
        "overview invocation profile must stay all-source and bounded to Top 5"
    )
    _ = await model.shutdown()
}

@MainActor
private func testAppRuntimeKeepsOverviewInvocationFailureLocal() async throws {
	let suiteName = "CodexPulseAppTests.CodexOverviewInvocationFailure.\(UUID().uuidString)"
	guard let defaults = UserDefaults(suiteName: suiteName) else {
		throw TestFailure.mismatch("Codex overview invocation failure defaults suite unavailable")
	}
	defer { defaults.removePersistentDomain(forName: suiteName) }
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
	defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
	let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
	await core.setOverviewInvocationFailure(true)
	let model = AppModel(
		runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
		providerDefaults: defaults
	)

    model.start()
    try await waitUntil("locally unavailable overview invocation profile") {
        await MainActor.run { model.presentation != nil }
    }

    try expect(
        model.presentation?.invocationProfile.availability == .unavailable,
        "a failed overview invocation request must stay unavailable in its own card"
    )
    try expect(
        model.presentation?.usageAvailable == true
            && model.presentation?.quotaAvailable == true
            && model.presentation?.isPartial == false,
        "overview invocation failure must not downgrade quota or current-range usage"
    )
    _ = await model.shutdown()
}

private func testOverviewMergesAllOtherProjectUsage() throws {
    let base = makeResponses()
    var projects = base.projects

    var firstOther = Codexpulse_Core_V1_ProjectItem()
    firstOther.dimensionKey = "unknown|unknown|missing|first"
    firstOther.totals.totalTokens.value = 30
    firstOther.totals.totalTokens.unit = "tokens"

    var secondOther = Codexpulse_Core_V1_ProjectItem()
    secondOther.dimensionKey = "unknown|unknown|missing|second"
    secondOther.totals.totalTokens.value = 10
    secondOther.totals.totalTokens.unit = "tokens"

    projects.items.append(contentsOf: [firstOther, secondOther])
    projects.matchedTotals.totalTokens.value = 150

    let presentation = OverviewPresentation(OverviewResponses(
        usage: base.usage,
        quota: base.quota,
        sessions: base.sessions,
        projects: projects,
        health: base.health
    ))

    try expect(
        presentation.projects.filter { $0.title == "其他" }.count == 1,
        "overview must expose exactly one Other row")
    try expect(
        presentation.projects.first(where: { $0.title == "其他" })?.tokens
            == .known(90, unit: "tokens"),
        "explicit unclassified rows and the page remainder must be combined")
    try expect(
        presentation.otherProjectTokens == .known(90, unit: "tokens"),
        "overview must preserve the combined Other total")
    try expect(
        presentation.projects.first?.title == "其他",
        "the merged Other row must participate in Token ranking")
    try expect(
        presentation.weeklyProjectRanking.map(\.title) == ["Codex Pulse"],
        "popover weekly ranking must exclude every merged Other row")
}

private func testOverviewLimitsMergedProjectRowsToFive() throws {
    let base = makeResponses()
    var projects = base.projects
    projects.items = (0..<5).map { index in
        var project = Codexpulse_Core_V1_ProjectItem()
        project.project.id = "project-\(index + 1)"
        project.project.displayName = "Project \(index + 1)"
        project.dimensionKey = "project-\(index + 1)"
        project.totals.totalTokens.value = 100 - Int64(index * 10)
        project.totals.totalTokens.unit = "tokens"
        return project
    }
    projects.matchedTotals.totalTokens.value = 465
    projects.matchedTotals.totalTokens.unit = "tokens"

    let presentation = OverviewPresentation(OverviewResponses(
        usage: base.usage,
        quota: base.quota,
        sessions: base.sessions,
        projects: projects,
        health: base.health
    ))

    try expect(
        presentation.projects.map(\.title)
            == ["Project 1", "Project 2", "Project 3", "Project 4", "其他"],
        "overview must rank the merged Other row and then keep at most five project rows")
    try expect(
        presentation.projects.last?.tokens == .known(65, unit: "tokens"),
        "the visible Other row must preserve the full remainder after the five-project query")
}

private func testOverviewLimitsHighConsumptionSessionsToFive() throws {
    let base = makeResponses()
    var sessions = base.sessions
    sessions.items = (0..<7).map { index in
        var session = Codexpulse_Core_V1_SessionItem()
        session.sessionID = "session-\(index + 1)"
        session.displayTitle = "Session \(index + 1)"
        session.totals.totalTokens.value = 700 - Int64(index * 100)
        session.totals.totalTokens.unit = "tokens"
        return session
    }

    let presentation = OverviewPresentation(OverviewResponses(
        usage: base.usage,
        quota: base.quota,
        sessions: sessions,
        projects: base.projects,
        health: base.health
    ))

    try expect(
        presentation.sessions.map(\.id)
            == ["session-1", "session-2", "session-3", "session-4", "session-5"],
        "overview must preserve Token order and expose at most five high-consumption sessions")
}

private func testWeeklyProjectRankingFailureStaysLocal() throws {
    let base = makeResponses()
    var unavailableWeeklyProjects = base.weeklyProjects
    unavailableWeeklyProjects.meta.status = "unavailable"
    let presentation = OverviewPresentation(OverviewResponses(
        usage: base.usage,
        quota: base.quota,
        sessions: base.sessions,
        projects: base.projects,
        health: base.health,
        weeklyProjects: unavailableWeeklyProjects
    ))

    try expect(
        !presentation.weeklyProjectRankingAvailable,
        "failed weekly project ranking must render its local unavailable state")
    try expect(
        !presentation.isPartial,
        "optional popover ranking failure must not downgrade the whole overview")
}

@MainActor
private func testAppRuntimeUsesWeeklyQuotaRangeForOverview() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    let recorder = StateRecorder()
    await runtime.setStateSink { state in await recorder.append(state) }
    await runtime.start()
    try await waitUntil("weekly usage overview") {
        await recorder.snapshot().contains("normal")
    }
    let usageRequests = await core.recordedUsageRequests()
    let sessionRequests = await core.recordedSessionRequests()
    let projectRequests = await core.recordedProjectRequests()
    try expect(usageRequests.count == 1, "overview must issue one usage request")
    try expect(sessionRequests.count == 1, "overview must issue one session request")
    try expect(
        projectRequests.count == 2,
        "overview must issue one content project request and one weekly ranking request")
    try expect(usageRequests[0].hasExactRange, "overview usage must use weekly quota exact range")
    try expect(
        usageRequests[0].includeActivityDistribution,
        "overview usage must include current-range activity distribution")
    try expect(
        sessionRequests[0].query.hasExactTimeRange,
        "overview sessions must use weekly quota exact range")
    try expect(
        sessionRequests[0].query.page.limit == 5
            && sessionRequests[0].query.sort.first?.field == "totalTokens"
            && sessionRequests[0].query.sort.first?.direction == "desc",
        "overview sessions must be a bounded Token-descending ranking")
    guard let contentProjectRequest = projectRequests.first(where: { $0.query.filters.isEmpty }),
          let rankingProjectRequest = projectRequests.first(where: {
              $0.query.filters.contains { $0.field == "confidence" }
          })
    else {
        throw TestFailure.mismatch("overview project requests were not separated by purpose")
    }
    try expect(
        contentProjectRequest.query.hasExactTimeRange,
        "overview projects must use weekly quota exact range")
    try expect(
        rankingProjectRequest.query.hasExactTimeRange
            && rankingProjectRequest.query.page.limit == 5
            && rankingProjectRequest.query.sort.first?.field == "totalTokens"
            && rankingProjectRequest.query.sort.first?.direction == "desc",
        "weekly project ranking must be a bounded Token-descending query")
    guard let rankingFilter = rankingProjectRequest.query.filters.first(where: {
        $0.field == "confidence"
    }) else {
        throw TestFailure.mismatch("weekly project ranking omitted the classified-project filter")
    }
    try expect(
        rankingFilter.operator == "in"
            && rankingFilter.values == ["high", "medium", "low"],
        "weekly project ranking must exclude the unclassified Other bucket before pagination")
    try expect(
        usageRequests[0].exactRange.startAtMs == 1_753_059_600_000 - 10_080 * 60_000,
        "overview usage must start at the weekly quota boundary"
    )
    try expect(
        usageRequests[0].exactRange.endAtMs == 1_753_056_000_000,
        "overview usage must end at the quota evaluation time"
    )
    try expect(
        sessionRequests[0].query.exactTimeRange.startAtMs == usageRequests[0].exactRange.startAtMs
            && sessionRequests[0].query.exactTimeRange.endAtMs == usageRequests[0].exactRange.endAtMs,
        "overview sessions must share the usage range"
    )
    try expect(
        contentProjectRequest.query.exactTimeRange.startAtMs == usageRequests[0].exactRange.startAtMs
            && contentProjectRequest.query.exactTimeRange.endAtMs == usageRequests[0].exactRange.endAtMs
            && rankingProjectRequest.query.exactTimeRange.startAtMs == usageRequests[0].exactRange.startAtMs
            && rankingProjectRequest.query.exactTimeRange.endAtMs == usageRequests[0].exactRange.endAtMs,
        "overview projects must share the usage range"
    )
    let calls = await core.recordedCalls()
    guard let quotaIndex = calls.firstIndex(of: "quota"),
        let usageIndex = calls.firstIndex(of: "usage")
    else {
        throw TestFailure.mismatch("overview did not issue quota and usage calls")
    }
    try expect(quotaIndex < usageIndex, "quota must be observed before the weekly usage request")
    _ = await runtime.shutdown()
}

@MainActor
private func testAppRuntimeLoadsQuotaPaceWithOverview() async throws {
    var pace = Codexpulse_Core_V1_QuotaPaceResponse()
    pace.meta = completeMeta()
    pace.pace.version = "quota-pace-v1"
    pace.pace.accountScope = "default"
    pace.pace.evaluatedAtMs = 1_753_056_000_000
    var window = Codexpulse_Core_V1_QuotaPaceWindow()
    window.windowKind = "primary"
    window.limitID = "codex"
    window.usedPercent = 61
    window.remainingPercent = 39
    window.elapsedPercent = 42
    window.paceDeltaPp = 19
    pace.pace.windows = [window]
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(quotaPace: pace)
    )
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    let model = AppModel(runtime: runtime)

    model.start()
    try await waitUntil("quota pace overview") {
        await MainActor.run { model.presentation?.quotaPaceWindows.count == 1 }
    }
    try expect(
        model.presentation?.quotaPaceWindows.first?.paceText
            == "用量快于周期进度 19%",
        "overview must publish the quota pace result returned by Core"
    )
    let calls = await core.recordedCalls()
    try expect(calls.contains("quota-pace"), "overview must issue the quota pace query")
    _ = await model.shutdown()
}

@MainActor
private func testQuotaUsageFeatureReloadsQuotaPace() async throws {
    var pace = Codexpulse_Core_V1_QuotaPaceResponse()
    pace.meta = completeMeta()
    pace.pace.version = "quota-pace-v1"
    pace.pace.accountScope = "default"
    pace.pace.evaluatedAtMs = 1_753_056_000_000
    var window = Codexpulse_Core_V1_QuotaPaceWindow()
    window.windowKind = "primary"
    window.limitID = "codex"
    window.usedPercent = 61
    window.remainingPercent = 39
    window.elapsedPercent = 42
    window.paceDeltaPp = 19
    pace.pace.windows = [window]
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(quotaPace: pace)
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    )

    model.start()
    try await waitUntil("quota pace overview before feature reload") {
        await MainActor.run { model.presentation?.quotaPaceWindows.count == 1 }
    }
    model.loadQuotaAndUsage()
    try await waitUntil("quota pace feature response") {
        await MainActor.run { model.quotaPaceState.value?.pace.windows.count == 1 }
    }
    let calls = await core.recordedCalls().filter { $0 == "quota-pace" }
    try expect(calls.count >= 2, "quota feature reload must issue its own quota pace query")
    _ = await model.shutdown()
}

@MainActor
private func testQuotaUsageLoadsAccountSnapshotAndClearsItForOtherProviders() async throws {
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(
            accountEmail: "quota@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 1
        )
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    )

    model.start()
    try await waitUntil("quota account overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.loadQuotaAndUsage()
    try await waitUntil("quota account snapshot") {
        await MainActor.run {
            model.quotaState.value != nil && model.quotaAccountState.value != nil
        }
    }
    guard let quota = model.quotaState.value,
          let snapshot = model.quotaAccountState.value
    else {
        throw TestFailure.mismatch("quota account state missing")
    }
    try expect(
        CodexQuotaAccountSummaryCopy.summary(quota: quota, snapshot: snapshot)?.emailText
            == "quota@example.com",
        "quota page must load an account snapshot aligned with its quota"
    )
    let requests = await core.recordedAccountSnapshotRequests()
    try expect(
        requests.contains { $0.provider.provider == AgentProvider.codex.rawValue },
        "quota account snapshot must be explicitly scoped to Codex"
    )

    model.selectProvider(.cursor)
    try expect(
        model.quotaAccountState.value == nil,
        "switching away from Codex must clear the page account summary immediately"
    )
    _ = await model.shutdown()
}

@MainActor
private func testQuotaInvalidationsStayWithinTheirProvider() async throws {
    let suiteName = "CodexPulseAppTests.QuotaInvalidation.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("quota invalidation defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(accountBindingScope: testCodexScopeA)
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("initial Codex overview") {
        await MainActor.run { model.presentation?.account.availability == .available }
    }
    model.navigate(to: .quotaUsage)
    try await waitUntil("initial Codex quota and usage") {
        await MainActor.run {
            model.quotaState.value != nil && model.usageState.value != nil
                && model.quotaAccountState.value != nil
        }
    }
    try await waitUntil("initial reference prices") {
        await core.recordedPricingCatalogCalls() > 0
    }
    let initialQuotas = await core.recordedQuotaRequests().count
    let initialAccounts = await core.recordedAccountSnapshotRequests().count
    let initialPrices = await core.recordedPricingCatalogCalls()
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "quota_cursor")
    let quotasAfterCursor = await core.recordedQuotaRequests().count
    let accountsAfterCursor = await core.recordedAccountSnapshotRequests().count
    try expect(quotasAfterCursor == initialQuotas,
        "Cursor quota must not reload the selected Codex quota")
    try expect(accountsAfterCursor == initialAccounts,
        "Cursor quota must not request a Codex account snapshot")
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "quota_codex")
    try await waitUntil("Codex quota refreshes") {
        await core.recordedQuotaRequests().count > initialQuotas
    }
    let pricesAfterCodex = await core.recordedPricingCatalogCalls()
    try expect(pricesAfterCodex == initialPrices,
        "online quota refresh must not reload the unrelated price catalog")
    _ = await model.shutdown()
}

private func testCodexQuotaInvalidationKeepsUnrelatedOverviewSections() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    let recorder = StateRecorder()
    await runtime.setStateSink { state in await recorder.append(state) }
    await runtime.start()
    try await waitUntil("initial quota overview") {
        await recorder.snapshot().contains("normal")
    }
    await runtime.refresh(range: .today)
    let usageBefore = await core.recordedUsageRequests().count
    let quotaBefore = await core.recordedQuotaRequests().count
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "quota_codex")
    try await waitUntil("coalesced quota invalidation") {
        await core.recordedQuotaRequests().count > quotaBefore
    }
    let usageAfter = await core.recordedUsageRequests().count
    let quotaAfter = await core.recordedQuotaRequests().count
    try expect(quotaAfter == quotaBefore + 1,
        "Codex quota invalidation must refresh the selected Overview quota")
    try expect(usageAfter == usageBefore,
        "Codex quota invalidation must keep the already loaded usage section")
    _ = await runtime.shutdown()
}

@MainActor
private func testQuotaIndexRefreshKeepsPreviousUsageWithoutInitialSpinner() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let model = AppModel(runtime: AppRuntime(
        supervisor: FakeSupervisor(), clientFactory: { _ in core }
    ))
    model.start()
    try await waitUntil("initial quota overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .quotaUsage)
    try await waitUntil("initial quota usage") {
        await MainActor.run { model.usageState.value != nil && !model.usageState.isLoading }
    }
    await core.setOverviewDelay(.milliseconds(250))
    let publishing = Task {
        await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "index")
    }
    try await waitUntil("background usage read") {
        await MainActor.run { model.usageState.isLoading }
    }
    try expect(model.usageState.value != nil && !model.usageState.isLoadingWithoutValue,
        "background index refresh must retain visible usage without initial loading feedback")
    await publishing.value
    _ = await model.shutdown()
}

@MainActor
private func testAccountCardsRecoverAfterReadFailureWithoutReloadingQuota() async throws {
    let suiteName = "CodexPulseAppTests.AccountCardRecovery.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("account card recovery defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(
            accountEmail: "current@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 1
        )
    )
    await core.setAccountFailure(true)
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("account card initial failures and bounded retry", timeout: .seconds(5)) {
        let completed = await core.recordedCompletedAccountCalls()
        return await MainActor.run {
            completed >= 2 && model.statusPresentation != nil
        }
    }
    try expect(model.statusAccountCardSummary == nil, "failed account reads must not invent an identity")
    let quotaCallsBefore = await core.recordedQuotaRequests().count
    await core.setAccountFailure(false)
    model.ensureStatusAccountCard()
    try await waitUntil("account card recovers on reopen") {
        await MainActor.run {
            model.statusAccountCardSummary?.emailText == "current@example.com"
        }
    }
    let quotaCallsAfter = await core.recordedQuotaRequests().count
    try expect(
        quotaCallsAfter == quotaCallsBefore,
        "reopening the account card must recover identity without reloading quota"
    )

    await core.setAccountFailure(true)
    model.loadQuotaAndUsage()
    try await waitUntil("quota card reuses verified account") {
        await MainActor.run {
            model.quotaState.value != nil
                && model.quotaAccountCardSummary?.emailText == "current@example.com"
        }
    }
    _ = await model.shutdown()
}

@MainActor
private func testAccountCardsDoNotShowPreviousIdentityAfterAccountInvalidation() async throws {
    let suiteName = "CodexPulseAppTests.AccountCardSwitch.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("account card switch defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(
            accountEmail: "a@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 1
        )
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("A overview before loading quota page") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .quotaUsage)
    try await waitUntil("A is visible on both account cards") {
        await MainActor.run {
            model.statusAccountCardSummary?.emailText == "a@example.com"
                && model.quotaAccountCardSummary?.emailText == "a@example.com"
        }
    }

    await core.setResponses(makeResponses(
        accountEmail: "b@example.com",
        accountBindingScope: testCodexScopeB,
        accountBindingGeneration: 2
    ))
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "account")
    try expect(
        model.statusAccountCardSummary?.emailText != "a@example.com"
            && model.quotaAccountCardSummary?.emailText != "a@example.com",
        "account invalidation must immediately hide the previous identity"
    )
    try await waitUntil("B is visible on both account cards", timeout: .seconds(5)) {
        await MainActor.run {
            model.statusAccountCardSummary?.emailText == "b@example.com"
                && model.quotaAccountCardSummary?.emailText == "b@example.com"
        }
    }

    await core.setResponses(makeResponses(
        accountEmail: "a@example.com",
        accountBindingScope: testCodexScopeA,
        accountBindingGeneration: 3
    ))
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "account")
    try expect(
        model.statusAccountCardSummary?.emailText != "b@example.com"
            && model.quotaAccountCardSummary?.emailText != "b@example.com",
        "returning to A must hide B until the new binding generation is confirmed"
    )
    try await waitUntil("A generation 3 is visible on both account cards", timeout: .seconds(5)) {
        await MainActor.run {
            model.statusAccountCardSummary?.emailText == "a@example.com"
                && model.quotaAccountCardSummary?.emailText == "a@example.com"
        }
    }
    _ = await model.shutdown()
}

@MainActor
private func testStatusAccountCardRecoversWhenQuotaInitiallyHasOldBinding() async throws {
    let suiteName = "CodexPulseAppTests.AccountCardMismatch.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("account card mismatch defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(
            accountEmail: "a@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 1
        )
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("A status card before mismatch") {
        await MainActor.run { model.statusAccountCardSummary?.emailText == "a@example.com" }
    }
    let callsBefore = await core.recordedCompletedAccountCalls()
    var accountB = Codexpulse_Core_V1_AccountSnapshotResponse()
    accountB.account.type = "chatgpt"
    accountB.account.email = "b@example.com"
    accountB.account.planType = "pro"
    accountB.binding = makeCodexBinding(scope: testCodexScopeB, generation: 2)
    await core.setAccountOverride(accountB)
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "account")
    try expect(
        model.statusAccountCardSummary?.emailText != "a@example.com",
        "switching accounts must hide A even while quota still has A's binding"
    )
    try await waitUntil("mismatched status account read settles", timeout: .seconds(5)) {
        let completed = await core.recordedCompletedAccountCalls()
        return await MainActor.run {
            completed >= callsBefore + 2 && !model.statusOverviewState.isLoading
        }
    }
    try expect(model.statusAccountCardSummary == nil, "B identity must not appear beside A quota")

    await core.setResponses(makeResponses(
        accountEmail: "b@example.com",
        accountBindingScope: testCodexScopeB,
        accountBindingGeneration: 2
    ))
    await core.setAccountOverride(nil)
    model.ensureStatusAccountCard()
    try await waitUntil("B status card after quota catches up", timeout: .seconds(5)) {
        await MainActor.run { model.statusAccountCardSummary?.emailText == "b@example.com" }
    }
    _ = await model.shutdown()
}

@MainActor
private func testAccountCardRejectsDelayedOldSnapshotAfterSwitch() async throws {
    let suiteName = "CodexPulseAppTests.AccountCardDelayedSnapshot.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("delayed account card defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(
            accountEmail: "a@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 1
        )
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("A card before delayed read") {
        await MainActor.run { model.statusAccountCardSummary?.emailText == "a@example.com" }
    }
    let callsBefore = await core.recordedCalls().filter { $0 == "account" }.count
    await core.setAccountDelay(.seconds(60))
    model.refreshStatusProvider()
    try await waitUntil("old account read has started") {
        let calls = await core.recordedCalls().filter { $0 == "account" }.count
        return calls > callsBefore
    }

    await core.setAccountDelay(.zero)
    await core.setResponses(makeResponses(
        accountEmail: "b@example.com",
        accountBindingScope: testCodexScopeB,
        accountBindingGeneration: 2
    ))
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "account")
    try expect(
        model.statusAccountCardSummary?.emailText != "a@example.com",
        "account invalidation must hide A while its old read remains in flight"
    )
    try await waitUntil("B card after delayed A is cancelled", timeout: .seconds(5)) {
        await MainActor.run { model.statusAccountCardSummary?.emailText == "b@example.com" }
    }
    _ = await model.shutdown()
}

private let testCodexScopeA = String(repeating: "a", count: 64)
private let testCodexScopeB = String(repeating: "b", count: 64)

private func testCodexAccountContextRejectsMismatchedQuotaAndAccount() throws {
    let quotaA = makeResponses(
        accountEmail: "a@example.com",
        accountBindingScope: testCodexScopeA,
        accountBindingGeneration: 1
    )
    var accountB = Codexpulse_Core_V1_AccountSnapshotResponse()
    accountB.account.type = "chatgpt"
    accountB.account.email = "b@example.com"
    accountB.binding = makeCodexBinding(scope: testCodexScopeB, generation: 2)
    let mixed = quotaA.replacingAccount(accountB)
    let validated = CodexAccountContext.validatePublishedOverview(mixed)
    try expect(validated.needsConsistencyRefresh, "mismatched B account must schedule a consistency refresh")
    try expect(
        validated.responses.account?.hasAccount != true,
        "B identity must not publish beside A quota"
    )
    try expect(
        CodexAccountPresentation(validated.responses.account).emailText == "--",
        "mismatched account must not keep B email"
    )
}

private func testCodexAccountContextDropsPreviousAccountWhenQuotaChanges() throws {
    let previousA = makeResponses(
        accountEmail: "a@example.com",
        accountBindingScope: testCodexScopeA,
        accountBindingGeneration: 1
    ).account
    let quotaB = makeResponses(
        accountEmail: "b@example.com",
        accountBindingScope: testCodexScopeB,
        accountBindingGeneration: 2
    )
    let reused = CodexAccountContext.reusableAccount(
        provider: .codex,
        quota: quotaB.quota,
        previousAccount: previousA
    )
    try expect(reused == nil, "first B quota publish must not reuse previous account A")
    let cursorReused = CodexAccountContext.reusableAccount(
        provider: .cursor,
        quota: quotaB.quota,
        previousAccount: previousA
    )
    try expect(
        cursorReused?.account.email == "a@example.com",
        "Cursor must keep existing account reuse behavior"
    )
}

private func testCodexAccountContextReplacesMismatchedPace() throws {
    let quotaB = makeResponses(
        accountBindingScope: testCodexScopeB,
        accountBindingGeneration: 2
    )
    var paceA = quotaB.quotaPace
    paceA.pace.binding = makeCodexBinding(scope: testCodexScopeA, generation: 1)
    var paceWindow = Codexpulse_Core_V1_QuotaPaceWindow()
    paceWindow.windowKind = "primary"
    paceWindow.limitID = "codex"
    paceWindow.usedPercent = 88
    paceA.pace.windows = [paceWindow]
    let mixed = quotaB.replacingPace(paceA)
    let validated = CodexAccountContext.validatePublishedOverview(mixed)
    try expect(validated.needsConsistencyRefresh, "A pace beside B quota must schedule a refresh")
    try expect(
        validated.responses.quotaPace.pace.windows.isEmpty,
        "A pace windows must not publish beside B quota"
    )
    try expect(
        CodexAccountContext.key(fromPace: validated.responses.quotaPace)
            == CodexAccountContext.key(fromQuota: quotaB.quota),
        "replacement pace must align to the current quota context"
    )
}

private func testCodexAccountContextLeavesCursorUnchanged() throws {
    var responses = makeResponses(accountType: "cursor", accountEmail: "cursor@example.com")
    responses = OverviewResponses(
        provider: .cursor,
        usage: responses.usage,
        quota: responses.quota,
        quotaPace: responses.quotaPace,
        account: responses.account,
        sessions: responses.sessions,
        projects: responses.projects,
        health: responses.health
    )
    let validated = CodexAccountContext.validatePublishedOverview(responses)
    try expect(!validated.needsConsistencyRefresh, "Cursor overview must not enter Codex binding refresh")
    try expect(
        validated.responses.account?.account.email == "cursor@example.com",
        "Cursor account identity must remain intact"
    )
}

private func testCodexPendingAccountPresentationClearsEmail() throws {
    var pending = Codexpulse_Core_V1_AccountSnapshotResponse()
    pending.account.type = "chatgpt"
    pending.account.email = "a@example.com"
    pending.binding = makeCodexBinding(
        scope: testCodexScopeA,
        generation: 2,
        state: "pending"
    )
    let presentation = CodexAccountPresentation(pending)
    try expect(presentation.availability == .unavailable, "pending must not look like a confirmed account")
    try expect(presentation.emailText == "--", "pending must not keep the previous email")
    try expect(
        presentation.accessibilityLabel == "账号确认中",
        "pending must use confirming-account copy"
    )
}

private func testCodexProTierPresentation() throws {
	func presentation(
		plan: String,
		state: Codexpulse_Core_V1_CodexProTierState,
		tier: Codexpulse_Core_V1_CodexProTier? = nil
	) -> CodexAccountPresentation {
		var response = Codexpulse_Core_V1_AccountSnapshotResponse()
		response.account.type = "chatgpt"
		response.account.email = "person@example.com"
		response.account.planType = plan
		response.proTier.state = state
		if let tier {
			response.proTier.tier = tier
		}
		return CodexAccountPresentation(response)
	}

	try expect(
		presentation(plan: "prolite", state: .known, tier: .codexProTier5X).planText == "Pro 5×",
		"Pro Lite must display the 5× tier"
	)
	try expect(
		presentation(plan: "pro", state: .known, tier: .codexProTier20X).planText == "Pro 20×",
		"Pro must display the 20× tier"
	)
	try expect(
		presentation(plan: "pro", state: .conflict).planText == "Pro · 档位未知",
		"conflicting evidence must not guess a tier"
	)
	try expect(
		presentation(plan: "plus", state: .notApplicable).planText == "Plus",
		"non-Pro plans must retain their existing display name"
	)
}

private func testQuotaCopyDistinguishesAccountLimitsFromHomeCollection() throws {
    let quota = try mainWindowSource("QuotaHealthViews.swift")
    let overview = try mainWindowSource("RootView.swift")
    try expect(
        quota.contains("case .codex: \"当前账号额度\"")
            && quota.contains("当前 Codex Home 已采集")
            && overview.contains("当前 Codex Home 已采集"),
        "Codex quota copy must isolate account limits from Home-collected usage"
    )
    let english = try appSupportLocalization("en")
    try expect(
        english.contains("\"当前账号额度\" = \"Current account limits\";")
            && english.contains(
                "\"当前 Codex Home 已采集\" = \"Collected from current Codex Home\";"
            ),
        "account-limit copy must have English translations"
    )
}

@MainActor
private func testAppRuntimePendingBindingClearsPreviousAccountEmail() async throws {
    let suiteName = "CodexPulseAppTests.AccountContextPending.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("pending-binding defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(
            accountEmail: "a@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 1
        )
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("A account before pending") {
        await MainActor.run { model.presentation?.account.emailText == "a@example.com" }
    }
    await core.setResponses(
        makeResponses(
            accountEmail: "a@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 2,
            accountBindingState: "pending"
        )
    )
    model.refreshOrRestart()
    try await waitUntil("pending binding clears A email") {
        await MainActor.run {
            model.presentation?.account.emailText == "--"
                && model.presentation?.account.availability == .unavailable
        }
    }
    _ = await model.shutdown()
}

@MainActor
private func testAppRuntimeFirstOverviewPublishDropsPreviousAccountOnBQuota() async throws {
    let suiteName = "CodexPulseAppTests.AccountContextFirstPublish.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("first-publish defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(
            accountEmail: "a@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 1
        )
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("A account overview") {
        await MainActor.run { model.presentation?.account.emailText == "a@example.com" }
    }
    await core.setResponses(
        makeResponses(
            accountEmail: "b@example.com",
            accountBindingScope: testCodexScopeB,
            accountBindingGeneration: 2
        )
    )
    await core.setAccountDelay(.seconds(60))
    model.refreshOrRestart()
    try await waitUntil("B quota overview without reused A") {
        await MainActor.run {
            model.presentation != nil && !model.isOverviewRefreshing
        }
    }
    try expect(
        model.presentation?.account.emailText != "a@example.com",
        "first B quota publish must not keep previous account A"
    )
    _ = await model.shutdown()
}

@MainActor
private func testAppRuntimeDiscardsMismatchedAccountRefresh() async throws {
    let suiteName = "CodexPulseAppTests.AccountContextMismatchRefresh.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("mismatch-refresh defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(
            accountEmail: "a@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 1
        )
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("A account before mismatched refresh") {
        await MainActor.run { model.presentation?.account.emailText == "a@example.com" }
    }
    var accountB = Codexpulse_Core_V1_AccountSnapshotResponse()
    accountB.account.type = "chatgpt"
    accountB.account.email = "b@example.com"
    accountB.account.planType = "pro"
    accountB.binding = makeCodexBinding(scope: testCodexScopeB, generation: 2)
    await core.setAccountOverride(accountB)
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "account")
    try await waitUntil("mismatched B account refresh completed") {
        await core.recordedCompletedAccountCalls() >= 2
    }
    try expect(
        model.presentation?.account.emailText != "b@example.com",
        "B account must not publish beside already-visible A quota"
    )
    _ = await model.shutdown()
}

@MainActor
private func testAppRuntimeAccountInvalidationCancelsInFlightAccountAndOverview() async throws {
    let suiteName = "CodexPulseAppTests.AccountInvalidationCancel.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("account-invalidation defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(
            accountEmail: "a@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 1
        )
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("overview before account invalidation") {
        await MainActor.run { model.presentation?.account.emailText == "a@example.com" }
    }
    let quotaCallsBefore = await core.recordedQuotaRequests().count
    await core.setAccountDelay(.seconds(60))
    await core.prepareOverviewBarrier()
    model.refreshOrRestart()
    try await waitUntil("overview blocked before account invalidation") {
        await core.overviewBarrierWaiterCount() >= 1
    }
    await core.publishOverviewInvalidations(count: 1, recovered: true, domain: "account")
    await core.releaseOverviewBarrier()
    try await waitUntil("account invalidation starts a new overview") {
        await core.recordedQuotaRequests().count >= quotaCallsBefore + 2
    }
    _ = await model.shutdown()
}

@MainActor
private func testAppRuntimeAccountInvalidationClearsCodexCacheWhileCursorSelected() async throws {
    let suiteName = "CodexPulseAppTests.AccountInvalidationOffProvider.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("off-provider account-invalidation defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.cursor.rawValue, forKey: "CodexPulse.statusProvider")
    defaults.set(AppFeature.overview.rawValue, forKey: "CodexPulse.selectedFeature")
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(
            accountEmail: "a@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 1
        )
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("A account before off-provider invalidation") {
        await MainActor.run { model.presentation?.account.emailText == "a@example.com" }
    }
    model.selectProvider(.cursor)
    try await waitUntil("Cursor selected before account invalidation") {
        await MainActor.run {
            model.selectedProvider == .cursor && model.presentation?.provider == .cursor
        }
    }
    await core.setResponses(
        makeResponses(
            accountEmail: "b@example.com",
            accountBindingScope: testCodexScopeB,
            accountBindingGeneration: 2
        )
    )
    let cursorQuotaCallsBeforeInvalidation = await core.recordedQuotaRequests().filter {
        $0.provider.provider == AgentProvider.cursor.rawValue
    }.count
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "account")
    let cursorQuotaCallsAfterInvalidation = await core.recordedQuotaRequests().filter {
        $0.provider.provider == AgentProvider.cursor.rawValue
    }.count
    try expect(
        cursorQuotaCallsAfterInvalidation == cursorQuotaCallsBeforeInvalidation,
        "Codex account invalidation must not refresh the selected Cursor overview"
    )
    await core.prepareOverviewBarrier()
    model.selectProvider(.codex)
    try await waitUntil("Codex refresh blocked after off-provider invalidation") {
        await core.overviewBarrierWaiterCount() >= 1
    }
    let leakedA = model.presentation?.account.emailText == "a@example.com"
    await core.releaseOverviewBarrier()
    try expect(!leakedA, "off-provider account invalidation must not publish cached account A")
    try await waitUntil("B account after off-provider invalidation") {
        await MainActor.run { model.presentation?.account.emailText == "b@example.com" }
    }
    _ = await model.shutdown()
}

@MainActor
private func testAppRuntimeABACacheDoesNotReuseOldGeneration() async throws {
    let suiteName = "CodexPulseAppTests.AccountContextABACache.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("aba-cache defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(
            accountEmail: "a@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 1,
            quotaRemainingPercent: 10
        )
    )
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults
    )
    model.start()
    try await waitUntil("A generation 1 overview") {
        await MainActor.run { model.presentation?.quotaWindows.first?.remainingPercent == 10 }
    }
    await core.setResponses(
        makeResponses(
            accountEmail: "b@example.com",
            accountBindingScope: testCodexScopeB,
            accountBindingGeneration: 2,
            quotaRemainingPercent: 50
        )
    )
    model.refreshOrRestart()
    try await waitUntil("B generation 2 overview") {
        await MainActor.run { model.presentation?.quotaWindows.first?.remainingPercent == 50 }
    }
    await core.setResponses(
        makeResponses(
            accountEmail: "a@example.com",
            accountBindingScope: testCodexScopeA,
            accountBindingGeneration: 3,
            quotaRemainingPercent: 30
        )
    )
    model.refreshOrRestart()
    try await waitUntil("restored A uses new generation") {
        await MainActor.run { model.presentation?.quotaWindows.first?.remainingPercent == 30 }
    }
    try expect(
        model.presentation?.quotaWindows.first?.remainingPercent == 30,
        "A→B→A must not reuse the old generation cache object"
    )
    _ = await model.shutdown()
}

@MainActor
private func testAppRuntimeKeepsAccountReadOptionalAndRetainsLastSuccess() async throws {
    let suiteName = "CodexPulseAppTests.OptionalAccount.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("optional account defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let hangingCore = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses()
    )
    await hangingCore.setAccountDelay(.seconds(60))
    await hangingCore.setInvalidation(domain: "index", delay: .milliseconds(50))
    let hangingModel = AppModel(runtime: AppRuntime(
        supervisor: FakeSupervisor(),
        clientFactory: { _ in hangingCore }
    ), providerDefaults: defaults)
    hangingModel.start()
    try await waitUntil("hanging account/read initial Overview") {
        await MainActor.run {
            hangingModel.presentation != nil
                && hangingModel.statusPresentation != nil
                && !hangingModel.isOverviewRefreshing
        }
    }
    try expect(
        hangingModel.presentation?.account.availability == .unavailable,
        "a hanging initial account/read must publish Overview with unavailable account semantics"
    )
    try expect(
        hangingModel.statusPresentation?.account.availability == .unavailable,
        "a hanging account/read must not delay the independent status overview"
    )
    try await waitUntil("initial hanging account reads started") {
        await hangingCore.recordedAccountSnapshotRequests().count >= 2
    }
    let initialHangingAccountCalls = await hangingCore.recordedAccountSnapshotRequests().count
    try await waitUntil("hanging account/read invalidation Overview") {
        let usageCalls = await hangingCore.recordedUsageRequests().count
        let isRefreshing = await MainActor.run { hangingModel.isOverviewRefreshing }
        return usageCalls >= 2 && !isRefreshing
    }
    let accountCallsAfterIndex = await hangingCore.recordedAccountSnapshotRequests().count
    try expect(
        accountCallsAfterIndex == initialHangingAccountCalls,
        "index invalidation must keep the original account confirmation read in flight"
    )
    hangingModel.refreshOrRestart()
    try await waitUntil("hanging account/read manual Overview") {
        let usageCalls = await hangingCore.recordedUsageRequests().count
        let accountCalls = await hangingCore.recordedCalls().filter { $0 == "account" }.count
        let isRefreshing = await MainActor.run { hangingModel.isOverviewRefreshing }
        return usageCalls >= 3 && accountCalls >= 3 && !isRefreshing
    }
    _ = await hangingModel.shutdown()

    let failingCore = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses()
    )
    await failingCore.setAccountFailure(true)
    let failingRuntime = AppRuntime(
        supervisor: FakeSupervisor(),
        clientFactory: { _ in failingCore }
    )
    let failingModel = AppModel(runtime: failingRuntime, providerDefaults: defaults)
    failingModel.start()
    try await waitUntil("optional account/read failure") {
        let completed = await failingCore.recordedCompletedAccountCalls()
        return await MainActor.run {
            completed >= 1 && failingModel.presentation != nil
                && !failingModel.isOverviewRefreshing
        }
    }
    try expect(
        failingModel.presentation?.account.availability == .unavailable,
        "an initial account/read failure must not downgrade the rest of Overview"
    )
    _ = await failingModel.shutdown()

    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses()
    )
    let runtime = AppRuntime(
        supervisor: FakeSupervisor(),
        clientFactory: { _ in core }
    )
    let model = AppModel(runtime: runtime, providerDefaults: defaults)
    model.start()
    try await waitUntil("initial account/read success") {
        await MainActor.run { model.presentation?.account.planText == "Pro" }
    }
    await core.setAccountFailure(true)
    await core.setAccountDelay(.milliseconds(100))
    model.refreshOrRestart()
    try await waitUntil("failed account/read does not block manual Overview") {
        let accountCalls = await core.recordedCalls().filter { $0 == "account" }.count
        let isRefreshing = await MainActor.run { model.isOverviewRefreshing }
        return accountCalls >= 2 && !isRefreshing
    }
    try expect(
        model.presentation?.account.planText == "Pro",
        "an in-flight optional account refresh must retain the last successful account"
    )
    try await waitUntil("failed account/read completes independently") {
        await core.recordedCompletedAccountCalls() >= 2
    }
    try expect(
        model.presentation?.account.planText == "Pro"
            && model.presentation?.account.emailText == "person@example.com",
        "a later account/read failure must retain the last successful display fields"
    )
    _ = await model.shutdown()
}

@MainActor
private func testAppRuntimeFallsBackWhenWeeklyQuotaIsUnavailable() async throws {
    let core = FakeCore(
        bootstrap: makeNormalBootstrap(),
        responses: makeResponses(includeWeeklyQuota: false))
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    let recorder = StateRecorder()
    await runtime.setStateSink { state in await recorder.append(state) }
    await runtime.start()
    try await waitUntil("weekly quota fallback") {
        await recorder.snapshot().contains("partial")
    }
    let usageRequests = await core.recordedUsageRequests()
    try expect(usageRequests.count == 1, "fallback must still query overview usage")
    try expect(usageRequests[0].hasExactRange, "fallback usage must keep an exact range")
    try expect(
        usageRequests[0].granularity == "day", "weekly quota fallback must use a daily trend")
    let phases = await recorder.snapshot()
    try expect(
        !phases.contains("unavailable"),
        "missing weekly quota must not collapse the whole overview")
    _ = await runtime.shutdown()
}

@MainActor
private func testOverviewRangeSelectionRefreshesAllContent() async throws {
    let suiteName = "CodexPulseAppTests.OverviewRange.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("overview range defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let model = AppModel(
        runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }),
        providerDefaults: defaults)
    try expect(model.overviewRange == .quotaWeek, "overview must default to the quota week")
    model.start()
    try await waitUntil("initial quota-week overview") {
        await MainActor.run { model.presentation != nil && model.statusPresentation != nil }
    }

    model.selectOverviewRange(.today)
    try await waitUntil("today overview") {
        await core.recordedUsageRequests().contains(where: { $0.granularity == "hour" })
    }

    let refreshedUsageRequests = await core.recordedUsageRequests()
    guard let usage = refreshedUsageRequests.last(where: { $0.granularity == "hour" }),
          let weeklyUsage = refreshedUsageRequests.first(where: {
              $0.granularity == "day"
                  && $0.exactRange.startAtMs == 1_753_059_600_000 - 10_080 * 60_000
          })
    else {
        throw TestFailure.mismatch("today and status-popover usage requests were not separated")
    }
    let sessions = await core.recordedSessionRequests().last { $0.query.exactTimeRange.startAtMs == usage.exactRange.startAtMs }
    let projectRequests = await core.recordedProjectRequests()
    guard let projects = projectRequests.first(where: {
        $0.query.filters.isEmpty
            && $0.query.exactTimeRange.startAtMs == usage.exactRange.startAtMs
    }), let weeklyRanking = projectRequests.last(where: {
        $0.query.filters.contains { $0.field == "confidence" }
    }) else {
        throw TestFailure.mismatch("range refresh project requests were not distinguishable")
    }
    try expect(model.overviewRange == .today, "overview selection must remain visible")
    try expect(usage.granularity == "hour", "today overview must request hourly trend")
    try expect(
        weeklyUsage.exactRange.startAtMs == 1_753_059_600_000 - 10_080 * 60_000
            && weeklyUsage.exactRange.endAtMs == 1_753_056_000_000,
        "status popover usage must remain bound to the quota week after the main range changes")
    try expect(
        sessions?.query.exactTimeRange.startAtMs == usage.exactRange.startAtMs
            && projects.query.exactTimeRange.startAtMs == usage.exactRange.startAtMs,
        "range selection must refresh usage, sessions, and projects together")
    try expect(
        weeklyRanking.query.exactTimeRange.startAtMs
            == 1_753_059_600_000 - 10_080 * 60_000,
        "popover project ranking must remain bound to the quota week after the main range changes")
    _ = await model.shutdown()
}

@MainActor
private func testConfiguredOverviewRangeSurvivesStartupAndManualSelection() async throws {
    var settings = makeSettingsResponse(revision: "range", quotaEnabled: true)
    settings.snapshot.ui.overviewRange = DateRangePreset.thirtyDays.rawValue
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setSettingsResponses([settings], updateFailure: false)
    let model = AppModel(runtime: AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core }))
    model.start()
    try await waitUntil("saved range reaches the overview and its selector") {
        await MainActor.run { model.presentation?.requestedRange == .thirtyDays && model.overviewRange == .thirtyDays }
    }
    model.selectOverviewRange(.today)
    try await waitUntil("manual selection replaces the saved default") {
        await MainActor.run { model.presentation?.requestedRange == .today }
    }
    let previousReads = await core.recordedCalls().filter { $0 == "settings" }.count
    await core.publishOverviewInvalidations(count: 1, recovered: false, domain: "settings")
    try await waitUntil("settings were reread") {
        await core.recordedCalls().filter { $0 == "settings" }.count > previousReads
    }
    try expect(model.overviewRange == .today, "rereading preferences must preserve an explicit selection")
    _ = await model.shutdown()
}

@MainActor
private func testOverviewProjectFailureDoesNotHideUsageAndSessions() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setOverviewProjectFailure(true)
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    let recorder = StateRecorder()
    await runtime.setStateSink { state in await recorder.append(state) }
    await runtime.start()
    try await waitUntil("project section partial overview") {
        await recorder.snapshot().contains("partial")
    }
    let phases = await recorder.snapshot()
    try expect(
        !phases.contains("unavailable"),
        "one failed overview section must not hide the successful sections")
    let usageCount = await core.recordedUsageRequests().count
    let sessionCount = await core.recordedSessionRequests().count
    try expect(
        usageCount == 1 && sessionCount == 1,
        "usage and sessions must remain independently queryable")
    _ = await runtime.shutdown()
}

private func testQuotaWindowPresentationUsesActualDuration() throws {
    let cases: [(kind: String, id: String, name: String?, minutes: Int64?, expected: String)] = [
        ("primary", "codex", nil, 10_080, "通用额度 · 7 天"),
        ("primary", "codex", "  ", 10_080, "通用额度 · 7 天"),
        ("primary", "codex_spark", "GPT-5.3-Codex-Spark", 10_080,
         "GPT-5.3-Codex-Spark · 7 天"),
        ("primary", "codex", nil, 300, "通用额度 · 5 小时"),
        ("secondary", "codex", nil, 1_440, "通用额度 · 24 小时"),
        ("secondary", "codex", nil, 90, "通用额度 · 90 分钟"),
        ("primary", "codex", nil, nil, "通用额度"),
        ("primary", "codex_bengalfox", nil, 10_080, "模型专属额度 · 7 天"),
		("primary", "cursor.models", "Cursor Models", 44_640, "Cursor Models · 月额度"),
		("secondary", "cursor.other_models", "Other Models", 43_200, "Other Models · 月额度"),
		("primary", "cursor.models", "Cursor Models", nil, "Cursor Models · 月额度"),
		("additional:grok_bot", "cursor.grok_bot", "Grok Bot", 10_080, "Grok Bot · 周额度"),
		("additional:grok_bot", "cursor.grok_bot", nil, 8_640, "Grok Bot · 周额度"),
		("additional:grok_bot", "cursor.grok_bot", "Grok Bot", nil, "Grok Bot · 周额度"),
    ]

    for item in cases {
        var window = Codexpulse_Core_V1_CurrentWindow()
        window.windowKind = item.kind
        window.limitID = item.id
        if let name = item.name { window.limitName = name }
        if let minutes = item.minutes { window.windowMinutes = minutes }
        window.remainingPercent = 42
        window.freshness = "fresh"

        let presentation = QuotaWindowPresentation(window)
        try expect(
            presentation.title == item.expected,
            "quota window \(item.id)/\(item.minutes.map(String.init) ?? "nil") must be titled \(item.expected), got \(presentation.title)"
        )
    }

    try expect(
        QuotaWindowPresentation.unknownMessage(reason: "not_applicable")
            == "这项额度不适用于当前套餐。"
            && QuotaWindowPresentation.unknownMessage(reason: "never_loaded")
            == "这项额度尚未加载。"
            && QuotaWindowPresentation.unknownMessage(reason: "source_unavailable")
            == "这项额度暂时无法获取。"
            && QuotaWindowPresentation.unknownMessage(reason: nil) == nil,
        "quota unknown copy must separate not applicable, never loaded, and unavailable"
    )
    try expect(
        QuotaWindowPresentation.paceFallbackTitle(
            windowKind: "additional:grok_bot",
            limitID: "cursor.grok_bot"
        ) == "Grok Bot · 周额度",
        "quota pace must reuse the Grok Bot weekly title instead of the secondary-window fallback"
    )
}

private func testQuotaPacePresentationExplainsPaceForecastAndEvidence() throws {
    let previousLocalization = AppLocalizationRegistry.shared.current
    defer { AppLocalizationRegistry.shared.update(previousLocalization) }
    AppLocalizationRegistry.shared.update(.chineseSimplified)
    var window = Codexpulse_Core_V1_QuotaPaceWindow()
    window.windowKind = "secondary"
    window.limitID = "codex"
    window.usedPercent = 61
    window.remainingPercent = 39
    window.elapsedPercent = 42
    window.paceDeltaPp = 19
    window.historyCycleCount = 4
    window.previousRemainingAtElapsed = 55
    window.historyMedianRemainingAtElapsed = 51
    window.forecast.state = "at_risk"
    window.forecast.method = "recent_theil_sen"
    window.forecast.exhaustAtMs = 14_400_000
    window.forecast.leadBeforeResetMs = 3_600_000
    window.forecast.evidenceCount = 4
    window.forecast.evidenceSpanMs = 4_500_000
    var currentFirst = Codexpulse_Core_V1_QuotaPacePoint()
    currentFirst.observedAtMs = 1_000
    currentFirst.elapsedPercent = 20
    currentFirst.remainingPercent = 39
    currentFirst.linkedHistory = true
    var currentDecrease = Codexpulse_Core_V1_QuotaPacePoint()
    currentDecrease.observedAtMs = 2_000
    currentDecrease.elapsedPercent = 30
    currentDecrease.remainingPercent = 45
    window.currentPoints = [currentFirst, currentDecrease]
    var previousFirst = Codexpulse_Core_V1_QuotaPacePoint()
    previousFirst.observedAtMs = 3_000
    previousFirst.elapsedPercent = 10
    previousFirst.remainingPercent = 90
    var previousLast = Codexpulse_Core_V1_QuotaPacePoint()
    previousLast.observedAtMs = 4_000
    previousLast.elapsedPercent = 95
    previousLast.remainingPercent = 12
    window.previousCycle.points = [previousFirst, previousLast]

    let presentation = QuotaPaceWindowPresentation(window, evaluatedAtMS: 0)
    try expect(
        presentation.paceText == "用量快于周期进度 19%",
        "quota pace must compare usage with elapsed time, got \(presentation.paceText)"
    )
    try expect(
        presentation.paceDeltaMetricText == "+19%",
        "quota pace metric must keep a meaningful positive sign"
    )
    try expect(
        presentation.forecastText == "预计约 4 小时后耗尽",
        "quota pace must describe approximate time remaining instead of an exact timestamp"
    )
    try expect(
        presentation.evidenceText == "4 个观测 · 跨度 1 小时 15 分钟",
        "quota pace must expose bounded forecast evidence"
    )
    try expect(
        presentation.previousComparisonText == "比上一周期少 16%"
            && presentation.historyComparisonText == "比近 4 个周期少 12%",
        "quota pace must compare remaining quota at the same cycle progress"
    )
    try expect(
        presentation.currentPoints.count == 3
            && presentation.currentPoints[0].isCycleStart
            && presentation.currentPoints[0].elapsedPercent == 0
            && presentation.currentPoints[0].remainingPercent == 100
            && !presentation.currentPoints[0].linkedHistory
            && presentation.currentPoints[1].series == "current"
            && presentation.currentPoints[1].linkedHistory
            && presentation.currentPoints[1].remainingPercent == 39
            && presentation.currentPoints[2].remainingPercent == 45,
        "current quota pace must preserve linked-history origin without marking its synthetic anchor"
    )
    try expect(
        presentation.previousPoints.count == 3
            && presentation.previousPoints[0].isCycleStart
            && presentation.previousPoints[1].series == "previous"
            && presentation.previousPoints.last?.remainingPercent == 12,
        "previous quota pace must keep an independent anchored series and terminal point"
    )

    var almostZero = window
    almostZero.paceDeltaPp = -0.1
    try expect(
        QuotaPaceWindowPresentation(almostZero, evaluatedAtMS: 0).paceDeltaMetricText == "0%",
        "quota pace metric must not render rounded negative zero"
    )
}

private func testQuotaPacePresentationAnchorsSingleUsedObservationAtCycleStart() throws {
    var window = Codexpulse_Core_V1_QuotaPaceWindow()
    window.windowKind = "primary"
    window.limitID = "grok.included_credits"
    var point = Codexpulse_Core_V1_QuotaPacePoint()
    point.observedAtMs = 3_000
    point.elapsedPercent = 43
    point.remainingPercent = 56
    window.currentPoints = [point]

    let presentation = QuotaPaceWindowPresentation(window, evaluatedAtMS: 3_000)
    try expect(
        presentation.currentPoints.count == 2
            && presentation.currentPoints[0].isCycleStart
            && presentation.currentPoints[0].elapsedPercent == 0
            && presentation.currentPoints[0].remainingPercent == 100
            && !presentation.currentPoints[1].isCycleStart
            && presentation.currentPoints[1].elapsedPercent == 43
            && presentation.currentPoints[1].remainingPercent == 56,
        "a used snapshot must retain the cycle-start anchor before its real observation point"
    )
}

private func testQuotaPacePresentationPreservesLinkedHistoryOrigin() throws {
    var window = Codexpulse_Core_V1_QuotaPaceWindow()
    window.windowKind = "secondary"
    window.limitID = "codex"
    var point = Codexpulse_Core_V1_QuotaPacePoint()
    point.observedAtMs = 3_000
    point.elapsedPercent = 43
    point.remainingPercent = 56
    point.linkedHistory = true
    window.currentPoints = [point]

    let presentation = QuotaPaceWindowPresentation(window, evaluatedAtMS: 3_000)
    try expect(
        presentation.currentPoints.count == 2
            && !presentation.currentPoints[0].linkedHistory
            && presentation.currentPoints[1].linkedHistory,
        "quota pace must preserve restored-history origin without marking its synthetic anchor"
    )
}

private func testCodexAccountRowPresentsLegacyQuotaHistoryActions() throws {
    let previousLocalization = AppLocalizationRegistry.shared.current
    defer { AppLocalizationRegistry.shared.update(previousLocalization) }
    AppLocalizationRegistry.shared.update(.chineseSimplified)
    var account = Codexpulse_Core_V1_CodexSubscriptionAccount()
    account.accountID = "22222222-2222-4222-8222-222222222222"
    account.detectedAccountID = account.accountID
    account.detected = true
    account.current = true
    account.detectedRevision = 7
    account.legacyQuotaHistory.state = .available
    account.legacyQuotaHistory.observationCount = 11_401
    account.legacyQuotaHistory.cycleCount = 8

    let available = CodexSubscriptionAccountRowPresentation(account)
    try expect(
        available.canRestoreLegacyQuotaHistory
            && !available.canRevokeLegacyQuotaHistory
            && available.legacyQuotaHistoryText == "检测到 11,401 条观测 · 8 个周期",
        "the current detected account must preview legacy quota history before confirmation"
    )

    account.legacyQuotaHistory.state = .linked
    account.legacyQuotaHistory.associationRevision = 1
    let linked = CodexSubscriptionAccountRowPresentation(account)
    try expect(
        !linked.canRestoreLegacyQuotaHistory
            && linked.canRevokeLegacyQuotaHistory
            && linked.legacyQuotaHistoryText == "已恢复 11,401 条观测 · 8 个周期",
        "a linked history must expose an explicit reversible action"
    )

    account.current = false
    account.legacyQuotaHistory.state = .linkedElsewhere
    account.legacyQuotaHistory.clearAssociationRevision()
    let blocked = CodexSubscriptionAccountRowPresentation(account)
    try expect(
        !blocked.canRestoreLegacyQuotaHistory
            && !blocked.canRevokeLegacyQuotaHistory
            && blocked.legacyQuotaHistoryText == "历史曲线已关联到其他账号",
        "an account must not be allowed to claim history already owned elsewhere"
    )
}

private func testQuotaPaceIdealReferenceShapeRunsFromTopLeftToBottomRight() throws {
    let rect = CGRect(x: 0, y: 0, width: 200, height: 100)
    let path = QuotaPaceIdealReferenceShape().path(in: rect).cgPath
    let strokedPath = path.copy(
        strokingWithWidth: 4,
        lineCap: .butt,
        lineJoin: .miter,
        miterLimit: 10
    )

    try expect(
        path.boundingBoxOfPath == rect
            && path.currentPoint == CGPoint(x: 200, y: 100)
            && strokedPath.contains(CGPoint(x: 50, y: 25))
            && !strokedPath.contains(CGPoint(x: 50, y: 75)),
        "ideal quota pace must draw from 100% remaining at cycle start to 0% at cycle end"
    )
}

private func testQuotaPacePlotBorderShapeStaysInsideThePlotArea() throws {
    let rect = CGRect(x: 0, y: 0, width: 200, height: 100)
    let path = QuotaPacePlotBorderShape().inset(by: 2).path(in: rect).cgPath
    let strokedPath = path.copy(
        strokingWithWidth: 4,
        lineCap: .butt,
        lineJoin: .miter,
        miterLimit: 10
    )

    try expect(
        path.boundingBoxOfPath == CGRect(x: 2, y: 2, width: 196, height: 96)
            && strokedPath.contains(CGPoint(x: 100, y: 2))
            && strokedPath.contains(CGPoint(x: 198, y: 50))
            && strokedPath.contains(CGPoint(x: 100, y: 98))
            && strokedPath.contains(CGPoint(x: 2, y: 50))
            && !strokedPath.contains(CGPoint(x: 100, y: 50)),
        "quota pace plot border must form a closed rectangle inside the plot area"
    )
}

private func testSegmentedSelectionTransitions() throws {
    try expect(SegmentedSelection.resolved("c", in: ["a", "b", "c"]) == "c", "keep valid ID")
    try expect(SegmentedSelection.resolved("c", in: []) == nil, "empty has no selection")
    try expect(SegmentedSelection.resolved("c", in: ["a"]) == "a", "shrink resolves before render")
    try expect(SegmentedSelection.resolved("c", in: ["x", "y"]) == "x", "replacement uses first")
    try expect(SegmentedSelection.resolved("c", in: ["c", "a", "b"]) == "c", "reorder keeps ID")
    try expect(SegmentedSelection.moved("c", in: ["a", "b", "c"], by: 1) == "c", "right boundary")
    try expect(SegmentedSelection.moved("c", in: ["a", "b", "c"], by: -1) == "b", "left navigation")
    try expect(SegmentedSelection.moved(nil, in: [], by: -1) == nil, "empty navigation")
}

@MainActor
private func testDynamicSegmentedSelectorMountedUpdates() async throws {
    let selected = SelectionBox()
    func selector(_ ids: [String]) -> DynamicSegmentedSelector {
        DynamicSegmentedSelector(
            choices: ids.map { SegmentedChoice(id: $0, title: "额度窗口 \($0) · Weekly allowance") },
            selection: Binding(get: { selected.value }, set: { selected.value = $0 })
        )
    }
    func containsSegmentedControl(_ view: NSView) -> Bool {
        view is NSSegmentedControl || view.subviews.contains(where: containsSegmentedControl)
    }
    let host = NSHostingView(rootView: selector(["a", "b", "c"]))
    host.frame = NSRect(x: 0, y: 0, width: 360, height: 80)
    let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
    window.contentView = host
    defer { window.contentView = nil }
    for _ in 0..<20 {
        for ids in [[], ["a"], ["a", "b"], ["x", "y", "z"], ["c", "b", "a"], ["a", "b", "c"]] {
            selected.value = "c"
            host.rootView = selector(ids)
            host.needsLayout = true
            host.layoutSubtreeIfNeeded()
            try await sleepForTest(.milliseconds(2))
            try expect(selected.value == SegmentedSelection.resolved("c", in: ids), "mounted updates must normalize selected ID")
            try expect(!containsSegmentedControl(host), "dynamic window selector must not create NSSegmentedControl")
            try expect(host.fittingSize.width <= 360, "long window labels must fit a narrow row")
        }
    }
    // Continue from the live binding rather than resetting the selected ID at every refresh.
    let transitions: [([String], String?)] = [
        (["a", "b"], "a"), (["b", "a"], "a"), ([], nil),
        (["c", "a"], "c"), (["x"], "x"), (["a", "b", "c"], "a"),
    ]
    for (ids, expected) in transitions {
        host.rootView = selector(ids)
        host.needsLayout = true
        host.layoutSubtreeIfNeeded()
        try await sleepForTest(.milliseconds(2))
        try expect(selected.value == expected, "successive refreshes must preserve valid IDs without resurrecting a removed selection")
    }
}

@MainActor
private final class SelectionBox {
    var value: String? = "c"
}

private func testQuotaPaceXAxisKeepsBoundaryLabelsWithoutBoundaryGridLines() throws {
    let axis = QuotaPaceChartXAxisPresentation.percentage

    try expect(
        axis.labelValues == [0, 25, 50, 75, 100],
        "quota pace must keep both boundary percentage labels"
    )
    try expect(
        axis.gridLineValues == [25, 50, 75],
        "quota pace must draw only internal vertical grid lines beside its plot border"
    )
}

private func testQuotaPaceChartOnlyColorsSeriesEndpoints() throws {
    let source = try mainWindowSource("QuotaPaceViews.swift")
    let pointMarkCount = source.components(separatedBy: "PointMark(").count - 1
    let explicitSeriesCount = source.components(
        separatedBy: "series: .value(\"趋势系列\", point.series)"
    ).count - 1

    try expect(
        pointMarkCount == 2
            && !source.contains("linkedHistoryPoints")
            && !source.contains("已恢复历史进度")
            && !source.contains("橙色观测来自已恢复的本机历史")
            && source.contains("if let point = presentation.previousPoints.last")
            && source.contains("if let point = presentation.currentPoints.last"),
        "quota pace must keep restored history out of the visual point layer"
    )
    try expect(
        explicitSeriesCount == 2,
        "current and previous quota pace lines must use independent chart series"
    )
}

private func testEnglishQuotaPaceComparisonPreservesArgumentTypesWhenWordOrderChanges() throws {
    let english = AppLocalization.englishUS
    try expect(
        english.format("quota.pace.comparison.more", "previous cycle", 0)
            == "0% more than previous cycle",
        "English quota comparisons must bind the target and percentage by argument position"
    )
    try expect(
        english.format("quota.pace.comparison.less", "previous cycle", 7)
            == "7% less than previous cycle",
        "English quota comparisons must safely format a nonzero percentage"
    )

    let previousLocalization = AppLocalizationRegistry.shared.current
    defer { AppLocalizationRegistry.shared.update(previousLocalization) }
    AppLocalizationRegistry.shared.update(english)

    var window = Codexpulse_Core_V1_QuotaPaceWindow()
    window.windowKind = "secondary"
    window.limitID = "codex"
    window.remainingPercent = 39
    window.previousRemainingAtElapsed = 32

    let presentation = QuotaPaceWindowPresentation(window, evaluatedAtMS: 0)
    try expect(
        presentation.previousComparisonText == "7% more than previous cycle",
        "rebuilding quota pace presentation in English must preserve typed comparison arguments"
    )
}

private func testQuotaPaceForecastUsesCoarseRelativeUnitsAndHonestFallbacks() throws {
    func presentation(
        state: String,
        exhaustAfterMS: Int64? = nil,
        usedPercent: Double = 50,
        unknownReason: String? = nil
    ) -> QuotaPaceWindowPresentation {
        var window = Codexpulse_Core_V1_QuotaPaceWindow()
        window.windowKind = "primary"
        window.limitID = "codex"
        window.usedPercent = usedPercent
        window.remainingPercent = 100 - usedPercent
        window.forecast.state = state
        if let exhaustAfterMS {
            window.forecast.exhaustAtMs = exhaustAfterMS
        }
        if let unknownReason {
            window.forecast.unknownReason = unknownReason
        }
        return QuotaPaceWindowPresentation(window, evaluatedAtMS: 0)
    }

    try expect(
        presentation(
            state: "at_risk",
            exhaustAfterMS: 40 * 60 * 1_000
        ).forecastText == "预计约 40 分钟后耗尽",
        "sub-hour quota forecasts must use approximate ten-minute units"
    )
    try expect(
        presentation(
            state: "at_risk",
            exhaustAfterMS: (2 * 60 + 37) * 60 * 1_000
        ).forecastText == "预计约 3 小时后耗尽",
        "same-day quota forecasts must round to approximate whole hours"
    )
    try expect(
        presentation(
            state: "at_risk",
            exhaustAfterMS: 49 * 60 * 60 * 1_000
        ).forecastText == "预计约 2 天后耗尽",
        "large remaining quotas must use approximate whole days"
    )
    try expect(
        presentation(state: "on_track").forecastText == "预计本周期不会耗尽",
        "a forecast beyond reset must not claim exhaustion after the quota resets"
    )
    try expect(
        presentation(
            state: "unavailable",
            usedPercent: 0,
            unknownReason: "evidence_sparse"
        ).forecastText == "当前暂无消耗，暂不预测",
        "a zero-usage window must explain why no exhaustion time is shown"
    )
    try expect(
        presentation(
            state: "unavailable",
            usedPercent: 0,
            unknownReason: "evidence_stale"
        ).forecastText == "数据更新不及时，暂无法预测",
        "stale data must take priority over a possibly untrusted zero-usage value"
    )
    try expect(
        presentation(
            state: "unavailable",
            usedPercent: 0,
            unknownReason: "source_conflict"
        ).forecastText == "额度数据不一致，暂无法预测",
        "source conflicts must take priority over a possibly untrusted zero-usage value"
    )
    try expect(
        presentation(
            state: "unavailable",
            unknownReason: "evidence_sparse"
        ).forecastText == "观测不足，暂无法预测",
        "sparse non-zero usage must keep an honest unavailable state"
    )
    try expect(
        presentation(state: "exhausted").forecastText == "额度已用尽",
        "an exhausted quota must use terminal product copy"
    )
}

private func testQuotaForecastPresentationIsUsedByOverviewAndStatusPopover() throws {
    let overview = try mainWindowSource("RootView.swift")
    let popover = try mainWindowSource("StatusItemController.swift")
    let paceView = try mainWindowSource("QuotaPaceViews.swift")

    try expect(
        overview.contains("Text(pace.forecastText)")
            && overview.contains("overview.quota.pace.\\(window.id)"),
        "the Overview quota strip must show the shared exhaustion forecast"
    )
    try expect(
        popover.contains("Text(pace.forecastText)")
            && popover.contains("popover.quota.pace.\\(window.id)")
            && popover.contains("HStack(alignment: .firstTextBaseline, spacing: 12)")
            && popover.contains(".layoutPriority(1)")
            && popover.contains(".fixedSize(horizontal: true, vertical: false)"),
        "the status popover must keep the forecast and reset timestamp on one readable row"
    )
    try expect(
        !paceView.contains("func quotaPaceCompactText"),
        "quota surfaces must not retain a separate pace-delta compact copy"
    )
}

private func testQuotaPaceRequestUsesTheSameEvaluationClockAsQuota() throws {
    let now = Date(timeIntervalSince1970: 1_750_000_000)
    let quota = FeatureRequestFactory.quota(now: now)
    let pace = FeatureRequestFactory.quotaPace(now: now)
    try expect(
        pace.evaluatedAtMs == quota.evaluatedAtMs,
        "quota and pace requests must share one evaluation clock"
    )
}

private func testOverviewPresentationCarriesQuotaPaceWindows() throws {
    let base = makeResponses()
    var pace = Codexpulse_Core_V1_QuotaPaceResponse()
    pace.meta = completeMeta()
    pace.pace.version = "quota-pace-v1"
    pace.pace.accountScope = "default"
    pace.pace.evaluatedAtMs = 10 * 60 * 60 * 1_000
    var window = Codexpulse_Core_V1_QuotaPaceWindow()
    window.windowKind = "primary"
    window.limitID = "codex"
    window.usedPercent = 61
    window.remainingPercent = 39
    window.elapsedPercent = 42
    window.paceDeltaPp = 19
    window.forecast.state = "at_risk"
    window.forecast.exhaustAtMs = pace.pace.evaluatedAtMs + (2 * 60 + 37) * 60 * 1_000
    pace.pace.windows = [window]
    let responses = OverviewResponses(
        usage: base.usage,
        quota: base.quota,
        quotaPace: pace,
        account: base.account,
        sessions: base.sessions,
        projects: base.projects,
        health: base.health
    )

    let presentation = OverviewPresentation(responses)
    try expect(
        presentation.quotaPaceWindows.first?.paceText == "用量快于周期进度 19%",
        "overview must carry the Helper-owned quota pace summary"
    )
    try expect(
        presentation.quotaPaceWindows.first?.forecastText == "预计约 3 小时后耗尽",
        "overview must calculate exhaustion from the Helper evaluation clock"
    )
}

private func testOverviewQuotaWindowResolverKeepsEveryAvailableWindowUpToFour() throws {
    let windows = (1...3).map { index in
        var window = Codexpulse_Core_V1_CurrentWindow()
        window.windowKind = "primary"
        window.limitID = "quota-\(index)"
        window.remainingPercent = 50
        return QuotaWindowPresentation(window)
    }

    let visible = OverviewQuotaWindowResolver.visibleWindows(windows)
    try expect(
        visible.map(\.limitID) == ["quota-1", "quota-2", "quota-3"],
        "overview must show every available quota window when there are four or fewer"
    )

	let mixed = makeCursorMixedQuotaResponse()
	let mixedWindows = mixed.current.windows.map(QuotaWindowPresentation.init)
	try expect(
		OverviewQuotaWindowResolver.visibleWindows(mixedWindows).map(\.limitID)
			== ["cursor.models", "cursor.other_models", "cursor.grok_bot"]
			&& mixedWindows.last?.title == "Grok Bot · 周额度",
		"Cursor Overview must keep all three mixed monthly and weekly quota windows"
	)
}

private func testOverviewQuotaWindowResolverCapsTheStripAtFour() throws {
    let windows = (1...5).map { index in
        var window = Codexpulse_Core_V1_CurrentWindow()
        window.windowKind = "primary"
        window.limitID = "quota-\(index)"
        window.remainingPercent = 50
        return QuotaWindowPresentation(window)
    }

    let visible = OverviewQuotaWindowResolver.visibleWindows(windows)
    try expect(
        visible.map(\.limitID) == ["quota-1", "quota-2", "quota-3", "quota-4"],
        "overview must preserve source order while limiting the quota strip to four windows"
    )
}

private func testQuotaWindowDisplayResolverDeduplicatesOnlyEquivalentWindows() throws {
    func window(
        kind: String,
        limitID: String,
        name: String? = nil,
        minutes: Int64,
        freshness: String,
        resetRemainingMS: Int64? = nil
    ) -> Codexpulse_Core_V1_CurrentWindow {
        var value = Codexpulse_Core_V1_CurrentWindow()
        value.windowKind = kind
        value.limitID = limitID
        if let name { value.limitName = name }
        value.windowMinutes = minutes
        value.remainingPercent = 50
        value.freshness = freshness
        if let resetRemainingMS { value.resetRemainingMs = resetRemainingMS }
        return value
    }

    let generalPrimary = window(
        kind: "primary", limitID: "codex", minutes: 10_080,
        freshness: "fresh", resetRemainingMS: 6 * 24 * 60 * 60 * 1_000
    )
    let sparkPrimary = window(
        kind: "primary", limitID: "codex_spark", name: "GPT-5.3-Codex-Spark",
        minutes: 10_080, freshness: "fresh",
        resetRemainingMS: 6 * 24 * 60 * 60 * 1_000
    )
    let generalSecondary = window(
        kind: "secondary", limitID: "codex", minutes: 10_080,
        freshness: "expired_unknown"
    )
    let sparkSecondary = window(
        kind: "secondary", limitID: "codex_spark", minutes: 10_080,
        freshness: "expired_unknown"
    )
    let deduplicated = QuotaWindowDisplayResolver.displayWindows([
        generalPrimary, sparkPrimary, generalSecondary, sparkSecondary,
    ])
    try expect(
        deduplicated.count == 2
            && deduplicated[0].windowKind == "primary"
            && deduplicated[0].limitID == "codex"
            && deduplicated[1].windowKind == "primary"
            && deduplicated[1].limitID == "codex_spark",
        "same quota and duration must resolve to the two trustworthy primary windows"
    )

    let fiveHour = window(
        kind: "primary", limitID: "codex", minutes: 300,
        freshness: "fresh", resetRemainingMS: 3_600_000
    )
    let sevenDay = window(
        kind: "secondary", limitID: "codex", minutes: 10_080,
        freshness: "fresh", resetRemainingMS: 6 * 24 * 60 * 60 * 1_000
    )
    let distinctPeriods = QuotaWindowDisplayResolver.displayWindows([fiveHour, sevenDay])
    try expect(
        distinctPeriods.count == 2
            && distinctPeriods.map(\.windowMinutes) == [300, 10_080],
        "different periods for the same quota must remain independently visible"
    )

    let weakPrimary = window(
        kind: "primary", limitID: "codex", minutes: 10_080,
        freshness: "suspicious"
    )
    let trustedSecondary = window(
        kind: "secondary", limitID: "codex", minutes: 10_080,
        freshness: "fresh", resetRemainingMS: 3_600_000
    )
    let preferred = QuotaWindowDisplayResolver.displayWindows([weakPrimary, trustedSecondary])
    try expect(
        preferred.count == 1 && preferred[0].windowKind == "secondary",
        "a trustworthy secondary window must beat an untrusted primary duplicate"
    )

    let secondaryOnly = QuotaWindowDisplayResolver.displayWindows([sevenDay])
    try expect(
        secondaryOnly.count == 1 && secondaryOnly[0].windowKind == "secondary",
        "a secondary window without an equivalent sibling must remain visible"
    )
}

private func testTokenQuantityFormatterUsesLocalizedMagnitudeUnits() throws {
    let chinese = AppLocalization.chineseSimplified
    let english = AppLocalization.englishUS
    let cases: [(value: Int64, expected: String)] = [
        (0, "0"),
        (999_999, "100 万"),
        (1_000_000, "100 万"),
        (9_999_999, "1000 万"),
        (10_000_000, "1000 万"),
        (99_999_999, "1 亿"),
        (100_000_000, "1 亿"),
        (1_360_518_381, "13.61 亿"),
        (4_002_161_268, "40.02 亿"),
    ]

    for item in cases {
        try expect(
            TokenQuantityFormatter.string(item.value, localization: chinese) == item.expected,
            "token quantity \(item.value) must be formatted as \(item.expected)"
        )
    }

    let compactCases: [(value: Int64, expected: String)] = [
        (0, "0"),
        (10_000, "1万"),
        (1_000_000, "100万"),
        (10_000_000, "1000万"),
        (100_000_000, "1亿"),
        (790_000_000, "7.9亿"),
    ]
    for item in compactCases {
        try expect(
            TokenQuantityFormatter.compactString(item.value, localization: chinese) == item.expected,
            "compact token quantity \(item.value) must be formatted as \(item.expected)"
        )
    }

    let englishCases: [(value: Int64, expected: String)] = [
        (999, "999"),
        (1_000, "1K"),
        (999_999, "1M"),
        (23_000_000, "23M"),
        (999_999_999, "1B"),
        (1_360_518_381, "1.36B"),
    ]
    for item in englishCases {
        try expect(
            TokenQuantityFormatter.string(item.value, localization: english) == item.expected,
            "English token quantity \(item.value) must be formatted as \(item.expected)"
        )
    }
}

private func testTokenBreakdownPresentationPreservesInputOutputSemantics() throws {
    var totals = Codexpulse_Core_V1_UsageTotals()
    totals.inputTokens.value = 801_000_000
    totals.inputTokens.unit = "tokens"
    totals.cachedInputTokens.value = 782_000_000
    totals.cachedInputTokens.unit = "tokens"
    totals.outputTokens.value = 270_000_000
    totals.outputTokens.unit = "tokens"
    totals.reasoningTokens.value = 70_870_000
    totals.reasoningTokens.unit = "tokens"
    totals.totalTokens.value = 1_071_000_000
    totals.totalTokens.unit = "tokens"

    let presentation = TokenBreakdownPresentation(totals)
    try expect(
        presentation.input == .known(801_000_000, unit: "tokens"),
        "Token breakdown must preserve input tokens"
    )
    try expect(
        presentation.cachedInput == .known(782_000_000, unit: "tokens"),
        "cached input must remain a subset detail of input"
    )
    try expect(
        presentation.output == .known(270_000_000, unit: "tokens"),
        "Token breakdown must preserve output tokens"
    )
    try expect(
        presentation.reasoning == .known(70_870_000, unit: "tokens"),
        "reasoning must remain a subset detail of output"
    )
    try expect(
        presentation.total == .known(1_071_000_000, unit: "tokens"),
        "Token breakdown must preserve the authoritative total"
    )
}

private func testUsageModelTrendResolverUsesOnlyReconciledDailyFacts() throws {
    func point(_ key: String, tokens: Int64) -> Codexpulse_Core_V1_TrendPoint {
        var point = Codexpulse_Core_V1_TrendPoint()
        point.key = key
        point.totals.totalTokens.value = tokens
        point.totals.totalTokens.unit = "tokens"
        return point
    }

    var response = Codexpulse_Core_V1_UsageCostResponse()
    response.trend = [
        point("2026-07-22", tokens: 100),
        point("2026-07-23", tokens: 100),
        point("2026-07-24", tokens: 100),
    ]

    var first = Codexpulse_Core_V1_UsageModelItem()
    first.dimensionKey = "gpt-5.6"
    first.model.displayName = "GPT-5.6"
    first.trend = [
        point("2026-07-22", tokens: 60),
        point("2026-07-23", tokens: 70),
        point("2026-07-24", tokens: 100),
    ]
    var second = Codexpulse_Core_V1_UsageModelItem()
    second.dimensionKey = "private-unknown-key"
    var unknownPoint = Codexpulse_Core_V1_TrendPoint()
    unknownPoint.key = "2026-07-24"
    unknownPoint.totals.totalTokens.unknownReason = "source_incomplete"
    unknownPoint.totals.totalTokens.unit = "tokens"
    second.trend = [point("2026-07-22", tokens: 40), unknownPoint]
    response.models = [first, second]

    let buckets = UsageModelTrendResolver.buckets(response)
    try expect(buckets.count == 3, "usage model resolver must preserve every known total bucket")
    try expect(
        buckets[0].breakdownAvailable && buckets[0].segments.map(\.tokens) == [60, 40],
        "an exactly reconciled day must retain its real per-model segments"
    )
    try expect(
        buckets[0].segments.map(\.modelName) == ["GPT-5.6", "其他模型"],
        "missing model display names must not expose internal dimension keys"
    )
    try expect(
        !buckets[1].breakdownAvailable
            && buckets[1].segments.count == 1
            && buckets[1].segments[0].modelName == "全部模型"
            && buckets[1].segments[0].tokens == 100,
        "an unreconciled day must fall back to its known total instead of inventing a model split"
    )
    try expect(
        !buckets[2].breakdownAvailable && buckets[2].segments[0].tokens == 100,
        "an unknown model bucket must invalidate the split even when the remaining known values match the total"
    )
    response.trend[0].modelBreakdown.available = false
    response.trend[1].modelBreakdown.available = true
    var normalized = Codexpulse_Core_V1_ModelTrendSegment()
    normalized.modelKey = "normalized"
    normalized.tokens = 100
    response.trend[1].modelBreakdown.segments = [normalized]
    var zero = point("2026-07-25", tokens: 0)
    zero.modelBreakdown.available = true
    response.trend.append(zero)
    let normalizedBuckets = UsageModelTrendResolver.buckets(response)
    try expect(!normalizedBuckets[0].breakdownAvailable && normalizedBuckets[0].segments.first?.modelKey == "all-models",
        "Helper rejection takes precedence even when legacy detail reconciles")
    try expect(normalizedBuckets[1].segments.first?.modelKey == "normalized" && normalizedBuckets[1].segments.first?.modelName == "其他模型",
        "Helper model segments take precedence over legacy detail and localize unnamed models")
    try expect(normalizedBuckets[3].breakdownAvailable && normalizedBuckets[3].segments.isEmpty,
        "zero buckets preserve the Helper's empty available breakdown")

}

private func testStatusBarQuotaPresentationUsesOnlyMatchingPeriodUsage() throws {
    let base = makeResponses()
    var usage = base.usage
    usage.totals.inputTokens.value = 780_000_000
    usage.totals.inputTokens.unit = "tokens"
    usage.totals.cachedInputTokens.value = 750_000_000
    usage.totals.cachedInputTokens.unit = "tokens"
    usage.totals.outputTokens.value = 10_000_000
    usage.totals.outputTokens.unit = "tokens"
    usage.totals.reasoningTokens.value = 3_000_000
    usage.totals.reasoningTokens.unit = "tokens"
    usage.totals.totalTokens.value = 790_000_000

    var quota = base.quota
    var shortWindow = Codexpulse_Core_V1_CurrentWindow()
    shortWindow.windowKind = "primary"
    shortWindow.limitID = "short"
    shortWindow.windowMinutes = 300
    shortWindow.remainingPercent = 80
    shortWindow.resetsAtMs = quota.current.evaluatedAtMs + 3_600_000
    shortWindow.freshness = "fresh"
    quota.current.windows.insert(shortWindow, at: 0)

    var modelSpecificWindow = Codexpulse_Core_V1_CurrentWindow()
    modelSpecificWindow.windowKind = "primary"
    modelSpecificWindow.limitID = "codex_spark"
    modelSpecificWindow.limitName = "GPT-5.3-Codex-Spark"
    modelSpecificWindow.windowMinutes = 10_080
    modelSpecificWindow.remainingPercent = 100
    modelSpecificWindow.resetsAtMs = quota.current.evaluatedAtMs + 86_400_000
    modelSpecificWindow.freshness = "fresh"
    quota.current.windows.insert(modelSpecificWindow, at: 0)

    let matchingOverview = OverviewPresentation(OverviewResponses(
        usage: usage,
        quota: quota,
        sessions: base.sessions,
        projects: base.projects,
        health: base.health
    ))
    guard let matching = StatusBarQuotaPresentation(matchingOverview) else {
        throw TestFailure.mismatch("matching weekly status bar summary was unavailable")
    }
    try expect(matching.periodLabel == "周剩", "status bar must prefer the general weekly window")
    try expect(matching.remainingText == "周剩 0%", "status bar must preserve confirmed zero remaining")
    try expect(
        matching.usageText == "已用 7.9亿",
        "status bar must retain the compact total-only text; got \(matching.usageText)"
    )
    try expect(
        matching.accessibilityLabel.contains("已用 7.9亿 Token")
            && !matching.accessibilityLabel.contains("输入"),
        "status bar accessibility must retain the original total-only wording and Token unit"
    )

    let plannedRange = OverviewRequestSet.resolveRange(
        .quotaWeek,
        quota: quota,
        now: Date(timeIntervalSince1970: TimeInterval(quota.current.evaluatedAtMs) / 1_000)
    )
    var todayUsage = usage
    todayUsage.range.startAtMs += 60_000
    let independentWeeklyOverview = OverviewPresentation(OverviewResponses(
        usage: todayUsage,
        quota: quota,
        sessions: base.sessions,
        projects: base.projects,
        health: base.health,
        rangeResolution: plannedRange,
        weeklyUsage: usage
    ))
    guard let independentWeekly = StatusBarQuotaPresentation(independentWeeklyOverview) else {
        throw TestFailure.mismatch("quota summary disappeared when the main usage range changed")
    }
    try expect(
        independentWeekly.usageText == "已用 7.9亿",
        "status bar must use its weekly response instead of the main overview range"
    )
}

private func testDSHOverviewRecordedUsageAndRecentSessions() throws {
    let base = makeResponses()
    let range = OverviewRequestSet.resolveRange(.sevenDays, quota: base.quota)
    let requests = OverviewRequestSet.content(range: range, provider: .dsh)
    try expect(requests.sessions.query.sort.first?.field == "lastActivityAt" &&
        requests.sessions.query.sort.first?.direction == "desc", "DSH recent sessions must request the newest activity first")

    var usage = base.usage
    usage.meta.status = "partial"
    usage.pricingVersions = ["deepseek-usd-2026-10-06:reference-deepseek-flash:off_peak"]
    usage.totals.missingUsageRequestCount = 1
    usage.totals.pricedTurnCount.value = 7
    usage.totals.pricedTurnCount.unit = "count"
    usage.totals.unpricedTurnCount.value = 2
    usage.totals.unpricedTurnCount.unit = "count"

    func metrics() throws -> DSHOverviewMetrics {
        let overview = OverviewPresentation(OverviewResponses(provider: .dsh, usage: usage, quota: base.quota,
            sessions: base.sessions, projects: base.projects, health: base.health, rangeResolution: range))
        guard let metrics = overview.dshMetrics else { throw TestFailure.mismatch("missing DSH overview metrics") }
        return metrics
    }

    let partial = try metrics()
    try expect(partial.missingUsageRequests == 1
        && partial.includesFlashReferencePrice && partial.pricedRequests == .known(7, unit: "count")
        && partial.unpricedRequests == .known(2, unit: "count"),
        "DSH overview must preserve missing usage and the estimated price coverage")
    usage.totals.missingUsageRequestCount = 0
    let noGap = try metrics()
    try expect(noGap.coverageNote(localization: .englishUS) == nil, "known zero must omit the missing-usage notice")
    usage.totals.clearMissingUsageRequestCount()
    let unknown = try metrics()
    try expect(unknown.coverageNote(localization: .englishUS) != nil, "unknown coverage must not claim zero missing requests")
}

private func testDSHStatusBarUsesRangeAndTokensWithoutQuota() throws {
    let base = makeResponses()
    var quota = base.quota
    quota.current.windows = []
    var usage = base.usage
    usage.totals.totalTokens.value = 1_000_000
    let overview = OverviewPresentation(OverviewResponses(
        provider: .dsh, usage: usage, quota: quota,
        sessions: base.sessions, projects: base.projects, health: base.health
    ))
    guard let summary = StatusBarQuotaPresentation(overview) else {
        throw TestFailure.mismatch("DSH usage-only summary unavailable")
    }
    try expect(summary.remainingPercent == nil && !summary.remainingText.contains("剩"),
        "DSH must not invent an official quota")
    try expect(summary.usageText.contains("100万"), "DSH must show observed token usage")
    try expect(AgentProvider.dsh.defaultOverviewRange == .sevenDays, "DSH must keep a calendar range")
}

private func testCursorStatusBarQuotaPresentationUsesMonthlyQuotaAndTokens() throws {
	let base = makeResponses()
	var usage = base.usage
	usage.totals.totalTokens.value = 850_000_000
	usage.totals.totalTokens.unit = "tokens"
	var cursorModelsUsage = Codexpulse_Core_V1_CursorUsagePoolSummary()
	cursorModelsUsage.poolID = "cursor.models"
	cursorModelsUsage.totals.totalTokens.value = 320_000_000
	cursorModelsUsage.totals.totalTokens.unit = "tokens"
	var otherModelsUsage = Codexpulse_Core_V1_CursorUsagePoolSummary()
	otherModelsUsage.poolID = "cursor.other_models"
	otherModelsUsage.totals.totalTokens.value = 530_000_000
	otherModelsUsage.totals.totalTokens.unit = "tokens"
	usage.cursorUsagePools = [cursorModelsUsage, otherModelsUsage]

	var quota = base.quota
	let evaluatedAtMS = quota.current.evaluatedAtMs
	var cursorModels = Codexpulse_Core_V1_CurrentWindow()
	cursorModels.windowKind = "primary"
	cursorModels.limitID = "cursor.models"
	cursorModels.limitName = "Cursor Models"
	cursorModels.windowMinutes = 44_640
	cursorModels.remainingPercent = 90
	cursorModels.usedPercent = 10
	cursorModels.resetsAtMs = evaluatedAtMS + 28 * 24 * 60 * 60 * 1_000
	cursorModels.freshness = "fresh"
	var otherModels = Codexpulse_Core_V1_CurrentWindow()
	otherModels.windowKind = "secondary"
	otherModels.limitID = "cursor.other_models"
	otherModels.limitName = "Other Models"
	otherModels.windowMinutes = 43_200
	otherModels.remainingPercent = 100
	otherModels.usedPercent = 0
	otherModels.resetsAtMs = cursorModels.resetsAtMs
	otherModels.freshness = "fresh"
	quota.current.windows = [cursorModels, otherModels]

	var grokBot = Codexpulse_Core_V1_CurrentWindow()
	grokBot.windowKind = "additional:grok_bot"
	grokBot.limitID = "cursor.grok_bot"
	grokBot.limitName = "Grok Bot"
	grokBot.windowMinutes = 8_640
	grokBot.remainingPercent = 40
	grokBot.usedPercent = 60
	grokBot.resetsAtMs = evaluatedAtMS + 3 * 24 * 60 * 60 * 1_000
	grokBot.freshness = "fresh"
	quota.current.windows = [cursorModels, otherModels, grokBot]

	var calendar = Calendar(identifier: .gregorian)
	calendar.timeZone = TimeZone(identifier: "Asia/Shanghai")!
	let range = OverviewRequestSet.resolveRange(
		.quotaMonth,
		quota: quota,
		now: Date(timeIntervalSince1970: TimeInterval(evaluatedAtMS) / 1_000),
		calendar: calendar
	)
	usage.range.startAtMs = range.startAtMS
	usage.range.endAtMs = range.endAtMS
	usage.range.timeZone = range.timeZone

	let overview = OverviewPresentation(OverviewResponses(
		provider: .cursor,
		usage: usage,
		quota: quota,
		sessions: base.sessions,
		projects: base.projects,
		health: base.health,
		rangeResolution: range,
		weeklyUsage: usage
	))
	guard let summary = StatusBarQuotaPresentation(overview) else {
		throw TestFailure.mismatch("Cursor monthly status bar summary was unavailable")
	}
	try expect(summary.periodLabel == "月剩", "Cursor status bar must name the monthly cycle")
	try expect(
		summary.remainingText == "月剩 90% · 100%",
		"Cursor status bar must show both official monthly remaining percentages"
	)
	try expect(
		summary.usageText == "已用 3.2亿 · 5.3亿",
		"Cursor status bar must show Cursor Models and Other Models Token usage separately"
	)
	try expect(
		summary.accessibilityLabel.contains("月剩 90% · 100%")
			&& summary.accessibilityLabel.contains("Cursor Models 已用 3.2亿 Token")
			&& summary.accessibilityLabel.contains("Other Models 已用 5.3亿 Token"),
		"Cursor status bar accessibility must name both monthly Token pools"
	)
	try expect(
		summary.compactTextOmitsProviderNames
			&& summary.accessibilityLabel.contains("Cursor Models")
			&& !StatusBarQuotaPresentation.compactTextOmitsProviderNames(
				remainingText: "Cursor 月剩 90% · 100%",
				usageText: "已用 3.2亿 · 5.3亿"
			),
		"Cursor native status validation must keep visible compact text provider-neutral while allowing semantic pool names in accessibility copy"
	)

	try expect(
		summary.remainingText == "月剩 90% · 100%",
		"Cursor status bar compact remaining text must omit the Grok Bot weekly percent"
	)
	try expect(
		!summary.remainingText.contains("40%") && !summary.accessibilityLabel.contains("40%"),
		"Cursor status bar must keep the Grok Bot weekly window out of the compact monthly summary"
	)
}

private func testStatusBarStyleSelectionAndLegacyFallback() throws {
    try expect(
        StatusBarStyle.allCases.map(\.rawValue)
            == ["ring_summary", "open_ring_summary", "gauge_summary"],
        "status bar styles must preserve their persisted raw values"
    )
    try expect(
        StatusBarStyle.allCases.map(\.title)
            == ["基准圆环", "缺口圆环", "仪表弧"],
        "status bar style options must omit internal letter prefixes"
    )
    try expect(
        StatusBarStyle.resolve(storedValue: "open_ring_summary") == .openRingSummary,
        "approved status bar preference must survive reload"
    )
    for legacy in ["countdown", "battery", "meters", "rings", "unsupported", nil] as [String?] {
        try expect(
            StatusBarStyle.resolve(storedValue: legacy) == .ringSummary,
            "legacy or unknown status bar preference must use the baseline ring"
        )
    }
}

private func testQuotaLevelPreservesRemainingThresholds() throws {
    try expect(
        QuotaLevel(remainingPercent: 98) == .healthy,
        "98% remaining must be healthy/green"
    )
    try expect(
        QuotaLevel(remainingPercent: 40) == .warning,
        "40% remaining must be warning/yellow"
    )
    try expect(
        QuotaLevel(remainingPercent: 20) == .critical,
        "20% remaining must be critical/red"
    )
}

private func testQuotaLevelMapsUsedPercentToComplementaryThresholds() throws {
    try expect(
        QuotaLevel(usedPercent: 59.99) == .healthy,
        "usage below 60% must be healthy/green"
    )
    try expect(
        QuotaLevel(usedPercent: 60) == .warning,
        "usage at 60% must enter warning/yellow"
    )
    try expect(
        QuotaLevel(usedPercent: 79.99) == .warning,
        "usage below 80% must remain warning/yellow"
    )
    try expect(
        QuotaLevel(usedPercent: 80) == .critical,
        "usage at 80% must enter critical/red"
    )
}

private func testQuotaLevelTreatsMissingAndInvalidPercentAsUnavailable() throws {
    try expect(
        QuotaLevel(remainingPercent: nil) == .unavailable
            && QuotaLevel(remainingPercent: .nan) == .unavailable
            && QuotaLevel(usedPercent: nil) == .unavailable
            && QuotaLevel(usedPercent: .nan) == .unavailable,
        "missing or invalid quota percentages must stay unavailable"
    )
}

private func testQuotaLevelProvidesLocalizedAccessibilityStatus() throws {
    let english = AppLocalization.englishUS
    let chinese = AppLocalization.chineseSimplified
    try expect(
        QuotaLevel.healthy.accessibilityStatus(localization: english) == "Normal"
            && QuotaLevel.warning.accessibilityStatus(localization: english) == "Needs attention"
            && QuotaLevel.critical.accessibilityStatus(localization: chinese) == "需要处理"
            && QuotaLevel.unavailable.accessibilityStatus(localization: chinese) == "暂不可用",
        "quota levels must expose localized non-color status for assistive technologies"
    )
}

private func testQuotaProgressPresentationNormalizesUsedAndRemainingValues() throws {
    let used = QuotaProgressPresentation(
        usedPercent: 60,
        localization: .englishUS
    )
    let remaining = QuotaProgressPresentation(
        remainingPercent: 20,
        localization: .chineseSimplified
    )
    try expect(
        abs(used.fraction - 0.6) < 0.000_001
            && used.level == .warning
            && used.percentText == "60%"
            && used.accessibilityValue == "60% · Needs attention",
        "used quota progress must expose normalized fraction, warning level, and accessible copy"
    )
    try expect(
        abs(remaining.fraction - 0.2) < 0.000_001
            && remaining.level == .critical
            && remaining.percentText == "20%"
            && remaining.accessibilityValue == "20% · 需要处理",
        "remaining quota progress must use the same semantic presentation"
    )
}

private func testQuotaProgressPresentationKeepsUnknownAndExplicitCriticalStates() throws {
    let unknown = QuotaProgressPresentation(
        usedPercent: nil,
        localization: .chineseSimplified
    )
    let rateLimited = QuotaProgressPresentation(
        usedPercent: 10,
        levelOverride: .critical,
        localization: .englishUS
    )
    try expect(
        unknown.fraction == 0
            && unknown.level == .unavailable
            && unknown.percentText == "--"
            && unknown.accessibilityValue == "-- · 暂不可用",
        "unknown quota progress must remain empty, gray, and explicit"
    )
    let confirmedZero = QuotaProgressPresentation(
        usedPercent: 0,
        localization: .chineseSimplified
    )
    try expect(
        confirmedZero.percentText == "0%" && confirmedZero.level == .healthy,
        "a confirmed 0% used value must stay numeric and must not collapse to --"
    )
    try expect(
        abs(rateLimited.fraction - 0.1) < 0.000_001
            && rateLimited.level == .critical
            && rateLimited.accessibilityValue == "10% · Needs action",
        "an explicit rate-limit state must override percentage-derived color and accessibility"
    )
}

private func testStatusBarQuotaDataStateSeparatesRemainingColorFromTrust() throws {
    let fresh = StatusBarQuotaDataState(freshness: "fresh")
    let stale = StatusBarQuotaDataState(freshness: "stale")
    let suspicious = StatusBarQuotaDataState(freshness: "suspicious")
    let unavailable = StatusBarQuotaDataState(freshness: "expired_unknown")

    try expect(
        fresh.preservesRemainingColor
            && stale.preservesRemainingColor
            && suspicious.preservesRemainingColor,
        "known last-good quota values must retain their green/yellow/red remaining-level color"
    )
    try expect(
        stale.accessibilitySuffix == "，显示上次可信额度"
            && suspicious.accessibilitySuffix == "，新额度数据异常，显示上次可信额度",
        "stale and suspicious quota values must expose their independent trust state"
    )
    try expect(
        !unavailable.preservesRemainingColor
            && unavailable.accessibilitySuffix == "，额度数据可信度不可用",
        "expired or unknown quota values must remain fully unavailable"
    )
}

private func testStatusBarQuotaPresentationDescribesLastKnownGoodState() throws {
    let base = makeResponses()
    var quota = base.quota
    quota.current.windows[0].remainingPercent = 73
    quota.current.windows[0].freshness = "stale"
    let overview = OverviewPresentation(OverviewResponses(
        usage: base.usage,
        quota: quota,
        sessions: base.sessions,
        projects: base.projects,
        health: base.health
    ))
    guard let summary = StatusBarQuotaPresentation(overview) else {
        throw TestFailure.mismatch("stale last-known-good status bar summary was unavailable")
    }

    try expect(
        summary.dataState == .stale
            && summary.accessibilityLabel.hasSuffix("，显示上次可信额度"),
        "status bar summary must retain the value while naming its stale trust state"
    )
}

private func testMainWindowLayoutPrefersFullOverviewWithoutLeavingTheScreen() throws {
    let spacious = MainWindowLayout.initialContentSize(
        visibleFrameWidth: 1_920,
        visibleFrameHeight: 1_080,
        frameChromeWidth: 0,
        frameChromeHeight: 52
    )
    try expect(
        spacious == MainWindowContentSize(width: 1_440, height: 900),
        "a spacious screen must open the complete 1440x900 overview"
    )

    let compact = MainWindowLayout.initialContentSize(
        visibleFrameWidth: 1_280,
        visibleFrameHeight: 800,
        frameChromeWidth: 0,
        frameChromeHeight: 52
    )
    try expect(
        compact == MainWindowContentSize(width: 1_280, height: 748),
        "a compact screen must constrain the window to its visible frame"
    )
}

private func testWeeklyQuotaUsageRequestUsesExactWindowStart() throws {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "Asia/Shanghai")!
    let evaluatedAtMS: Int64 = 1_753_056_000_000
    let resetAtMS: Int64 = 1_753_059_600_000

    var shortWindow = Codexpulse_Core_V1_CurrentWindow()
    shortWindow.windowKind = "primary"
    shortWindow.windowMinutes = 300
    shortWindow.resetsAtMs = evaluatedAtMS + 60_000
    var weeklyWindow = Codexpulse_Core_V1_CurrentWindow()
    weeklyWindow.windowKind = "secondary"
    weeklyWindow.limitID = "codex"
    weeklyWindow.windowMinutes = 10_080
    weeklyWindow.resetsAtMs = resetAtMS
    var modelWeeklyWindow = weeklyWindow
    modelWeeklyWindow.limitID = "codex_spark"
    modelWeeklyWindow.limitName = "GPT-5.3-Codex-Spark"
    modelWeeklyWindow.resetsAtMs = resetAtMS + 86_400_000
    var quota = Codexpulse_Core_V1_QuotaCurrentResponse()
    quota.current.evaluatedAtMs = evaluatedAtMS
    quota.current.windows = [shortWindow, modelWeeklyWindow, weeklyWindow]

    guard let request = OverviewRequestSet.weeklyUsageRequest(quota: quota, calendar: calendar) else {
        throw TestFailure.mismatch("weekly quota usage request was unavailable")
    }
    try expect(request.hasExactRange, "weekly usage request must use an exact UTC range")
    try expect(
        request.exactRange.startAtMs == resetAtMS - 10_080 * 60_000,
        "weekly usage must prefer the general limit when several seven-day windows exist"
    )
    try expect(
        request.exactRange.endAtMs == evaluatedAtMS, "weekly usage end must use quota evaluation time")
    try expect(
        request.exactRange.timeZone == "Asia/Shanghai", "weekly usage must keep reporting timezone")
    try expect(request.granularity == "day", "weekly usage trend must remain daily")

    weeklyWindow.clearResetsAtMs()
    quota.current.windows = [weeklyWindow]
    try expect(
        OverviewRequestSet.weeklyUsageRequest(quota: quota, calendar: calendar) == nil,
        "weekly usage must not invent a range when reset time is unknown"
    )
}

private func testOverviewRangeResolutionDrivesEveryContentRequest() throws {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "Asia/Shanghai")!
    let now = Date(timeIntervalSince1970: 1_753_056_000)
    let evaluatedAtMS = Int64(now.timeIntervalSince1970 * 1_000)
    let resetAtMS = evaluatedAtMS + 3_600_000
    var weeklyWindow = Codexpulse_Core_V1_CurrentWindow()
    weeklyWindow.windowMinutes = 10_080
    weeklyWindow.resetsAtMs = resetAtMS
    var quota = Codexpulse_Core_V1_QuotaCurrentResponse()
    quota.current.evaluatedAtMs = evaluatedAtMS
    quota.current.windows = [weeklyWindow]

    let weekly = OverviewRequestSet.resolveRange(
        .quotaWeek, quota: quota, now: now, calendar: calendar)
    try expect(weekly.effectivePreset == .quotaWeek, "weekly quota range must remain selected")
    try expect(!weekly.fellBackFromQuotaWeek, "valid weekly quota must not fall back")
    try expect(
        weekly.startAtMS == resetAtMS - 10_080 * 60_000,
        "weekly quota range must start at its authoritative boundary")
    try expect(weekly.endAtMS == evaluatedAtMS, "weekly quota range must end at evaluation time")
    try expect(weekly.granularity == "day", "weekly quota trend must stay daily")

	var monthlyWindow = Codexpulse_Core_V1_CurrentWindow()
	monthlyWindow.limitID = "cursor.models"
	monthlyWindow.windowMinutes = 44_640
	monthlyWindow.resetsAtMs = resetAtMS
	quota.current.windows = [monthlyWindow]
	let monthly = OverviewRequestSet.resolveRange(
		.quotaMonth, quota: quota, now: now, calendar: calendar)
	try expect(monthly.effectivePreset == .quotaMonth, "Cursor monthly quota range must remain selected")
	try expect(
		monthly.startAtMS == resetAtMS - 44_640 * 60_000,
		"Cursor monthly quota range must start at its authoritative Dashboard boundary")
	try expect(monthly.endAtMS == evaluatedAtMS, "Cursor monthly quota range must end at evaluation time")
	try expect(monthly.granularity == "day", "Cursor monthly quota trend must stay daily")

	var grokBotWindow = Codexpulse_Core_V1_CurrentWindow()
	grokBotWindow.limitID = "cursor.grok_bot"
	grokBotWindow.windowMinutes = 10_080
	grokBotWindow.resetsAtMs = evaluatedAtMS + 2 * 24 * 60 * 60 * 1_000
	quota.current.windows = [monthlyWindow, grokBotWindow]
	let mixedMonthly = OverviewRequestSet.resolveRange(
		.quotaMonth, quota: quota, now: now, calendar: calendar)
	try expect(
		mixedMonthly.startAtMS == monthly.startAtMS && mixedMonthly.endAtMS == monthly.endAtMS,
		"a Grok Bot weekly window must not change the Cursor Overview monthly exact range")
	let mixedWeekly = OverviewRequestSet.resolveRange(
		.quotaWeek, quota: quota, now: now, calendar: calendar)
	try expect(
		mixedWeekly.fellBackFromQuotaWeek && mixedWeekly.effectivePreset == .sevenDays,
		"Cursor Grok Bot must not be treated as the Codex/Grok weekly analysis range")

    let requests = OverviewRequestSet.content(range: weekly)
    try expect(requests.usage.exactRange.startAtMs == weekly.startAtMS, "usage range start")
    try expect(
        requests.usage.includeActivityDistribution,
        "overview usage must request the current-range activity distribution")
    try expect(requests.sessions.query.exactTimeRange.startAtMs == weekly.startAtMS, "session range start")
    try expect(requests.projects.query.exactTimeRange.startAtMs == weekly.startAtMS, "project range start")
    try expect(requests.invocationUsage.range.startAtMs == weekly.startAtMS, "invocation range start")
    try expect(requests.sessions.query.page.limit == 5, "overview sessions must stay bounded")
    try expect(requests.projects.query.page.limit == 5, "overview projects must stay bounded")
    try expect(
        requests.invocationUsage.topLimit == 5
            && requests.invocationUsage.sourceClass == "all"
            && requests.invocationUsage.granularity == weekly.granularity,
        "overview invocation profile must stay bounded, all-source, and range-aligned"
    )
    try expect(requests.sessions.query.sort.first?.field == "totalTokens", "sessions sort by Token")
    try expect(requests.projects.query.sort.first?.field == "totalTokens", "projects sort by Token")

    let today = OverviewRequestSet.resolveRange(.today, quota: quota, now: now, calendar: calendar)
    try expect(today.granularity == "hour", "today trend must use hourly aggregation")
    try expect(today.endAtMS == evaluatedAtMS, "today range must end now")

    let fallback = OverviewRequestSet.resolveRange(
        .quotaWeek, quota: .init(), now: now, calendar: calendar)
    try expect(fallback.effectivePreset == .sevenDays, "missing quota week must fall back to seven days")
    try expect(fallback.fellBackFromQuotaWeek, "weekly fallback must remain explicit")
	let monthlyFallback = OverviewRequestSet.resolveRange(
		.quotaMonth, quota: .init(), now: now, calendar: calendar)
	try expect(
		monthlyFallback.effectivePreset == .thirtyDays,
		"missing Cursor monthly quota must explicitly fall back to the last 30 days")
}

private func testLaunchConfigurationBoundaries() throws {
    do {
        _ = try AppLaunchConfiguration(
            helperExecutablePath: "/usr/bin/true",
            runtimeDirectory: "/private/tmp/cp-safe/../escape"
        )
        throw TestFailure.mismatch("runtime path traversal was accepted")
    } catch AppLaunchConfigurationError.runtimeDirectoryUnavailable {
        // Expected.
    }
    let parsed = try AppLaunchConfiguration.parse(
        arguments: [
            "codex-pulse-app",
            "-psn_0_12345",
            "--helper", "/usr/bin/true",
            "--runtime-directory", "/private/tmp/cp-test-launch",
            "--skip-cursor-provider-smoke",
        ]
    )
    try expect(
        parsed.helperExecutablePath == "/usr/bin/true", "LaunchServices argument must be ignored")
    try expect(
        parsed.cursorProviderSmoke == false,
        "isolated UI smoke must be able to skip the real Cursor provider contract"
    )

	for bundleIdentifier: String? in ["com.sisyphussq.codex-pulse.development", nil] {
		for arguments in [
			["codex-pulse-app", "--helper", "/usr/bin/true"],
			[
				"codex-pulse-app", "--helper", "/usr/bin/true",
				"--runtime-directory", FileManager.default.homeDirectoryForCurrentUser
					.appendingPathComponent("Library/Application Support/Codex Pulse/runtime").path,
			],
		] {
			do {
				_ = try AppLaunchConfiguration.parse(
					arguments: arguments,
					bundleURL: URL(fileURLWithPath: "/private/tmp/not-an-app-bundle"),
					bundleIdentifier: bundleIdentifier
				)
				throw TestFailure.mismatch("non-product App accepted the installed product runtime")
			} catch AppLaunchConfigurationError.runtimeDirectoryUnavailable {
				// Expected.
			}
		}
	}
	let development = try AppLaunchConfiguration.parse(
		arguments: [
			"codex-pulse-app", "--helper", "/usr/bin/true",
			"--runtime-directory", "/private/tmp/cp-development-launch",
		],
		bundleIdentifier: "com.sisyphussq.codex-pulse.development"
	)
	try expect(
		development.runtimeDirectory == "/private/tmp/cp-development-launch",
		"development App must accept an explicitly isolated runtime"
	)
}

private func testLaunchConfigurationUsesPersistentProductDefaults() throws {
    let expectedRuntime = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("Library", isDirectory: true)
        .appendingPathComponent("Application Support", isDirectory: true)
        .appendingPathComponent("Codex Pulse", isDirectory: true)
        .appendingPathComponent("runtime", isDirectory: true)
        .path
    let parsed = try AppLaunchConfiguration.parse(
        arguments: [
            "codex-pulse-app",
            "--helper", "/usr/bin/true",
		],
		bundleIdentifier: "com.sisyphussq.codexpulse"
    )

    try expect(
        parsed.runtimeDirectory == expectedRuntime,
        "ordinary App launch must reuse the private persistent runtime")
    try expect(
        !parsed.clientVersion.isEmpty && parsed.clientVersion != "dev",
        "ordinary App launch must send product metadata instead of dev")
    try expect(
        parsed.cursorProviderSmoke,
        "ordinary App launch must retain the Cursor provider smoke contract"
    )
    _ = try AppLaunchConfiguration(
        helperExecutablePath: "/usr/bin/true",
        runtimeDirectory: expectedRuntime
    )
}

private func testNormalLifecycleAndShutdown() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.setStateSink { state in await recorder.append(state) }

    await runtime.start()
    var phases = await recorder.snapshot()
    try expect(phases.contains("starting"), "runtime must expose starting")
    try expect(phases.contains("handshaking"), "runtime must expose handshaking")
    try expect(phases.contains("loading_overview"), "runtime must expose overview loading")
    try expect(phases.last == "normal", "runtime must reach normal")

    let actionReceipt = try await runtime.runRuntimeAction(.reconcile)
    try expect(
        actionReceipt.action == "reconcile", "runtime action must use the generated Core receipt")

    await runtime.applicationWillResignActive()
    let usageCallsBeforeActivation = await core.recordedCalls().filter { $0 == "usage" }.count
    await runtime.applicationDidBecomeActive()
    let usageCallsAfterActivation = await core.recordedCalls().filter { $0 == "usage" }.count
    try expect(
        usageCallsAfterActivation == usageCallsBeforeActivation,
        "application activation must reuse the invalidation stream instead of refreshing Overview"
    )
    await runtime.prepareForSleep()
    await runtime.applicationDidBecomeActive()
    await runtime.resumeAfterWake()
    let calls = await core.recordedCalls()
    try expect(
        calls.contains("lifecycle:application_did_become_active"), "active lifecycle must reach Core")
    try expect(
        calls.filter { $0 == "lifecycle:application_did_become_active" }.count == 2,
        "active-before-wake must be replayed after stream recovery"
    )
    try expect(calls.contains("lifecycle:system_will_sleep"), "sleep lifecycle must reach Core")
    try expect(calls.contains("lifecycle:system_did_wake"), "wake lifecycle must reach Core")
    try expect(calls.contains("runtime_action:reconcile"), "confirmed runtime action must reach Core")

    let outcome = await runtime.shutdown()
    try expect(outcome == .clean, "normal shutdown must read back clean Helper exit")
    phases = await recorder.snapshot()
    try expect(phases.suffix(2) == ["shutting_down", "stopped"], "shutdown state order")
    let shutdownCalls = await core.recordedCalls()
    try expect(shutdownCalls.contains("shutdown:client_exit"), "Shutdown RPC must run")
}

private func testRecoveryAndRestartRequired() async throws {
    var bootstrap = Codexpulse_Core_V1_BootstrapResponse()
    bootstrap.mode = "recovery"
    bootstrap.recovery.version = "migration-recovery-v1"
    bootstrap.recovery.phase = "failed"
    bootstrap.recovery.stage = "migrate"
    bootstrap.recovery.code = "schema_future"
    var receipt = Codexpulse_Core_V1_MigrationRecoveryReceipt()
    receipt.restartRequired = true
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: bootstrap, recoveryReceipt: receipt, responses: makeResponses())
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.setStateSink { state in await recorder.append(state) }

    await core.setBootstrapDelay(.milliseconds(80))
    let start = Task { await runtime.start() }
    try await waitUntil("recovery bootstrap in flight") {
        await core.recordedCalls().contains("bootstrap")
    }
    await runtime.applicationDidBecomeActive()
    await start.value
    let recoveryPhases = await recorder.snapshot()
    try expect(recoveryPhases.last == "recovery", "recovery Bootstrap must block Overview")
    let callsBeforeRetry = await core.recordedCalls()
    try expect(!callsBeforeRetry.contains("usage"), "recovery must not issue normal Overview RPCs")
    try expect(
        !callsBeforeRetry.contains("lifecycle:application_did_become_active"),
        "pending active must not bypass recovery Bootstrap"
    )
    await runtime.retryRecovery()
    let retryPhases = await recorder.snapshot()
    try expect(
        retryPhases.last == "restart_required", "recovery receipt must expose restart required")
    _ = await runtime.shutdown()
}

private func testStaleAndUnavailable() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.setStateSink { state in await recorder.append(state) }
    await runtime.start()
    await core.setOverviewFailure(true)
    await runtime.refresh()
    let stalePhases = await recorder.snapshot()
    try expect(stalePhases.last == "stale", "refresh failure with snapshot must be stale")
    _ = await runtime.shutdown()

    let failedSupervisor = FakeSupervisor(startFailure: true)
    let failedRecorder = StateRecorder()
    let failedRuntime = AppRuntime(supervisor: failedSupervisor, clientFactory: { _ in core })
    await failedRuntime.setStateSink { state in await failedRecorder.append(state) }
    await failedRuntime.start()
    let unavailablePhases = await failedRecorder.snapshot()
    try expect(unavailablePhases.last == "unavailable", "startup failure must be unavailable")
}

@MainActor
private func testUnavailableRecoveryRefreshesOpenForegroundSurfaces() async throws {
    let suiteName = "CodexPulseAppTests.UnavailableRecovery.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("unavailable recovery defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.prepareUnavailableOverviewRecovery()
    await core.setOverviewDelay(.milliseconds(80))
    let model = AppModel(runtime: AppRuntime(
        supervisor: FakeSupervisor(),
        clientFactory: { _ in core }
    ), providerDefaults: defaults)
    let mainWindow = ForegroundSurfaceRecorder()
    let statusPopover = ForegroundSurfaceRecorder()
    var cancellables: Set<AnyCancellable> = []
    model.$state.sink { state in
        Task { await mainWindow.append(state) }
    }.store(in: &cancellables)
    model.statusStore.$fallbackPhase.sink { phase in
        Task { await statusPopover.appendStatusPhase(phase) }
    }.store(in: &cancellables)
    model.statusStore.$statusOverviewState.sink { state in
        Task { await statusPopover.appendStatusOverview(state.value) }
    }.store(in: &cancellables)

    model.start()
    try await waitUntil("initial unavailable quota is in flight") {
        await core.overviewBarrierWaiterCount() == 1
    }
    await core.releaseNextOverviewBarrierWaiter()
    try await waitUntil("initial unavailable Overview sections are in flight") {
        await core.overviewBarrierWaiterCount() == 7
    }
    await core.publishOverviewInvalidations(count: 3, recovered: true)
    await core.releaseOverviewBarrier()

    try await waitUntil("main window observes unavailable before recovery") {
        await mainWindow.observedUnavailable()
    }
    try await waitUntil("status Popover observes unavailable before recovery") {
        await statusPopover.observedUnavailable()
    }
    try await waitUntil("main window receives recovered Overview") {
        await mainWindow.latestOverviewTimestamp() != nil
    }
    try await waitUntil("status Popover receives recovered Overview") {
        await statusPopover.latestOverviewTimestamp() != nil
    }
    let stats = await core.overviewRecoveryStats()
    try expect(
        stats.usageCalls == 2,
        "coalesced recovery invalidations must schedule one shared page and status recovery"
    )
    try expect(
        stats.completedUsageCalls == 2,
        "recovered page and status overviews must complete before foreground success is asserted"
    )
    try expect(
        stats.maximumConcurrentUsageCalls == 1,
        "recovery refresh must not overlap the unavailable Overview request"
    )
    try expect(model.presentation != nil, "recovered Overview must become the shared AppModel truth")
    withExtendedLifetime(cancellables) {}
    _ = await model.shutdown()
}

@MainActor
private func testRecoveryDuringDisconnectedStreamRefreshesAfterReconnectWithoutReplay() async throws {
    let suiteName = "CodexPulseAppTests.DisconnectedRecovery.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("disconnected recovery defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.prepareUnavailableOverviewRecovery()
    await core.prepareReconnectWithoutInvalidationReplay()
    let model = AppModel(runtime: AppRuntime(
        supervisor: FakeSupervisor(),
        clientFactory: { _ in core }
    ), providerDefaults: defaults)
    let mainWindow = ForegroundSurfaceRecorder()
    let statusPopover = ForegroundSurfaceRecorder()
    var cancellables: Set<AnyCancellable> = []
    model.$state.sink { state in
        Task { await mainWindow.append(state) }
    }.store(in: &cancellables)
    model.statusStore.$fallbackPhase.sink { phase in
        Task { await statusPopover.appendStatusPhase(phase) }
    }.store(in: &cancellables)
    model.statusStore.$statusOverviewState.sink { state in
        Task { await statusPopover.appendStatusOverview(state.value) }
    }.store(in: &cancellables)

    model.start()
    try await waitUntil("disconnected recovery quota is in flight") {
        await core.overviewBarrierWaiterCount() == 1
    }
    await core.releaseNextOverviewBarrierWaiter()
    try await waitUntil("disconnected recovery Overview sections are in flight") {
        await core.overviewBarrierWaiterCount() == 7
    }
    await core.releaseOverviewBarrier()
    try await waitUntil("disconnected recovery starts unavailable") {
        let stats = await core.overviewRecoveryStats()
        let mainUnavailable = await mainWindow.observedUnavailable()
        let popoverUnavailable = await statusPopover.observedUnavailable()
        return stats.completedUsageCalls == 1 && mainUnavailable && popoverUnavailable
    }
    try await waitUntil("initial invalidation stream can disconnect") {
        await core.initialStreamDisconnectWaiterCount() == 1
    }

    await core.disconnectInitialInvalidationStream()
    try await waitUntil("replacement invalidation stream waits before ready") {
        let streamCalls = await core.invalidationStreamCallCount()
        let readinessWaiters = await core.reconnectStreamReadinessWaiterCount()
        return streamCalls == 2 && readinessWaiters == 1
    }
    await core.setOverviewFailure(false)
    await core.releaseReconnectStreamReadiness()

    try await waitUntil("main window refreshes after reconnect without replay") {
        await mainWindow.latestOverviewTimestamp() != nil
    }
    try await waitUntil("status Popover refreshes after reconnect without replay") {
        await statusPopover.latestOverviewTimestamp() != nil
    }
    let stats = await core.overviewRecoveryStats()
    try expect(
        stats.usageCalls == 2 && stats.completedUsageCalls == 2,
        "stream ready after a disconnected recovery must complete the shared page and status recovery"
    )
    try expect(
        stats.maximumConcurrentUsageCalls == 1,
        "reconnect recovery refresh must remain serial"
    )
    try expect(model.presentation != nil, "reconnect recovery must update shared AppModel truth")
    withExtendedLifetime(cancellables) {}
    _ = await model.shutdown()
}

@MainActor
private func testInitialInFlightReconnectQueuesOneRecoveryRefresh() async throws {
    let suiteName = "CodexPulseAppTests.InFlightReconnect.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("in-flight reconnect defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.prepareUnavailableOverviewRecovery()
    await core.prepareReconnectWithoutInvalidationReplay()
    let model = AppModel(runtime: AppRuntime(
        supervisor: FakeSupervisor(),
        clientFactory: { _ in core }
    ), providerDefaults: defaults)
    let mainWindow = ForegroundSurfaceRecorder()
    let statusPopover = ForegroundSurfaceRecorder()
    var cancellables: Set<AnyCancellable> = []
    model.$state.sink { state in
        Task { await mainWindow.append(state) }
    }.store(in: &cancellables)
    model.statusStore.$fallbackPhase.sink { phase in
        Task { await statusPopover.appendStatusPhase(phase) }
    }.store(in: &cancellables)
    model.statusStore.$statusOverviewState.sink { state in
        Task { await statusPopover.appendStatusOverview(state.value) }
    }.store(in: &cancellables)

    model.start()
    try await waitUntil("initial unavailable quota is in flight before reconnect") {
        await core.overviewBarrierWaiterCount() == 1
    }
    await core.releaseNextOverviewBarrierWaiter()
    try await waitUntil("initial unavailable Overview sections are in flight before reconnect") {
        await core.overviewBarrierWaiterCount() == 7
    }
    try await waitUntil("initial stream can disconnect during the first Overview") {
        await core.initialStreamDisconnectWaiterCount() == 1
    }
    await core.disconnectInitialInvalidationStream()
    try await waitUntil("replacement stream waits while the first Overview remains in flight") {
        await core.reconnectStreamReadinessWaiterCount() == 1
    }
    await core.setOverviewFailure(false)
    await core.releaseReconnectStreamReadiness()
    try await waitUntil("replacement stream becomes ready before the first Overview completes") {
        await core.readyInvalidationStreamCallCount() == 2
    }
    await core.releaseOverviewBarrier()

    try await waitUntil("first captured Overview failure reaches the main window") {
        await mainWindow.observedUnavailable()
    }
    try await waitUntil("first captured Overview failure reaches the status Popover") {
        await statusPopover.observedUnavailable()
    }
    try await waitUntil("reconnect follow-up updates the main window without replay") {
        await mainWindow.latestOverviewTimestamp() != nil
    }
    try await waitUntil("reconnect follow-up updates the status Popover without replay") {
        await statusPopover.latestOverviewTimestamp() != nil
    }
    try await waitUntil("shared usage refresh completes after in-flight reconnect") {
        let stats = await core.overviewRecoveryStats()
        return stats.usageCalls >= 2 && stats.completedUsageCalls >= 2
    }
    let stats = await core.overviewRecoveryStats()
    try expect(
        stats.usageCalls == 2 && stats.completedUsageCalls == 2,
        "reconnect after the first Overview starts must complete one shared page and status follow-up, got usage=\(stats.usageCalls) completed=\(stats.completedUsageCalls)"
    )
    try expect(
        stats.maximumConcurrentUsageCalls == 1,
        "reconnect recovery must not overlap the first Overview request"
    )
    try expect(
        model.presentation != nil,
        "the reconnect follow-up must publish successful shared AppModel truth"
    )
    withExtendedLifetime(cancellables) {}
    _ = await model.shutdown()
}

private func testReadyJitterBeforeInitialCoreQueryCompletesOneOverview() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.prepareReconnectWithoutInvalidationReplay()
    await core.setReconnectReadySignalCount(2)
    let loadingBarrier = LoadingStateBarrier()
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    await runtime.setStateSink { state in
        await loadingBarrier.accept(state)
    }

    let start = Task { await runtime.start() }
    try await waitUntil("loading state sink blocks before the first Core query") {
        await loadingBarrier.isBlocking()
    }
    var stats = await core.overviewRecoveryStats()
    var overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        stats.usageCalls == 0 && overviewCoreCalls == 0,
        "blocking the loading sink must keep the first Core Overview query unstarted"
    )
    try await waitUntil("initial stream can disconnect during the loading-state window") {
        await core.initialStreamDisconnectWaiterCount() == 1
    }
    await core.disconnectInitialInvalidationStream()
    try await waitUntil("replacement stream waits before repeated ready signals") {
        await core.reconnectStreamReadinessWaiterCount() == 1
    }
    await core.releaseReconnectStreamReadiness()
    try await waitUntil("replacement and repeated ready signals arrive before the first Core query") {
        await core.readyInvalidationStreamCallCount() == 3
    }
    stats = await core.overviewRecoveryStats()
    overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        stats.usageCalls == 0 && overviewCoreCalls == 0,
        "ready jitter while loading is blocked must not start a Core query through reentrancy"
    )

    await loadingBarrier.release()
    await start.value
    stats = await core.overviewRecoveryStats()
    try expect(
        stats.usageCalls == 1 && stats.completedUsageCalls == 1,
        "ready jitter before Core admission must complete exactly one Overview"
    )
    try expect(
        stats.maximumConcurrentUsageCalls == 1,
        "ready jitter before Core admission must preserve Overview single-flight"
    )
    _ = await runtime.shutdown()
}

private func testInvalidationDuringLoadingAdmissionCompletesOneOverview() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let loadingBarrier = LoadingStateBarrier()
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    await runtime.setStateSink { state in await loadingBarrier.accept(state) }

    let start = Task { await runtime.start() }
    try await waitUntil("loading blocks before invalidation admission") {
        await loadingBarrier.isBlocking()
    }
    var overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        overviewCoreCalls == 0,
        "loading barrier must precede every Overview Core query"
    )

    let invalidationCompleted = CompletionFlag()
    let invalidation = Task {
        await core.publishOverviewInvalidations(count: 1, recovered: false)
        await invalidationCompleted.markCompleted()
    }
    try await waitUntil("invalidation either coalesces or reaches the blocked loading sink") {
        let entryCount = await loadingBarrier.entryCount()
        let completed = await invalidationCompleted.isCompleted()
        return entryCount == 2 || completed
    }
    overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        overviewCoreCalls == 0,
        "invalidation during loading admission must not start a Core query early"
    )

    await loadingBarrier.release()
    await invalidation.value
    await start.value
    let stats = await core.overviewRecoveryStats()
    try expect(
        stats.usageCalls == 1 && stats.completedUsageCalls == 1,
        "invalidation before Core admission must share exactly one Overview"
    )
    try expect(
        stats.maximumConcurrentUsageCalls == 1,
        "invalidation before Core admission must preserve single-flight"
    )
    _ = await runtime.shutdown()
}

private func testSecondManualRefreshDuringLoadingAdmissionCompletesOneOverview() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let loadingBarrier = LoadingStateBarrier()
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    await runtime.setStateSink { state in await loadingBarrier.accept(state) }

    let start = Task { await runtime.start() }
    try await waitUntil("loading blocks before the second manual refresh") {
        await loadingBarrier.isBlocking()
    }
    var overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        overviewCoreCalls == 0,
        "manual refresh race must begin before every Overview Core query"
    )

    let secondRefreshCompleted = CompletionFlag()
    let secondRefresh = Task {
        await runtime.refresh()
        await secondRefreshCompleted.markCompleted()
    }
    try await waitUntil("second refresh either coalesces or reaches the blocked loading sink") {
        let entryCount = await loadingBarrier.entryCount()
        let completed = await secondRefreshCompleted.isCompleted()
        return entryCount == 2 || completed
    }
    overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        overviewCoreCalls == 0,
        "second refresh during loading admission must not start a Core query early"
    )

    await loadingBarrier.release()
    await secondRefresh.value
    await start.value
    let stats = await core.overviewRecoveryStats()
    try expect(
        stats.usageCalls == 1 && stats.completedUsageCalls == 1,
        "concurrent manual refresh before Core admission must share exactly one Overview"
    )
    try expect(
        stats.maximumConcurrentUsageCalls == 1,
        "concurrent manual refresh before Core admission must preserve single-flight"
    )
    _ = await runtime.shutdown()
}

private func testRangeChangeDuringLoadingAdmissionReplacesOldRefresh() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let loadingBarrier = LoadingStateBarrier()
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    await runtime.setStateSink { state in await loadingBarrier.accept(state) }

    let start = Task { await runtime.start() }
    try await waitUntil("loading blocks before the range change") {
        await loadingBarrier.isBlocking()
    }
    let rangeRefreshCompleted = CompletionFlag()
    let rangeRefresh = Task {
        await runtime.refresh(range: .sevenDays)
        await rangeRefreshCompleted.markCompleted()
    }
    try await waitUntil("range refresh either reserves or reaches the blocked loading sink") {
        let entryCount = await loadingBarrier.entryCount()
        let completed = await rangeRefreshCompleted.isCompleted()
        return entryCount == 2 || completed
    }
    let overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        overviewCoreCalls == 0,
        "range change during loading admission must cancel before Core query"
    )

    await loadingBarrier.release()
    await rangeRefresh.value
    await start.value
    let stats = await core.overviewRecoveryStats()
    let overviewBatches = await core.overviewBatchCallCount()
    try expect(
        overviewBatches == 1 && stats.usageCalls == 2 && stats.completedUsageCalls == 2,
        "range change must replace the old admission with exactly one Overview"
    )
    _ = await runtime.shutdown()
}

private func testCancelDuringLoadingAdmissionPreventsCoreQuery() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let loadingBarrier = LoadingStateBarrier()
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    await runtime.setStateSink { state in
        await recorder.append(state)
        await loadingBarrier.accept(state)
    }

    let start = Task { await runtime.start() }
    try await waitUntil("loading blocks before cancel") {
        await loadingBarrier.isBlocking()
    }
    await runtime.cancelRefresh()
    var overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        overviewCoreCalls == 0,
        "cancel during loading admission must happen before every Core query"
    )

    await loadingBarrier.release()
    await start.value
    overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        overviewCoreCalls == 0,
        "cancelled loading admission must never start an Overview query"
    )
    let phases = await recorder.snapshot()
    try expect(phases.last == "cancelled", "late loading completion must not overwrite cancel")
    try expect(
        !phases.contains("normal") && !phases.contains("partial") && !phases.contains("unavailable"),
        "cancelled loading admission must not publish fresh or unavailable data"
    )
    _ = await runtime.shutdown()
}

private func testSleepDuringLoadingAdmissionPreventsCoreQuery() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let loadingBarrier = LoadingStateBarrier()
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.setStateSink { state in
        await recorder.append(state)
        await loadingBarrier.accept(state)
    }

    let start = Task { await runtime.start() }
    try await waitUntil("loading blocks before sleep") {
        await loadingBarrier.isBlocking()
    }
    await runtime.prepareForSleep()
    var overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        overviewCoreCalls == 0,
        "sleep during loading admission must happen before every Core query"
    )

    await loadingBarrier.release()
    await start.value
    overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        overviewCoreCalls == 0,
        "sleeping runtime must not admit the stale loading refresh"
    )
    let phases = await recorder.snapshot()
    try expect(
        !phases.contains("normal") && !phases.contains("partial") && !phases.contains("unavailable"),
        "sleeping runtime must not publish a late Overview result"
    )
    let counts = await supervisor.counts()
    try expect(counts == (1, 0), "sleep admission cancellation must preserve the Helper")
    _ = await runtime.shutdown()
}

private func testShutdownDuringLoadingAdmissionKeepsStoppedTerminal() async throws {
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let loadingBarrier = LoadingStateBarrier()
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    await runtime.setStateSink { state in
        await recorder.append(state)
        await loadingBarrier.accept(state)
    }

    let start = Task { await runtime.start() }
    try await waitUntil("loading blocks before shutdown") {
        await loadingBarrier.isBlocking()
    }
    let shutdownOutcome = await runtime.shutdown()
    try expect(shutdownOutcome == .clean, "loading admission shutdown must remain clean")
    var overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        overviewCoreCalls == 0,
        "shutdown during loading admission must happen before every Core query"
    )
    var phases = await recorder.snapshot()
    try expect(phases.last == "stopped", "shutdown must publish stopped before releasing loading")

    await loadingBarrier.release()
    await start.value
    overviewCoreCalls = await core.overviewCoreCallCount()
    try expect(
        overviewCoreCalls == 0,
        "stopped runtime must not start a query from stale loading admission"
    )
    phases = await recorder.snapshot()
    try expect(phases.last == "stopped", "late loading completion must not overwrite stopped")
}

@MainActor
private func testUnavailableRecoveryFailureDoesNotPublishSuccess() async throws {
    let suiteName = "CodexPulseAppTests.FailedRecovery.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("failed recovery defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.prepareUnavailableOverviewRecovery()
    let model = AppModel(runtime: AppRuntime(
        supervisor: FakeSupervisor(),
        clientFactory: { _ in core }
    ), providerDefaults: defaults)
    let foreground = ForegroundSurfaceRecorder()
    var cancellables: Set<AnyCancellable> = []
    model.$state.sink { state in
        Task { await foreground.append(state) }
    }.store(in: &cancellables)

    model.start()
    try await waitUntil("failed recovery quota is in flight") {
        await core.overviewBarrierWaiterCount() == 1
    }
    await core.releaseNextOverviewBarrierWaiter()
    try await waitUntil("failed recovery Overview sections are in flight") {
        await core.overviewBarrierWaiterCount() == 7
    }
    await core.publishOverviewInvalidations(count: 2, recovered: false)
    await core.releaseOverviewBarrier()

    try await waitUntil("failed recovery follow-up completes") {
        let stats = await core.overviewRecoveryStats()
        return stats.completedUsageCalls == 2
    }
    try await waitUntil("failed recovery publishes its second unavailable result") {
        await foreground.unavailableCountValue() == 2
    }
    try await sleepForTest(.milliseconds(100))
    let stats = await core.overviewRecoveryStats()
    try expect(
        stats.usageCalls == 2 && stats.completedUsageCalls == 2,
        "failed recovery must stop after one shared page and status follow-up"
    )
    try expect(
        stats.maximumConcurrentUsageCalls == 1,
        "failed recovery follow-up must remain serial"
    )
    let foregroundOverviewTimestamp = await foreground.latestOverviewTimestamp()
    try expect(
        model.presentation == nil && foregroundOverviewTimestamp == nil,
        "failed recovery must not publish an Overview or reuse unavailable data as fresh"
    )
    withExtendedLifetime(cancellables) {}
    _ = await model.shutdown()
}

@MainActor
private func testContractUnavailableCannotRestartLoop() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setHandshakeError(.incompatibleContract(expected: "expected", actual: "actual"))
    let model = AppModel(runtime: AppRuntime(supervisor: supervisor, clientFactory: { _ in core }))
    model.start()
    try await waitUntil("contract unavailable") {
        await MainActor.run {
            if case .unavailable(let notice) = model.state { return !notice.retryable }
            return false
        }
    }
    try expect(
        !model.requiresCoreRestart, "non-retryable contract failure must not be labeled restartable")
    try expect(
        !model.canRefreshOrRestart,
        "non-retryable contract failure must disable refresh/restart actions")
    model.refreshOrRestart()
    try await sleepForTest(.milliseconds(40))
    let counts = await supervisor.counts()
    try expect(counts.0 == 1, "non-retryable contract failure must not start a reconnect loop")
    _ = await model.shutdown()
}

@MainActor
private func testManualOverviewRefreshExposesBusyState() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let model = AppModel(runtime: AppRuntime(supervisor: supervisor, clientFactory: { _ in core }))
    model.start()
    try await waitUntil("manual refresh initial overview") {
        await MainActor.run { model.presentation != nil }
    }

    await core.setOverviewDelay(.milliseconds(120))
    model.refreshOrRestart()

    try expect(
        !model.canRefreshOrRestart, "manual overview refresh must expose a busy state immediately")
    try await waitUntil("manual refresh completes") {
        await MainActor.run { model.canRefreshOrRestart }
    }
    _ = await model.shutdown()
}

private func testShutdownDuringStartup() async throws {
    let supervisor = FakeSupervisor(startDelay: .milliseconds(100))
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.setStateSink { state in await recorder.append(state) }

    let start = Task { await runtime.start() }
    try await sleepForTest(.milliseconds(20))
    let outcome = await runtime.shutdown()
    await start.value

    try expect(outcome == .clean, "startup shutdown without connected Core must be clean")
    let phases = await recorder.snapshot()
    try expect(phases.last == "stopped", "stale startup callback must not overwrite stopped")
    if let stopped = phases.lastIndex(of: "stopped") {
        try expect(
            !phases.suffix(from: phases.index(after: stopped)).contains("cancelled"),
            "no cancelled after stopped")
        try expect(
            !phases.suffix(from: phases.index(after: stopped)).contains("unavailable"),
            "no unavailable after stopped")
    }
}

private func testConcurrentStartIsCoalesced() async throws {
    let supervisor = FakeSupervisor(startDelay: .milliseconds(80))
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })

    let first = Task { await runtime.start() }
    try await sleepForTest(.milliseconds(10))
    await runtime.start()
    await first.value

    let counts = await supervisor.counts()
    try expect(counts.0 == 1, "concurrent start must spawn exactly one Helper")
    _ = await runtime.shutdown()
}

private func testCancelledRefreshCannotOverwriteReplacement() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.setStateSink { state in await recorder.append(state) }
    await runtime.start()

    await core.setOverviewDelay(.milliseconds(100))
    let first = Task { await runtime.refresh() }
    try await sleepForTest(.milliseconds(20))
    await runtime.cancelRefresh()
    await core.setOverviewDelay(.zero)
    await runtime.refresh()
    await first.value

    let phases = await recorder.snapshot()
    try expect(phases.last == "normal", "cancelled refresh must not overwrite its replacement")
    _ = await runtime.shutdown()
}

private func testPendingActiveWaitsForBootstrap() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setHandshakeDelay(.milliseconds(80))
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })

    let start = Task { await runtime.start() }
    try await waitUntil("handshake in flight") {
        await core.recordedCalls().contains("handshake")
    }
    await runtime.applicationDidBecomeActive()
    await start.value

    let calls = await core.recordedCalls()
    guard let bootstrap = calls.firstIndex(of: "bootstrap"),
        let lifecycle = calls.firstIndex(of: "lifecycle:application_did_become_active"),
        let usage = calls.firstIndex(of: "usage")
    else { throw TestFailure.mismatch("pending active calls were not delivered") }
    try expect(bootstrap < usage, "Bootstrap must precede Overview RPCs")
    try expect(bootstrap < lifecycle, "Bootstrap must precede pending active lifecycle")
    _ = await runtime.shutdown()
}

private func testSleepDuringStartupDefersOverviewUntilWake() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setHandshakeDelay(.milliseconds(80))
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.setStateSink { state in await recorder.append(state) }

    let start = Task { await runtime.start() }
    try await waitUntil("sleep startup handshake") {
        await core.recordedCalls().contains("handshake")
    }
    await runtime.prepareForSleep()
    await start.value

    var calls = await core.recordedCalls()
    try expect(
        calls.contains("lifecycle:system_will_sleep"), "startup sleep must reach Core after Bootstrap")
    try expect(!calls.contains("usage"), "startup sleep must defer Overview queries")
    await runtime.resumeAfterWake()
    calls = await core.recordedCalls()
    try expect(calls.contains("lifecycle:system_did_wake"), "startup wake must reach Core")
    try expect(calls.contains("usage"), "wake must load the deferred Overview")
    let phases = await recorder.snapshot()
    try expect(phases.last == "normal", "wake after startup sleep must reach normal")
    _ = await runtime.shutdown()
}

private func testSleepDuringInvalidationReadinessPreservesRuntimeUntilWake() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.prepareInitialStreamReadinessBarrier()
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.setStateSink { state in await recorder.append(state) }

    let start = Task { await runtime.start() }
    try await waitUntil("initial stream readiness is blocked") {
        await core.initialStreamReadinessWaiterCount() == 1
    }
    await runtime.prepareForSleep()
    await core.releaseInitialStreamReadinessBarrier()
    await start.value

    let sleepingCounts = await supervisor.counts()
    try expect(
        sleepingCounts == (1, 0),
        "sleep during initial stream readiness must preserve the existing Helper runtime"
    )
    var calls = await core.recordedCalls()
    try expect(
        calls.contains("lifecycle:system_will_sleep"),
        "readiness-window sleep must notify the existing Helper"
    )
    try expect(!calls.contains("usage"), "readiness-window sleep must defer the first Overview")

    await runtime.resumeAfterWake()
    try await waitUntil("wake after readiness-window sleep completes first Overview") {
        let stats = await core.overviewRecoveryStats()
        return stats.completedUsageCalls == 1
    }
    calls = await core.recordedCalls()
    try expect(
        calls.contains("lifecycle:system_did_wake"),
        "wake must resume the preserved stream lifecycle"
    )
    let phases = await recorder.snapshot()
    try expect(phases.last == "normal", "wake must resume the stream before the deferred first read")
    let awakeCounts = await supervisor.counts()
    try expect(awakeCounts == (1, 0), "wake must reuse the original Helper runtime")
    _ = await runtime.shutdown()
}

private func testSuspendingReadinessPastTimeoutPreservesRuntimeUntilWake() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.prepareInitialStreamReadinessBarrier()
    await core.prepareSystemWillSleepBarrier()
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.setStateSink { state in await recorder.append(state) }

    let start = Task { await runtime.start() }
    try await waitUntil("initial stream readiness waits before suspending") {
        await core.initialStreamReadinessWaiterCount() == 1
    }
    let sleep = Task { await runtime.prepareForSleep() }
    try await waitUntil("systemWillSleep lifecycle remains in flight") {
        await core.systemWillSleepWaiterCount() == 1
    }
    await core.releaseInitialStreamReadinessBarrier()
    try await sleepForTest(.milliseconds(5_200))
    let countsPastReadinessTimeout = await supervisor.counts()

    await core.releaseSystemWillSleepBarrier()
    await sleep.value
    await start.value
    try expect(
        countsPastReadinessTimeout == (1, 0),
        "suspending past stream readiness timeout must preserve the existing Helper"
    )
    let sleepingCounts = await supervisor.counts()
    try expect(sleepingCounts == (1, 0), "completed sleep transition must not stop the Helper")

    await runtime.resumeAfterWake()
    try await waitUntil("wake after prolonged suspending completes the first Overview") {
        let stats = await core.overviewRecoveryStats()
        return stats.completedUsageCalls == 1
    }
    let calls = await core.recordedCalls()
    try expect(
        calls.contains("lifecycle:system_did_wake"),
        "wake must resume the preserved stream after prolonged suspending"
    )
    let phases = await recorder.snapshot()
    try expect(phases.last == "normal", "wake must resume the stream before the first Overview read")
    let awakeCounts = await supervisor.counts()
    try expect(awakeCounts == (1, 0), "wake must reuse the original Helper runtime")
    _ = await runtime.shutdown()
}

private func testWakeBeforeSleepLifecycleCompletionResumesRuntime() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.prepareInitialStreamReadinessBarrier()
    await core.prepareSystemWillSleepBarrier()
    let recorder = StateRecorder()
    let runtime = AppRuntime(supervisor: supervisor, clientFactory: { _ in core })
    await runtime.setStateSink { state in await recorder.append(state) }

    let start = Task { await runtime.start() }
    try await waitUntil("initial stream readiness is blocked before the sleep race") {
        await core.initialStreamReadinessWaiterCount() == 1
    }
    let sleep = Task { await runtime.prepareForSleep() }
    try await waitUntil("systemWillSleep lifecycle is blocked") {
        await core.systemWillSleepWaiterCount() == 1
    }

    await runtime.resumeAfterWake()
    var calls = await core.recordedCalls()
    try expect(
        !calls.contains("lifecycle:system_did_wake"),
        "wake must wait until the in-flight systemWillSleep transition reaches sleeping"
    )
    let statsBeforeWakeRecovery = await core.overviewRecoveryStats()
    try expect(
        statsBeforeWakeRecovery.usageCalls == 0,
        "the first Overview must remain deferred while sleep transition is incomplete"
    )

    await core.releaseInitialStreamReadinessBarrier()
    await start.value
    await core.releaseSystemWillSleepBarrier()
    await sleep.value

    try await waitUntil("deferred wake reconnects the invalidation stream") {
        await core.invalidationStreamCallCount() == 2
    }
    try await waitUntil("deferred wake completes one authoritative Overview") {
        let stats = await core.overviewRecoveryStats()
        return stats.completedUsageCalls == 1
    }
    calls = await core.recordedCalls()
    guard
        let willSleepIndex = calls.firstIndex(of: "lifecycle:system_will_sleep"),
        let didWakeIndex = calls.firstIndex(of: "lifecycle:system_did_wake")
    else {
        throw TestFailure.mismatch("sleep/wake lifecycle calls were not both delivered")
    }
    try expect(
        willSleepIndex < didWakeIndex,
        "an early wake must be delivered after the blocked sleep lifecycle RPC completes"
    )
    let stats = await core.overviewRecoveryStats()
    try expect(
        stats.usageCalls == 1 && stats.completedUsageCalls == 1,
        "the deferred wake must perform the first Overview exactly once"
    )
    let counts = await supervisor.counts()
    try expect(counts == (1, 0), "the sleep race must preserve the original Helper runtime")
    let phases = await recorder.snapshot()
    try expect(phases.last == "normal", "the deferred wake must not leave runtime sleeping")
    _ = await runtime.shutdown()
}

private final class FakeProcessMonitor: HelperProcessMonitoring, @unchecked Sendable {
    private let lock = NSLock()
    private var cancelled = false

    func cancel() {
        lock.lock()
        cancelled = true
        lock.unlock()
    }

    func isCancelled() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        return cancelled
    }
}

private final class ProcessExitHarness: @unchecked Sendable {
    private let lock = NSLock()
    private var callback: (@Sendable () -> Void)?
    private var monitor: FakeProcessMonitor?

    func makeMonitor(
        processID: Int32,
        onExit: @escaping @Sendable () -> Void
    ) -> any HelperProcessMonitoring {
        let monitor = FakeProcessMonitor()
        lock.lock()
        callback = onExit
        self.monitor = monitor
        lock.unlock()
        return monitor
    }

    func triggerExit() {
        lock.lock()
        let callback = callback
        lock.unlock()
        callback?()
    }
}

private func testHelperExitAutomaticallyReconnects() async throws {
    let start = ContinuousClock.now
    var budget = RestartBudget(maxAttempts: 2, window: .seconds(10))
    try expect(budget.consume(now: start), "first restart should fit the budget")
    try expect(budget.consume(now: start.advanced(by: .seconds(4))), "second restart should fit the budget")
    try expect(!budget.consume(now: start.advanced(by: .seconds(9))), "restarts share a sliding window")
    try expect(budget.remainingAttempts(now: start.advanced(by: .seconds(10))) == 1, "only the oldest restart expires")
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let recorder = StateRecorder()
    let exit = ProcessExitHarness()
    let runtime = AppRuntime(
        supervisor: supervisor,
        processMonitorFactory: { processID, onExit in
            exit.makeMonitor(processID: processID, onExit: onExit)
        },
        clientFactory: { _ in core }
    )
    await runtime.setStateSink { state in await recorder.append(state) }
    await runtime.start()
    exit.triggerExit()
    try await waitUntil("automatic Helper recovery") {
        let counts = await supervisor.counts()
        let phases = await recorder.snapshot()
        return counts.0 == 2 && phases.last == "normal"
    }
    let phases = await recorder.snapshot()
    try expect(phases.contains("stale"), "Helper exit must surface stale data while reconnecting")
    let recoveredCounts = await supervisor.counts()
    try expect(recoveredCounts == (2, 1), "Helper exit recovery must start one fresh Helper")
    for expectedStarts in 3...4 {
        exit.triggerExit()
        try await waitUntil("automatic Helper restart within the sliding budget") {
            let starts = await supervisor.counts().0
            let phase = await recorder.snapshot().last
            return starts == expectedStarts && phase == "normal"
        }
    }
    exit.triggerExit()
    try await waitUntil("restart budget exhausted") { await supervisor.counts().1 == 4 }
    try await sleepForTest(.milliseconds(650))
    let finalCounts = await supervisor.counts()
    try expect(finalCounts == (4, 4), "a burst of Helper exits must stop after three automatic retries")
    _ = await runtime.shutdown()
}

@MainActor
private func testHelperExitCannotBecomeFeatureCancelled() async throws {
    let suiteName = "CodexPulseAppTests.HelperExitFeature.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("helper exit feature defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.codex.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setFeatureSessionPlans([
        SessionPagePlan(delay: .zero, response: makeSessionPage(id: "last-good", title: "last good")),
        SessionPagePlan(
            delay: .milliseconds(250), response: makeSessionPage(id: "too-late", title: "too late")),
    ])
    let exit = ProcessExitHarness()
    let runtime = AppRuntime(
        supervisor: FakeSupervisor(),
        processMonitorFactory: { processID, onExit in
            exit.makeMonitor(processID: processID, onExit: onExit)
        },
        clientFactory: { _ in core }
    )
    let model = AppModel(runtime: runtime, providerDefaults: defaults)
    model.start()
    try await waitUntil("feature terminal overview") {
        await MainActor.run { model.presentation != nil }
    }
    model.navigate(to: .sessions)
    try await waitUntil("feature terminal last good") {
        await MainActor.run { model.sessionsState.value?.items.first?.sessionID == "last-good" }
    }
    model.loadSessions(reset: true)
    try await sleepForTest(.milliseconds(20))
    exit.triggerExit()
    try await waitUntil("feature terminal stale state") {
        await MainActor.run {
            if case .stale = model.sessionsState { return true }
            return false
        }
    }
    try expect(
        model.sessionsState.value?.items.first?.sessionID == "last-good",
        "Helper exit must preserve the last good feature snapshot"
    )
    _ = await model.shutdown()
}

private func testShutdownDeadlineForcesHelperStop() async throws {
    let supervisor = FakeSupervisor()
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    await core.setShutdownDelay(.seconds(60))
    let runtime = AppRuntime(
        supervisor: supervisor,
        shutdownRequestTimeout: .milliseconds(40),
        clientFactory: { _ in core }
    )
    await runtime.start()
    let clock = ContinuousClock()
    let started = clock.now
    let outcome = await runtime.shutdown()
    try expect(outcome == .forced, "Shutdown deadline must use forced Helper stop")
    try expect(started.duration(to: clock.now) < .seconds(1), "Shutdown deadline must stay bounded")
}

private func testQuotaRefreshFailurePresentation() throws {
    try expect(AppLocalization.chineseSimplified.text("status.used") == "已用 %@", "Chinese resource bundle must resolve its case-preserved directory")
    var refresh = Codexpulse_Core_V1_CurrentRefresh()
    try expect(QuotaRefreshPresentation.notice(refresh) == nil, "Missing runtime must remain backward compatible")
    refresh.runtime.state = "recoverable"
    refresh.runtime.failureReason = "timeout"
    let recoverable = QuotaRefreshPresentation.notice(refresh, localization: .chineseSimplified) ?? ""
    try expect(recoverable.contains("刷新额度") && recoverable.contains("请求超时"), "Transient stop must offer manual recovery")
    refresh.runtime.state = "blocked"
    refresh.runtime.failureReason = "store_corrupt"
    let blocked = QuotaRefreshPresentation.notice(refresh, localization: .chineseSimplified) ?? ""
    try expect(blocked.contains("检查本地数据") && !blocked.contains("恢复。"), "Permanent protection must not offer unsafe recovery")
    refresh.runtime.state = "running"
    refresh.runtime.diagnosticsDropped = 1
    try expect(QuotaRefreshPresentation.notice(refresh, localization: .englishUS)?.contains("diagnostics") == true, "Diagnostic loss must be visible and localized")
}

@main
struct CodexPulseAppTestMain {
    static func main() async throws {
        if CommandLine.arguments.contains("--agy-account-only") {
            try await testAGYStatusAccountPublishesWithoutPlaceholderFlash()
            try await testStatusProviderRejectsLateResponseFromPreviousSelection()
            try await testStatusProviderReusesTargetCacheWhileRefreshing()
            print("CodexPulseApp AGY account continuity tests passed")
            return
        }
        if CommandLine.arguments.contains("--credits-only") {
            try testPaidCreditsPresentation()
            print("CodexPulseApp Credits presentation tests passed")
            return
        }
        if CommandLine.arguments.contains("--reporting-only") {
            try await testReportingSettingsSafetyAndLateRead()
            print("CodexPulseApp reporting settings tests passed")
            return
        }
        if CommandLine.arguments.contains("--cache-hit-rate-only") {
            try testSessionCacheHitRatePresentation()
            print("CodexPulseApp cache hit rate presentation tests passed")
            return
        }
        if CommandLine.arguments.contains("--tps-only") {
            try testSessionThroughputPresentation()
            print("CodexPulseApp TPS presentation tests passed")
            return
        }
        if CommandLine.arguments.contains("--quota-refresh-only") {
            try testQuotaRefreshFailurePresentation()
            try testStatusBarQuotaPresentationUsesOnlyMatchingPeriodUsage()
            try testStatusBarQuotaDataStateSeparatesRemainingColorFromTrust()
            try testStatusBarQuotaPresentationDescribesLastKnownGoodState()
            try testCodexAccountQuotaWindowCardsUseActualWindows()
            try await testAppRuntimeFirstOverviewPublishDropsPreviousAccountOnBQuota()
            print("CodexPulseApp quota refresh tests passed")
            return
        }
        if CommandLine.arguments.contains("--quota-window-only") {
            try testSegmentedSelectionTransitions()
            try await testDynamicSegmentedSelectorMountedUpdates()
            print("CodexPulseApp dynamic quota window tests passed")
            return
        }
        if CommandLine.arguments.contains("--pricing-only") {
            try testReferencePriceFormattingPreservesPrecisionAndUnknown()
            try testQuotaUsageShowsIndependentReferencePriceCatalogAndBillingBoundary()
            print("CodexPulseApp pricing tests passed")
            return
        }
        try await testAGYStatusAccountPublishesWithoutPlaceholderFlash()
        try testQuotaRefreshFailurePresentation()
        try testCodexAccountRowPresentsLegacyQuotaHistoryActions()
        try testCodexAccountsSettingsSourceContract()
        try testCodexAccountQuotaPageUsesOneRowForCurrentAndHistory()
        try testCodexAccountQuotaWindowCardsUseActualWindows()
        try testQuotaPacePresentationPreservesLinkedHistoryOrigin()
        try testQuotaPaceChartOnlyColorsSeriesEndpoints()
        try await testLegacyQuotaHistoryMutationRequiresAuthoritativeReadback()
        try testPrimaryPagesSmokeSummaryIncludesProjectDetailEvidence()
        try testMainWindowCopyDoesNotExposeImplementationLanguage()
        try testInvocationUsageRequestUsesExactBoundedRange()
        try testInvocationUsageRequestUsesAuthoritativeQuotaWeek()
        try testInvocationTrendBuildsOverlaidBarsForEachTimeBucket()
        try testOverviewInvocationProfilePreservesBoundedHelperRankings()
        try testOverviewInvocationProfileUsesResponsiveIndependentRankings()
        try await testRemovedInvocationPageRestoresOverview()
        try testReferencePriceFormattingPreservesPrecisionAndUnknown()
        try testQuotaUsageShowsIndependentReferencePriceCatalogAndBillingBoundary()
        try testQuotaUsageShowsResponsiveCurrentCodexAccountCard()
        try testOverviewMergesAllOtherProjectUsage()
        try testOverviewLimitsMergedProjectRowsToFive()
        try testOverviewLimitsHighConsumptionSessionsToFive()
        try testWeeklyProjectRankingFailureStaysLocal()
        try testOverviewUsesOneNavigationAndARealTrendChart()
		try testCursorOverviewOmitsDataStatusCard()
		try testCursorQuotaSurfacesUseOfficialMonthlyWindows()
		try testQuotaRefreshControlsCoverEveryProvider()
		try testCursorOverviewTrendAnnotationDoesNotResizeConsumptionCard()
        try testToolbarSeparatesCurrentReloadFromGlobalReload()
        try testWeeklyOverviewTrendUsesDailyAxisAndRangeCopy()
        try testUsageChartStacksModelsWithLocalizedHoverDetails()
        try testUsageTrendChartPresentationAdaptsRangeAndDensity()
        try testSessionTrendPresentationAdaptsGranularityAndReportingTimezone()
        try testSessionThroughputPresentation()
        try testPaidCreditsPresentation()
        try testSessionAndProjectDetailsShareResponsiveThirdWidthSplit()
        try testSessionCacheHitRatePresentation()
        try await testFeatureRefreshRetainsNativeContentIdentity()
        try testEveryTokenChartUsesLocalizedAxisAndAccessibilityUnits()
        try testEveryTokenSurfaceUsesInputOutputBreakdown()
        try testStatusPopoverShowsLocalizedModelDailyTrend()
        try testPopoverHeaderMatchesSessionNestLayoutAndNeutralFocus()
        try testPopoverDismissRuleCoversEveryEventOrigin()
        try testPopoverDismissRuleKeepsModalAndSmokePopoverOpen()
        try testPopoverDismissRuleSuppressesShowAfterStatusItemDismiss()
        try await testPopoverMonitorLifecycleStaysBalancedAcrossRepeatedToggles()
        try await testPopoverMonitorInstallFailureRollsBackAtomically()
        try testPopoverDoesNotRegisterGlobalKeyboardMonitor()
        try testStatusItemClickOrderingKeepsDownAndUpSeparated()
        try testStatusItemPopoverDoesNotFrontMainWindow()
        try testPopoverUsesApplicationDefinedBehaviorWithDelegateClose()
		try testPopoverAccountSummaryShowsSessionNestAccountFieldsOnly()
		try testCursorPopoverShowsLocalAccountAndOmitsTodayActivity()
		try testGrokPopoverShowsAccountAndSubscriptionPlan()
        try testPopoverAccountSummaryDistinguishesEmptyAndUnavailableData()
        try testPopoverAccountSummaryShowsSubscriptionDateLine()
        try testQuotaAccountSummaryRequiresMatchingQuotaBinding()
        try testPopoverAccountSummaryShowsMembershipExpiryNeedsUpdate()
        try testPopoverAccountSummaryRejectsNonCurrentSubscription()
        try testPopoverPrivacyPayloadHidesSubscriptionCanaries()
        try testPopoverScreenshotClipboardTextHidesAccountAndPlan()
        try testPopoverProjectActionUsesExactPublicRepositoryURL()
        try testPopoverProjectActionMakesSystemOpenFailureVisible()
        try testPopoverDoesNotRetainLegacyReleaseLinkUpdater()
        try testPopoverCopyActionStopsWhenSafeScreenshotIsUnavailable()
        try testPopoverCopyActionReportsClipboardFailureWithoutRawFallback()
        try testPopoverCopyActionWritesOneSafeImageAndTextPayload()
        try testPopoverPasteboardWriterUsesOneRealItemForTextAndPNG()
        try testPopoverFullPageCaptureUsesLiveScrollableViewAndRestoresOffset()
        try testPopoverScreenshotUsesLiveViewAndRedactsAccountCapsule()
        try testPopoverWeeklyTrendDoesNotFollowOverviewRange()
        try testTrendSelectionSnapsToNearestRealPoint()
        try testUsageSidebarOrdersInvocationBeforeQuota()
        try await testDashboardSummaryIsIndependentOfProviderSelector()
        try testDashboardSummaryCopyAndAccessibilityAreLocalized()
        try testDashboardSummaryRequestUsesSharedLocalDayRange()
        try testDashboardSummaryTrendLayoutKeepsEndpointBarsInsidePlot()
        try testDashboardSummaryPresentationPreservesCoverageAndDisplayRange()
        try testDashboardDSHRecordedUsageCoverage()
        try testDashboardSummarySeparatesPartialEstimateFromCursorReportedCost()
        try testAPISubscriptionsPageKeepsIndependentProductScope()
        try testAPISubscriptionBalanceTrendPresentationKeepsContinuousExactSamples()
        try testAPISubscriptionActivityCalendarUsesSharedBlueIntensityLevels()
        try testAPISubscriptionCredentialStatusMapsRPCBooleans()
        try testSidebarSettingsUsesSystemRowSpacing()
        try testOverviewHeaderAndBreakdownStayLocaleStable()
        try testLocaleSensitiveControlsAndPopoverCopyStayStable()
        try testSettingsOverviewRangeFallbackMatchesProductOptions()
        try testSettingsExplainsAutomaticDefaultHome()
        try testLoginItemDefaultsToSystemStatusWithoutRegistration()
        try testLoginItemRegistrationAndExternalStatusDrift()
        try testLoginItemRequiresApprovalUsesRegisteredIntent()
        try testLoginItemFailuresRestoreAuthoritativeState()
        try testLoginItemServiceManagementWiringAndCopy()
        try testStatusPillUsesProductCopy()
        try testQuotaResetPresentationFormatsTrustedCurrentYearReset()
        try testQuotaResetPresentationRejectsMissingAndUntrustedFacts()
        try testQuotaResetPresentationUsesTimezoneForYearBoundary()
        try testQuotaResetPresentationIsUsedByEveryQuotaSurface()
        try testStatusItemRefreshReadsCommittedState()
        try testApplicationMenuRegistersNativeCommands()
        try testNativeEditMenuRoutesPasteThroughTheResponderChain()
        try testApplicationMenuSettingsShowsTheExistingSettingsPage()
        try testMainWindowReopenPreservesTheCurrentFeature()
        try testExplicitMainWindowNavigationUsesTheRequestedFeature()
        try testApplicationMenuUpdateUsesSparkleAndObservedHelperPolicy()
        try testSparkleStartsWithoutRacingTheHelperOwnedPolicy()
        try testUpdateInstallationBlocksTerminationAfterUncleanHelperShutdown()
        try testApplicationMenuIsSkippedForSmokeLaunches()
        try testInitialWindowUsesScreenAwarePreferredLayout()
        try testNativeSmokeForcesOverviewTransitionLast()
        try testPopoverUsesWeeklyProjectTokenRanking()
        try testSettingsIntervalsUseAuthoritativeBounds()
        try testOverviewRangeIncludesQuotaWeek()
        try testRequestFactoryAndPresentation()
		try testCursorOverviewSummarySeparatesTodayFromSelectedRange()
        try testResetCreditsInventoryStateSeparatesUnknownFromKnownEmpty()
        try testResetCreditsDetailUsesInventoryState()
        try testTokenActivityRequestUsesAnIndependentRollingYear()
        try testQuotaWindowDisplayResolverDeduplicatesOnlyEquivalentWindows()
        try testOverviewActivityPresentationBuildsTimelineAndCompleteHeatmap()
        try testOverviewActivityHeatmapRenderPlanPrecomputesOrderedCellIntensity()
        try testOverviewActivityAxisTicksKeepDateOnlyAtDayBoundaries()
        try testOverviewActivityAxisTicksUseElapsedTimeAcrossSparseClusters()
        try testOverviewActivityAxisTicksStayInsidePartialHourDomain()
        try testOverviewActivityAxisTicksDeduplicateRoundedPartialHours()
        try testOverviewActivityTimelineResolverSelectsContainingBucketThenNearest()
        try testOverviewActivityTimelineResolverInsetsBarsSymmetrically()
        try testTokenActivityPresentationBuildsCalendarAndStreakStatistics()
        try testTokenActivityPresentationSummarizesKnownLocalFactsFromPartialResponse()
        try testTokenActivityPresentationAnchorsToTheResponseRange()
        try testTokenActivityPresentationRejectsFactsOutsideItsVisibleYear()
        try testTokenActivityCalendarAlignsWeeksAndMonthLabels()
        try testTokenActivityCalendarSeparatesUnknownZeroAndRelativeIntensity()
        try testTokenActivityCardPresentsFiveBoundedMetricsAndDayDetails()
        try testTokenActivityCardLabelsReconciledPartialFactsAsLocalData()
        try testTokenActivityHoverStateTracksOnlyTheCurrentCell()
        try testActivityHeatmapGridLayoutMapsCellsAndRejectsSpacingGaps()
        try testActivityHeatmapSelectionMovesWithoutHundredsOfAccessibilityChildren()
        try await testAppRuntimeLoadsTokenActivityThroughAnIndependentAnnualRequest()
        try await testAppRuntimeKeepsTokenActivityFailureLocal()
        try await testAppRuntimeLoadsOverviewInvocationProfileForTheExactContentRange()
        try await testAppRuntimeKeepsOverviewInvocationFailureLocal()
        try await testAppRuntimeUsesWeeklyQuotaRangeForOverview()
        try await testAppRuntimeLoadsQuotaPaceWithOverview()
        try await testQuotaUsageFeatureReloadsQuotaPace()
        try await testQuotaUsageLoadsAccountSnapshotAndClearsItForOtherProviders()
        try await testQuotaInvalidationsStayWithinTheirProvider()
        try await testCodexQuotaInvalidationKeepsUnrelatedOverviewSections()
        try await testQuotaIndexRefreshKeepsPreviousUsageWithoutInitialSpinner()
        try await testAccountCardsRecoverAfterReadFailureWithoutReloadingQuota()
        try await testAccountCardsDoNotShowPreviousIdentityAfterAccountInvalidation()
        try await testStatusAccountCardRecoversWhenQuotaInitiallyHasOldBinding()
        try await testAccountCardRejectsDelayedOldSnapshotAfterSwitch()
        try testCodexAccountContextRejectsMismatchedQuotaAndAccount()
        try testCodexAccountContextDropsPreviousAccountWhenQuotaChanges()
        try testCodexAccountContextReplacesMismatchedPace()
        try testCodexAccountContextLeavesCursorUnchanged()
        try testCodexPendingAccountPresentationClearsEmail()
        try testCodexProTierPresentation()
        try testQuotaCopyDistinguishesAccountLimitsFromHomeCollection()
        try await testAppRuntimePendingBindingClearsPreviousAccountEmail()
        try await testAppRuntimeKeepsAccountReadOptionalAndRetainsLastSuccess()
        try await testAppRuntimeFirstOverviewPublishDropsPreviousAccountOnBQuota()
        try await testAppRuntimeDiscardsMismatchedAccountRefresh()
        try await testAppRuntimeAccountInvalidationCancelsInFlightAccountAndOverview()
        try await testAppRuntimeAccountInvalidationClearsCodexCacheWhileCursorSelected()
        try await testAppRuntimeABACacheDoesNotReuseOldGeneration()
        try await testAppRuntimeFallsBackWhenWeeklyQuotaIsUnavailable()
        try await testOverviewRangeSelectionRefreshesAllContent()
        try await testConfiguredOverviewRangeSurvivesStartupAndManualSelection()
        try await testOverviewProjectFailureDoesNotHideUsageAndSessions()
        try testQuotaWindowPresentationUsesActualDuration()
        try testOverviewQuotaWindowResolverKeepsEveryAvailableWindowUpToFour()
        try testOverviewQuotaWindowResolverCapsTheStripAtFour()
        try testQuotaPacePresentationExplainsPaceForecastAndEvidence()
        try testQuotaPacePresentationAnchorsSingleUsedObservationAtCycleStart()
        try testQuotaPaceIdealReferenceShapeRunsFromTopLeftToBottomRight()
        try testQuotaPacePlotBorderShapeStaysInsideThePlotArea()
        try testSegmentedSelectionTransitions()
        try await testDynamicSegmentedSelectorMountedUpdates()
        try testQuotaPaceXAxisKeepsBoundaryLabelsWithoutBoundaryGridLines()
        try testEnglishQuotaPaceComparisonPreservesArgumentTypesWhenWordOrderChanges()
        try testQuotaPaceForecastUsesCoarseRelativeUnitsAndHonestFallbacks()
        try testQuotaForecastPresentationIsUsedByOverviewAndStatusPopover()
        try testQuotaPaceRequestUsesTheSameEvaluationClockAsQuota()
        try testOverviewPresentationCarriesQuotaPaceWindows()
        try testTokenQuantityFormatterUsesLocalizedMagnitudeUnits()
        try testTokenBreakdownPresentationPreservesInputOutputSemantics()
        try testUsageModelTrendResolverUsesOnlyReconciledDailyFacts()
        try testStatusBarQuotaPresentationUsesOnlyMatchingPeriodUsage()
		try testDSHStatusBarUsesRangeAndTokensWithoutQuota()
        try testDSHOverviewRecordedUsageAndRecentSessions()
        try testCursorStatusBarQuotaPresentationUsesMonthlyQuotaAndTokens()
        try testStatusBarStyleSelectionAndLegacyFallback()
        try testQuotaLevelPreservesRemainingThresholds()
        try testQuotaLevelMapsUsedPercentToComplementaryThresholds()
        try testQuotaLevelTreatsMissingAndInvalidPercentAsUnavailable()
        try testQuotaLevelProvidesLocalizedAccessibilityStatus()
        try testQuotaProgressPresentationNormalizesUsedAndRemainingValues()
        try testQuotaProgressPresentationKeepsUnknownAndExplicitCriticalStates()
        try testStatusBarQuotaDataStateSeparatesRemainingColorFromTrust()
        try testStatusBarQuotaPresentationDescribesLastKnownGoodState()
        try testMainWindowLayoutPrefersFullOverviewWithoutLeavingTheScreen()
        try testWeeklyQuotaUsageRequestUsesExactWindowStart()
        try testOverviewRangeResolutionDrivesEveryContentRequest()
        try testFeatureRequestsStateAndMerge()
        try testSettingsRevisionRequest()
        try testProviderCatalogResolvesEnabledSelection()
        try testProviderCatalogAllDisabledHasNoSelection()
        try testProviderMasterSwitchUsesDraftIntent()
        try testMainWindowAndPopoverUseEnabledProviderCatalog()
        try testAppLocalizationResolvesSystemAndFormatsBothLanguages()
        try testUpdateChannelsMapToSparkleAllowedChannels()
        try testSparkleBundleConfigurationRequiresHTTPSAndEd25519Key()
        try await MainActor.run { try testSparkleUpdaterAppliesPolicyAndTracksInstallation() }
        try await testUpdateInstallationRequiresCleanClientRestartShutdown()
        try await testAppModelPublishesConfiguredUpdatePolicyForSparkle()
        try testLaunchConfigurationBoundaries()
        try testLaunchConfigurationUsesPersistentProductDefaults()
        try await testPricingCatalogLoadsWithoutUsageModels()
        try await testFeatureGenerationPreventsStaleOverwrite()
		try await testAgentProviderScopesAndIndependentPersistence()
        try await testAppRuntimeLoadsCatalogBeforeOverview()
        try await testDisabledProvidersSkipOverviewQueries()
        try await testAppModelClearsSelectionWhenAllProvidersDisabled()
		try await testStatusProviderRejectsLateResponseFromPreviousSelection()
		try await testPageProviderSwitchDoesNotReloadIndependentCursorStatus()
		try await testCodexStatusRequestsRemainIndependentFromCursorPage()
		try await testProviderSwitchDiscardsInFlightOverview()
		try await testOpenCodeOnlyStartupReachesReadyWithoutProviderOverview()
		try await testRuntimeCursorSwitchRequestsMonthlyOverviewAndIndependentTodaySummary()
		try await testGrokProviderDoesNotExposeOrRequestInvocationStatistics()
		try await testCursorProviderDoesNotExposeOrRequestInvocationStatistics()
        try await testDSHOverviewSkipsInvocationQueries()
		try await testCursorStatusOverviewSkipsProjectAndInvocationQueries()
		try await testGrokStatusOverviewLoadsMonthlyPeriodProjectRanking()
        try await testGrokStatusPeriodChangeLoadsNewOfficialRange()
		try testStatusPopoversOnlyShowSupportedProjectRankings()
		try await testStatusProviderReusesTargetCacheWhileRefreshing()
		try await testPageProviderSwitchLoadsSelectedFeatureBeforeOverviewCompletes()
		try await testMainProviderReusesTargetOverviewWhileRefreshing()
		try await testLateCursorGrokBotQuotaDoesNotOverwriteSwitchedProvider()
        try await testInvalidationRefreshesActivePage()
        try await testIndexInvalidationRefreshesSelectedSessionDetail()
        try await testForegroundRecoveryRefreshesSelectedSessionOnce()
        try await testLoadingActiveSessionsRetriesUnavailableSelectedDetail()
        try await testLoadingActiveProjectsRetriesUnavailableSelectedDetail()
        try await testRefreshingProjectsRetriesUnavailableSelectedDetail()
        try await testRefreshingSourcesAndJobsRetriesUnavailableSelectedDetails()
        try await testLoadingActiveSourcesAndJobsRetriesUnavailableSelectedDetails()
        try await testRefreshingLocalStatusRetriesUnavailableSelectedHealthDetail()
        try await testLoadingActiveLocalStatusRetriesUnavailableSelectedHealthDetail()
        try await testRefreshAllRetriesEveryUnavailableSelectedDetail()
        try await testRefreshAllReportsGlobalProgressUntilEveryReadCompletes()
        try await testIndexInvalidationRefreshesStatusWhileApplicationIsInactive()
        try await testIndexInvalidationReusesMatchingCodexAccount()
        try await testIndexInvalidationRequeriesChangedCodexAccount()
        try await testRepeatedCursorStopsPagination()
        try await testTransientCursorFailureCanRetry()
        try await testGlobalRefreshMapsFourProviderReceipt()
        try await testGlobalRefreshEntriesShareInFlightState()
        try await testProviderSwitchDoesNotRequestGlobalRefresh()
        try await testHealthInvalidationDoesNotReloadUsage()
        try await testFailedSettingsReadPreservesCoalescedHealthInvalidation()
        try await testInvalidationDoesNotRequestGlobalRefresh()
        try await testQuotaMutationIsSingleFlight()
		try await testQuotaMutationCarriesSelectedProviderAndSwitchClearsState()
        try await testQuotaRefreshSkippedReceiptIsNotShownAsStarted()
        try await testLifecycleInvalidationPreservesMutation()
        try await testSettingsConflictPreservesDraft()
        try await testSettingsEditDuringSaveIsPreserved()
        try await testSettingsEditDuringRefreshIsPreserved()
        try testCodexSubscriptionCivilDateAndDayBoundaryHelpers()
        try testCodexSubscriptionDayBoundarySchedulerIsIdempotent()
        try await testCodexCardAccountRetrySchedulerRetainsOwnershipUntilActionReturns()
        try testCodexSubscriptionRowPresentationKeepsServerOrderAndUnknownPlaceholders()
        try testCodexSubscriptionEditorCarriesDetectedFactsWithoutPersistingFallbacks()
        try await testAccountSnapshotSendsEvaluationContext()
        try await testCodexSubscriptionMutationRequiresAuthoritativeReadback()
        try await testCodexSubscriptionDeleteRequiresAuthoritativeAbsenceReadback()
        try await testCodexSubscriptionReadbackFailureDoesNotShowSuccess()
        try await testCodexSubscriptionReadbackMismatchDoesNotShowSuccess()
        try await testCodexSubscriptionCreateRetryReusesManualEntryID()
        try await testCodexSubscriptionStaleListIsDiscardedAfterAccountInvalidation()
        try await testCodexSubscriptionTimezoneChangeReloadsList()
        try await testNormalLifecycleAndShutdown()
        try await testRecoveryAndRestartRequired()
        try await testStaleAndUnavailable()
        try await testUnavailableRecoveryRefreshesOpenForegroundSurfaces()
        try await testSleepDuringInvalidationReadinessPreservesRuntimeUntilWake()
        try await testWakeBeforeSleepLifecycleCompletionResumesRuntime()
        try await testReadyJitterBeforeInitialCoreQueryCompletesOneOverview()
        try await testInvalidationDuringLoadingAdmissionCompletesOneOverview()
        try await testSecondManualRefreshDuringLoadingAdmissionCompletesOneOverview()
        try await testRangeChangeDuringLoadingAdmissionReplacesOldRefresh()
        try await testCancelDuringLoadingAdmissionPreventsCoreQuery()
        try await testSleepDuringLoadingAdmissionPreventsCoreQuery()
        try await testShutdownDuringLoadingAdmissionKeepsStoppedTerminal()
        try await testInitialInFlightReconnectQueuesOneRecoveryRefresh()
        try await testSuspendingReadinessPastTimeoutPreservesRuntimeUntilWake()
        try await testRecoveryDuringDisconnectedStreamRefreshesAfterReconnectWithoutReplay()
        try await testUnavailableRecoveryFailureDoesNotPublishSuccess()
        try await testContractUnavailableCannotRestartLoop()
        try await testManualOverviewRefreshExposesBusyState()
        try await testShutdownDuringStartup()
        try await testConcurrentStartIsCoalesced()
        try await testCancelledRefreshCannotOverwriteReplacement()
        try await testPendingActiveWaitsForBootstrap()
        try await testSleepDuringStartupDefersOverviewUntilWake()
        try await testHelperExitAutomaticallyReconnects()
        try await testHelperExitCannotBecomeFeatureCancelled()
        try await testShutdownDeadlineForcesHelperStop()
        try testAGYProviderRoutingAndFiveWayFallback()
        try testAGYStatusBarTightestPoolSelectionAndOfflineFallback()
        try testAGYMultiPoolGroupingPaceRoleAndAccountMasking()
        try testAGYSettingsDraftAndOnlineToggleRoundtrip()
        try await testAGYCLIInstaller()
        try await testAGYInvocationUsageHiddenWithZeroRPCAndSwitching()
        print("CodexPulseApp deterministic tests passed")
    }
}

private func testSessionCacheHitRatePresentation() throws {
    for localization in [AppLocalization.englishUS, .chineseSimplified] {
        for (value, expected) in [(Int64(0), "0.0%"), (Int64(2_000), "20.0%"), (Int64(9_126), "91.3%"), (Int64(10_000), "100.0%")] {
            var rate = Codexpulse_Core_V1_NumericValue()
            rate.unit = "basis_points"
            rate.value = value
            try expect(
                SessionCacheHitRatePresentation(rate, localization: localization).rateText == expected,
                "Cache hit rate must format the Helper value, including real zero and full hits"
            )
        }
    }
    var rate = Codexpulse_Core_V1_NumericValue()
    rate.unit = "basis_points"
    rate.unknownReason = "not_applicable"
    try expect(SessionCacheHitRatePresentation(rate).rateText == "--", "Zero input is unavailable, not zero hits")
    rate.value = 0
    try expect(SessionCacheHitRatePresentation(rate).rateText == "--", "Contradictory presence must fail closed")
    rate.clearUnknownReason()
    rate.unit = "tokens"
    try expect(SessionCacheHitRatePresentation(rate).rateText == "--", "Token counts must not be formatted as rates")
    rate.unit = "basis_points"
    for value in [Int64(-1), Int64(10_001)] {
        rate.value = value
        try expect(SessionCacheHitRatePresentation(rate).rateText == "--", "Invalid ratios must not be clamped")
    }
    try expect(SessionCacheHitRatePresentation(nil).rateText == "--", "Unsupported providers and older Helpers keep missing rates")
    try expect(AppLocalization.englishUS.text("缓存命中率") == "Cache hit rate", "English cache label must be localized")
    try expect(AppLocalization.chineseSimplified.text("缓存命中率") == "缓存命中率", "Chinese cache label must be localized")
}

private func testSessionThroughputPresentation() throws {
    var stats = Codexpulse_Core_V1_ThroughputStats()
    stats.status = "partial"
    stats.reason = "incomplete_coverage"
    stats.averageOutputMilliTps.unit = "milli_tokens_per_second"
    stats.averageOutputMilliTps.value = 18_182
    stats.activeDurationMs.unit = "milliseconds"
    stats.activeDurationMs.value = 110_000
    stats.includedTurns.value = 2
    stats.excludedTurns.value = 1
    stats.openTurns.value = 1
    let known = SessionThroughputPresentation(stats, localization: .englishUS)
    guard known.rateText == "18.18 TPS", known.coverageText.contains("2"),
          known.statusText == "Known-turn average" else {
        throw TestFailure.mismatch("TPS formatting or coverage is incorrect")
    }
    stats.averageOutputMilliTps.value = 0
    guard SessionThroughputPresentation(stats).rateText == "0.00 TPS" else {
        throw TestFailure.mismatch("Observed zero TPS must remain visible")
    }
    stats.averageOutputMilliTps.clearValue()
    guard SessionThroughputPresentation(stats).rateText == "--", SessionThroughputPresentation(nil).rateText == "--" else {
        throw TestFailure.mismatch("Missing TPS cannot be displayed as zero")
    }
}

private func testPaidCreditsPresentation() throws {
    let config = try AppLaunchConfiguration.parse(arguments: ["test", "--helper", "/usr/bin/true", "--runtime-directory", "/private/tmp/cp-credit-test", "--credits-smoke"])
    try expect(config.creditsSmoke && config.smokeMode && !config.nativeSurfaceSmoke, "Focused Credits smoke stays in background")
    let l = AppLocalization.englishUS
    try expect(PaidCreditsPresentation.amount("62500", localization: l) == "62,500", "Official Credits balance uses grouping")
    try expect(PaidCreditsPresentation.amount("62500.0000000000", localization: l) == "62,500", "Credits hide trailing fractional zeroes")
    try expect(PaidCreditsPresentation.amount("62500.9999999999", localization: l) == "62,500", "Credits never round available balance up")
    try expect(PaidCreditsPresentation.amount("9007199254740993.000000000000000001", localization: l) == "9,007,199,254,740,993", "Large integer Credits retain exact precision")
    try expect(PaidCreditsPresentation.amount("0.999", localization: l) == "0", "Sub-credit balances display whole credits")
    try expect(PaidCreditsPresentation.amount("0", localization: l) == "0", "Observed zero is retained")
    try expect(PaidCreditsPresentation.amount(nil, localization: l) == "--", "Missing balance is unknown")
    try expect(PaidCreditsPresentation.amount(nil, unlimited: true, localization: l) == "Unlimited", "Unlimited has no numeric sentinel")
}

private func makeAGYQuotaWindow(
    limitID: String,
    limitName: String,
    windowKind: String,
    remainingPercent: Double?,
    freshness: String = "fresh",
    resetsAtMS: Int64? = nil,
    resetRemainingMS: Int64? = nil,
    lastSuccessAtMS: Int64? = nil
) -> Codexpulse_Core_V1_CurrentWindow {
    var window = Codexpulse_Core_V1_CurrentWindow()
    window.limitID = limitID
    window.limitName = limitName
    window.windowKind = windowKind
    window.windowMinutes = windowKind == "primary" ? 300 : 10_080
    if let remainingPercent {
        window.remainingPercent = remainingPercent
        window.usedPercent = 100 - remainingPercent
    }
    window.freshness = freshness
    if let resetsAtMS { window.resetsAtMs = resetsAtMS }
    if let resetRemainingMS { window.resetRemainingMs = resetRemainingMS }
    if let lastSuccessAtMS { window.lastSuccessAtMs = lastSuccessAtMS }
    return window
}

private func testAGYProviderRoutingAndFiveWayFallback() throws {
    try expect(
        AgentProvider.allCases.map(\.rawValue) == ["codex", "cursor", "grok", "dsh", "agy", "opencode"],
        "AgentProvider must preserve the existing order with OpenCode appended"
    )
    try expect(
        AgentProvider.agy.title == "Antigravity"
            && AgentProvider.agy.compactTitle == "AGY"
            && AgentProvider.agy.defaultOverviewRange == .sevenDays
            && !AgentProvider.agy.showsOverviewInvocationStatistics
            && !AgentProvider.agy.supportsResetCredits
            && !AgentProvider.agy.usesOfficialPeriodRing,
        "AgentProvider.agy capabilities and metadata must match contract"
    )
    try expect(
        AppFeature.usageFeatures(for: .agy) == [.overview, .sessions, .projects, .quotaUsage]
            && !AppFeature.usageFeatures(for: .agy).contains(.accountQuotas),
        "AGY sidebar must expose overview/sessions/projects/quotaUsage and omit Codex-exclusive accountQuotas"
    )

    // 5-way fallback: disabling first 4 providers resolves to .agy
    let onlyAGYCatalog = ProviderCatalog(
        makeSettingsResponse(
            revision: "rev-agy-1",
            quotaEnabled: true,
            providers: [
                makeProviderSnapshot(.codex, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
                makeProviderSnapshot(.cursor, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
                makeProviderSnapshot(.grok, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
                makeProviderSnapshot(.dsh, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
                makeProviderSnapshot(.agy, intent: .enabled, effective: .enabled, reasonCode: "available"),
            ]
        )
    )
    try expect(onlyAGYCatalog.enabledProviders == [.agy], "only AGY should be enabled")
    try expect(
        onlyAGYCatalog.resolvedSelection(preferred: .codex) == .agy
            && onlyAGYCatalog.resolvedSelection(preferred: .agy) == .agy,
        "5-way fallback must select AGY when other 4 providers are disabled"
    )

    // Disabling AGY falls back in canonical order to DSH when only DSH is enabled
    let fallbackToDSH = ProviderCatalog(
        makeSettingsResponse(
            revision: "rev-agy-2",
            quotaEnabled: true,
            providers: [
                makeProviderSnapshot(.codex, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
                makeProviderSnapshot(.cursor, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
                makeProviderSnapshot(.grok, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
                makeProviderSnapshot(.dsh, intent: .enabled, effective: .enabled, reasonCode: "available"),
                makeProviderSnapshot(.agy, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
            ]
        )
    )
    try expect(
        fallbackToDSH.resolvedSelection(preferred: .agy) == .dsh,
        "disabling AGY must fall back cleanly to the remaining enabled provider"
    )

    // Calendar 7-day project ranking request is produced for AGY popover
    let range = OverviewRequestSet.resolveRange(.sevenDays, quota: makeResponses().quota)
    let projectRankReq = OverviewRequestSet.periodProjectRanking(range: range, provider: .agy)
    try expect(
        projectRankReq != nil && projectRankReq?.query.provider.provider == "agy",
        "AGY must build a 7-day project ranking request for the popover"
    )
}

private func testAGYStatusBarTightestPoolSelectionAndOfflineFallback() throws {
    let base = makeResponses()
    let nowMS: Int64 = 1_760_000_000_000
    let futureMS = nowMS + 3_600_000

    // 1. Tie-break: equal remaining % -> prefer 5h (primary) over weekly (secondary)
    let windowsTieWindow = [
        QuotaWindowPresentation(makeAGYQuotaWindow(
            limitID: "agy.gemini", limitName: "Gemini", windowKind: "secondary",
            remainingPercent: 40, resetsAtMS: futureMS, resetRemainingMS: 3_600_000
        )),
        QuotaWindowPresentation(makeAGYQuotaWindow(
            limitID: "agy.claude_gpt", limitName: "Claude & GPT", windowKind: "primary",
            remainingPercent: 40, resetsAtMS: futureMS, resetRemainingMS: 3_600_000
        )),
    ]
    let pickedPrimary = AGYQuotaPoolResolver.tightestNonExpiredWindow(
        from: windowsTieWindow, evaluatedAtMS: nowMS
    )
    try expect(
        pickedPrimary?.limitID == "agy.claude_gpt" && pickedPrimary?.windowKind == "primary",
        "Equal remaining % must prefer 5h primary window over weekly secondary window"
    )

    // 2. Tie-break: equal remaining % & same windowKind -> canonical pool order gemini -> argon -> carbon -> claude_gpt -> agy.pool.* alpha
    let windowsTiePool = [
        QuotaWindowPresentation(makeAGYQuotaWindow(
            limitID: "agy.pool.zeta", limitName: "Zeta", windowKind: "primary",
            remainingPercent: 50, resetsAtMS: futureMS, resetRemainingMS: 3_600_000
        )),
        QuotaWindowPresentation(makeAGYQuotaWindow(
            limitID: "agy.pool.alpha", limitName: "Alpha", windowKind: "primary",
            remainingPercent: 50, resetsAtMS: futureMS, resetRemainingMS: 3_600_000
        )),
        QuotaWindowPresentation(makeAGYQuotaWindow(
            limitID: "agy.claude_gpt", limitName: "Claude & GPT", windowKind: "primary",
            remainingPercent: 50, resetsAtMS: futureMS, resetRemainingMS: 3_600_000
        )),
        QuotaWindowPresentation(makeAGYQuotaWindow(
            limitID: "agy.carbon", limitName: "Gemini 4 Carbon", windowKind: "primary",
            remainingPercent: 50, resetsAtMS: futureMS, resetRemainingMS: 3_600_000
        )),
        QuotaWindowPresentation(makeAGYQuotaWindow(
            limitID: "agy.argon", limitName: "Gemini 4 Argon", windowKind: "primary",
            remainingPercent: 50, resetsAtMS: futureMS, resetRemainingMS: 3_600_000
        )),
    ]
    try expect(
        AGYQuotaPoolResolver.tightestNonExpiredWindow(from: windowsTiePool, evaluatedAtMS: nowMS)?.limitID == "agy.argon",
        "Tie-break pool order must prefer argon before carbon/claude_gpt/custom pools"
    )
    let customOnly = Array(windowsTiePool.prefix(2))
    try expect(
        AGYQuotaPoolResolver.tightestNonExpiredWindow(from: customOnly, evaluatedAtMS: nowMS)?.limitID == "agy.pool.alpha",
        "Unknown agy.pool.* tie-break must sort alphabetically"
    )

    // 3. Lower remaining % wins over pool order, ignoring expired windows
    var quota = base.quota
    quota.current.evaluatedAtMs = nowMS
    quota.current.windows = [
        makeAGYQuotaWindow(
            limitID: "agy.gemini", limitName: "Gemini", windowKind: "primary",
            remainingPercent: 10, freshness: "expired_unknown", resetsAtMS: nowMS - 1_000
        ),
        makeAGYQuotaWindow(
            limitID: "agy.gemini", limitName: "Gemini", windowKind: "secondary",
            remainingPercent: 80, freshness: "fresh", resetsAtMS: futureMS, resetRemainingMS: 3_600_000
        ),
        makeAGYQuotaWindow(
            limitID: "agy.claude_gpt", limitName: "Claude & GPT", windowKind: "secondary",
            remainingPercent: 25, freshness: "stale", resetsAtMS: futureMS, resetRemainingMS: 3_600_000
        ),
    ]
    var todayUsage = base.usage
    todayUsage.totals.totalTokens.value = 12_000
    todayUsage.totals.totalTokens.unit = "tokens"

    let previousLocale = AppLocalizationRegistry.shared.current
    defer { AppLocalizationRegistry.shared.update(previousLocale) }

    AppLocalizationRegistry.shared.update(.chineseSimplified)
    let overviewZH = OverviewPresentation(OverviewResponses(
        provider: .agy, usage: base.usage, quota: quota,
        sessions: base.sessions, projects: base.projects, health: base.health,
        todayUsage: todayUsage
    ))
    guard let summaryZH = StatusBarQuotaPresentation(overviewZH) else {
        throw TestFailure.mismatch("AGY status bar summary must be constructed")
    }
    try expect(
        summaryZH.remainingPercent == 25
            && summaryZH.remainingText == "25%"
            && summaryZH.usageText == "Claude · 周"
            && summaryZH.dataState == .stale
            && summaryZH.compactTextOmitsProviderNames,
        "AGY status bar must display tightest non-expired pool (Claude · 周, 25%, stale), got \(summaryZH)"
    )

    AppLocalizationRegistry.shared.update(.englishUS)
    let overviewEN = OverviewPresentation(OverviewResponses(
        provider: .agy, usage: base.usage, quota: quota,
        sessions: base.sessions, projects: base.projects, health: base.health,
        todayUsage: todayUsage
    ))
    guard let summaryEN = StatusBarQuotaPresentation(overviewEN) else {
        throw TestFailure.mismatch("AGY English status bar summary unavailable")
    }
    try expect(
        summaryEN.remainingText == "25%" && summaryEN.usageText == "Claude · Wk",
        "AGY English status bar must localize weekly compact label as Claude · Wk, got \(summaryEN.usageText)"
    )

    // 4. Offline / expired fallback -> top line "--", bottom line "今日 <Token>" / "Today <Token>"
    var expiredQuota = base.quota
    expiredQuota.current.evaluatedAtMs = nowMS
    expiredQuota.current.windows = [
        makeAGYQuotaWindow(
            limitID: "agy.gemini", limitName: "Gemini", windowKind: "primary",
            remainingPercent: nil, freshness: "expired_unknown", resetsAtMS: nowMS - 100
        ),
    ]
    AppLocalizationRegistry.shared.update(.chineseSimplified)
    let fallbackZH = StatusBarQuotaPresentation(OverviewPresentation(OverviewResponses(
        provider: .agy, usage: base.usage, quota: expiredQuota,
        sessions: base.sessions, projects: base.projects, health: base.health,
        todayUsage: todayUsage
    )))
    try expect(
        fallbackZH?.remainingPercent == nil
            && fallbackZH?.remainingText == "--"
            && fallbackZH?.usageText == "今日 1.2万"
            && fallbackZH?.dataState == .unavailable,
        "AGY offline fallback (zh-Hans) must show -- and 今日 1.2万, got \(String(describing: fallbackZH))"
    )

    AppLocalizationRegistry.shared.update(.englishUS)
    let fallbackEN = StatusBarQuotaPresentation(OverviewPresentation(OverviewResponses(
        provider: .agy, usage: base.usage, quota: expiredQuota,
        sessions: base.sessions, projects: base.projects, health: base.health,
        todayUsage: todayUsage
    )))
    try expect(
        fallbackEN?.remainingText == "--" && fallbackEN?.usageText == "Today 12K",
        "AGY offline fallback (en-US) must show -- and Today 12K, got \(String(describing: fallbackEN))"
    )
}

private func testAGYMultiPoolGroupingPaceRoleAndAccountMasking() throws {
    let nowMS: Int64 = 1_760_000_000_000
    let futureMS = nowMS + 7_200_000
    let rawWindows = [
        makeAGYQuotaWindow(
            limitID: "agy.claude_gpt", limitName: "Claude & GPT", windowKind: "secondary",
            remainingPercent: 60, freshness: "stale", resetsAtMS: futureMS, lastSuccessAtMS: nowMS - 60_000
        ),
        makeAGYQuotaWindow(
            limitID: "agy.gemini", limitName: "Gemini", windowKind: "primary",
            remainingPercent: 85, freshness: "fresh", resetsAtMS: futureMS, lastSuccessAtMS: nowMS
        ),
        makeAGYQuotaWindow(
            limitID: "agy.gemini", limitName: "Gemini", windowKind: "secondary",
            remainingPercent: 90, freshness: "fresh", resetsAtMS: futureMS, lastSuccessAtMS: nowMS
        ),
        makeAGYQuotaWindow(
            limitID: "agy.argon", limitName: "Gemini 4 Argon", windowKind: "secondary",
            remainingPercent: 75, freshness: "fresh", resetsAtMS: futureMS, lastSuccessAtMS: nowMS
        ),
    ]
    let pools = AGYQuotaPoolResolver.groupPools(rawWindows.map(QuotaWindowPresentation.init))
    try expect(
        pools.map(\.limitID) == ["agy.gemini", "agy.argon", "agy.claude_gpt"],
        "Multi-pool grouping must order gemini -> argon -> claude_gpt"
    )
    try expect(
        pools[0].primaryWindow?.remainingPercent == 85
            && pools[0].secondaryWindow?.remainingPercent == 90
            && !pools[0].isStale
            && pools[2].isStale
            && pools[2].lastSuccessAtMS == nowMS - 60_000,
        "Pool grouping must pair primary/secondary windows and propagate stale metadata"
    )

    // QuotaPace pool grouping
    var paceWin1 = Codexpulse_Core_V1_QuotaPaceWindow()
    paceWin1.limitID = "agy.claude_gpt"
    paceWin1.windowKind = "primary"
    var paceWin2 = Codexpulse_Core_V1_QuotaPaceWindow()
    paceWin2.limitID = "agy.gemini"
    paceWin2.windowKind = "secondary"
    let paceGroups = AGYQuotaPoolResolver.groupPacePools(
        [
            QuotaPaceWindowPresentation(paceWin1, evaluatedAtMS: nowMS),
            QuotaPaceWindowPresentation(paceWin2, evaluatedAtMS: nowMS),
        ],
        currentWindows: rawWindows
    )
    try expect(
        paceGroups.map(\.limitID) == ["agy.gemini", "agy.claude_gpt"]
            && paceGroups[0].displayName == "Gemini"
            && paceGroups[1].displayName == "Claude & GPT",
        "QuotaPace pool grouping must preserve AGY pool order and display names"
    )

    // Session role badge parsing
    try expect(
        SessionRolePresentation(titleReason: "role:subagent") == .subagent
            && SessionRolePresentation(titleReason: "role:swarm_worker") == .swarmWorker
            && SessionRolePresentation(titleReason: "role:side_question") == .sideQuestion
            && SessionRolePresentation(titleReason: "role:main") == nil
            && SessionRolePresentation(titleReason: "provider_metadata") == nil,
        "SessionRolePresentation must parse subagent/swarm_worker/side_question only"
    )

    // AGY account presentation & email masking
    var acct = Codexpulse_Core_V1_AccountSnapshotResponse()
    acct.account.type = "agy"
    acct.account.email = "alice@example.com"
    acct.account.planType = "Google AI Ultra 20×"
    let acctPres = CodexAccountPresentation(acct)
    try expect(
        acctPres.availability == .available
            && acctPres.planText == "Google AI Ultra 20×"
            && acctPres.emailText == "alice@example.com",
        "CodexAccountPresentation must support type=agy with plan name"
    )
    try expect(
        PopoverAccountEmailMasker.mask("alice@example.com") == "al***@example.com"
            && PopoverAccountEmailMasker.mask("a@b.com") == "a***@b.com",
        "Email masker must safely obfuscate local part"
    )
}

private func testAGYSettingsDraftAndOnlineToggleRoundtrip() throws {
    var response = makeSettingsResponse(revision: "rev-agy-settings", quotaEnabled: true)
    response.snapshot.online.agyOnlineEnabled = true
    response.snapshot.providers = AgentProvider.allCases.map { provider in
        makeProviderSnapshot(
            provider,
            intent: provider == .agy ? .auto : .enabled,
            effective: .enabled,
            reasonCode: "available"
        )
    }

    // Editable roundtrip
    var draft = SettingsDraft(response)
    try expect(draft.agyOnlineEnabled && draft.agyIntent == .auto, "Draft must read AGY online and intent fields")
    draft.agyOnlineEnabled = false
    draft.agyIntent = .disabled
    let req = draft.makeRequest(authoritative: response)
    try expect(
        req.online.hasAgyOnlineEnabled
            && !req.online.agyOnlineEnabled
            && req.providers.map(\.provider) == ["codex", "cursor", "grok", "dsh", "agy"]
            && req.providers.last?.intent == .disabled,
        "Editable AGY settings must roundtrip into UpdateSettingsRequest"
    )

    // Non-editable preserves authoritative truth
    response.editableFields = response.editableFields.filter {
        $0.key != "online.agyOnlineEnabled" && $0.key != "providers.agy.intent"
    }
    let lockedReq = draft.makeRequest(authoritative: response)
    try expect(
        lockedReq.online.agyOnlineEnabled && lockedReq.providers.last?.intent == .auto,
        "Non-editable AGY fields must preserve authoritative values"
    )
}

@MainActor
private func testAGYInvocationUsageHiddenWithZeroRPCAndSwitching() async throws {
    let suiteName = "CodexPulseAppTests.AGYZeroInvocation.\(UUID().uuidString)"
    guard let defaults = UserDefaults(suiteName: suiteName) else {
        throw TestFailure.mismatch("AGY defaults suite unavailable")
    }
    defer { defaults.removePersistentDomain(forName: suiteName) }
    defaults.set(AgentProvider.agy.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.agy.rawValue, forKey: "CodexPulse.statusProvider")

    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    let model = AppModel(runtime: runtime, providerDefaults: defaults)
    model.start()
    try await waitUntil("AGY overview loaded") {
        await MainActor.run {
            model.presentation?.provider == .agy && model.statusPresentation?.provider == .agy
        }
    }
    let calls = await core.recordedCalls()
    try expect(
        !calls.contains(where: { $0.contains("invocation") }),
        "AGY must NEVER issue an InvocationUsage RPC, got calls=\(calls)"
    )

    // Disabling AGY via provider catalog cancels AGY and falls back cleanly in 5-way order
    let fallbackCatalog = ProviderCatalog(
        makeSettingsResponse(
            revision: "rev-agy-disable",
            quotaEnabled: true,
            providers: [
                makeProviderSnapshot(.codex, intent: .enabled, effective: .enabled, reasonCode: "available"),
                makeProviderSnapshot(.cursor, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
                makeProviderSnapshot(.grok, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
                makeProviderSnapshot(.dsh, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
                makeProviderSnapshot(.agy, intent: .disabled, effective: .disabled, reasonCode: "disabled"),
            ]
        )
    )
    let resolved = model.applyProviderCatalog(fallbackCatalog)
    try expect(
        resolved == .codex && model.selectedProvider == .codex && model.statusProvider == .codex,
        "Disabling AGY must auto-fallback main and status provider to Codex"
    )
    _ = await model.shutdown()
}

@MainActor
private func testAGYStatusAccountPublishesWithoutPlaceholderFlash() async throws {
    let suite = "CodexPulseAppTests.AGYAccountContinuity.\(UUID().uuidString)"
    let defaults = UserDefaults(suiteName: suite)!
    defer { defaults.removePersistentDomain(forName: suite) }
    defaults.set(AgentProvider.agy.rawValue, forKey: "CodexPulse.selectedProvider")
    defaults.set(AgentProvider.agy.rawValue, forKey: "CodexPulse.statusProvider")
    let core = FakeCore(bootstrap: makeNormalBootstrap(), responses: makeResponses())
    var account = Codexpulse_Core_V1_AccountSnapshotResponse()
    account.account.type = "agy"
    account.account.email = "a@example.com"
    account.account.planType = "Google AI Ultra 5×"
    await core.setAccountOverride(account)
    let runtime = AppRuntime(supervisor: FakeSupervisor(), clientFactory: { _ in core })
    let model = AppModel(runtime: runtime, providerDefaults: defaults)
    model.start()
    try await waitUntil("AGY account initially loaded") {
        await MainActor.run { model.statusAccountCardSummary?.emailText == "a@example.com" }
    }
    var observed: [CodexAccountAvailability] = []
    let observer = model.$statusOverviewState.sink { state in
        if let value = state.value, value.provider == .agy {
            observed.append(value.account.availability)
        }
    }
    await core.setAccountDelay(.milliseconds(200))
    account.account.email = "b@example.com"
    await core.setAccountOverride(account)
    model.refreshStatusProvider()
    try await waitUntil("AGY account switch published") {
        await MainActor.run { model.statusAccountCardSummary?.emailText == "b@example.com" && !model.statusOverviewState.isLoading }
    }
    try expect(!observed.isEmpty && observed.allSatisfy { $0 == .available },
               "AGY refresh must not publish a missing-account placeholder between confirmed accounts")
    try expect(model.statusAccountCardSummary?.planText == "Google AI Ultra 5×", "AGY must preserve the Helper plan label")
    await core.setAccountOverride(.init())
    model.refreshStatusProvider()
    try await waitUntil("AGY sign-out clears old identity") {
        await MainActor.run { model.statusAccountCardSummary?.availability != .available && !model.statusOverviewState.isLoading }
    }
    observer.cancel()
    _ = await model.shutdown()
}

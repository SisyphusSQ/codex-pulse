import AppKit
import Charts
import CodexPulseAppSupport
import CodexPulseProtocolGenerated
import SwiftUI

private final class SessionsProjectsNativeSplitView: NSSplitView, NSSplitViewDelegate {
    var listMinimumWidth: CGFloat {
        didSet { needsLayout = true }
    }
    let detailMinimumWidth: CGFloat

    private var appliedInitialPosition = false
    private var scheduledInitialPosition = false

    init(listMinimumWidth: CGFloat, detailMinimumWidth: CGFloat) {
        self.listMinimumWidth = listMinimumWidth
        self.detailMinimumWidth = detailMinimumWidth
        super.init(frame: .zero)
        isVertical = true
        dividerStyle = .thin
        delegate = self
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) is unavailable")
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        scheduleInitialPosition()
    }

    override func layout() {
        super.layout()
        scheduleInitialPosition()
    }

    private func scheduleInitialPosition() {
        guard !appliedInitialPosition,
              !scheduledInitialPosition,
              subviews.count >= 2
        else {
            return
        }

        scheduledInitialPosition = true
        // NSSplitView equalizes new panes during its first layout pass. Apply the
        // responsive default once afterward, then leave later divider moves to the user.
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            scheduledInitialPosition = false
            guard !appliedInitialPosition,
                  let position = SessionsProjectsSplitLayout.initialDividerPosition(
                      availableWidth: Double(bounds.width),
                      listMinimumWidth: Double(listMinimumWidth),
                      dividerThickness: Double(dividerThickness)
                  )
            else {
                return
            }
            appliedInitialPosition = true
            setPosition(CGFloat(position), ofDividerAt: 0)
        }
    }

    func splitView(
        _ splitView: NSSplitView,
        constrainMinCoordinate proposedMinimumPosition: CGFloat,
        ofSubviewAt dividerIndex: Int
    ) -> CGFloat {
        min(
            listMinimumWidth,
            max(0, bounds.width - detailMinimumWidth - dividerThickness)
        )
    }

    func splitView(
        _ splitView: NSSplitView,
        constrainMaxCoordinate proposedMaximumPosition: CGFloat,
        ofSubviewAt dividerIndex: Int
    ) -> CGFloat {
        max(0, bounds.width - detailMinimumWidth - dividerThickness)
    }
}

private struct SessionsProjectsSplitView<ListPane: View, DetailPane: View>: NSViewRepresentable {
    let listMinimumWidth: CGFloat
    private let listPane: ListPane
    private let detailPane: DetailPane

    init(
        listMinimumWidth: CGFloat,
        @ViewBuilder listPane: () -> ListPane,
        @ViewBuilder detailPane: () -> DetailPane
    ) {
        self.listMinimumWidth = listMinimumWidth
        self.listPane = listPane()
        self.detailPane = detailPane()
    }

    @MainActor
    final class Coordinator {
        var listHostingView: NSHostingView<ListPane>?
        var detailHostingView: NSHostingView<DetailPane>?
    }

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    func makeNSView(context: Context) -> SessionsProjectsNativeSplitView {
        let detailMinimumWidth = CGFloat(SessionsProjectsSplitLayout.detailMinimumWidth)
        let splitView = SessionsProjectsNativeSplitView(
            listMinimumWidth: listMinimumWidth,
            detailMinimumWidth: detailMinimumWidth
        )
        let listHostingView = NSHostingView(rootView: listPane)
        let detailHostingView = NSHostingView(rootView: detailPane)
        listHostingView.sizingOptions = []
        detailHostingView.sizingOptions = []
        splitView.addArrangedSubview(listHostingView)
        splitView.addArrangedSubview(detailHostingView)
        splitView.setHoldingPriority(.defaultHigh, forSubviewAt: 1)
        context.coordinator.listHostingView = listHostingView
        context.coordinator.detailHostingView = detailHostingView
        return splitView
    }

    func updateNSView(_ splitView: SessionsProjectsNativeSplitView, context: Context) {
        splitView.listMinimumWidth = listMinimumWidth
        context.coordinator.listHostingView?.rootView = listPane
        context.coordinator.detailHostingView?.rootView = detailPane
    }
}

struct SessionsView: View {
    @ObservedObject var model: AppModel
    @ObservedObject private var sessionsProjectsStore: SessionsProjectsFeatureStore

    init(model: AppModel) {
        self.model = model
        self.sessionsProjectsStore = model.sessionsProjectsStore
    }
    @State private var showsFilters = false

    var body: some View {
        VStack(spacing: 0) {
            pageHeader
            if showsFilters { filters }
            Divider()
            FeatureStateView(
                state: model.sessionsState, emptyTitle: "当前条件下没有会话", emptySystemImage: "text.bubble"
            ) {
                sessionResults($0)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .accessibilityIdentifier("page.sessions")
    }

    private var pageHeader: some View {
        HStack(alignment: .center, spacing: 16) {
            VStack(alignment: .leading, spacing: 3) {
                Text(AppFeature.sessions.title(localization: model.localization))
                    .font(.title.bold())
                Text("查看本机会话的用量、模型和活动时间")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
            Spacer()
            Button {
                withAnimation(.snappy) { showsFilters.toggle() }
            } label: {
                Label(showsFilters ? "收起筛选" : "筛选", systemImage: "line.3.horizontal.decrease.circle")
            }
            .accessibilityIdentifier("sessions.filters.toggle")
        }
        .padding(.horizontal, 18)
        .padding(.vertical, 14)
    }

    private var filters: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("筛选条件")
                    .font(.headline)
                Spacer()
                Button("应用筛选") { model.sessionFiltersChanged() }
                    .keyboardShortcut(.return, modifiers: [])
                    .accessibilityIdentifier("sessions.filters.apply")
            }

            LazyVGrid(
                columns: [
                    GridItem(.adaptive(minimum: 205, maximum: 280), spacing: 12, alignment: .leading)
                ],
                alignment: .leading,
                spacing: 10
            ) {
                SessionFilterField(title: "范围") {
                    Picker("范围", selection: $model.sessionOptions.range) {
                        ForEach(DateRangePreset.allCases.filter {
                            switch $0 {
                            case .quotaWeek:
                                (model.selectedProvider == .codex || model.selectedProvider == .grok || model.selectedProvider == .dsh) && model.sessionOptions.exactRange != nil
                            case .quotaMonth:
                                (model.selectedProvider == .cursor || model.selectedProvider == .grok || model.selectedProvider == .dsh) && model.sessionOptions.exactRange != nil
                            default:
                                true
                            }
                        }) { Text($0.title).tag($0) }
                    }
                    .labelsHidden()
                    .frame(maxWidth: .infinity)
                    .onChange(of: model.sessionOptions.range) { oldValue, newValue in
                        if oldValue != newValue { model.sessionOptions.exactRange = nil }
                    }
                }
                SessionFilterField(title: "活跃状态") {
                    Picker("活跃状态", selection: $model.sessionOptions.activity) {
                        Text("全部状态").tag("all")
                        Text("活跃").tag("active")
                        Text("空闲").tag("idle")
                    }
                    .labelsHidden()
                    .frame(maxWidth: .infinity)
                }
                SessionFilterField(title: "项目名称") {
                    TextField("可选，精确匹配", text: $model.sessionOptions.projectID)
                        .textFieldStyle(.roundedBorder)
                        .accessibilityLabel("项目名称，精确匹配")
                }
                SessionFilterField(title: "模型名称") {
                    TextField("可选，精确匹配", text: $model.sessionOptions.modelKey)
                        .textFieldStyle(.roundedBorder)
                        .accessibilityLabel("模型名称，精确匹配")
                }
                SessionFilterField(title: "排序") {
                    Picker("排序", selection: $model.sessionOptions.sortField) {
                        Text("最近活动").tag("lastActivityAt")
                        Text("Token").tag("totalTokens")
						if model.selectedProvider != .cursor {
							Text(model.selectedProvider == .grok ? "xAI 参考价" : "API 折算成本").tag("estimatedCost")
						}
                    }
                    .labelsHidden()
                    .frame(maxWidth: .infinity)
                }
            }
        }
        .padding(16)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sessions.filters")
    }

    @ViewBuilder
    private func sessionResults(_ response: Codexpulse_Core_V1_SessionListResponse) -> some View {
        if response.items.isEmpty {
            ContentUnavailableView {
                Label("没有可显示的会话", systemImage: "text.bubble")
            } description: {
                Text("当前筛选条件没有匹配结果。")
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            sessionSplit(response)
        }
    }

    private func sessionSplit(_ response: Codexpulse_Core_V1_SessionListResponse) -> some View {
        SessionsProjectsSplitView(listMinimumWidth: 300) {
            VStack(spacing: 0) {
                HStack {
                    Text("已加载 \(response.items.count) 条")
                    Spacer()
                    Text("匹配 \(numericText(response.matchedCount))")
                }
                .font(.caption)
                .foregroundStyle(.secondary)
                .padding(10)
                List(response.items, id: \.sessionID, selection: sessionSelection) { item in
                    SessionRow(item: item)
                        .tag(item.sessionID)
                }
                if pageHasMore(response.meta) {
                    Button(model.sessionsState.isLoading ? "正在加载…" : "加载更多") {
                        model.loadSessions(reset: false)
                    }
                    .disabled(model.sessionsState.isLoading)
                    .padding(8)
                    .accessibilityIdentifier("sessions.load-more")
                }
            }
        } detailPane: {
            sessionDetail
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var sessionSelection: Binding<String?> {
        Binding(get: { model.selectedSessionID }, set: { model.selectSession($0) })
    }

    @ViewBuilder
    private var sessionDetail: some View {
        if model.selectedSessionID == nil {
            VStack(spacing: 10) {
                Image(systemName: "sidebar.right")
                    .font(.title2)
                    .foregroundStyle(.tertiary)
                Text("选择一个会话")
                    .font(.headline)
                Text("会话用量和活动时间线会显示在这里。")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .accessibilityElement(children: .combine)
        } else {
            FeatureStateView(
                state: model.sessionDetailState,
                emptyTitle: "会话没有可显示的详情",
                emptySystemImage: "sidebar.right"
            ) { response in
                SessionDetailView(
                    response: response,
                    isLoading: model.sessionDetailState.isLoading,
                    openChild: { model.selectSession($0) },
                    loadMore: model.loadMoreSessionTurns
                )
            }
        }
    }
}

private struct SessionFilterField<Content: View>: View {
    let title: String
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            Text(localizedCopy(title))
                .font(.caption)
                .foregroundStyle(.secondary)
            content()
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

private struct SessionRow: View {
    let item: Codexpulse_Core_V1_SessionItem

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack(spacing: 6) {
                Text(
                    item.displayTitle.isEmpty ? localizedCopy("未命名会话") : item.displayTitle
                )
                .lineLimit(1)
                if let role = SessionRolePresentation(titleReason: item.titleReason) {
                    SessionRoleBadge(role: role)
                }
                Spacer()
                StatusPill(text: item.activity)
            }
            Text("\(attributionText(item.project)) · \(attributionText(item.model))")
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(1)
            HStack {
                Text(timestampText(item.lastActivityAtMs))
                Spacer()
            }
            .font(.caption2)
            .foregroundStyle(.secondary)
            TokenBreakdownView(tokens: TokenBreakdownPresentation(item.totals), style: .compact)
            HStack(spacing: 6) {
                Text(localizedCopy("平均 TPS"))
                Text(throughput.rateText).monospacedDigit()
                if item.hasThroughput && item.throughput.status == "partial" {
                    Text(throughput.statusText).foregroundStyle(.secondary)
                }
            }
            .font(.caption)
            .accessibilityIdentifier("session.tps.\(item.sessionID)")
            HStack(spacing: 6) {
                Text(localizedCopy("缓存命中率"))
                Text(cacheHitRate.rateText).monospacedDigit()
            }
            .font(.caption)
            .accessibilityIdentifier("session.cache-hit-rate.\(item.sessionID)")
        }
        .padding(.vertical, 4)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("session.\(item.sessionID)")
    }

    private var throughput: SessionThroughputPresentation {
        SessionThroughputPresentation(item.hasThroughput ? item.throughput : nil)
    }

    private var cacheHitRate: SessionCacheHitRatePresentation {
        SessionCacheHitRatePresentation(item.hasCacheHitRate ? item.cacheHitRate : nil)
    }
}

private struct SessionDetailView: View {
    let response: Codexpulse_Core_V1_SessionDetailResponse
    let isLoading: Bool
    let openChild: (String) -> Void
    let loadMore: () -> Void

    private var cacheHitRate: SessionCacheHitRatePresentation {
        SessionCacheHitRatePresentation(response.item.hasCacheHitRate ? response.item.cacheHitRate : nil)
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                HStack(spacing: 8) {
                    Text(
                        response.item.displayTitle.isEmpty
                            ? localizedCopy("未命名会话")
                            : response.item.displayTitle
                    )
                        .font(.title2.bold())
                    if let role = SessionRolePresentation(titleReason: response.item.titleReason) {
                        SessionRoleBadge(role: role)
                    }
                }
                if response.hasTreeUsage {
                    let tree = response.treeUsage
                    SectionCard(title: "任务用量") {
                        KeyValueRow(key: "自身 Token", value: tree.hasOwnTokens ? tree.ownTokens.formatted() : "—")
                        KeyValueRow(key: "后代 Token", value: tree.hasDescendantTokens ? tree.descendantTokens.formatted() : "—")
                        KeyValueRow(key: "任务合计", value: tree.hasTreeTokens ? tree.treeTokens.formatted() : "—")
                        DisclosureGroup("\(localizedCopy("直接子代理")) (\(tree.children.count))") {
                            ForEach(tree.children, id: \.sessionID) { child in
                                Button { openChild(child.sessionID) } label: {
                                    KeyValueRow(key: child.sessionID, value: child.hasTreeTokens ? child.treeTokens.formatted() : "—")
                                }
                            }
                        }
                    }
                }
                SectionCard(title: "使用概览") {
                    KeyValueRow(key: "项目", value: attributionText(response.item.project))
                    KeyValueRow(key: "模型", value: attributionText(response.item.model))
                    if let role = SessionRolePresentation(titleReason: response.item.titleReason) {
                        KeyValueRow(key: "会话角色", value: role.badgeTitle())
                    }
                    KeyValueRow(key: "状态", value: ProductCopy.status(response.item.activity))
                    TokenBreakdownView(tokens: TokenBreakdownPresentation(response.item.totals))
                    KeyValueRow(
                        key: "缓存命中率",
                        value: cacheHitRate.rateText
                    )
                    .accessibilityLabel(localizedCopy("缓存命中率"))
                    .accessibilityValue(cacheHitRate.rateText)
                    .accessibilityIdentifier("session.detail.cache-hit-rate")
                    if response.providerContext.effectiveProvider == AgentProvider.codex.rawValue
                        || response.providerContext.effectiveProvider == AgentProvider.agy.rawValue
                    {
                        Text(localizedCopy("缓存输入 Token ÷ 全部输入 Token；按当前会话累计用量计算。"))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
					if response.providerContext.effectiveProvider != AgentProvider.cursor.rawValue ||
						response.item.totals.estimatedUsdMicros.hasValue {
						KeyValueRow(
							key: estimatedCostLabel(response.providerContext.effectiveProvider),
							value: costText(response.item.totals.estimatedUsdMicros)
						)
					}
                }
				SessionThroughputCard(response: response)
				if !response.models.isEmpty {
					SectionCard(title: "模型用量") {
						ForEach(Array(response.models.enumerated()), id: \.element.dimensionKey) { index, model in
							VStack(alignment: .leading, spacing: 6) {
								HStack {
									Text(attributionText(model.model))
										.font(.subheadline.weight(.medium))
									Spacer()
									Text("\(numericText(model.totals.turnCount)) 次")
										.font(.caption)
										.foregroundStyle(.secondary)
								}
								TokenBreakdownView(
									tokens: TokenBreakdownPresentation(model.totals),
									style: .compact
								)
							}
							if index < response.models.count - 1 { Divider() }
						}
					}
					.accessibilityIdentifier("session.detail.models")
				}
                SectionCard(title: trendPresentation?.sectionTitle ?? "用量趋势") {
                    if let trendPresentation {
                        TokenTrendView(points: response.trend, presentation: trendPresentation)
                    } else {
                        Text("趋势口径不可用。")
                            .foregroundStyle(.secondary)
                    }
                }
                SectionCard(title: "活动时间线") {
                    Text("只展示用量信息，不读取对话内容。")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    if response.turns.isEmpty {
                        Text("当前页没有活动记录。")
                            .foregroundStyle(.secondary)
                    } else {
                        ForEach(response.turns, id: \.timelineKey) { turn in
                            VStack(alignment: .leading, spacing: 4) {
                                HStack {
                                    Text(timestampText(turn.observedAtMs))
                                    Spacer()
                                    StatusPill(text: turn.state)
                                }
                                Text("模型：\(attributionText(turn.model))")
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                                TokenBreakdownView(
                                    tokens: TokenBreakdownPresentation(turn.totals),
                                    style: .compact
                                )
                                if turn.hasThroughput {
                                    Text(SessionThroughputPresentation(turn.throughput).rateText)
                                        .font(.caption).monospacedDigit()
                                }
                                if turn.hasUnpricedReason {
                                    Text("部分用量暂未折算")
                                        .font(.caption)
                                        .foregroundStyle(.orange)
                                }
                                Divider()
                            }
                        }
                    }
                    if response.turnPage.hasMore_p && response.turnPage.hasNextCursor {
                        Button(isLoading ? "正在加载…" : "加载更多记录") { loadMore() }
                            .disabled(isLoading)
                            .accessibilityIdentifier("session-detail.load-more")
                    }
                }
            }
            .padding(18)
        }
        .accessibilityIdentifier("session.detail")
    }

    private var trendPresentation: UsageTrendPresentation? {
        UsageTrendPresentation(
            granularity: response.trendGranularity,
            reportingTimeZone: response.reportingTimeZone
        )
    }
}

private struct SessionThroughputCard: View {
    let response: Codexpulse_Core_V1_SessionDetailResponse

    private var presentation: SessionThroughputPresentation {
        SessionThroughputPresentation(response.item.hasThroughput ? response.item.throughput : nil)
    }

    var body: some View {
        SectionCard(title: "活跃期间平均 TPS") {
            HStack(alignment: .firstTextBaseline) {
                Text(presentation.rateText).font(.title2.weight(.semibold)).monospacedDigit()
                Spacer()
                Text(presentation.statusText).font(.caption).foregroundStyle(.secondary)
            }
            .accessibilityIdentifier("session.detail.tps.value")
            if response.item.hasThroughput {
                KeyValueRow(key: "参与统计的输出", value: numericText(response.item.throughput.outputTokens))
                KeyValueRow(key: "参与统计的活跃时长", value: presentation.durationText)
                Text(presentation.coverageText).font(.caption).foregroundStyle(.secondary)
                if !presentation.durationSourceText.isEmpty {
                    Text(presentation.durationSourceText).font(.caption2).foregroundStyle(.secondary)
                }
                if response.item.throughput.unattributedEvents.hasValue && response.item.throughput.unattributedEvents.value > 0 {
                    KeyValueRow(key: "无法关联的用量事件", value: numericText(response.item.throughput.unattributedEvents))
                }
            }
            if !presentation.reasonText.isEmpty {
                Text(presentation.reasonText).font(.caption).foregroundStyle(.secondary)
            }
            Text(localizedCopy("统计会话生命周期内已结束轮次，包含思考、工具执行和等待，排除轮次之间的空闲。"))
                .font(.caption).foregroundStyle(.secondary)
            if !response.throughputTurns.isEmpty {
                DisclosureGroup(localizedCopy("最近轮次 TPS")) {
                    Text(localizedCopy("仅展示最近轮次；会话平均值使用全部已知轮次。"))
                        .font(.caption).foregroundStyle(.secondary)
                    ForEach(response.throughputTurns, id: \.timelineKey) { turn in
                        let item = SessionThroughputPresentation(turn.hasThroughput ? turn.throughput : nil)
                        VStack(alignment: .leading, spacing: 3) {
                            HStack {
                                Text(timestampText(turn.startedAtMs)).foregroundStyle(.secondary)
                                Spacer()
                                Text(item.rateText).monospacedDigit()
                            }
                            Text(item.durationText).foregroundStyle(.secondary)
                            if !item.reasonText.isEmpty { Text(item.reasonText).foregroundStyle(.secondary) }
                        }
                        .font(.caption)
                        Divider()
                    }
                }
            }
        }
        .accessibilityIdentifier("session.detail.tps")
    }
}

struct ProjectsView: View {
    @ObservedObject var model: AppModel
    @ObservedObject private var sessionsProjectsStore: SessionsProjectsFeatureStore

    init(model: AppModel) {
        self.model = model
        self.sessionsProjectsStore = model.sessionsProjectsStore
    }
    @State private var showsFilters = false

    var body: some View {
        VStack(spacing: 0) {
            pageHeader
            if showsFilters { filters }
            Divider()
            FeatureStateView(
                state: model.projectsState, emptyTitle: "当前条件下没有项目", emptySystemImage: "folder"
            ) {
                projectSplit($0)
            }
        }
        .accessibilityIdentifier("page.projects")
    }

    private var pageHeader: some View {
        HStack(alignment: .center, spacing: 16) {
            VStack(alignment: .leading, spacing: 3) {
                Text(AppFeature.projects.title(localization: model.localization))
                    .font(.title.bold())
                Text("比较不同项目的会话、Token 和折算成本")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
            Spacer()
            Button {
                withAnimation(.snappy) { showsFilters.toggle() }
            } label: {
                Label(showsFilters ? "收起筛选" : "筛选", systemImage: "line.3.horizontal.decrease.circle")
            }
            .accessibilityIdentifier("projects.filters.toggle")
        }
        .padding(.horizontal, 18)
        .padding(.vertical, 14)
    }

    private var filters: some View {
        HStack(spacing: 10) {
            Picker("范围", selection: $model.projectOptions.range) {
                ForEach(DateRangePreset.allCases.filter {
                    guard $0 != .all else { return false }
                    switch $0 {
                    case .quotaWeek:
                        return (model.selectedProvider == .codex || model.selectedProvider == .grok || model.selectedProvider == .dsh) && model.projectOptions.exactRange != nil
                    case .quotaMonth:
                        return (model.selectedProvider == .cursor || model.selectedProvider == .grok || model.selectedProvider == .dsh) && model.projectOptions.exactRange != nil
                    default:
                        return true
                    }
                }) { Text($0.title).tag($0) }
            }
            .frame(width: 120)
            .onChange(of: model.projectOptions.range) { oldValue, newValue in
                if oldValue != newValue { model.projectOptions.exactRange = nil }
            }
            TextField("项目名称（精确匹配）", text: $model.projectOptions.projectID)
                .textFieldStyle(.roundedBorder)
            Picker("项目识别准确度", selection: $model.projectOptions.confidence) {
                Text("全部准确度").tag("all")
                Text("高").tag("high")
                Text("中").tag("medium")
                Text("低").tag("low")
                Text("未知").tag("unknown")
            }
            .frame(width: 145)
            Picker("排序", selection: $model.projectOptions.sortField) {
                Text("最近活动").tag("lastActivityAt")
                Text("Token").tag("totalTokens")
				if model.selectedProvider != .cursor {
					Text(model.selectedProvider == .grok ? "xAI 参考价" : "API 折算成本").tag("estimatedCost")
				}
                Text("名称").tag("displayName")
            }
            .frame(width: 130)
            Button("应用") { model.projectFiltersChanged() }
                .keyboardShortcut(.return, modifiers: [])
        }
        .padding(12)
        .accessibilityIdentifier("projects.filters")
    }

    private func projectSplit(_ response: Codexpulse_Core_V1_ProjectListResponse) -> some View {
        SessionsProjectsSplitView(listMinimumWidth: 320) {
            VStack(spacing: 0) {
                HStack {
                    Text("已加载 \(response.items.count) 个")
                    Spacer()
                    Text("匹配 \(numericText(response.matchedCount))")
                }
                .font(.caption)
                .foregroundStyle(.secondary)
                .padding(10)
                List(response.items, id: \.dimensionKey, selection: projectSelection) { item in
                    VStack(alignment: .leading, spacing: 5) {
                        Text(attributionText(item.project)).font(.headline).lineLimit(1)
                        HStack {
                            Text(
                                item.sessionCount.hasValue
                                    ? AppLocalizationRegistry.shared.current.quantity(
                                        "copy.count.session", count: item.sessionCount.value
                                    ) : "--"
                            )
                            Spacer()
                        }
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        TokenBreakdownView(
                            tokens: TokenBreakdownPresentation(item.totals),
                            style: .compact
                        )
                    }
                    .padding(.vertical, 4)
                    .tag(item.dimensionKey)
                    .accessibilityIdentifier("project.\(item.dimensionKey)")
                }
                if pageHasMore(response.meta) {
                    Button(model.projectsState.isLoading ? "正在加载…" : "加载更多") {
                        model.loadProjects(reset: false)
                    }
                    .disabled(model.projectsState.isLoading)
                    .padding(8)
                    .accessibilityIdentifier("projects.load-more")
                }
            }
        } detailPane: {
            projectDetail
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var projectSelection: Binding<String?> {
        Binding(get: { model.selectedProjectKey }, set: { model.selectProject($0) })
    }

    private var projectDetail: some View {
        FeatureStateView(
            state: model.projectDetailState,
            emptyTitle: model.selectedProjectKey == nil ? "选择一个项目查看详情" : "项目没有可显示的详情",
            emptySystemImage: "sidebar.right"
        ) { response in
            ProjectDetailView(
                response: response,
                isLoading: model.projectDetailState.isLoading,
                loadMore: model.loadMoreProjectDetail
            )
        }
    }
}

private struct ProjectDetailView: View {
    let response: Codexpulse_Core_V1_ProjectDetailResponse
    let isLoading: Bool
    let loadMore: () -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                Text(attributionText(response.item.project)).font(.title2.bold())
                SectionCard(title: "项目概览") {
                    KeyValueRow(
                        key: "项目识别准确度",
                        value: ProductCopy.confidence(response.item.project.confidence)
                    )
                    KeyValueRow(key: "会话", value: numericText(response.item.sessionCount))
                    TokenBreakdownView(tokens: TokenBreakdownPresentation(response.item.totals))
					if response.providerContext.effectiveProvider != AgentProvider.cursor.rawValue ||
						response.item.totals.estimatedUsdMicros.hasValue {
						KeyValueRow(
							key: estimatedCostLabel(response.providerContext.effectiveProvider),
							value: costText(response.item.totals.estimatedUsdMicros)
						)
					}
                }
                SectionCard(title: "每日趋势") {
                    if let trendPresentation {
                        TokenTrendView(points: response.daily, presentation: trendPresentation)
                    } else {
                        Text("趋势口径不可用。")
                            .foregroundStyle(.secondary)
                    }
                }
                SectionCard(title: "模型") {
                    ForEach(response.models, id: \.dimensionKey) { item in
                        VStack(alignment: .leading, spacing: 4) {
                            Text(attributionText(item.model))
                            TokenBreakdownView(
                                tokens: TokenBreakdownPresentation(item.totals),
                                style: .compact
                            )
                        }
                    }
                    if response.models.isEmpty { Text("没有模型统计。").foregroundStyle(.secondary) }
                }
                SectionCard(title: "会话") {
                    ForEach(response.sessions, id: \.sessionID) { item in
                        VStack(alignment: .leading) {
                            HStack(spacing: 6) {
                                Text(item.displayTitle.isEmpty ? "未命名会话" : item.displayTitle)
                                if let role = SessionRolePresentation(titleReason: item.titleReason) {
                                    SessionRoleBadge(role: role)
                                }
                            }
                            Text(attributionText(item.model))
                                .font(.caption)
                                .foregroundStyle(.secondary)
                            TokenBreakdownView(
                                tokens: TokenBreakdownPresentation(item.totals),
                                style: .compact
                            )
                            Divider()
                        }
                    }
                    if response.sessions.isEmpty { Text("没有会话。").foregroundStyle(.secondary) }
                    if response.sessionPage.hasMore_p || response.modelPage.hasMore_p {
                        Button(isLoading ? "正在加载…" : "加载更多详情") { loadMore() }
                            .disabled(isLoading)
                            .accessibilityIdentifier("project-detail.load-more")
                    }
                }
            }
            .padding(18)
        }
        .accessibilityIdentifier("project.detail")
    }

    private var trendPresentation: UsageTrendPresentation? {
        UsageTrendPresentation(
            granularity: "day",
            reportingTimeZone: response.reportingTimeZone
        )
    }
}

private struct TokenTrendPoint: Identifiable {
    let date: Date
    let totals: Codexpulse_Core_V1_UsageTotals

    var id: Int64 { Int64(date.timeIntervalSince1970 * 1_000) }
}

private struct TokenTrendView: View {
    private let points: [TokenTrendPoint]
    private let presentation: UsageTrendPresentation
    @State private var selectedDate: Date?

    init(
        points: [Codexpulse_Core_V1_TrendPoint],
        presentation: UsageTrendPresentation
    ) {
        let mapped: [TokenTrendPoint] = points.compactMap { point in
            guard point.startAtMs.hasValue, point.totals.totalTokens.hasValue else { return nil }
            return TokenTrendPoint(
                date: Date(
                    timeIntervalSince1970: TimeInterval(point.startAtMs.value) / 1_000
                ),
                totals: point.totals
            )
        }
        self.points = mapped
        self.presentation = presentation
        _selectedDate = State(initialValue: mapped.last?.date)
    }

    init(
        points: [Codexpulse_Core_V1_ProjectDailyPoint],
        presentation: UsageTrendPresentation
    ) {
        let mapped: [TokenTrendPoint] = points.compactMap { point in
            guard point.bucketStartAtMs.hasValue, point.totals.totalTokens.hasValue else { return nil }
            return TokenTrendPoint(
                date: Date(
                    timeIntervalSince1970: TimeInterval(point.bucketStartAtMs.value) / 1_000
                ),
                totals: point.totals
            )
        }
        self.points = mapped
        self.presentation = presentation
        _selectedDate = State(initialValue: mapped.last?.date)
    }

    var body: some View {
        if points.isEmpty {
            Text("当前范围没有趋势数据。")
                .foregroundStyle(.secondary)
        } else {
            Chart {
                ForEach(points) { point in
                    LineMark(
                        x: .value("时间", point.date),
                        y: .value("Token", point.totals.totalTokens.value)
                    )
                    .interpolationMethod(.catmullRom)
                    PointMark(
                        x: .value("时间", point.date),
                        y: .value("Token", point.totals.totalTokens.value)
                    )
                    .symbolSize(selectedPoint?.id == point.id ? 70 : 28)
                    .accessibilityLabel(presentation.detailText(for: point.date))
                    .accessibilityValue(
                        TokenQuantityFormatter.stringWithUnit(point.totals.totalTokens.value)
                    )
                }
                if let selected = selectedPoint {
                    RuleMark(x: .value("选中时间", selected.date))
                        .lineStyle(StrokeStyle(lineWidth: 1, dash: [5, 5]))
                        .foregroundStyle(.secondary)
                }
            }
            .foregroundStyle(.tint)
            .chartYAxis {
                AxisMarks(position: .trailing) { value in
                    AxisGridLine().foregroundStyle(.quaternary)
                    AxisValueLabel {
                        if let value = value.as(Int64.self) {
                            Text(TokenQuantityFormatter.compactString(value))
                        }
                    }
                }
            }
            .chartXAxis {
                AxisMarks(values: .automatic) { value in
                    AxisValueLabel {
                        if let date = value.as(Date.self) {
                            Text(presentation.axisText(for: date))
                        }
                    }
                }
            }
            .chartXSelection(value: $selectedDate)
            .frame(height: 180)

            if let selected = selectedPoint {
                VStack(alignment: .leading, spacing: 6) {
                    Text(presentation.detailText(for: selected.date))
                        .font(.subheadline.weight(.semibold))
                    TokenBreakdownView(
                        tokens: TokenBreakdownPresentation(selected.totals),
                        style: .compact
                    )
                }
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("usage-trend.selection-detail")
            }
        }
    }

    private var selectedPoint: TokenTrendPoint? {
        guard let selectedDate else { return nil }
        return points.min {
            abs($0.date.timeIntervalSince1970 - selectedDate.timeIntervalSince1970)
                < abs($1.date.timeIntervalSince1970 - selectedDate.timeIntervalSince1970)
        }
    }
}

private struct SessionRoleBadge: View {
    let role: SessionRolePresentation

    var body: some View {
        Text(role.badgeTitle())
            .font(.caption2.weight(.medium))
            .foregroundStyle(.secondary)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(Color.secondary.opacity(0.12), in: Capsule())
            .accessibilityIdentifier("session.role.\(role.rawValue)")
    }
}

private func estimatedCostLabel(_ provider: String) -> String {
	switch provider {
	case AgentProvider.cursor.rawValue: "文档价目估算"
	case AgentProvider.grok.rawValue: "xAI 参考价估算"
	case AgentProvider.dsh.rawValue, AgentProvider.agy.rawValue: "模型 API 公价估算"
	default: "API 折算成本"
	}
}

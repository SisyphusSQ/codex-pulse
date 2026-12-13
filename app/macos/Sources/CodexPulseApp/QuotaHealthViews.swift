import Charts
import CodexPulseAppSupport
import CodexPulseProtocolGenerated
import SwiftUI

struct QuotaUsageView: View {
    @ObservedObject var model: AppModel
    @ObservedObject private var quotaUsageStore: QuotaUsageFeatureStore
    @ObservedObject private var codexCardAccountStore: CodexAccountCardStore

    init(model: AppModel) {
        self.model = model
        self.quotaUsageStore = model.quotaUsageStore
        self.codexCardAccountStore = model.codexCardAccountStore
    }

	private var quotaPageTitle: String {
		switch model.selectedProvider {
		case .cursor: "Cursor 额度与用量"
		case .grok: "Grok 额度与用量"
		case .dsh: "DSH 用量"
		case .agy: "Antigravity 额度与用量"
		case .opencode: "OpenCode 2"
		case .codex, .none: "Codex 额度与用量"
		}
	}

	private var quotaPageSubtitle: String {
		switch model.selectedProvider {
		case .cursor: "跟踪月度模型额度、Grok Bot 周额度、Token 趋势、费用明细和参考价格"
		case .grok: "跟踪 credits 周期、Token 趋势、上报费用和 xAI 参考价"
		case .dsh: "跟踪本机 Session、Token 趋势与模型 API 公价估算"
		case .agy: "跟踪多配额池双窗状态、消耗节奏、Token 趋势与 API 参考价"
		case .opencode: ""
		case .codex, .none: "跟踪当前账号额度、Token 趋势、API 折算成本和参考价格"
		}
	}

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                pageHeader
                HStack(spacing: 8) {
                    Text("用量范围")
                        .foregroundStyle(.secondary)
                    Picker("用量范围", selection: $model.usageRange) {
                        ForEach(DateRangePreset.allCases.filter {
                            $0 != .all && $0 != .quotaWeek && $0 != .quotaMonth
                        }) {
                            Text($0.title).tag($0)
                        }
                    }
                    .labelsHidden()
                    .frame(width: 150)
                    .onChange(of: model.usageRange) { _, _ in model.loadUsage() }
                    Spacer()
                    if model.isGlobalRefreshing ||
                        model.quotaState.isLoadingWithoutValue ||
                        model.quotaPaceState.isLoadingWithoutValue ||
                        model.usageState.isLoadingWithoutValue ||
                        model.pricingCatalogState.isLoadingWithoutValue
                    {
                        ProgressView().controlSize(.small)
                    }
                }
                if model.selectedProvider == .agy {
                    AGYCLISetupView(
                        setup: model.agyCLISetup, localization: model.localization,
                        showLogin: model.quotaState.value?.current.windows.isEmpty ?? true
                    )
                    if model.quotaState.value == nil {
                        Button(model.localization.text("刷新额度"), systemImage: "arrow.clockwise") {
                            model.requestQuotaRefresh(source: "quota")
                        }
                        .disabled(model.quotaRefreshState == .running)
                        .accessibilityIdentifier("quota.refresh")
                    }
                }
				if model.selectedProvider != .dsh { quotaSection }
				pricingSection
                usageSection
            }
            .padding(20)
        }
        .accessibilityIdentifier("page.quota-usage")
    }

    @ViewBuilder
    private var pageHeader: some View {
        if model.selectedProvider == .codex {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .top, spacing: 24) {
                    pageHeaderCopy
                    Spacer(minLength: 24)
                    quotaAccountCard
                        .frame(width: 340)
                }
                .frame(minWidth: 760)

                VStack(alignment: .leading, spacing: 12) {
                    pageHeaderCopy
                    quotaAccountCard
                        .frame(maxWidth: 520, alignment: .leading)
                }
            }
        } else {
            pageHeaderCopy
        }
    }

    private var pageHeaderCopy: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(quotaPageTitle).font(.largeTitle.bold())
            Text(quotaPageSubtitle)
                .foregroundStyle(.secondary)
        }
    }

    private var quotaAccountCard: some View {
        QuotaCurrentAccountCard(
            summary: quotaAccountSummary,
            fallbackText: quotaAccountFallbackText,
            localization: model.localization,
            onManage: { model.navigate(to: .settings) }
        )
    }

    private var quotaAccountSummary: PopoverAccountSummaryPresentation? {
        model.quotaAccountCardSummary
    }

    private var quotaAccountFallbackText: String {
        model.quotaAccountCardFallbackText
    }

    private var quotaSection: some View {
        FeatureStateView(
            state: model.quotaState, emptyTitle: "暂时没有额度数据",
            emptySystemImage: "gauge.open.with.lines.needle.33percent"
        ) {
            QuotaContentView(
                response: $0,
				provider: model.selectedProvider ?? .codex,
                paceState: model.quotaPaceState,
                quotaRefreshState: model.quotaRefreshState,
                resetCreditsRefreshState: model.resetCreditsRefreshState,
                refresh: model.requestQuotaRefresh
            )
        }
    }

    private var usageSection: some View {
        FeatureStateView(
            state: model.usageState, emptyTitle: "当前范围暂无用量记录", emptySystemImage: "chart.xyaxis.line"
        ) {
			UsageContentView(response: $0, preset: model.usageRange, provider: model.selectedProvider ?? .codex)
        }
    }

    private var pricingSection: some View {
        FeatureStateView(
            state: model.pricingCatalogState,
            emptyTitle: "当前没有可展示的参考价格",
            emptySystemImage: "dollarsign.circle"
        ) {
            PricingCatalogView(response: $0)
        }
    }
}

private struct QuotaCurrentAccountCard: View {
    let summary: PopoverAccountSummaryPresentation?
    let fallbackText: String
    let localization: AppLocalization
    let onManage: () -> Void

    var body: some View {
        Button(action: onManage) {
            HStack(spacing: 12) {
                Image(systemName: "person.crop.circle.fill")
                    .font(.title2)
                    .foregroundStyle(.secondary)
                accountContent
                    .frame(maxWidth: .infinity, alignment: .leading)
                Image(systemName: "chevron.right")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.tertiary)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 11)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            .overlay {
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .stroke(.primary.opacity(0.08), lineWidth: 1)
            }
            .contentShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        }
        .buttonStyle(.plain)
        .help(localization.textValue("在设置中管理 Codex 账号"))
        .accessibilityIdentifier("quota.current-account")
        .accessibilityLabel(accessibilityLabel)
        .accessibilityHint(localization.textValue("在设置中管理 Codex 账号"))
    }

    @ViewBuilder
    private var accountContent: some View {
        if let summary, summary.availability == .available {
            VStack(alignment: .leading, spacing: 3) {
                Text(localization.textValue("当前账号"))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                HStack(alignment: .firstTextBaseline, spacing: 7) {
                    Text(summary.planText)
                        .font(.headline)
                    Text(summary.emailText)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                if let secondary = summary.secondaryText {
                    Text(secondary)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
        } else {
            VStack(alignment: .leading, spacing: 3) {
                Text(localization.textValue("当前账号"))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                Text(statusText)
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
            }
        }
    }

    private var statusText: String {
        summary?.accessibilityLabel ?? fallbackText
    }

    private var accessibilityLabel: String {
        if let summary, summary.availability == .available {
            return summary.accessibilityLabel
        }
        return statusText
    }
}

private struct QuotaContentView: View {
    let response: Codexpulse_Core_V1_QuotaCurrentResponse
	let provider: AgentProvider
    let paceState: FeatureLoadState<Codexpulse_Core_V1_QuotaPaceResponse>
    let quotaRefreshState: ActionState
    let resetCreditsRefreshState: ActionState
    let refresh: (String) -> Void

    private var displayWindows: [Codexpulse_Core_V1_CurrentWindow] {
        QuotaWindowDisplayResolver.displayWindows(response.current.windows)
    }

    var body: some View {
        let localization = AppLocalizationRegistry.shared.current
        VStack(alignment: .leading, spacing: 12) {
            HStack {
				Text(localization.textValue(quotaTitle)).font(.title2.bold())
                Spacer()
				if provider.supportsResetCredits {
					Menu("刷新数据", systemImage: "arrow.clockwise") {
						Button("刷新额度") { refresh("quota") }
						Button("刷新重置次数") { refresh("reset_credits") }
					}
					.disabled(isRefreshing)
					.accessibilityIdentifier("quota.refresh")
				} else {
					Button("刷新额度", systemImage: "arrow.clockwise") { refresh("quota") }
						.disabled(isRefreshing)
						.accessibilityIdentifier("quota.refresh")
				}
            }
			refreshStatus(title: "额度", state: quotaRefreshState)
			if provider != .agy,
			   let notice = QuotaRefreshPresentation.notice(response.current.refresh, localization: localization) {
				Label(notice, systemImage: "exclamationmark.triangle")
					.font(.caption)
					.foregroundStyle(.orange)
					.accessibilityIdentifier("quota.refresh.runtime")
			}
			if provider.supportsResetCredits {
				refreshStatus(title: "重置次数", state: resetCreditsRefreshState)
			}
            if provider != .agy, let failedSource = response.current.sources.first(where: {
                $0.hasFailureCode && $0.hasLastAttemptAtMs &&
                    (!$0.hasLastSuccessAtMs || $0.lastAttemptAtMs > $0.lastSuccessAtMs)
            }) {
                Label("最近一次额度更新失败：\(failureText(failedSource.failureCode))。当前显示上次成功更新的数据。", systemImage: "exclamationmark.triangle")
                    .font(.caption)
                    .foregroundStyle(.orange)
            }
            if provider == .agy {
                let pools = AGYQuotaPoolResolver.groupPools(displayWindows.map(QuotaWindowPresentation.init), displayPools: response.displayPools)
                ForEach(pools) { pool in
                    SectionCard(title: pool.displayName) {
                        LazyVGrid(
                            columns: [GridItem(.adaptive(minimum: 250), spacing: 12)],
                            alignment: .leading,
                            spacing: 12
                        ) {
                            if let primary = pool.primaryWindow {
                                agyWindowColumn(
                                    window: primary,
                                    heading: "5h",
                                    localization: localization
                                )
                            }
                            if let secondary = pool.secondaryWindow {
                                agyWindowColumn(
                                    window: secondary,
                                    heading: localization.textValue("周额度"),
                                    localization: localization
                                )
                            }
                        }
                    }
                    .accessibilityIdentifier("quota.agy.pool.\(pool.limitID)")
                }
            } else {
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 230), spacing: 12)], spacing: 12) {
                ForEach(Array(displayWindows.enumerated()), id: \.offset) { _, window in
                    let presentation = QuotaWindowPresentation(window)
                    let reset = QuotaResetPresentation(
                        resetsAtMS: presentation.resetsAtMS,
                        resetRemainingMS: presentation.resetRemainingMS
                    )
                    let progress = QuotaProgressPresentation(
                        remainingPercent: presentation.isExpired ? nil : presentation.displayRemainingPercent,
                        localization: localization
                    )
                    SectionCard(title: presentation.title) {
                        HStack(alignment: .firstTextBaseline) {
							Text(quotaUsageLabel)
                                .foregroundStyle(.secondary)
                            Spacer()
                            Text(progress.percentText)
                                .font(.system(size: 28, weight: .semibold, design: .rounded))
                                .monospacedDigit()
                                .foregroundStyle(quotaLevelColor(progress.level))
                        }
                        ProgressView(value: progress.fraction)
                            .tint(quotaLevelColor(progress.level))
                            .accessibilityLabel(quotaUsageLabel)
                            .accessibilityValue(progress.accessibilityValue)
                        KeyValueRow(
                            key: "距离重置",
                            value: reset.remainingText
                        )
                        KeyValueRow(key: "重置时间", value: reset.resetTimeText)
                            .accessibilityIdentifier(
                                "quota.window.reset-time.\(presentation.id)"
                            )
                        KeyValueRow(key: "数据状态", value: freshnessText(window.freshness))
                        if window.hasLastSuccessAtMs {
                            KeyValueRow(key: "最近成功更新", value: timestampText(window.lastSuccessAtMs))
                        }
                        if let message = presentation.unknownMessage {
                            Text(message)
                                .font(.caption)
                                .foregroundStyle(.orange)
                        }
                    }
                }
            }
            }
            if displayWindows.isEmpty {
                Text("没有窗口；这不等于额度充足。")
                    .foregroundStyle(.secondary)
            }
            QuotaPaceStateView(
                state: paceState,
                currentWindows: displayWindows,
                provider: provider
            )
			if provider == .codex {
                if response.current.paidCredits.isEmpty {
                    PaidCreditsCard(credit: .init(), localization: localization)
                }
                ForEach(response.current.paidCredits, id: \.limitID) { credit in
                    PaidCreditsCard(credit: credit, localization: localization)
                }
            }
			if provider == .codex { SectionCard(title: "重置次数") {
                let credits = response.current.resetCredits
                KeyValueRow(
                    key: "可用",
                    value: credits.hasAvailableCount ? localization.number(credits.availableCount) : "--"
                )
                if credits.hasCumulativeRemainingMs {
                    KeyValueRow(
                        key: "累计剩余时间",
                        value: ProductCopy.duration(milliseconds: credits.cumulativeRemainingMs)
                    )
                }
                if credits.hasUnknownReason {
                    Text("重置次数暂时无法获取。").font(.caption).foregroundStyle(.orange)
                }
			} }
        }
    }

	private func agyWindowColumn(
		window: QuotaWindowPresentation,
		heading: String,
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
		return VStack(alignment: .leading, spacing: 8) {
			HStack(alignment: .firstTextBaseline) {
				Text(heading)
					.font(.headline)
				Spacer()
				Text(progress.percentText)
					.font(.system(size: 24, weight: .semibold, design: .rounded))
					.monospacedDigit()
					.foregroundStyle(quotaLevelColor(progress.level))
			}
			ProgressView(value: progress.fraction)
				.tint(quotaLevelColor(progress.level))
				.accessibilityLabel(heading)
				.accessibilityValue(progress.accessibilityValue)
			KeyValueRow(key: "距离重置", value: reset.remainingText)
			KeyValueRow(key: "重置时间", value: reset.resetTimeText)
				.accessibilityIdentifier("quota.window.reset-time.\(window.id)")
			KeyValueRow(key: "数据状态", value: freshnessText(window.freshness))
			if let lastSuccess = window.lastSuccessAtMS {
				KeyValueRow(key: "最近成功更新", value: timestampText(lastSuccess))
			}
			if let message = window.unknownMessage {
				Text(message)
					.font(.caption)
					.foregroundStyle(.orange)
			}
		}
		.padding(12)
		.background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
	}

	private var quotaTitle: String {
		switch provider {
		case .cursor: "额度窗口"
		case .grok: "额度窗口"
		case .dsh, .opencode: "额度不可用"
		case .agy: "多池额度状态"
		case .codex: "当前账号额度"
		}
	}

	private var quotaUsageLabel: String {
        AppLocalizationRegistry.shared.current.textValue("剩余")
	}

    private func freshnessText(_ freshness: String) -> String {
        switch freshness {
        case "fresh", "current": "最新数据"
        case "stale": "上次更新的数据（更新延迟）"
        default: ProductCopy.status(freshness)
        }
    }

    private func failureText(_ code: String) -> String {
        switch code {
        case "timeout": "请求超时"
        case "network_unavailable":
            switch provider {
            case .codex: "Codex CLI、Node 或网络暂不可用"
            case .agy: "Antigravity 本机服务未运行或不可达"
            default: "网络不可用"
            }
        case "auth_required": "需要重新登录"
        case "http_429": "请求过于频繁"
        case "schema_incompatible": provider == .codex ? "Codex App Server 接口暂不兼容" : "数据格式暂不兼容"
        default: "数据来源暂时不可用"
        }
    }

    private var isRefreshing: Bool {
        if case .running = quotaRefreshState { return true }
        if case .running = resetCreditsRefreshState { return true }
        return false
    }

    @ViewBuilder
    private func refreshStatus(title: String, state: ActionState) -> some View {
        switch state {
        case .idle:
            EmptyView()
        case .running:
            Label("正在更新\(title)…", systemImage: "arrow.clockwise")
                .font(.caption).foregroundStyle(.secondary)
        case .succeeded(let message):
            Label(message, systemImage: "checkmark.circle")
                .font(.caption).foregroundStyle(.green)
        case .skipped(let message):
            Label(message, systemImage: "clock")
                .font(.caption).foregroundStyle(.secondary)
        case .unavailable:
            Label("\(title)暂时无法更新", systemImage: "exclamationmark.triangle")
                .font(.caption).foregroundStyle(.orange)
        }
    }
}

private struct DatedTrendBucket: Identifiable {
    let bucket: UsageModelTrendBucket
    let date: Date

    var id: String { bucket.id }
}

private struct UsageContentView: View {
    let response: Codexpulse_Core_V1_UsageCostResponse
    let preset: DateRangePreset
    let provider: AgentProvider

	private func estimatedCostCaption(_ value: Codexpulse_Core_V1_NumericValue) -> String {
		switch provider {
		case .cursor: "文档价目估算 \(costText(value))"
		case .grok: "xAI 参考价估算 \(costText(value))"
		case .opencode: "—"
		case .dsh, .agy: "模型 API 公价估算 \(costText(value))"
		case .codex: "API 折算成本 \(costText(value))"
		}
	}

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("用量与趋势").font(.title2.bold())
			if provider == .codex {
				Text(localizedCopy("当前 Codex Home 已采集"))
					.font(.caption)
					.foregroundStyle(.secondary)
			}
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 210), spacing: 12)], spacing: 12) {
                MetricCard(
                    title: "Token 用量", value: numericText(response.totals.totalTokens),
					detail: response.totals.totalTokens.hasValue ? "当前范围精确总量" : "数据源未提供", systemImage: "number")
				if provider == .codex { MetricCard(
                    title: "API 折算成本", value: costText(response.totals.estimatedUsdMicros),
					detail: "按 API 价格折算", systemImage: "dollarsign.circle") }
				if provider == .cursor { MetricCard(
					title: "Cursor 上报费用", value: response.hasReportedUsdMicros ? costText(response.reportedUsdMicros) : "--",
					detail: response.hasReportedUsdMicros ? "Cursor Dashboard 实际上报" : "数据源未提供", systemImage: "dollarsign.circle") }
				if provider == .grok { MetricCard(
					title: "Grok 上报费用", value: response.hasReportedUsdMicros ? costText(response.reportedUsdMicros) : "--",
					detail: response.hasReportedUsdMicros ? "turn_completed 完整 ticks" : "来源未提供完整成本", systemImage: "dollarsign.circle") }
				if provider == .cursor { MetricCard(
					title: "文档价目估算", value: costText(response.totals.estimatedUsdMicros),
					detail: response.totals.estimatedUsdMicros.hasValue ? "固定版本模型价目" : "当前模型未列入价目", systemImage: "function") }
				if provider == .grok { MetricCard(
					title: "xAI 参考价估算", value: costText(response.totals.estimatedUsdMicros),
					detail: response.totals.estimatedUsdMicros.hasValue ? "固定版本 xAI 价目" : "当前模型未列入价目", systemImage: "function") }
				if provider == .cursor, response.hasCursorBilling { MetricCard(
					title: "本账期消费", value: costText(response.cursorBilling.totalSpendUsdMicros),
					detail: "Cursor Dashboard spending", systemImage: "calendar") }
				if provider == .codex { MetricCard(
					title: "活动轮次", value: numericText(response.totals.turnCount), detail: "已整理的活动记录",
					systemImage: "arrow.triangle.2.circlepath") }
				if provider == .cursor { MetricCard(
					title: "请求数", value: numericText(response.totals.turnCount), detail: "按 generation_id 去重",
					systemImage: "arrow.triangle.2.circlepath") }
				if provider == .grok { MetricCard(
					title: "完成轮次", value: numericText(response.totals.turnCount), detail: "turn_completed 计数",
					systemImage: "arrow.triangle.2.circlepath") }
				if provider == .agy { MetricCard(
					title: "模型 API 公价估算", value: costText(response.totals.estimatedUsdMicros),
					detail: response.totals.estimatedUsdMicros.hasValue ? "固定版本公开 API 价目" : "部分模型未列入价目", systemImage: "dollarsign.circle") }
				if provider == .agy { MetricCard(
					title: "缓存命中率", value: agyCacheHitRateText,
					detail: "缓存输入 ÷ 全部输入", systemImage: "bolt.horizontal.circle") }
				if provider == .agy { MetricCard(
					title: "活动步骤", value: numericText(response.totals.turnCount),
					detail: "已采集的生成步骤", systemImage: "arrow.triangle.2.circlepath") }
				if provider == .codex || provider == .agy { MetricCard(
                    title: "暂未折算", value: numericText(response.totals.unpricedTurnCount), detail: "等待价格信息",
					systemImage: "questionmark.circle") }
			}
			if provider == .cursor, response.hasCursorBilling {
				SectionCard(title: "Cursor 账期") {
					KeyValueRow(key: "已消费", value: costText(response.cursorBilling.totalSpendUsdMicros))
					KeyValueRow(key: "套餐包含", value: costText(response.cursorBilling.includedUsdMicros))
					KeyValueRow(key: "Bonus", value: costText(response.cursorBilling.bonusUsdMicros))
					KeyValueRow(key: "剩余", value: costText(response.cursorBilling.remainingUsdMicros))
					KeyValueRow(key: "上限", value: costText(response.cursorBilling.limitUsdMicros))
				}
			}
            SectionCard(title: "按模型统计") {
                if response.models.isEmpty {
                    Text("当前范围没有模型用量。")
                        .foregroundStyle(.secondary)
                }
                ForEach(response.models, id: \.dimensionKey) { item in
                    VStack(alignment: .leading, spacing: 5) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(attributionText(item.model))
                        }
                        TokenBreakdownView(
                            tokens: TokenBreakdownPresentation(item.totals),
                            style: .compact
                        )
						if item.totals.estimatedUsdMicros.hasValue { Text(estimatedCostCaption(item.totals.estimatedUsdMicros))
                            .font(.caption)
							.foregroundStyle(.secondary) }
                    }
                    .accessibilityIdentifier("usage.model.\(item.dimensionKey)")
                    Divider()
                }
            }
            UsageTrendView(response: response, preset: preset)
            if (provider == .codex || provider == .agy), !response.unpricedReasons.isEmpty {
                SectionCard(title: "未计价原因") {
                    ForEach(response.unpricedReasons, id: \.reason) { reason in
                        KeyValueRow(key: "等待价格信息", value: numericText(reason.count))
                    }
                }
            }
        }
    }

    private var agyCacheHitRateText: String {
        guard let rate = SessionCacheHitRatePresentation.usagePercent(response) else { return "--" }
        return AppLocalizationRegistry.shared.current.percent(rate, fractionDigits: 1)
    }
}

private struct UsageTrendView: View {
    let preset: DateRangePreset
    let range: Codexpulse_Core_V1_UTCTimeRange
    @State private var selectedTrendDate: Date?

    private let chartPresentation: UsageTrendChartPresentation?
    private let datedTrendBuckets: [DatedTrendBucket]

    init(response: Codexpulse_Core_V1_UsageCostResponse, preset: DateRangePreset) {
        self.range = response.range
        self.preset = preset
        self.chartPresentation = UsageTrendChartPresentation(preset: preset, range: response.range)
        self.datedTrendBuckets = UsageModelTrendResolver.buckets(response).compactMap { bucket in
            guard let startAtMS = bucket.startAtMS else { return nil }
            return DatedTrendBucket(
                bucket: bucket,
                date: Date(timeIntervalSince1970: TimeInterval(startAtMS) / 1_000)
            )
        }
    }

    private var selectedTrendBucket: UsageModelTrendBucket? {
        guard let selectedTrendDate else { return nil }
        return datedTrendBuckets.min {
            abs($0.date.timeIntervalSince(selectedTrendDate))
                < abs($1.date.timeIntervalSince(selectedTrendDate))
        }?.bucket
    }

    var body: some View {
        SectionCard(title: chartPresentation?.sectionTitle ?? "用量趋势") {
            if datedTrendBuckets.isEmpty {
                Text("当前范围没有趋势点。")
                    .foregroundStyle(.secondary)
            } else if let chartPresentation {
                Chart {
                    ForEach(datedTrendBuckets) { datedBucket in
                        ForEach(datedBucket.bucket.segments) { segment in
                            BarMark(
                                x: .value("时间", datedBucket.date),
                                y: .value("Token", segment.tokens),
                                width: .fixed(preset == .sevenDays ? 96 : 24)
                            )
                            .foregroundStyle(by: .value("模型", segment.modelName))
                            .cornerRadius(3)
                            .accessibilityLabel(
                                "\(chartPresentation.detailText(for: datedBucket.date)) · \(segment.modelName)"
                            )
                            .accessibilityValue(
                                TokenQuantityFormatter.stringWithUnit(segment.tokens)
                            )
                        }
                    }
                    if let selected = selectedTrendBucket,
                       let startAtMS = selected.startAtMS
                    {
                        RuleMark(
                            x: .value(
                                "选中时间",
                                Date(timeIntervalSince1970: TimeInterval(startAtMS) / 1_000)
                            )
                        )
                        .foregroundStyle(Color.secondary.opacity(0.55))
                        .lineStyle(StrokeStyle(lineWidth: 1, dash: [4, 4]))
                        .annotation(
                            position: .top,
                            alignment: .leading,
                            spacing: 8,
                            overflowResolution: .init(x: .fit(to: .chart), y: .disabled)
                        ) {
                            selectedTrendDetail(selected, chartPresentation: chartPresentation)
                        }
                    }
                }
                .chartXScale(domain: chartPresentation.domain)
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
                    AxisMarks(values: chartPresentation.axisTicks) { value in
                        AxisGridLine().foregroundStyle(.quaternary)
                        AxisTick()
                        switch chartPresentation.granularity {
                        case .hour:
                            AxisValueLabel(
                                format: .dateTime.hour().minute(),
                                anchor: .top
                            )
                        case .day:
                            AxisValueLabel(
                                format: .dateTime.month().day(),
                                anchor: .top
                            )
                        }
                    }
                }
                .chartLegend(position: .bottom, alignment: .leading, spacing: 12)
                .chartXSelection(value: $selectedTrendDate)
                .chartOverlay { proxy in
                    GeometryReader { geometry in
                        Rectangle()
                            .fill(.clear)
                            .contentShape(Rectangle())
                            .onContinuousHover { phase in
                                switch phase {
                                case .active(let location):
                                    guard let plotFrame = proxy.plotFrame else {
                                        selectedTrendDate = nil
                                        return
                                    }
                                    let plotRect = geometry[plotFrame]
                                    guard plotRect.contains(location) else {
                                        selectedTrendDate = nil
                                        return
                                    }
                                    selectedTrendDate = proxy.value(
                                        atX: location.x - plotRect.origin.x,
                                        as: Date.self
                                    )
                                case .ended:
                                    selectedTrendDate = nil
                                }
                            }
                    }
                }
                .frame(height: 220)
                .onChange(of: range.startAtMs) { _, _ in selectedTrendDate = nil }
                .onChange(of: range.endAtMs) { _, _ in selectedTrendDate = nil }
            } else {
                Text("趋势时间范围不可用。")
                    .foregroundStyle(.secondary)
            }
        }
    }

    private func selectedTrendDetail(
        _ bucket: UsageModelTrendBucket,
        chartPresentation: UsageTrendChartPresentation
    ) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            if let startAtMS = bucket.startAtMS {
                Text(chartPresentation.detailText(
                    for: Date(timeIntervalSince1970: TimeInterval(startAtMS) / 1_000)
                ))
                .font(.caption.weight(.semibold))
            } else {
                Text(bucket.key)
                    .font(.caption.weight(.semibold))
            }
            TokenBreakdownView(tokens: bucket.tokenBreakdown, style: .compact)
            if bucket.breakdownAvailable {
                Divider()
                ForEach(bucket.segments) { segment in
                    HStack(spacing: 10) {
                        Text(segment.modelName)
                            .lineLimit(1)
                        Spacer(minLength: 12)
                        Text("\(TokenQuantityFormatter.string(segment.tokens)) · \(shareText(segment.tokens, total: bucket.totalTokens))")
                            .monospacedDigit()
                            .foregroundStyle(.secondary)
                    }
                    .font(.caption)
                }
            } else {
                Text("模型明细暂不可用")
                    .font(.caption)
                    .foregroundStyle(.orange)
            }
        }
        .padding(10)
        .frame(minWidth: 230, maxWidth: 340, alignment: .leading)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
        .overlay {
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .stroke(.quaternary, lineWidth: 1)
        }
    }

    private func shareText(_ tokens: Int64, total: Int64) -> String {
        guard total > 0 else { return "0%" }
        return AppLocalizationRegistry.shared.current.percent(
            Double(tokens) / Double(total) * 100,
            fractionDigits: 1
        )
    }
}

private struct PricingCatalogView: View {
    let response: Codexpulse_Core_V1_PricingCatalogCurrentResponse

	private var catalogProvider: AgentProvider {
		AgentProvider(rawValue: response.providerContext.effectiveProvider) ?? .codex
	}

	private var usesPublishedCatalog: Bool {
		catalogProvider.usesOfficialPeriodRing || catalogProvider == .agy || catalogProvider == .dsh
	}

    private var rows: [ReferencePriceTableRow] {
        response.items
			.filter { ReferencePriceFormatter.shouldDisplay($0, usesPublishedCatalog: usesPublishedCatalog) }
            .sorted { $0.modelID < $1.modelID }
            .map { ReferencePriceTableRow(item: $0, currency: response.currency) }
    }

    private var tableHeight: CGFloat {
        max(220, min(360, CGFloat(rows.count) * 24 + 40))
    }

    var body: some View {
        SectionCard(title: "模型参考价格") {
			Text(referencePriceTitle)
                .font(.subheadline.weight(.medium))
			Text(referencePriceNotice)
                .font(.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            Table(rows) {
                TableColumn("模型") { row in
                    Text(row.modelID)
                        .font(.body.monospaced())
                        .textSelection(.enabled)
                }
                .width(min: 150, ideal: 190)
                TableColumn("输入") { row in
                    priceText(row.input)
                }
                .width(min: 72, ideal: 90)
				if catalogProvider == .cursor {
					TableColumn("缓存写入") { row in
						priceText(row.cacheWrite)
					}
					.width(min: 88, ideal: 105)
				}
				TableColumn(catalogProvider == .cursor ? "缓存读取" : "缓存输入") { row in
                    priceText(row.cachedInput)
                }
                .width(min: 88, ideal: 110)
                TableColumn("输出") { row in
                    priceText(row.output)
                }
                .width(min: 72, ideal: 90)
            }
            .tableStyle(.inset(alternatesRowBackgrounds: false))
            .scrollContentBackground(.hidden)
            .background(Color.clear)
            .frame(height: tableHeight)
            .accessibilityIdentifier("pricing.catalog.table")

            HStack(spacing: 10) {
                Text(snapshotText)
                    .font(.caption)
                    .foregroundStyle(.tertiary)
                if catalogProvider == .dsh {
                    HStack {
                        Link("DeepSeek 官方价格", destination: URL(string: "https://api-docs.deepseek.com/quick_start/pricing/")!)
                        Link("OpenAI 官方价格", destination: URL(string: "https://developers.openai.com/api/docs/pricing")!)
                    }
                    .font(.caption)
                } else if catalogProvider == .agy {
                    HStack(spacing: 8) {
                        Text("Antigravity 版本化 API 参考目录")
                            .foregroundStyle(.secondary)
                        Link("Antigravity 官网", destination: URL(string: "https://antigravity.google/")!)
                    }
                    .font(.caption)
                } else if let sourceURL = ReferencePriceFormatter.sourceURL(response) {
					Link(catalogSourceLinkTitle, destination: sourceURL)
                        .font(.caption)
                }
            }
        }
        .accessibilityIdentifier("pricing.catalog")
    }

	private var referencePriceTitle: String {
		switch catalogProvider {
		case .opencode: return "OpenCode 2"
		case .dsh: return "DSH 模型 API 参考价 · \(response.currency) / 100 万 Token"
		case .cursor:
			return "Cursor 模型参考价 · \(response.currency) / 100 万 Token"
		case .grok:
			return "xAI 模型参考价 · \(response.currency) / 100 万 Token"
		case .agy:
			return "Antigravity 模型 API 参考价 · \(response.currency) / 100 万 Token"
		case .codex:
			return "OpenAI API Standard 基础文本参考价 · \(response.currency) / 100 万 Token"
		}
	}

	private var referencePriceNotice: String {
		switch catalogProvider {
		case .opencode: return ""
		case .dsh: return AppLocalizationRegistry.shared.current.text("dsh.pricing.reference-notice")
		case .cursor:
			return "来自 Cursor 官方 Models & Pricing。实际费用优先使用 Dashboard 上报值；Grok 4.6 在 2026-08-12 至 2026-08-19 的限时折扣仅用于对应时间内的费用估算。"
		case .grok:
			return "来自 xAI 官方定价页的固定版本参考价。reported cost 与 estimated cost 分开展示，不进入 Codex 或 Cursor catalog。"
		case .agy:
			return "来自 Antigravity 公开 API 参考定价快照（按生效时间分段）。仅用于本地 API 等价估算，不代表 Google AI 订阅账单；未知模型保持未计价，不猜价。"
		case .codex:
			return "仅用于 API 等价折算，不是 Codex 订阅账单。按 Standard 基础文本估算，缓存写入费用未计入；长上下文、Batch、Flex、Fast mode（原 Priority）和区域处理等可能适用不同费率。"
		}
	}

	private var catalogSourceLinkTitle: String {
		switch catalogProvider {
		case .cursor: "Cursor 官方价格"
		case .grok: "xAI 官方价格"
		case .dsh: "DeepSeek 官方价格"
		case .agy: "Antigravity 参考价格"
		case .opencode: "OpenCode 2"
		case .codex: "OpenAI 官方价格"
		}
	}

    private var snapshotText: String {
        let localization = AppLocalizationRegistry.shared.current
        let verified = ReferencePriceFormatter.verifiedDate(response.verifiedAtMs)
        return if let verified {
            localization.format(
                "价格快照 %@ · 验证于 %@", String(response.pricingVersion), verified
            )
        } else {
            localization.format("价格快照 %@", String(response.pricingVersion))
        }
    }

    private func priceText(_ value: String) -> some View {
        Text(value)
            .font(.body.monospacedDigit())
    }
}

private struct ReferencePriceTableRow: Identifiable {
    let id: String
    let modelID: String
    let input: String
	let cacheWrite: String
    let cachedInput: String
    let output: String

    init(item: Codexpulse_Core_V1_ModelReferencePrice, currency: String) {
        id = item.modelID
        modelID = item.modelID
        input = ReferencePriceFormatter.rate(item.inputMicros, currency: currency)
		cacheWrite = ReferencePriceFormatter.rate(item.cacheWriteMicros, currency: currency)
        cachedInput = ReferencePriceFormatter.rate(item.cachedInputMicros, currency: currency)
        output = ReferencePriceFormatter.rate(item.outputMicros, currency: currency)
    }
}

struct LocalStatusView: View {
    @ObservedObject var model: AppModel
    @ObservedObject private var localStatusStore: LocalStatusFeatureStore

    init(model: AppModel) {
        self.model = model
        self.localStatusStore = model.localStatusStore
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                VStack(alignment: .leading, spacing: 3) {
                    Text("本机状态").font(.largeTitle.bold())
                    Text("检查数据更新和本地资源使用情况")
                        .foregroundStyle(.secondary)
                }
                FeatureStateView(
                    state: model.healthProjectionState, emptyTitle: "暂时没有状态数据",
                    emptySystemImage: "heart.slash"
                ) {
                    HealthProjectionView(response: $0)
                }
                RuntimeControlPanel(state: model.runtimeActionState, runAction: model.runRuntimeAction)
                FeatureStateView(
                    state: model.dataHealthState, emptyTitle: "暂时没有资源数据",
                    emptySystemImage: "waveform.path.ecg"
                ) {
                    DataHealthView(response: $0)
                }
                healthEvents
            }
            .padding(20)
        }
        .accessibilityIdentifier("page.local-status")
    }

    private var healthEvents: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("状态提醒").font(.title2.bold())
                Spacer()
                Text("范围")
                    .foregroundStyle(.secondary)
                Picker("范围", selection: activeFilter) {
                    Text("仅活动中").tag("true")
                    Text("已解决").tag("false")
                    Text("全部").tag("all")
                }
                .labelsHidden()
                .frame(width: 140)
                .onChange(of: activeFilter.wrappedValue) { _, _ in model.healthFiltersChanged() }
                Text("严重性")
                    .foregroundStyle(.secondary)
                Picker("严重性", selection: severityFilter) {
                    Text("全部级别").tag("all")
                    Text("信息").tag("info")
                    Text("警告").tag("warning")
                    Text("错误").tag("error")
                    Text("严重").tag("critical")
                }
                .labelsHidden()
                .frame(width: 130)
                .onChange(of: severityFilter.wrappedValue) { _, _ in model.healthFiltersChanged() }
            }
            FeatureStateView(
                state: model.healthState, emptyTitle: "当前条件下没有状态提醒", emptySystemImage: "checkmark.circle"
            ) {
                HealthEventsView(
                    response: $0,
                    selected: Binding(
                        get: { model.selectedHealthEventID }, set: { model.selectHealthEvent($0) }),
                    detailState: model.healthDetailState,
                    isLoading: model.healthState.isLoading,
                    loadMore: { model.loadHealth(reset: false) }
                )
            }
        }
    }

    private var activeFilter: Binding<String> {
        Binding(
            get: { model.healthOptions.firstValues.first ?? "all" },
            set: {
                model.healthOptions.firstField = $0 == "all" ? "" : "active"
                model.healthOptions.firstValues = $0 == "all" ? [] : [$0]
            }
        )
    }

    private var severityFilter: Binding<String> {
        Binding(
            get: { model.healthOptions.secondValues.first ?? "all" },
            set: {
                model.healthOptions.secondField = $0 == "all" ? "" : "severity"
                model.healthOptions.secondValues = $0 == "all" ? [] : [$0]
            }
        )
    }
}

private struct HealthProjectionView: View {
    let response: Codexpulse_Core_V1_HealthProjectionResponse

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("本机状态").font(.title2.bold())
                Spacer()
                StatusPill(text: response.hasLevel ? response.level : "unknown")
                if response.stale {
                    Label("正在更新", systemImage: "arrow.clockwise")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            if response.hasPrimary {
                SectionCard(title: ProductCopy.component(response.primary.component)) {
                    KeyValueRow(key: "状态", value: ProductCopy.status(response.primary.level))
                    KeyValueRow(key: "影响", value: ProductCopy.impact(response.primary.impact))
                    KeyValueRow(key: "保护", value: ProductCopy.protection(response.primary.protection))
                    KeyValueRow(
                        key: "建议操作", value: ProductCopy.recoveryAction(response.primary.recoveryAction))
                }
            }
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 230), spacing: 12)], spacing: 12) {
                ForEach(response.components, id: \.component) { component in
                    SectionCard(title: ProductCopy.component(component.component)) {
                        StatusPill(text: component.level)
                        Text(ProductCopy.reason(component.reason))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                        if !component.recoveryAction.isEmpty {
                            Text("建议操作：\(ProductCopy.recoveryAction(component.recoveryAction))")
                                .font(.caption)
                        }
                    }
                }
            }
        }
    }
}

private struct RuntimeControlPanel: View {
    let state: ActionState
    let runAction: (RuntimeControlAction) -> Void

    var body: some View {
        SectionCard(title: "数据更新控制") {
            Text("暂停或恢复本机数据更新。高影响操作会再次确认。")
                .font(.caption)
                .foregroundStyle(.secondary)
            HStack {
                ForEach(RuntimeControlAction.allCases, id: \.rawValue) { action in
                    RuntimeActionControl(action: action, state: state, execute: runAction, showsStatus: false)
                }
            }
            switch state {
            case .idle:
                EmptyView()
            case .running:
                Label("正在执行操作…", systemImage: "arrow.clockwise")
                    .font(.caption).foregroundStyle(.secondary)
            case .succeeded:
                Label("操作已完成", systemImage: "checkmark.circle")
                    .font(.caption).foregroundStyle(.green)
            case .skipped:
                Label("操作未执行", systemImage: "clock")
                    .font(.caption).foregroundStyle(.secondary)
            case .unavailable:
                Label("操作暂时不可用", systemImage: "exclamationmark.triangle")
                    .font(.caption).foregroundStyle(.orange)
            }
        }
    }
}

private struct DataHealthView: View {
    let response: Codexpulse_Core_V1_DataHealthResponse

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("数据健康").font(.title2.bold())
            if response.hasLatest {
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 190), spacing: 12)], spacing: 12) {
                    MetricCard(
                        title: "CPU",
                        value: AppLocalizationRegistry.shared.current.percent(
                            response.latest.cpuPercent, fractionDigits: 1
                        ),
                        detail: "当前使用率", systemImage: "cpu")
                    MetricCard(
                        title: "内存", value: bytesText(response.latest.rssBytes), detail: "当前占用",
                        systemImage: "memorychip")
                    MetricCard(
                        title: "数据库", value: bytesText(response.latest.dbBytes), detail: "本机数据大小",
                        systemImage: "externaldrive")
                    MetricCard(
                        title: "待处理", value: numericText(response.latest.liveQueueDepth), detail: "等待更新的项目",
                        systemImage: "tray.full")
                }
            } else {
                Text("暂时没有最新资源数据。")
                    .foregroundStyle(.secondary)
            }
            SectionCard(title: "数据更新") {
                KeyValueRow(key: "完成更新次数", value: numericText(response.scheduler.completedCycles))
                KeyValueRow(key: "失败更新次数", value: numericText(response.scheduler.failedCycles))
                KeyValueRow(key: "状态正常的数据源", value: numericText(response.sources.current))
                KeyValueRow(key: "需要更新的数据源", value: numericText(response.sources.stale))
                KeyValueRow(key: "暂不可用的数据源", value: numericText(response.sources.unavailable))
            }
        }
    }
}

private struct HealthEventsView: View {
    let response: Codexpulse_Core_V1_HealthListResponse
    @Binding var selected: String?
    let detailState: FeatureLoadState<Codexpulse_Core_V1_HealthDetailResponse>
    let isLoading: Bool
    let loadMore: () -> Void

    var body: some View {
        VStack(spacing: 10) {
            List(response.items, id: \.eventID, selection: $selected) { item in
                HStack {
                    VStack(alignment: .leading) {
                        Text(ProductCopy.eventName(
                            item.eventID == "light-index-token-scan-failed" ? item.eventID : item.code
                        ))
                        .font(.headline)
                        Text(ProductCopy.component(item.component)).font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer()
                    StatusPill(text: item.severity)
                    StatusPill(text: item.active ? "active" : "resolved")
                }
                .tag(item.eventID)
                .accessibilityIdentifier("health-event.\(item.eventID)")
            }
            .frame(minHeight: 180, idealHeight: 240)
            .onChange(of: selected) { _, next in
                // The parent binding routes selection through AppModel.
                _ = next
            }
            if pageHasMore(response.meta) {
                Button(isLoading ? "正在加载…" : "加载更多提醒") { loadMore() }
                    .disabled(isLoading)
                    .accessibilityIdentifier("health.load-more")
            }
            FeatureStateView(
                state: detailState, emptyTitle: "选择一个事件查看恢复建议", emptySystemImage: "stethoscope"
            ) { detail in
                SectionCard(title: "状态详情") {
                    KeyValueRow(key: "影响", value: ProductCopy.impact(detail.item.impact))
                    KeyValueRow(key: "保护", value: ProductCopy.protection(detail.item.protection))
                    KeyValueRow(key: "出现次数", value: numericText(detail.item.occurrenceCount))
                    KeyValueRow(
                        key: "建议操作",
                        value: ProductCopy.recoveryAction(detail.item.recoveryAction.kind)
                    )
                }
            }
        }
    }
}

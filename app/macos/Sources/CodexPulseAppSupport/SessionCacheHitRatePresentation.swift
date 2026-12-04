import CodexPulseProtocolGenerated

public struct SessionCacheHitRatePresentation: Equatable, Sendable {
    public let rateText: String

    public init(
        _ rate: Codexpulse_Core_V1_NumericValue?,
        localization: AppLocalization = AppLocalizationRegistry.shared.current
    ) {
        guard let rate, rate.hasValue, !rate.hasUnknownReason,
              rate.unit == "basis_points", (0...10_000).contains(rate.value) else {
            rateText = "--"
            return
        }
        rateText = localization.percent(Double(rate.value) / 100, fractionDigits: 1)
    }

    public static func usagePercent(_ response: Codexpulse_Core_V1_UsageCostResponse) -> Double? {
        if response.hasCacheHitRate, response.cacheHitRate.isFinite {
            return min(max(response.cacheHitRate, 0), 100)
        }
        guard response.totals.inputTokens.hasValue,
              response.totals.cachedInputTokens.hasValue,
              response.totals.inputTokens.value > 0,
              response.totals.cachedInputTokens.value >= 0,
              response.totals.cachedInputTokens.value <= response.totals.inputTokens.value
        else { return nil }
        return min(
            max(
                Double(response.totals.cachedInputTokens.value)
                    / Double(response.totals.inputTokens.value) * 100,
                0
            ),
            100
        )
    }

    public static func usageRateText(
        _ response: Codexpulse_Core_V1_UsageCostResponse,
        localization: AppLocalization = AppLocalizationRegistry.shared.current
    ) -> String {
        guard let percent = usagePercent(response) else { return "--" }
        return localization.percent(percent, fractionDigits: 1)
    }
}

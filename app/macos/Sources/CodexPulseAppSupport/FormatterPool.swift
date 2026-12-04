import Foundation

/// Thread-safe cache of `DateFormatter`, `NumberFormatter`, and `RelativeDateTimeFormatter`
/// instances shared across presentation models and SwiftUI views.
/// All formatting operations execute while holding the internal lock so Foundation formatters
/// are never mutated or read concurrently across threads.
public final class FormatterPool: @unchecked Sendable {
    public static let shared = FormatterPool()

    private struct DateFormatKey: Hashable {
        let format: String
        let localeIdentifier: String
        let timeZoneIdentifier: String
        let isLenient: Bool
        let gregorian: Bool
    }

    private struct DateTemplateKey: Hashable {
        let template: String
        let localeIdentifier: String
        let timeZoneIdentifier: String
    }

    private struct DateStyleKey: Hashable {
        let dateStyle: UInt
        let timeStyle: UInt
        let localeIdentifier: String
        let timeZoneIdentifier: String
        let gregorian: Bool
    }

    private struct NumberFormatKey: Hashable {
        let style: UInt
        let localeIdentifier: String
        let usesGroupingSeparator: Bool
        let minimumFractionDigits: Int
        let maximumFractionDigits: Int
    }

    private struct RelativeDateKey: Hashable {
        let localeIdentifier: String
        let unitsStyle: Int
    }

    private static let maximumCacheEntries = 256

    private let lock = NSLock()
    private var dateFormatters: [DateFormatKey: DateFormatter] = [:]
    private var templateFormatters: [DateTemplateKey: DateFormatter] = [:]
    private var styleFormatters: [DateStyleKey: DateFormatter] = [:]
    private var numberFormatters: [NumberFormatKey: NumberFormatter] = [:]
    private var relativeFormatters: [RelativeDateKey: RelativeDateTimeFormatter] = [:]

    private init() {}

    public func formatDate(
        _ date: Date,
        format: String,
        locale: Locale,
        timeZone: TimeZone = .current,
        isLenient: Bool = true,
        gregorian: Bool = true
    ) -> String {
        let key = DateFormatKey(
            format: format,
            localeIdentifier: locale.identifier,
            timeZoneIdentifier: timeZone.identifier,
            isLenient: isLenient,
            gregorian: gregorian
        )
        return lock.withLock {
            let formatter = cachedDateFormatter(for: key, locale: locale, timeZone: timeZone)
            return formatter.string(from: date)
        }
    }

    public func parseDate(
        _ string: String,
        format: String,
        locale: Locale,
        timeZone: TimeZone,
        isLenient: Bool = false,
        gregorian: Bool = true
    ) -> Date? {
        let key = DateFormatKey(
            format: format,
            localeIdentifier: locale.identifier,
            timeZoneIdentifier: timeZone.identifier,
            isLenient: isLenient,
            gregorian: gregorian
        )
        return lock.withLock {
            let formatter = cachedDateFormatter(for: key, locale: locale, timeZone: timeZone)
            return formatter.date(from: string)
        }
    }

    public func formatDate(
        _ date: Date,
        template: String,
        locale: Locale,
        timeZone: TimeZone = .current
    ) -> String {
        let key = DateTemplateKey(
            template: template,
            localeIdentifier: locale.identifier,
            timeZoneIdentifier: timeZone.identifier
        )
        return lock.withLock {
            if let existing = templateFormatters[key] {
                return existing.string(from: date)
            }
            if templateFormatters.count >= Self.maximumCacheEntries {
                templateFormatters.removeAll(keepingCapacity: true)
            }
            let formatter = DateFormatter()
            formatter.locale = locale
            formatter.timeZone = timeZone
            formatter.setLocalizedDateFormatFromTemplate(template)
            templateFormatters[key] = formatter
            return formatter.string(from: date)
        }
    }

    public func formatDate(
        _ date: Date,
        dateStyle: DateFormatter.Style,
        timeStyle: DateFormatter.Style,
        locale: Locale,
        timeZone: TimeZone = .current,
        gregorian: Bool = false
    ) -> String {
        let key = DateStyleKey(
            dateStyle: dateStyle.rawValue,
            timeStyle: timeStyle.rawValue,
            localeIdentifier: locale.identifier,
            timeZoneIdentifier: timeZone.identifier,
            gregorian: gregorian
        )
        return lock.withLock {
            if let existing = styleFormatters[key] {
                return existing.string(from: date)
            }
            if styleFormatters.count >= Self.maximumCacheEntries {
                styleFormatters.removeAll(keepingCapacity: true)
            }
            let formatter = DateFormatter()
            if gregorian {
                var calendar = Calendar(identifier: .gregorian)
                calendar.timeZone = timeZone
                formatter.calendar = calendar
            }
            formatter.locale = locale
            formatter.timeZone = timeZone
            formatter.dateStyle = dateStyle
            formatter.timeStyle = timeStyle
            styleFormatters[key] = formatter
            return formatter.string(from: date)
        }
    }

    public func formatInteger(_ value: Int64, locale: Locale) -> String {
        let key = NumberFormatKey(
            style: NumberFormatter.Style.decimal.rawValue,
            localeIdentifier: locale.identifier,
            usesGroupingSeparator: true,
            minimumFractionDigits: 0,
            maximumFractionDigits: 0
        )
        return lock.withLock {
            let formatter = cachedNumberFormatter(for: key, locale: locale)
            return formatter.string(from: NSNumber(value: value)) ?? String(value)
        }
    }

    public func formatDecimal(
        _ value: Double,
        locale: Locale,
        usesGroupingSeparator: Bool = false,
        minimumFractionDigits: Int = 0,
        maximumFractionDigits: Int
    ) -> String {
        let key = NumberFormatKey(
            style: NumberFormatter.Style.decimal.rawValue,
            localeIdentifier: locale.identifier,
            usesGroupingSeparator: usesGroupingSeparator,
            minimumFractionDigits: minimumFractionDigits,
            maximumFractionDigits: maximumFractionDigits
        )
        return lock.withLock {
            let formatter = cachedNumberFormatter(for: key, locale: locale)
            return formatter.string(from: NSNumber(value: value)) ?? String(value)
        }
    }

    public func formatPercent(
        _ value: Double,
        locale: Locale,
        fractionDigits: Int = 0
    ) -> String {
        let key = NumberFormatKey(
            style: NumberFormatter.Style.percent.rawValue,
            localeIdentifier: locale.identifier,
            usesGroupingSeparator: true,
            minimumFractionDigits: fractionDigits,
            maximumFractionDigits: fractionDigits
        )
        return lock.withLock {
            let formatter = cachedNumberFormatter(for: key, locale: locale)
            return formatter.string(from: NSNumber(value: value / 100)) ?? "--"
        }
    }

    public func groupingSeparator(locale: Locale) -> String {
        let key = NumberFormatKey(
            style: NumberFormatter.Style.decimal.rawValue,
            localeIdentifier: locale.identifier,
            usesGroupingSeparator: true,
            minimumFractionDigits: 0,
            maximumFractionDigits: 0
        )
        return lock.withLock {
            let formatter = cachedNumberFormatter(for: key, locale: locale)
            return formatter.groupingSeparator ?? ","
        }
    }

    public func formatRelativeDate(
        for date: Date,
        relativeTo referenceDate: Date = Date(),
        locale: Locale,
        unitsStyle: RelativeDateTimeFormatter.UnitsStyle = .short
    ) -> String {
        let key = RelativeDateKey(
            localeIdentifier: locale.identifier,
            unitsStyle: unitsStyle.rawValue
        )
        return lock.withLock {
            if let existing = relativeFormatters[key] {
                return existing.localizedString(for: date, relativeTo: referenceDate)
            }
            if relativeFormatters.count >= Self.maximumCacheEntries {
                relativeFormatters.removeAll(keepingCapacity: true)
            }
            let formatter = RelativeDateTimeFormatter()
            formatter.unitsStyle = unitsStyle
            formatter.locale = locale
            relativeFormatters[key] = formatter
            return formatter.localizedString(for: date, relativeTo: referenceDate)
        }
    }

    private func cachedDateFormatter(
        for key: DateFormatKey,
        locale: Locale,
        timeZone: TimeZone
    ) -> DateFormatter {
        if let existing = dateFormatters[key] {
            return existing
        }
        if dateFormatters.count >= Self.maximumCacheEntries {
            dateFormatters.removeAll(keepingCapacity: true)
        }
        let formatter = DateFormatter()
        if key.gregorian {
            var calendar = Calendar(identifier: .gregorian)
            calendar.timeZone = timeZone
            formatter.calendar = calendar
        }
        formatter.locale = locale
        formatter.timeZone = timeZone
        formatter.dateFormat = key.format
        formatter.isLenient = key.isLenient
        dateFormatters[key] = formatter
        return formatter
    }

    private func cachedNumberFormatter(
        for key: NumberFormatKey,
        locale: Locale
    ) -> NumberFormatter {
        if let existing = numberFormatters[key] {
            return existing
        }
        if numberFormatters.count >= Self.maximumCacheEntries {
            numberFormatters.removeAll(keepingCapacity: true)
        }
        let formatter = NumberFormatter()
        formatter.locale = locale
        formatter.numberStyle = NumberFormatter.Style(rawValue: key.style) ?? .decimal
        formatter.usesGroupingSeparator = key.usesGroupingSeparator
        formatter.minimumFractionDigits = key.minimumFractionDigits
        formatter.maximumFractionDigits = key.maximumFractionDigits
        numberFormatters[key] = formatter
        return formatter
    }
}

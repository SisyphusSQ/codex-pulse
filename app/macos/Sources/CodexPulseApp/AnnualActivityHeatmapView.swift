import CodexPulseAppSupport
import SwiftUI

func activityHeatmapColor(
    for intensity: TokenActivityIntensity,
    tint: Color
) -> Color {
    switch intensity {
    case .unknown: .secondary.opacity(0.08)
    case .none: .secondary.opacity(0.10)
    case .low: tint.opacity(0.24)
    case .medium: tint.opacity(0.43)
    case .high: tint.opacity(0.68)
    case .veryHigh: tint
    }
}

/// Shared annual 53x7 token activity heatmap.
/// Static 365-cell Canvas is isolated in an `Equatable` leaf view so hovering
/// never redraws the grid or re-sorts calendar days.
struct AnnualActivityHeatmapView: View {
    let card: TokenActivityCardPresentation
    let localization: AppLocalization
    var tint: Color = .blue

    var body: some View {
        GeometryReader { geometry in
            let weekCount = max(card.calendar.weeks.count, 1)
            let labelWidth: CGFloat = 24
            let labelGap: CGFloat = 8
            let gridOrigin = CGPoint(x: labelWidth + labelGap, y: 18)
            let spacing: CGFloat = geometry.size.width >= 900 ? 3 : 2
            let layout = ActivityHeatmapGridLayout(
                availableWidth: geometry.size.width - gridOrigin.x,
                columnCount: weekCount,
                rowCount: 7,
                horizontalSpacing: spacing,
                verticalSpacing: spacing,
                minimumCellSize: 6
            )

            ZStack(alignment: .topLeading) {
                AnnualActivityHeatmapCanvas(
                    calendar: card.calendar,
                    layout: layout,
                    gridOrigin: gridOrigin,
                    labelWidth: labelWidth,
                    localization: localization,
                    tint: tint
                )
                .equatable()

                AnnualActivityHeatmapHoverOverlay(
                    card: card,
                    layout: layout,
                    gridOrigin: gridOrigin,
                    availableWidth: geometry.size.width
                )
            }
        }
        .frame(maxWidth: .infinity)
        .aspectRatio(6.8, contentMode: .fit)
    }
}

private struct AnnualActivityHeatmapCanvas: View, Equatable {
    let calendar: TokenActivityCalendarPresentation
    let layout: ActivityHeatmapGridLayout
    let gridOrigin: CGPoint
    let labelWidth: CGFloat
    let localization: AppLocalization
    let tint: Color

    var body: some View {
        Canvas { context, _ in
            for row in 0..<7 {
                let label = row == 0 ? "一" : row == 2 ? "三" : row == 4 ? "五" : ""
                guard !label.isEmpty,
                      let frame = layout.cellFrame(column: 0, row: row)
                else { continue }
                context.draw(
                    Text(verbatim: localization.textValue(label))
                        .font(.caption2)
                        .foregroundStyle(.secondary),
                    at: CGPoint(x: labelWidth, y: gridOrigin.y + frame.midY),
                    anchor: .trailing
                )
            }

            for label in calendar.monthLabels {
                guard let frame = layout.cellFrame(column: label.weekIndex, row: 0) else { continue }
                context.draw(
                    Text(label.title)
                        .font(.caption2)
                        .foregroundStyle(.secondary),
                    at: CGPoint(x: gridOrigin.x + frame.minX, y: 0),
                    anchor: .topLeading
                )
            }

            for (column, week) in calendar.weeks.enumerated() {
                for (row, day) in week.days.enumerated() {
                    guard let day,
                          let frame = layout.cellFrame(column: column, row: row)
                    else { continue }
                    let resolvedFrame = frame.offsetBy(dx: gridOrigin.x, dy: gridOrigin.y)
                    let path = Path(
                        roundedRect: resolvedFrame,
                        cornerRadius: max(2, layout.cellSize * 0.22)
                    )
                    context.fill(path, with: .color(activityHeatmapColor(for: day.intensity, tint: tint)))
                    if day.intensity == .unknown {
                        context.stroke(
                            path,
                            with: .color(.secondary.opacity(0.28)),
                            lineWidth: 0.7
                        )
                    }
                }
            }
        }
        .allowsHitTesting(false)
    }
}

private struct AnnualActivityHeatmapHoverOverlay: View {
    let card: TokenActivityCardPresentation
    let layout: ActivityHeatmapGridLayout
    let gridOrigin: CGPoint
    let availableWidth: CGFloat
    @State private var hoverState = TokenActivityHoverState()

    var body: some View {
        ZStack(alignment: .topLeading) {
            Color.clear
                .contentShape(Rectangle())
                .onContinuousHover { phase in
                    switch phase {
                    case .active(let location):
                        updateSelection(
                            dayID: heatmapDay(
                                at: CGPoint(
                                    x: location.x - gridOrigin.x,
                                    y: location.y - gridOrigin.y
                                )
                            )?.id,
                            animated: true
                        )
                    case .ended:
                        updateSelection(dayID: nil, animated: true)
                    }
                }

            if let selectedDay,
               let position = card.calendar.positionsByID[selectedDay.id],
               let frame = layout.cellFrame(column: position.column, row: position.row)
            {
                Text(card.dayDetail(selectedDay))
                    .font(.caption)
                    .foregroundStyle(.primary)
                    .fixedSize()
                    .padding(.horizontal, 8)
                    .padding(.vertical, 5)
                    .background(
                        .ultraThickMaterial,
                        in: RoundedRectangle(cornerRadius: 6, style: .continuous)
                    )
                    .overlay {
                        RoundedRectangle(cornerRadius: 6, style: .continuous)
                            .stroke(.separator.opacity(0.55), lineWidth: 0.5)
                    }
                    .shadow(color: .black.opacity(0.14), radius: 5, y: 2)
                    .position(
                        x: min(
                            max(gridOrigin.x + frame.midX, 110),
                            max(availableWidth - 110, 110)
                        ),
                        y: max(gridOrigin.y + frame.minY - 18, 0)
                    )
                    .allowsHitTesting(false)
                    .transition(.opacity)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: "\(card.title) · \(card.scope)"))
        .accessibilityValue(Text(verbatim: selectedDay.map(card.dayDetail) ?? card.scope))
        .accessibilityAdjustableAction { direction in
            let movement: ActivityHeatmapSelectionDirection
            switch direction {
            case .increment: movement = .increment
            case .decrement: movement = .decrement
            @unknown default: return
            }
            updateSelection(
                dayID: ActivityHeatmapSelectionResolver.move(
                    from: hoverState.dayID,
                    orderedIDs: card.calendar.orderedDayIDs,
                    direction: movement
                ),
                animated: false
            )
        }
    }

    private var selectedDay: TokenActivityCalendarDay? {
        guard let dayID = hoverState.dayID else { return nil }
        return card.calendar.daysByID[dayID]
    }

    private func heatmapDay(at point: CGPoint) -> TokenActivityCalendarDay? {
        guard let position = layout.position(at: point),
              card.calendar.weeks.indices.contains(position.column),
              card.calendar.weeks[position.column].days.indices.contains(position.row)
        else { return nil }
        return card.calendar.weeks[position.column].days[position.row]
    }

    private func updateSelection(dayID: String?, animated: Bool) {
        guard hoverState.dayID != dayID else { return }
        let update = { hoverState = TokenActivityHoverState(dayID: dayID) }
        if animated {
            withAnimation(.easeOut(duration: 0.12), update)
        } else {
            update()
        }
    }
}

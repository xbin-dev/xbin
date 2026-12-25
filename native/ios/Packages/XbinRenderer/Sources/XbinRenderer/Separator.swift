#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// `separator` (D419): a line with a word on it, between rows or messages —
/// its `text`, or the day of `at` in the reader's words, a new one at
/// midnight.
struct SeparatorNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.locale) private var locale
    @Environment(\.timeZone) private var timeZone

    var body: some View {
        if let text = node.props.nonEmpty("text") {
            line(text)
        } else if let pinned = cx?.options.now {
            line(day(pinned))
        } else {
            TimelineView(XbinMidnights(timeZone: timeZone)) { ctx in line(day(ctx.date)) }
        }
    }

    private func day(_ now: Date) -> String {
        XbinKit.dayText(node.props["at"], now: now, locale: locale, timeZone: timeZone) ?? ""
    }

    private func line(_ words: String) -> some View {
        let tone = node.props.tone()
        let rule = Rectangle().fill(tone.map { $0 == .muted ? XbinColor.border : XbinColor.tone($0) } ?? XbinColor.border)
            .frame(minWidth: 12, maxWidth: .infinity, minHeight: 1, maxHeight: 1)
        return HStack(spacing: 10) {
            rule
            if !words.isEmpty {
                Text(verbatim: words)
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(tone.map(XbinColor.toneText) ?? XbinColor.muted)
                    .multilineTextAlignment(.center)
                    .layoutPriority(1)
                rule
            }
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, placement == .list || placement == .card ? 0 : 6)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: words))
        .accessibilityAddTraits(.isHeader) // (the rotor goes from day to day)
        .accessibilityHidden(words.isEmpty)
        .listRowSeparator(.hidden)
        .listRowInsets(.vertical, 6)
    }
}

/// Now, and each midnight after it.
struct XbinMidnights: TimelineSchedule {
    let timeZone: TimeZone

    func entries(from start: Date, mode: TimelineScheduleMode) -> AnySequence<Date> {
        let zone = timeZone
        return AnySequence(sequence(first: start) { XbinKit.nextDay(after: $0, timeZone: zone) })
    }
}
#endif

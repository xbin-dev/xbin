#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

/// A `field`'s month in place (`calendar`): the system's own, with its swipe
/// from month to month; a day chosen or none, the days out of bounds grey.
/// Rev 4: dots under the days that have something on (`days`), said after
/// the day, and which month it shows (`month`, ``CalendarMonth``).
struct MonthView: UIViewRepresentable {
    /// As wide as the system draws a month: in more room (an iPad's screen) the
    /// ones before and after it showed at its sides, and a swipe turned two.
    static let widest: CGFloat = 390

    let day: Date?
    let bounds: (low: Date?, high: Date?)
    let today: Date
    /// Nil: none, and no room for them.
    let marks: [String: DayMark]?
    let asked: String
    let turned: @MainActor (String) -> Void
    let choose: @MainActor (Date) -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(CalendarMonth(asked: asked, day: value, first: FieldValue.dateString(FieldValue.within(today, bounds))))
    }

    /// The day as the tile has it; "": none.
    private var value: String { day.map(FieldValue.dateString) ?? "" }

    func makeUIView(context: Context) -> UICalendarView {
        let c = context.coordinator
        let v = UICalendarView()
        v.calendar = FieldValue.monthCalendar()
        v.timeZone = v.calendar.timeZone
        v.locale = context.environment.locale
        c.marks = marks
        v.wantsDateDecorations = marks != nil
        v.selectionBehavior = UICalendarSelectionSingleDate(delegate: c)
        v.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        v.availableDateRange = FieldValue.days(bounds, in: v.calendar)
        if let parts = Self.parts(c.shown.month + "-01", in: v.calendar, day: false) { v.visibleDateComponents = parts }
        v.delegate = c
        return v
    }

    func updateUIView(_ v: UICalendarView, context: Context) {
        let c = context.coordinator
        c.choose = choose
        c.turned = turned
        v.tintColor = XbinColor.uiTint
        let range = FieldValue.days(bounds, in: v.calendar)
        if v.availableDateRange != range { v.availableDateRange = range }
        if v.wantsDateDecorations != (marks != nil) { v.wantsDateDecorations = marks != nil }
        let changed = DayMark.changed(from: c.marks, to: marks)
        c.marks = marks
        if !changed.isEmpty { v.reloadDecorations(forDateComponents: changed.compactMap { Self.parts($0, in: v.calendar) }, animated: v.window != nil) }

        let before = c.shown.month
        let told = c.shown.follow(asked: asked, day: value)
        if c.shown.month != before, let parts = Self.parts(c.shown.month + "-01", in: v.calendar, day: false) {
            v.setVisibleDateComponents(parts, animated: v.window != nil)
        }
        if told { // (after this update: the tile's answer is a render)
            let month = c.shown.month
            Task { @MainActor [weak c] in c?.turned?(month) }
        }
        guard let s = v.selectionBehavior as? UICalendarSelectionSingleDate else { return }
        if (s.selectedDate.map(Self.day) ?? "") != value { s.setSelected(value.isEmpty ? nil : Self.parts(value, in: v.calendar), animated: false) }
    }

    /// `2026-12-26` for the calendar view (`day` false: its month).
    static func parts(_ day: String, in calendar: Calendar, day whole: Bool = true) -> DateComponents? {
        guard let d = FieldValue.date(day) else { return nil }
        var c = FieldValue.pickerCalendar.dateComponents(whole ? [.year, .month, .day] : [.year, .month], from: d)
        c.calendar = calendar
        return c
    }

    static func day(_ c: DateComponents) -> String { String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0) }

    @MainActor
    final class Coordinator: NSObject, UICalendarSelectionSingleDateDelegate, UICalendarViewDelegate {
        var shown: CalendarMonth
        var marks: [String: DayMark]?
        var choose: (@MainActor (Date) -> Void)?
        var turned: (@MainActor (String) -> Void)?

        init(_ shown: CalendarMonth) { self.shown = shown }

        func dateSelection(_ selection: UICalendarSelectionSingleDate, didSelectDate dateComponents: DateComponents?) {
            guard let c = dateComponents, let d = FieldValue.date(MonthView.day(c)) else { return }
            choose?(d)
        }

        /// A tap on the chosen day keeps it.
        func dateSelection(_ selection: UICalendarSelectionSingleDate, canSelectDate dateComponents: DateComponents?) -> Bool { dateComponents != nil }

        func calendarView(_ v: UICalendarView, decorationFor dateComponents: DateComponents) -> UICalendarView.Decoration? {
            guard let mark = marks?[MonthView.day(dateComponents)] else { return nil }
            return .customView { DayDots(mark) }
        }

        func calendarView(_ v: UICalendarView, didChangeVisibleDateComponentsFrom previous: DateComponents) {
            let month = String(MonthView.day(v.visibleDateComponents).prefix(7))
            if shown.turned(to: month) { turned?(month) }
        }
    }
}

/// The dots under a day.
private final class DayDots: UIView {
    private let dots: [UIView]
    private static let side: CGFloat = 5, gap: CGFloat = 3

    init(_ mark: DayMark) {
        dots = mark.dots.map { tone in
            let d = UIView()
            d.backgroundColor = XbinColor.uiTone(tone)
            d.layer.cornerRadius = Self.side / 2
            return d
        }
        super.init(frame: .zero)
        dots.forEach(addSubview)
        isAccessibilityElement = true
        accessibilityLabel = mark.words
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { nil }

    override var intrinsicContentSize: CGSize {
        CGSize(width: CGFloat(dots.count) * (Self.side + Self.gap) - Self.gap, height: Self.side)
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        let own = intrinsicContentSize
        for (i, d) in dots.enumerated() {
            d.frame = CGRect(x: (bounds.width - own.width) / 2 + CGFloat(i) * (Self.side + Self.gap), y: (bounds.height - Self.side) / 2, width: Self.side, height: Self.side)
        }
    }
}
#endif

#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

// What a `field` and a `tokenfield` are made of besides their text (D419):
// what is offered under them, the line under them, and the kinds that are
// picked rather than typed — a day, a time, both, a colour.

/// What is offered under a field that has the caret: whom or what, a quiet
/// line, a tap.
struct SuggestionList: View {
    let suggestions: [FieldSuggestion]
    /// A plate of its own (outside a list's row).
    var plate = true
    let choose: (FieldSuggestion) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(suggestions) { s in
                if s.id > 0 { Divider() }
                Button { choose(s) } label: {
                    HStack(spacing: 10) {
                        if let person = s.person {
                            PersonFace(person: person, size: 28)
                        } else if let symbol = XbinIcons.symbol(s.icon) {
                            Image(systemName: symbol).foregroundStyle(XbinColor.accentText).frame(width: 28)
                        }
                        VStack(alignment: .leading, spacing: 0) {
                            Text(verbatim: s.label).foregroundStyle(XbinColor.text)
                            if let detail = s.detail, detail != s.label {
                                Text(verbatim: detail).font(.footnote).foregroundStyle(XbinColor.muted).lineLimit(1).truncationMode(.middle)
                            }
                        }
                        Spacer(minLength: 0)
                    }
                    .frame(minHeight: 44)
                    .padding(.horizontal, plate ? 10 : 0)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .background(plate ? XbinColor.surface : Color.clear, in: .xbinPlate)
        .overlay { if plate { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1) } }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Suggestions")
    }
}

/// A person's picture, or their initials (`avatar {name, src, tone}`).
struct PersonFace: View {
    let person: FieldPerson
    var size: CGFloat
    @Environment(\.xbinImages) private var images
    @State private var loaded: XbinImages.Loaded?

    var body: some View {
        let tone = person.tone ?? .accent
        let letters = XbinKit.initials(person.name)
        ZStack {
            XbinColor.toneBackground(tone)
            if let image = loaded?.image {
                Image(uiImage: image).resizable().scaledToFill()
            } else if !letters.isEmpty {
                Text(verbatim: letters).font(.system(size: (size * 0.42).rounded(), weight: .semibold)).foregroundStyle(XbinColor.tone(tone))
            } else {
                Image(systemName: "person").font(.system(size: size * 0.5)).foregroundStyle(XbinColor.tone(tone))
            }
        }
        .frame(width: size, height: size)
        .clipShape(RoundedRectangle.xbinPlate)
        .accessibilityHidden(true) // (the name stands beside it)
        .task(id: person.src) { loaded = person.src.isEmpty ? nil : await XbinImages.load(person.src, with: images) }
    }
}

/// The line under a field: its error, or its hint; near the limit the count.
struct FieldFoot: View {
    let node: XbinNode
    var counter: TextLimit.Counter?

    var body: some View {
        let p = node.props
        if let counter {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                words(p)
                Spacer(minLength: 0)
                Text(verbatim: counter.text).font(.footnote).monospacedDigit()
                    .foregroundStyle(counter.full ? XbinColor.toneText(.danger) : XbinColor.muted)
                    .accessibilityLabel(Text(verbatim: counter.spoken))
            }
        } else {
            words(p)
        }
    }

    @ViewBuilder
    private func words(_ p: Props) -> some View {
        if let error = p.nonEmpty("error") {
            Text(verbatim: error).font(.footnote).foregroundStyle(XbinColor.toneText(.danger))
        } else if let hint = p.nonEmpty("hint") {
            Text(verbatim: hint).font(.footnote).foregroundStyle(XbinColor.muted)
        }
    }
}

/// `field kind=date|time|datetime`: a compact native picker over the web's
/// value format (`YYYY-MM-DD`, `HH:MM`, both with a T between), in UTC so
/// the value never shifts; `from` and `to` its bounds; with `calendar` the
/// month in place (MonthView.swift).
struct DateField: View {
    let kind: String
    let label: String
    let text: String
    let props: Props
    let now: () -> Date
    /// The month asked for: the tile's, or where the person turned to (rev 4).
    var month = ""
    var onMonth: @MainActor (String) -> Void = { _ in }
    let onChange: (String) -> Void
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let bounds = FieldValue.bounds(from: props.string("from"), to: props.string("to"), kind: kind)
        let parsed = FieldValue.moment(text, kind: kind) ?? old
        if kind != "time", props.bool("calendar") {
            VStack(alignment: .leading, spacing: 4) {
                if !label.isEmpty { Text(verbatim: label).foregroundStyle(XbinColor.text) }
                MonthView(day: parsed, bounds: bounds, today: FieldValue.start(now(), kind: "date"), marks: DayMark.all(props), asked: month, turned: onMonth) { day in
                    set(kind == "date" ? day : day.addingTimeInterval(clock(parsed)), bounds)
                }
                .frame(maxWidth: MonthView.widest)
                .frame(maxWidth: .infinity)
                if kind == "datetime" {
                    picker(parsed ?? FieldValue.start(now(), kind: kind), bounds, [.hourAndMinute]) { Text("Time") }
                }
            }
        } else if parsed == nil, kind == "datetime" {
            // nothing set yet: no day is shown that nobody chose
            let choose = Button { set(FieldValue.start(now(), kind: kind), bounds) } label: {
                Text(verbatim: props.nonEmpty("placeholder") ?? "Choose").foregroundStyle(XbinColor.accentText)
            }
            .buttonStyle(.borderless)
            .accessibilityLabel(Text(verbatim: label.isEmpty ? "Choose a day and a time" : "\(label): choose a day and a time"))
            if label.isEmpty {
                choose
            } else {
                HStack {
                    Text(verbatim: label).foregroundStyle(XbinColor.text).accessibilityHidden(true)
                    Spacer(minLength: 8)
                    choose
                }
            }
        } else if kind == "datetime", typeSize.isAccessibilitySize, !label.isEmpty {
            // the day and the time take the line, one under the other: the label goes above
            VStack(alignment: .leading, spacing: 4) {
                Text(verbatim: label).foregroundStyle(XbinColor.text).accessibilityHidden(true)
                picker(parsed ?? now(), bounds, .date) { Text(verbatim: label) }.labelsHidden().fixedSize()
                picker(parsed ?? now(), bounds, .hourAndMinute) { Text(verbatim: label) }.labelsHidden().fixedSize()
            }
        } else {
            picker(parsed ?? Date(timeIntervalSince1970: 0), bounds, components) { Text(verbatim: label) }
        }
    }

    /// (Rev 1 read a little more: `9:05`, `2026-9-1`.)
    private var old: Date? { kind == "date" ? FieldValue.date(text) : kind == "time" ? FieldValue.time(text) : nil }

    private var components: DatePickerComponents {
        kind == "date" ? .date : kind == "time" ? .hourAndMinute : [.date, .hourAndMinute]
    }

    private func clock(_ d: Date?) -> TimeInterval {
        let at = d ?? FieldValue.start(now(), kind: "datetime")
        return FieldValue.time(FieldValue.timeString(at))?.timeIntervalSince1970 ?? 0
    }

    private func set(_ d: Date, _ bounds: (low: Date?, high: Date?)) {
        onChange(FieldValue.string(FieldValue.within(d, bounds), kind: kind))
    }

    @ViewBuilder
    private func picker(_ shown: Date, _ bounds: (low: Date?, high: Date?), _ parts: DatePickerComponents,
                        @ViewBuilder label: () -> Text) -> some View {
        let selection = mainBinding(get: { shown }, set: { set($0, bounds) })
        Group {
            if bounds.low == nil, bounds.high == nil {
                DatePicker(selection: selection, displayedComponents: parts, label: label)
            } else {
                DatePicker(selection: selection, in: (bounds.low ?? .distantPast)...(bounds.high ?? .distantFuture), displayedComponents: parts, label: label)
            }
        }
        .environment(\.timeZone, FieldValue.pickerTimeZone)
        .environment(\.calendar, FieldValue.pickerCalendar)
    }
}

/// `field kind=color`: the system's colour picker, without opacity; the value
/// beside it.
struct ColorField: View {
    let label: String
    let text: String
    let onInput: (String) -> Void
    let onChange: (String) -> Void
    /// Dragged through the spectrum it changes many times a second: `change`
    /// is the colour it came to rest on.
    @State private var settling: String?

    var body: some View {
        let now = FieldColor(text)
        let selection = mainBinding(
            get: { now.map { Color(red: $0.red, green: $0.green, blue: $0.blue) } ?? Color.clear },
            set: { picked in
                var (r, g, b, a): (CGFloat, CGFloat, CGFloat, CGFloat) = (0, 0, 0, 0)
                guard UIColor(picked).getRed(&r, green: &g, blue: &b, alpha: &a) else { return }
                let hex = FieldColor(red: Double(r), green: Double(g), blue: Double(b)).hex
                guard hex != now?.hex else { return }
                onInput(hex)
                settling = hex
            }
        )
        ColorPicker(selection: selection, supportsOpacity: false) {
            HStack(spacing: 8) {
                Text(verbatim: label).foregroundStyle(XbinColor.text)
                Spacer(minLength: 0)
                if let now { Text(verbatim: now.hex).font(XbinFont.mono(.footnote)).foregroundStyle(XbinColor.muted) }
            }
        }
        .task(id: settling) {
            guard let hex = settling else { return }
            try? await Task.sleep(for: .milliseconds(400))
            guard !Task.isCancelled else { return }
            onChange(hex)
            settling = nil
        }
    }
}
#endif

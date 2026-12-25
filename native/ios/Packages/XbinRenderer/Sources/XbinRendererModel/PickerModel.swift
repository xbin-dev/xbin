import Foundation
import XbinCore

// A picker's rev 4 (D419) — its options by section and by a search, several
// chosen at once — as web/xb/controls-model.js has them; both answer
// native/spec/controls-vectors.json.

/// How a picker is drawn, and what it holds.
@MainActor
public struct PickerState {
    public enum Style: String, Sendable, CaseIterable { case menu, segmented, inline, chips, sheet, wheel }

    public let style: Style
    public let options: [PickerOption]
    public let label: String
    /// `multiple` counts where several can be shown: chips, sheet, inline
    /// (and a picker inside a menu, whose items are ticked).
    public let multiple: Bool
    /// The chosen ones: `values` of a `multiple`, else the one `value`.
    public let chosen: [JSONValue]

    public init(_ picker: XbinNode, inMenu: Bool = false) {
        let p = picker.props
        style = Style(rawValue: p.string("style") ?? "") ?? .menu
        options = PickerOption.list(p)
        label = p.string("label") ?? ""
        multiple = p.bool("multiple") && (inMenu || [.chips, .sheet, .inline].contains(style))
        if multiple {
            chosen = picker.value("values")?.arrayValue ?? []
        } else {
            chosen = picker.value("value").map { [$0] } ?? []
        }
    }

    public func isOn(_ o: PickerOption) -> Bool { chosen.contains(o.value) }

    /// The options have something the system's own picker rows don't draw.
    public var isRich: Bool { multiple || options.contains { $0.detail != nil || $0.tone != nil || $0.section != nil } }

    /// What a tap on `o` makes of it: the event to send, or nil (the one
    /// chosen already).
    public func tap(_ o: PickerOption) -> (type: String, payload: JSONValue)? {
        if multiple { return ("select", ["values": .array(PickerOptions.toggle(chosen, o.value, in: options))]) }
        return isOn(o) ? nil : ("change", ["value": o.value])
    }

    /// What a row says it holds: the one chosen, or of several "Work, Home",
    /// "3 chosen", "None".
    public var words: String {
        multiple ? PickerOptions.words(options, chosen) : options.first(where: isOn)?.label ?? ""
    }
}

/// The rules over a picker's options.
public enum PickerOptions {
    /// A list of more options than this has a search field over it.
    public static let searchPast = 12

    public struct Section: Sendable, Equatable, Identifiable {
        /// "" for the options without a section.
        public let title: String
        public var options: [PickerOption]
        public var id: String { title }
    }

    /// By `section`, each where its first option stands, in the options' order.
    public static func sections(_ options: [PickerOption]) -> [Section] {
        var out: [Section] = []
        for o in options {
            let title = o.section ?? ""
            if let i = out.firstIndex(where: { $0.title == title }) {
                out[i].options.append(o)
            } else {
                out.append(Section(title: title, options: [o]))
            }
        }
        return out
    }

    private static func fold(_ s: String?) -> String {
        guard let s else { return "" }
        var out = String.UnicodeScalarView()
        for u in s.decomposedStringWithCanonicalMapping.unicodeScalars where !u.properties.generalCategory.isMark { out.append(u) }
        return String(out).lowercased()
    }

    /// Those with every word of `query` in their label, detail or section,
    /// whatever the case and accents.
    public static func filter(_ options: [PickerOption], _ query: String) -> [PickerOption] {
        let words = fold(query).split(whereSeparator: \.isWhitespace)
        guard !words.isEmpty else { return options }
        return options.filter { o in
            let text = fold(o.label) + "\n" + fold(o.detail) + "\n" + fold(o.section)
            return words.allSatisfy { text.contains($0) }
        }
    }

    /// The chosen ones with `value` added or taken out, in the options' order
    /// (one that no option has stays, last).
    public static func toggle(_ values: [JSONValue], _ value: JSONValue, in options: [PickerOption]) -> [JSONValue] {
        let next = values.contains(value) ? values.filter { $0 != value } : values + [value]
        let at = next.enumerated().map { i, v in (options.firstIndex { $0.value == v } ?? options.count, i, v) }
        return at.sorted { ($0.0, $0.1) < ($1.0, $1.1) }.map(\.2)
    }

    /// What a row says of several: "None", "Work, Home", "3 chosen".
    public static func words(_ options: [PickerOption], _ values: [JSONValue]) -> String {
        let on = options.filter { values.contains($0.value) }
        if on.isEmpty { return "None" }
        return on.count <= 2 ? on.map(\.label).joined(separator: ", ") : "\(on.count) chosen"
    }
}

extension Unicode.GeneralCategory {
    var isMark: Bool { self == .nonspacingMark || self == .spacingMark || self == .enclosingMark }
}

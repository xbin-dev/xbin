import Foundation

// The cards of the app's mobile screens (D350, native/spec/tree.md §15): the
// box a card's tree is drawn in, which the tile reads as
// `xbin.native.card`, and the state a tile may ask the app to draw over it.

/// A card's box: `{span, rows, cols, width, height}` — columns of the
/// screen's grid it spans, its rows (1–8, or `auto`: the full width, as
/// tall as its content up to 8 rows), the screen's columns, and the size of
/// its content in points (inside the 8-point inset, under the 28-point title
/// bar the app draws). XbinRendererModel's `XbinCardGrid` computes one for
/// a screen width.
public struct NativeCardBox: Sendable, Equatable, Hashable {
    /// Rows: a count, or `auto`.
    public enum Rows: Sendable, Equatable, Hashable {
        case count(Int)
        case auto

        public var json: JSONValue {
            switch self {
            case .count(let n): return .int(Int64(n))
            case .auto: return "auto"
            }
        }
    }

    public var span: Int
    public var rows: Rows
    public var cols: Int?
    public var width: Double?
    public var height: Double?
    /// The reader's text size, 1 at the default (Dynamic Type's body scale;
    /// D350's second round): with it the card shows fewer things at a large
    /// size instead of clipping them. Nil: the app doesn't say (1).
    public var textScale: Double?
    /// The rows the card grows to at ``textScale`` (whole rows, never fewer
    /// than ``rows``; XbinCardGrid.grownRows).
    public var grownRows: Int?
    /// The content's height in points in the grown card (under the title
    /// bar, inside the inset) — the room a card lays out in at that size.
    public var grownHeight: Double?

    public init(span: Int, rows: Rows, cols: Int? = nil, width: Double? = nil, height: Double? = nil,
                textScale: Double? = nil, grownRows: Int? = nil, grownHeight: Double? = nil) {
        self.span = span
        self.rows = rows
        self.cols = cols
        self.width = width
        self.height = height
        self.textScale = textScale
        self.grownRows = grownRows
        self.grownHeight = grownHeight
    }

    /// A box from its JSON, or nil when span or rows are out of bounds
    /// (span 1–12, rows 1–8 or `auto`).
    public init?(json: JSONValue) {
        guard let s = json["span"]?.intValue, (1...12).contains(s) else { return nil }
        span = Int(s)
        switch json["rows"] {
        case .string("auto")?: rows = .auto
        case let r?: guard let n = r.intValue, (1...8).contains(n) else { return nil }; rows = .count(Int(n))
        case nil: return nil
        }
        cols = json["cols"]?.intValue.flatMap { (1...64).contains($0) ? Int($0) : nil }
        width = json["width"]?.doubleValue.flatMap { $0 >= 0 ? $0 : nil }
        height = json["height"]?.doubleValue.flatMap { $0 >= 0 ? $0 : nil }
        textScale = json["textScale"]?.doubleValue.flatMap { $0 > 0 && $0 <= 8 ? $0 : nil }
        grownRows = textScale == nil ? nil : json["grownRows"]?.intValue.flatMap { (1...64).contains($0) ? Int($0) : nil }
        grownHeight = textScale == nil ? nil : json["grownHeight"]?.doubleValue.flatMap { $0 >= 0 ? $0 : nil }
    }

    public var json: JSONValue {
        var o: [String: JSONValue] = ["span": .int(Int64(span)), "rows": rows.json]
        if let cols { o["cols"] = .int(Int64(cols)) }
        if let width { o["width"] = Self.number(width) }
        if let height { o["height"] = Self.number(height) }
        if let textScale {
            o["textScale"] = Self.number(textScale)
            if let grownRows { o["grownRows"] = .int(Int64(grownRows)) }
            if let grownHeight { o["grownHeight"] = Self.number(grownHeight) }
        }
        return .object(o)
    }

    // an integral point size as an integer (what the runtime compares)
    private static func number(_ d: Double) -> JSONValue {
        d.rounded() == d && abs(d) < 1e15 ? .int(Int64(d)) : .double(d)
    }
}

/// `xbin.native.cardState({state, text})` (tree.md §15): what the app draws
/// in its own look over the card's tree — `loading` (its grey loading
/// shapes, never a spinner), `error` and `empty` (one line, `text` or the
/// app's own words). ``state`` nil: none (the tile's tree shows).
public struct NativeCardState: Sendable, Equatable {
    public enum State: String, Sendable, CaseIterable {
        case loading, error, empty
    }

    /// Every field of the message except `op`, verbatim.
    public var fields: [String: JSONValue]

    public init(fields: [String: JSONValue]) {
        var f = fields
        f["op"] = nil
        self.fields = f
    }

    public init(_ state: State?, text: String? = nil) {
        var f: [String: JSONValue] = ["state": state.map { .string($0.rawValue) } ?? .null]
        if let text { f["text"] = .string(text) }
        fields = f
    }

    public var state: State? { fields["state"]?.stringValue.flatMap(State.init(rawValue:)) }
    /// At most 200 characters, as the runtime sends it.
    public var text: String? { fields["text"]?.stringValue.map { String($0.prefix(200)) } }

    /// The words the app shows for this state when the tile gave none.
    public var words: String {
        if let text, !text.isEmpty { return text }
        switch state {
        case .error?: return "Could not load"
        case .empty?: return "Nothing here"
        default: return "Loading"
        }
    }
}

/// What the app says over a kept card whose newest tree needs more than it
/// has (an `unsupported` error for the widget, D350): the kept copy stays.
public enum NativeCardWords {
    public static let updateApp = "Update the xbin app to show this tile's newest card"
}

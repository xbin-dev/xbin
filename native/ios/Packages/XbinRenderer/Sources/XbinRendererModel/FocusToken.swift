import Foundation

/// A focus token (`focus` on a field, `searchFocus` on a screen; D419): a
/// text whose every new value puts the caret in, the keyboard up — a first
/// value counts, a changed one does, "" or none doesn't. As
/// web/xb/controls-model.js `focusFires`; both answer
/// native/spec/controls-vectors.json `focus`.
public struct FocusToken: Sendable, Equatable {
    private var last: String?

    public init() {}

    /// The value as it is now; whether it asks for the caret. Give it every
    /// value seen, none and "" too: "a", "", "a" asks twice.
    public mutating func take(_ value: String?) -> Bool {
        defer { last = value }
        return asks(value)
    }

    /// Whether `value` still asks: until ``had(_:)``. A split on an iPad
    /// builds what is in its columns twice, once for a screen that is never
    /// shown: the first to look took the value along, and the caret came to
    /// nobody (2026-12-26). It is spent when the caret is there.
    public func asks(_ value: String?) -> Bool {
        guard let value, !value.isEmpty else { return false }
        return value != last
    }

    public mutating func had(_ value: String?) { last = value }
}

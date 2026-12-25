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
        guard let value, !value.isEmpty else { return false }
        return value != last
    }
}

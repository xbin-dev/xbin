import Foundation

/// A focus token (`focus` on a field, `searchFocus` on a screen; D419): a
/// text whose every new value puts the caret in, the keyboard up — a first
/// value counts, a changed one does, "" or none doesn't. As
/// web/xb/controls-model.js `focusFires`; both answer
/// native/spec/controls-vectors.json `focus`.
public struct FocusToken: Sendable, Equatable {
    private var last: String?
    private var waits = false

    public init() {}

    /// The value as it is now; whether it asks for the caret. Give it every
    /// value seen, none and "" too: "a", "", "a" asks twice.
    public mutating func take(_ value: String?) -> Bool {
        defer { last = value }
        guard let value, !value.isEmpty else { return false }
        return value != last
    }

    /// ``take(_:)`` for a view that can't have the caret at once: whether the
    /// value still asks for it — until ``had()`` says it came, or there is no
    /// value. SwiftUI may drop the view that asked before it is on the screen
    /// and make another, which asks again then (a field on an iPad had no
    /// caret, 2026-12-26).
    public mutating func asks(_ value: String?) -> Bool {
        if take(value) { waits = true } else if value?.isEmpty != false { waits = false }
        return waits
    }

    /// The caret is there, whoever put it: the value has had its answer.
    public mutating func had() { waits = false }
}

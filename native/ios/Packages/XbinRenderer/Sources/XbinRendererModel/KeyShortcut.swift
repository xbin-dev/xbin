import Foundation

/// A button's `shortcut` (rev 6, D419): `cmd`, `shift`, `alt`, `ctrl` and
/// one key, joined by + ("cmd+shift+d", "cmd+return", "delete"). Read as
/// web/xb/controls-model.js `parseShortcut` reads it (both answer
/// native/spec/controls-vectors.json); the runtime has already dropped one
/// it can't read, with a diagnostic.
public struct KeyShortcut: Sendable, Hashable {
    public enum Key: Sendable, Hashable {
        /// A character's key, lower-cased.
        case character(Character)
        case named(Named)
    }

    public enum Named: String, Sendable, CaseIterable {
        case `return`, escape, delete, tab, space, up, down, left, right, home, end, pageup, pagedown

        /// As a menu shows it.
        public var words: String {
            switch self {
            case .return: return "↩"
            case .escape: return "⎋"
            case .delete: return "⌫"
            case .tab: return "⇥"
            case .space: return "Space"
            case .up: return "↑"
            case .down: return "↓"
            case .left: return "←"
            case .right: return "→"
            case .home: return "↖"
            case .end: return "↘"
            case .pageup: return "⇞"
            case .pagedown: return "⇟"
            }
        }
    }

    public var key: Key
    public var cmd = false
    public var shift = false
    public var alt = false
    public var ctrl = false

    public init(key: Key, cmd: Bool = false, shift: Bool = false, alt: Bool = false, ctrl: Bool = false) {
        self.key = key
        self.cmd = cmd
        self.shift = shift
        self.alt = alt
        self.ctrl = ctrl
    }

    /// Why a text is no shortcut.
    public struct Refused: Error, Equatable, CustomStringConvertible {
        public let description: String
    }

    /// What the system or the app does with these keys, whatever a tile says
    /// (⌘1…⌘9 and ⇧⌘K: the workspaces, RootView's).
    static let reserved: Set<String> = Set([
        "cmd+h", "cmd+tab", "cmd+shift+tab", "cmd+space", "ctrl+space", "cmd+shift+3", "cmd+shift+4", "cmd+shift+5", "cmd+shift+k",
    ] + (1...9).map { "cmd+\($0)" })

    public init(parsing text: String) throws(Refused) {
        let s = text.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !s.isEmpty else { throw Refused(description: "no keys") }
        var parts: [String]
        if s == "+" || s.hasSuffix("++") { // the + key itself
            parts = s.split(separator: "+").map(String.init) + ["+"]
        } else {
            parts = s.split(separator: "+", omittingEmptySubsequences: false).map(String.init)
        }
        parts = parts.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
        let key = parts.removeLast()
        var out = KeyShortcut(key: .character(" "))
        for m in parts {
            let had: Bool
            switch m {
            case "cmd": had = out.cmd; out.cmd = true
            case "shift": had = out.shift; out.shift = true
            case "alt": had = out.alt; out.alt = true
            case "ctrl": had = out.ctrl; out.ctrl = true
            default: throw Refused(description: "unknown modifier \"\(m)\" (cmd, shift, alt, ctrl)")
            }
            if had { throw Refused(description: "\(m) twice") }
        }
        if ["cmd", "shift", "alt", "ctrl"].contains(key) { throw Refused(description: "no key after the modifiers") }
        if let named = Named(rawValue: key) {
            out.key = .named(named)
        } else if key.unicodeScalars.count == 1, let u = key.unicodeScalars.first, (0x21...0x7e).contains(u.value) {
            out.key = .character(Character(u))
        } else {
            throw Refused(description: "unknown key \"\(key)\" (one character, or \(Named.allCases.map(\.rawValue).joined(separator: ", ")))")
        }
        if Self.reserved.contains(out.id) { throw Refused(description: "\(out.id) belongs to the system or the app") }
        self = out
    }

    /// A button's, if it has one that can be read.
    public init?(_ props: Props) {
        guard let text = props.nonEmpty("shortcut"), let k = try? KeyShortcut(parsing: text) else { return nil }
        self = k
    }

    /// Its one spelling ("cmd+shift+d"): two buttons with the same one have the same keys.
    public var id: String {
        var parts: [String] = []
        if cmd { parts.append("cmd") }
        if shift { parts.append("shift") }
        if alt { parts.append("alt") }
        if ctrl { parts.append("ctrl") }
        switch key {
        case .character(let c): parts.append(String(c))
        case .named(let n): parts.append(n.rawValue)
        }
        return parts.joined(separator: "+")
    }

    /// As a menu shows it: "⇧⌘D", "⌘↩", "⌫".
    public var words: String {
        let name: String
        switch key {
        case .character(let c): name = String(c).uppercased()
        case .named(let n): name = n.words
        }
        return (ctrl ? "⌃" : "") + (alt ? "⌥" : "") + (shift ? "⇧" : "") + (cmd ? "⌘" : "") + name
    }
}

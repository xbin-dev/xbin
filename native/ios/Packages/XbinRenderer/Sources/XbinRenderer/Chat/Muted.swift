#if canImport(UIKit)
import SwiftUI
import XbinRendererModel

// A muted row (D324: `muted` on message, thinking, toolcard and card): a turn
// the agent now works from a summary of, which the person still reads — so
// quieter, never faded. What was the text colour becomes the muted one and
// what was muted becomes the subtle one (both hold 4.5:1 on the panel and on
// the canvas in both appearances: VocabularyTests.textContrast), a bubble and
// a card lose their fill, a status colour stays (a word says it too) and a
// button keeps its own look. The web page does the same by redefining its
// text tokens inside the row (D322); no opacity, which would take the text
// under 4.5:1.

private struct MutedKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    /// Inside a muted row: the text a view draws in the text colour is drawn
    /// in the muted one, and its muted words in the subtle one (``Quiet``).
    public var xbinMuted: Bool {
        get { self[MutedKey.self] }
        set { self[MutedKey.self] = newValue }
    }
}

/// The colours of a muted row (public: the app's own request and tile-agent
/// cards are drawn as quietly in a summarised turn).
public enum Quiet {
    /// The text colour, or the muted one in a muted row.
    public static func text(_ muted: Bool) -> Color { muted ? XbinColor.muted : XbinColor.text }
    /// The muted colour, or the subtle one in a muted row.
    public static func secondary(_ muted: Bool) -> Color { muted ? XbinColor.subtle : XbinColor.muted }
    /// A `tone` prop's text colour in a muted row: no tone is the muted
    /// colour, `muted` the subtle one; a status keeps its colour.
    public static func tone(_ t: XbinTone?, muted: Bool) -> Color {
        guard muted else { return XbinColor.text(t) }
        switch t {
        case nil: return XbinColor.muted
        case .muted?: return XbinColor.subtle
        case let t?: return XbinColor.toneText(t)
        }
    }
}

/// Text inside a muted row takes the muted colour where it sets none of its
/// own (a message's plain text, a markdown paragraph).
struct QuietText: ViewModifier {
    let muted: Bool

    func body(content: Content) -> some View {
        if muted {
            content.foregroundStyle(XbinColor.muted).environment(\.xbinMuted, true)
        } else {
            content
        }
    }
}
#endif

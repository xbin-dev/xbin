import SwiftTerm
import UIKit
import XbinRenderer
import XbinRendererModel

/// How every terminal looks (D185, D305): Concrete Night's terminal
/// palette — the background, foreground, cursor in the accent, selection and
/// the 16 ANSI colours of product-ui 7, the web terminal's "Concrete Night"
/// — in both appearances (the phone's terminal stays dark, with its dark
/// keyboard and key row), in Atkinson Hyperlegible Mono 500 with 800 for
/// bold, continued in JetBrains Mono for the characters it lacks
/// (XbinFont.monoUIFont). The shell's terminal (TerminalController) and a
/// native tile's (TileTerminal) both take it; SnapshotTests/ draws it.
///
/// SwiftTerm's colour mapping stays its default (`useBrightColors` on): it
/// draws every indexed colour as asked, and bold text in colours 0–6 also
/// takes the bright one — the one place the phone differs from the web's
/// "bold is weight, never a brighter colour" (product-ui 7). Turned off
/// (SwiftTerm 1.20), it maps every index above 7 to index − 8 in the bold
/// face: SGR 90–97 lose their bright colours, bright black is drawn as
/// black on the background (the prompts' `%F{8}` and `\e[90m` paths
/// vanished), and every 256-colour code from 8 up takes the wrong entry.
/// XbinThemeGalleryTests checks the bright black on screen.
@MainActor
enum TerminalLook {
    /// The four faces at `size`: Atkinson Hyperlegible Mono 500 and 800,
    /// each continued in JetBrains Mono (the app bundles no italic: italic
    /// text is drawn upright), else the system's monospace when the faces
    /// aren't registered.
    static func fonts(size: CGFloat) -> (normal: UIFont, bold: UIFont) {
        (XbinFont.monoUIFont(size: size), XbinFont.monoUIFont(size: size, bold: true))
    }

    static func setFont(_ view: TerminalView, size: CGFloat) {
        let f = fonts(size: size)
        view.setFonts(normal: f.normal, bold: f.bold, italic: f.normal, boldItalic: f.bold)
    }

    static func apply(_ view: TerminalView, size: CGFloat) {
        setFont(view, size: size)
        let t = XbinPalette.Terminal.self
        view.nativeBackgroundColor = UIColor(terminalHex: t.background)
        view.nativeForegroundColor = UIColor(terminalHex: t.foreground)
        view.caretColor = UIColor(terminalHex: t.cursor)
        view.caretTextColor = UIColor(terminalHex: t.cursorInk)
        view.selectedTextBackgroundColor = UIColor(terminalHex: t.selection)
        // useBrightColors stays on (above): off, SGR 90–97 and 256 colours
        // draw the wrong palette entries.
        view.installColors(t.ansi.map(color))
    }

    /// The UI tests' launch argument (Debug builds, E2E.launch): the cursor
    /// doesn't blink. SwiftTerm blinks it with a repeating UIView
    /// animation, and XCUITest waits for the app to idle before every step
    /// — with a terminal on screen it never did, and each step waited 60 s
    /// ("App animations complete notification not received").
    static var uiTesting: Bool {
        #if DEBUG
        return UserDefaults.standard.bool(forKey: "XbinUITesting")
        #else
        return false
        #endif
    }

    /// A blinking style made steady under the UI tests (`uiTesting`).
    static func caret(_ style: CursorStyle) -> CursorStyle {
        guard uiTesting else { return style }
        switch style {
        case .blinkBlock: return .steadyBlock
        case .blinkBar: return .steadyBar
        case .blinkUnderline: return .steadyUnderline
        default: return style
        }
    }

    /// A palette entry as SwiftTerm's 16-bit colour.
    static func color(_ hex: UInt32) -> SwiftTerm.Color {
        let c = { (shift: UInt32) in UInt16((hex >> shift) & 0xFF) * 257 }
        return SwiftTerm.Color(red: c(16), green: c(8), blue: c(0))
    }
}

extension UIColor {
    /// An sRGB colour from `0xRRGGBB` (the terminal's palette).
    convenience init(terminalHex hex: UInt32) {
        let (r, g, b) = XbinPalette.components(hex)
        self.init(red: CGFloat(r), green: CGFloat(g), blue: CGFloat(b), alpha: 1)
    }
}

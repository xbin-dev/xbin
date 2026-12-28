import Foundation
import Testing
import XbinRendererModel

/// The app's palette (XbinPalette) and the reference renderer's table
/// (web/xb/render-theme.js) name the same colour for every role both have:
/// a preview shows what the phone draws (D185). Read from the repository,
/// so it runs wherever the tests see the source tree (Linux, the Mac's
/// `swift test`); it skips when they don't.
@Suite struct ThemeParityTests {
    /// render-theme.js, found up the tree from this file.
    static func source() -> String? {
        var dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        for _ in 0..<10 {
            let f = dir.appendingPathComponent("web/xb/render-theme.js")
            if let s = try? String(contentsOf: f, encoding: .utf8) { return s }
            dir = dir.deletingLastPathComponent()
        }
        return nil
    }

    /// The `#RRGGBB` values of `const <name> = { … };` by key.
    static func table(_ name: String, in js: String) -> [String: UInt32] {
        guard let start = js.range(of: "const \(name) = {"),
              let end = js.range(of: "};", range: start.upperBound..<js.endIndex) else { return [:] }
        let body = String(js[start.upperBound..<end.lowerBound])
        var out: [String: UInt32] = [:]
        let re = try! NSRegularExpression(pattern: #"'?([a-z0-9-]+)'?:\s*'#([0-9A-Fa-f]{6})'"#)
        for m in re.matches(in: body, range: NSRange(body.startIndex..., in: body)) {
            guard let k = Range(m.range(at: 1), in: body), let v = Range(m.range(at: 2), in: body),
                  let hex = UInt32(body[v], radix: 16) else { continue }
            out[String(body[k])] = hex
        }
        return out
    }

    @Test func referenceEqualsThePalette() throws {
        guard let js = Self.source() else { return } // no source tree here
        let term = Self.table("TERM", in: js)
        for dark in [false, true] {
            let t = Self.table(dark ? "DARK" : "LIGHT", in: js).merging(term) { a, _ in a }
            let want: [String: UInt32] = [
                "bg": XbinPalette.bg.value(dark: dark), "surface": XbinPalette.panel.value(dark: dark),
                "surface2": XbinPalette.panel2.value(dark: dark), "border": XbinPalette.border.value(dark: dark),
                "separator": XbinPalette.border.value(dark: dark), "text": XbinPalette.text.value(dark: dark),
                "muted": XbinPalette.muted.value(dark: dark), "subtle": XbinPalette.subtle.value(dark: dark),
                "warn-bg": XbinPalette.warnBg.value(dark: dark), "agent": XbinPalette.partAgent.value(dark: dark),
                "accent": XbinPalette.accent.value(dark: dark),
                "accent-text": XbinPalette.accent.value(dark: dark), "on-accent": XbinPalette.accentInk.value(dark: dark),
                "ok": XbinPalette.ok.value(dark: dark), "warn": XbinPalette.warn.value(dark: dark),
                "danger": XbinPalette.danger.value(dark: dark), "fill": XbinPalette.hover.value(dark: dark),
                "bubble": XbinPalette.panel2.value(dark: dark),
                "mark": XbinPalette.mark(nil).value(dark: dark), "mark-muted": XbinPalette.mark(.muted).value(dark: dark),
                "mark-accent": XbinPalette.mark(.accent).value(dark: dark), "mark-ok": XbinPalette.mark(.ok).value(dark: dark),
                "mark-warn": XbinPalette.mark(.warn).value(dark: dark), "mark-danger": XbinPalette.mark(.danger).value(dark: dark),
                "term-bg": XbinPalette.Terminal.background, "term-fg": XbinPalette.Terminal.foreground,
                "term-cursor": XbinPalette.Terminal.cursor, "term-bar": XbinPalette.Terminal.bar,
                "term-muted": XbinPalette.Terminal.barText,
            ]
            for (k, v) in want {
                #expect(t[k] == v, "\(dark ? "DARK" : "LIGHT").\(k): render-theme.js \(t[k].map { String($0, radix: 16) } ?? "missing"), XbinPalette \(String(v, radix: 16))")
            }
            let chart = dark ? XbinPalette.chartDark : XbinPalette.chartLight
            for (i, c) in chart.enumerated() {
                #expect(t["chart-\(i + 1)"] == c, "\(dark ? "DARK" : "LIGHT").chart-\(i + 1)")
            }
        }
        // The shapes and faces the table names.
        #expect(js.contains("--xb-radius: \(Int(XbinShapes.radius))px"))
        #expect(js.contains("'large-title': [[800, 34, 41], [800, 40, 48]]"))
        #expect(js.contains("--xb-display: \"Atkinson Hyperlegible Next Display\", \"Atkinson Hyperlegible Next\","),
                "render-theme.js draws large titles in the app's display face (XbinFaces.display)")
        #expect(js.contains("--xb-mono: \"Atkinson Hyperlegible Mono\", \"JetBrains Mono Fit\","),
                "render-theme.js draws mono in the app's faces (XbinFaces.mono, then .monoFallback)")
    }
}

/// The danger tokens of an act that destroys (D353) are web/theme.css's own
/// — Night's in its first block, Day's in the next — in both appearances.
@Suite struct DangerTokensTests {
    static func css() -> String? {
        var dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        for _ in 0..<10 {
            if let s = try? String(contentsOf: dir.appendingPathComponent("web/theme.css"), encoding: .utf8) { return s }
            dir = dir.deletingLastPathComponent()
        }
        return nil
    }

    /// Every `--name: #RRGGBB` (or `var(--bx-bg)`, Night's canvas) in order of appearance.
    static func values(_ name: String, in css: String) -> [UInt32] {
        let re = try! NSRegularExpression(pattern: "\(name):\\s*(#([0-9A-Fa-f]{6})|var\\(--bx-bg\\))")
        return re.matches(in: css, range: NSRange(css.startIndex..., in: css)).compactMap { m in
            if let r = Range(m.range(at: 2), in: css) { return UInt32(css[r], radix: 16) }
            return XbinPalette.bg.value(dark: true)
        }
    }

    @Test func theWebsValues() throws {
        guard let css = Self.css() else { return }
        for (name, shade) in [("--bx-danger-ink", XbinPalette.dangerInk), ("--bx-hazard-dark", XbinPalette.hazardDark), ("--bx-hazard-ink", XbinPalette.hazardInk)] {
            let v = Self.values(name, in: css)
            #expect(v.count >= 2, "\(name) in theme.css: \(v)")
            #expect(v.first == shade.value(dark: true) && v.dropFirst().allSatisfy { $0 == shade.value(dark: false) }, "\(name): \(v.map { String($0, radix: 16) })")
        }
    }
}

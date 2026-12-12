// The terminal as the app draws it (TerminalLook: Concrete Night's palette
// and the app's faces, D185, D305), for looking at after a change to its
// type or colours: a frame in box drawing with bold and colour in it, the
// characters Atkinson Hyperlegible Mono doesn't have (arrows, symbols,
// Greek, Cyrillic: its fallback draws them), Latin with marks, the ASCII
// pairs a ligature would join, blocks and a braille spinner, and a prompt.
// Written as terminal-<size>pt.png to SNAPSHOT_DIR, beside the renderer's
// snapshots; nothing is compared. Only the hosted run has it
// (project.yml's XbinSnapshotTests, scheme XbinSnapshots,
// ci-hosted-snapshots.sh): the XbinRenderer package doesn't link SwiftTerm.
#if canImport(UIKit) && canImport(SwiftTerm)
import CoreText
import Foundation
import SwiftTerm
import Testing
import UIKit
import XbinRendererModel

@MainActor
@Suite struct TerminalSnapshotTests {
    /// The rows, as a program writes them (SGR colours and bold).
    static let rows: [String] = {
        let e = "\u{1b}["
        // A frame 40 cells wide; `inner` pads a row's visible text to it.
        func inner(_ text: String) -> String {
            let visible = text.replacingOccurrences(of: "\u{1b}\\[[0-9;]*m", with: "", options: .regularExpression)
            return "\(e)1m│\(e)0m " + text + String(repeating: " ", count: max(0, 36 - visible.count)) + " \(e)1m│\(e)0m"
        }
        return [
            "\(e)1m╭─ \(e)0m\(e)1;34mbuild\(e)0m\(e)1m ──────────────────────────────╮\(e)0m",
            inner("\(e)1mBold\(e)0m regular \(e)32mok\(e)0m \(e)90mmuted\(e)0m \(e)1;31mfailed\(e)0m"),
            inner("-> != => <= === 0O 1lI | ~ {} [] ()"),
            inner("→ ← ↑ ↓ ✓ ✗ ❯ ➜ • … · ≠ ≤ λ"),
            inner("Ωμέγα πλ Привет ёж Zażółć gęślą"),
            inner("\(e)1m→ ✓ ❯ Привет Ωλ Zażółć gęślą\(e)0m"),
            "\(e)1m├──────────────────────────────────────┤\(e)0m",
            inner("┌──┬──┐ ┏━━┳━━┓ ╔══╦══╗ ░▒▓█ ▀▄▌▐"),
            inner("└──┴──┘ ┗━━┻━━┛ ╚══╩══╝ ⠋⠙⠹⠸ ●○◆"),
            "\(e)1m╰──────────────────────────────────────╯\(e)0m",
            "\(e)34m~/src/xbin\(e)0m on \(e)35mmaster\(e)0m \(e)32m❯\(e)0m git status ",
        ]
    }()

    @Test func terminal() throws {
        Self.registerFaces()
        for size: CGFloat in [13, 20] {
            let png = Self.png(size: size)
            #expect(png != nil, "the terminal at \(size) pt rendered nothing")
            if let out = SnapshotTests.outputDirectory, let png {
                try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
                try png.write(to: out.appendingPathComponent("terminal-\(Int(size))pt.png"))
            }
        }
    }

    /// The app's faces, from the source tree (as SnapshotTests registers
    /// them: the host app bundles none).
    static func registerFaces() {
        var dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        for _ in 0..<6 where !FileManager.default.fileExists(atPath: dir.appendingPathComponent("App/Resources/Fonts").path) {
            dir = dir.deletingLastPathComponent()
        }
        let fonts = dir.appendingPathComponent("App/Resources/Fonts")
        let urls = XbinFaces.files.map { fonts.appendingPathComponent($0) }
            .filter { FileManager.default.fileExists(atPath: $0.path) }
        if !urls.isEmpty { CTFontManagerRegisterFontURLs(urls as CFArray, .process, true, nil) }
    }

    /// The rows in a terminal 390 points wide at `size`, drawn as the screen
    /// shows it (the window's scale: SwiftTerm snaps its cells and box
    /// drawing to device pixels).
    static func png(size: CGFloat) -> Data? {
        let width: CGFloat = size < 16 ? 390 : 600
        let canvas = CGSize(width: width, height: ceil(size * 1.4) * CGFloat(rows.count + 1))
        let (window, onScene) = Snapshot.makeWindow(size: canvas)
        let host = UIViewController()
        window.rootViewController = host
        window.isHidden = false
        let view = TerminalView(frame: CGRect(origin: .zero, size: canvas))
        host.view.addSubview(view)
        TerminalLook.apply(view, size: size)
        view.feed(text: rows.joined(separator: "\r\n"))
        for _ in 0..<4 { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
        let format = UIGraphicsImageRendererFormat()
        format.scale = window.traitCollection.displayScale > 0 ? window.traitCollection.displayScale : 3
        format.opaque = true
        let image = UIGraphicsImageRenderer(size: canvas, format: format).image { ctx in
            if !(onScene && window.drawHierarchy(in: window.bounds, afterScreenUpdates: true)) {
                window.layer.render(in: ctx.cgContext)
            }
        }
        window.isHidden = true
        window.rootViewController = nil
        return image.pngData()
    }
}
#endif

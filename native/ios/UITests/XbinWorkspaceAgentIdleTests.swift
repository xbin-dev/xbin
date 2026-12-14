#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// "Summarise a conversation after it has rested" in the workspace agent's
/// Preferences (D327): one choice, the web's words in the web's order —
/// six hours, the default, marked so; a pick is saved and shown when
/// Preferences open again. Demo `net` (App/Model/AgentDemo.swift keeps the
/// pick as xbind would). Screenshots: `wsagent2-<light|dark>-idle-prefs.png`.
extension XbinWorkspaceAgentStatesTests {
    @MainActor
    func test22DemoIdleCompactPreference() throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            e.wsDemo("net")
            e.app.launchArguments += ["-XbinAppearance", mode, "-XbinAgentGate", "allow"]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsOpen()
            e.wsChromeMenu("Preferences")
            let picker = e.app.buttons.matching(identifier: "prefs-idle-compact").firstMatch
            // (below the fold on a closed iPhone Duo's outer screen, and the form makes it only once scrolled to)
            e.expect(e.app.buttons["Done"], 30, "Preferences")
            for _ in 0..<6 where !picker.exists { e.app.swipeUp() }
            e.expect(picker, 30, "the choice")
            e.wsScrollTo(picker)
            let says = { "\(picker.label) \(picker.value as? String ?? "")" }
            XCTAssertTrue(says().contains("Summarise a conversation after it has rested"), "its words: \(says())")
            XCTAssertTrue(e.until(10) { says().contains("6 hours (default)") }, "six hours, the default, marked so: \(says())")
            e.shot("wsagent2-\(mode)-idle-prefs")
            picker.tap()
            let names = ["1 hour", "6 hours (default)", "1 day", "1 week", "Never"]
            let day = e.app.buttons["1 day"]
            e.expect(day, 10, "the choices")
            XCTAssertTrue(names.allSatisfy { e.app.buttons[$0].exists }, "every choice, as on the web")
            e.shot("wsagent2-\(mode)-idle-prefs-menu")
            day.tap()
            XCTAssertTrue(e.until(10) { says().contains("1 day") }, "picked: \(says())")
            // what it does, the section's footer, under it (below the fold on a phone: the form is scrolled to it)
            let line = e.containing("They stay readable on the page, dimmed.")
            for _ in 0..<4 where !(line.exists && line.isHittable) { e.app.swipeUp() }
            XCTAssertTrue(e.until(5) { line.exists }, "what it does, under it")
            e.shot("wsagent2-\(mode)-idle-prefs-line")
            e.tapSheetDone()
            e.wsChromeMenu("Preferences")
            e.expect(e.app.buttons["Done"], 30, "Preferences again")
            for _ in 0..<6 where !picker.exists { e.app.swipeUp() }
            e.expect(picker, 30, "the choice again")
            e.wsScrollTo(picker)
            XCTAssertTrue(e.until(10) { says().contains("1 day") }, "kept: \(says())")
            e.tapSheetDone()
            e.app.terminate()
        }
    }
}

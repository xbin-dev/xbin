// While a tile offers an undo, somebody in the window answers a shake
// (TileAnchor): with nobody writing, a view of no size has the focus. What
// that must not bring with it: a keyboard.
#if XBIN_SNAPSHOT_HOST
import Testing
import UIKit

@MainActor
@Suite(.serialized) struct UndoAnchorTests {
    /// A menu opened with an undo on offer brings no keyboard: an iPad showed one, its keys over half the screen,
    /// for a first responder without a keyboard of its own (⋯ after a file was saved, 2026-12-26).
    @Test func aMenuBringsNoKeyboard() async throws {
        CaretTests.onScreen()
        let scene = try #require(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let w = UIWindow(windowScene: scene)
        w.frame = scene.coordinateSpace.bounds
        let c = UIViewController()
        w.rootViewController = c
        w.makeKeyAndVisible()
        defer { BarTabsTests.gone(w) }
        let more = UIButton(type: .system)
        more.setTitle("More", for: .normal)
        more.frame = CGRect(x: 60, y: 100, width: 100, height: 44)
        more.menu = UIMenu(children: [UIAction(title: "One") { _ in }, UIAction(title: "Two") { _ in }])
        more.showsMenuAsPrimaryAction = true
        c.view.addSubview(more)
        let anchor = TileAnchor.Anchor()
        c.view.addSubview(anchor)
        let undos = TileUndos()
        undos.keep("1", "Save", in: w) {}
        #expect(anchor.isFirstResponder, "a shake is answered")
        try? await Task.sleep(for: .milliseconds(500))
        let log = CaretTests.Log()
        defer { log.end() }
        more.performPrimaryAction()
        try? await Task.sleep(for: .seconds(1)) // (it came a tenth of a second after the menu)
        BarTabsTests.picture(w, "undo-menu")
        #expect(!log.lines.contains { $0.contains("shows") }, "no keyboard with the menu: \(log.lines)")
        #expect(anchor.isFirstResponder, "a shake is answered still")
        undos.dropAll()
        #expect(!anchor.isFirstResponder, "nothing to undo: nobody is asked")
    }
}
#endif

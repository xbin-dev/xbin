// What VoiceOver reads and offers on an inbox's row (D419): the row whole,
// and every action of a menu that nothing on screen shows (`menu="press"`) —
// each once, whether the system's swipe reads it out or the renderer adds it.
//
// UIKit only (the Apple CI runs this on a simulator, in the snapshot host);
// elsewhere the file is empty.
#if canImport(UIKit)
import Foundation
import SwiftUI
import Testing
import UIKit
import XbinCore
import XbinRenderer
import XbinRendererModel

@MainActor
@Suite struct RowVoiceOverTests {
    /// What an assistive technology finds under `root`, depth first.
    static func elements(_ root: NSObject, _ depth: Int = 0) -> [NSObject] {
        guard depth < 60 else { return [] }
        var kids: [NSObject] = (root.accessibilityElements ?? []).compactMap { $0 as? NSObject }
        if kids.isEmpty {
            let n = root.accessibilityElementCount()
            if n != NSNotFound, n > 0 { kids = (0..<n).compactMap { root.accessibilityElement(at: $0) as? NSObject } }
        }
        if let v = root as? UIView { kids += v.subviews.filter { s in !kids.contains { $0 === s } } }
        return [root] + kids.flatMap { elements($0, depth + 1) }
    }

    /// SwiftUI builds its accessibility tree once something asks for it: what
    /// the UI test runner turns on in an app it drives.
    static func wakeAccessibility() {
        guard let lib = dlopen("/usr/lib/libAccessibility.dylib", RTLD_NOW), let f = dlsym(lib, "_AXSSetAutomationEnabled") else { return }
        typealias Set = @convention(c) (Int32) -> Void
        unsafeBitCast(f, to: Set.self)(1)
    }

    static func names(_ e: NSObject) -> [String] { (e.accessibilityCustomActions ?? []).map(\.name) }

    @Test func aRowOffersEveryActionOnce() async throws {
        guard let scene = UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }).first else { return } // (the package's run has no app)
        Self.wakeAccessibility()
        let store = TreeStore()
        store.apply(.mount(version: 1, root: try Node(parsing: #"""
        {"k": "r", "t": "screen", "p": {"style": "list", "title": "Inbox"}, "c": [{"k": "l", "t": "list", "p": {"style": "plain", "reorder": true}, "e": ["move"], "c": [
          {"k": "a", "t": "row", "p": {"title": "Ada Okafor", "avatar": {"name": "Ada Okafor"}, "unread": true, "detail": "9:41", "detailPlace": "title", "subtitle": "Launch", "text": "Two things left.",
            "marks": [{"icon": "paperclip", "label": "has a file"}], "chips": [{"text": "Work"}]}, "e": ["tap"], "c": [
            {"k": "a.l", "t": "actions", "p": {"edge": "leading", "menu": "press"}, "c": [{"k": "a.l.0", "t": "button", "p": {"label": "Read"}, "e": ["tap"]}]},
            {"k": "a.t", "t": "actions", "p": {"menu": "press"}, "c": [
              {"k": "a.t.0", "t": "button", "p": {"label": "Archive"}, "e": ["tap"]},
              {"k": "a.t.1", "t": "menu", "p": {"label": "Snooze"}, "c": [{"k": "a.t.1.0", "t": "button", "p": {"label": "Tomorrow"}, "e": ["tap"]}]},
              {"k": "a.t.2", "t": "button", "p": {"label": "Junk", "place": "menu"}, "e": ["tap"]}]}]},
          {"k": "b", "t": "row", "p": {"title": "Mo Farah"}, "e": ["tap"]}]}]}
        """#), n: 1))
        let c = UIHostingController(rootView: XbinTreeView(store: store, send: { _ in }))
        let w = UIWindow(windowScene: scene)
        w.frame = CGRect(x: 0, y: 0, width: 390, height: 844)
        w.rootViewController = c
        w.isHidden = false
        c.view.layoutIfNeeded()
        var ada: [NSObject] = []
        for _ in 0..<100 { // (the List fills its cells on a later turn)
            try? await Task.sleep(for: .milliseconds(20))
            ada = Self.elements(w).filter { $0.isAccessibilityElement && ($0.accessibilityLabel ?? "").contains("Ada Okafor") }
            if !ada.isEmpty { break }
        }
        let row = try #require(ada.first, "the row is an element")
        let label = row.accessibilityLabel ?? ""
        for word in ["Unread", "Ada Okafor", "has a file", "9:41", "Launch", "Two things left.", "Work"] { #expect(label.contains(word), "\(word) in \(label)") }
        #expect(label.components(separatedBy: "Ada Okafor").count == 2, "the name once: \(label)")
        let offered = Set(ada.flatMap(Self.names))
        print("xbin-voiceover row: \(label) — \(ada.map(Self.names))")
        #expect(offered.isSuperset(of: ["Archive", "Read", "Snooze: Tomorrow", "Junk", "Move down"]), "\(offered)")
        for e in ada { #expect(Set(Self.names(e)).count == Self.names(e).count, "each once: \(Self.names(e))") }
        #expect(!offered.contains("Move up"), "the first row")
        withExtendedLifetime(w) { w.isHidden = true }
    }
}
#endif

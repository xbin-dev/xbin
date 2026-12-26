// A tile whose whole view is a bar of tabs, on the app's own stack (D419): the
// bar's buttons are those of the tab in front. They were nowhere: a stack of
// the tab's own inside a TabView says nothing to the app's bar.
//
// The hosted run alone (XbinSnapshots): without a scene there is no bar.
#if XBIN_SNAPSHOT_HOST
import Foundation
import SwiftUI
import Testing
import UIKit
import XbinCore
import XbinRenderer
import XbinRendererModel

@MainActor
@Suite(.serialized) struct BarTabsTests {
    static func tree(nav: Bool) -> String {
        let screens = [
            #"{"k":"s0","t":"screen","p":{"title":"Inbox","style":"list"},"c":[{"k":"r0","t":"row","p":{"title":"A letter"}}]}"#,
            #"{"k":"s1","t":"screen","p":{"title":"Chat"},"c":[{"k":"b1","t":"toolbar","c":[{"k":"move","t":"button","p":{"icon":"archive","label":"Move"},"e":["tap"]}]},{"k":"tr","t":"transcript","c":[{"k":"m","t":"message","p":{"role":"user","text":"Hello"}}]},{"k":"co","t":"composer","p":{"placeholder":"Message"}}]}"#,
            #"{"k":"s2","t":"screen","p":{"title":"Files","style":"list","search":""},"c":[{"k":"b2","t":"toolbar","p":{"place":"bottom"},"c":[{"k":"file","t":"button","p":{"icon":"archive","label":"File"},"e":["tap"]},{"k":"w","t":"text","p":{"text":"Updated just now"}},{"k":"new","t":"button","p":{"icon":"compose","label":"New"},"e":["tap"]}]},{"k":"r2","t":"row","p":{"title":"A file"}}]}"#,
        ]
        let tabs = screens.enumerated().map { i, s in
            #"{"k":"t\#(i)","t":"tab","p":{"key":"\#(i)","title":"Tab \#(i)","icon":"inbox"},"c":[\#(nav ? #"{"k":"n\#(i)","t":"nav","c":[\#(s)]}"# : s)]}"#
        }
        return #"{"k":"tabs","t":"tabs","p":{"style":"bar","selected":"0"},"e":["change"],"c":[\#(tabs.joined(separator: ","))]}"#
    }

    static func all<T: UIView>(_ v: UIView, _ t: T.Type) -> [T] { ((v as? T).map { [$0] } ?? []) + v.subviews.flatMap { all($0, t) } }

    /// The bar as it comes to stand: its title, and how many groups of buttons it has at its end.
    static func bar(_ w: UIWindow, title: String, groups: Int) async -> (String?, Int?) {
        var seen: (String?, Int?) = (nil, nil)
        for _ in 0..<200 {
            let item = all(w, UINavigationBar.self).last?.topItem
            seen = (item?.title, item?.trailingItemGroups.count)
            if seen == (title, groups) { break }
            try? await Task.sleep(for: .milliseconds(50))
        }
        return seen
    }

    static func picture(_ w: UIWindow, _ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["SNAPSHOT_DIR"] else { return }
        let png = UIGraphicsImageRenderer(bounds: w.bounds).pngData { _ in w.drawHierarchy(in: w.bounds, afterScreenUpdates: true) }
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("bar-tabs-\(name).png"))
    }

    @Test(arguments: [false, true])
    func theBarIsOfTheTabInFront(_ nav: Bool) async throws {
        let store = TreeStore()
        store.apply(.mount(version: 1, root: try Node(parsing: Self.tree(nav: nav)), n: 1))
        let view = NavigationStack {
            XbinTreeView(store: store, send: { _ in }, options: XbinRenderOptions(hostNavigation: true))
                .navigationTitle("The tile")
                .toolbar { ToolbarItem(placement: .primaryAction) { Menu { Button("Reload") {} } label: { Image(systemName: "ellipsis.circle") } } }
        }
        let scene = try #require(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let w = UIWindow(windowScene: scene)
        w.frame = CGRect(x: 0, y: 0, width: 402, height: 874)
        w.rootViewController = UIHostingController(rootView: view)
        w.isHidden = false
        w.layoutIfNeeded()
        defer {
            w.isHidden = true
            w.rootViewController = nil
        }
        let how = nav ? "nav" : "screen"
        #expect(await Self.bar(w, title: "Inbox", groups: 1) == ("Inbox", 1), "the app's ⋯ alone")
        let tabBar = try #require(Self.all(w, UITabBar.self).first)
        let stood = tabBar.convert(tabBar.bounds, to: nil)
        store.apply(.patch([.set(key: "tabs", props: ["selected": "1"])], n: 2))
        #expect(await Self.bar(w, title: "Chat", groups: 2) == ("Chat", 2), "Move beside it")
        Self.picture(w, "\(how)-chat")
        store.apply(.patch([.set(key: "tabs", props: ["selected": "2"])], n: 3))
        #expect(await Self.bar(w, title: "Files", groups: 1) == ("Files", 1), "a list's search is its first row there (TabSearchRow), no button of the bar")
        #expect(tabBar.convert(tabBar.bounds, to: nil) == stood, "a bottom toolbar stands above the tabs, which stay where they were (a search field pushed them up)")
        Self.picture(w, "\(how)-files")
        guard nav else { return }
        let deep = #"{"k":"s3","t":"screen","p":{"title":"A file","style":"list"},"c":[{"k":"b3","t":"toolbar","c":[{"k":"drop","t":"button","p":{"icon":"trash","label":"Delete"},"e":["tap"]}]},{"k":"r3","t":"row","p":{"title":"Its size"}}]}"#
        store.apply(.patch([.insert(parent: "n2", index: 1, node: try Node(parsing: deep))], n: 4))
        #expect(await Self.bar(w, title: "A file", groups: 1) == ("A file", 1), "pushed onto the app's stack, over the tabs")
        Self.picture(w, "\(how)-pushed")
    }

    final class Said { var calls: [String] = [] }

    /// A tile's tree in the app's stack, on a window of its own.
    static func stage(_ tree: String) throws -> (TreeStore, UIWindow, Said) {
        let store = TreeStore()
        store.apply(.mount(version: 1, root: try Node(parsing: tree), n: 1))
        let said = Said()
        let view = NavigationStack {
            XbinTreeView(store: store, send: { said.calls.append("\($0)") }, options: XbinRenderOptions(hostNavigation: true)).navigationTitle("The tile")
        }
        let scene = try #require(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let w = UIWindow(windowScene: scene)
        w.frame = CGRect(x: 0, y: 0, width: 402, height: 874)
        w.rootViewController = UIHostingController(rootView: view)
        w.makeKeyAndVisible()
        return (store, w, said)
    }

    static func gone(_ w: UIWindow) {
        w.isHidden = true
        w.rootViewController = nil
    }

    static let two = #"""
        {"k":"n","t":"nav","e":["pop"],"c":[
          {"k":"s0","t":"screen","p":{"title":"Inbox","style":"list"},"c":[{"k":"r0","t":"row","p":{"title":"A letter"}}]},
          {"k":"s1","t":"screen","p":{"title":"A letter","style":"list","search":""},"e":["search"],"c":[{"k":"r1","t":"row","p":{"title":"Its words"}}]}]}
        """#
    static let inTabs = #"""
        {"k":"tabs","t":"tabs","p":{"style":"bar","selected":"a"},"e":["change"],"c":[
          {"k":"ta","t":"tab","p":{"key":"a","title":"One","icon":"inbox"},"c":[\#(two)]},
          {"k":"tb","t":"tab","p":{"key":"b","title":"Two","icon":"inbox"},"c":[]}]}
        """#

    /// A sheet beside a tile's tabs, or beside its `nav`, opens over what is pushed there, which stays: SwiftUI unset
    /// the push as the sheet came, and the tile heard Back (Edit on an automation opened by its link, 2026-12-26).
    @Test(arguments: [true, false])
    func aSheetKeepsWhatIsPushed(_ tabs: Bool) async throws {
        let tree = tabs ? Self.inTabs : Self.two
        let (store, w, said) = try Self.stage(tree)
        defer { Self.gone(w) }
        #expect(await Self.bar(w, title: "A letter", groups: 0).0 == "A letter", "opened at what is pushed")
        let sheet = #"{"k":"sh","t":"sheet","p":{"open":true,"title":"Edit"},"e":["dismiss"],"c":[{"k":"f","t":"field","p":{"label":"Name"}}]}"#
        store.apply(.mount(version: 1, root: try Node(parsing: #"{"k":"r","t":"fragment","c":[\#(tree),\#(sheet)]}"#), n: 2))
        var up = false
        for _ in 0..<100 where !up {
            try? await Task.sleep(for: .milliseconds(50))
            up = w.rootViewController?.presentedViewController != nil
        }
        #expect(up, "the sheet is up")
        try? await Task.sleep(for: .seconds(1)) // (the push went as the sheet came to stand)
        #expect(!said.calls.contains { $0.contains("pop") }, "and nobody went back: \(said.calls)")
        // (the last bar is the sheet's own)
        #expect(Self.all(w, UINavigationBar.self).contains { $0.topItem?.title == "A letter" }, "over the same screen")
    }

    /// A sheet that holds a `nav` (Settings) opens once: the `nav` took it that the tree's sheets were its own to
    /// present, and opened the same one in itself, again and again (2026-12-26).
    @Test(arguments: [true, false])
    func aSheetWithANavOpensOnce(_ tabs: Bool) async throws {
        // (from the list itself: a pushed screen doesn't have the tree's environment, so there it opened once)
        let one = #"{"k":"n","t":"nav","e":["pop"],"c":[{"k":"s0","t":"screen","p":{"title":"Inbox","style":"list"},"c":[{"k":"r0","t":"row","p":{"title":"A letter"}}]}]}"#
        let tree = tabs ? #"{"k":"tabs","t":"tabs","p":{"style":"bar","selected":"a"},"e":["change"],"c":[{"k":"ta","t":"tab","p":{"key":"a","title":"One","icon":"inbox"},"c":[\#(one)]}]}"# : one
        let (store, w, _) = try Self.stage(tree)
        defer { Self.gone(w) }
        let sheet = #"{"k":"sh","t":"sheet","p":{"open":true},"e":["dismiss"],"c":[{"k":"sn","t":"nav","e":["pop"],"c":[{"k":"p0","t":"screen","p":{"title":"Settings","style":"list"},"c":[{"k":"p1","t":"row","p":{"title":"Limits"}}]}]}]}"#
        store.apply(.mount(version: 1, root: try Node(parsing: #"{"k":"r","t":"fragment","c":[\#(tree),\#(sheet)]}"#), n: 2))
        func open() -> Int { sequence(first: w.rootViewController, next: { $0?.presentedViewController }).prefix { $0 != nil }.count - 1 }
        for _ in 0..<100 where open() == 0 { try? await Task.sleep(for: .milliseconds(50)) }
        // (each next one came as the one before it stood and the tile said something new, as it does all the time)
        for i in 3..<9 {
            try? await Task.sleep(for: .milliseconds(600))
            store.apply(.patch([.set(key: "p1", props: ["title": .string("Limits \(i)")])], n: i))
        }
        try? await Task.sleep(for: .milliseconds(600))
        #expect(open() == 1, "one sheet")
        #expect(Self.all(w, UINavigationBar.self).filter { $0.topItem?.title == "Settings" }.count == 1, "one Settings")
    }

    /// The search of a pushed screen opens on that screen: a `nav` that is the tile's whole view lost it to SwiftUI's
    /// yellow triangle (the LLM gateway's models, 2026-12-26).
    @Test(arguments: [true, false])
    func aPushedScreensSearchOpensOnIt(_ tabs: Bool) async throws {
        let (_, w, said) = try Self.stage(tabs ? Self.inTabs : Self.two)
        defer { Self.gone(w) }
        #expect(await Self.bar(w, title: "A letter", groups: 0).0 == "A letter")
        var field: UISearchTextField?
        for _ in 0..<100 where field == nil {
            try? await Task.sleep(for: .milliseconds(50))
            field = Self.all(w, UISearchTextField.self).last { $0.window != nil }
        }
        try #require(field).becomeFirstResponder()
        try? await Task.sleep(for: .seconds(1)) // (the fault came as the field opened: what stands once it has)
        #expect(Self.all(w, UINavigationBar.self).last?.topItem?.title == "A letter", "the screen it searches")
        #expect(!said.calls.contains { $0.contains("pop") }, "\(said.calls)")
    }
}
#endif

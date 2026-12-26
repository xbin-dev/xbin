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
@testable import XbinRenderer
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
        // (the bar under the sheet, not the sheet's own, which is the window's last once it is up)
        let under = Self.all(try #require(w.rootViewController?.view), UINavigationBar.self).last?.topItem?.title
        #expect(under == "A letter", "over the same screen")
    }

    /// A list somebody holds is not moved for the title's sake.
    @Test func aListInHandStaysWhereItIs() {
        final class Held: UIScrollView {
            var finger = true
            override var isTracking: Bool { finger }
        }
        let list = Held(frame: CGRect(x: 0, y: 0, width: 300, height: 600))
        list.contentSize = CGSize(width: 300, height: 2000)
        let nav = UINavigationController(rootViewController: UIViewController())
        list.contentOffset.y = 40
        TabScrolls.Probe.pullOut(list, nav)
        #expect(list.contentOffset.y == 40, "a finger is on it")
        list.finger = false
        TabScrolls.Probe.pullOut(list, nav)
        #expect(list.contentOffset.y == 0, "let go of, it goes to its top with the title")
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

    static let chats = #"""
        {"k":"tabs","t":"tabs","p":{"style":"bar","selected":"a"},"e":["change"],"c":[
          {"k":"ta","t":"tab","p":{"key":"a","title":"One","icon":"inbox"},"c":[{"k":"n","t":"nav","e":["pop"],"c":[
            {"k":"s0","t":"screen","p":{"title":"Chats","style":"list","search":"","searchPlaceholder":"Search chats"},"e":["search"],"c":[
              {"k":"b","t":"toolbar","c":[{"k":"new","t":"button","p":{"icon":"compose","label":"New"},"e":["tap"]}]},
              {"k":"l","t":"list","p":{"style":"plain"},"c":[{"k":"r0","t":"row","p":{"title":"A chat"}},{"k":"r1","t":"row","p":{"title":"Another"}}]}]}]}]},
          {"k":"tb","t":"tab","p":{"key":"b","title":"Two","icon":"inbox"},"c":[]}]}
        """#

    /// How long it took until `holds`, looked at every 10 ms; nil: it didn't within `seconds`.
    static func until(_ seconds: Double, _ holds: () -> Bool) async -> Double? {
        let from = Date()
        while !holds() {
            if Date().timeIntervalSince(from) > seconds { return nil }
            try? await Task.sleep(for: .milliseconds(10))
        }
        return Date().timeIntervalSince(from)
    }

    /// The search of a list in a tab opens the system's field, with the caret in it, each time its first row is
    /// tapped, or the tile asks by `searchFocus`. The bar got its button, the tabs went, and now and then no field
    /// opened (the app, one run in six, 2026-12-26); here, by SwiftUI's `isPresented` alone, not once in twenty.
    /// (Its ✕, which only a finger finds, is XbinUxTabsTests test05's.)
    @Test(arguments: ["tap", "token"])
    func aTabsSearchOpensEachTime(_ how: String) async throws {
        let (store, w, _) = try Self.stage(Self.chats)
        defer { Self.gone(w) }
        #expect(await Self.bar(w, title: "Chats", groups: 1).0 == "Chats")
        let tabs = try #require(Self.all(w, TabScrolls.Probe.self).first?.bar)
        func controller() -> UISearchController? { Self.all(w, UINavigationBar.self).last?.topItem?.searchController }
        var missed: [Int] = [], longest = 0.0
        for i in 0..<20 {
            if how == "token" {
                store.apply(.patch([.set(key: "s0", props: ["searchFocus": .string("f\(i)")])], n: i + 2))
            } else {
                tabs.searching = true // (what the row's tap does)
            }
            let open = await Self.until(2) {
                guard let c = controller(), c.isActive else { return false }
                return c.searchBar.searchTextField.window != nil && c.searchBar.searchTextField.isFirstResponder
            }
            if let open { longest = max(longest, open) } else { missed.append(i) }
            tabs.searching = false
            #expect(await Self.until(2) { controller() == nil } != nil, "put away (\(i))")
            try? await Task.sleep(for: .milliseconds(200)) // (the field slides out)
        }
        print("xbin-nav search by \(how): missed \(missed.count) of 20 \(missed), the slowest took \(Int(longest * 1000)) ms")
        #expect(missed.isEmpty, "by \(how), of twenty times the field did not open \(missed.count)")
    }

    /// A new chat as the agent template has it: pushed in a tab, its box with the caret from the start.
    static let writing = #"""
        {"k":"tabs","t":"tabs","p":{"style":"bar","selected":"a"},"e":["change"],"c":[
          {"k":"ta","t":"tab","p":{"key":"a","title":"One","icon":"inbox"},"c":[{"k":"n","t":"nav","e":["pop"],"c":[
            {"k":"s0","t":"screen","p":{"title":"Chats","style":"list"},"c":[{"k":"r0","t":"row","p":{"title":"A chat"}}]},
            {"k":"s1","t":"screen","p":{"title":"New chat"},"c":[{"k":"w","t":"text","p":{"text":"What do you need?"}},
              {"k":"co","t":"composer","p":{"style":"box","value":"","placeholder":"Ask anything","focus":"new-1"},"e":["input","send"],
               "c":[{"k":"tb","t":"toolbar","c":[{"k":"o","t":"button","p":{"label":"Options"},"e":["tap"]}]}]}]}]}]},
          {"k":"tb2","t":"tab","p":{"key":"b","title":"Two","icon":"inbox"},"c":[]}]}
        """#

    /// Every time a text view takes the keyboard from now on: the calls that led to it.
    @MainActor final class Taken { var by: [String] = [] }
    final class Pens {
        let taken: Taken
        private let token: any NSObjectProtocol

        @MainActor init() {
            let t = Taken()
            taken = t
            token = NotificationCenter.default.addObserver(forName: UITextView.textDidBeginEditingNotification, object: nil, queue: nil) { _ in
                let calls = Thread.callStackSymbols.prefix(32).joined(separator: "\n")
                MainActor.assumeIsolated { t.by.append(calls) }
            }
        }

        deinit { NotificationCenter.default.removeObserver(token) }
    }

    /// Who has the keyboard.
    static func writer(_ w: UIWindow) -> UIView? {
        all(w, UIView.self).first { ($0 is UITextView || $0 is UITextField) && $0.isFirstResponder }
    }

    /// The keyboard goes as a sheet opens over a chat one writes in — a new chat's options opened under it (2026-12-26) —
    /// unless the sheet has a field with the caret of its own; the box is the same one all along, and closing the sheet
    /// brings the keyboard back to nobody.
    @Test(arguments: [false, true])
    func aSheetPutsTheKeyboardDown(_ field: Bool) async throws {
        let (store, w, _) = try Self.stage(Self.writing)
        defer { Self.gone(w) }
        for _ in 0..<100 where Self.writer(w) == nil { try? await Task.sleep(for: .milliseconds(50)) }
        let box = try #require(Self.writer(w), "the new chat's box has the caret")
        let pens = Pens()
        let own = field ? #","focus":"name""# : ""
        let sheet = #"{"k":"sh","t":"sheet","p":{"open":true,"title":"Options","detents":["fit"]},"e":["dismiss"],"c":[{"k":"os","t":"screen","p":{"title":"Options","style":"form"},"c":[{"k":"f","t":"field","p":{"label":"Title","value":""\#(own)},"e":["input"]}]}]}"#
        store.apply(.mount(version: 1, root: try Node(parsing: #"{"k":"r","t":"fragment","c":[\#(Self.writing),\#(sheet)]}"#), n: 2))
        for _ in 0..<100 where w.rootViewController?.presentedViewController == nil { try? await Task.sleep(for: .milliseconds(50)) }
        #expect(w.rootViewController?.presentedViewController != nil, "the sheet is up")
        try? await Task.sleep(for: .seconds(1)) // (what stands once it has slid in: something took the caret back as it did)
        let now = Self.writer(w)
        if field {
            #expect(now is UITextField, "the sheet's own field has the caret: \(String(describing: now))")
        } else {
            #expect(now == nil, "nobody writes under the sheet: \(String(describing: now))")
        }
        #expect(box.window != nil, "the box is still the one that was there")
        #expect(pens.taken.by.isEmpty, "the caret was taken again by:\n\(pens.taken.by.joined(separator: "\n\n"))")
        store.apply(.mount(version: 1, root: try Node(parsing: Self.writing), n: 3))
        for _ in 0..<100 where w.rootViewController?.presentedViewController != nil { try? await Task.sleep(for: .milliseconds(50)) }
        try? await Task.sleep(for: .seconds(1))
        #expect(Self.writer(w) == nil && box.window != nil, "closed: nobody is asked to write")
    }
}
#endif

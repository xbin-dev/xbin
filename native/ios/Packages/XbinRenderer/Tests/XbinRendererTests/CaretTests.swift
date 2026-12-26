// Who has the caret, and whether the keyboard is up, as a tile opens a sheet, a
// screen or a field that asks for it (`focus`): on a phone, and on an iPad, where
// a sheet is a form sheet and a pushed screen a column's.
//
// The hosted run alone (XbinSnapshots): without a scene nobody writes.
#if XBIN_SNAPSHOT_HOST
import Foundation
import SwiftUI
import Testing
import UIKit
import XbinCore
@testable import XbinRenderer
import XbinRendererModel

@MainActor
@Suite(.serialized) struct CaretTests {
    static var pad: Bool { UIDevice.current.userInterfaceIdiom == .pad }

    /// A new chat: its box has the caret from the start.
    static let chat = #"""
        {"k":"s1","t":"screen","p":{"title":"New chat"},"c":[{"k":"w","t":"text","p":{"text":"What do you need?"}},
          {"k":"co","t":"composer","p":{"style":"box","value":"","placeholder":"Ask anything","focus":"new-1"},"e":["input","send"],
           "c":[{"k":"tb","t":"toolbar","c":[{"k":"o","t":"button","p":{"label":"Options"},"e":["tap"]}]}]}]}
        """#
    static let list = #"{"k":"s0","t":"screen","p":{"title":"Chats","style":"list"},"c":[{"k":"r0","t":"row","p":{"title":"A chat"}}]}"#

    /// `over` as the agent template has it: pushed in a tab on a phone, beside the list on an iPad.
    static func app(_ over: String) -> String {
        if pad {
            return #"{"k":"sp","t":"split","p":{"detail":true,"columns":"all"},"e":["close","columns"],"c":[\#(list),{"k":"n","t":"nav","e":["pop"],"c":[\#(over)]}]}"#
        }
        return #"""
            {"k":"tabs","t":"tabs","p":{"style":"bar","selected":"a"},"e":["change"],"c":[
              {"k":"ta","t":"tab","p":{"key":"a","title":"One","icon":"inbox"},"c":[{"k":"n","t":"nav","e":["pop"],"c":[\#(list),\#(over)]}]},
              {"k":"tb2","t":"tab","p":{"key":"b","title":"Two","icon":"inbox"},"c":[]}]}
            """#
    }

    /// The keyboard on the screen, though the simulator has the Mac's plugged in: no layout of one, no such keyboard.
    static func onScreen() {
        let set = NSSelectorFromString("setHardwareLayout:")
        for m in UITextInputMode.activeInputModes where m.responds(to: set) { m.perform(set, with: nil) }
    }

    static func stage(_ tree: String) async throws -> (TreeStore, UIWindow) {
        onScreen()
        let store = TreeStore()
        store.apply(.mount(version: 1, root: try Node(parsing: tree), n: 1))
        let view = NavigationStack {
            XbinTreeView(store: store, send: { _ in }, options: XbinRenderOptions(hostNavigation: true)).navigationTitle("The tile")
        }
        let scene = try #require(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        // (the first test may be here before the app is: just launched on a simulator that has just started)
        let first = scene.activationState
        let took = await BarTabsTests.until(30) { scene.activationState == .foregroundActive }
        print("xbin-nav scene \(first.rawValue), in front after \(took ?? -1) s")
        let w = UIWindow(windowScene: scene)
        w.frame = pad ? scene.coordinateSpace.bounds : CGRect(x: 0, y: 0, width: 402, height: 874)
        w.rootViewController = UIHostingController(rootView: view)
        w.makeKeyAndVisible()
        return (store, w)
    }

    /// Who takes and leaves the caret from now on, with the calls that led to it, and the keyboard's comings and goings.
    @MainActor final class Log {
        private(set) var lines: [String] = []
        private(set) var taken: [String] = []
        private(set) var keyboard = false
        private let from = Date()
        private var tokens: [any NSObjectProtocol] = []

        init(keyboard: Bool = false) {
            self.keyboard = keyboard
            let of: [(Notification.Name, String)] = [
                (UITextView.textDidBeginEditingNotification, "takes"), (UITextField.textDidBeginEditingNotification, "takes"),
                (UITextView.textDidEndEditingNotification, "leaves"), (UITextField.textDidEndEditingNotification, "leaves"),
                (UIResponder.keyboardWillShowNotification, "keyboard shows"), (UIResponder.keyboardWillHideNotification, "keyboard hides"),
            ]
            for (name, what) in of {
                tokens.append(NotificationCenter.default.addObserver(forName: name, object: nil, queue: nil) { [weak self] n in
                    let who = (n.object as? UIView).map { "\(type(of: $0)) \(UInt(bitPattern: ObjectIdentifier($0).hashValue) % 10000)" } ?? ""
                    let calls = Thread.callStackSymbols.dropFirst(4).prefix(26).map { String($0.dropFirst(4).prefix(150)) }
                    MainActor.assumeIsolated { self?.heard(what, who, calls) }
                })
            }
        }

        private func heard(_ what: String, _ who: String, _ calls: [String]) {
            let line = "\(Int(Date().timeIntervalSince(from) * 1000)) ms \(who) \(what)"
            lines.append(line)
            print("xbin-nav caret \(line)")
            if what == "keyboard shows" { keyboard = true }
            if what == "keyboard hides" { keyboard = false }
            if what == "takes" { taken.append(who) }
            if what == "takes" || what == "leaves" { for c in calls { print("xbin-calls \(c)") } }
        }

        func end() { for t in tokens { NotificationCenter.default.removeObserver(t) } }
    }

    static func writer(_ w: UIWindow) -> UIView? {
        BarTabsTests.all(w, UIView.self).first { ($0 is UITextView || $0 is UITextField) && $0.isFirstResponder }
    }

    static let options = #"{"k":"sh","t":"sheet","p":{"open":true,"title":"Options","detents":["fit"]},"e":["dismiss"],"c":[{"k":"os","t":"screen","p":{"title":"Options","style":"form"},"c":[FIELD]}]}"#
    static func sheet(_ field: String) -> String { options.replacingOccurrences(of: "FIELD", with: field) }
    static func with(_ tree: String, _ sheet: String) -> String { #"{"k":"r","t":"fragment","c":[\#(tree),\#(sheet)]}"# }

    /// The keyboard goes as a sheet opens over a chat one writes in — a new chat's options opened under it (2026-12-26) —
    /// unless the sheet has a field with the caret of its own; the box is the same one all along, and closing the sheet
    /// brings the keyboard back to nobody.
    @Test(arguments: ["", "text", "multiline"])
    func aSheetPutsTheKeyboardDown(_ field: String) async throws {
        print("xbin-nav == over a chat, a sheet with \(field.isEmpty ? "no caret" : field), pad \(Self.pad)")
        let log = Log()
        defer { log.end() }
        let tree = Self.app(Self.chat)
        let (store, w) = try await Self.stage(tree)
        defer { BarTabsTests.gone(w) }
        #expect(await BarTabsTests.until(5) { Self.writer(w) != nil } != nil)
        let box = try #require(Self.writer(w), "the new chat's box has the caret")
        try? await Task.sleep(for: .seconds(1)) // (the keyboard has come up)
        #expect(log.keyboard, "the keyboard is up")
        let before = log.taken.count
        let f = field.isEmpty ? #"{"k":"f","t":"field","p":{"label":"Title","value":""},"e":["input"]}"#
            : #"{"k":"f","t":"field","p":{"kind":"\#(field)","label":"Title","value":"","focus":"name"},"e":["input"]}"#
        store.apply(.mount(version: 1, root: try Node(parsing: Self.with(tree, Self.sheet(f))), n: 2))
        #expect(await BarTabsTests.until(5) { w.rootViewController?.presentedViewController != nil } != nil, "the sheet is up")
        try? await Task.sleep(for: .seconds(1)) // (what stands once it has slid in: something took the caret back as it did)
        let now = Self.writer(w)
        BarTabsTests.picture(w, "caret-over-chat-\(field.isEmpty ? "none" : field)")
        print("xbin-nav now \(String(describing: now.map { type(of: $0) })) keyboard \(log.keyboard) box there \(box.window != nil)")
        if field.isEmpty {
            #expect(now == nil, "nobody writes under the sheet: \(String(describing: now))")
            #expect(!log.keyboard, "the keyboard is gone")
            #expect(log.taken.count == before, "nobody took the caret again")
        } else {
            #expect(now != nil && now !== box, "the sheet's own field has the caret: \(String(describing: now))")
            #expect(log.keyboard, "…and the keyboard")
        }
        #expect(box.window != nil, "the box is still the one that was there")
        store.apply(.mount(version: 1, root: try Node(parsing: tree), n: 3))
        #expect(await BarTabsTests.until(5) { w.rootViewController?.presentedViewController == nil } != nil)
        try? await Task.sleep(for: .seconds(1))
        #expect(Self.writer(w) == nil && !log.keyboard, "closed: nobody is asked to write")
    }

    static let page = #"""
        {"k":"s1","t":"screen","p":{"title":"A page","style":"scroll","refreshable":true},"e":["refresh"],"c":[{"k":"b","t":"toolbar","c":[{"k":"e","t":"button","p":{"label":"Edit"},"e":["tap"]}]},{"k":"w","t":"text","p":{"text":"As it reads"}}]}
        """#

    /// A sheet whose field asks for the caret has it, with nobody writing under it: a new task's "What to do".
    @Test(arguments: ["text", "multiline"])
    func aSheetsFieldHasTheCaret(_ kind: String) async throws {
        print("xbin-nav == a sheet's \(kind), pad \(Self.pad)")
        let log = Log()
        defer { log.end() }
        let tree = Self.app(Self.page)
        let (store, w) = try await Self.stage(tree)
        defer { BarTabsTests.gone(w) }
        try? await Task.sleep(for: .milliseconds(500))
        store.apply(.mount(version: 1, root: try Node(parsing: Self.with(tree, Self.sheet(#"{"k":"f","t":"field","p":{"kind":"\#(kind)","plain":true,"minLines":4,"value":"","focus":"t"},"e":["input"]}"#))), n: 2))
        #expect(await BarTabsTests.until(5) { w.rootViewController?.presentedViewController != nil } != nil, "the sheet is up")
        try? await Task.sleep(for: .seconds(1))
        BarTabsTests.picture(w, "caret-sheet-\(kind)")
        #expect(Self.writer(w) != nil, "one types at once")
        #expect(log.keyboard, "the keyboard is up")
        #expect(log.taken.count == 1, "taken once: \(log.lines)")
    }

    static let task = #"""
        {"k":"sh","t":"sheet","p":{"open":true,"title":"New task","detents":"fit"},"e":["dismiss","attempt"],"c":[
          {"k":"ns","t":"screen","p":{"title":"New task","subtitle":"Storefront","style":"scroll"},"c":[
            {"k":"nb","t":"toolbar","c":[{"k":"cr","t":"button","p":{"icon":"arrow-up","role":"primary","style":"filled","disabled":true,"label":"Create","shortcut":"cmd+return"},"e":["tap"]}]},
            {"k":"f","t":"field","p":{"kind":"multiline","plain":true,"focus":"task-1-1","minLines":"4","maxLines":"14","placeholder":"What to do","value":""},"e":["input"]},
            {"k":"h","t":"stack","p":{"axis":"h","gap":"s","scroll":true},"c":[{"k":"m","t":"menu","p":{"label":"Coordinator","style":"chip"},"c":[{"k":"m1","t":"button","p":{"label":"One"},"e":["tap"]}]}]}]}]}
        """#

    /// …the agent template's New task as it sends it (its field's view is made twice too).
    @Test func aNewTaskHasTheCaret() async throws {
        print("xbin-nav == New task, pad \(Self.pad)")
        let log = Log()
        defer { log.end() }
        let tree = Self.app(Self.page)
        let (store, w) = try await Self.stage(tree)
        defer { BarTabsTests.gone(w) }
        try? await Task.sleep(for: .milliseconds(500))
        store.apply(.mount(version: 1, root: try Node(parsing: Self.with(tree, Self.task)), n: 2))
        #expect(await BarTabsTests.until(5) { w.rootViewController?.presentedViewController != nil } != nil, "the sheet is up")
        try? await Task.sleep(for: .seconds(1))
        BarTabsTests.picture(w, "caret-new-task")
        #expect(Self.writer(w) != nil, "one types at once")
        #expect(log.keyboard, "the keyboard is up")
    }

    /// Edit: a screen's words become a text to write, with the caret at its start. In an iPad's column SwiftUI makes
    /// the field's view twice and drops one: when that was the one that had asked, nobody had the caret (2026-12-26).
    @Test(arguments: [false, true])
    func aFieldThatComesHasTheCaret(_ bar: Bool) async throws {
        print("xbin-nav == Edit, a bar of its own \(bar), pad \(Self.pad)")
        let log = Log()
        defer { log.end() }
        let (store, w) = try await Self.stage(Self.app(Self.page))
        defer { BarTabsTests.gone(w) }
        try? await Task.sleep(for: .milliseconds(500))
        let own = bar ? #"{"k":"ft","t":"toolbar","c":[{"k":"a","t":"button","p":{"icon":"image","label":"Picture"},"e":["tap"]}]}"# : ""
        let field = #"{"k":"f","t":"field","p":{"kind":"multiline","plain":true,"maxLines":0,"minLines":16,"value":"Quarter\n\nInvoices are late.","caret":"start","focus":"edit-1"\#(bar ? #","format":"markdown""# : "")},"e":["input"],"c":[\#(own)]}"#
        store.apply(.patch([.set(key: "s1", props: ["refreshable": .bool(false)]), .remove(key: "e"),
                            .insert(parent: "b", index: 0, node: try Node(parsing: #"{"k":"sv","t":"button","p":{"label":"Save","role":"primary","disabled":true},"e":["tap"]}"#)),
                            .remove(key: "w"), .insert(parent: "s1", index: 1, node: try Node(parsing: field))], n: 2))
        try? await Task.sleep(for: .seconds(1))
        BarTabsTests.picture(w, "caret-edit-\(bar)")
        #expect(Self.writer(w) != nil, "one types at once")
        #expect(log.keyboard, "the keyboard is up")
        #expect(log.taken.count == 1, "taken once: \(log.lines)")
    }
}
#endif

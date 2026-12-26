import Foundation
import Observation
import Testing
import XbinCore
@testable import XbinRendererModel

@MainActor
@Suite struct TreeModelTests {
    static let form = """
    {"k":"r","t":"screen","p":{"title":"Form","style":"form"},"c":[
      {"k":"r.0","t":"section","c":[
        {"k":"r.0.0","t":"field","p":{"label":"Name","value":"","hint":"h"},"e":["input"]},
        {"k":"r.0.1","t":"toggle","p":{"label":"On","value":true},"e":["change"]},
        {"k":"r.0.2","t":"toggle","p":{"label":"Free"}},
        {"k":"r.0.3","t":"button","p":{"label":"Go"},"e":["tap"]},
        {"k":"r.0.4","t":"disclosure","p":{"title":"More"}}
      ]}
    ]}
    """

    @Test func mountBuildsNodes() throws {
        let (store, model, _) = mounted(try node(Self.form))
        #expect(model.count == store.tree.count && model.count == 7)
        let root = try #require(model.root)
        #expect(root.key == "r" && root.type == "screen" && root.props.string("title") == "Form")
        #expect(root.children.map(\.key) == ["r.0"])
        #expect(root.children[0].children.map(\.type) == ["field", "toggle", "toggle", "button", "disclosure"])
        #expect(model.node("r.0.3")?.listens(to: "tap") == true)
    }

    /// Who looks in the moment it is told sees the new value: SwiftUI may
    /// draw right then, and is told no second time (the hint of a box stayed
    /// as it was after the first keyboard of a session, 2026-12-26).
    @Test func whoLooksAsItIsToldSeesTheNewValue() throws {
        final class Seen: @unchecked Sendable { var words: [String] = [] }
        let (store, model, _) = mounted(try node(Self.form))
        let field = try #require(model.node("r.0.0")), section = try #require(model.node("r.0")), free = try #require(model.node("r.0.2"))
        let seen = Seen()
        func watch(_ look: @escaping @MainActor () -> String) {
            withObservationTracking { _ = look() } onChange: { MainActor.assumeIsolated { seen.words.append(look()) } }
        }
        watch { "hint \(field.props.string("hint") ?? "-")" }
        watch { "listens \(field.events.joined(separator: " "))" }
        watch { "children \(section.children.map(\.key).joined(separator: " "))" }
        watch { "free \(free.value("value")?.boolValue == true)" }
        watch { "revision \(model.revision)" }
        let was = model.revision
        store.apply(.patch([.set(key: "r.0.0", props: ["hint": "new"]), .events(key: "r.0.0", events: ["input", "focus"]), .remove(key: "r.0.4")], n: 2))
        model.emit("r.0.2", "change", ["value": true])
        #expect(Set(seen.words) == ["hint new", "listens input focus", "children r.0.0 r.0.1 r.0.2 r.0.3", "free true", "revision \(was + 1)"])
        watch { "root \(model.root?.type ?? "-")" }
        store.apply(.mount(version: 1, root: try node(#"{"k":"r","t":"fragment","c":[]}"#), n: 3))
        #expect(seen.words.last == "root fragment")
    }

    @Test func patchesUpdateOnlyTheirNodes() throws {
        let (store, model, _) = mounted(try node(Self.form))
        let field = try #require(model.node("r.0.0"))
        let section = try #require(model.node("r.0"))
        store.apply(.patch([
            .set(key: "r.0.0", props: ["hint": "new"]),
            .insert(parent: "r.0", index: 0, node: Node(key: "r.0.9", type: "text", props: ["text": "hi"])),
            .remove(key: "r.0.4"),
            .move(key: "r.0.3", parent: "r.0", index: 1),
            .events(key: "r.0.1", events: []),
        ], n: 2))
        #expect(model.node("r.0.0") === field && field.props.string("hint") == "new")
        #expect(section.children.map(\.key) == ["r.0.9", "r.0.3", "r.0.0", "r.0.1", "r.0.2"])
        #expect(model.node("r.0.4") == nil && model.node("r.0.9")?.props.string("text") == "hi")
        #expect(model.node("r.0.1")?.events == [])
        #expect(model.revision == store.revision)
    }

    @Test func aTypeChangeUnderOneKeyIsANewNode() throws {
        let (store, model, _) = mounted(try node(Self.form))
        let old = try #require(model.node("r.0.3"))
        store.apply(.patch([.remove(key: "r.0.3"), .insert(parent: "r.0", index: 3, node: Node(key: "r.0.3", type: "badge"))], n: 2))
        let new = try #require(model.node("r.0.3"))
        #expect(new !== old && new.type == "badge" && model.node("r.0")?.children[3] === new)
    }

    @Test func eventsCarryTheAppliedSequence() throws {
        let (store, model, sent) = mounted(try node(Self.form), n: 7)
        #expect(model.emit("r.0.3", "tap"))
        store.apply(.patch([.set(key: "r.0.0", props: ["hint": "x"])], n: 8))
        #expect(model.emit("r.0.3", "tap", [:]))
        #expect(sent.events.map(\.n) == [7, 8])
        #expect(sent.calls.first?.javaScript == #"xbn.event("r.0.3","tap",{},7)"#)
        // Not listened, reports nothing: not sent.
        #expect(!model.emit("r.0.4", "tap"))
        #expect(!model.emit("nope", "tap"))
    }

    @Test func boundControlledPropsShowTheUsersValueAndAlwaysReport() throws {
        let (_, model, sent) = mounted(try node(Self.form))
        let field = try #require(model.node("r.0.0"))
        #expect(model.emit("r.0.0", "input", ["value": "ab"]))
        #expect(field.value("value") == "ab" && field.props.string("value") == "ab")
        // `change` isn't listened to, but it reports the bound value: sent.
        #expect(model.emit("r.0.0", "change", ["value": "abc"]))
        #expect(sent.events.map(\.type) == ["input", "change"])
        // The toggle's change is listened to; the unbound toggle reports into
        // renderer state and sends nothing.
        #expect(model.emit("r.0.1", "change", ["value": false]))
        #expect(model.node("r.0.1")?.value("value") == false)
        #expect(!model.emit("r.0.2", "change", ["value": true]))
        let free = try #require(model.node("r.0.2"))
        #expect(free.value("value") == true && free.ui["value"] == true && !free.binds("value"))
        // Unbound disclosure: renderer-owned open.
        #expect(!model.emit("r.0.4", "toggle", ["open": true]))
        #expect(model.node("r.0.4")?.value("open") == true)
    }

    @Test func anUnrelatedSetKeepsWhatTheUserTyped() throws {
        let (store, model, _) = mounted(try node(Self.form))
        let field = try #require(model.node("r.0.0"))
        model.emit("r.0.0", "input", ["value": "dmitri@"])
        // The tile validates: only `error` changes (its shadow already has
        // the typed text, so `value` is not re-sent).
        store.apply(.patch([.set(key: "r.0.0", props: ["error": "Not an email address yet"])], n: 2))
        #expect(field.props.string("value") == "dmitri@" && field.props.string("error") == "Not an email address yet")
    }

    @Test func aResetTheTreeAlreadyHeldStillApplies() throws {
        // Composer after send: the tree's value was "" all along (typing
        // never came back as a patch); the tile resets its draft to "" and
        // the runtime re-sends value "" — a same-value set.
        let (store, model, sent) = mounted(try node("""
        {"k":"r","t":"composer","p":{"value":"","placeholder":"Message"},"e":["input","send"]}
        """))
        let c = try #require(model.root)
        model.emit("r", "input", ["value": "hello"])
        model.emit("r", "send", ["value": "hello"])
        #expect(c.props.string("value") == "hello" && sent.events.count == 2)
        store.apply(.patch([.set(key: "r", props: ["value": ""])], n: 2))
        #expect(c.props.string("value") == "")
    }

    @Test func aRefusedToggleSnapsBack() throws {
        let (store, model, _) = mounted(try node(Self.form))
        let t = try #require(model.node("r.0.1"))
        model.emit("r.0.1", "change", ["value": false])
        #expect(t.value("value") == false)
        store.apply(.patch([.set(key: "r.0.1", props: ["value": true])], n: 2))
        #expect(t.value("value") == true)
    }

    @Test func aChangedTileValueWins() throws {
        let (store, model, _) = mounted(try node(Self.form))
        let field = try #require(model.node("r.0.0"))
        model.emit("r.0.0", "input", ["value": "a"])
        store.apply(.patch([.set(key: "r.0.0", props: ["value": "A"])], n: 2))
        #expect(field.props.string("value") == "A")
        // Unset: the prop goes away (the renderer owns it from now on).
        store.apply(.patch([.unset(key: "r.0.0", props: ["value"])], n: 3))
        #expect(!field.binds("value") && field.value("value") == nil)
    }

    @Test func sheetDismissReportsOpenFalse() throws {
        let (_, model, sent) = mounted(try node("""
        {"k":"r","t":"fragment","c":[{"k":"r.0","t":"sheet","p":{"open":true,"title":"S"},"e":["dismiss"]},
          {"k":"r.1","t":"sheet","p":{"title":"Unbound"}}]}
        """))
        #expect(model.emit("r.0", "dismiss"))
        #expect(model.node("r.0")?.value("open") == false)
        #expect(sent.events.first?.payload == [:])
        // Unbound and unlistened: closes locally, sends nothing.
        #expect(!model.emit("r.1", "dismiss"))
        #expect(model.node("r.1").map { SheetProps($0).isOpen } == false)
    }

    @Test func tabsReportTheSelectedKey() throws {
        let (_, model, sent) = mounted(try node("""
        {"k":"r","t":"tabs","p":{"selected":"a"},"e":["change"],"c":[
          {"k":"r.0","t":"tab","p":{"key":"a","title":"A"},"c":[]},{"k":"r.1","t":"tab","p":{"key":"b"},"c":[]}]}
        """))
        let tabs = try #require(model.root)
        #expect(TabsState(tabs).selected == "a")
        model.emit("r", "change", ["key": "b"])
        #expect(TabsState(tabs).selected == "b" && TabsState(tabs).current?.key == "r.1")
        #expect(sent.events.map(\.payload) == [["key": "b"]])
        #expect(TabsState.title(tabs.children[1]) == "b")
    }

    /// The runtime builds only the tab in front: what the others held stays,
    /// the same nodes when one comes back, and hears nothing meanwhile.
    @Test func aTabKeepsWhatItHeld() throws {
        let (store, model, sent) = mounted(try node("""
        {"k":"r","t":"tabs","p":{"selected":"a","style":"bar"},"e":["change"],"c":[
          {"k":"a","t":"tab","p":{"key":"a"},"c":[{"k":"a.l","t":"screen","e":["appear"],"c":[
            {"k":"a.1","t":"row","p":{"title":"One"},"e":["tap"]},{"k":"a.2","t":"row","p":{"title":"Two"},"e":["tap"]}]}]},
          {"k":"b","t":"tab","p":{"key":"b"},"c":[]}]}
        """))
        let tab = try #require(model.node("a")), screen = try #require(model.node("a.l")), one = try #require(model.node("a.1"))
        model.emit("r", "change", ["key": "b"])
        store.apply(.patch([.remove(key: "a.l"), .insert(parent: "b", index: 0, node: Node(key: "b.l", type: "screen"))], n: 2))
        #expect(tab.children.first === screen && screen.children.count == 2 && model.node("a.1") === one, "still drawn, behind the other")
        let before = sent.calls.count
        #expect(!model.emit("a.1", "tap") && !model.emit("a.l", "appear") && sent.calls.count == before)

        // the person comes back: the tile has one row less, one more, one renamed
        model.emit("r", "change", ["key": "a"])
        store.apply(.patch([.remove(key: "b.l"), .insert(parent: "a", index: 0, node: try node("""
        {"k":"a.l","t":"screen","e":["appear"],"c":[{"k":"a.3","t":"row","p":{"title":"New"}},{"k":"a.1","t":"row","p":{"title":"One more"},"e":["tap"]}]}
        """))], n: 3))
        #expect(tab.children.first === screen && screen.children.map(\.key) == ["a.3", "a.1"])
        #expect(screen.children[1] === one && one.props.string("title") == "One more")
        #expect(model.node("a.2") == nil, "what it no longer has is gone")
        #expect(sent.events.last?.type == "appear" && sent.events.last?.key == "a.l", "it came to the front before it was built: said now")
        #expect(model.emit("a.1", "tap") && model.node("b.l") != nil)

        // a tab the tile takes away takes what it held along
        store.apply(.patch([.remove(key: "b")], n: 4))
        #expect(model.node("b.l") == nil && model.count == store.tree.count)
    }

    /// The selected tab, emptied by the tile, is empty.
    @Test func aTabInFrontIsWhatTheTileSays() throws {
        let (store, model, _) = mounted(try node("""
        {"k":"r","t":"tabs","p":{"selected":"a"},"c":[{"k":"a","t":"tab","p":{"key":"a"},"c":[{"k":"a.t","t":"text"}]}]}
        """))
        store.apply(.patch([.remove(key: "a.t")], n: 2))
        #expect(model.node("a")?.children.isEmpty == true && model.node("a.t") == nil)
    }

    /// Whose bar a tile shows whose whole view is a bar of tabs, in the app's own stack.
    @Test func theScreenATabStandsOn() {
        let screen = XbinNode(key: "s", type: "screen"), pushed = XbinNode(key: "p", type: "screen")
        func tab(_ kids: XbinNode...) -> XbinNode? { TabsState.screen(XbinNode(key: "t", type: "tab", children: kids)) }
        #expect(tab(screen) === screen)
        #expect(tab(XbinNode(key: "n", type: "nav", children: [screen, pushed])) === screen, "a stack's first: what it pushes has a bar of its own")
        // a tab not built yet, one that is no screen, several things
        #expect(tab() == nil && tab(XbinNode(key: "l", type: "list")) == nil && tab(XbinNode(key: "n", type: "nav")) == nil)
        #expect(tab(screen, pushed) == nil)
    }

    /// A sheet opens beside a tile's one view: the runtime sends the whole tree, its root a fragment now. What was
    /// there is the same nodes — the box one types in, and what the app remembers of it (a `focus` answered once).
    @Test func aSheetBesideTheViewLeavesItsNodes() throws {
        func view(_ value: String, _ more: String = "") -> String {
            #"{"k":"r.0","t":"screen","p":{"title":"New chat"},"c":[{"k":"r.0.0","t":"disclosure"},{"k":"r.0.1","t":"composer","p":{"value":"\#(value)","focus":"new-1"},"e":["input"]}\#(more)]}"#
        }
        let (store, model, sent) = mounted(try node(view("", #",{"k":"r.0.2","t":"text"}"#)))
        let screen = try #require(model.root), box = try #require(model.node("r.0.1")), fold = try #require(model.node("r.0.0"))
        let first = box.memory.focus.take("new-1")
        #expect(first)
        model.emit("r.0.0", "toggle", ["open": true])
        store.apply(.mount(version: 1, root: try node(#"{"k":"r","t":"fragment","c":[\#(view("hi")),{"k":"r.1","t":"sheet","p":{"open":true},"c":[{"k":"r.1.0","t":"text"}]}]}"#), n: 2))
        #expect(model.root?.type == "fragment" && model.root?.children.first === screen)
        #expect(model.node("r.0.1") === box && screen.children.map(\.key) == ["r.0.0", "r.0.1"])
        #expect(box.props.string("value") == "hi", "with the tile's new values")
        let again = box.memory.focus.take("new-1")
        #expect(!again, "the caret it asked for once is not asked for again")
        #expect(fold.value("open") == true, "a fold stays open")
        #expect(model.node("r.0.2") == nil && model.count == store.tree.count)
        // closed: the view alone again
        store.apply(.mount(version: 1, root: try node(view("hi")), n: 3))
        #expect(model.root === screen && model.node("r.1") == nil && model.count == 3)
        #expect(sent.events.isEmpty)
        // another kind of thing under the same key is another node
        store.apply(.mount(version: 1, root: try node(view("hi").replacingOccurrences(of: "disclosure", with: "row")), n: 4))
        #expect(model.node("r.0.0") !== fold && model.node("r.0.0")?.type == "row" && model.node("r.0.0")?.value("open") == nil)
        #expect(model.root?.children.first === model.node("r.0.0"))
    }

    /// …and the tabs one isn't looking at keep what they held, as through a patch.
    @Test func aSheetLeavesTheOtherTabs() throws {
        func tabs(_ selected: String, _ a: String, _ b: String) -> String {
            #"{"k":"r.0","t":"tabs","p":{"selected":"\#(selected)"},"c":[{"k":"a","t":"tab","p":{"key":"a"},"c":[\#(a)]},{"k":"b","t":"tab","p":{"key":"b"},"c":[\#(b)]}]}"#
        }
        let (la, lb) = (#"{"k":"a.l","t":"list"}"#, #"{"k":"b.l","t":"list"}"#)
        let (store, model, _) = mounted(try node(tabs("a", la, "")))
        let list = try #require(model.node("a.l"))
        store.apply(.patch([.set(key: "r.0", props: ["selected": "b"]), .remove(key: "a.l"), .insert(parent: "b", index: 0, node: try node(lb))], n: 2))
        #expect(model.node("a")?.children.first === list)
        store.apply(.mount(version: 1, root: try node(#"{"k":"r","t":"fragment","c":[\#(tabs("b", "", lb)),{"k":"r.1","t":"sheet"}]}"#), n: 3))
        #expect(model.node("a")?.children.first === list, "kept behind the tab in front")
        // back to it as the sheet goes, in one tree
        store.apply(.mount(version: 1, root: try node(tabs("a", la, "")), n: 4))
        #expect(model.node("a")?.children.first === list && model.node("a.l") === list, "the same list")
        #expect(model.node("b")?.children.first?.key == "b.l", "and the other tab keeps its own")
    }

    @Test func remountAndResetRebuild() throws {
        let (store, model, _) = mounted(try node(Self.form))
        let old = try #require(model.root)
        store.apply(.mount(version: 1, root: Node(key: "r", type: "text", props: ["text": "x"]), n: 5))
        #expect(model.root !== old && model.root?.type == "text" && model.count == 1)
        store.reset()
        #expect(model.root == nil && model.count == 0)
    }

    @Test func failureIsObserved() throws {
        let (store, model, _) = mounted(try node(Self.form))
        store.apply(.patch([.remove(key: "nope")], n: 2))
        #expect(model.failure != nil)
        store.apply(.mount(version: 1, root: Node(key: "r", type: "text"), n: 3))
        #expect(model.failure == nil)
    }

    @Test func aModelCreatedAfterTheMountSeesTheTree() throws {
        let store = try XbinFixtures.store("controls", in: fixtureSet())
        let model = XbinTreeModel(store: store)
        #expect(model.count == store.tree.count && model.root?.type == "screen")
    }

    @Test func everyFixtureMountsWithKnownPrimitives() throws {
        let set = try fixtureSet()
        let names = try set.names()
        #expect(names.count >= 19)
        for name in names {
            let fixture = try set.expected(name)
            let unknown = XbinFixtures.types(fixture.root).subtracting(XbinVocabulary.primitives.keys)
            #expect(unknown.isEmpty, "\(name) uses \(unknown)")
            let model = XbinTreeModel(store: try XbinFixtures.store(name, in: set))
            #expect(model.count == fixture.root.subtreeCount, "\(name)")
        }
    }
}

@Suite struct WidgetMetricsTests {
    @Test func twoColumnsOnAPhone() {
        // A 390-point iPhone: two 177-point cards, or one 366 across,
        // 132 tall (D128's compact grid).
        #expect(XbinWidgetMetrics.cardWidth(.small, screenWidth: 390) == 177)
        #expect(XbinWidgetMetrics.cardWidth(.wide, screenWidth: 390) == 366)
        #expect(2 * XbinWidgetMetrics.cardWidth(.small, screenWidth: 390) + XbinWidgetMetrics.spacing
                == XbinWidgetMetrics.cardWidth(.wide, screenWidth: 390))
        let c = XbinWidgetMetrics.contentSize(.small, screenWidth: 390)
        #expect(c.width == 157 && c.height == 112)
        #expect(XbinWidgetMetrics.cardWidth(.small, screenWidth: 10) == 0)
    }

    @Test func largeTextGrowsTheCard() {
        // 132 at the default text size and below; xxxLarge body text is
        // 23 pt for 17: the card grows as much, and so does the widget's box.
        #expect(XbinWidgetMetrics.cardHeight(textScale: 1) == 132)
        #expect(XbinWidgetMetrics.cardHeight(textScale: 14.0 / 17) == 132)
        #expect(XbinWidgetMetrics.cardHeight(textScale: 23.0 / 17) == 179)
        #expect(XbinWidgetMetrics.contentSize(.small, screenWidth: 390, textScale: 23.0 / 17).height == 159)
    }
}

@MainActor
@Suite struct WidgetModelTests {
    @Test func aWidgetModelSendsItsEventsToTheWidget() throws {
        let store = TreeStore()
        let widget = try #require(store.widget)
        let sent = Sent()
        let model = XbinTreeModel(store: widget) { sent.calls.append($0) }
        store.apply(try BridgeMessage(parsing: #"{"op":"mount","target":"widget","v":1,"n":2,"root":{"k":"w","t":"stack","c":[{"k":"w.0","t":"text","p":{"text":"Count: 3"}},{"k":"w.1","t":"button","p":{"label":"+1"},"e":["tap"]}]}}"#))
        #expect(model.root?.key == "w" && model.node("w.0")?.props.string("text") == "Count: 3")
        #expect(model.emit("w.1", "tap"))
        #expect(sent.calls == [.event(key: "w.1", type: "tap", payload: [:], n: 2, target: .widget)])
        store.apply(.widget(.patch([.set(key: "w.0", props: ["text": "Count: 4"])], n: 3)))
        #expect(model.node("w.0")?.props.string("text") == "Count: 4")
    }
}

import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

/// Vocabulary rev 2 (D189) against its fixtures: the collapsing split,
/// toolbars by place, a row's actions per edge, submenus, the full-screen
/// and stacked sheets, scroll targets and edges, search and refresh.
@MainActor
@Suite struct NavigationRev2Tests {
    func model(_ fixture: String) throws -> (XbinTreeModel, Sent) {
        let sent = Sent()
        let m = XbinTreeModel(store: try XbinFixtures.store(fixture, in: fixtureSet())) { sent.calls.append($0) }
        return (m, sent)
    }

    @Test func aSplitWithDetailCollapsesOnCompactWidth() throws {
        let (m, sent) = try model("split-collapse")
        let split = try #require(m.root)
        #expect(SplitLayout(split, regularWidth: false) == .collapsed)
        #expect(SplitLayout(split, regularWidth: true) == .columns)
        let state = SplitState(split)
        #expect(state.detail && state.columns == .detail)
        // A rev-1 split (no detail) still stacks when compact.
        let (old, _) = try model("split")
        #expect(SplitLayout(try #require(old.root), regularWidth: false) == .stacked)
        #expect(SplitLayout(children: 2, regularWidth: true, prefer: "single", collapses: true) == .collapsed)
        #expect(SplitLayout(children: 1, regularWidth: false, prefer: nil, collapses: true) == .stacked)
        // Back reports close: the detail is closed at once (a constant report).
        #expect(m.emit(split.key, "close"))
        #expect(SplitState(split).detail == false)
        #expect(m.emit(split.key, "columns", ["value": "all"]))
        #expect(SplitState(split).columns == .all)
        #expect(sent.events.map(\.type) == ["close", "columns"])
    }

    /// The host's own items go into one ⋯ of a split's two: the list's,
    /// where it has one.
    @Test func aColumnWithAMenuTakesTheHostsItems() throws {
        let menu = #"{"k":"m","t":"menu","p":{"icon":"more"},"c":[]}"#
        let (_, m, _) = mounted(try Node(parsing: #"""
        {"k":"r","t":"split","p":{"detail":true},"c":[
          {"k":"a","t":"screen","p":{"title":"List"},"c":[{"k":"a.0","t":"toolbar","c":[\#(menu)]}]},
          {"k":"b","t":"nav","c":[{"k":"b.0","t":"screen","p":{"title":"One"},"c":[{"k":"b.1","t":"toolbar","c":[{"k":"x","t":"button","p":{"label":"Share"},"c":[]}]}]}]}]}
        """#))
        let split = try #require(m.root)
        #expect(ToolbarGroups.hasMenu(column: split.children[0]))
        #expect(!ToolbarGroups.hasMenu(column: split.children[1]))
        // (a menu in a bottom toolbar takes no host's items)
        let (old, _) = try model("old-app")
        #expect(!ToolbarGroups.hasMenu(column: try #require(old.root).children[0]))
    }

    /// A tab of the bar says the `nav` it stands on, once it is built.
    @Test func aTabSaysItsStack() throws {
        let (_, m, _) = mounted(try Node(parsing: #"""
        {"k":"r","t":"tabs","p":{"style":"bar","selected":"b"},"c":[
          {"k":"a","t":"tab","p":{"key":"a"},"c":[]},
          {"k":"b","t":"tab","p":{"key":"b"},"c":[{"k":"b.0","t":"nav","c":[{"k":"b.1","t":"screen","p":{"title":"One"}},{"k":"b.2","t":"screen","p":{"title":"Two"}}]}]},
          {"k":"c","t":"tab","p":{"key":"c"},"c":[{"k":"c.0","t":"screen","p":{"title":"Three"}}]}]}
        """#))
        let tabs = try #require(m.root)
        #expect(TabsState.isBar(tabs) && !TabsState.isBar(XbinNode(key: "t", type: "tabs")) && !TabsState.isBar(tabs.children[2]))
        #expect(TabsState.stack(TabsState(tabs).current)?.key == "b.0")
        #expect(TabsState.stack(tabs.children[0]) == nil && TabsState.stack(tabs.children[2]) == nil && TabsState.stack(nil) == nil)
    }

    /// A value the person set lives on in the store: a second model of the
    /// same runtime (another screen) starts from it.
    @Test func aReportedValueReachesTheNextModel() throws {
        let store = try XbinFixtures.store("split-collapse", in: fixtureSet())
        let m = XbinTreeModel(store: store) { _ in }
        let split = try #require(m.root)
        #expect(m.emit(split.key, "columns", ["value": "all"]))
        let again = XbinTreeModel(store: store) { _ in }
        #expect(SplitState(try #require(again.root)).columns == .all)
    }

    @Test func toolbarsGoWhereTheirPlaceSays() throws {
        let (m, _) = try model("search-toolbars")
        let layout = ScreenLayout(try #require(m.root))
        #expect(layout.leadingToolbar?.key == "r.0" && layout.toolbar?.key == "r.1" && layout.bottomToolbar?.key == "r.2")
        #expect(layout.body.map(\.type) == ["list"], "no toolbar in the body")
        // A rev-1 toolbar (no place) is the trailing one.
        let (nav, _) = try model("structure-nav")
        let screen = try #require(nav.root?.children.first)
        #expect(ScreenLayout(screen).toolbar != nil && ScreenLayout(screen).leadingToolbar == nil)
    }

    @Test func rowActionsByEdgeAndSubmenus() throws {
        let (m, _) = try model("search-toolbars")
        let row = try #require(m.node("r.3.0:i-412"))
        let a = RowActions(row)
        #expect(a.leading.map { $0.props.string("label") } == ["Mark read"])
        #expect(a.trailing.map { $0.props.string("label") } == ["Archive", "Delete"])
        #expect(a.leadingFull && a.trailingFull)
        #expect(a.trailingSwipeOrder.map { $0.props.string("label") } == ["Archive", "Delete"], "full: the first outermost")
        #expect(a.all.count == 3)
        // Rev 1 (one actions, no full): reversed, the destructive outermost.
        let (folded, _) = try model("sections-rows")
        func rows(_ n: XbinNode) -> [XbinNode] { (n.type == "row" ? [n] : []) + n.children.flatMap(rows) }
        let foldedRoot = try #require(folded.root)
        let withActions = try #require(rows(foldedRoot).first { !RowActions($0).isEmpty })
        let old = RowActions(withActions)
        #expect(!old.trailingFull && old.leading.isEmpty && old.trailingSwipeOrder.map(\.key) == old.trailing.reversed().map(\.key))
        let menu = try #require(m.node("r.0.0"))
        let kinds = MenuItems.items(menu).map { item -> String in
            switch item {
            case .button: return "button"
            case .divider: return "divider"
            case .submenu(let s): return "submenu:\(s.props.string("label") ?? "")"
            case .picker: return "picker"
            case .toggle: return "toggle"
            }
        }
        #expect(kinds == ["button", "button", "divider", "submenu:Group by"])
    }

    @Test func aFullScreenSheetWithOneStackedOverIt() throws {
        let (m, _) = try model("sheet-stack")
        let outer = SheetProps(try #require(m.node("r.1")))
        #expect(outer.isFull && outer.isOpen && !outer.isWhole)
        #expect(outer.nested.map(\.key) == ["r.1.3"])
        #expect(!outer.body.contains { $0.type == "sheet" })
        let inner = SheetProps(outer.nested[0])
        #expect(!inner.isFull && inner.detents == [.medium] && inner.nested.isEmpty)
    }

    @Test func scrollTargetsKeysAndEdges() throws {
        #expect(ScrollTarget("end#3") == .end && ScrollTarget("start") == .start && ScrollTarget("m-5#x") == .key("m-5"))
        #expect(ScrollTarget("") == nil && ScrollTarget(nil) == nil && ScrollTarget("#2") == nil)
        let (m, _) = try model("split-collapse")
        let transcript = try #require(m.node("r.1.1"))
        #expect(ScrollKeys.child(of: transcript, key: "m-33")?.key == "r.1.1.0:m-33")
        #expect(ScrollKeys.child(of: transcript, key: "r.1.1.0:m-31")?.key == "r.1.1.0:m-31")
        #expect(ScrollKeys.child(of: transcript, key: "m-3") == nil, "a suffix after the colon only")
        var e = ScrollEdges()
        #expect(e.update(start: true, end: false).map { "\($0.edge)=\($0.at)" } == ["start=true", "end=false"])
        #expect(e.update(start: true, end: false).isEmpty)
        #expect(e.update(start: false, end: true).map { "\($0.edge)=\($0.at)" } == ["start=false", "end=true"])
        let at = ScrollEdges.at(offset: 0, viewport: 800, content: 2000)
        #expect(at.start && !at.end)
        #expect(ScrollEdges.at(offset: 1190, viewport: 800, content: 2000).end)
        let short = ScrollEdges.at(offset: -400, viewport: 800, content: 300)
        #expect(short.start && short.end, "content that fits shows both ends")
    }

    @Test func searchScopesAndSuggestions() throws {
        let (m, sent) = try model("search-toolbars")
        let screen = try #require(m.root)
        let s = SearchProps(screen)
        #expect(s.scopes.map(\.label) == ["Open", "Closed", "All"] && s.scope == "open")
        #expect(s.suggestions.map(\.value) == ["deadlock", "label:billing", "author:ana"])
        #expect(s.suggestions[1].icon == "tag" && s.suggestions[0].icon == nil)
        #expect(m.emit(screen.key, "scope", ["value": "closed"]))
        #expect(SearchProps(screen).scope == "closed")
        #expect(m.emit(screen.key, "submit", ["value": "retry"]))
        #expect(Props.text(screen.value("search")) == "retry")
        #expect(sent.events.map(\.type) == ["scope", "submit"])
    }

    @Test func refreshEndsWhenTheTileSaysSo() {
        typealias R = RefreshCompletion
        // the tile sets refreshing, then clears it
        var p = R.next(.waitingForStart, refreshing: false, elapsed: .milliseconds(100))
        #expect(p == .waitingForStart)
        p = R.next(p, refreshing: true, elapsed: .milliseconds(200))
        #expect(p == .running)
        #expect(R.next(p, refreshing: true, elapsed: .seconds(30)) == .running)
        #expect(R.next(p, refreshing: false, elapsed: .seconds(31)) == .done)
        // a reload that never shows: done after the start window
        #expect(R.next(.waitingForStart, refreshing: false, elapsed: .seconds(1)) == .done)
        // never past the limit
        #expect(R.next(.running, refreshing: true, elapsed: .seconds(60)) == .done)
    }

    /// Every rev-2 prop, event, enum value and child is named by the
    /// vocabulary with `since: 2` (`enumSince`, the child rule's `since`) on a
    /// primitive at rev 2 or later — the table this renderer reports in caps;
    /// rev 3 likewise.
    @Test func everyRevisionBringsSomething() throws {
        let prims = try #require(try vocabJSON()["prims"]?.objectValue)
        for (name, p) in prims {
            var brought: Set<Int64> = [1]
            // a prop, a field of its shape, a value of its enum
            func walk(_ s: JSONValue) {
                if let r = s["since"]?.intValue { brought.insert(r) }
                for (_, r) in s["enumSince"]?.objectValue ?? [:] { if let r = r.intValue { brought.insert(r) } }
                for (_, f) in s["shape"]?.objectValue ?? [:] { walk(f) }
                if let of = s["of"] { walk(of) }
            }
            for (_, s) in p["props"]?.objectValue ?? [:] { walk(s) }
            for (_, e) in p["events"]?.objectValue ?? [:] { if let r = e["since"]?.intValue { brought.insert(r) } }
            for (_, r) in p["children"]?["since"]?.objectValue ?? [:] { if let r = r.intValue { brought.insert(r) } }
            // what the renderer claims is what the vocabulary has, and no revision is empty
            let rev = try #require(XbinVocabulary.primitives[name], "\(name) isn't drawn")
            #expect(brought == Set((1...rev).map { Int64($0) }), "\(name)")
        }
    }

    /// D208: a report beside its conversation — a halves split, columns on
    /// a regular width and collapsed on a phone; the report's canvas fills
    /// its scroll screen at the zoom the tile set, and a tapped link reaches
    /// the tile.
    @Test func aDocumentBesideItsConversation() throws {
        let (m, sent) = try model("doc-reader")
        let split = try #require(m.root)
        #expect(SplitLayout.halves(split))
        #expect(SplitLayout(split, regularWidth: true) == .columns)
        #expect(SplitLayout(split, regularWidth: false) == .collapsed)
        #expect(SplitLayout.halfWidth(1180) == 590 && SplitLayout.halfWidth(1032) == 516, "half, where both fit")
        #expect(SplitLayout.halfWidth(834) == 354, "an iPad in portrait: the document keeps 480")
        #expect(SplitLayout.halfWidth(500) == 280)
        // D213: the bar between them drags to any ratio that leaves each side 280
        #expect(SplitLayout.halvesWidths(834) == .init(min: 280, ideal: 354, max: 554))
        #expect(SplitLayout.halvesWidths(1180) == .init(min: 280, ideal: 590, max: 900))
        #expect(SplitLayout.halvesWidths(500) == .init(min: 280, ideal: 280, max: 280))
        // …and the second column the rest, dragged down to 280 too (D213)
        #expect(SplitLayout.halvesDetailWidths(834) == .init(min: 280, ideal: 480, max: 554))
        #expect(SplitLayout.halvesDetailWidths(1180) == .init(min: 280, ideal: 590, max: 900))
        #expect(SplitLayout.halvesDetailWidths(500) == .init(min: 220, ideal: 220, max: 220))
        let doc = split.children[1]
        let layout = ScreenLayout(doc)
        let island = try #require(layout.fillCanvas)
        #expect(island.type == "canvas")
        let props = CanvasProps(island)
        #expect(props.fill && props.zoom == 1.25)
        #expect(layout.bottomToolbar != nil && layout.toolbar != nil)
        // the conversation half is a chat: no canvas fills there
        #expect(ScreenLayout(split.children[0]).fillCanvas == nil)
        #expect(m.emit(island.key, "link", ["href": "q3%20summary.pdf"]))
        #expect(sent.events.map(\.type) == ["link"])
        // a canvas that doesn't fill keeps its height token
        let (hatches, _) = try model("escape-hatches")
        let fixed = try #require(hatches.root.flatMap { first("canvas", in: $0) })
        #expect(!CanvasProps(fixed).fill && CanvasProps(fixed).zoom == 1 && CanvasProps(fixed).height == 48)
    }

    @Test("a terminal alone in a scroll screen, or under a line of chips, takes it") func terminalFills() {
        func screen(_ style: String, _ body: [XbinNode]) -> ScreenLayout {
            ScreenLayout(XbinNode(key: "s", type: "screen", props: ["style": .string(style)], children: body))
        }
        let shell = XbinNode(key: "t", type: "terminal", props: ["src": "pty"]), words = XbinNode(key: "w", type: "text", props: ["text": "x"])
        let chips = XbinNode(key: "c", type: "picker", props: ["style": "chips"]), menu = XbinNode(key: "m", type: "picker", props: [:])
        let bar = XbinNode(key: "b", type: "toolbar", props: [:])
        #expect(screen("scroll", [shell]).fillTerminal === shell)
        #expect(screen("scroll", [bar, chips, shell]).fillTerminal === shell, "a toolbar is the bar's, the chips its tabs")
        #expect(screen("scroll", [words, shell]).fillTerminal == nil, "among other things: a box that shows")
        #expect(screen("scroll", [menu, shell]).fillTerminal == nil)
        #expect(screen("scroll", [shell, words]).fillTerminal == nil)
        #expect(screen("form", [shell]).fillTerminal == nil)
    }

    private func first(_ type: String, in n: XbinNode) -> XbinNode? {
        if n.type == type { return n }
        for c in n.children { if let f = first(type, in: c) { return f } }
        return nil
    }
}

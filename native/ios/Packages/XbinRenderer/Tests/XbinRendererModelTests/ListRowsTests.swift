import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

/// Rows and lists (D419): what a row with a person shows, its actions, rows
/// picked and dropped by key (hack/xb-native-lists.test.mjs has the runtime's
/// half), the changes that move, a separator's day.
@MainActor
@Suite struct ListRowsTests {
    func fixture(_ name: String) throws -> XbinTreeModel {
        mounted(try fixtureSet().expected(name).root).1
    }

    func label(_ n: XbinNode) -> String { n.props.string("label") ?? n.type }

    // MARK: a row

    @Test func aPlainRowHasNoParts() throws {
        #expect(XbinRowParts(Props(["title": "A", "subtitle": "b", "detail": "c", "detailPlace": "center", "marks": [], "chips": [], "unread": false, "badge": "3", "badgeTone": "ok"])) == nil)
        // every row of the fixtures from before is a plain one still
        for name in ["sections-rows", "folded-actions", "file-tree", "search-toolbars"] {
            let m = try fixture(name)
            func rows(_ n: XbinNode) -> [XbinNode] { (n.type == "row" ? [n] : []) + n.children.flatMap(rows) }
            let root = try #require(m.root)
            #expect(rows(root).allSatisfy { XbinRowParts($0.props) == nil }, "\(name)")
        }
    }

    @Test func aRowWithAPerson() throws {
        let p = try #require(XbinRowParts(Props([
            "title": "Ada", "avatar": ["name": "Ada Okafor", "tone": "nope"], "unread": true, "text": "Hi\nthere", "textLines": 9, "detailPlace": "title",
            "marks": [["icon": "paperclip", "label": "has a file"], ["icon": "star-fill", "tone": "warn"], ["icon": "lock"], ["icon": "pin"], ["icon": "bell-off"]],
            "chips": [["text": "Launch", "tone": "accent"], ["text": ""], ["tone": "ok"]],
        ])))
        #expect(p.avatar == .init(name: "Ada Okafor", src: "", tone: .accent))
        #expect(p.unread && p.detailOnTitle && p.isTall && p.text == "Hi\nthere" && p.textLines == 4)
        #expect(p.marks.count == 4 && p.marks[0].label == "has a file" && p.marks[1].tone == .warn)
        #expect(p.chips == [.init(text: "Launch", tone: .accent)])
        #expect(XbinRowParts(Props(["text": "x"]))?.textLines == 2)
        #expect(XbinRowParts(Props(["unread": true]))?.isTall == false)
    }

    @Test func aSwipesPlateIsReadable() throws {
        func luminance(_ hex: UInt32) -> Double {
            let (r, g, b) = XbinPalette.components(hex)
            let l = [r, g, b].map { c in c <= 0.04045 ? c / 12.92 : pow((c + 0.055) / 1.055, 2.4) }
            return 0.2126 * l[0] + 0.7152 * l[1] + 0.0722 * l[2]
        }
        for t in XbinTone.allCases {
            let ratio = (luminance(XbinPlate.ink) + 0.05) / (luminance(XbinPlate.color(t)) + 0.05)
            #expect(ratio >= 4.5, "\(t.rawValue): \(ratio)")
        }
        guard let js = ThemeParityTests.source() else { return }
        let plates = ThemeParityTests.table("PLATE", in: js)
        #expect(plates["on-plate"] == XbinPlate.ink)
        for t in XbinTone.allCases { #expect(plates["plate-\(t.rawValue)"] == XbinPlate.color(t), "render-theme.js plate-\(t.rawValue)") }
    }

    // MARK: its actions

    @Test func anInboxRowsActions() throws {
        let m = try fixture("rows-mail")
        let list = try #require(m.root?.children(of: "list").first)
        let row = try #require(XbinListRows.rows(list).first)
        let a = RowActions(row)
        #expect(a.press && !a.showsButton && a.swipesMenu)
        #expect(a.leading.map(label) == ["Read"] && a.trailing.map(label) == ["Archive", "Snooze", "Flag"], "a menu swipes, `place` keeps Junk and Delete out")
        #expect(a.trailingSwipeOrder.map(label) == ["Archive", "Flag", "Snooze"])
        #expect(kinds(a.menu) == ["Read", "—", "Archive", "Snooze ▸", "—", "Junk", "Delete"], "Flag only swipes")
        #expect(a.spoken(swipes: false).map(\.name) == ["Read", "Archive", "Snooze: This evening", "Snooze: Tomorrow", "Snooze: Next week", "Junk", "Delete", "Flag"])
        #expect(a.spoken(swipes: true).map(\.name) == ["Snooze: This evening", "Snooze: Tomorrow", "Snooze: Next week", "Junk", "Delete"], "the system reads the swipes' buttons")
        let snooze = try #require(a.trailing.first { $0.type == "menu" })
        #expect(MenuChoices.of(snooze).map(\.label) == ["This evening", "Tomorrow", "Next week"])
    }

    func kinds(_ items: [MenuItems.Item]) -> [String] {
        items.map { if case .button(let b) = $0 { return label(b) }; if case .submenu(let s) = $0 { return label(s) + " ▸" }; return "—" }
    }

    @Test func actionsFromBeforeAreUnchanged() throws {
        let row = XbinNode(key: "r", type: "row", children: [
            XbinNode(key: "r.0", type: "actions", props: ["edge": "leading"], children: [button("Pin")]),
            XbinNode(key: "r.1", type: "actions", children: [button("Mute"), button("Delete")]),
        ])
        let a = RowActions(row)
        #expect(a.showsButton && !a.press && !a.swipesMenu)
        #expect(kinds(a.menu) == ["Pin", "Mute", "Delete"], "no line the tile didn't draw")
        #expect(a.all.map(label) == ["Pin", "Mute", "Delete"])
        #expect(RowActions(XbinNode(key: "x", type: "row")).isEmpty)
    }

    func button(_ label: String, _ props: [String: JSONValue] = [:]) -> XbinNode {
        XbinNode(key: "b-\(label)", type: "button", props: ["label": .string(label)].merging(props) { $1 }, events: ["tap"])
    }

    @Test func choicesOfAMenuInAMenu() {
        let later = XbinNode(key: "l", type: "menu", props: ["label": "Later"], children: [button("Monday"), XbinNode(key: "d", type: "divider"), button("Friday")])
        let menu = XbinNode(key: "m", type: "menu", props: ["label": "Snooze"], children: [button("Tonight"), later])
        #expect(MenuChoices.of(menu).map(\.label) == ["Tonight", "Later: Monday", "Later: Friday"])
        // only dividers, or one at an end, draw no line
        let a = RowActions([XbinNode(key: "a", type: "actions", children: [XbinNode(key: "1", type: "divider"), button("One", ["place": "swipe"]), XbinNode(key: "2", type: "divider"), button("Two"), XbinNode(key: "3", type: "divider")])])
        #expect(kinds(a.menu) == ["Two"])
    }

    // MARK: picking

    @Test func pickedRowsByKey() throws {
        let m = try fixture("rows-select")
        let list = try #require(m.root?.children(of: "list").first)
        #expect(XbinListRows.offersPicking(list) && XbinListRows.isPicking(list))
        #expect(XbinListRows.picked(list) == ["r.1.0:db:copy", "gone"])
        #expect(XbinListRows.keys(list, picking: ["r.1.0:dns", "r.1.0:mail/all"]) == ["r.1.0:mail/all", "r.1.0:dns", "gone"], "the list's order; what has no row stays picked")
        let plain = XbinNode(key: "l", type: "list", props: ["style": "plain"], events: ["more", "edge"])
        #expect(!XbinListRows.offersPicking(plain) && !XbinListRows.isPicking(plain))
        #expect(XbinListRows.offersPicking(XbinNode(key: "l", type: "list", events: ["select"])))
    }

    @Test func pickingIsReported() throws {
        let (_, m, sent) = mounted(try node(#"{"k":"l","t":"list","p":{"selecting":false,"selected":[]},"e":["select","selecting"],"c":[{"k":"l.0:a:b","t":"row"},{"k":"l.1","t":"section","c":[{"k":"l.1.0:c.d","t":"row"}]}]}"#))
        let list = try #require(m.root)
        #expect(XbinListRows.rows(list).map(\.key) == ["l.0:a:b", "l.1.0:c.d"], "a section's rows count too")
        m.emit(list.key, "selecting", ["value": true])
        m.emit(list.key, "select", ["keys": .array(XbinListRows.keys(list, picking: ["l.1.0:c.d"]).map(JSONValue.string))])
        #expect(XbinListRows.isPicking(list) && XbinListRows.picked(list) == ["l.1.0:c.d"])
        #expect(sent.events.map(\.type) == ["selecting", "select"])
        #expect(sent.events[1].payload == ["keys": ["l.1.0:c.d"]])
    }

    // MARK: dropping

    func rows(_ spec: String) -> [XbinNode] { spec.map { XbinNode(key: String($0), type: $0 == "|" ? "separator" : "row") } }

    @Test func whatADropSays() {
        // (the cases of xb-native-lists.test.mjs `dropBefore`)
        let c = rows("a|bc")
        #expect(XbinListRows.drop(c, from: 3, to: 0) == .init(key: "c", before: "a"))
        #expect(XbinListRows.drop(c, from: 3, to: 1) == .init(key: "c", before: "b"), "over a separator: before the row after it")
        #expect(XbinListRows.drop(c, from: 0, to: 4) == .init(key: "a", before: nil))
        #expect(XbinListRows.drop(c, from: 0, to: 1) == nil)
        #expect(XbinListRows.drop(c, from: 0, to: 2) == nil)
        #expect(XbinListRows.drop(c, from: 3, to: 4) == nil)
        #expect(XbinListRows.drop(c, from: 1, to: 0) == nil, "a separator is no row")
        #expect(XbinListRows.drop(c, from: 9, to: 0) == nil)
    }

    @Test func moveUpAndDown() {
        let c = rows("a|bc")
        #expect(XbinListRows.step(c, c[0], up: true) == nil)
        #expect(XbinListRows.step(c, c[2], up: true) == .init(key: "b", before: "a"))
        #expect(XbinListRows.step(c, c[0], up: false) == .init(key: "a", before: "c"))
        #expect(XbinListRows.step(c, c[2], up: false) == .init(key: "b", before: nil))
        #expect(XbinListRows.step(c, c[3], up: false) == nil)
    }

    @Test func aDroppedRowStaysUntilTheTileSays() throws {
        let (store, m, sent) = mounted(try node(#"{"k":"l","t":"list","p":{"reorder":true},"e":["move"],"c":[{"k":"a","t":"row"},{"k":"b","t":"row"},{"k":"c","t":"row"},{"k":"s","t":"section","c":[{"k":"x","t":"row"},{"k":"y","t":"row"}]}]}"#), n: 4)
        let list = try #require(m.root)
        m.move(.init(key: "a", before: "c"), in: list)
        #expect(list.children.map(\.key) == ["b", "a", "c", "s"])
        #expect(store.tree["l"]?.children == ["b", "a", "c", "s"], "the store's tree too: another view of it starts from there")
        #expect(sent.events.map(\.payload) == [["key": "a", "before": "c"]] && sent.events[0].n == 4)
        m.move(.init(key: "x", before: nil), in: list)
        #expect(list.children[3].children.map(\.key) == ["y", "x"])
        #expect(sent.events[1].payload == ["key": "x", "before": .null])
        #expect(list.motion == 0 && list.children[3].motion == 0, "the list moved them itself")
        // the runtime's shadow has the order too: a tile that keeps its own puts the row back with a move
        store.apply(.patch([.move(key: "a", parent: "l", index: 0)], n: 5))
        #expect(list.children.map(\.key) == ["a", "b", "c", "s"])
        // into another group, before itself, a row that isn't there: nothing
        m.move(.init(key: "a", before: "x"), in: list)
        m.move(.init(key: "a", before: "a"), in: list)
        m.move(.init(key: "zz", before: nil), in: list)
        #expect(list.children.map(\.key) == ["a", "b", "c", "s"] && sent.events.count == 2)
        // a tile that isn't listening: the rows stay (the runtime would never hear of the new order)
        let deaf = XbinNode(key: "l", type: "list", props: ["reorder": true])
        #expect(!XbinListRows.canReorder(deaf) && XbinListRows.canReorder(list))
        #expect(!XbinListRows.canReorder(list, XbinNode(key: "s", type: "section", props: ["reorder": false])) && XbinListRows.canReorder(list, XbinNode(key: "s", type: "section", props: [:])))
        m.move(.init(key: "a", before: nil), in: deaf)
        #expect(list.children.map(\.key) == ["a", "b", "c", "s"])
    }

    // MARK: what moves

    @Test func onlyAChangeOfRowsThatWereThereMoves() {
        var m = ListMotion()
        var at = 0.0
        func moves(_ old: String, _ new: String) -> Bool { at += 1; return m.animates(from: old.map(String.init), to: new.map(String.init), at: at) }
        let got = [moves("", "ab"), moves("ab", "nab"), moves("nab", "ab"), moves("ab", "xy"), moves("x", ""), moves("abcd", "")]
        // the first rows; one comes; one goes; another list altogether; the last one leaves; a list is cleared
        #expect(got == [false, true, true, false, true, false])
    }

    @Test func aStreamOfRowsDoesNotMove() {
        var m = ListMotion()
        var rows = ["0"]
        var moved = 0
        for i in 1...20 {
            let more = rows + ["\(i)"]
            if m.animates(from: rows, to: more, at: Double(i) * 0.1) { moved += 1 }
            rows = more
        }
        #expect(moved == 1, "the first of a stream, none while it runs")
        let after = m.animates(from: rows, to: Array(rows.dropLast()), at: 10)
        #expect(after, "…and again once it is over")
    }

    @Test func aPatchCountsTheMotionOfItsList() throws {
        let (store, m, _) = mounted(try node(#"{"k":"r","t":"screen","p":{"style":"list"},"c":[{"k":"l","t":"list","c":[{"k":"a","t":"row"},{"k":"s","t":"section","c":[{"k":"x","t":"row"}]}]}]}"#))
        var now = 100.0
        m.clock = { now }
        let screen = try #require(m.root), list = screen.children[0]
        #expect(ListMotion.tick(screen.children) == 0)
        store.apply(.patch([.insert(parent: "l", index: 0, node: try node(#"{"k":"n","t":"row"}"#))], n: 2))
        #expect(ListMotion.tick([list]) == 1)
        now = 101
        store.apply(.patch([.remove(key: "x"), .insert(parent: "s", index: 0, node: try node(#"{"k":"y","t":"row"}"#))], n: 3))
        #expect(ListMotion.tick([list]) == 1, "the section's rows are others")
        now = 102
        store.apply(.patch([.insert(parent: "s", index: 1, node: try node(#"{"k":"z","t":"row"}"#)), .set(key: "a", props: ["title": "A"])], n: 4))
        #expect(ListMotion.tick([list]) == 2)
        now = 103
        store.apply(.patch([.set(key: "a", props: ["title": "B"])], n: 5))
        #expect(ListMotion.tick([list]) == 2, "no row came or went")
    }

    // MARK: a separator's day

    @Test func dayVectors() throws {
        let url = try fixtureSet().root.deletingLastPathComponent().appendingPathComponent("spec/kit-vectors.json")
        let v = try JSONValue(parsing: Data(contentsOf: url))
        let cases = try #require(v["day"]?.arrayValue)
        #expect(cases.count >= 14)
        for x in cases {
            let tz = try #require(TimeZone(identifier: x["tz"]?.stringValue ?? ""))
            let now = try #require(XbinKit.date(x["now"]))
            #expect(XbinKit.dayText(x["at"], now: now, locale: Locale(identifier: "en_US"), timeZone: tz) == x["text"]?.stringValue, "\(x)")
            if let next = XbinKit.date(x["next"]) { #expect(XbinKit.nextDay(after: now, timeZone: tz) == next, "midnight after \(x)") }
        }
        #expect(XbinKit.dayText("nothing", now: Date(), locale: Locale(identifier: "en_US")) == nil)
        #expect(XbinKit.dayText(nil, now: Date(), locale: Locale(identifier: "en_US")) == nil)
    }
}

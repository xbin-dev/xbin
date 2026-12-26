import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

// Screens, menus and pickers (D419): the rules held to
// native/spec/controls-vectors.json, as web/xb/controls-model.js answers
// them, and what the views read off a node.
@Suite struct ControlsModelTests {
    private func spec(_ name: String) throws -> JSONValue {
        let url = try fixtureSet().root.deletingLastPathComponent().appendingPathComponent("spec/\(name)")
        return try JSONValue(parsing: Data(contentsOf: url))
    }

    private func strings(_ v: JSONValue?) -> [String] { (v?.arrayValue ?? []).compactMap(\.stringValue) }

    @Test func shortcuts() throws {
        for x in try #require(try spec("controls-vectors.json")["shortcuts"]?.arrayValue) {
            let keys = try #require(x["keys"]?.stringValue)
            do {
                let k = try KeyShortcut(parsing: keys)
                #expect(k.id == x["id"]?.stringValue && k.words == x["words"]?.stringValue, "\(x.jsonString): \(k.id) \(k.words)")
            } catch {
                #expect(error.description == x["error"]?.stringValue, "\(keys): \(error)")
            }
        }
        #expect(KeyShortcut(Props(["shortcut": "cmd+r"]))?.id == "cmd+r")
        #expect(KeyShortcut(Props(["shortcut": "cmd+h"])) == nil && KeyShortcut(Props([:])) == nil)
    }

    /// Two buttons with the same keys: the first in the tree has them; a
    /// sheet in front takes all the keys there are.
    @Test @MainActor func whoHasTheKeys() throws {
        let b = { (k: String) in XbinNode(key: k, type: "button") }
        let root = XbinNode(key: "r", type: "screen", children: [XbinNode(key: "s", type: "section", children: [b("1"), b("2")]), b("3")])
        let r = try KeyShortcut(parsing: "cmd+r"), d = try KeyShortcut(parsing: "cmd+d")
        let keys = ShortcutKeys()
        keys.show("3", r, layer: 0)
        #expect(keys.has("3", in: root) && !keys.has("2", in: root))
        keys.show("2", r, layer: 0)
        keys.show("1", d, layer: 0)
        #expect(keys.has("2", in: root) && !keys.has("3", in: root) && keys.has("1", in: root))
        keys.hide("2") // it scrolled away
        #expect(keys.has("3", in: root))
        keys.raise(1)
        keys.show("9", r, layer: 1)
        #expect(!keys.has("3", in: root) && !keys.has("1", in: root) && keys.has("9", in: root))
        keys.raise(2) // a sheet over the sheet
        #expect(!keys.has("9", in: root))
        keys.lower(2)
        keys.lower(1)
        keys.hide("9")
        #expect(keys.front == 0 && keys.has("3", in: root))
    }

    @Test func focusTokens() throws {
        for x in try #require(try spec("controls-vectors.json")["focus"]?.arrayValue) {
            var token = FocusToken()
            let fires = (x["values"]?.arrayValue ?? []).map { token.take($0.stringValue) }
            #expect(fires == (x["fires"]?.arrayValue ?? []).map { $0.boolValue ?? false }, "\(x.jsonString)")
        }
    }

    @Test func pickerOptions() throws {
        let v = try spec("controls-vectors.json")
        let options = PickerOption.list(Props(["options": v["options"] ?? .null]))
        #expect(options.count == 5 && options[1].detail == "ada@example.com" && options[4].label == "7")
        let sections = PickerOptions.sections(options)
        #expect(sections.map(\.title) == (v["sections"]?.arrayValue ?? []).compactMap { $0["title"]?.stringValue })
        #expect(sections.map { JSONValue.array($0.options.map(\.value)) } == (v["sections"]?.arrayValue ?? []).compactMap { $0["values"] })
        for x in try #require(v["filter"]?.arrayValue) {
            let hits = PickerOptions.filter(options, x["query"]?.stringValue ?? "").map(\.value)
            #expect(.array(hits) == x["values"], "\(x.jsonString)")
        }
        for x in try #require(v["toggle"]?.arrayValue) {
            let next = PickerOptions.toggle(x["values"]?.arrayValue ?? [], try #require(x["value"]), in: options)
            #expect(.array(next) == x["next"], "\(x.jsonString)")
        }
        for x in try #require(v["chosen"]?.arrayValue) {
            #expect(PickerOptions.words(options, x["values"]?.arrayValue ?? []) == x["words"]?.stringValue, "\(x.jsonString)")
        }
    }

    @Test @MainActor func pickerState() {
        let options: JSONValue = [["value": "a", "label": "A"], ["value": "b", "label": "B", "badge": "12"]]
        let one = XbinNode(key: "p", type: "picker", props: ["style": "chips", "value": "a", "options": options])
        let s = PickerState(one)
        #expect(s.style == .chips && !s.multiple && s.isOn(s.options[0]) && s.words == "A" && s.options[1].badge == "12")
        #expect(s.tap(s.options[0]) == nil && s.tap(s.options[1])?.type == "change" && s.tap(s.options[1])?.payload == ["value": "b"])
        let many = XbinNode(key: "p", type: "picker", props: ["style": "sheet", "multiple": true, "values": ["b"], "options": options])
        let m = PickerState(many)
        #expect(m.multiple && m.isRich && m.words == "B")
        #expect(m.tap(m.options[0])?.type == "select" && m.tap(m.options[0])?.payload == ["values": ["a", "b"]])
        #expect(m.tap(m.options[1])?.payload == ["values": []])
        // a menu picker holds one, wherever it stands but inside a menu
        let menu = XbinNode(key: "p", type: "picker", props: ["multiple": true, "values": ["b"], "value": "a", "options": options])
        #expect(!PickerState(menu).multiple && PickerState(menu).words == "A" && PickerState(menu, inMenu: true).multiple)
        #expect(!PickerState(XbinNode(key: "p", type: "picker", props: ["style": "inline", "options": options])).isRich)
    }

    @Test @MainActor func pagers() throws {
        let v = try spec("controls-vectors.json")
        for x in try #require(v["tileKeys"]?.arrayValue) {
            #expect(WireKey.tileKey(parent: x["parent"]!.stringValue!, child: x["child"]!.stringValue!) == x["key"]?.stringValue, "\(x.jsonString)")
        }
        for x in try #require(v["pagers"]?.arrayValue) {
            #expect(Pager.index(strings(x["keys"]), selected: x["selected"]?.stringValue) == x["index"]?.intValue.map(Int.init), "\(x.jsonString)")
        }
        for x in try #require(v["marks"]?.arrayValue) {
            let marks = Pager.marks(count: Int(x["count"]!.intValue!), dots: x["dots"]?.boolValue)
            #expect(marks.rawValue == x["marks"]?.stringValue, "\(x.jsonString)")
        }
        #expect((0..<200).filter { Pager.isBuilt($0, front: 100) } == [99, 100, 101] && Pager.words(1, of: 5) == "2 of 5")

        // where it stands: three weeks side by side, the second in front; cards, a part of the next in sight, the last ones at the end
        #expect(Pager.page(at: 0, width: 402, content: 1206, count: 3) == 0 && Pager.page(at: 402, width: 402, content: 1206, count: 3) == 1
            && Pager.page(at: 804, width: 402, content: 1206, count: 3) == 2 && Pager.page(at: 900, width: 402, content: 1206, count: 3) == 2)
        #expect((0..<3).map { Pager.page(at: Double($0) * 340 - 16, width: 390, content: 1010, count: 3, gap: Pager.gap) } == [0, 1, 2])
        #expect(Pager.page(at: 0, width: 402, content: 0, count: 3) == nil && Pager.page(at: 0, width: 0, content: 0, count: 0) == nil)

        let pages = (0..<3).map { XbinNode(key: "r.0.0:d\($0)", type: "stack") }
        let pager = XbinNode(key: "r.0", type: "pager", props: ["selected": "d1", "style": "cards", "height": "m"], children: pages)
        let s = PagerState(pager)
        #expect(s.front == 1 && s.marks == .dots && s.cards && s.height == 160)
        #expect(PagerState.change(pager, to: pages[2]) == ["key": "d2"])
        #expect(Pager.pageWidth(390, cards: false, margin: 16) == 390 && Pager.pageWidth(390, cards: true, margin: 16) == 330)
        #expect(PagerState.scrollsItself(XbinNode(key: "c", type: "canvas", props: ["fill": true]))
            && !PagerState.scrollsItself(XbinNode(key: "c", type: "canvas")) && PagerState.fillsBox(XbinNode(key: "i", type: "image")))
    }

    @Test func timers() throws {
        for x in try #require(try spec("kit-vectors.json")["timer"]?.arrayValue) {
            let now = Date(timeIntervalSince1970: Double(x["now"]!.intValue!) / 1000)
            let at = XbinKit.date(x["at"])
            #expect((at.map { XbinKit.timerText($0, now: now) } ?? "") == x["text"]?.stringValue, "\(x.jsonString)")
            #expect((at.map { XbinKit.timerWords($0, now: now) } ?? "") == x["words"]?.stringValue, "\(x.jsonString)")
        }
        // the words change at the ticks, and only there
        let at = Date(timeIntervalSince1970: 1_790_000_300)
        for ms in [0, 1, 400, 999, 1000, 299_600, 300_000, 300_001, 301_250] {
            let now = Date(timeIntervalSince1970: 1_790_000_000 + Double(ms) / 1000)
            let tick = XbinKit.timerTick(at, now: now)
            #expect(tick <= now && now.timeIntervalSince(tick) < 1.000001)
            #expect(XbinKit.timerText(at, now: tick) == XbinKit.timerText(at, now: now), "\(ms)")
        }
    }

    @Test @MainActor func screenBodies() {
        let chips = { XbinNode(key: "c", type: "picker", props: ["style": "chips"]) }
        let list = XbinNode(key: "l", type: "list")
        let layout = { (style: String, kids: [XbinNode]) in ScreenLayout(XbinNode(key: "s", type: "screen", props: ["style": .string(style)], children: kids)) }
        #expect(layout("scroll", [list]).soleList === list && layout("scroll", [list]).leadChips == nil)
        // nothing but what says so: in the middle; beside anything else, or pulled to refresh, at the head
        let empty = XbinNode(key: "e", type: "empty")
        func sole(_ style: String, _ kids: [XbinNode], _ more: [String: JSONValue] = [:]) -> XbinNode? {
            ScreenLayout.soleEmpty(XbinNode(key: "s", type: "screen", props: ["style": .string(style)].merging(more) { $1 }, children: kids))
        }
        #expect(sole("scroll", [empty]) === empty && sole("scroll", [empty, XbinNode(key: "t", type: "toolbar")]) === empty)
        #expect(sole("scroll", [empty, list]) == nil && sole("list", [empty]) == nil && sole("scroll", [empty], ["refreshable": true]) == nil)
        #expect(layout("scroll", [chips(), list]).soleList === list && layout("scroll", [chips(), list]).leadChips != nil)
        #expect(layout("list", [chips(), list]).soleList == nil && layout("list", [chips(), list]).leadChips != nil)
        #expect(layout("scroll", [XbinNode(key: "p", type: "picker"), list]).soleList == nil)
        let pager = XbinNode(key: "p", type: "pager")
        #expect(layout("scroll", [pager]).fillPager === pager && layout("list", [pager]).fillPager == nil)
        #expect(layout("scroll", [pager, list]).fillPager == nil)
        #expect(layout("scroll", [chips(), pager]).fillPager === pager && layout("scroll", [chips(), pager]).soleList == nil)
        #expect(layout("scroll", [XbinNode(key: "n", type: "notice"), pager]).fillPager == nil)
        #expect(layout("scroll", [XbinNode(key: "p", type: "pager", props: ["height": "l"])]).fillPager == nil)

        // rows fade out under a bottom bar of buttons alone
        let bar = { (types: [String], place: String) in
            XbinNode(key: "b", type: "toolbar", props: ["place": .string(place)], children: types.map { XbinNode(key: $0, type: $0) })
        }
        let buttons = bar(["button", "menu"], "bottom")
        #expect(layout("list", [list, buttons]).fadesUnderBar && layout("scroll", [list, buttons]).fadesUnderBar)
        #expect(!layout("list", [list]).fadesUnderBar && !layout("list", [list, bar(["button"], "trailing")]).fadesUnderBar)
        #expect(!layout("list", [list, bar([], "bottom")]).fadesUnderBar, "nothing in it")
        #expect(!layout("list", [list, bar(["button", "text"], "bottom")]).fadesUnderBar, "with words: the system's own")
        #expect(!layout("scroll", [pager, buttons]).fadesUnderBar)
        #expect(!layout("scroll", [XbinNode(key: "t", type: "transcript"), buttons]).fadesUnderBar)
        #expect(!layout("list", [list, XbinNode(key: "k", type: "composer"), buttons]).fadesUnderBar)
    }

    @Test @MainActor func sheetHoldAndFit() {
        let s = SheetProps(XbinNode(key: "s", type: "sheet", props: ["detents": ["fit", "large"], "hold": true]))
        #expect(s.fits && s.holds && s.closing == "attempt" && s.detents == [.fit, .large])
        let plain = SheetProps(XbinNode(key: "s", type: "sheet"))
        #expect(!plain.fits && !plain.holds && plain.closing == "dismiss" && plain.detents == [.large])
        #expect(!SheetProps(XbinNode(key: "s", type: "sheet", props: ["detents": ["fit", "full"]])).fits)
        let row = { (k: String) in XbinNode(key: k, type: "row") }
        let runs = FittedRuns.runs([XbinNode(key: "t", type: "text"), row("1"), row("2"), XbinNode(key: "b", type: "button"), row("3")])
        #expect(runs.map { $0.map(\.key) } == [["t"], ["1", "2"], ["b"], ["3"]])
    }

    @Test @MainActor func toolbarsWithWords() {
        let b = { (k: String) in XbinNode(key: k, type: "button") }
        let words = XbinNode(key: "t", type: "text", props: ["text": "Updated just now"])
        let bar = BottomToolbar(XbinNode(key: "b", type: "toolbar", children: [b("1"), words, b("2"), b("3")]))
        #expect(bar.before.map(\.key) == ["1"] && bar.words === words && bar.after.map(\.key) == ["2", "3"])
        let none = BottomToolbar(XbinNode(key: "b", type: "toolbar", children: [b("1"), b("2")]))
        #expect(none.before.count == 2 && none.words == nil && none.after.isEmpty)

        // the host's items go into a ⋯, never into a Send that opens on a long press
        let send = XbinNode(key: "s", type: "menu", events: ["tap"])
        let more = XbinNode(key: "m", type: "menu")
        let groups = ToolbarGroups(XbinNode(key: "b", type: "toolbar", children: [words, send, more]))
        #expect(groups.status.map(\.key) == ["t"] && groups.actions.count == 2 && groups.menu === more)
        #expect(ToolbarGroups(XbinNode(key: "b", type: "toolbar", children: [send])).menu == nil)
        // …nor into one that says what it is for: New, Versions
        let plus = XbinNode(key: "n", type: "menu", props: ["icon": "plus", "style": "filled"])
        let versions = XbinNode(key: "v", type: "menu", props: ["icon": "history"])
        let dots = XbinNode(key: "d", type: "menu", props: ["icon": "ellipsis"])
        #expect(ToolbarGroups(XbinNode(key: "b", type: "toolbar", children: [plus, versions])).menu == nil)
        #expect(ToolbarGroups(XbinNode(key: "b", type: "toolbar", children: [plus, versions, dots])).menu === dots)
        // the one that stands out, apart from the rest
        #expect(groups.prominent == nil && groups.others.count == 2)
        let filled = XbinNode(key: "f", type: "button", props: ["style": "filled"])
        let stands = ToolbarGroups(XbinNode(key: "b", type: "toolbar", children: [filled, b("1")]))
        #expect(stands.prominent === filled && stands.others.map(\.key) == ["1"])
    }

    @Test @MainActor func menuItemsAndActions() {
        let sort = XbinNode(key: "p", type: "picker", props: ["label": "Sort by", "value": "date", "options": [
            ["value": "date", "label": "Date"], ["value": "from", "label": "Sender"]]])
        let threads = XbinNode(key: "t", type: "toggle", props: ["label": "Threads", "value": true])
        let later = XbinNode(key: "l", type: "menu", props: ["label": "Send later"], children: [
            XbinNode(key: "l1", type: "button", props: ["label": "Tomorrow"]),
            XbinNode(key: "l2", type: "button", props: ["label": "Monday", "disabled": true])])
        let menu = XbinNode(key: "m", type: "menu", children: [
            XbinNode(key: "b", type: "button", props: ["label": "Schedule"]), XbinNode(key: "d", type: "divider"), later, sort, threads])
        var kinds: [String] = []
        for i in MenuItems.items(menu) {
            switch i {
            case .button: kinds.append("button")
            case .divider: kinds.append("divider")
            case .submenu: kinds.append("submenu")
            case .picker: kinds.append("picker")
            case .toggle: kinds.append("toggle")
            }
        }
        #expect(kinds == ["button", "divider", "submenu", "picker", "toggle"])
        #expect(MenuItems.actions(menu).map(\.name) == ["Schedule", "Sort by, Sender", "Threads, on", "Send later, Tomorrow"])
    }

    @Test @MainActor func searchTokens() {
        let n = XbinNode(key: "s", type: "screen", props: ["search": "", "searchPlaceholder": "Search mail", "searchFocus": "f1",
            "searchTokens": [["id": "from", "label": "from Ada", "icon": "person"], ["id": "files", "label": "Has files"]]])
        let p = SearchProps(n)
        #expect(p.placeholder == "Search mail" && p.focus == "f1" && p.tokens.map(\.id) == ["from", "files"] && p.tokens[0].icon == "person")
        var t = SearchTokens()
        #expect(t.shown(p.tokens) == p.tokens)
        #expect(t.removed(from: p.tokens, left: [p.tokens[0]]) == ["files"])
        #expect(t.removed(from: p.tokens, left: [p.tokens[0]]) == [] && t.shown(p.tokens).map(\.id) == ["from"])
        // the tile took it out, and later put it back: shown again
        let now = [p.tokens[0]]
        #expect(t.shown(now) == now)
        #expect(t.removed(from: now, left: []) == ["from"] && t.shown(p.tokens) == p.tokens)
    }

    /// The field leaves a bottom toolbar that has no room for it: beside words, or where filters may stand in it.
    @Test @MainActor func whereTheSearchStands() {
        let b = { (k: String) in XbinNode(key: k, type: "button") }
        let words = XbinNode(key: "t", type: "text", props: ["text": "Updated just now"])
        let bar = { (items: [XbinNode]) in XbinNode(key: "b", type: "toolbar", props: ["place": "bottom"], children: items) }
        let plain = XbinNode(key: "s", type: "screen", props: ["search": ""])
        let filters = { (t: JSONValue) in XbinNode(key: "s", type: "screen", props: ["search": "", "searchTokens": t]) }
        let ada: JSONValue = [["id": "from", "label": "from Ada", "icon": "person"]]
        // as before: buttons alone, and a tile that knows no tokens; no bottom toolbar
        #expect(SearchPlace(plain, bottom: bar([b("1"), b("2"), b("3")])) == .bar)
        #expect(SearchPlace(filters(ada), bottom: nil) == .bar && SearchPlace(filters(ada), bottom: bar([])) == .bar)
        #expect(SearchPlace(plain, bottom: nil, docked: true) == .title(always: false), "a composer at the foot: not under it")
        #expect(SearchPlace(plain, bottom: bar([b("1"), words, b("2")])) == .title(always: false))
        // the same place before the first token, with one and after the last
        #expect(SearchPlace(filters([]), bottom: bar([b("1"), b("2")])) == .title(always: false))
        #expect(SearchPlace(filters(ada), bottom: bar([b("1"), b("2")])) == .title(always: true))
    }
}

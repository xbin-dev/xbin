import Foundation
import Testing
@testable import XbinCore

// The app's own screens (D348): how the app reads mobile screens and what
// it writes into the layout pref — every write held to the rules of
// docs/protocol/workspace.md §Mobile screens, on the layouts
// hack/mobile-screens.test.mjs and internal/obs's legacy fixture use
// (Resources/mobile-screens/README.md); the goldens are then loaded into a
// v0.3.79 shell by hack/mobile-screens-app.test.mjs.

@Suite struct MobileLayoutTests {
    static let dir = "native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/mobile-screens/"

    static func input(_ name: String) throws -> JSONValue {
        try JSONValue(parsing: Data(contentsOf: repoFile(dir + name)))
    }

    /// What a v0.3.79 shell's save keeps at the top level (bx-shell.js
    /// `_saveNow`), and the other keys it reads.
    static let oldShellKeys: Set<String> = ["screens", "active", "side", "tabOrder", "hiddenOrg", "recent", "drafts"]

    /// The rules a written layout keeps (docs/protocol/workspace.md §Mobile
    /// screens), whatever came in.
    static func checkRules(_ out: JSONValue, from input: JSONValue?, touched: Set<String>, _ what: String) {
        let screens = out["screens"]?.arrayValue ?? []
        let mobile = screens.filter { $0["mode"]?.stringValue == "mobile" }
        let web = screens.filter { $0["mode"]?.stringValue != "mobile" }
        // never a layout of mobile screens alone
        #expect(!web.isEmpty || mobile.isEmpty, "\(what): a layout of mobile screens alone")
        for s in mobile {
            #expect(s["parked"]?.boolValue == true, "\(what): \(s["id"]?.stringValue ?? "") not parked")
            #expect(s["id"]?.stringValue != out["active"]?.stringValue, "\(what): a mobile screen active")
            for t in s["tiles"]?.arrayValue ?? [] where touched.contains(s["id"]?.stringValue ?? "") {
                for k in ["x", "y", "w", "h"] { #expect(t[k]?.doubleValue != nil, "\(what): \(k) not canvas-valid") }
                #expect(t["mobile"]?["i"]?.intValue != nil, "\(what): a written card without its place")
            }
            if let icon = s["icon"] { #expect(ScreenIcon.valid(icon.stringValue) != nil, "\(what): an icon that isn't one emoji") }
        }
        // nothing of D348 at the top level: only keys that were there, or the shell's own
        let before = Set(input?.objectValue?.keys.map { $0 } ?? [])
        for k in (out.objectValue ?? [:]).keys { #expect(before.contains(k) || oldShellKeys.contains(k), "\(what): new top-level key \(k)") }
        // filed as #mobile:, never #screen:
        let mobileIDs = Set(mobile.compactMap { $0["id"]?.stringValue })
        for f in out["side"]?["folders"]?.arrayValue ?? [] {
            for it in f["items"]?.arrayValue ?? [] {
                if let s = it.stringValue, s.hasPrefix("#screen:") { #expect(!mobileIDs.contains(String(s.dropFirst(8))), "\(what): filed as #screen:") }
            }
        }
    }

    /// Every field of every screen the write didn't touch stays as it was.
    static func untouched(_ out: JSONValue, _ input: JSONValue, except: Set<String>, _ what: String) {
        for s in input["screens"]?.arrayValue ?? [] {
            guard let id = s["id"]?.stringValue, !except.contains(id) else { continue }
            #expect(out["screens"]?.arrayValue?.first { $0["id"]?.stringValue == id } == s, "\(what): \(id) changed")
        }
        for k in ["side", "drafts", "tabOrder", "recent", "hiddenOrg", "mobileFolders"] where input[k] != nil && k != "side" {
            #expect(out[k] == input[k], "\(what): \(k) changed")
        }
    }

    static let seed: JSONValue = [["path": "apps/welcome", "x": 0, "y": 0, "w": 576, "h": 384]]

    /// Each case: its input, what the app writes, the golden it must equal.
    static func cases() throws -> [(name: String, input: JSONValue?, out: JSONValue, touched: Set<String>)] {
        let shell = try input("input-shell-test.json")
        let old = try input("input-old-save.json")
        var out: [(String, JSONValue?, JSONValue, Set<String>)] = []
        let two = [MobileCard(path: "apps/welcome", size: CardSpan(span: 2, rows: 3)),
                   MobileCard(path: "apps/counter", size: CardSpan(span: 4, rows: nil))]
        // New screen, in an empty layout: the web Home is seeded first.
        out.append(("out-new-empty.json", nil,
                    MobileLayout.addingScreen(id: "mnew001", name: "Phone", icon: "📱", cards: two, to: nil, seed: seed, homeID: "home001"), ["mnew001", "home001"]))
        // …in a layout with no seed default: an empty web Home all the same.
        out.append(("out-new-empty-noseed.json", nil,
                    MobileLayout.addingScreen(id: "mnew002", name: "Phone", cards: [], to: nil, seed: nil, homeID: "home002"), ["mnew002", "home002"]))
        // New screen beside what the shell's test has; an icon that isn't one is dropped.
        out.append(("out-new-beside.json", shell,
                    MobileLayout.addingScreen(id: "mnew003", name: "Ops 2", icon: "Ops", cards: two, to: shell, homeID: "unused"), ["mnew003"]))
        // A mobile screen whose active points at it (a hand edit): active moves to a web screen.
        var activeMobile = shell.objectValue!
        activeMobile["active"] = "k3x9q2a"
        out.append(("out-active-moved.json", .object(activeMobile),
                    try #require(MobileLayout.renaming(screen: "m2", name: "Phone 2", icon: nil, in: .object(activeMobile))), ["m2"]))
        // Cards reordered, resized, one added, one removed: the kept entry's fields stay.
        let cards = [MobileCard(path: "apps/counter", size: CardSpan(span: 2, rows: 4)),
                     MobileCard(path: "apps/new", size: CardSpan(span: 2, rows: 2))]
        out.append(("out-set-cards.json", shell, try #require(MobileLayout.settingCards(cards, screen: "k3x9q2a", in: shell)), ["k3x9q2a"]))
        // Renamed with an emoji, then the emoji cleared.
        out.append(("out-rename.json", shell, try #require(MobileLayout.renaming(screen: "m2", name: "  Pocket  ", icon: "🧑‍💻", in: shell)), ["m2"]))
        out.append(("out-icon-cleared.json", shell, try #require(MobileLayout.renaming(screen: "k3x9q2a", name: nil, icon: "", in: shell)), ["k3x9q2a"]))
        // Removed: its #mobile: item goes from the folder; the web screens and the rest stay.
        out.append(("out-removed.json", shell, try #require(MobileLayout.removingScreen("k3x9q2a", from: shell)), ["k3x9q2a"]))
        // Filed in a folder: an item #mobile:<id>, out of the other folder.
        var twoFolders = shell.objectValue!
        var side = twoFolders["side"]!.objectValue!
        side["folders"] = .array((side["folders"]!.arrayValue!) + [["id": "g", "name": "G", "items": []]])
        twoFolders["side"] = .object(side)
        out.append(("out-filed.json", .object(twoFolders), try #require(MobileLayout.filing(screen: "k3x9q2a", inFolder: "g", in: .object(twoFolders))), []))
        // The legacy fixture: what a v0.3.79 shell saved, then the app's next write.
        out.append(("out-after-old-shell.json", old,
                    try #require(MobileLayout.settingCards([MobileCard(path: "apps/deploys", size: CardSpan(span: 4, rows: 3)),
                                                            MobileCard(path: "apps/counter", size: CardSpan(span: 2, rows: 2))],
                                                           screen: "k3x9q2a", in: old)), ["k3x9q2a"]))
        out.append(("out-new-after-old-shell.json", old,
                    MobileLayout.addingScreen(id: "mnew004", name: "Second", cards: two, to: old, homeID: "unused"), ["mnew004"]))
        return out
    }

    @Test func goldens() throws {
        let update = ProcessInfo.processInfo.environment["XBIN_UPDATE_GOLDENS"] == "1"
        for c in try Self.cases() {
            Self.checkRules(c.out, from: c.input, touched: c.touched, c.name)
            if let input = c.input { Self.untouched(c.out, input, except: c.touched, c.name) }
            let url = repoFile(Self.dir + c.name)
            if update {
                try Data((c.out.jsonString + "\n").utf8).write(to: url)
                continue
            }
            let golden = try JSONValue(parsing: Data(contentsOf: url))
            #expect(c.out == golden, "\(c.name): the writer's output differs from the golden (XBIN_UPDATE_GOLDENS=1 to rewrite; review the diff)")
        }
    }

    @Test func writesInDetail() throws {
        let shell = try Self.input("input-shell-test.json")
        // new screen: the mobile screen's shape
        let added = MobileLayout.addingScreen(id: "mX", name: "Phone", icon: "📱",
                                              cards: [MobileCard(path: "apps/b", size: CardSpan(span: 4, rows: nil))], to: nil,
                                              seed: Self.seed, homeID: "h")
        let s = try #require(added["screens"]?.arrayValue)
        #expect(s.map { $0["id"]?.stringValue } == ["h", "mX"])
        #expect(s[0]["tiles"] == Self.seed && s[0]["mode"] == nil && s[0]["parked"] == nil, "the seeded Home is a web screen")
        #expect(added["active"]?.stringValue == "h")
        #expect(s[1]["mode"]?.stringValue == "mobile" && s[1]["parked"]?.boolValue == true && s[1]["icon"]?.stringValue == "📱")
        #expect(s[1]["arrange"] == ["mobile": ["v": 1]])
        #expect(s[1]["tiles"]?[0]?["mobile"] == ["i": 0, "span": 4, "rows": "auto"])
        // set cards: order by i, the kept entry keeps x and its other fields, the new one a free spot
        let set = try #require(MobileLayout.settingCards([MobileCard(path: "apps/counter", size: CardSpan(span: 3, rows: 5)),
                                                          MobileCard(path: "apps/z", size: CardSpan(span: 2, rows: 2))],
                                                         screen: "k3x9q2a", in: shell))
        let m = try #require(set["screens"]?.arrayValue?.first { $0["id"]?.stringValue == "k3x9q2a" })
        #expect(m["tiles"]?.arrayValue?.map { $0["path"]?.stringValue } == ["apps/counter", "apps/z"])
        #expect(m["tiles"]?[0]?["x"]?.doubleValue == 576 && m["tiles"]?[0]?["mobile"] == ["i": 0, "span": 3, "rows": 5])
        #expect(m["tiles"]?[1]?["mobile"] == ["i": 1, "span": 2, "rows": 2])
        #expect(m["icon"]?.stringValue == "🚦" && m["arrange"] == ["mobile": ["v": 1]], "the screen's other fields kept")
        #expect(ScreenInfo.parse(m, kind: .personal)?.cards.map(\.path) == ["apps/counter", "apps/z"])
        // a web screen is never edited as a mobile one
        #expect(MobileLayout.settingCards([], screen: "w1", in: shell) == nil)
        #expect(MobileLayout.renaming(screen: "w2", name: "x", icon: nil, in: shell) == nil)
        #expect(MobileLayout.removingScreen("w1", from: shell) == nil)
        // an org screen's id as active stays (the shell may show one)
        var org = shell.objectValue!
        org["active"] = "orgscreen-1"
        #expect(MobileLayout.renaming(screen: "m2", name: "x", icon: nil, in: .object(org))?["active"]?.stringValue == "orgscreen-1")
    }

    /// The order of a mobile screen's cards: `mobile.i`, then the rest as stored.
    @Test func cardsOrder() {
        let tiles: JSONValue = [["path": "apps/web-added"], ["path": "apps/b", "mobile": ["i": 1, "span": 3, "rows": "auto"]],
                                ["path": "apps/a", "mobile": ["i": 0, "span": 2, "rows": 9]], ["path": "apps/b"], ["path": "apps/old-app"]]
        let c = MobileLayout.cards(tiles)
        #expect(c.map(\.path) == ["apps/a", "apps/b", "apps/web-added", "apps/old-app"])
        #expect(c[0].size == CardSpan(span: 2, rows: 8), "rows clamped to 8")
        #expect(c[1].size == CardSpan(span: 3, rows: nil) && c[2].size == nil)
    }

    /// "From a web screen…": the old phone arrangement's order and sizes
    /// when there is one, else reading order at each tile's default.
    @Test func copyFromAWebScreen() {
        let web = ScreenInfo(id: "w1", name: "Desk", kind: .personal, tiles: ["apps/a", "apps/b", "apps/c", "apps/gone"])
        let legacy = MobileScreens(json: ["v": 1, "screens": ["w1": ["tiles": [["path": "apps/c", "size": "wide"], ["path": "apps/a"]], "hidden": ["apps/b"]]]])
        let visible: (String) -> Bool = { $0 != "apps/gone" }
        let arranged = MobileLayout.copyCards(of: web, legacy: legacy, visible: visible) { _ in CardSpan(span: 1, rows: 1) }
        #expect(arranged == [MobileCard(path: "apps/c", size: CardSpan(span: 4, rows: 3)), MobileCard(path: "apps/a", size: CardSpan(span: 2, rows: 3))])
        let plain = MobileLayout.copyCards(of: web, legacy: MobileScreens(), visible: visible) { $0 == "apps/b" ? CardSpan(span: 2, rows: 3) : CardSpan(span: 2, rows: 2) }
        #expect(plain.map(\.path) == ["apps/a", "apps/b", "apps/c"] && plain[1].size == CardSpan(span: 2, rows: 3))
    }

    /// The emoji rule: the same lists as hack/mobile-screens.test.mjs and
    /// the broker's TestValidScreenIcon.
    @Test func screenIcon() {
        for ok in ["🚦", "📦", "☀️", "☀", "👍🏽", "🧑‍💻", "👩🏽‍💻", "🏳️‍🌈", "🇵🇱", "🏴󠁧󠁢󠁳󠁣󠁴󠁿", "1️⃣", "#⃣", "❤️", "👨‍👩‍👧"] {
            #expect(ScreenIcon.isValid(ok), "\(ok) refused")
        }
        for bad in ["", "a", "ab", "Ops", "1", "🚦🚦", " 🚦", "🚦 ", "🚦a", "\u{200D}🚦", "🚦\u{200D}", "🇵", "🇵🇱🇵",
                    "👨‍👩‍👧‍👦👨‍👩‍👧‍👦", "\u{0}", "🏴󠁧󠁢", "<b>"] {
            #expect(!ScreenIcon.isValid(bad), "\(bad.debugDescription) accepted")
        }
        #expect(ScreenIcon.valid(nil) == nil)
    }
}

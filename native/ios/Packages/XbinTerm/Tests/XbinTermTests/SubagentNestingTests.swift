import Foundation
import Testing
@testable import XbinTerm

/// D345: a sub-agent's session sits under the session that started it in
/// every list of a tile's sessions — the tabs (right after its parent's and
/// its siblings', as the web's frame-ide.js puts them), the long press's
/// list, the launcher's recent sessions — and "needs you" shows on the
/// sub-agent and on its parent.
@Suite struct SubagentNestingTests {
    static func row(_ id: String, parent: String = "", status: String = "idle", pending: Int = 0, cwd: String = "apps/crawler",
                    lastActive: TimeInterval = 0) -> TermDirectoryEntry {
        var e = TermDirectoryEntry(id: id, cwd: cwd, lastActive: Date(timeIntervalSince1970: lastActive), kind: .agent, provider: "xbin",
                                   status: status, pending: pending)
        e.parent = parent
        return e
    }

    @Test func theDirectoryReadsParent() {
        let rows = TermDirectory.decode(Data(#"[{"id":"p","cwd":"apps/x","kind":"agent","provider":"xbin"},{"id":"c","cwd":"apps/x","kind":"agent","provider":"fake","parent":"p"},{"id":"o","cwd":"apps/x","parent":7}]"#.utf8))
        #expect(rows.map(\.parent) == ["", "p", ""])
        let compact = TileAgentNote.decode(Data(#"[{"id":"c","kind":"agent","parent":"p"},{"id":"d"}]"#.utf8))
        #expect(compact?.map(\.parent) == ["p", ""])
    }

    @Test func aChildsTabGoesRightAfterItsParentsAndSiblings() {
        var t = SessionTabs()
        t.sync([Self.row("p1"), Self.row("p2")], cwd: "apps/crawler")
        t.sync([Self.row("p1"), Self.row("p2"), Self.row("c1", parent: "p1")], cwd: "apps/crawler")
        #expect(t.tabs.map(\.session) == ["p1", "c1", "p2"])
        t.sync([Self.row("p1"), Self.row("p2"), Self.row("c1", parent: "p1"), Self.row("c2", parent: "p1"), Self.row("c3", parent: "p2")], cwd: "apps/crawler")
        #expect(t.tabs.map(\.session) == ["p1", "c1", "c2", "p2", "c3"])
        #expect(t.tabs.map(\.parent) == ["", "p1", "p1", "", "p2"])
        // a child whose parent has no tab here (closed, another tile) goes at the end, as any new tab
        var u = SessionTabs()
        u.sync([Self.row("c9", parent: "gone")], cwd: "apps/crawler")
        #expect(u.tabs.map(\.session) == ["c9"])
    }

    @Test func needsYouOnTheChildAndItsParent() {
        let rows = [Self.row("p1"), Self.row("c1", parent: "p1", status: "waiting_permission", pending: 1), Self.row("p2"), Self.row("c2", parent: "p2")]
        #expect(TermDirectory.needs("c1", in: rows) == .selfNeeds)
        #expect(TermDirectory.needs("p1", in: rows) == .child)
        #expect(TermDirectory.needs("p2", in: rows) == nil && TermDirectory.needs("c2", in: rows) == nil)
        var t = SessionTabs()
        t.sync(rows, cwd: "apps/crawler")
        let key = { (s: String) in t.tab(session: s)!.key }
        #expect(t.needs(key("p1"), rows) == .child && t.needs(key("c1"), rows) == .selfNeeds && t.needs(key("p2"), rows) == nil)
    }

    @Test func theLongPressListNestsToo() {
        let rows = [Self.row("p1", lastActive: 10), Self.row("p2", lastActive: 30), Self.row("c1", parent: "p1", lastActive: 40),
                    TermDirectoryEntry(id: "sh", cwd: "apps/crawler", kind: .shell)]
        #expect(TermDirectory.forTile(rows, cwd: "apps/crawler").map(\.id) == ["sh", "p2", "p1", "c1"])
        // a loop of parents never drops or doubles a row
        let loop = [Self.row("a", parent: "b"), Self.row("b", parent: "a")]
        #expect(TermDirectory.nested(loop).map(\.id).sorted() == ["a", "b"])
    }

    @Test func theLaunchersRecentSessionsNestAndSayWhatIsNotOffered() {
        let l = TileLauncher(tile: "apps/crawler", providers: [("xbin", "xbin Agent"), ("fake", "Fake agent (tests)")],
                             history: [.init(id: "h1", provider: "xbin", name: "Parent"), .init(id: "h2", provider: "fake", name: "Other"),
                                       .init(id: "h3", provider: "fake", name: "Child", parent: "h1")],
                             vmStatus: nil, vmPref: false,
                             notOffered: ["Codex isn\u{2019}t offered here: the tile's orgs allow xbin Agent only"])
        #expect(l.recent.map(\.id) == ["h1", "h3", "h2"])
        #expect(l.recent.map(\.sub) == [false, true, false])
        #expect(l.notOffered == ["Codex isn\u{2019}t offered here: the tile's orgs allow xbin Agent only"])
        #expect(l.boxes.map(\.id) == ["shell", "agent:xbin", "agent:fake"])
    }
}

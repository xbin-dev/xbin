import Foundation
import Testing
@testable import XbinCore

/// The notification inbox on the phone (D347): the payload's row fields
/// against native/spec/push-vectors.json, the mirror's reconciliation, the
/// sweep that takes handled notifications off the phone, every link form,
/// the banner rule and the badge.
@Suite struct InboxPayloadTests {
    func vectors() throws -> [JSONValue] {
        try #require(try Resources.json("push-vectors.json")["vectors"]?.arrayValue)
    }

    func payload(_ name: String) throws -> PushPayload {
        let all = try vectors()
        let v = try #require(all.first { $0["name"]?.stringValue == name }, "vector \(name)")
        let plain = try #require(v["plaintext"]?.stringValue)
        return try #require(PushPayload(plaintext: Data(plain.utf8)))
    }

    /// The vectors that predate the inbox read as before: no row, the same
    /// userInfo, the workspace's thread, active.
    @Test func withoutTheNewFields() throws {
        for name in ["agent permission", "tile notification, unicode", "test, empty link"] {
            let p = try payload(name)
            #expect(p.id == "" && p.level == nil && p.group == nil && p.badge == nil, "\(name)")
            #expect(p.userInfo["nid"] == nil && p.userInfo.count == 3)
            #expect(p.threadID == p.ws)
            let look = InboxNotice.look(p, workspaceTitle: "Acme")
            #expect(look.interruption == .active && look.sound && look.subtitle == "Acme", "an older xbind's push: as before")
        }
    }

    @Test func aTileRowImportantWithAGroup() throws {
        let p = try payload("tile notification, inbox row")
        #expect(p.id == "n_0p6v3m8k4s2g000cq1x7" && p.level == .important && p.badge == 4)
        #expect(p.group == InboxGroup(key: "c=42", title: "Plan the offsite"))
        #expect(p.userInfo["nid"] == "n_0p6v3m8k4s2g000cq1x7" && p.userInfo["link"] == "c/apps/agent/#c=42")
        // threads per source and group: one AgTT conversation stacks together
        #expect(p.threadID == "Zm9vYmFyYmF6cXV4/apps/agent/c=42")
        let look = InboxNotice.look(p, workspaceTitle: "Acme")
        #expect(look.interruption == .timeSensitive && look.relevance == 1)
        #expect(look.subtitle == "Agent in Acme")
        #expect(p.deepLink(appWorkspace: "w1") == .tile(workspace: "w1", tile: "apps/agent", fragment: "c=42"))
    }

    @Test func xbindsGroupNamesItsPlace() throws {
        let p = try payload("agent turn, inbox row with xbind's group")
        #expect(p.level == .normal && p.badge == 0)
        #expect(p.threadID == "Zm9vYmFyYmF6cXV4/agent/s-1a2b")
        let look = InboxNotice.look(p, workspaceTitle: "Acme")
        #expect(look.interruption == .active && look.subtitle == "Acme", "an agent session's: the workspace (the title names the thing)")
    }

    @Test func quietWithoutAGroupIsPassivePerTile() throws {
        let p = try payload("quiet tile notification, no group")
        #expect(p.level == .quiet && p.group == nil && p.badge == 2)
        #expect(p.threadID == "d3M/apps/digest")
        let look = InboxNotice.look(p, workspaceTitle: nil)
        #expect(look.interruption == .passive && !look.sound && look.subtitle == "Digest")
    }

    /// Fields of a wrong shape are left out, never guessed.
    @Test func malformedFieldsAreLeftOut() throws {
        func p(_ extra: String) throws -> PushPayload {
            let text = #"{"v":1,"ws":"w","kind":"tile","title":"T","link":"c/apps/x/""# + extra + "}"
            return try #require(PushPayload(plaintext: Data(text.utf8)))
        }
        #expect(try p(#","id":"../../x""#).id == "")
        #expect(try p(#","id":"n_ok""#).id == "n_ok")
        #expect(try p(#","id":42"#).id == "")
        #expect(try p(#","level":"critical""#).level == nil, "there is no critical level")
        #expect(InboxNotice.interruption(try p(#","level":"critical""#).level) == .active)
        #expect(try p(#","group":{"title":"no key"}"#).group == nil)
        #expect(try p(#","group":"c=1""#).group == nil)
        #expect(try p(#","badge":-3"#).badge == 0)
        #expect(try p(#","badge":123456"#).badge == 9999)
        #expect(try p(#","inbox":[1]"#).inbox == nil)
        // a page's thread stays the page's
        let page = try #require(PushPayload(plaintext: Data(#"{"v":1,"ws":"w","kind":"tile.partition-switch","title":"T","link":"xbin/partitions","id":"n_a","group":{"key":"xbin/partitions"}}"#.utf8)))
        #expect(page.threadID == "w/xbin/partitions")
    }

    @Test func interruptionNeverCritical() {
        #expect(InboxNotice.interruption(.important) == .timeSensitive)
        #expect(InboxNotice.interruption(.normal) == .active)
        #expect(InboxNotice.interruption(.quiet) == .passive)
        #expect(InboxNotice.interruption(nil) == .active)
        #expect(InboxNotice.max(.active, .timeSensitive) == .timeSensitive && InboxNotice.max(.passive, .active) == .active)
    }

    @Test func subtitles() {
        #expect(InboxNotice.subtitle(link: "c/apps/my-cal/#d=1", workspace: "Acme") == "My cal in Acme")
        #expect(InboxNotice.subtitle(link: "agent-jobs/j1", workspace: "Acme") == "Acme")
        #expect(InboxNotice.subtitle(link: "", workspace: " ") == "")
    }

    @Test func clearingPush() throws {
        let p = try #require(PushPayload(plaintext: Data(#"{"v":1,"ws":"w","kind":"inbox.clear","title":"","link":"","badge":3,"inbox":{"v":1,"ids":["n_a","n_b",7,""],"seq":120}}"#.utf8)))
        let c = try #require(InboxClear(p))
        #expect(c.ids == ["n_a", "n_b"] && c.seq == 120 && p.badge == 3)
        #expect(InboxClear(PushPayload(ws: "w", kind: "tile", title: "")) == nil)
        #expect(InboxClear(PushPayload(ws: "w", kind: "inbox.clear", title: "", inbox: ["v": 2, "ids": ["n_a"]])) == nil, "an unknown v is not read")
        let many = PushPayload(ws: "w", kind: "inbox.clear", title: "", inbox: ["v": 1, "ids": .array((0..<100).map { .string("n_\($0)") })])
        #expect(InboxClear(many)?.ids.count == InboxClear.maxIDs)
    }

    /// The clearing push as xbind sends it (native/spec/push-vectors.json):
    /// it names the rows of the vectors above, with the badge and seq.
    @Test func clearingPushVector() throws {
        let p = try payload("inbox clear, background")
        let c = try #require(InboxClear(p))
        #expect(c.ids == ["n_0p6v3m8k4s2g000cq1x7", "n_0p6v3m8k4s2g000cq1x9"] && c.seq == 120 && p.badge == 1)
        #expect(p.id == "" && p.level == nil && p.group == nil && p.userInfo["nid"] == nil)
    }
}

@Suite struct InboxWireTests {
    func row(_ id: String, state: String = "unread", seq: Int = 1, level: String = "normal", needs: Bool = false,
             link: String = "c/apps/cal/", source: String = "apps/cal", group: String? = nil, updated: Int = 100) -> JSONValue {
        var o: [String: JSONValue] = ["id": .string(id), "sender": source == "xbin" || source == "wsagent" ? .string(source) : "tile",
                                      "source": .string(source), "tile": source.hasPrefix("apps/") ? .string(source) : "",
                                      "kind": "tile", "title": .string("T \(id)"), "link": .string(link), "level": .string(level),
                                      "state": .string(state), "seq": .int(Int64(seq)), "created": .int(Int64(updated)), "updated": .int(Int64(updated)),
                                      "count": 1]
        if needs { o["needs"] = true }
        if let group { o["group"] = ["key": .string(group), "title": .string("G \(group)")] }
        return .object(o)
    }

    func r(_ j: JSONValue) -> InboxRow { InboxRow(json: j)! }

    @Test func rowsReadLeniently() throws {
        let x = try #require(InboxRow(json: ["id": "n_1", "sender": "tile", "tile": "/apps/cal/", "title": .string(String(repeating: "t", count: 300)),
                                             "level": "loud", "state": "archived", "count": 0, "group": ["key": "c=1"]]))
        #expect(x.tile == "apps/cal" && x.source == "apps/cal" && x.title.count == 200 && x.level == .normal && x.count == 1)
        #expect(x.state == .other("archived") && !x.isLive && x.group?.title == "")
        #expect(InboxRow(json: ["title": "no id"]) == nil)
        let q = r(row("n_q", level: "quiet"))
        #expect(!q.isCounted && !q.inBadge)
        let n = r(row("n_n", state: "read", needs: true))
        #expect(!n.isCounted && n.inBadge, "a waiting row counts read or not")
        #expect(InboxCounts.of([r(row("a")), q, n, r(row("i", level: "important")), r(row("d", state: "dismissed"))])
                == InboxCounts(unread: 2, needs: 1, important: 1, badge: 3))
    }

    /// D438's fields, read leniently; a picture only by the row's own route.
    @Test func twoSurfaces() throws {
        func row(_ extra: String) throws -> InboxRow { try #require(InboxRow(json: try JSONValue(parsing: Data(#"{"id":"n_1","sender":"tile","tile":"apps/x"\#(extra)}"#.utf8)))) }
        let r = try row(#","away":{"app":1797420000},"opened":1797419900,"via":"device:p","picture":"/api/xbin/notifications/n_1/picture?c=3","person":{"name":" Ann\nSmith "}"#)
        #expect(r.away == InboxAway(app: 1797420000) && r.opened == 1797419900 && r.via == "device:p" && r.person == "AnnSmith")
        #expect(r.picture == "/api/xbin/notifications/n_1/picture?c=3" && !r.isNew && r.isCounted)
        for bad in ["https://evil.example/p.png", "/api/xbin/notifications/n_2/picture?c=3", "/api/xbin/notifications/n_1/picture?c=3#x", "/api/xbin/notifications/n_1/picture/../read", "//evil.example"] {
            #expect(try row(#","picture":"\#(bad)""#).picture == "", "\(bad)")
        }
        let old = try row("")
        #expect(old.away == InboxAway() && old.opened == 0 && old.via == "" && old.picture == "" && old.person == "")
        #expect(InboxRoute.perSurface(["inbox/1", "inbox/2"]) && !InboxRoute.perSurface(["inbox/1"]) && !InboxRoute.perSurface(["inbox/2"]))
        // a dismissal names the send it saw
        func body(_ r: APIRequest) -> JSONValue? { r.body.flatMap { try? JSONValue(parsing: $0) } }
        #expect(body(InboxRoute.dismiss(.seen(["n_b": 2, "n_a": 0]))) == ["ids": ["n_a", "n_b"], "seen": ["n_b": 2]])
        #expect(body(InboxRoute.dismiss(.seen(["n_a": 0]))) == ["ids": ["n_a"]])
        let many = body(InboxRoute.dismiss(.seen(Dictionary(uniqueKeysWithValues: (0..<700).map { ("n_\($0)", 1) }))))
        #expect(many?["ids"]?.arrayValue?.count == 500 && many?["seen"]?.objectValue?.count == 500)
    }

    /// Put away before xbind knows: gone here, and again after a list that
    /// was read before it was told; a send since is another notification.
    @Test func putAwayUntilTold() {
        var m = InboxMirror()
        let a = r(row("n_1", seq: 3)), b = r(row("n_2", seq: 3))
        m.apply(list: [a, b], counts: InboxCounts(), seq: 3)
        #expect(m.putAway(["n_1": 1, "n_none": 1]).isEmpty && m.rows["n_1"] == nil && m.left("n_1") && m.end("n_1") == .dismissed)
        var fresh = InboxMirror() // (the app started again)
        fresh.apply(list: [a, b], counts: InboxCounts(), seq: 3)
        #expect(fresh.rows["n_1"] != nil)
        fresh.putAway(["n_1": 1])
        #expect(Set(fresh.rows.keys) == ["n_2"])
        var again = b
        again.count = 2
        again.seq = 9
        fresh.put(again)
        #expect(fresh.putAway(["n_2": 1]) == ["n_2"] && fresh.rows["n_2"] != nil)
    }

    /// An alert that comes after its row was over isn't shown; a new send is.
    @Test func overBeforeItCame() {
        var m = InboxMirror()
        var read = r(row("n_q", state: "read", seq: 3, level: "quiet"))
        read.count = 2
        m.apply(list: [read, r(row("n_1", seq: 3))], counts: InboxCounts(), seq: 3)
        m.put(r(row("n_done", state: "resolved", seq: 4)))
        #expect(m.isOver("n_q", count: 2) && m.isOver("n_q", count: 0) && !m.isOver("n_q", count: 3))
        #expect(m.isOver("n_done", count: 1) && !m.isOver("n_done", count: 2), "sent again: it isn't known to be over")
        #expect(!m.isOver("n_1", count: 1) && !m.isOver("n_new", count: 1))
    }

    @Test func routes() {
        #expect(InboxRoute.sweep(since: 118).path == "/api/xbin/notifications?since=118&limit=500")
        #expect(InboxRoute.list(view: "history", cursor: "a b", limit: 100).path == "/api/xbin/notifications?view=history&cursor=a%20b&limit=100")
        #expect(InboxRoute.readOne("n_0p6").path == "/api/xbin/notifications/n_0p6/read" && InboxRoute.readOne("x").method == "POST")
        #expect(InboxRoute.read(.ids(["n_1"])).body.flatMap { try? JSONValue(parsing: $0) } == ["ids": ["n_1"]])
        #expect(InboxRoute.dismiss(.all).body.flatMap { try? JSONValue(parsing: $0) } == ["all": true])
        #expect(InboxRoute.restore(.place(tile: "apps/cal", group: "c=1")).body.flatMap { try? JSONValue(parsing: $0) } == ["tile": "apps/cal", "group": "c=1"])
        #expect(InboxRoute.read(.place(source: "xbin", group: "agent/s1")).path == "/api/xbin/notifications/read")
        #expect(InboxRoute.supported(["agent-activity/1", "inbox/1"]) && !InboxRoute.supported([]))
        let c = InboxRoute.counts(of: ["changed": 2, "counts": ["unread": 1, "badge": 2], "seq": 9])
        #expect(c?.counts.badge == 2 && c?.seq == 9 && InboxRoute.counts(of: ["error": "x"]) == nil)
    }

    @Test func eventsAndFeatures() throws {
        let e = AppEvent.parse(#"{"type":"notifications","data":{"op":"state","ids":["n_1","n_2"],"counts":{"unread":3,"needs":1,"important":0,"badge":4},"seq":118}}"#)
        #expect(e == .notifications(InboxEvent(op: "state", ids: ["n_1", "n_2"], counts: InboxCounts(unread: 3, needs: 1, badge: 4), seq: 118)))
        #expect(AppEvent.parse(#"{"type":"notifications","data":{}}"#) == .other(type: "notifications"))
        #expect(Whoami(json: ["id": "u", "features": ["inbox/1"]]).features == ["inbox/1"])
        #expect(Whoami(json: ["id": "u"]).features.isEmpty)
        #expect(XbindPage(linkName: "inbox") == .inbox && XbindPage.inbox.feature == "inbox/1" && XbindPage.inbox.title == "Notifications")
    }

    // MARK: the mirror

    @Test func listThenSweep() throws {
        var m = InboxMirror()
        #expect(!m.loaded)
        m.apply(list: [r(row("n_1", seq: 3)), r(row("n_2", seq: 5))], counts: InboxCounts(unread: 2, badge: 2), seq: 5)
        #expect(m.loaded && m.seq == 5 && m.rows.count == 2 && m.counts.badge == 2)
        // the sweep: n_1 read on the web, n_3 new, n_2 dismissed
        let s = try #require(InboxSweep(json: ["items": [row("n_1", state: "read", seq: 6), row("n_3", seq: 7), row("n_2", state: "dismissed", seq: 8)],
                                               "seq": 8, "counts": ["unread": 1, "badge": 1]]))
        let changed = m.apply(sweep: s)
        #expect(changed)
        #expect(m.rows["n_1"]?.state == .read && m.rows["n_3"] != nil && m.rows["n_2"] == nil && m.left("n_2"))
        #expect(m.seq == 8 && m.counts.badge == 1)
        #expect(m.live.map(\.id) == ["n_3", "n_1"], "newest first: the same time, the later change first")
    }

    @Test func staleAnswersCantPutARowBack() {
        var m = InboxMirror()
        m.apply(list: [r(row("n_1", seq: 3))], counts: InboxCounts(unread: 1), seq: 3)
        m.put(r(row("n_1", state: "read", seq: 6)))
        let older = m.put(r(row("n_1", state: "unread", seq: 4)))
        #expect(!older, "an older answer crossed a newer one")
        #expect(m.rows["n_1"]?.state == .read)
        m.put(r(row("n_1", state: "dismissed", seq: 9)))
        let back = m.put(r(row("n_1", state: "read", seq: 6)))
        #expect(!back, "…and doesn't bring a dismissed row back")
        #expect(m.rows["n_1"] == nil)
        // restored later: a newer seq brings it back
        let restored = m.put(r(row("n_1", state: "read", seq: 10)))
        #expect(restored)
        #expect(m.rows["n_1"]?.state == .read)
        // counts from the highest seq only
        m.apply(counts: InboxCounts(badge: 7), seq: 12)
        m.apply(counts: InboxCounts(badge: 1), seq: 11)
        #expect(m.counts.badge == 7)
    }

    /// A sweep whose cursor is older than rows deleted since: its items are
    /// every live row, and a held row it doesn't list is gone.
    @Test func resetDropsWhatItDoesntList() throws {
        var m = InboxMirror()
        m.apply(list: [r(row("n_1", seq: 2)), r(row("n_2", seq: 3)), r(row("n_3", seq: 4))], counts: InboxCounts(), seq: 4)
        let s = try #require(InboxSweep(json: ["items": [row("n_2", state: "read", seq: 40)], "seq": 41, "reset": true, "counts": ["badge": 0]]))
        #expect(s.reset)
        m.apply(sweep: s)
        #expect(Set(m.rows.keys) == ["n_2"] && m.left("n_1") && m.left("n_3") && m.seq == 41)
        #expect(m.rows["n_2"]?.state == .read)
    }

    @Test func aListKeepsARowANewerAnswerChanged() {
        var m = InboxMirror()
        m.apply(list: [], counts: InboxCounts(), seq: 1)
        m.put(r(row("n_9", seq: 20)))
        m.apply(list: [r(row("n_1", seq: 5))], counts: InboxCounts(), seq: 10)
        #expect(m.rows["n_9"] != nil, "a row changed after the list's seq isn't the list's to drop")
    }

    @Test func localChangesHoldUntilXbindsWord() {
        var m = InboxMirror()
        m.apply(list: [r(row("n_1", seq: 3)), r(row("n_2", seq: 3))], counts: InboxCounts(), seq: 3)
        m.open(["n_1"], stands: false, at: 9)
        m.putAway(["n_2": 0])
        #expect(m.rows["n_1"]?.state == .read && m.rows["n_2"] == nil)
        // the same seq is the same change: an answer read before it doesn't undo it
        let same = m.put(r(row("n_1", state: "unread", seq: 3)))
        #expect(!same)
        #expect(m.rows["n_1"]?.state == .read)
        m.put(r(row("n_1", state: "unread", seq: 4)))
        #expect(m.rows["n_1"]?.state == .unread, "a newer send collapsed into it: unread again")
    }

    @Test func prefs() throws {
        let p = try #require(InboxPrefs(json: ["sources": ["apps/cal": "quiet", "apps/old": "off", "xbin": "normal"],
                                                "quietHours": ["from": "22:00", "to": "07:00", "tz": "Europe/Warsaw"],
                                                "phoneQuiet": "silent", "caps": ["all", "normal", "quiet", "off"],
                                                "known": [["source": "apps/cal", "sender": "tile", "tile": "apps/cal", "last": 5, "rows": 4],
                                                          ["source": "xbin", "sender": "xbin", "last": 3, "rows": 1]]]))
        #expect(p.cap("apps/cal") == "quiet" && p.cap("apps/new") == "all" && InboxWords.muted(p.cap("apps/old")))
        // the way back for a tile muted long ago: listed though it has no rows
        #expect(p.listed.map(\.source) == ["apps/cal", "xbin", "apps/old"])
        let unmuted = p.setting("apps/cal", cap: "all")
        #expect(unmuted.sources["apps/cal"] == nil)
        // PUT replaces: everything kept, the change made, never caps or known
        let body = unmuted.putBody
        #expect(body["sources"] == ["apps/old": "off", "xbin": "normal"])
        #expect(body["quietHours"] == ["from": "22:00", "to": "07:00", "tz": "Europe/Warsaw"] && body["phoneQuiet"] == "silent")
        #expect(body["caps"] == nil && body["known"] == nil)
        #expect(InboxPrefs(json: ["sources": [:]])?.putBody == ["sources": [:]])
        #expect(InboxRoute.setPrefs(p).method == "PUT")
    }
}

@Suite struct InboxPlaceTests {
    /// Every link form the protocol page lists, and the ones it opens the
    /// workspace for.
    @Test func everyLinkForm() {
        #expect(InboxPlace(link: "c/apps/cal/") == .tile("apps/cal", fragment: ""))
        #expect(InboxPlace(link: "c/apps/agent/#c=42") == .tile("apps/agent", fragment: "c=42"))
        #expect(InboxPlace(link: "c/apps/agent/#proj=7") == .tile("apps/agent", fragment: "proj=7"))
        #expect(InboxPlace(link: "c/apps/cal/#d%3D1") == .tile("apps/cal", fragment: "d=1"))
        #expect(InboxPlace(link: "agent/s-1a2b") == .session("s-1a2b"))
        #expect(InboxPlace(link: "agent-jobs/j_7") == .job("j_7"))
        #expect(InboxPlace(link: "term/t1") == .terminal("t1"))
        #expect(InboxPlace(link: "xbin/agent#r=0123456789abcdef01234567") == .workspaceAgent(.request("0123456789abcdef01234567")))
        #expect(InboxPlace(link: "xbin/agent#cs=0123456789abcdef01234567") == .workspaceAgent(.changeset("0123456789abcdef01234567")))
        #expect(InboxPlace(link: "xbin/agent#c=12") == .workspaceAgent(.conversation("12")))
        #expect(InboxPlace(link: "xbin/agent#needs") == .workspaceAgent(.needs))
        #expect(InboxPlace(link: "xbin/partitions") == .page(.partitions))
        #expect(InboxPlace(link: "xbin/inbox") == .page(.inbox))
        #expect(InboxPlace(link: "xbin/agent") == .page(.agent))
        for nothing in ["", "xbin/nope", "https://evil.example/", "/c/apps/x", "weird/thing"] {
            #expect(InboxPlace(link: nothing) == .workspace, "\(nothing)")
        }
        // the app's deep links for the same forms (the tap's router)
        let p = PushPayload(ws: "", kind: "", title: "", link: "agent-jobs/j_7")
        #expect(p.deepLink(appWorkspace: "w") == .agentJob(workspace: "w", id: "j_7"))
        #expect(PushPayload(ws: "", kind: "", title: "", link: "xbin/inbox").deepLink(appWorkspace: "w") == .page(workspace: "w", page: .inbox))
        #expect(PushPayload(ws: "", kind: "", title: "", link: "xbin/inbox").page == .inbox)
    }

    /// The banner is held back only at the very place.
    @Test func bannerRule() {
        let conv42 = InboxPlace(link: "c/apps/agent/#c=42")
        #expect(InboxPresence.isAt(conv42, InboxShown(tile: "apps/agent", hash: "#c=42")))
        #expect(InboxPresence.isAt(conv42, InboxShown(tile: "apps/agent", hash: "c=42")))
        #expect(!InboxPresence.isAt(conv42, InboxShown(tile: "apps/agent", hash: "#c=43")), "another conversation of the tile in view: a banner")
        #expect(!InboxPresence.isAt(conv42, InboxShown(tile: "apps/agent", hash: nil)), "the tile's list: a banner")
        #expect(!InboxPresence.isAt(conv42, InboxShown(tile: "apps/other", hash: "#c=42")))
        // a tile-wide notification: at the tile is enough
        #expect(InboxPresence.isAt(InboxPlace(link: "c/apps/agent/"), InboxShown(tile: "apps/agent", hash: "#c=1")))
        // sessions, jobs, pages
        #expect(InboxPresence.isAt(.session("s1"), InboxShown(session: "s1")) && !InboxPresence.isAt(.session("s1"), InboxShown(session: "s2")))
        #expect(InboxPresence.isAt(.job("j"), InboxShown(tile: "apps/w", job: "j")) && !InboxPresence.isAt(.job("j"), InboxShown(tile: "apps/w")))
        #expect(InboxPresence.isAt(.page(.partitions), InboxShown(page: .partitions)))
        #expect(InboxPresence.isAt(.terminal("t1"), InboxShown(terminal: "t1")) && !InboxPresence.isAt(.terminal("t1"), InboxShown(session: "t1")))
        #expect(!InboxPresence.isAt(.workspaceAgent(.needs), InboxShown()) && !InboxPresence.isAt(.workspace, InboxShown(tile: "x")))
    }

    /// With `inbox/1` alone (`stands` false) being there reads every unread row.
    @Test func openingAPlaceReadsItsRows() {
        let rows = [InboxRow(id: "n_1", tile: "apps/agent", link: "c/apps/agent/#c=42"),
                    InboxRow(id: "n_2", tile: "apps/agent", link: "c/apps/agent/#c=43"),
                    InboxRow(id: "n_3", tile: "apps/agent", link: "c/apps/agent/#c=42", state: .read),
                    InboxRow(id: "n_4", sender: "xbin", link: "agent/s1"),
                    InboxRow(id: "n_5", tile: "apps/agent", link: "c/apps/agent/")]
        #expect(InboxPresence.toRead(InboxShown(tile: "apps/agent", hash: "c=42"), in: rows, stands: false) == ["n_1", "n_5"])
        #expect(InboxPresence.toRead(InboxShown(session: "s1"), in: rows, stands: false) == ["n_4"])
        #expect(InboxPresence.toRead(InboxShown(), in: rows, stands: false).isEmpty)
    }

    /// With `inbox/2` a row that isn't quiet is told of once (it is opened,
    /// and stands), or every sweep would tell of it again.
    @Test func beingAtAPlaceTellsOnce() {
        let rows = [InboxRow(id: "n_new", tile: "apps/agent", link: "c/apps/agent/#c=42"),
                    InboxRow(id: "n_opened", tile: "apps/agent", link: "c/apps/agent/#c=42", opened: 5),
                    InboxRow(id: "n_quiet", tile: "apps/agent", link: "c/apps/agent/#c=42", level: .quiet),
                    InboxRow(id: "n_quiet_seen", tile: "apps/agent", link: "c/apps/agent/#c=42", level: .quiet, opened: 5),
                    InboxRow(id: "n_else", tile: "apps/agent", link: "c/apps/agent/#c=43")]
        let there = InboxShown(tile: "apps/agent", hash: "c=42")
        #expect(InboxPresence.toRead(there, in: rows, stands: true) == ["n_new", "n_quiet", "n_quiet_seen"])
        #expect(InboxPresence.toRead(link: "c/apps/agent/#c=43", in: rows, stands: true) == ["n_else"])
        // …and drawn so before xbind answers: nothing is left to tell but what stands unopened
        var m = InboxMirror()
        m.apply(list: rows, counts: InboxCounts(), seq: 1)
        m.open(["n_new", "n_quiet", "n_quiet_seen"], stands: true, at: 9)
        #expect(m.rows["n_new"]?.state == .unread && m.rows["n_new"]?.opened == 9 && m.rows["n_new"]?.isCounted == true)
        #expect(m.rows["n_quiet"]?.state == .read)
        #expect(InboxPresence.toRead(there, in: m.rows.values, stands: true).isEmpty)
    }

    /// In front of the person: a quiet one makes no banner anywhere; at its
    /// place no banner either, but one that isn't quiet waits in
    /// Notification Center, since being there doesn't end it.
    @Test func presentation() {
        #expect(InboxPresence.presentation(quiet: false, atPlace: false, stands: true) == .banner)
        #expect(InboxPresence.presentation(quiet: true, atPlace: false, stands: true) == .list)
        #expect(InboxPresence.presentation(quiet: false, atPlace: true, stands: true) == .list)
        #expect(InboxPresence.presentation(quiet: true, atPlace: true, stands: true) == .nothing)
        #expect(InboxPresence.presentation(quiet: false, atPlace: true, stands: false) == .nothing, "an older xbind: as before")
        #expect(InboxPresence.presentation(quiet: false, atPlace: false, stands: false) == .banner)
    }
}

@Suite struct InboxSweepTests {
    let t0 = Date(timeIntervalSince1970: 1_000_000)

    func mirror() -> InboxMirror {
        var m = InboxMirror()
        m.apply(list: [InboxRow(id: "n_unread", seq: 1), InboxRow(id: "n_read", state: .read, seq: 2)], counts: InboxCounts(), seq: 5)
        m.put(InboxRow(id: "n_gone", state: .resolved, seq: 6))
        return m
    }

    func d(_ id: String, _ nid: String, app: String = "w", at: TimeInterval = -60) -> InboxDelivered {
        InboxDelivered(identifier: id, app: app, nid: nid, date: t0.addingTimeInterval(at))
    }

    @Test func takesBackWhatWasHandledElsewhere() {
        let delivered = [d("a", "n_unread"), d("b", "n_read"), d("c", "n_gone"), d("e", "n_missing"),
                         d("f", "n_missing", at: 5), d("g", ""), d("h", "n_read", app: "other")]
        let gone = InboxSweepRule.stale(delivered, app: "w", mirror: mirror(), sweptAt: t0)
        // read on the web, resolved, and not live (delivered before the sweep began)
        #expect(Set(gone) == ["b", "c", "e"])
    }

    /// D438: a row that isn't quiet keeps its alert opened, or put away on the
    /// web; done, expired, put away on another phone, or quiet and read: gone.
    @Test func whatStandsKeepsItsAlert() throws {
        var m = InboxMirror()
        func row(_ id: String, _ extra: String) throws -> InboxRow {
            try #require(InboxRow(json: try JSONValue(parsing: Data(#"{"id":"\#(id)","sender":"tile","tile":"apps/x","seq":2,\#(extra)}"#.utf8))))
        }
        let rows = [try row("n_opened", #""state":"unread","opened":5"#), try row("n_web", #""state":"unread","away":{"web":7}"#),
                    try row("n_quiet", #""state":"read","level":"quiet""#)]
        m.apply(list: rows, counts: InboxCounts(), seq: 2)
        for r in [try row("n_done", #""state":"resolved""#), try row("n_late", #""state":"expired""#), try row("n_phone", #""state":"dismissed","away":{"app":7},"via":"device:b""#)] { m.put(r) }
        let ids = ["n_opened", "n_web", "n_quiet", "n_done", "n_late", "n_phone"]
        let gone = InboxSweepRule.stale(ids.map { d($0, $0) }, app: "w", mirror: m, sweptAt: t0)
        #expect(Set(gone) == ["n_quiet", "n_done", "n_late", "n_phone"])
        #expect(ids.map { InboxTaken(m.end($0)) } == [.cleared, .cleared, .read, .done, .expired, .dismissed])
        #expect(m.rows["n_web"]?.away == InboxAway(web: 7) && m.rows["n_web"]?.isCounted == true, "put away on the web: it still counts here")
    }

    @Test func nothingWithoutAFullRead() {
        var m = InboxMirror()
        m.put(InboxRow(id: "n_read", state: .read, seq: 2))
        #expect(InboxSweepRule.stale([d("e", "n_missing"), d("b", "n_read")], app: "w", mirror: m, sweptAt: t0) == ["b"],
                "a mirror that never held every live row can't say a row is gone")
    }

    @Test func clearingNamesRows() {
        #expect(InboxSweepRule.cleared([d("a", "n_1"), d("b", "n_2"), d("c", "n_1", app: "x"), d("e", "")], app: "w", ids: ["n_1", "n_3"]) == ["a"])
    }
}

@Suite struct InboxBadgeTests {
    @Test func eachThingOnce() {
        let rows = [
            InboxRow(id: "n_1"),                                                    // unread normal: 1
            InboxRow(id: "n_2", level: .important),                                 // unread important: 1
            InboxRow(id: "n_3", level: .quiet),                                     // quiet: 0
            InboxRow(id: "n_4", state: .read),                                      // read: 0
            InboxRow(id: "n_5", sender: "xbin", link: "agent/s1", needs: true),     // stands for session s1
            InboxRow(id: "n_6", sender: "xbin", link: "agent/s1", needs: true, state: .read), // …so does this one
            InboxRow(id: "n_7", sender: "wsagent", link: "xbin/agent#r=0123456789abcdef01234567", needs: true), // request r
            InboxRow(id: "n_8", tile: "apps/agent", link: "c/apps/agent/#c=9", needs: true, state: .read), // a tile's waiting row: 1
            InboxRow(id: "n_9", state: .dismissed),                                 // history: 0
        ]
        let needs: Set<InboxNeed> = [.session("s1"), .request("0123456789abcdef01234567"), .session("s2")]
        // rows: n_1, n_2, n_8 = 3; needs: s1, r, s2 = 3 (s2 has no row yet; s1's two rows are s1)
        #expect(InboxBadge.count(rows: rows, needs: needs, stands: false) == 6)
        #expect(InboxBadge.count(rows: rows, needs: [], stands: false) == 6, "without Needs you: every counted or waiting row (n_1 n_2 n_5 n_6 n_7 n_8)")
        #expect(InboxBadge.count(rows: [], needs: [.session("a")], stands: false) == 1)
        #expect(InboxBadge.count(rows: (0..<20_000).map { InboxRow(id: "n_\($0)") }, needs: [], stands: false) == 9999)
        #expect(InboxBadge.adjusted(server: 4, adjust: 2) == 6 && InboxBadge.adjusted(server: 1, adjust: -3) == 0)
    }

    /// D438: the phones' own count is xbind's. A request whose alert the
    /// person put away here isn't on the badge, though Needs you lists it; an
    /// opened one is; what has no row is added.
    @Test func thePhonesOwnCount() {
        let opened = InboxRow(id: "n_1", opened: 5), quiet = InboxRow(id: "n_2", level: .quiet), waits = InboxRow(id: "n_3", level: .quiet, needs: true)
        #expect(InboxBadge.count(rows: [opened, quiet, waits], needs: [], stands: true) == 2)
        #expect(InboxBadge.count(rows: [], needs: [.session("s1"), .request("r")], stands: true) == 0, "both put away here")
        #expect(InboxBadge.count(rows: [], needs: [.session("s1")], stands: false) == 1, "an xbind before it: Needs you's own")
        #expect(InboxBadge.count(rows: [opened], needs: [.other("signin:s2")], stands: true) == 2, "no row says a sign-in waits")
        let two = [InboxRow(id: "a", link: "agent/s1", needs: true), InboxRow(id: "b", link: "agent/s1", needs: true)]
        #expect(InboxBadge.count(rows: two, needs: [.session("s1")], stands: true) == InboxCounts.of(two).badge)
    }

    /// Woken by a swipe with no connection and nothing read: the last count
    /// less what was put away, and the next push's less the same.
    @Test func theBadgeWithNothingRead() {
        func a(_ row: String, counted: Bool = true, id: String = "") -> PhoneAlert { PhoneAlert(id: id.isEmpty ? row : id, app: "w", row: row, at: 0, counted: counted) }
        let after = InboxBadge.putAway([a("n_1"), a("n_1", id: "again"), a("n_2"), a("n_q", counted: false)], count: 5, adjust: 1)
        #expect(after.count == 3 && after.adjust == -1)
        #expect(InboxBadge.adjusted(server: 5, adjust: after.adjust) == 4)
        #expect(InboxBadge.putAway([a("n_1"), a("n_2")], count: 1, adjust: 0).count == 0)
    }

    /// Five sent at once and handed over in another order: the newest one's count stands.
    @Test func pushesOutOfOrder() {
        let a = "n_06hbquovgg001rbi0ur0", b = "n_06hbquovl00009ka7glg"
        #expect(InboxBadge.isOutdated(row: a, count: 1, newest: b) && !InboxBadge.isOutdated(row: b, count: 1, newest: a))
        #expect(!InboxBadge.isOutdated(row: a, count: 2, newest: b), "sent again: when, its id doesn't say")
        #expect(!InboxBadge.isOutdated(row: a, count: 1, newest: a) && !InboxBadge.isOutdated(row: a, count: 1, newest: ""))
        #expect(!InboxBadge.isOutdated(row: a, count: 0, newest: b), "an older xbind's")
    }

    /// An alert that carries a 0 empties Notification Center.
    @Test func anAlertNeverCarriesNone() {
        #expect(InboxBadge.carried(0) == nil && InboxBadge.carried(-1) == nil && InboxBadge.carried(1) == 1 && InboxBadge.carried(20_000) == 9999)
    }

    @Test func needsOfRows() {
        #expect(InboxNeed.of(InboxRow(id: "n", link: "agent/s1", needs: true)) == .session("s1"))
        #expect(InboxNeed.of(InboxRow(id: "n", link: "agent/s1")) == nil, "only a waiting row stands for a need")
        #expect(InboxNeed.of(InboxRow(id: "n", link: "xbin/agent#cs=0123456789abcdef01234567", needs: true)) == .changeset("0123456789abcdef01234567"))
        #expect(InboxNeed.of(InboxRow(id: "n", link: "xbin/agent#c=4", needs: true)) == nil)
        // the section leaves out what Needs you lists above it
        let rows = [InboxRow(id: "a", link: "agent/s1", needs: true), InboxRow(id: "b", link: "c/apps/x/", needs: true), InboxRow(id: "c")]
        #expect(InboxList.shown(rows, needs: [.session("s1")]).map(\.id) == ["b", "c"])
    }
}

@Suite struct InboxListTests {
    /// What waits, then what to know, then what finished; in each the
    /// important first, then the newest. Opened or not they keep their place.
    @Test func threeParts() {
        let rows = [
            InboxRow(id: "done", tile: "apps/agent", level: .quiet, updated: 90),
            InboxRow(id: "know", tile: "apps/cal", opened: 60, updated: 50),
            InboxRow(id: "waits", tile: "apps/agent", needs: true, updated: 10),
            InboxRow(id: "urgent", tile: "apps/agent", level: .important, needs: true, updated: 5),
            InboxRow(id: "alarm", tile: "apps/cal", level: .important, updated: 1),
            InboxRow(id: "read", tile: "apps/cal", state: .read, updated: 99), // (an older xbind's)
        ]
        let p = InboxList.parts(rows)
        #expect(p.map(\.sort) == [.waits, .know, .finished])
        #expect(p.map { $0.rows.map(\.id) } == [["urgent", "waits"], ["alarm", "know", "read"], ["done"]])
        #expect(InboxList.parts([]).isEmpty && InboxList.parts([rows[0]]).map(\.sort) == [.finished])
        #expect(InboxWords.source("apps/my-cal") == "My cal" && InboxWords.source("wsagent") == "Your workspace agent"
                && InboxWords.source("apps/x", title: "Calendar") == "Calendar")
    }

    /// History: how each ended, and where.
    @Test func howItEnded() {
        func ended(_ s: InboxState, via: String = "", away: InboxAway = InboxAway(), level: InboxLevel = .normal) -> [String] {
            InboxWords.ended(InboxRow(id: "n", level: level, state: s, away: away, via: via), device: "me", noun: .iPhone)
        }
        #expect(ended(.dismissed, via: "device:me", away: InboxAway(app: 5)) == ["Dismissed on this iPhone", "Still on the web"])
        #expect(ended(.dismissed, via: "device:me", away: InboxAway(web: 4, app: 5)) == ["Dismissed on this iPhone"])
        #expect(ended(.dismissed, via: "device:other", away: InboxAway(web: 4, app: 5)) == ["Dismissed on another device"])
        #expect(ended(.dismissed, via: "web", level: .quiet) == ["Dismissed on the web"])
        #expect(ended(.dismissed, via: "auto", level: .quiet) == ["Expired"])
        #expect(ended(.dismissed) == ["Dismissed"] && ended(.resolved, via: "source") == ["Done"] && ended(.expired) == ["Expired"])
    }

    @Test func words() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        var utc = Calendar(identifier: .gregorian)
        utc.timeZone = TimeZone(identifier: "UTC")!
        let at = Int64(now.timeIntervalSince1970)
        #expect(InboxWords.ago(at - 10, now: now) == "now" && InboxWords.ago(at - 300, now: now) == "5m")
        #expect(InboxWords.ago(at - 3 * 3600, now: now) == "3h" && InboxWords.ago(at - 2 * 86400, now: now) == "2d")
        #expect(InboxWords.ago(at - 10 * 86400, now: now, calendar: utc) == "Jan 5")
        #expect(InboxWords.ago(at - 30 * 86400, now: now, calendar: utc) == "Dec 16 2026", "another year: with it")
        #expect(InboxWords.ago(0, now: now) == "")
        #expect(InboxWords.quietHours(nil).value == "Not set")
        let q = InboxWords.quietHours(InboxPrefs.QuietHours(from: "22:00", to: "07:00", tz: ""))
        #expect(q.value == "22:00–07:00 UTC" && q.note.contains("don't follow them yet"))
        #expect(InboxWords.spoken(InboxRow(id: "x", level: .important, needs: true)) == "New, Important, needs you")
        #expect(InboxWords.spoken(InboxRow(id: "x", opened: 4)) == "Opened" && InboxWords.spoken(InboxRow(id: "x", state: .read)) == "Opened")
        #expect(InboxWords.cap("normal").name == "Up to normal" && InboxWords.cap("all").name == "All" && InboxWords.cap("off").name == "Off")
        // no middot anywhere the inbox draws
        for s in [InboxWords.historyFooter, InboxWords.quietHours(nil).note, InboxWords.cap("quiet").means, q.value] { #expect(!s.contains("·")) }
    }
}

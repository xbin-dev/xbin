import Foundation
import Testing
@testable import XbinCore

/// The workspace agent's requests that wait at once as one approval (D372):
/// web/agent-group-words.js's cases (hack/agent-group.test.mjs), the same
/// thirteen calls, through the Swift port.
@Suite struct DelegationGroupTests {
    /// (each request's id given: the tests run side by side)
    static func call(_ id: String, _ tile: String, _ method: String, _ target: String, _ body: String = "", extra: [String: JSONValue] = [:],
                     readWeb: Bool = false) -> DelegateRequest {
        var o: [String: JSONValue] = ["id": .string(id), "state": "pending", "kind": "call", "tile": .string(tile), "method": .string(method),
                                      "target": .string(target), "body": .string(body), "bodyShown": true, "bodySize": .int(Int64(body.utf8.count)),
                                      "preview": ["tile": ["path": .string(tile), "name": .string(String(tile.split(separator: "/").last ?? ""))],
                                                  "readWeb": .bool(readWeb)]]
        for (k, v) in extra { o[k] = v }
        return DelegateRequest(json: .object(o))!
    }

    static func thirteen(webAt: Set<Int> = []) -> [DelegateRequest] {
        var out = (0..<10).map { i in call("r\(i + 1)", "apps/mail", "POST", "/api/apps/mail/drafts/\(i < 3 ? "send" : String(i))", "{\"n\":\(i)}", readWeb: webAt.contains(i)) }
        out += [call("r11", "apps/notes", "PUT", "/api/apps/notes/a", "{}"), call("r12", "apps/notes", "PUT", "/api/apps/notes/b", "{}"),
                call("r13", "apps/notes", "DELETE", "/api/apps/notes/c")]
        return out
    }

    let arm = DelegationGroup.armMs

    @Test func whatGoesIn() {
        let rs = Self.thirteen()
        var odd = ["session", "message", "mcp", "web", "template", "end"].map { Self.call("o-" + $0, "apps/x", "POST", "/a", extra: ["kind": .string($0)]) }
        odd += [Self.call("o1", "apps/x", "POST", "/api/apps/x/b", extra: ["bodyBinary": true]), Self.call("o2", "apps/x", "POST", "/a", extra: ["state": "approved"]),
                Self.call("o3", "", "POST", "/api/xbin/x")]
        for r in odd { #expect(!DelegationGroup.groupable(r), "\(r.kind) \(r.state) \(r.tilePath)") }
        #expect(DelegationGroup.group(rs + odd).count == 13)
        #expect(DelegationGroup.group([rs[0]] + odd).isEmpty, "one plain request is its own sheet")
    }

    @Test func tickedHeldWarned() {
        let long = Self.call("l1", "apps/mail", "POST", "/api/apps/mail/x", String(repeating: "a", count: DelegationGroup.inlineMax + 1))
        let multi = Self.call("l2", "apps/mail", "POST", "/api/apps/mail/y", "a\nb")
        let hidden = Self.call("l3", "apps/mail", "POST", "/api/apps/mail/z", "ok", extra: ["summary": "send \u{202E}it"])
        let short = Self.call("l4", "apps/mail", "POST", "/api/apps/mail/s", "{\"a\":1}")
        #expect(DelegationGroup.line(short).hold.isEmpty)
        #expect(!DelegationGroup.line(long).hold.isEmpty && !DelegationGroup.line(multi).hold.isEmpty)
        #expect(DelegationGroup.line(long, opened: true).hold.isEmpty, "opened: its whole body is on screen")
        let all = [short, long, multi, hidden]
        var st = DelegationGroup.Memory()
        var v = DelegationGroup.view(all, &st, now: 0)
        let by = Dictionary(uniqueKeysWithValues: v.rows.map { ($0.id, $0) })
        #expect(by[short.id]!.ticked)
        #expect(!by[long.id]!.ticked && by[long.id]!.held)
        #expect(!by[hidden.id]!.ticked && by[hidden.id]!.line.caution.contains("hidden characters"))
        st.ticks[long.id] = true // a tick on a held line does nothing
        v = DelegationGroup.view(all, &st, now: arm * 2)
        #expect(!v.allowIds.contains(long.id))
        st.open.insert(long.id) // opened: it may be allowed, and Allow waits again
        v = DelegationGroup.view(all, &st, now: arm * 2 + 1)
        #expect(!v.allowArmed)
        v = DelegationGroup.view(all, &st, now: arm * 4)
        #expect(v.allowIds == [short.id, long.id])
    }

    @Test func standingChoices() {
        var rs = Self.thirteen()
        var st = DelegationGroup.Memory()
        var v = DelegationGroup.view(rs, &st, now: 0)
        #expect(v.calls.count == 1 && v.calls[0].ids == ["r1", "r2", "r3"] && v.calls[0].via == "r1")
        #expect(v.tiles.map { [$0.key, String($0.count), $0.via] } == [["tile:apps/mail", "10", "r1"], ["tile:apps/notes", "3", "r11"]])
        #expect(!v.tiles[0].armed)
        v = DelegationGroup.view(rs, &st, now: arm)
        #expect(v.tiles[0].armed && v.allowCount == 13)
        #expect(DelegationGroup.Words.heading(13, tiles: v.tileCount) == "Your agent asks for 13 changes in 2 tiles")
        // a late arrival on a tile: its choice and Allow wait again; it is marked new
        rs.append(Self.call("r14", "apps/notes", "PUT", "/api/apps/notes/d", "{}"))
        v = DelegationGroup.view(rs, &st, now: arm + 10)
        #expect(v.rows.last!.late && !v.allowArmed && !v.tiles[1].armed)
        #expect(v.tiles[0].armed, "the other tile's choice stands")
    }

    @Test func theTailOfTheBurstIsNotLate() {
        // thirteen filed at once, drawn over a few frames: the last a frame after the twelve, or a breath before armMs, is not new
        for at in [1016.0, 1000 + arm - 1] {
            let rs = Self.thirteen()
            var st = DelegationGroup.Memory()
            _ = DelegationGroup.view(Array(rs.prefix(12)), &st, now: 1000)
            let v = DelegationGroup.view(rs, &st, now: at)
            #expect(!v.rows.contains { $0.late }, "the thirteenth at +\(at - 1000) ms")
            #expect(!v.rows[12].armed, "it arms on its own clock all the same")
        }
        let rs = Self.thirteen()
        var st = DelegationGroup.Memory()
        _ = DelegationGroup.view(Array(rs.prefix(12)), &st, now: 1000)
        #expect(DelegationGroup.view(rs, &st, now: 1000 + arm).rows[12].late, "once the group's first lines could be answered, it is")
    }

    @Test func whatEachButtonSends() {
        let r = Self.call("b1", "apps/mail", "POST", "/api/apps/mail/send", "{\"a\":1}")
        #expect(DelegationGroup.onceBody(r) == ["grant": "once", "knows": ["seen-text"], "seen": ["textLen": 7]])
        #expect(DelegationGroup.standingBody(r, .call) == ["grant": "always", "scope": "call", "knows": ["seen-text"], "seen": ["textLen": 7]])
        #expect(DelegationGroup.standingBody(r, .tile, duration: "hour") == ["grant": "hour", "scope": "tile", "knows": ["seen-text"], "seen": ["textLen": 7]])
        #expect(DelegationGroup.onceBody(Self.call("b2", "apps/notes", "DELETE", "/api/apps/notes/c")) == ["grant": "once"])
        #expect(DelegationGroup.Words.allow(0) == "Tick one to allow" && DelegationGroup.Words.deny(3, all: false) == "Deny 3" && DelegationGroup.Words.deny(0, all: false) == "Deny all")
        #expect(DelegationGroup.Words.alsoAllows(9) == "It also allows the 9 other requests for this tile waiting here.")
        for w in [DelegationGroup.Words.heading(2, tiles: 1), DelegationGroup.Words.unticked(2), DelegationGroup.Words.tile("mail", 3)] { #expect(!w.contains("·")) }
    }

    @Test func readTheWeb() {
        let rs = Self.thirteen(webAt: [2, 4]) // the third "send" and a mail call that read the web
        var st = DelegationGroup.Memory()
        var v = DelegationGroup.view(rs, &st, now: 0)
        #expect(v.rows.count == 13 && v.readWeb)
        #expect(v.rows.filter(\.line.readWeb).map(\.id) == ["r3", "r5"])
        #expect(v.calls[0].via == "r3", "\"this exact action\" goes through the line that read the web")
        #expect(v.tiles[0].via == "r3" && v.tiles[1].via == "r11")
        var st2 = DelegationGroup.Memory()
        #expect(!DelegationGroup.view(Self.thirteen(), &st2, now: 0).readWeb, "no line read the web: no banner")
        // the only line that read the web is held: the choices that cover it wait to be offered
        var held = Self.thirteen()
        held[0] = Self.call("r1", "apps/mail", "POST", "/api/apps/mail/drafts/send", "a\nb", readWeb: true)
        var st3 = DelegationGroup.Memory()
        v = DelegationGroup.view(held, &st3, now: 0)
        #expect(v.calls.isEmpty)
        #expect(v.tiles.map(\.key) == ["tile:apps/notes"])
    }
}

/// What comes back (D372): a request a standing approval swept reads so; the log's two new classes in the web's words
/// (agent-chrome-words.js DECISION_WORDS — not in delegation-words.json, which sits at its size cap).
@Suite struct DelegationSweptTests {
    @Test func sweptAndLogged() throws {
        let r = try #require(DelegateRequest(json: ["id": "r1", "state": "approved", "kind": "call", "tile": "apps/mail", "method": "POST",
                                                    "target": "/api/apps/mail/x", "grant": "once", "under": "approval:ap_1"]))
        #expect(r.under == "approval:ap_1")
        #expect(DelegationWords.settled(r) == "Allowed by your standing approval")
        #expect(DelegationWords.decisionWords["covered"] == "Your standing approval allowed a request that was waiting")
        #expect(DelegationWords.decisionWords["voided"] == "Taking an approval back cancelled a request it had allowed")
    }
}

import Foundation
import XbinCore

// `-XbinAgentDemo several`: a tile agent's start on six tiles (two of them
// others can change, another agent on one), one more tile for a session it
// has open, and a plan with a start on three — answered as xbind answers
// them (docs/protocol/delegation.md §A start on several tiles): read again
// for the tiles left ticked, refused for an approve that doesn't say it drew
// them, started on exactly those it names.

#if DEBUG
enum AgentDemoSeveral {
    private static func parsed(_ s: String) -> [String: JSONValue] { (try? JSONValue(parsing: s))?.objectValue ?? [:] }

    private static let harnesses = #"""
    {"harnesses":[
     {"id":"claude","name":"Claude Code","defaultMode":"auto","modelsKnown":true,"signIn":"needed","signInId":"si_1","net":"internet","netLabel":"internet",
      "modes":[{"id":"auto","name":"Auto","asks":false},{"id":"default","name":"Manual","asks":true}],"models":[{"id":""},{"id":"opus","from":"preference"},{"id":"sonnet"}]},
     {"id":"xbin","name":"xbin Agent","defaultMode":"auto","modelsKnown":true,"noSignIn":true,"signIn":"connector","net":"internet","netLabel":"internet",
      "modes":[{"id":"auto","name":"Work without asking","asks":false}],"models":[{"id":""}]}]}
    """#
    private static let bobs = #"{"tile":"apps/shop","name":"Shop","basis":"tb_shop","ownerKind":"person","owner":"bob","ownerName":"Bob B.","editors":["bob","carol"],"names":{"carol":"Carol C."},"allowed":true}"#
    private static let sales = #"{"tile":"crm/leads","name":"Leads","basis":"tb_leads","ownerKind":"org","owner":"sales","editors":["carol","dave"],"names":{"carol":"Carol C."},"past":["erin"],"allowed":true}"#
    private static let prompt = #"Goal: orders carry the customer as {id, name} instead of a name alone.\n\nChange the API in orders, and everything that reads it.\nDone when: each tile's tests pass and the shop shows an order made before the change."#

    /// A UI test's knob (`-XbinAgentDemoLongBrief 270`): that many lines more in the first start's brief, 66 characters each.
    private static let long = (0..<UserDefaults.standard.integer(forKey: "XbinAgentDemoLongBrief")).map { #"\nStep \#($0 + 1): read what the tile keeps, and change how it is written."# }.joined() // (that many lines)

    /// The requests that wait, the oldest first.
    static func requests(now: Date) -> [[String: JSONValue]] {
        let six = #"""
        {"id":"rq_six","user":"ana","agent":"xbin/wsagent","kind":"session","method":"POST","target":"xbin/term/sessions","tile":"apps/orders",
         "tiles":["apps/orders","apps/invoices","apps/shop","apps/stock","crm/leads","lib/items"],"body":"{}","bodyShown":true,"bodySize":2,
         "summary":"The order's customer changes shape, so all six have to change together.","state":"pending",
         "preview":{"class":"act","session":{"tile":"apps/orders","provider":"claude","providerName":"Claude Code","mode":"auto","asks":false,"net":"internet","netLabel":"internet","api":true,"model":"opus",
          "prompt":"\#(prompt)\#(long)","briefBy":"agent","signIn":"needed","signInId":"si_1","signInWithStart":true,"signInTrust":{"tile":"apps/shop","basis":"tb_shop","ownerKind":"person","owner":"bob","editors":["bob","carol"],"allowed":true,"tiles":[\#(bobs),\#(sales)]},"from":{"harness":"preference","model":"preference","mode":"default"},
          "home":{"mode":"fresh","trust":{"tile":"apps/shop","basis":"tb_shop","ownerKind":"person","owner":"bob","editors":["bob","carol"],"allowed":true,"tiles":[\#(bobs),\#(sales)]}},
          "choices":\#(harnesses),
          "tiles":[{"tile":"apps/orders","name":"Orders","level":"write","owner":"user:ana","reason":"it owns the order and its API","first":true},
           {"tile":"apps/invoices","name":"Invoices","level":"write","owner":"user:ana","reason":"it prints the customer's name on each invoice"},
           {"tile":"apps/shop","name":"Shop","level":"write","owner":"user:bob","others":["bob","carol"],"reason":"it creates orders"},
           {"tile":"apps/stock","name":"Stock","level":"write","owner":"user:ana","working":1,"reason":"it reads open orders at night"},
           {"tile":"crm/leads","name":"Leads","level":"write","owner":"org:sales","others":["carol","dave"],"reason":"it links a lead to its orders"},
           {"tile":"lib/items","name":"Items","level":"write","owner":"user:ana","reason":"the shared order type lives there"}]}}}
        """#
        let more = #"""
        {"id":"rq_more","user":"ana","agent":"xbin/wsagent","kind":"session","method":"POST","target":"xbin/term/sessions","tile":"apps/orders",
         "tiles":["apps/orders","apps/reports","apps/shop"],"body":"{}","bodyShown":true,"bodySize":2,"summary":"Reports reads the old shape too.","state":"pending",
         "preview":{"class":"act","session":{"tile":"apps/orders","provider":"claude","providerName":"Claude Code","mode":"auto","asks":false,"net":"internet","netLabel":"internet","api":true,"model":"opus",
          "prompt":"Reports reads orders as well: change it the same way.","briefBy":"agent","choices":\#(harnesses),
          "continue":{"session":"ts_1","provider":"claude","providerName":"Claude Code","mode":"auto","asks":false,"model":"opus","net":"internet","netLabel":"internet","api":true,"started":"2026-12-29T09:12:00Z","tiles":["apps/orders","apps/shop"],"adds":["apps/reports"]},
          "tiles":[{"tile":"apps/orders","name":"Orders","level":"write","owner":"user:ana","first":true,"has":true},
           {"tile":"apps/reports","name":"Reports","level":"write","owner":"user:ana","reason":"it sums orders by customer"},
           {"tile":"apps/shop","name":"Shop","level":"write","owner":"user:bob","others":["bob","carol"],"trusted":true,"has":true}]}}}
        """#
        return [six, more].enumerated().map { i, s in
            var r = parsed(s)
            r["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(Double(-240 + i * 60))))
            r["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(86_400 - 240)))
            return r
        }
    }

    static func plan(now: Date) -> [String: JSONValue] {
        var c = parsed(#"""
        {"id":"pl_several","user":"ana","agent":"xbin/wsagent","plan":true,"title":"Orders with a customer id","state":"proposed","items":[
         {"n":1,"kind":"tile.create","args":{"path":"apps/customers"},"line":"Create the tile apps/customers","beforeText":"nothing at apps/customers","afterText":"apps/customers, owned by you","why":"One place for the customer."},
         {"n":2,"kind":"agent.start","args":{"tile":"apps/orders"},"line":"Start Claude Code on apps/orders and 2 more tiles","why":"They share the order.",
          "start":{"tile":"apps/orders","provider":"claude","providerName":"Claude Code","mode":"auto","asks":false,"net":"internet","netLabel":"internet","api":true,"model":"opus","prompt":"Goal: orders carry a customer id.","briefBy":"agent",
           "tiles":[{"tile":"apps/orders","name":"Orders","level":"write","first":true},{"tile":"apps/shop","name":"Shop","level":"write","others":["bob","carol"],"reason":"it creates orders"},
            {"tile":"lib/items","name":"Items","level":"write","reason":"the shared order type lives there"}]}}]}
        """#)
        c["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(-60)))
        c["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(7 * 86_400 - 60)))
        return c
    }

    /// The tiles a `GET …?tiles=` names ([] none).
    static func asked(_ path: String) -> [String] {
        (URLComponents(string: path)?.queryItems ?? []).filter { $0.name == "tiles" }.compactMap(\.value)
    }

    /// A UI test's knob (`-XbinAgentDemoReadFails YES`): the first such read is refused.
    @MainActor static func failsOnce() -> Bool {
        guard UserDefaults.standard.bool(forKey: "XbinAgentDemoReadFails"), !failed else { return false }
        failed = true
        return true
    }
    @MainActor private static var failed = false

    /// `r` as it would be on `left` of its tiles.
    static func on(_ left: [String], _ r: [String: JSONValue]) -> [String: JSONValue] {
        guard !left.isEmpty, var p = r["preview"]?.objectValue, var s = p["session"]?.objectValue else { return r }
        let rows = s["tiles"]?.arrayValue ?? []
        func has(_ t: JSONValue) -> Bool { left.contains(t["tile"]?.stringValue ?? "") }
        s["tiles"] = .array(rows.filter(has))
        let out = rows.filter { !has($0) }.compactMap { $0["tile"]?.stringValue }
        if !out.isEmpty { s["leftOut"] = ["tiles": .array(out.map { .string($0) }), "line": .string("ana left \(out.joined(separator: ", ")) out of this session: you can't change \(out.count == 1 ? "it" : "them"). Where the work needed \(out.count == 1 ? "it" : "them"), say so in your report.")] }
        if var home = s["home"]?.objectValue, var q = home["trust"]?.objectValue {
            let open = (q["tiles"]?.arrayValue ?? []).filter(has)
            q["tiles"] = .array(open)
            home["trust"] = open.isEmpty ? nil : .object(q)
            s["signInTrust"] = open.isEmpty ? .null : .object(q)
            if open.isEmpty { home["mode"] = "own" }
            s["home"] = .object(home)
        }
        p["session"] = .object(s)
        var o = r
        o["preview"] = .object(p)
        return o
    }

    /// Why an approve of a start on several decides nothing (nil: it may).
    static func refusal(_ r: [String: JSONValue], _ body: JSONValue) -> (status: Int, body: JSONValue)? {
        let rows = r["preview"]?["session"]?["tiles"]?.arrayValue ?? []
        guard rows.count > 1 else { return nil }
        guard (body["knows"]?.arrayValue ?? []).contains("tiles") else {
            return (409, ["error": "this start is on several tiles: open it where each of them is shown", "review": true])
        }
        let left = (body["tiles"]?.arrayValue ?? []).compactMap(\.stringValue)
        guard let first = rows.first?["tile"]?.stringValue, left.contains(first), left.allSatisfy({ t in rows.contains { $0["tile"]?.stringValue == t } }) else {
            return (400, ["error": "the tiles aren't the ones this start asks for"])
        }
        return nil
    }
}
#endif

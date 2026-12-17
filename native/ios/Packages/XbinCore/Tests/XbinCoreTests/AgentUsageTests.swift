import Foundation
import Testing
@testable import XbinCore

/// AgentUsageWords is a port of web/agent-usage-words.js (D360): the vectors
/// are that module's own output over a corpus of GET /agent/usage snapshots
/// (native/tools/usage-words.mjs; `make js-test` fails while they are stale)
/// — Settings → Coding agents and the agent screen's header say exactly what
/// the web says.
@Suite struct AgentUsageTests {
    let v: JSONValue
    let now: Date

    init() throws {
        v = try Resources.json("usage-words.json")
        now = Date(timeIntervalSince1970: (v["now"]?.doubleValue ?? 0) / 1000)
    }

    private func snap(_ name: JSONValue?) -> AgentUsage? {
        guard let n = name?.stringValue else { return nil }
        return v["snaps"]?[n].flatMap { AgentUsage(json: $0) }
    }

    private func meter(_ j: JSONValue?) -> AgentUsageWords.Meter? {
        guard let j, !j.isNull else { return nil }
        return AgentUsageWords.Meter(pool: j["pool"]?.stringValue ?? "", id: j["id"]?.stringValue ?? "", label: j["label"]?.stringValue ?? "",
                                     amount: j["amount"]?.stringValue ?? "", fill: j["fill"].flatMap { $0.isNull ? nil : $0.doubleValue },
                                     tone: j["tone"]?.stringValue ?? "", reset: j["reset"]?.stringValue ?? "")
    }

    private func exceeded(_ j: JSONValue?) -> (text: String, reset: String)? {
        guard let j, !j.isNull else { return nil }
        return (j["text"]?.stringValue ?? "", j["reset"]?.stringValue ?? "")
    }

    @Test func words() {
        let w = v["words"]
        #expect(AgentUsageWords.tokenPlan == w?["tokenPlan"]?.stringValue)
        #expect(AgentUsageWords.tokenNoUsage == w?["tokenNoUsage"]?.stringValue)
        #expect(AgentUsageWords.keyNoUsage == w?["keyNoUsage"]?.stringValue)
        #expect(AgentUsageWords.noUsageYet == w?["noUsageYet"]?.stringValue)
        #expect(AgentUsageWords.signedOut == w?["signedOut"]?.stringValue)
        #expect(AgentUsageWords.exceeded == w?["exceeded"]?.stringValue)
        #expect(AgentUsageWords.showEmail == w?["showEmail"]?.stringValue)
        #expect(AgentUsageWords.showEmailAbout == w?["showEmailAbout"]?.stringValue)
        #expect(AgentUsageWords.usageTitle == w?["usageTitle"]?.stringValue)
    }

    /// Every row Settings draws: a snapshot (or none), the sign-in's kind, the email shown or not.
    @Test func rows() throws {
        let rows = try #require(v["rows"]?.arrayValue)
        #expect(rows.count >= 20)
        for r in rows {
            let want = try #require(r["view"])
            let got = AgentUsageWords.row(snap(r["snap"]), kind: r["kind"]?.stringValue ?? "", showEmail: r["showEmail"]?.boolValue ?? true, now: now)
            let id = "\(r["snap"]?.stringValue ?? "none") \(r["kind"]?.stringValue ?? "") \(r["showEmail"]?.boolValue ?? true)"
            #expect(got.plan == want["plan"]?.stringValue, "\(id): plan")
            #expect(got.account == want["account"]?.stringValue, "\(id): account")
            #expect(got.note == want["note"]?.stringValue, "\(id): note")
            #expect(got.seen == want["seen"]?.stringValue, "\(id): seen")
            #expect(got.meters == (want["meters"]?.arrayValue ?? []).compactMap { meter($0) }, "\(id): meters")
            let e = exceeded(want["exceeded"])
            #expect(got.exceeded?.text == e?.text && got.exceeded?.reset == e?.reset, "\(id): exceeded")
            #expect(!got.plan.contains("·") && !got.note.contains("·"))
        }
    }

    @Test func headers() throws {
        for h in try #require(v["headers"]?.arrayValue) {
            let got = AgentUsageWords.header(snap(h["snap"]), now: now)
            let want = h["view"]
            let id = h["snap"]?.stringValue ?? "none"
            guard let want, !want.isNull else { #expect(got == nil, "\(id): nothing to say"); continue }
            #expect(got?.plan == want["plan"]?.stringValue, "\(id): plan")
            #expect(got?.meter == meter(want["meter"]), "\(id): meter")
            #expect(got?.seen == want["seen"]?.stringValue, "\(id): seen")
            let e = exceeded(want["exceeded"])
            #expect(got?.exceeded?.text == e?.text && got?.exceeded?.reset == e?.reset, "\(id): exceeded")
        }
    }

    @Test func times() throws {
        for s in try #require(v["spans"]?.arrayValue) {
            #expect(AgentUsageWords.span((s["ms"]?.doubleValue ?? 0) / 1000) == s["words"]?.stringValue)
        }
        for w in try #require(v["windows"]?.arrayValue) {
            #expect(AgentUsageWords.window(w["window"]?.stringValue ?? "") == w["words"]?.stringValue, "\(w["window"]?.stringValue ?? "")")
        }
        for r in try #require(v["resets"]?.arrayValue) {
            #expect(AgentUsageWords.reset(AgentUsage.date(r["resetsAt"]?.stringValue), now: now) == r["words"]?.stringValue)
        }
        for s in try #require(v["seen"]?.arrayValue) {
            #expect(AgentUsageWords.seen(AgentUsage.ms(s["ms"]), now: now) == s["words"]?.stringValue)
        }
    }

    /// The wire: the route's list and its session answer, a 403's none.
    @Test func wire() throws {
        let list = AgentUsage.list(try JSONValue(parsing: Data(#"{"usage":[{"key":"home:claude","harness":"claude","source":"home","state":"authenticated","account":{"label":"Claude Max","email":"ada@example.com"},"quota":{"pools":[{"poolId":"plan","meters":[{"meterId":"five_hour","usedPercent":23,"resetsAt":"2026-12-17T15:00:00Z"}]}]},"extra":1},{"harness":"no key"}]}"#.utf8)))
        #expect(list.count == 1 && list[0].account?.email == "ada@example.com" && list[0].pools?.first?.meters.first?.usedPercent == 23)
        let s = AgentUsage.forSession(try JSONValue(parsing: Data(#"{"key":"","usage":null}"#.utf8)))
        #expect(s.key == "" && s.usage == nil)
        #expect(AgentUsage.list(try JSONValue(parsing: Data(#"{"error":"this is a person's own act"}"#.utf8))).isEmpty)
    }

    /// The routes, and the live change on the person's own events socket.
    @Test func routeAndEvent() throws {
        #expect(DelegateRoute.agentUsage.path == "/api/xbin/agent/usage" && DelegateRoute.agentUsage.method == "GET")
        #expect(DelegateRoute.agentUsage(session: "a b").path == "/api/xbin/agent/usage?session=a%20b")
        let e = AppEvent.parse(#"{"type":"agent-usage","data":{"key":"home:claude","harness":"claude","source":"home","account":{"label":"Claude Max","email":"ada@example.com"},"accountAt":1794844000000}}"#)
        guard case .agentUsage(let u)? = e else { Issue.record("not an agent-usage event: \(String(describing: e))"); return }
        #expect(u.key == "home:claude" && u.account?.email == "ada@example.com")
        #expect(AppEvent.parse(#"{"type":"agent-usage","data":{"harness":"claude"}}"#) == .other(type: "agent-usage"))
    }
}

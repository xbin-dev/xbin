import Foundation
import Testing
@testable import XbinCore

/// EndWords is a port of the web chrome's /vendor/agent-end-words.js and of
/// how bx-agent-approve.js sends an end (D321; the app's since D325): the
/// vectors are the web's own output over a corpus (end-words.json,
/// native/tools/delegation-words.mjs --end-words), and the app must say and
/// send exactly the same.
@Suite struct DelegationEndWordsTests {
    let v: JSONValue
    let utc = TimeZone(identifier: "UTC")!

    init() throws { v = try Resources.json("end-words.json") }

    private func s(_ j: JSONValue?, _ k: String) -> String { j?[k]?.stringValue ?? "" }
    private func ints(_ j: JSONValue?) -> [Int] { (j?.arrayValue ?? []).compactMap { $0.intValue.map { Int($0) } } }

    /// Lines that wait for both their ends (D336): what each waits for, its
    /// result's words, the results' line about what waits, and the lines a
    /// review starts ticked — the web's. An `on` this app doesn't know reads
    /// as what the line waits for, never as applied.
    @Test func linesThatWaitForBothEnds() throws {
        let cases = try #require(v["waits"]?.arrayValue)
        #expect(cases.count >= 3)
        for c in cases {
            let cs = try #require(AdminChangeSet(json: c["json"]))
            #expect(PlanWords.waitingWords(cs) == s(c, "waitingWords"), "\(cs.id): what waits for xbin")
            #expect(PlanWords.planTicks(cs) == ints(c["ticks"]), "\(cs.id): ticks")
            let want = c["items"]?.arrayValue ?? []
            #expect(cs.items.count == want.count && !want.isEmpty, "\(cs.id)")
            for (it, w) in zip(cs.items, want) {
                if !it.waitTile.isEmpty { #expect(DelegationWords.waitWhat(it) == s(w, "waitWhat"), "\(cs.id) \(it.n): what it waits for") }
                let r = DelegationWords.resultOf(it)
                #expect(r.word == s(w["result"], "word") && r.text == s(w["result"], "text"), "\(cs.id) \(it.n): \(r)")
            }
        }
        let one = try #require(cases.compactMap { AdminChangeSet(json: $0["json"]) }.first { $0.id == "pl_both_one" })
        #expect(PlanWords.waitingWordsInApp(one) == "1 line waits: xbin applies it by itself once both its tiles declare what you approved. To cancel it, open this review on the web.")
    }

    private func request(_ id: String) throws -> DelegateRequest {
        let all = try #require(v["requests"]?.arrayValue)
        return try #require(all.compactMap { DelegateRequest(json: $0["json"]) }.first { $0.id == id }, "\(id) in the corpus")
    }

    /// The end requests as every request of the words' corpus is checked —
    /// the tile, the title, the heading, what it sends, the Allow's words and
    /// the generic approve body for every choice, the wider words, settled,
    /// asked, the card — and as rows of Needs you.
    @Test func asEveryRequestIs() throws {
        let base = try DelegationWordsTests()
        let cases = try #require(v["requests"]?.arrayValue)
        #expect(cases.count >= 8)
        #expect(v["now"] == base.v["now"], "one clock for both corpora")
        for c in cases {
            try base.checkRequest(c)
            try base.checkCard(c)
        }
        let reqs = cases.compactMap { DelegateRequest(json: $0["json"]) }
        let rows = AgentNeed.rows(requests: reqs, changesets: [], now: base.now, zone: utc)
        let want = v["needs"]?.arrayValue ?? []
        #expect(rows.count == want.count && !rows.isEmpty)
        for (a, b) in zip(rows, want) {
            #expect(a.kind.rawValue == s(b, "kind") && a.id == s(b, "id") && a.title == s(b, "title") && a.parts == (b["parts"]?.arrayValue ?? []).compactMap(\.stringValue), "\(a)")
            #expect(a.deny == "Deny" && a.allow == nil && a.inline == nil && a.decides.isEmpty, "a row denies an end and opens its sheet: \(a)")
        }
    }

    /// Each end of the corpus: its sessions, title, heading, Allow's words
    /// and body for every state of the ticks, and its row — the web's.
    @Test func theWebsWords() throws {
        let end = try #require(v["end"])
        #expect(EndWords.knowsEnd == end["knows"]?.stringValue)
        #expect(EndWords.group == s(end["words"], "group") && EndWords.fact == s(end["words"], "fact") && EndWords.none == s(end["words"], "none"))
        for l in end["labels"]?.arrayValue ?? [] { #expect(EndWords.label(Int(l[0]?.intValue ?? -1)) == l[1]?.stringValue) }
        let cases = try #require(end["cases"]?.arrayValue)
        #expect(cases.count >= 8)
        for c in cases {
            let r = try request(s(c, "id"))
            #expect(r.kind == .end, "\(r.id) is its own kind")
            let rows = EndWords.rows(r, zone: utc)
            let want = c["rows"]?.arrayValue ?? []
            #expect(rows.count == want.count, "\(r.id)")
            for (a, b) in zip(rows, want) {
                #expect(a.id == s(b, "id") && a.tile == s(b, "tile") && a.name == s(b, "name") && a.kind == s(b, "kind") && a.by == s(b, "by"), "\(r.id): \(a)")
                #expect(a.parts == (b["parts"]?.arrayValue ?? []).compactMap(\.stringValue), "\(r.id): \(a.parts)")
            }
            #expect(EndWords.title(r) == s(c, "title") && DelegationWords.needTitle(r) == s(c, "title"), "\(r.id)")
            let h = DelegationWords.heading(r)
            #expect(h.before == s(c["heading"], "before") && h.strong == s(c["heading"], "strong") && h.after == s(c["heading"], "after"), "\(r.id)")
            for t in c["ticks"]?.arrayValue ?? [] {
                let kept = Set((t["kept"]?.arrayValue ?? []).compactMap(\.stringValue))
                let ticked = EndWords.ticked(r, kept: kept)
                #expect(ticked == (t["ticked"]?.arrayValue ?? []).compactMap(\.stringValue), "\(r.id) kept \(kept)")
                #expect(EndWords.label(ticked.count) == s(t, "label"), "\(r.id)")
                // what Allow sends: the web sheet's body to the key — and nothing at all with nothing ticked
                let body = r.isPending ? EndWords.approveBody(r, kept: kept) : nil
                if t["body"]?.isNull ?? true {
                    #expect(body == nil || !r.isPending, "\(r.id): nothing ticked, nothing to send")
                } else if r.isPending {
                    #expect(body == t["body"], "\(r.id) kept \(kept): \(String(describing: body))")
                }
            }
            // a row of Waiting for you only denies it: no Allow there, Review… opens the sheet
            #expect(c["rowAllow"]?.isNull ?? true)
            #expect(RowWords.rowAllow(r) == nil && RowWords.appRowAllow(r) == nil, "\(r.id)")
            #expect(RowWords.rowDeny(kind: "request", review: true, request: r) == s(c, "rowDeny"), "\(r.id)")
        }
    }

    /// The body, spelled out: every one ticked, one unticked, none — exactly
    /// the ids still ticked, `knows: ["end"]`, once; zero is not sendable.
    @Test func onlyWhatWasTicked() throws {
        let r = try request("rq_end")
        #expect(r.isPending && r.isDecidable)
        let all = try #require(EndWords.approveBody(r, kept: []))
        #expect(all == ["grant": "once", "knows": ["end"], "end": ["ts_term1", "ts_term2"]])
        #expect(all.jsonString.contains("\"end\":[\"ts_term1\",\"ts_term2\"]"))
        let one = try #require(EndWords.approveBody(r, kept: ["ts_term1"]))
        #expect(one == ["grant": "once", "knows": ["end"], "end": ["ts_term2"]])
        #expect(EndWords.approveBody(r, kept: ["ts_term1", "ts_term2"]) == nil, "nothing ticked: no body, no approval")
        // a kept id the request doesn't name changes nothing; an id it doesn't name is never sent
        #expect(EndWords.approveBody(r, kept: ["ts_other"]) == all)
        let mixed = try request("rq_end_mixed")
        let ids = EndWords.rows(mixed).map(\.id)
        for k in 0..<ids.count {
            let kept = Set(ids.prefix(k))
            let sent = (EndWords.approveBody(mixed, kept: kept)?["end"]?.arrayValue ?? []).compactMap(\.stringValue)
            #expect(sent == Array(ids.dropFirst(k)), "kept \(kept): \(sent)")
            #expect(Set(sent).isSubset(of: Set(ids)) && Set(sent).isDisjoint(with: kept))
        }
        // no other kind gets an end's body, whatever is passed
        let call = try #require(DelegateRequest(json: ["id": "rq_call", "kind": "call", "state": "pending", "method": "POST", "target": "apps/x/y"]))
        #expect(EndWords.approveBody(call, kept: []) == nil)
        // and what xbind asks of an end it didn't see the ticks of: the generic approve says it knows end, never more
        #expect(DelegationWords.approveBody(r, choice: .tile, duration: "always") == ["grant": "once", "knows": ["end"]])
    }

    /// A decided end: the sessions its person kept (xbind's `ticked`).
    @Test func whatWasKept() throws {
        let used = try request("rq_end_used")
        #expect(used.ticked == ["ts_term2"] && EndWords.keptOf(used) == ["ts_term1"])
        #expect(!used.isPending && !used.isDecidable)
        #expect(EndWords.keptOf(try request("rq_end")).isEmpty)
    }

    /// An OLD app's reading of an end is `unknown` (decided on the web) —
    /// this one's is its own kind; a kind newer still stays unknown.
    @Test func kinds() throws {
        let r = try #require(DelegateRequest(json: ["id": "rq_e", "kind": "end", "state": "pending"]))
        #expect(r.kind == .end && r.isPending)
        let newer = try #require(DelegateRequest(json: ["id": "rq_n", "kind": "end-all", "state": "pending"]))
        #expect(newer.kind == .unknown && !newer.isPending && DelegationWords.allowLabel(newer).isEmpty)
    }

    /// xbind's 409 {review: true} — it still waits, decided only where all of
    /// it is shown — is said as xbind's words, not as gone.
    @Test func reviewRefusal() {
        let r = APIResponse(status: 409, headers: [:], body: Data(#"{"error":"This request needs a look where the sessions it ends are shown, each one: approve it from xbin's sheet on the web","review":true}"#.utf8))
        guard case .failed(let why) = DelegateOutcome.read(r) else { Issue.record("\(DelegateOutcome.read(r))"); return }
        #expect(why.hasPrefix("This request needs a look"))
    }
}

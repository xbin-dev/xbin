import Foundation
import Testing
@testable import XbinCore

/// The app's ports of the web's words for this release's agent features are
/// held to the web's own modules: each vector file is that module's output
/// over a corpus (native/tools/app-words.mjs), and the port must say exactly
/// the same.
@Suite struct TraceWordsTests {
    let v: JSONValue
    init() throws { v = try Resources.json("trace-words.json") }

    private func pairs(_ k: String) -> [(Double?, String)] {
        (v[k]?.arrayValue ?? []).map { ($0[0]?.doubleValue, $0[1]?.stringValue ?? "") }
    }

    @Test func numbers() {
        for (x, want) in pairs("tok") { #expect(TraceFormat.tok(x) == want, "tok \(String(describing: x))") }
        for (x, want) in pairs("dur") { #expect(TraceFormat.dur(x) == want, "dur \(String(describing: x))") }
        for (x, want) in pairs("usd") { #expect(TraceFormat.usd(x) == want, "usd \(String(describing: x))") }
        for (x, want) in pairs("pct") { #expect(TraceFormat.pct(x) == want, "pct \(String(describing: x))") }
        #expect(!pairs("pct").isEmpty)
    }

    @Test func truth() {
        for (k, t) in v["truth"]?.objectValue ?? [:] {
            let got = TraceFormat.truths[k]
            #expect(got?.label == t["label"]?.stringValue && got?.long == t["long"]?.stringValue && got?.tone == t["tone"]?.stringValue, "\(k)")
        }
        #expect(TraceFormat.truths.count == (v["truth"]?.objectValue ?? [:]).count)
        for c in v["truthOf"]?.arrayValue ?? [] {
            let got = TraceFormat.truthOf(c["truth"]?.stringValue ?? "", notes: Int(c["notes"]?.intValue ?? 0))
            #expect(got.label == c["label"]?.stringValue && got.long == c["long"]?.stringValue && got.tone == c["tone"]?.stringValue, "\(c)")
        }
    }

    /// The budget's and the refusal's words (web/trace/views/analyses.js, not exported: said here).
    @Test func analysisWords() {
        #expect(TraceFormat.budget(TraceBudget(calls: 12, tokens: 400_000)) == "up to 12 model calls and 400k prompt tokens")
        #expect(TraceFormat.budget(TraceBudget(calls: 40, tokens: 2_500_000, windows: 4)) == "up to 40 model calls and 2.50M prompt tokens, 4 windows read side by side")
        #expect(TraceFormat.used(TraceBudget(calls: 3, tokens: 12_345), of: TraceBudget(calls: 12, tokens: 1)) == "3 of 12 calls, 12k tokens")
        #expect(TraceFormat.used(nil, of: nil) == "")
    }
}

@Suite struct KeepWordsTests {
    let v: JSONValue
    init() throws { v = try Resources.json("keep-words.json") }

    @Test func words() {
        let k = v["KEEP"], w = v["KEEP_WS"]
        #expect(KeepRequests.name == k?["name"]?.stringValue && KeepRequests.about == k?["about"]?.stringValue)
        #expect(KeepRequests.offWorkspace == k?["offWorkspace"]?.stringValue && KeepRequests.ask == k?["ask"]?.stringValue)
        #expect(KeepRequests.deleteWord == k?["deleteWord"]?.stringValue && KeepRequests.leaveWord == k?["leaveWord"]?.stringValue)
        #expect(KeepRequests.deleted == k?["deleted"]?.stringValue && KeepRequests.offSaid == k?["offSaid"]?.stringValue)
        #expect(KeepRequests.wsName == w?["name"]?.stringValue && KeepRequests.wsAbout == w?["about"]?.stringValue)
        #expect(KeepRequests.wsLabel == w?["label"]?.stringValue && KeepRequests.wsHost == w?["host"]?.stringValue)
    }

    @Test func rules() {
        for c in v["on"]?.arrayValue ?? [] { #expect(KeepRequests.on(c[0]) == c[1]?.boolValue, "\(c)") }
        for c in v["patch"]?.arrayValue ?? [] {
            let got = KeepRequests.patch(c[0], on: c[1]?.boolValue ?? false)
            #expect((got ?? .null) == (c[2] ?? .null), "\(c)")
        }
        for c in v["ws"]?.arrayValue ?? [] { #expect(KeepRequests.workspace(c[0]) == c[1]?.boolValue, "\(c)") }
    }

    @Test func routes() throws {
        #expect(KeepRequests.deleteRequest.method == "DELETE" && KeepRequests.deleteRequest.path == "/api/xbin/agent/requests")
        let put = KeepRequests.setWorkspace(false)
        #expect(put.method == "PUT" && put.path == "/api/xbin/llm/config")
        #expect(try JSONValue(parsing: put.body ?? Data()) == ["sessions": ["keep": false]])
        #expect(KeepRequests.hostLocked(["locks": ["sessions.keep": ["locked": true]]]))
        #expect(KeepRequests.hostLocked(["locks": ["*": ["locked": true]]]))
        #expect(!KeepRequests.hostLocked(["locks": ["sessions.agents": ["locked": true]]]))
    }
}

@Suite struct DismissWordsTests {
    let v: JSONValue
    init() throws { v = try Resources.json("dismiss-words.json") }

    var now: Date { DelegateTime.date(v["now"])! }

    @Test func bound() {
        #expect(NoticeDismiss.max == Int(v["NOTICES"]?["max"]?.intValue ?? 0))
        #expect(NoticeDismiss.days == Int(v["NOTICES"]?["days"]?.intValue ?? 0))
        #expect(NoticeDismiss.renew == Int(v["NOTICES"]?["renew"]?.intValue ?? 0))
    }

    @Test func keys() {
        for c in v["key"]?.arrayValue ?? [] {
            let text = c[0]?.stringValue ?? c[0]?["text"]?.stringValue ?? ""
            #expect(NoticeDismiss.key(text) == c[1]?.stringValue, "\(c)")
        }
    }

    @Test func offers() {
        for c in v["offer"]?.arrayValue ?? [] {
            let b = c[0]
            // the app never draws a notice as a button or with a tone: those have none
            let tone = b?["tone"] != nil || b?["action"] != nil
            let key = tone ? nil : NoticeDismiss.offer(text: b?["text"]?.stringValue ?? "", info: b?["info"]?.boolValue == true)
            let want = c[2]
            #expect(key == want?["key"]?.stringValue, "\(c)")
            if let key { #expect(NoticeDismiss.isDismissed(c[1], key) == want?["hidden"]?.boolValue, "\(c)") }
        }
    }

    @Test func dismissals() {
        for c in v["dismiss"]?.arrayValue ?? [] {
            #expect(NoticeDismiss.dismiss(c[0], key: c[1]?.stringValue ?? "", at: now) == c[2], "\(c[1] ?? .null)")
        }
        for c in v["stale"]?.arrayValue ?? [] {
            #expect(NoticeDismiss.stale(c[0], key: c[1]?.stringValue ?? "", now: now) == c[2]?.boolValue, "\(c)")
        }
        for c in v["norm"]?.arrayValue ?? [] { #expect(JSONValue.object(NoticeDismiss.normalize(c[0])) == c[1], "\(c)") }
    }

    @Test func writes() {
        let none = JSONValue.object(NoticeDismiss.normalize(nil))
        #expect(NoticeDismiss.write(none).method == "DELETE")
        let one = NoticeDismiss.dismiss(nil, key: "x", at: now)
        let put = NoticeDismiss.write(one)
        #expect(put.method == "PUT" && put.path == "/api/xbin/prefs/dismissed")
        // an unknown key keeps the value from being "empty"
        #expect(NoticeDismiss.write(.object(NoticeDismiss.normalize(["later": ["a": "b"]]))).method == "PUT")
    }
}

import Foundation
import Testing
@testable import XbinCore

/// What "Diagnose context" opens and reads (D355): the debugger's address
/// for each target, the trace routes (docs/protocol/trace.md §Transports),
/// and the compact sheet's reading of the shapes.
@Suite struct TraceEntryTests {
    @Test func gate() {
        #expect(TraceFeature.served(Whoami(json: ["features": ["inbox/1", "trace/1"]])))
        #expect(!TraceFeature.served(Whoami(json: ["features": ["inbox/1"]])))
        #expect(!TraceFeature.served(nil))
    }

    @Test func targets() {
        #expect(TraceTarget.session("0123abcd", ended: false) == .session("0123abcd"))
        #expect(TraceTarget.session("0123abcd", ended: true) == .history("0123abcd"))
        #expect(TraceTarget.session("../etc", ended: false) == nil)
        #expect(TraceTarget.session("a/b", ended: false) == nil)
        #expect(TraceTarget.session(nil, ended: false) == nil)
        #expect(TraceTarget.session("0123abcd").base == "/api/xbin/term/sessions/0123abcd/trace")
        #expect(TraceTarget.history("h1").base == "/api/xbin/agent/history/h1/trace")
        #expect(TraceTarget.run(tile: "apps/my agent", run: 12).base == "/api/apps/my%20agent/runs/12/trace")
        #expect(TraceTarget.run(tile: "apps/../x", run: 12).base == nil)
        #expect(TraceTarget.run(tile: "apps/a", run: 0).base == nil)
    }

    @Test func fragments() {
        // xbind's page (web/trace/open.js linkHash): s= or h=, then at=, view=
        #expect(TraceOpen(.session("s1")).pageFragment == "s=s1")
        #expect(TraceOpen(.history("h1"), at: "msg:m40", view: "why").pageFragment == "h=h1&at=msg%3Am40&view=why")
        #expect(TraceOpen(.session("s1"), at: "bogus", view: "Bad View").pageFragment == "s=s1")
        #expect(TraceOpen(.session("s1")).tileFragment == nil)
        // a conversation's own page in debug mode (web/agent-dock-trace.js debugUrl)
        #expect(TraceOpen(.run(tile: "xbin/wsagent", run: 7)).tileFragment == "debug&trace=7")
        #expect(TraceOpen(.run(tile: "apps/agent", run: 7), at: "call:3", view: "inspector").tileFragment == "debug&trace=7&at=call%3A3&view=inspector")
        #expect(TraceOpen(.run(tile: "apps/agent", run: 7)).pageFragment == nil)
        // the page's link keeps its grammar: = and & stay as they are
        #expect(XbindPage.trace.next(fragment: "h=h1&at=msg%3Am40") == "/xbin/trace#h=h1&at=msg%3Am40")
        #expect(XbindPage.trace.path == "/xbin/trace" && XbindPage.trace.feature == "trace/1")
    }

    @Test func routes() throws {
        let t = TraceTarget.session("s1")
        #expect(TraceRoute.head(t)?.path == "/api/xbin/term/sessions/s1/trace/head")
        #expect(TraceRoute.calls(t)?.path == "/api/xbin/term/sessions/s1/trace/calls?from=1&limit=5000&fields=in,cached,flags")
        #expect(TraceRoute.findings(.history("h1"))?.path == "/api/xbin/agent/history/h1/trace/findings?from=0&limit=200")
        #expect(TraceRoute.analysis(t, "a/1") == nil)
        let why = try #require(TraceRoute.why(.run(tile: "apps/a", run: 4), question: "Why did it delete the file?", model: "flash", msg: "m12"))
        #expect(why.method == "POST" && why.path == "/api/apps/a/runs/4/trace/analyses")
        #expect(try JSONValue(parsing: why.body ?? Data()) == ["kind": "why", "target": ["msg": "m12"], "question": "Why did it delete the file?", "model": "flash"])
        #expect(TraceRoute.stop(t, "an1")?.path == "/api/xbin/term/sessions/s1/trace/analyses/an1/stop")
    }

    @Test func refusals() {
        let unsupported = TraceRefusal.of(APIResponse(status: 501, body: Data(#"{"error":"no analyst","code":"unsupported"}"#.utf8)))
        #expect(unsupported?.code == "unsupported" && unsupported?.why == "no analyst")
        #expect(TraceRefusal.of(APIResponse(status: 503))?.code == "unavailable")
        #expect(TraceRefusal.of(APIResponse(status: 503))?.why == "", "a status alone says no words of its own")
        #expect(TraceRefusal.of(APIResponse(status: 200)) == nil)
        // a refusal in its own words (analyses.js refusedWords); a head that says no, plainly (its paint)
        #expect(TraceFormat.refused(code: "unsupported", why: "Codex's model requests were not kept for this session")
                == "Analyses are not served for this trajectory: Codex's model requests were not kept for this session")
        #expect(TraceFormat.refused(code: "unsupported", why: "") == "Analyses are not served for this trajectory.")
        #expect(TraceFormat.refused(code: "too_large", why: "two run on this session already") == "two run on this session already")
        #expect(TraceFormat.refused(code: "forbidden", why: "") == TraceFormat.refusedForbidden)
        #expect(TraceFormat.cannotStart(source: "acp", xbind: true) == TraceFormat.nothingToAnalyse)
        #expect(TraceFormat.cannotStart(source: "engine", xbind: true) == TraceFormat.cannotStartXbind)
        #expect(TraceFormat.cannotStart(source: "engine", xbind: false) == TraceFormat.refusedForbidden)
    }

    @Test func head() throws {
        let j = try JSONValue(parsing: #"""
        {"v":1,"id":"s1","kind":"session","title":"Fix the export","agent":{"name":"xbin Agent","provider":"xbin","engine":"xbin","class":"","model":"flash"},
         "source":"engine","truth":"reconstructed","status":"idle","t0":1,"t1":null,"rev":9,
         "caps":{"exact":true,"body":true,"search":true,"findings":false,"analyse":false,"watch":true},
         "totals":{"calls":42,"attempts":44,"in":812345,"out":12034,"cached":604000,"reasoning":0,"cost":null,"ms":95000,"tools":31,"compactions":2,"steps":120,"parts":300,"partBytes":1},
         "runs":[],"sessions":[],"cut":false,"models":["flash"],"window":{"tokens":1000000,"from":"listed"},
         "notes":[{"code":"live.now","text":"live blocks as they are now"},{"code":"tools.now","text":"the tool list as it is now"}],"limits":{}}
        """#)
        let h = TraceHead(json: j)
        #expect(h.title == "Fix the export" && h.agent == "xbin Agent" && h.calls == 42 && h.cached == 604000 && h.cost == nil && h.window == 1_000_000)
        #expect(!h.caps.findings && !h.caps.analyse && h.caps.watch)
        #expect(h.truthChip.label == "Reconstructed: may differ in 2 ways")
        #expect(h.facts().map(\.label) == ["Calls", "Tokens in", "New input", "Out", "Model time", "Tools", "Compactions"])
        #expect(h.facts().map(\.value) == ["42", "812k", "208k", "12k", "1 min 35 s", "31", "2"])
        #expect(h.facts()[1].small == "74% cached")
    }

    @Test func curveAndFindings() throws {
        let c = TraceCurve(json: try JSONValue(parsing: #"{"from":1,"count":4,"total":4,"next":null,"fields":["in","cached","flags"],"cols":{"in":[1000,5000,-1,2000],"cached":[0,800,0,0],"flags":[0,0,0,8]},"dict":{}}"#))
        #expect(c.tokens == [1000, 5000, -1, 2000] && c.compactions == [3] && c.peak == 5000 && c.next == nil)
        let f = TraceFinding.list(try JSONValue(parsing: #"{"rev":1,"from":0,"next":null,"items":[{"id":"a","detector":"waited","severity":"info","title":"Waited","text":"","refs":[],"calls":null,"possible":false,"data":{}},{"id":"b","detector":"tool-loop","severity":"bad","title":"Loop","text":"go test ×4","refs":[],"calls":[3,9],"possible":true,"data":{}}]}"#))
        #expect(f.map(\.id) == ["b", "a"] && f[0].possible)
    }

    @Test func analyses() throws {
        let page = TraceAnalyses(json: try JSONValue(parsing: #"""
        {"from":0,"next":null,"items":[
          {"id":"w1","kind":"why","status":"running","target":{"msg":"m4"},"question":"Why?","model":"flash","by":"ana","at":1,"ms":0,"cost":null,"run":"r9","error":"","progress":"reading call 12","used":{"calls":2,"tokens":30000,"windows":0}},
          {"id":"o1","kind":"overview","status":"done","target":{},"question":"","model":"flash","by":"ana","at":1,"ms":9,"cost":null,"run":"r8","error":"",
           "overview":{"phases":[{"id":"p1","title":"Read the code","summary":"…","calls":[1,6],"kind":"explore","outcome":"found it","confidence":0.8}],"edges":[],"decisions":[],"problems":[]}}],
         "offer":{"models":["flash","pro"],"model":"pro","overview":{"calls":40,"tokens":2000000,"windows":2},"why":{"calls":12,"tokens":400000,"windows":0},"running":0,"perPerson":2,"perTrajectory":1,"kept":20}}
        """#))
        #expect(page.items.count == 2 && page.items[0].running && page.items[0].progress == "reading call 12")
        #expect(page.offer?.pick == "flash" && page.offer?.why == TraceBudget(calls: 12, tokens: 400_000))
        let o = try #require(TraceAnalysis.newestOverview(page.items))
        #expect(o.phases == [TracePhase(title: "Read the code", summary: "…", kind: "explore", outcome: "found it", from: 1, to: 6)])
        let a = try #require(TraceAnalysis(json: try JSONValue(parsing: #"""
        {"id":"w2","kind":"why","status":"done","question":"Why?","model":"flash","error":"","answer":{"claims":[
          {"text":"The task said to keep the file.","supported":true,"cites":[{"part":"ab","start":3,"end":20,"quote":"keep the file","ok":true},{"part":"cd","start":0,"end":4,"quote":"zzz","ok":false,"why":"the quote occurs nowhere in the part"}]},
          {"text":"It guessed.","supported":false,"cites":[{"part":"ef","start":0,"end":3,"quote":"Friday","ok":true,"fixed":true}]}]},"rounds":2,
         "rejected":[{"part":"gh","start":0,"end":2,"quote":"never said","ok":false,"why":"the quote occurs nowhere in the part or in the request"}]}
        """#)))
        #expect(a.claims.count == 2 && a.claims[0].verified.map(\.quote) == ["keep the file"] && !a.claims[1].supported)
        // each citation's mark (citeView): verified, moved, or not; and the ones the host rejected, with why
        #expect(a.claims[0].cites.map(TraceFormat.citeMark) == ["verified", "not supported by the request"])
        #expect(a.claims[1].cites.map(TraceFormat.citeMark) == ["verified, moved"])
        #expect(a.claims[0].cites[1].why == "the quote occurs nowhere in the part")
        #expect(a.rejected.map(\.quote) == ["never said"] && a.rejected[0].why.hasPrefix("the quote occurs nowhere"))
        // a failed or stopped Why, said once in the web's words (analyses.js detail), with Ask again
        let stopped = TraceAnalysis(json: ["id": "x", "kind": "why", "status": "stopped"])
        #expect(stopped?.endWords == "It was stopped before it answered." && stopped?.endChip == "stopped")
        let failed = TraceAnalysis(json: ["id": "x", "kind": "why", "status": "error", "error": "the LLM connector refused the call: start it again"])
        #expect(failed?.endWords == "the LLM connector refused the call: start it again" && failed?.endChip == "failed")
        #expect(TraceAnalysis(json: ["id": "x", "kind": "why", "status": "error"])?.endWords == "It ended without an answer.")
        #expect(failed?.againLabel == "Ask again" && failed?.againNote == "The same question about the same element, on your quota.")
        #expect(TraceAnalysis(json: ["id": "x", "kind": "overview", "status": "error"])?.againLabel == "Summarise again")
        #expect(TraceAnalysis(json: ["id": "x", "kind": "why", "status": "done"])?.endWords == nil)
        // what it is about
        #expect(TraceAbout.words("msg:m40") == "About message m40." && TraceAbout.words("call:12") == "About call 12." && TraceAbout.words("x") == "")
        let short = TraceAbout(label: "the agent's message", text: "one\ntwo")
        #expect(!short.isLong && short.head == "one\ntwo")
        let long = TraceAbout(label: "the agent's message", text: (1...9).map { "line \($0)" }.joined(separator: "\n"))
        #expect(long.isLong && long.head == (1...6).map { "line \($0)" }.joined(separator: "\n"))
        #expect(TraceAbout(label: "x", text: String(repeating: "a", count: 600)).isLong)
    }
}

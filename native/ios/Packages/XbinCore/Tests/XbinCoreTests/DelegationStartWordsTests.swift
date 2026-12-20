import Foundation
import Testing
@testable import XbinCore

/// StartWords is a port of the web chrome's /vendor/agent-start-words.js:
/// the vectors are that module's own output over a corpus of starts with
/// choices, follow-ups, messages and Try agains, each played through the
/// steps a person takes on the sheet (native/tools/delegation-words.mjs
/// --start-words; `make js-test` fails while they are stale) — the port
/// must decide and say exactly the same (D253).
@Suite struct DelegationStartWordsTests {
    let v: JSONValue
    let now: Date
    let utc = TimeZone(identifier: "UTC")!

    init() throws {
        v = try Resources.json("start-words.json")
        now = try #require(DelegateTime.date(v["now"]))
    }

    private func s(_ j: JSONValue?, _ k: String) -> String { j?[k]?.stringValue ?? "" }
    private func strings(_ j: JSONValue?) -> [String] { (j?.arrayValue ?? []).compactMap(\.stringValue) }

    private func samePickers(_ got: [StartPicker], _ want: JSONValue?, _ id: String) {
        let w = want?.arrayValue ?? []
        #expect(got.count == w.count, "\(id): pickers \(got.map(\.id))")
        for (a, b) in zip(got, w) {
            #expect(a.id == s(b, "id") && a.label == s(b, "label") && a.value == s(b, "value"), "\(id): \(a.id)")
            #expect(a.from == s(b, "from") && a.note == s(b, "note") && a.warn == s(b, "warn") && a.held == (b["held"]?.boolValue ?? false), "\(id): \(a.id) \(a.from) | \(a.note) | \(a.warn) | \(a.held)")
            let opts = (b["options"]?.arrayValue ?? []).map { StartPicker.Option(value: s($0, "value"), label: s($0, "label")) }
            #expect(a.options == opts, "\(id): \(a.id) options \(a.options)")
        }
    }

    /// Every start played step by step: the pick, the sheet's view, its
    /// heading, the start as picked (what runs, the sign-in it offers, its
    /// rows), the pick's body and what Allow sends — clipped and whole.
    @Test func starts() throws {
        let cases = try #require(v["starts"]?.arrayValue)
        #expect(cases.count >= 8)
        for c in cases {
            let r = try #require(DelegateRequest(json: c["json"]))
            let states = c["states"]?.arrayValue ?? []
            var pick = StartWords.pickOf(r)
            for (n, state) in states.enumerated() {
                let id = "\(r.id)#\(n)"
                if let step = state["step"]?.arrayValue, step.count == 2 {
                    let f = step[0].stringValue ?? "", value = step[1]
                    switch f {
                    case "cont": pick = StartWords.contChoice(pick, r, value.boolValue == true)
                    case "remember": pick.remember = value.boolValue == true
                    default: pick = StartWords.choose(pick, r, field: f, value: value.stringValue ?? "")
                    }
                }
                let p = state["pick"]
                #expect(pick.harness == s(p, "harness") && pick.model == s(p, "model") && pick.mode == s(p, "mode"), "\(id): \(pick)")
                #expect(pick.remember == p?["remember"]?.boolValue && pick.cont == p?["cont"]?.boolValue, "\(id): \(pick)")
                #expect(pick.changed == strings(p?["changed"]) && pick.defaulted == strings(p?["defaulted"]) && pick.modelFrom == s(p, "modelFrom"), "\(id): \(pick)")

                let view = StartWords.startView(r, pick, zone: utc)
                let w = state["view"]
                samePickers(view.pickers, w?["pickers"], id)
                if let cont = w?["cont"], !cont.isNull {
                    let got = try #require(view.cont, "\(id): the continue offered")
                    #expect(got.session == s(cont, "session") && got.label == s(cont, "label") && got.sub == s(cont, "sub"), "\(id): \(got)")
                    #expect(got.chips == strings(cont["chips"]) && got.signInId == s(cont, "signInId"), "\(id): \(got)")
                } else {
                    #expect(view.cont == nil, "\(id)")
                }
                #expect(view.continuing == w?["continuing"]?.boolValue && view.asks == w?["asks"]?.boolValue, "\(id)")
                #expect(view.modeChip == s(w, "modeChip") && view.fact == s(w, "fact") && view.label == s(w, "label") && view.details == s(w, "details"), "\(id)")
                let rem = w?["remember"]
                #expect(view.remember.shown == rem?["shown"]?.boolValue && view.remember.label == s(rem, "label") && view.remember.note == s(rem, "note")
                    && view.remember.keepsMode == rem?["keepsMode"]?.boolValue, "\(id): \(view.remember)")
                let h = StartWords.sheetHeading(r, view)
                #expect(h.before == s(state["heading"], "before") && h.strong == s(state["heading"], "strong") && h.after == s(state["heading"], "after"), "\(id): \(h)")
                #expect(JSONValue.object(StartWords.pickBody(r, pick)) == state["body"], "\(id): \(StartWords.pickBody(r, pick))")

                // the start as picked: what runs, and the rows the sheet draws of it — the sign-in line its coding agent offers
                let picked = StartWords.picked(r, pick)
                let ps = picked.session, wp = state["picked"]
                #expect(s(ps, "provider") == s(wp, "provider") && s(ps, "providerName") == s(wp, "providerName") && s(ps, "mode") == s(wp, "mode"), "\(id): \(ps)")
                #expect((ps["asks"]?.boolValue == true) == wp?["asks"]?.boolValue && s(ps, "model") == s(wp, "model") && s(ps, "net") == s(wp, "net"), "\(id): \(ps)")
                #expect(s(ps, "signIn") == s(wp, "signIn") && s(ps, "signInId") == s(wp, "signInId"), "\(id): \(ps)")
                #expect((ps["signInTrust"]?.objectValue != nil) == wp?["trust"]?.boolValue, "\(id): trust")
                SessionRowsCheck.same(DelegationWords.sessionRows(picked), state["session"], id, brief: false)
                if n == 0 { #expect(DelegationWords.sessionRows(picked).brief == StartWords.briefOf(r), "\(id): the brief is xbind's reading") }

                // Allow: the brief as the sheet shows it — clipped, and after Show all
                let brief = DelegationWords.sessionRows(picked).brief
                // (the brief as the sheet shows it: the text above xbin's standing lines, all of it once that is whole — D270)
                let allow = [false, true].map { all in
                    StartWords.sheetBody(r, pick: pick, onScreen: DelegationWords.briefShown(DelegationWords.sessionRows(picked), all: all).text,
                                         base: DelegationWords.approveBody(picked, choice: .once))
                }
                #expect(JSONValue.array(allow) == state["allow"], "\(id): \(allow)")

                // its sign-in (D266, D267): only its sheet decides it; whether it begins signed out, unticked and ticked;
                // the Allow with the saved sign-in ticked
                #expect(StartWords.signinDecision(r, pick: pick) == state["signinDecision"]?.boolValue, "\(id): signinDecision")
                let out = [false, true].map { StartWords.signedOutStart(r, pick: pick, signinTicked: $0) }
                #expect(out == strings(state["signedOut"]), "\(id): signed out \(out)")
                let ticked = StartWords.sheetBody(r, pick: pick, onScreen: DelegationWords.clipText(brief, all: true).text,
                                                  base: DelegationWords.approveBody(picked, choice: .once, signin: true))
                #expect(ticked == state["allowTicked"], "\(id): \(ticked)")
                // the app ticks only what xbind offers with no trust line, never on a continue (that session keeps its own) and
                // never on a start whose Start accepts the sign-in (D268: a warning)
                let tick = StartWords.tickableSignIn(r, pick: pick)
                let ps2 = picked.session
                #expect(tick == (r.isDecidable && !view.continuing && ps2["signInTrust"]?.objectValue == nil && !StartWords.withStart(r) ? s(ps2, "signInId") : ""),
                        "\(id): the tick \(tick)")

                // the sign-in its Start accepts (D268), the tick an older xbind's start has instead, and "Start without my
                // sign-in": what Start then sends, and whether it would then begin signed out
                let with = StartWords.signinWith(r, pick: pick), want = state["signinWith"]
                if let want, !want.isNull {
                    let w = try #require(with, "\(id): its Start accepts the sign-in")
                    #expect(w.id == s(want, "id") && w.name == s(want, "name") && (w.trust != nil) == (want["trust"]?.objectValue != nil), "\(id): \(w)")
                    #expect(w.trust == (want["trust"]?.objectValue != nil ? want["trust"] : nil), "\(id): its trust question")
                } else {
                    #expect(with == nil, "\(id): no sign-in accepted by Start")
                }
                #expect(StartWords.signinTick(r, pick: pick) == (state["signinTick"].map { !$0.isNull } ?? false), "\(id): signinTick")
                #expect(StartWords.signedOutStart(r, pick: pick, without: true) == s(state, "signedOutWithout"), "\(id): signed out, without")
                let without = StartWords.sheetBody(r, pick: pick, onScreen: DelegationWords.clipText(brief, all: true).text,
                                                   base: DelegationWords.approveBody(picked, choice: .once, without: true))
                #expect(without == state["allowWithout"], "\(id): without \(without)")
                // an xbind that doesn't take the word: the start keeps yesterday's tick, and nothing says the word
                let older = StartWords.currentTakes.subtracting([StartWords.signinStart])
                #expect(StartWords.signinWith(r, pick: pick, takes: older) == nil, "\(id)")
                let oldBody = StartWords.sheetBody(r, pick: pick, onScreen: brief, base: DelegationWords.approveBody(picked, choice: .once, takes: older), takes: older)
                #expect(oldBody["knows"]?.arrayValue?.contains(.string(StartWords.signinStart)) != true && oldBody["signin"] == nil, "\(id): \(oldBody)")
            }
        }
    }

    @Test func messages() throws {
        let cases = try #require(v["messages"]?.arrayValue)
        #expect(cases.count >= 6)
        for c in cases {
            let r = try #require(DelegateRequest(json: c["json"]))
            let id = r.id
            #expect(r.kind == .message && r.isPending, "\(id): a kind this app shows and decides (D253)")
            let m = StartWords.messageView(r), w = c["view"]
            #expect(m.heading.before == s(w?["heading"], "before") && m.heading.strong == s(w?["heading"], "strong") && m.heading.after == s(w?["heading"], "after"), "\(id)")
            #expect(m.title == s(w, "title") && m.agent == strings(w?["agent"]) && m.signInId == s(w, "signInId"), "\(id): \(m.agent)")
            #expect(m.text == (r.preview["message"]?["text"]?.stringValue ?? ""), "\(id): xbind's text")
            #expect(m.why == s(w, "why") && m.label == s(w, "label"), "\(id)")
            let h = StartWords.sheetHeading(r)
            #expect(h == m.heading && h.plain == DelegationWords.heading(r).plain, "\(id)")
            #expect(DelegationWords.needTitle(r) == s(c, "title") && StartWords.signInIdOf(r) == s(c, "signInId"), "\(id)")
            #expect(DelegationWords.allowLabel(r) == "Send" && DelegationWords.grantChoices(r).isEmpty, "\(id)")
            if let want = c["inPlace"], !want.isNull {
                let got = try #require(StartWords.inPlace(r), "\(id): allowed on the web's row")
                #expect(got.kind == s(want, "kind") && got.title == s(want, "title") && got.chips == strings(want["chips"]) && got.text == m.text, "\(id): \(got)")
                #expect(got.byXbin == want["byXbin"]?.boolValue && got.body == want["body"], "\(id): \(got)")
            } else {
                #expect(StartWords.inPlace(r) == nil, "\(id): the sheet's")
            }
            #expect((StartWords.appInPlace(r) != nil) == c["app"]?.boolValue, "\(id): the app's row")
            let allow = [false, true].map { all in
                StartWords.sheetBody(r, pick: nil, onScreen: DelegationWords.clipText(m.text, all: all).text, base: DelegationWords.approveBody(r, choice: .once))
            }
            #expect(JSONValue.array(allow) == c["allow"], "\(id): \(allow)")
        }
    }

    /// A follow-up on its row: its text — a continue's brief above xbin's
    /// standing lines where xbind marked them, the lines apart (D270) — and
    /// how much of it a row's Send says was on screen (rowSeen).
    @Test func inPlaceText() throws {
        let cases = try #require(v["inPlace"]?.arrayValue)
        let all = (v["starts"]?.arrayValue ?? []).compactMap { $0["json"] } + (v["messages"]?.arrayValue ?? []).compactMap { $0["json"] }
        var standing = 0
        for c in cases {
            let id = s(c, "id")
            let r = try #require(all.first { $0["id"]?.stringValue == id }.flatMap { DelegateRequest(json: $0) }, "\(id)")
            let got = StartWords.inPlace(r), want = c["inPlace"]
            guard let want, !want.isNull else { #expect(got == nil, "\(id)"); continue }
            let x = try #require(got, "\(id): in place")
            #expect(x.kind == s(want, "kind") && x.text == s(want, "text") && x.standing == s(want, "standing") && x.byXbin == want["byXbin"]?.boolValue, "\(id): \(x.text.prefix(20))")
            #expect([false, true].map { StartWords.rowSeen(text: x.text, standing: x.standing, all: $0, byXbin: x.byXbin) } == strings(c["seen"]), "\(id): seen")
            if !x.standing.isEmpty { standing += 1 }
        }
        #expect(standing >= 1, "a continue whose brief xbind marked")
    }

    @Test func rows() throws {
        let cases = try #require(v["rows"]?.arrayValue)
        #expect(cases.count >= 30)
        for c in cases {
            let text = s(c, "text"), all = c["all"]?.boolValue == true, byXbin = c["byXbin"]?.boolValue == true
            let got = StartWords.rowText(text, all: all, byXbin: byXbin), w = c["row"]
            let id = "\(text.prefix(24))… all=\(all) xbin=\(byXbin)"
            #expect(got.whole == w?["whole"]?.boolValue && got.lead == s(w, "lead") && got.opening == s(w, "opening"), "\(id): \(got)")
            #expect(got.note == s(w, "note") && got.shown == s(w, "shown"), "\(id): \(got.note)")
            #expect(StartWords.appRowFits(text) == c["app"]?.boolValue, "\(id)")
        }
    }

    /// The batch's request rows — what Needs you draws them from — and the
    /// app's own: a follow-up on the row only where its text fits a phone's
    /// row; a start that failed as a Try again.
    @Test func batch() throws {
        let b = try #require(v["batch"])
        let byId: [String: DelegateRequest] = Dictionary(
            ((v["starts"]?.arrayValue ?? []).compactMap { $0["json"] } + (v["messages"]?.arrayValue ?? []).compactMap { $0["json"] } + (b["failedJson"]?.arrayValue ?? []))
                .compactMap { DelegateRequest(json: $0) }.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        let requests = strings(b["requests"]).compactMap { byId[$0] }, failed = strings(b["failed"]).compactMap { byId[$0] }
        #expect(failed.count == 3 && !requests.isEmpty)
        let rows = StartWords.batch(requests: requests, failed: failed, now: now, zone: utc)
        let want = b["rows"]?.arrayValue ?? []
        #expect(rows.count == want.count, "\(rows.map(\.id))")
        for (a, w) in zip(rows, want) {
            #expect(a.kind == s(w, "kind") && a.id == s(w, "id") && a.title == s(w, "title"), "\(a.id): \(a.title)")
            #expect(a.chips == strings(w["chips"]) && a.signInId == s(w, "signInId") && a.parts == strings(w["parts"]), "\(a.id): \(a.chips) \(a.parts)")
            #expect(a.action == s(w, "action") && a.review == w["review"]?.boolValue && (a.inline?.kind ?? "") == s(w, "inline"), "\(a.id)")
        }
        // the app's Needs you: the same requests, a follow-up in place only where its row shows it whole
        let needs = AgentNeed.rows(requests: requests, changesets: [], failed: failed, now: now, zone: utc)
        for w in want {
            let id = s(w, "id")
            let n = try #require(needs.first { $0.id == id }, "\(id) in Needs you")
            #expect((n.inline != nil) == w["app"]?.boolValue, "\(id): Send on the app's row")
            #expect(n.kind.rawValue == s(w, "kind") && n.parts == strings(w["parts"]), "\(id)")
            if n.inline != nil { #expect(n.title == s(w, "title") && n.chips == strings(w["chips"]) && n.signInId == s(w, "signInId"), "\(id)") }
        }
        #expect(!needs.contains { $0.id == "rq_st_failed_final" }, "a start that can't be tried again isn't one to decide")
    }

    @Test func sheetWords() throws {
        let w = try #require(v["sheet"])
        typealias X = StartWords.Sheet
        #expect(X.unread == s(w, "unread") && X.reachEnd == s(w, "reachEnd") && X.sent == s(w, "sent") && X.sentOnce == s(w, "sentOnce"))
        #expect(X.whereItGoes == s(w, "whereItGoes") && X.agentRow == s(w, "agentRow") && X.messageRow == s(w, "messageRow") && X.details == s(w, "details"))
        #expect(X.opensWith == s(w, "opensWith") && X.olderXbind == s(w, "olderXbind"))
        #expect(StartWords.from == (w["from"]?.objectValue ?? [:]).mapValues { $0.stringValue ?? "" })
        #expect(DelegationWords.modeFact == s(w, "modeFact") && DelegationWords.failedHead == s(w, "failedHead") && DelegationWords.tryAgain == s(w, "tryAgain"))
        #expect(StartWords.seenText == s(w, "seenText"))
        #expect(StartWords.SignedOut.line("Claude Code") == s(w["signedOut"], "line") && StartWords.SignedOut.start == s(w["signedOut"], "start"))
        #expect(StartWords.SignedOut.row("Claude Code") == s(w["signedOut"], "row") && StartWords.SignedOut.review("Claude Code") == s(w["signedOut"], "review"))
        #expect(StartWords.SignedOut.without("Gemini CLI") == s(w["signedOut"], "without"))
        // a start's sign-in on the approval: the tick an older xbind's start has, and since D268 the warning (D230, D268)
        let offers = try #require(w["offer"]?.arrayValue)
        #expect(offers.count >= 5)
        for o in offers {
            let got = StartWords.offerWords(name: s(o, "name"), without: s(o, "without")), ww = o["words"]
            #expect(got.runs == s(ww, "runs") && got.line == s(ww, "line") && got.warn == s(ww, "warn"), "\(s(o, "without")): \(got)")
            #expect(got.fact == s(ww, "fact") && got.risk == s(ww, "risk") && got.optOut == s(ww, "optOut") && got.optedOut == s(ww, "optedOut") && got.optIn == s(ww, "optIn"),
                    "\(s(o, "without")): \(got)")
        }
        #expect(StartWords.signinStart == s(w, "signinStart") && StartWords.trustUntrusted == s(w, "trustUntrusted"))
        for (k, n) in [("appRowLines", StartWords.appRowLines), ("appRowChars", StartWords.appRowChars), ("rowFitLines", StartWords.rowFitLines),
                       ("rowFitChars", StartWords.rowFitChars), ("rowLines", StartWords.rowLines), ("rowChars", StartWords.rowChars)] {
            #expect(Int64(n) == w[k]?.intValue, "\(k)")
        }
        for pair in w["textBytes"]?.arrayValue ?? [] {
            #expect(Int64(StartWords.textBytes(pair[0]?.stringValue ?? "")) == pair[1]?.intValue)
        }
        #expect(StartWords.grouped(0) == "0" && StartWords.grouped(999) == "999" && StartWords.grouped(1200) == "1,200" && StartWords.grouped(1234567) == "1,234,567")
    }

    /// A start that failed, and a message: what an older app read as
    /// unknown — this one shows, and decides only what xbind says it may.
    @Test func failedAndMessageStates() throws {
        let failed = try #require(DelegateRequest(json: ["id": "rq_f", "kind": "session", "state": "failed", "failure": ["why": "x", "retry": true],
                                                         "chosen": ["provider": "codex"], "preview": ["session": ["provider": "claude"]]]))
        #expect(failed.state == .failed && failed.isRetryable && failed.isDecidable && !failed.isPending)
        #expect(StartWords.pickOf(failed).harness == "codex")
        let final = try #require(DelegateRequest(json: ["id": "rq_g", "kind": "session", "state": "failed", "failure": ["why": "refused"]]))
        #expect(!final.isRetryable && !final.isDecidable && DelegationWords.requestCard(final).button.isEmpty)
        // a call never fails this way: nothing to try again
        let call = try #require(DelegateRequest(json: ["id": "rq_c", "kind": "call", "state": "failed", "failure": ["retry": true]]))
        #expect(!call.isRetryable)
        let split = DelegateRequest.split(["requests": [["id": "a", "state": "pending"], ["id": "b", "state": "failed", "kind": "session"], ["id": "c", "state": "approved"]]])
        #expect(split.pending.map(\.id) == ["a", "c"] && split.failed.map(\.id) == ["b"])
    }

    /// A continue shows the session's own reach as xbind recorded it — in
    /// place of a new session's Network and Other tiles rows — and a Try
    /// again says how much of its brief was on screen, as an approve does
    /// (D253, the re-review's 2 and 3). The vectors hold the rest.
    @Test func reachAndTryAgainText() throws {
        let c: JSONValue = ["provider": "claude", "providerName": "Claude Code", "mode": "auto", "asks": false]
        func with(_ more: [String: JSONValue]) -> JSONValue { .object((c.objectValue ?? [:]).merging(more) { _, new in new }) }
        #expect(StartWords.reachChips(with(["net": "none", "netLabel": "offline", "api": true])) == ["its model only", "can call no other tile"])
        #expect(StartWords.reachChips(with(["net": "internet", "netLabel": "internet", "api": true])) == ["internet", "can call tile APIs"])
        #expect(StartWords.reachChips(with(["net": "set:docs", "netLabel": "Docs sites", "api": false])) == ["network Docs sites", "can call no other tile"])
        #expect(StartWords.reachChips(c).isEmpty && StartWords.contChips(c) == ["Claude Code", "acts without asking"], "filed before: nothing said")
        let starts = try #require(v["starts"]?.arrayValue)
        let offer = try #require(DelegateRequest(json: starts.first { $0["json"]?["id"]?.stringValue == "rq_st_failed_offer" }?["json"]))
        let body = StartWords.sheetBody(offer, pick: StartWords.pickOf(offer), onScreen: "Goal: x")
        #expect(body["knows"] == ["continue", "seen-text"] && body["seen"]?["textLen"] == 7 && body["grant"] == nil)
    }

    /// A model the agent named, preselected over the person's own (D380):
    /// the sheet says so under the picker, their own preferred model is in
    /// the list labelled theirs, Start sends the agent's model with nothing
    /// ticked to keep — and one xbin couldn't take keeps their model, with
    /// xbind's line beside the model, and leaves the Needs you row for the
    /// sheet.
    @Test func suggestedModel() throws {
        let starts = try #require(v["starts"]?.arrayValue)
        func req(_ id: String) throws -> DelegateRequest {
            try #require(DelegateRequest(json: starts.first { $0["json"]?["id"]?.stringValue == id }?["json"]))
        }
        let r = try req("rq_st_model")
        let pick = StartWords.pickOf(r)
        #expect(pick.model == "sonnet" && !pick.remember)
        let model = try #require(StartWords.startView(r, pick, zone: utc).pickers.first { $0.id == "model" })
        #expect(model.value == "sonnet" && model.from == "suggested by your agent" && model.warn.isEmpty)
        #expect(model.options.map(\.label) == ["its default", "opus (your preference)", "sonnet"])
        let body = StartWords.sheetBody(r, pick: pick, onScreen: StartWords.briefOf(r))
        #expect(body["model"] == "sonnet" && body["remember"] == nil)
        let mine = StartWords.choose(pick, r, field: "model", value: "opus")
        let back = try #require(StartWords.startView(r, mine, zone: utc).pickers.first { $0.id == "model" })
        #expect(back.from == "your pick" && mine.remember && back.options.map(\.label) == ["its default", "opus", "sonnet (suggested by your agent)"])

        let not = try req("rq_st_model_not")
        let line = "Your agent suggested sonnet, which isn't offered for Codex here."
        let np = StartWords.pickOf(not)
        let nm = try #require(StartWords.startView(not, np, zone: utc).pickers.first { $0.id == "model" })
        #expect(nm.value == "" && nm.from == "the default" && nm.warn == line)
        let onClaude = StartWords.choose(np, not, field: "harness", value: "claude")
        #expect(StartWords.startView(not, onClaude, zone: utc).pickers.first { $0.id == "model" }?.warn == "", "said of Codex only")
        #expect(RowWords.rowAllow(not) == nil && RowWords.rowAllow(r) != nil, "a suggestion not taken is the sheet's to show")

        // the coding agent the agent named its model with, both preselected (D380): to their own Codex and back — xbind's
        // model for each selected, said whose
        let sw = try req("rq_st_model_switch")
        let toOwn = StartWords.choose(StartWords.pickOf(sw), sw, field: "harness", value: "codex")
        #expect(toOwn.model == "" && StartWords.startView(sw, toOwn, zone: utc).pickers.first { $0.id == "model" }?.warn == "")
        let onIt = StartWords.choose(toOwn, sw, field: "harness", value: "claude")
        let picked = try #require(StartWords.startView(sw, onIt, zone: utc).pickers.first { $0.id == "model" })
        #expect(onIt.model == "sonnet" && onIt.defaulted == ["mode"] && picked.from == "suggested by your agent" && picked.warn.isEmpty)
        #expect(picked.options.map(\.label) == ["its default", "opus (your preference)", "sonnet"])
        let old = StartWords.choose(StartWords.pickOf(r), r, field: "harness", value: "codex")
        #expect(old.model == "" && old.modelFrom.isEmpty, "an xbind that says no model for it: its default, as before")
    }

    /// A coding agent the agent named, preselected over the person's own
    /// (D380): said so under the picker, their own in the list labelled
    /// theirs — one pick selects their model and mode for it — the named
    /// one's mode held to asking as theirs asks, with xbind's line beside it,
    /// its sign-in said plainly, Remember not offered and Start sending it
    /// with nothing to keep; and the Needs you row leaves it to the sheet.
    @Test func suggestedCodingAgent() throws {
        let starts = try #require(v["starts"]?.arrayValue)
        let r = try #require(DelegateRequest(json: starts.first { $0["json"]?["id"]?.stringValue == "rq_st_harness" }?["json"]))
        let held = "Your own choice asks before acting, so Gemini CLI opens in Ask before acting, not Auto edit, which acts without asking."
        let pick = StartWords.pickOf(r)
        let view = StartWords.startView(r, pick, zone: utc)
        let harness = try #require(view.pickers.first { $0.id == "harness" })
        let mode = try #require(view.pickers.first { $0.id == "mode" })
        #expect(pick.harness == "gemini" && harness.from == "suggested by your agent")
        #expect(harness.options.map(\.label) == ["Claude Code (your preference)", "Codex", "Gemini CLI"])
        #expect(mode.value == "default" && mode.from.isEmpty && mode.note == held && mode.held && mode.warn.isEmpty, "held to asking: the neutral note, once")
        #expect(!view.remember.shown && StartWords.sheetBody(r, pick: pick, onScreen: StartWords.briefOf(r))["remember"] == nil)
        let mine = StartWords.choose(pick, r, field: "harness", value: "claude")
        let mv = StartWords.startView(r, mine, zone: utc)
        #expect(mine.model == "opus" && mine.mode == "default" && mv.remember.shown && mv.pickers.first { $0.id == "mode" }?.from == "your preference")
        #expect(mv.pickers.first { $0.id == "harness" }?.options.map(\.label) == ["Claude Code", "Codex", "Gemini CLI (suggested by your agent)"])
        let back = StartWords.choose(mine, r, field: "harness", value: "gemini")
        let backMode = StartWords.startView(r, back, zone: utc).pickers.first { $0.id == "mode" }
        #expect(back.mode == "default" && backMode?.note == held && backMode?.held == true && backMode?.warn == "")
        #expect(RowWords.rowAllow(r) == nil, "a start that would begin signed out, its mode held: the sheet's to show")
    }

    /// The person's own names for their saved sign-ins, by id.
    @Test func savedSignInNames() {
        let j: JSONValue = ["harnesses": [["id": "claude", "signins": [["id": "si_9", "name": "Work"], ["id": "si_x", "name": ""], ["name": "no id"]]],
                                          ["id": "codex", "signins": [["id": "si_2", "name": "Home"]]], ["id": "gemini"]]]
        #expect(DelegateRoute.savedSignInNames(j) == ["si_9": "Work", "si_2": "Home"])
        #expect(DelegateRoute.savedSignInNames(nil).isEmpty && DelegateRoute.signins.path == "/api/xbin/agent/signins")
    }

    /// What this app sends an xbind is decided BEFORE it sends, by what that
    /// xbind says it takes (GET /delegate/state `takes`, D253) — never sent,
    /// refused and sent again stripped. A current xbind gets the web's body;
    /// v0.3.84 (no takes) only what it reads — no text length, no
    /// continue's session facts — and the app declines what that xbind
    /// couldn't hold to what the sheet shows: a message, a continue, a Try
    /// again of a start that offers a session.
    @Test func whatAnOlderXbindIsSent() throws {
        let starts = try #require(v["starts"]?.arrayValue)
        func req(_ id: String) throws -> DelegateRequest {
            try #require(DelegateRequest(json: starts.first { $0["json"]?["id"]?.stringValue == id }?["json"]))
        }
        let older: Set<String> = []
        // a new session picked on v0.3.84: the pick and what the sheet showed, no length
        let st = try req("rq_st")
        let pick = StartWords.choose(StartWords.pickOf(st), st, field: "mode", value: "default")
        let old = StartWords.sheetBody(st, pick: pick, onScreen: StartWords.briefOf(st), takes: older)
        #expect(old == ["grant": "once", "knows": ["continue"], "seen": ["signInId": "si_9", "net": "none"], "harness": "claude", "model": "", "mode": "default", "remember": true])
        #expect(StartWords.olderRefusal(st, pick: pick, takes: older).isEmpty)
        let now = StartWords.sheetBody(st, pick: pick, onScreen: StartWords.briefOf(st))
        #expect(now["seen"]?["textLen"] != nil && now["knows"] == ["continue", "seen-text"], "a current xbind: the web's body")
        // a continue: declined on v0.3.84 (it can't hold a continue to the session shown), and so off its row
        let cont = try req("rq_st_cont")
        #expect(StartWords.olderRefusal(cont, pick: StartWords.pickOf(cont), takes: older) == StartWords.Sheet.olderXbind)
        #expect(StartWords.olderRefusal(cont, pick: StartWords.contChoice(StartWords.pickOf(cont), cont, false), takes: older).isEmpty, "a new session instead it takes")
        #expect(StartWords.appInPlace(cont, takes: older) == nil && StartWords.appInPlace(cont) != nil)
        // a Try again of a start that offers a session: declined (v0.3.84 would continue it by default)
        let offer = try req("rq_st_failed_offer")
        #expect(StartWords.olderRefusal(offer, pick: StartWords.pickOf(offer), takes: older) == StartWords.Sheet.olderXbind)
        #expect(StartWords.olderRefusal(offer, pick: StartWords.pickOf(offer), takes: ["seen-text", "seen-session"]) == StartWords.Sheet.olderXbind, "retry-continue it must say")
        #expect(StartWords.olderRefusal(offer, pick: StartWords.pickOf(offer), takes: StartWords.currentTakes).isEmpty)
        // a message: declined on an xbind that can't tell this app from one that doesn't show it
        let msg = try #require(DelegateRequest(json: v["messages"]?[0]?["json"]))
        #expect(StartWords.olderRefusal(msg, pick: nil, takes: older) == StartWords.Sheet.olderXbind)
        #expect(StartWords.olderRefusal(msg, pick: nil, takes: StartWords.currentTakes).isEmpty && StartWords.appInPlace(msg, takes: older) == nil)
        // a refusal of a current xbind's strict reading is xbind's answer, shown: there is no second send
        let r400 = APIResponse(status: 400, headers: ["Content-Type": "application/json"], body: JSONValue.object(["error": "need {grant?: …}"]).jsonData)
        #expect(DelegateOutcome.read(r400) == .failed("need {grant?: …}"))
        // the state says what it takes; an older xbind's says nothing
        #expect(DelegateState(json: ["workspace": true, "takes": ["seen-text", "retry-continue"]])?.takes == ["seen-text", "retry-continue"])
        #expect(DelegateState(json: ["workspace": true])?.takes.isEmpty == true)
    }
}

/// The session rows of a start, held to the web's (DelegationWordsTests
/// and DelegationStartWordsTests share it).
enum SessionRowsCheck {
    static func same(_ rows: DelegationWords.SessionRows, _ want: JSONValue?, _ id: String, brief: Bool = true) {
        func s(_ j: JSONValue?, _ k: String) -> String { j?[k]?.stringValue ?? "" }
        #expect(rows.agent == s(want, "agent"), "\(id): \(rows.agent)")
        #expect(rows.modeTag == s(want?["mode"], "tag") && rows.modeText == s(want?["mode"], "text") && rows.modeName == s(want?["mode"], "name"), "\(id)")
        #expect(rows.network == s(want, "network") && rows.others == s(want, "others"), "\(id)")
        if brief { #expect(rows.brief == s(want, "brief"), "\(id)") }
        #expect(rows.comes == s(want, "comes") && rows.resumed == s(want, "resumed"), "\(id)")
        // where xbind marked xbin's standing lines at the brief's end (D270): the text above them and the lines, apart
        #expect(rows.briefText == s(want, "briefText") && rows.standing == s(want, "standing"), "\(id): \(rows.briefText.prefix(20)) | \(rows.standing.prefix(20))")
        let whose = s(want, "trustWhose")
        #expect(rows.signInTrustWhose == whose, "\(id)")
        if want?["signin"]?["offer"]?.boolValue == true {
            #expect(rows.signIn == s(want, "runs") && rows.signInHolds.isEmpty, "\(id): \(rows.signIn)")
            // the tick is the app's own where xbind asks no trust (D266/D267); a trust line is the web's sheet's
            if whose.isEmpty {
                #expect(rows.signInTrust.isEmpty, "\(id): \(rows.signInTrust)")
            } else {
                #expect(rows.signInTrust.contains("on the web") && rows.signInTrust.contains("has no saved sign-in") && rows.signInTrust.contains("trust line"), "\(id)")
            }
        } else {
            #expect(rows.signIn == s(want?["signin"], "text") && rows.signInHolds.isEmpty && rows.signInTrust.isEmpty, "\(id): \(rows.signIn)")
        }
    }
}

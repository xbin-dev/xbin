import Foundation
import Testing
@testable import XbinAgent

// xbin's own slash commands (D316): the port of web/chat/commands.js and
// web/agent-commands.js against the web's own outputs (js-parity.json's
// `commands` and `agentTab` sections, native/tools/agent-parity.mjs), and
// the rules hack/chat-commands.test.mjs states, case by case.

private func offers(_ v: JSONValue?) -> [XbinCommands.Offer] {
    (v?.array ?? []).map {
        XbinCommands.Offer(name: $0["name"]?.string ?? "", disabled: $0["disabled"]?.string ?? "",
                           description: $0["description"]?.string ?? "", hint: $0["hint"]?.string ?? "")
    }
}

private func at(_ v: JSONValue?, _ i: Int) -> JSONValue? {
    guard let a = v?.array, i < a.count else { return nil }
    return a[i]
}

private func agentCommands(_ v: JSONValue?) -> [SlashCommand] { (v?.array ?? []).compactMap(SlashCommand.init(json:)) }

private func rowJSON(_ r: XbinCommands.Row) -> JSONValue {
    ["name": .string(r.name), "description": .string(r.description), "hint": .string(r.hint), "xbin": .bool(r.xbin),
     "disabled": .string(r.disabled), "aliases": .array(r.aliases.map { .string($0) })]
}

private func parsedJSON(_ p: XbinCommands.Parsed?) -> JSONValue {
    switch p {
    case nil: return .null
    case .agent(let name, let args)?: return ["by": "agent", "name": .string(name), "args": .string(args)]
    case .xbin(let name, let alias, let args, let disabled)?:
        return ["by": "xbin", "name": .string(name), "alias": .string(alias), "args": .string(args), "disabled": .string(disabled)]
    }
}

private func choices(_ v: JSONValue?) -> [XbinCommands.Choice] {
    (v?.array ?? []).map { XbinCommands.Choice(value: $0["value"]?.string ?? "", name: $0["name"]?.string ?? "", explicit: $0["explicit"]?.bool ?? false) }
}

private func facts(_ v: JSONValue?) -> AgentTabCommands.Facts {
    AgentTabCommands.Facts(providerName: v?["providerName"]?.string ?? "", provider: v?["provider"]?.string ?? "",
                           session: v?["session"]?.bool ?? false, restarting: v?["restarting"]?.bool ?? false,
                           status: v?["status"]?.string ?? "", history: v?["history"]?.bool ?? false, ended: v?["ended"]?.bool ?? false,
                           options: v?["options"]?.list(ConfigOption.self) ?? [], modes: v?["modes"]?.list(SessionMode.self) ?? [])
}

/// What an outcome does, in the shape the generator records the web's handler doing (a confirmation answered yes, a set that went).
private func runJSON(_ o: AgentTabCommands.Outcome) -> JSONValue {
    var says: [JSONValue] = []
    var picker: JSONValue = .null, confirm: JSONValue = .null, set: JSONValue = .null, event: JSONValue = .null
    var stopped = false
    switch o {
    case .clear(let provider, let say):
        says = [[.string(say), "ok"]]
        event = ["provider": .string(provider), "replace": true]
    case .stop(let say):
        says = [[.string(say), ""]]
        stopped = true
    case .openPicker(let id, let say):
        says = [[.string(say), ""]]
        picker = .string(id)
    case .refused(let id, let say):
        says = [[.string(say), "bad"]]
        picker = .string(id)
    case .set(let id, let value, let what, let name, let c):
        confirm = c.map { .string($0) } ?? .null
        set = [.string(id), .string(value)]
        says = [[.string(XbinCommands.Say.picked(what, name)), "ok"]]
    case .nothing:
        break
    }
    return ["says": .array(says), "picker": picker, "confirm": confirm, "set": set, "event": event, "stopped": .bool(stopped)]
}

@Suite struct CommandsParityTests {
    let p: JSONValue
    init() throws { p = try #require(try fixture("js-parity")["commands"]) }

    @Test func table() throws {
        let want = try #require(p["table"]?.array)
        #expect(want.count == XbinCommands.table.count)
        for (c, w) in zip(XbinCommands.table, want) {
            #expect(c.name == w["name"]?.string)
            #expect(c.aliases == (w["aliases"]?.array ?? []).compactMap(\.string), "\(c.name)'s aliases")
            #expect(c.args.rawValue == w["args"]?.string)
            #expect(c.hint == w["hint"]?.string)
            #expect(c.over.rawValue == w["over"]?.string)
            #expect(c.description == w["description"]?.string)
        }
    }

    @Test func words() throws {
        let s = try #require(p["say"])
        typealias S = XbinCommands.Say
        #expect(S.compacting == s["compacting"]?.string && S.compactQueued == s["compactQueued"]?.string)
        #expect(S.stopping == s["stopping"]?.string && S.nothingRuns == s["nothingRuns"]?.string && S.files == s["files"]?.string)
        #expect(S.offline == s["offline"]?.string && S.escape == s["escape"]?.string && S.title == s["title"]?.string)
        for c in s["noCompact"]?.array ?? [] { #expect(S.noCompact(at(c, 0)?.string ?? "") == at(c, 1)?.string) }
        for c in s["pickerOpen"]?.array ?? [] { #expect(S.pickerOpen(at(c, 0)?.string ?? "") == at(c, 1)?.string) }
        for c in s["noSuch"]?.array ?? [] { #expect(S.noSuch(at(c, 0)?.string ?? "", at(c, 1)?.string ?? "") == at(c, 2)?.string) }
        for c in s["several"]?.array ?? [] {
            #expect(S.several(at(c, 0)?.string ?? "", at(c, 1)?.string ?? "", (at(c, 2)?.array ?? []).compactMap(\.string)) == at(c, 3)?.string)
        }
        for c in s["picked"]?.array ?? [] { #expect(S.picked(at(c, 0)?.string ?? "", at(c, 1)?.string ?? "") == at(c, 2)?.string) }
    }

    @Test func menus() throws {
        for m in try #require(p["menus"]?.array) {
            let o = m["offer"]?.string ?? "", a = m["agent"]?.string ?? "", thing = m["thing"]?.string ?? ""
            let got = XbinCommands.menu(offer: offers(p["offers"]?[o]), agent: agentCommands(p["agents"]?[a]), thing: thing)
            #expect(JSONValue.array(got.map(rowJSON)) == m["rows"], "menu(\(o), \(a), \(thing.debugDescription))")
        }
    }

    @Test func parse() throws {
        let cases = try #require(p["parsed"]?.array)
        #expect(cases.count > 1000)
        for c in cases {
            let o = c["offer"]?.string ?? "", a = c["agent"]?.string ?? "", d = c["draft"]?.string ?? ""
            let got = XbinCommands.parse(d, offer: offers(p["offers"]?[o]), agent: agentCommands(p["agents"]?[a]))
            #expect(parsedJSON(got) == c["out"], "parse(\(d.debugDescription)) with \(o), \(a)")
        }
    }

    @Test func runners() throws {
        for c in try #require(p["runners"]?.array) {
            let o = c["offer"]?.string ?? "", a = c["agent"]?.string ?? "", n = c["name"]?.string ?? ""
            let got = XbinCommands.runner(n, offer: offers(p["offers"]?[o]), agent: agentCommands(p["agents"]?[a]))
            #expect(got.rawValue == c["out"]?.string, "runner(\(n.debugDescription)) with \(o), \(a)")
        }
    }

    @Test func typedAndTheMenuWhileTyping() throws {
        func menu(_ c: JSONValue) -> [XbinCommands.Row] {
            XbinCommands.menu(offer: offers(p["offers"]?[c["offer"]?.string ?? ""]), agent: agentCommands(p["agents"]?[c["agent"]?.string ?? ""]), thing: "session")
        }
        for c in try #require(p["typed"]?.array) {
            let d = c["draft"]?.string ?? ""
            #expect(JSONValue.of(XbinCommands.typed(menu: menu(c), draft: d)?.name) == c["out"], "typed(\(d.debugDescription)) with \(c["offer"]?.string ?? ""), \(c["agent"]?.string ?? "")")
        }
        for c in try #require(p["slashMenus"]?.array) {
            let d = c["draft"]?.string ?? ""
            #expect(XbinCommands.slashMenu(menu(c), draft: d).map(\.name) == (c["out"]?.array ?? []).compactMap(\.string),
                    "slashMenu(\(d.debugDescription)) with \(c["offer"]?.string ?? ""), \(c["agent"]?.string ?? "")")
        }
    }

    @Test func picks() throws {
        for c in try #require(p["picks"]?.array) {
            let n = c["name"]?.string ?? "", k = c["choices"]?.string ?? ""
            let want = c["out"]
            switch XbinCommands.pick(choices(p["choiceSets"]?[k]), name: n) {
            case .pick(let ch): #expect(want?["pick"]?.string == ch.value && want?["name"]?.string == ch.name, "pick(\(k), \(n.debugDescription))")
            case .many(let cs):
                let w: [[String]] = (want?["many"]?.array ?? []).map { (e: JSONValue) -> [String] in [at(e, 0)?.string ?? "", at(e, 1)?.string ?? ""] }
                let g: [[String]] = cs.map { [$0.value, $0.name] }
                #expect(w == g, "many(\(k), \(n.debugDescription))")
            case .none: #expect(want?["none"]?.bool == true, "none(\(k), \(n.debugDescription))")
            }
        }
    }

    @Test func help() throws {
        for c in try #require(p["helps"]?.array) {
            let o = c["offer"]?.string ?? "", a = c["agent"]?.string ?? "", who = c["agentName"]?.string ?? ""
            let menu = XbinCommands.menu(offer: offers(p["offers"]?[o]), agent: agentCommands(p["agents"]?[a]), thing: "session")
            let h = XbinCommands.help(menu: menu, agentName: who)
            let w = try #require(c["help"])
            #expect(h.title == w["title"]?.string && h.others == w["others"]?.string && h.escape == w["escape"]?.string, "help(\(o), \(a), \(who))")
            let rows: JSONValue = .array(h.rows.map {
                ["name": .string($0.name), "also": .array($0.also.map { .string($0) }), "by": .string($0.by), "text": .string($0.text), "disabled": .string($0.disabled)]
            })
            #expect(rows == w["rows"], "help rows (\(o), \(a), \(who))")
            #expect(XbinCommands.helpText(h) == c["text"]?.string, "helpText(\(o), \(a), \(who))")
        }
    }
}

@Suite struct AgentTabParityTests {
    let p: JSONValue
    init() throws { p = try #require(try fixture("js-parity")["agentTab"]) }

    @Test func offers() throws {
        for c in try #require(p["offers"]?.array) {
            let k = c["facts"]?.string ?? ""
            let got = AgentTabCommands.offer(facts(p["facts"]?[k]))
            let want = (c["out"]?.array ?? []).map { ($0["name"]?.string ?? "", $0["disabled"]?.string ?? "") }
            #expect(got.map(\.name) == want.map(\.0), "offer(\(k)) names")
            #expect(got.map(\.disabled) == want.map(\.1), "offer(\(k)) reasons")
        }
    }

    @Test func runs() throws {
        let cases = try #require(p["runs"]?.array)
        #expect(cases.count > 100)
        for c in cases {
            let k = c["facts"]?.string ?? "", n = c["name"]?.string ?? "", a = c["args"]?.string ?? ""
            let got = AgentTabCommands.decide(n, args: a, facts: facts(p["facts"]?[k]))
            #expect(runJSON(got) == c["out"], "/\(n) \(a) on \(k): \(got)")
        }
    }
}

@Suite struct CommandsRuleTests {
    let offer: [XbinCommands.Offer] = [.init(name: "compact"), .init(name: "clear"), .init(name: "stop", disabled: "nothing is running"), .init(name: "model"), .init(name: "help")]
    let claude = [SlashCommand(name: "compact", description: "Clear conversation history but keep a summary"), SlashCommand(name: "init", description: "Write a CLAUDE.md"),
                  SlashCommand(name: "review", description: "Review a pull request", hint: "pr number")]

    @Test func anExactCommandRunsHere() {
        #expect(XbinCommands.parse("/clear", offer: offer, agent: []) == .xbin(name: "clear", alias: "", args: "", disabled: ""))
        #expect(XbinCommands.parse("/new", offer: offer, agent: []) == .xbin(name: "clear", alias: "new", args: "", disabled: ""))
        #expect(XbinCommands.parse("/clear \n", offer: offer, agent: []) == .xbin(name: "clear", alias: "", args: "", disabled: ""))
        #expect(XbinCommands.parse("/model gpt-5.1", offer: offer, agent: []) == .xbin(name: "model", alias: "", args: "gpt-5.1", disabled: ""))
        #expect(XbinCommands.parse("/stop", offer: offer, agent: []) == .xbin(name: "stop", alias: "", args: "", disabled: "nothing is running"))
    }

    /// hack/chat-commands.test.mjs's "everything else is a message, as before".
    @Test func everythingElseIsAMessage() {
        for s in ["/etc/hosts is broken", "/etc/hosts", "/compactly", "/clear please", "/clear\nand then this", "/model which one is best for this?",
                  "/model gpt 5", " /clear", "//clear", "//compact", "clear", "", "/", "/ clear", "hi /clear", "/foo", "/learn",
                  "/stop now", "/model\nsecond line"] {
            #expect(XbinCommands.parse(s, offer: offer, agent: []) == nil, "\(s.debugDescription)")
        }
        #expect(XbinCommands.parse("/clear", offer: [], agent: []) == nil) // a surface that offers nothing: today's behaviour
    }

    @Test func theAgentsOwnCommandWinsForItsContextAndTheTabsControlsStayXbins() {
        #expect(XbinCommands.parse("/compact", offer: offer, agent: claude) == .agent(name: "compact", args: ""))
        #expect(XbinCommands.parse("/compact focus on the tests", offer: offer, agent: claude) == .agent(name: "compact", args: "focus on the tests"))
        let oc = [SlashCommand(name: "new", description: "start a new session")]
        #expect(XbinCommands.parse("/new", offer: offer, agent: oc) == .agent(name: "new", args: ""))
        #expect(XbinCommands.parse("/clear", offer: offer, agent: oc) == .xbin(name: "clear", alias: "", args: "", disabled: ""))
        let own = [SlashCommand(name: "stop"), SlashCommand(name: "help"), SlashCommand(name: "model"), SlashCommand(name: "compact")]
        let has: [XbinCommands.Offer] = ["compact", "clear", "stop", "model", "help"].map { .init(name: $0) }
        #expect(XbinCommands.runner("stop", offer: has, agent: own) == .xbin)
        #expect(XbinCommands.runner("help", offer: has, agent: own) == .xbin)
        #expect(XbinCommands.runner("stop", offer: [.init(name: "stop", disabled: "nothing is running")], agent: own) == .xbin)
        #expect(XbinCommands.runner("model", offer: has, agent: own) == .xbin)
        #expect(XbinCommands.runner("model", offer: [.init(name: "model", disabled: "it offers no model choice")], agent: own) == .agent)
        #expect(XbinCommands.runner("compact", offer: has, agent: own) == .agent)
        #expect(XbinCommands.menu(offer: has, agent: own).map { [$0.name, $0.xbin ? "xbin" : "agent"] }
            == [["compact", "agent"], ["clear", "xbin"], ["stop", "xbin"], ["model", "xbin"], ["help", "xbin"]])
    }

    @Test func pickName() {
        let models = [XbinCommands.Choice(value: "anthropic/claude-sonnet-4-5", name: "Claude Sonnet 4.5"),
                      XbinCommands.Choice(value: "anthropic/claude-opus-4-5", name: "Claude Opus 4.5"), XbinCommands.Choice(value: "openai/gpt-5.1", name: "gpt-5.1")]
        #expect(XbinCommands.pick(models, name: "GPT_5.1") == .pick(models[2]))
        #expect(XbinCommands.pick(models, name: "opus") == .pick(models[1]))
        #expect(XbinCommands.pick(models, name: "claude") == .many([models[0], models[1]]))
        #expect(XbinCommands.pick(models, name: "llama") == .none)
    }

    @Test func helpRowsSayWhoseAndWhyNot() {
        let h = XbinCommands.help(menu: XbinCommands.menu(offer: offer, agent: claude), agentName: "Claude Code")
        #expect(h.rows.map { [$0.name, $0.by] } == [["compact", "Claude Code"], ["clear", "xbin"], ["stop", "xbin"], ["model", "xbin"], ["help", "xbin"],
                                                     ["init", "Claude Code"], ["review", "Claude Code"]])
        let t = XbinCommands.helpText(h)
        #expect(t.hasPrefix("Commands here\n"))
        #expect(t.contains("/clear (or /new): Start over"))
        #expect(t.contains("/stop: Stop the running turn (not now: nothing is running)"))
        #expect(!t.contains("·"))
    }

    @Test func theComposersStep() {
        #expect(XbinCommands.step(name: "clear", alias: "", args: "", disabled: "", filesStaged: true) == .refuseFiles(XbinCommands.Say.files))
        #expect(XbinCommands.step(name: "stop", alias: "", args: "", disabled: "nothing is running", filesStaged: false) == .disabled("/stop: nothing is running"))
        #expect(XbinCommands.step(name: "help", alias: "", args: "", disabled: "", filesStaged: false) == .help)
        #expect(XbinCommands.step(name: "clear", alias: "new", args: "", disabled: "", filesStaged: false) == .run(name: "clear", alias: "new", args: ""))
    }
}

@Suite struct AgentTabDecisionTests {
    let model = ConfigOption(json: j(#"{"id":"model","name":"Model","category":"model","type":"select","currentValue":"a","options":[{"value":"fake-default","name":"Fake default"},{"value":"fake-fast","name":"Fake fast"},{"value":"big","name":"Big one"}]}"#))!
    let modes = [j(#"{"id":"ask","name":"Ask before acting"}"#), j(#"{"id":"yolo","name":"Yolo","explicit":true}"#)].compactMap(SessionMode.init(json:))

    func facts(_ status: String) -> AgentTabCommands.Facts {
        AgentTabCommands.Facts(providerName: "Fake agent", provider: "fake", session: true, status: status, options: [model], modes: modes)
    }

    @Test func clearWhileATurnRunsIsRefusedInWords() {
        let offer = AgentTabCommands.offer(facts("running"))
        let parsed = XbinCommands.parse("/clear", offer: offer, agent: [])
        #expect(parsed == .xbin(name: "clear", alias: "", args: "", disabled: "a turn is running: /stop it first"))
        #expect(XbinCommands.step(name: "clear", alias: "", args: "", disabled: "a turn is running: /stop it first", filesStaged: false)
            == .disabled("/clear: a turn is running: /stop it first"))
        // idle: the same agent in this one's place
        #expect(AgentTabCommands.offer(facts("idle")).first { $0.name == "clear" }?.disabled == "")
        #expect(AgentTabCommands.decide("clear", args: "", facts: facts("idle"))
            == .clear(provider: "fake", say: "Starting a new Fake agent session; this one is ended and kept in History."))
    }

    @Test func modelByNameNoneOneOrSeveral() {
        #expect(AgentTabCommands.decide("model", args: "", facts: facts("idle")) == .openPicker(id: "model", say: "The model picker is open."))
        #expect(AgentTabCommands.decide("model", args: "llama", facts: facts("idle"))
            == .refused(openPicker: "model", say: "No model is called ‘llama’: pick one in the model picker."))
        #expect(AgentTabCommands.decide("model", args: "fast", facts: facts("idle"))
            == .set(id: "model", value: "fake-fast", what: "model", name: "Fake fast", confirm: nil))
        #expect(AgentTabCommands.decide("model", args: "fake", facts: facts("idle"))
            == .refused(openPicker: "model", say: "‘fake’ could be Fake default, Fake fast: pick one in the model picker."))
    }

    @Test func aModeThatStopsAskingIsConfirmedFirst() {
        #expect(AgentTabCommands.decide("mode", args: "yolo", facts: facts("idle"))
            == .set(id: "mode", value: "yolo", what: "mode", name: "Yolo",
                    confirm: "Switch Fake agent to Yolo? It stops asking before it edits files or runs commands in this conversation."))
        #expect(AgentTabCommands.decide("mode", args: "ask", facts: facts("idle")) == .set(id: "mode", value: "ask", what: "mode", name: "Ask before acting", confirm: nil))
    }

    @Test func compactWithoutTheAgentsOwnSaysSoAndSendsNothing() {
        let offer = AgentTabCommands.offer(facts("idle"))
        #expect(XbinCommands.parse("/compact", offer: offer, agent: []) == .xbin(name: "compact", alias: "", args: "", disabled: "Fake agent has no /compact"))
        #expect(XbinCommands.parse("/compact", offer: offer, agent: [SlashCommand(name: "compact")]) == .agent(name: "compact", args: ""))
    }

    @Test func anEndedTabOffersNothing() {
        var f = facts("idle")
        f.ended = true
        #expect(AgentTabCommands.offer(f).isEmpty)
        #expect(XbinCommands.parse("/clear", offer: AgentTabCommands.offer(f), agent: []) == nil)
    }
}

/// What /clear said, against what the screen then shows (D326): its
/// "Starting a new … session" holds while the session it started lives,
/// and goes when that one ends before it answered — the ended line with
/// xbind's why is the news then; a refused start's words stay.
@Suite struct ClearSaidTests {
    let words = AgentTabCommands.Say.clearing("Fake agent")
    typealias Said = AgentTabCommands.Said

    @Test func theStartingLineGoesWithAStartThatDied() {
        let said = Said.started(Said(text: words, tone: .ok), "new", clearing: words)
        #expect(said?.starts == "new")
        #expect(Said.after(said, ended: "old") == said, "the old session's end is not this line's news")
        #expect(Said.after(said, ended: "new") == nil, "the new one ended: the line goes")
    }

    @Test func aRefusedStartKeepsItsWords() {
        // the create call refused: the line says why, in the bad tone, on the old session — ended
        let refused = Said(text: "you have 1 terminal or agent session open", tone: .bad)
        #expect(Said.after(refused, ended: "old") == refused)
        #expect(Said.started(refused, "new", clearing: words) == refused, "never bound: it is not the starting line")
    }

    @Test func onlyTheStartingLineIsBound() {
        #expect(Said.started(nil, "new", clearing: words) == nil, "dismissed meanwhile: nothing comes back")
        let other = Said(text: XbinCommands.Say.stopping, tone: .info)
        #expect(Said.started(other, "new", clearing: words) == other, "another command's line since")
        #expect(Said.after(other, ended: "new") == other)
        let bound = Said.started(Said(text: words, tone: .ok), "first", clearing: words)
        #expect(Said.started(bound, "second", clearing: words)?.starts == "first", "bound once")
        #expect(Said.after(nil, ended: "new") == nil)
    }
}

@Suite struct AgentAPIErrorTests {
    @Test func aLimitRefusalKeepsItsCode() {
        let body = Data(#"{"error":"you have 1 terminal or agent session open, your own limit in this workspace (set by a workspace admin): close some, or ask a workspace admin to raise it","refusal":"limit","cap":"person","docs":"/docs/isolation.md"}"#.utf8)
        let e = AgentAPIError(HTTPResponse(status: 409, headers: [:], body: body))
        #expect(e.isLimit && e.cap == "person")
        #expect(e.description.hasPrefix("you have 1 terminal or agent session open"))
        #expect(!e.looksLikeAuth)
        #expect(!AgentAPIError(status: 409, message: "a turn is running").isLimit)
    }
}

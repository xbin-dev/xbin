import SwiftUI
import UIKit
import XbinAgent
import XbinCore
import XbinRenderer

// xbin's own slash commands in the Agent tab (D316) — the app's half of
// web/agent-commands.js: the menu over the composer (xbin's commands with
// the coding agent's, xbin's wearing an "xbin" tag), what an exact command
// does, /help, the pickers a command opens, and the line that says what a
// command came to. The table, the parse, the clash rule, the offer and the
// handlers' choices are XbinAgent's (XbinCommands, AgentTabCommands), held
// to the web's own output by its parity tests.

/// What a command came to: a line over the composer, bound to the session
/// whose start it announces (/clear's) — it goes when that one ends
/// (AgentTabCommands.Said).
typealias AgentSaid = AgentTabCommands.Said

/// The picker a command opened: a session option (the model, the effort)
/// or its modes, with the value it has now.
struct CommandPicker: Identifiable, Equatable {
    /// The option's id ("mode" for the modes).
    let id: String
    let title: String
    let current: String
    let values: [SettingPicker.Value]
    /// Why it opened when a name picked no one choice (the said line's words).
    var note: String?
}

/// /help's list as a sheet's item.
struct HelpItem: Identifiable {
    let help: XbinCommands.Help
    var id: String { help.title }
}

/// A choice set once the person says yes (a mode that stops the agent asking).
struct PendingChoice: Identifiable, Equatable {
    let id: String
    let value: String
    /// model, mode or effort: the words of the line that says it was set.
    let what: String
    let name: String
    let confirm: String
}

extension AgentScreenModel {
    /// The facts xbin's commands read (the web's xbinOffer reads <bx-agent>'s).
    var commandFacts: AgentTabCommands.Facts {
        AgentTabCommands.Facts(providerName: provider?.name ?? providerID ?? "", provider: providerID ?? "",
                               session: sessionID != nil, restarting: restarting || clearing || between,
                               status: rows.loaded ? rows.state.status.rawValue : "", ended: ended,
                               options: rows.state.options, modes: rows.state.availableModes(provider: provider))
    }

    /// The menu's rows: xbin's commands the tab offers with the agent's advertised ones.
    var commandMenu: [XbinCommands.Row] {
        XbinCommands.menu(offer: AgentTabCommands.offer(commandFacts), agent: state?.commands ?? [], thing: "session")
    }

    /// Says what a command came to: the line over the composer, and VoiceOver hears it.
    func say(_ text: String, _ tone: AgentSaid.Tone = .info) {
        said = text.isEmpty ? nil : AgentSaid(text: text, tone: tone)
        if !text.isEmpty { AccessibilityNotification.Announcement(text).post() }
    }

    /// The draft is one of xbin's commands: run it, or say why it can't —
    /// true when it was one (nothing is sent then). A command with files
    /// staged is refused and the files stay; a disabled one keeps its text.
    func runCommand() -> Bool {
        let offer = AgentTabCommands.offer(commandFacts)
        guard !offer.isEmpty,
              case .xbin(let name, let alias, let args, let disabled)? = XbinCommands.parse(draft, offer: offer, agent: state?.commands ?? [])
        else { return false }
        switch XbinCommands.step(name: name, alias: alias, args: args, disabled: disabled, filesStaged: !attachments.isEmpty) {
        case .refuseFiles(let words):
            say(words, .bad)
        case .disabled(let words):
            say(words)
        case .help:
            draft = ""
            suggested = nil
            said = nil
            help = XbinCommands.help(menu: commandMenu, agentName: commandFacts.providerName)
        case .run(let name, _, let args):
            draft = ""
            suggested = nil
            said = nil
            Task { await run(name, args: args) }
        }
        return true
    }

    /// What xbin's command comes to here (AgentTabCommands.decide), done.
    func run(_ name: String, args: String) async {
        switch AgentTabCommands.decide(name, args: args, facts: commandFacts) {
        case .clear(let provider, let words):
            say(words, .ok)
            // the line holds while the session it announces lives: a start that dies goes with it
            if let started = await clear(provider: provider) {
                let bound = AgentSaid.started(said, started, clearing: words)
                if bound != said { said = bound }
                if ended, sessionID == started { saidSeen(ended: started) }
            }
        case .stop(let words):
            say(words)
            await stopTurn()
        case .openPicker(let id, let words):
            if openPicker(id, note: nil) { say(words) }
        case .refused(let id, let words):
            _ = openPicker(id, note: words)
            say(words, .bad)
        case .set(let id, let value, let what, let name, let confirm):
            if let confirm {
                pendingChoice = PendingChoice(id: id, value: value, what: what, name: name, confirm: confirm)
            } else {
                await setChoice(id, value, what: what, name: name)
            }
        case .nothing:
            break
        }
    }

    /// Opens the picker of option `id` (as the session's pickers have it) — false when it has none.
    func openPicker(_ id: String, note: String?) -> Bool {
        guard let p = state?.pickers(provider: provider).first(where: { $0.id == id }) else { return false }
        let title = p.isMode ? "Mode" : p.label.prefix(1).uppercased() + p.label.dropFirst()
        commandPicker = CommandPicker(id: p.id, title: title, current: p.current, values: p.values, note: note)
        return true
    }

    /// A choice in a command's picker: a mode that stops the agent asking is confirmed first.
    func choose(_ picker: CommandPicker, _ v: SettingPicker.Value) async {
        commandPicker = nil
        let what = picker.id == "mode" || picker.title == "Mode" ? "mode" : picker.title.lowercased()
        if v.warning {
            pendingChoice = PendingChoice(id: picker.id, value: v.value, what: what, name: v.label,
                                          confirm: AgentTabCommands.Say.modeConfirm(commandFacts.providerName.isEmpty ? "the agent" : commandFacts.providerName, v.label))
            return
        }
        await setChoice(picker.id, v.value, what: what, name: v.label)
    }

    /// The person said yes to a pending choice.
    func confirmChoice(_ c: PendingChoice) async {
        pendingChoice = nil
        await setChoice(c.id, c.value, what: c.what, name: c.name)
    }

    /// Sets a session option and says what came of it.
    func setChoice(_ id: String, _ value: String, what: String, name: String) async {
        do {
            try await setOption(id, to: value)
            say(XbinCommands.Say.picked(what, name), .ok)
        } catch {
            let why = describe(error)
            say(why.isEmpty ? AgentTabCommands.Say.notChanged(what) : why, .bad)
        }
    }

    /// /clear: a new session of the same coding agent in this one's place
    /// — as the launcher starts one, on this one's tiles and the same kind of
    /// sandbox, with this one's model and (one that asks) mode — and this one ends; its
    /// transcript is kept in History (a prompted one: xbind keeps no
    /// empty session), where a coding agent that can reopen it continues it. This one
    /// ends first, so a person at their session limit can still start over
    /// (D320): while xbind lets the old one go it still counts, so a start
    /// refused at the limit waits for that and goes once more. The new
    /// session's id, nil when none started (the refusal is said).
    func clear(provider: String) async -> String? {
        guard let old = sessionID, let cwd, !clearing, !between else { return nil }
        clearing = true
        tabLink?.startsAnother(true)
        defer {
            clearing = false
            tabLink?.startsAnother(false)
        }
        let st = rows.state
        let model = st.options.first { $0.type == "select" && ($0.category == "model" || $0.id == "model") }?.currentValue
        let mode = st.currentMode.flatMap { m in st.availableModes(provider: self.provider).first { $0.id == m && !$0.explicit }?.id }
        let vm = workspace.sessions.first { $0.id == old }?.vm == true
        let req = CreateAgentSession(cwd: cwd, tiles: on.wire, provider: provider.isEmpty ? (providerID ?? "") : provider, mode: mode, model: model,
                                     vm: vm ? true : nil)
        stop() // the old session's end is not this screen's news any more
        try? await client.end(old)
        do {
            let info = try await startInPlace(of: old, cwd: cwd, req)
            providerID = req.provider
            several = info.tiles
            homeIsFresh = info.homeIsFresh
            startedSignedOut = info.waitsForSignin
            signInCommand = nil
            error = nil
            sessionID = info.id
            attach(info.id)
            replaced(old, by: info.id)
            await workspace.refreshSessions()
            return info.id
        } catch {
            attach(old) // the old one as it is now: ended, its transcript readable
            say(describe(error), .bad) // bound to no session: it stays on the old one, ended
            return nil
        }
    }

    /// Session `id` is seen ended: what a command said of its start goes —
    /// the ended line, with xbind's why, is the news (AgentSaid.after).
    func saidSeen(ended id: String) {
        let next = AgentSaid.after(said, ended: id)
        if next != said { said = next }
    }

    private func startInPlace(of old: String, cwd: String, _ req: CreateAgentSession) async throws -> SessionInfo {
        do {
            return try await client.create(req)
        } catch let e as AgentAPIError where e.isLimit {
            for _ in 0..<24 { // up to 6 s: the old session's sandbox comes down
                try? await Task.sleep(for: .milliseconds(250))
                if let open = try? await client.sessions(cwd: cwd), !open.contains(where: { $0.id == old }) { break }
            }
            return try await client.create(req)
        }
    }
}

/// What sits between the transcript and the composer: the stream's trouble,
/// an error in xbind's words, the ended state, xbin's slash menu (D316) and
/// what a command came to.
struct AgentComposerLines: View {
    let model: AgentScreenModel

    var body: some View {
        let m = model
        VStack(spacing: 0) {
            if let p = m.streamProblem {
                Label { Text(verbatim: p) } icon: { Image(systemName: XbinGlyphs.symbol("warning")) }
                    .font(.footnote).foregroundStyle(XbinColor.warn).padding(.horizontal)
            }
            if let e = m.error, !m.ended {
                // the whole of xbind's words (a start that failed says how, D315; a limit which one, D320): wrapped,
                // selectable; a tap clears it. Ended, the ended line says it (once).
                Text(verbatim: e).font(.footnote).foregroundStyle(XbinColor.danger)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal)
                    .onTapGesture { m.error = nil }
                    .accessibilityIdentifier("agent-error")
            }
            AgentGoingLine(model: m)
            AgentEndedLine(model: m)
            AgentCommandMenu(model: m)
            AgentSaidLine(model: m)
        }
    }
}

/// The sheets and the confirmation xbin's commands bring up: /help, a
/// picker, "Let the agent stop asking?".
struct AgentCommandSheets: ViewModifier {
    let model: AgentScreenModel

    func body(content: Content) -> some View {
        let m = model
        // (a setter writes only a change: an observable's every write is a change to SwiftUI, and a presentation may
        // write its binding back while the view updates)
        let help = Binding<HelpItem?>(get: { m.help.map(HelpItem.init) }, set: { if $0 == nil, m.help != nil { m.help = nil } })
        let picker = Binding<CommandPicker?>(get: { m.commandPicker }, set: { if m.commandPicker != $0 { m.commandPicker = $0 } })
        let confirming = Binding<Bool>(get: { m.pendingChoice != nil }, set: { if !$0, m.pendingChoice != nil { m.pendingChoice = nil } })
        content
            .sheet(item: help) { h in AgentHelpSheet(help: h.help) }
            .sheet(item: picker) { p in AgentPickerSheet(model: m, picker: p) }
            .alert(AgentTabCommands.Say.confirmTitle, isPresented: confirming) {
                Button("Cancel", role: .cancel) { m.pendingChoice = nil }
                Button(AgentTabCommands.Say.confirmAllow, role: .destructive) {
                    if let c = m.pendingChoice { Task { await m.confirmChoice(c) } }
                }
            } message: {
                Text(verbatim: m.pendingChoice?.confirm ?? "")
            }
    }
}

/// The small label xbin's rows wear in the menu and in /help ("xbin": xbin
/// runs it here, it is not sent to the agent) — the app's square tag.
struct XbinCommandTag: View {
    var body: some View {
        Text(verbatim: "xbin")
            .font(.caption2.weight(.bold))
            .foregroundStyle(XbinColor.accent)
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.accent, lineWidth: 1))
            .accessibilityLabel(Text("xbin command"))
    }
}

/// The slash menu over the composer while a command is being typed — or,
/// once a whole command is typed, the line that says what Send will do.
struct AgentCommandMenu: View {
    let model: AgentScreenModel
    /// The rows' own height: the menu is as tall as they are, up to
    /// `maxHeight`, then scrolls (a fixed height: the transcript above gives way).
    @State private var rowsHeight: CGFloat = 0
    static let maxHeight: CGFloat = 264

    var body: some View {
        let m = model
        if !m.ended, m.sessionID != nil, m.draft.hasPrefix("/") {
            let menu = m.commandMenu
            let rows = XbinCommands.slashMenu(menu, draft: m.draft)
            if !rows.isEmpty {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(rows) { r in row(r) }
                    }
                    .background(GeometryReader { g in
                        Color.clear
                            .onAppear { measured(g.size.height) }
                            .onChange(of: g.size.height) { _, h in measured(h) }
                    })
                }
                .frame(height: min(max(rowsHeight, 44), Self.maxHeight))
                .background(XbinColor.surface, in: .xbinPlate)
                .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
                .padding(.horizontal, 12)
                .padding(.top, 6)
                .accessibilityElement(children: .contain)
                .accessibilityLabel(Text("Commands"))
                .accessibilityIdentifier("agent-slash-menu")
            } else if let x = XbinCommands.typed(menu: menu, draft: m.draft) {
                hint(name: x.name, text: x.disabled.isEmpty ? x.description : "Not now: \(x.disabled)", xbin: true)
            } else if let h = SlashCompletion.hint(m.state?.commands ?? [], draft: m.draft) {
                hint(name: h.name, text: h.hint, xbin: false)
            }
        }
    }

    private func measured(_ h: CGFloat) {
        if abs(h - rowsHeight) > 0.5 { rowsHeight = h }
    }

    private func row(_ r: XbinCommands.Row) -> some View {
        Button {
            model.draft = "/\(r.name) "
            model.said = nil
        } label: {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(verbatim: "/\(r.name)").font(.subheadline.weight(.semibold).monospaced())
                        .foregroundStyle(r.disabled.isEmpty ? XbinColor.text : XbinColor.muted)
                    if r.xbin { XbinCommandTag() }
                    if !r.hint.isEmpty {
                        Text(verbatim: r.hint).font(.footnote.monospaced()).foregroundStyle(XbinColor.muted)
                    }
                }
                let words = r.disabled.isEmpty ? r.description : "Not now: \(r.disabled)"
                if !words.isEmpty {
                    Text(verbatim: words).font(.footnote).foregroundStyle(XbinColor.muted)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("slash:\(r.xbin ? "xbin" : "agent"):\(r.name)")
    }

    private func hint(name: String, text: String, xbin: Bool) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            if xbin { XbinCommandTag() }
            Text(verbatim: "/\(name)").font(.footnote.weight(.semibold).monospaced())
            Text(verbatim: text).font(.footnote).foregroundStyle(XbinColor.muted)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 16)
        .padding(.top, 6)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("agent-slash-hint")
    }
}

/// What the last command came to, over the composer (a status line: its
/// words are announced when they come).
struct AgentSaidLine: View {
    let model: AgentScreenModel

    var body: some View {
        if let s = model.said {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: XbinGlyphs.symbol(s.tone == .bad ? "warning" : s.tone == .ok ? "ok" : "info"))
                    .font(.footnote)
                    .foregroundStyle(s.tone == .bad ? XbinColor.warn : s.tone == .ok ? XbinColor.ok : XbinColor.muted)
                    .accessibilityHidden(true)
                Text(verbatim: s.text).font(.footnote)
                    .foregroundStyle(s.tone == .bad ? XbinColor.warn : XbinColor.text)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                Spacer(minLength: 0)
                Button { model.said = nil } label: {
                    Image(systemName: "xmark").font(.caption2.weight(.bold)).foregroundStyle(XbinColor.muted)
                        .frame(width: 28, height: 28).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text("Dismiss"))
            }
            .padding(.horizontal, 16)
            .padding(.top, 6)
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("agent-said")
        }
    }
}

/// The session has ended (here, elsewhere, or by the person's workspace
/// agent, D321): said once over the disabled composer, with why where the
/// session said why — xbind's sentence for a start whose coding agent ended
/// before it answered (`why`, D329: also when nobody sent a message), or
/// the error that quotes it, else the error, else its last status's detail
/// (AgentSessionState.endedWhy) — whole, wrapping and selectable.
struct AgentEndedLine: View {
    let model: AgentScreenModel

    var body: some View {
        let m = model
        if m.ended {
            // (xbin's own line at the conversation's end says why already: "the agent process ended" adds nothing)
            let last = m.rows.rows.last.map { if case .notice(let n) = $0.item { !n.info } else { false } } ?? false
            let why = last && (m.error ?? "").isEmpty && (m.state?.why ?? "").isEmpty ? "" : m.state?.endedWhy(error: m.error) ?? m.error ?? ""
            let failed = m.state?.status == .error || m.error != nil || !(m.state?.why ?? "").isEmpty
            // xbind keeps a prompted session's transcript in History, never an empty one's
            let prompted = m.rows.state.lastTurn != nil || m.rows.rows.contains { r in
                if case .message(let msg) = r.item, case .user = msg.role { return true }
                return false
            }
            VStack(alignment: .leading, spacing: 4) {
                Label { Text(prompted ? "This session has ended. Its transcript is kept in History." : "This session has ended.") } icon: {
                    Image(systemName: "stop.circle")
                }
                .font(.footnote.weight(.semibold))
                if !why.isEmpty {
                    Text(verbatim: why).font(.footnote)
                        .foregroundStyle(failed ? XbinColor.danger : XbinColor.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                        .accessibilityIdentifier("agent-ended-why")
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 16)
            .padding(.top, 6)
            // its parts, each read once (the selectable why stays an element of its own: combined, VoiceOver read it twice)
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("agent-ended")
        }
    }
}

/// /help: the commands here, drawn locally (no model is asked) — xbin's
/// with the tag, the agent's as its own, one that can't run now with why,
/// and how to send a line that starts with "/" as it is.
struct AgentHelpSheet: View {
    let help: XbinCommands.Help
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                Section {
                    ForEach(Array(help.rows.enumerated()), id: \.offset) { _, r in
                        VStack(alignment: .leading, spacing: 3) {
                            HStack(spacing: 6) {
                                Text(verbatim: "/\(r.name)").font(.subheadline.weight(.semibold).monospaced())
                                ForEach(r.also, id: \.self) { a in
                                    Text(verbatim: "/\(a)").font(.subheadline.monospaced()).foregroundStyle(XbinColor.muted)
                                }
                                if r.by == "xbin" { XbinCommandTag() }
                            }
                            if !r.text.isEmpty { Text(verbatim: r.text).font(.footnote) }
                            if !r.disabled.isEmpty {
                                Text(verbatim: "Not now: \(r.disabled).").font(.footnote).foregroundStyle(XbinColor.muted)
                            }
                        }
                        .padding(.vertical, 2)
                        .accessibilityElement(children: .combine)
                        .accessibilityIdentifier("help:\(r.name)")
                    }
                } footer: {
                    VStack(alignment: .leading, spacing: 6) {
                        if !help.others.isEmpty { Text(verbatim: help.others) }
                        Text(verbatim: help.escape).accessibilityIdentifier("help-escape")
                    }
                    .padding(.top, 4)
                }
            }
            .navigationTitle(Text(verbatim: help.title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
        }
        .presentationDetents([.medium, .large])
        .accessibilityIdentifier("agent-help")
    }
}

/// The picker a command opened: the option's values, the current one
/// checked, a mode that stops the agent asking marked (and confirmed when
/// picked); why it opened, when a name picked no one choice.
struct AgentPickerSheet: View {
    let model: AgentScreenModel
    let picker: CommandPicker
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                Section {
                    ForEach(picker.values) { v in
                        Button {
                            Task { await model.choose(picker, v) }
                        } label: {
                            HStack(alignment: .firstTextBaseline) {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(verbatim: v.label).foregroundStyle(XbinColor.text)
                                    if v.warning {
                                        Text("Stops asking before it edits files or runs commands")
                                            .font(.caption).foregroundStyle(XbinColor.warn)
                                    }
                                    if let d = v.description, !d.isEmpty {
                                        Text(verbatim: d).font(.caption).foregroundStyle(XbinColor.muted)
                                    }
                                }
                                Spacer(minLength: 8)
                                if v.value == picker.current {
                                    Image(systemName: "checkmark").foregroundStyle(XbinColor.accent).accessibilityHidden(true)
                                }
                            }
                            .contentShape(Rectangle())
                        }
                        .accessibilityAddTraits(v.value == picker.current ? .isSelected : [])
                        .accessibilityIdentifier("pick:\(v.value)")
                    }
                } header: {
                    if let note = picker.note {
                        Text(verbatim: note).textCase(nil).foregroundStyle(XbinColor.warn)
                    }
                }
            }
            .navigationTitle(Text(verbatim: picker.title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
        }
        .presentationDetents([.medium, .large])
        .accessibilityIdentifier("agent-picker:\(picker.id)")
    }
}

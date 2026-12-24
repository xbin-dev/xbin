import SwiftUI
import XbinCore
import XbinRenderer
import XbinRendererModel

// The chrome's own panels for the workspace agent (D233): "What my agent
// did" — the person's log, which the agent and its view can't read — and
// Preferences; and what is always allowed, with Take back, the second part
// of Approvals (InboxView, D412). All of it reads and writes with the
// device's session; none is the agent's to draw.

struct AgentPanelSheet: View {
    let workspace: WorkspaceModel
    let panel: AgentPanel
    @Environment(SceneModel.self) private var scene

    var body: some View {
        NavigationStack {
            Group {
                switch panel {
                case .approvals: EmptyView() // (InboxView: AgentChromeSheets)
                case .activity: AgentActivityView(workspace: workspace)
                case .prefs: AgentPrefsView(workspace: workspace)
                case .setup: AgentSetupView(workspace: workspace)
                }
            }
            .concreteBackground()
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { scene.agentPanel = nil } } }
        }
    }

    private var title: String {
        switch panel {
        case .approvals: return "Approvals"
        case .activity: return "What my agent did"
        case .prefs: return "Preferences"
        case .setup: return "Workspace agent"
        }
    }
}

/// **Always allowed**: the standing approvals, the second part of Approvals
/// (InboxView `approvals`, D412) — one row each, **Take back** on every one.
struct AgentStandingSection: View {
    let workspace: WorkspaceModel
    @State private var problem: String?
    @State private var working: String?

    var body: some View {
        let agent = workspace.agent
        Section {
            if agent.approvals.isEmpty {
                Text("Nothing: it asks each time").foregroundStyle(XbinColor.muted).accessibilityIdentifier("approvals-none-standing")
            }
            ForEach(agent.approvals) { a in
                let row = DelegationWords.standingRow(a)
                HStack(alignment: .center, spacing: 8) {
                    VStack(alignment: .leading, spacing: 3) {
                        HStack(spacing: 6) {
                            Text(verbatim: row.tile).font(.body.weight(.semibold))
                            if row.wider { AgentTag(text: "Wider", symbol: "exclamationmark.triangle", tone: "warn") }
                        }
                        Text(verbatim: row.text).font(XbinFont.code)
                        Text(verbatim: row.until).font(.caption).foregroundStyle(XbinColor.muted)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    Button {
                        working = a.id
                        Task {
                            problem = await agent.takeBack(a)
                            working = nil
                        }
                    } label: { Text("Take back").frame(minHeight: 30) }
                    .xbinSecondary()
                    .fixedSize()
                    .disabled(working != nil)
                    .accessibilityIdentifier("approval-takeback:\(a.id)")
                }
                .padding(.vertical, 2)
            }
            if let problem { Text(verbatim: problem).foregroundStyle(XbinColor.danger) }
        } header: {
            Text(agent.approvals.isEmpty ? "Always allowed" : "Always allowed \(agent.approvals.count)")
        }
    }
}

/// "What my agent did": the log in sentences, newest first, by day.
struct AgentActivityView: View {
    let workspace: WorkspaceModel
    @State private var rows: [AuditRow]?
    @State private var filter = "change"

    var body: some View {
        List {
            Picker("Show", selection: $filter) {
                ForEach(DelegationWords.didFilters, id: \.id) { f in Text(verbatim: f.label).tag(f.id) }
            }
            .pickerStyle(.segmented)
            .listRowBackground(Color.clear)
            if let rows {
                let days = Self.byDay(rows, filter: filter)
                if days.isEmpty {
                    ContentUnavailableView("Nothing here yet", systemImage: "list.bullet.rectangle")
                }
                ForEach(days, id: \.day) { d in
                    Section {
                        ForEach(Array(d.rows.enumerated()), id: \.offset) { _, r in
                            HStack(alignment: .firstTextBaseline, spacing: 10) {
                                Image(systemName: XbinIcons.symbol(r.icon) ?? "square").foregroundStyle(XbinColor.muted).frame(width: 20)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("\(Text(verbatim: r.text))\(Text(verbatim: r.strong).bold())")
                                    if !r.detail.isEmpty { FactsRow(r.detail).font(XbinFont.code).foregroundStyle(XbinColor.muted) }
                                }
                                Spacer(minLength: 4)
                                if let at = r.at { Text(verbatim: DelegationWords.clock(at)).font(.caption.monospacedDigit()).foregroundStyle(XbinColor.muted) }
                            }
                            .accessibilityElement(children: .combine)
                        }
                    } header: { Text(verbatim: d.day) }
                }
            } else {
                HStack { Spacer(); ProgressView(); Spacer() }
            }
        }
        .task { rows = await workspace.agent.audit() ?? [] }
        .refreshable { rows = await workspace.agent.audit() ?? [] }
    }

    static func byDay(_ rows: [AuditRow], filter: String) -> [(day: String, rows: [DelegationWords.Did])] {
        var out: [(day: String, rows: [DelegationWords.Did])] = []
        let f = DateFormatter()
        f.setLocalizedDateFormatFromTemplate("EEEEMMMMd")
        for row in rows {
            let d = DelegationWords.did(row)
            if filter != "all", d.group != filter { continue }
            let day = d.at.map { f.string(from: $0) } ?? "Earlier"
            if out.last?.day == day { out[out.count - 1].rows.append(d) } else { out.append((day, [d])) }
        }
        return out
    }
}

/// Preferences: whether the agent may start tile agents without asking
/// (xbind lets that through only in a mode it says asks before acting),
/// whether it sees and arranges the person's own screens (D362), and — for
/// an admin — whether it may propose admin changes. Opened from the
/// app's own menu alone: the agent's view can't ask for it (AgentBridge).
///
/// Both controls WIDEN what the agent may do, so both are armed like Allow
/// (`widens(armed:)`): "Start without asking" and turning the admin opt-in
/// ON answer only a tap made 600 ms after the panel shows, with the app in
/// front. Narrowing — back to asking, the opt-in off — is never held. The
/// web and MCP tools (D239) are the person's own switches and widen too:
/// the same gate, and one the workspace policy has off can't be turned on
/// and says why. (The
/// web's Preferences also set a started tile agent's network and whether it
/// may call other tiles' APIs; the app has no such control. One added here
/// is a widening control and gets the same gate.) "Summarise a conversation
/// after it has rested" (D327) is the web's choice, in its words and order
/// (AgentIdleWords): it gives the agent nothing, so it isn't held. What a
/// switch lets the agent do is its tip (D414).
struct AgentPrefsView: View {
    let workspace: WorkspaceModel
    @Environment(SceneModel.self) private var scene
    @Environment(\.scenePhase) private var phase
    @State private var start = "ask"
    @State private var prefs: JSONValue? // the preferences as xbind answered them (the idle choice reads them, D327)
    @State private var loaded = false
    @State private var problem: String?
    @State private var widen = AgentArming()

    var body: some View {
        let agent = workspace.agent
        Form {
            Section {
                startRow("ask", "Ask me each time")
                startRow("allow", "Start without asking", "Only in a mode that asks before acting")
            } header: {
                HStack(spacing: 4) {
                    Text("When my agent wants to start a tile agent")
                    tip("In a mode that doesn't ask, each start still comes to you. You are told of every start in the chat.", about: "starting without asking", "#approvals")
                }
            }
            Section {
                ForEach(DelegationWords.netPrefs(agent.state)) { p in netRow(p) }
            } header: {
                Text("The web and MCP tools")
            }
            nudgeSection
            screensSection
            idleSection
            if agent.state?.canAdminChanges == true {
                let on = agent.state?.adminChanges ?? false
                Section {
                    Toggle(isOn: Binding(get: { on }, set: { next in
                        // turning it on widens: only armed; off is never held
                        guard AgentWidening.takes(widening: AgentWidening.widens(from: on, to: next), armed: widen.armed) else { return }
                        Task { problem = await agent.setAdminChanges(next) }
                    })) {
                        named("Let my agent propose admin changes", "It reads grants, bindings, org shares and limits, and proposes changes in batches. You approve each batch.", "#approvals")
                    }
                    .widens(armed: on || widen.armed)
                    .accessibilityIdentifier("prefs-admin-changes")
                } header: {
                    Text("Admin changes")
                }
            }
            if let problem { Section { Text(verbatim: problem).foregroundStyle(XbinColor.danger) } }
            // this phone's notifications, card and lock-screen actions (D241)
            Section {
                NavigationLink { AgentNotifySettingsView(workspace: workspace) } label: {
                    Label("Notifications and the Lock Screen", systemImage: "bell.badge")
                }
                .accessibilityIdentifier("prefs-notifications")
            } header: {
                Text("On this \(UIDevice.current.model)")
            }
            // (what the web's Preferences have beside these)
            Section {
                Button {
                    scene.agentPanel = nil
                    scene.showAgent = false
                    workspace.openPage(.agent, in: scene.nav(for: workspace))
                } label: {
                    Label("Coding agent, mode and network, on the web", systemImage: "globe")
                }
                .accessibilityIdentifier("prefs-web")
            }
        }
        .task {
            widen.arm(settle: 0.4) // the sheet's own slide comes first
            if let p = await agent.prefs() {
                start = p["agentSessions"]?["start"]?.stringValue == "allow" ? "allow" : "ask"
                prefs = p
                loaded = true
            }
        }
        .onChange(of: phase) { _, p in if p == .active { widen.arm() } else { widen.disarm() } }
    }

    /// An info button with what a switch does, and the docs behind it.
    private func tip(_ text: String, about: String, _ anchor: String = "") -> XbinTipButton {
        XbinTipButton(XbinTip(text: text, doc: "/docs/workspace-agent.md\(anchor)"), label: about, openDocs: Docs.opener(workspace))
    }

    /// A switch's name with its tip.
    private func named(_ label: String, _ words: String, _ anchor: String = "") -> some View {
        HStack(spacing: 2) {
            Text(verbatim: label)
            tip(words, about: label, anchor)
        }
    }

    /// One of the web and MCP settings (D239): the person's own, turned on
    /// only armed (it widens); one the workspace policy has off can't be
    /// turned on and says why.
    @ViewBuilder private func netRow(_ p: NetPref) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Toggle(isOn: Binding(get: { p.on }, set: { next in
                guard p.allowed || !next else { return }
                guard AgentWidening.takes(widening: AgentWidening.widens(from: p.on, to: next), armed: widen.armed) else { return }
                Task { problem = await workspace.agent.setNet(p.id, next) }
            })) { named(p.label, p.tip, "#the-web-and-mcp-tools") }
            .disabled(!p.allowed && !p.on)
            .widens(armed: p.on || widen.armed)
            .accessibilityIdentifier("prefs-net-\(p.id)")
            let line = p.why.isEmpty ? p.note : p.why
            if !line.isEmpty { Text(verbatim: line).font(.caption).foregroundStyle(XbinColor.muted) }
            if p.allowed, !p.servers.isEmpty { // the outside MCP servers the agent may use (D240), by name and host
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(Array(p.servers.enumerated()), id: \.offset) { _, s in
                        HStack(spacing: 6) {
                            Text(verbatim: s.name).font(.caption.weight(.semibold))
                            Text(verbatim: s.host).font(XbinFont.code).foregroundStyle(XbinColor.muted)
                        }
                    }
                }
                .padding(.leading, 12)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("prefs-mcp-servers")
            }
        }
        .padding(.leading, p.sub ? 16 : 0)
    }

    /// One of the two answers, as a radio row. "Start without asking"
    /// widens "Ask me each time" and is armed like Allow.
    private func startRow(_ id: String, _ label: String, _ line: String = "") -> some View {
        let on = start == id
        let widening = AgentWidening.widens(fromStart: start, toStart: id)
        return Button {
            if !on, AgentWidening.takes(widening: widening, armed: widen.armed) { save(start: id) }
        } label: {
            HStack(spacing: 10) {
                Image(systemName: on ? "smallcircle.filled.circle" : "circle").foregroundStyle(on ? XbinColor.accent : XbinColor.muted)
                VStack(alignment: .leading, spacing: 1) {
                    Text(verbatim: label).foregroundStyle(XbinColor.text)
                    if !line.isEmpty { Text(verbatim: line).font(.caption).foregroundStyle(XbinColor.muted) }
                }
                Spacer(minLength: 0)
            }
            .frame(minHeight: 30)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: label))
        .accessibilityHint(Text(verbatim: line))
        .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("prefs-start-\(id)")
        // (outermost: the element made above is the one that is dimmed)
        .widens(armed: loaded && (!widening || widen.armed))
    }

    /// Whether the agent may send its tile agents on after a failure with
    /// xbin's own words (D334): the web's switch in the web's words
    /// (AgentNudgeWords), on by default. Turning it on widens what the agent
    /// does unasked: armed like Allow; off is never held.
    private var nudgeSection: some View {
        let on = AgentNudgeWords.on(prefs)
        return Section {
            Toggle(isOn: Binding(get: { on }, set: { next in
                guard AgentWidening.takes(widening: AgentWidening.widens(from: on, to: next), armed: widen.armed) else { return }
                save(nudge: next)
            })) { named(AgentNudgeWords.label, AgentNudgeWords.tip) }
            .disabled(!loaded)
            .widens(armed: on || widen.armed)
            .accessibilityIdentifier("prefs-nudge")
        } header: {
            Text(verbatim: AgentNudgeWords.title)
        }
    }

    /// Whether the agent sees and arranges the person's own screens (D362):
    /// the web's switch in the web's words (AgentScreensWords), on by
    /// default. Turning it on widens what the agent reads: armed like Allow;
    /// off is never held.
    private var screensSection: some View {
        let on = AgentScreensWords.on(prefs)
        return Section {
            Toggle(isOn: Binding(get: { on }, set: { next in
                guard AgentWidening.takes(widening: AgentWidening.widens(from: on, to: next), armed: widen.armed) else { return }
                save(key: "screens", on: next, patch: AgentScreensWords.patch(prefs, on: next))
            })) { named(AgentScreensWords.label, AgentScreensWords.tip) }
            .disabled(!loaded)
            .widens(armed: on || widen.armed)
            .accessibilityIdentifier("prefs-screens")
        } header: {
            Text(verbatim: AgentScreensWords.title)
        }
    }

    private func save(nudge next: Bool) {
        save(key: "nudge", on: next, patch: AgentNudgeWords.patch(prefs, on: next))
    }

    /// Saves a switch of the agent's preferences (`patch` its merge patch;
    /// nil: nothing changes): shown at once, put back if xbind didn't take it.
    private func save(key: String, on next: Bool, patch: JSONValue?) {
        guard let patch else { return }
        let before = prefs
        var shown = prefs?.objectValue ?? [:]
        shown[key] = next ? nil : .bool(false)
        prefs = .object(shown) // (shown at once; put back if xbind didn't take it)
        Task {
            if let now = await workspace.agent.setPrefs(patch) {
                prefs = now
                problem = nil
            } else {
                prefs = before
                problem = "That couldn't be saved."
            }
        }
    }

    /// When the agent summarises a conversation that has rested (D327): one
    /// choice, the web's words and options in the web's order
    /// (AgentIdleWords); a value the API set that is none of them is one
    /// more option, said as it is, kept until another is picked. It gives
    /// the agent nothing more, so it isn't armed.
    private var idleSection: some View {
        let c = AgentIdleWords.choice(prefs)
        return Section {
            Picker(selection: Binding(get: { c.value }, set: { save(idle: $0) })) {
                ForEach(c.options) { o in Text(verbatim: o.name).tag(o.value) }
            } label: {
                named(AgentIdleWords.title, AgentIdleWords.tip, "#context")
            }
            .disabled(!loaded)
            .accessibilityIdentifier("prefs-idle-compact")
        }
    }

    private func save(idle next: String) {
        guard let patch = AgentIdleWords.patch(prefs, next) else { return }
        let before = prefs
        var shown = prefs?.objectValue ?? [:]
        shown["idleCompact"] = .string(next)
        prefs = .object(shown) // (shown at once; put back if xbind didn't take it)
        Task {
            if let now = await workspace.agent.setPrefs(patch) {
                prefs = now
                problem = nil
            } else {
                prefs = before
                problem = "That couldn't be saved."
            }
        }
    }

    private func save(start next: String) {
        let before = start
        start = next
        Task {
            if await workspace.agent.setPrefs(["agentSessions": ["start": .string(next)]]) == nil {
                start = before
                problem = "That couldn't be saved."
            } else {
                problem = nil
            }
        }
    }
}

import SwiftUI
import XbinCore
import XbinRenderer
import XbinRendererModel

// Settings → Coding agents and Sign-ins (D340, the app's half of the web's
// "You → Coding agents" and "You → Sign-ins"): per coding agent the
// workspace offers the person, its name and version, what it signs in with
// (an element of its own; a refused or expired default wears the "needs
// you" mark), the Default mark (one tap) and Shown to me; a row opens the
// agent's detail — Shown to me, Default, the mode, model, settings and
// credentials a new session starts with (what `agent/prefs` keeps,
// clearable back to the agent's own), and its saved sign-ins. Sign-ins is
// the manager of every saved sign-in: make default, rename, remove (with
// its confirmation first), add one by xbind's guided sign-in or a pasted
// key. Trusting a tile's source stays on the web. The logic and words are
// XbinCore's (CodingAgents, SignInsList, SignInWords); App/Model/
// CodingAgentsModel.swift reads and writes.

/// Where Settings goes (its navigation path): the app's own pages pushed
/// by value, so a launcher's line can open Settings right on one.
enum SettingsPage: Hashable {
    case codingAgents
    case agent(String)
    /// Every saved sign-in (nil) or one coding agent's.
    case signIns(String?)
}

/// Settings' navigation: one per Settings sheet.
@MainActor
@Observable
final class SettingsRouter {
    var path: [SettingsPage] = []
    func open(_ page: SettingsPage) { path.append(page) }
}

/// The page a Settings page names, over one workspace's model — with
/// Settings' own Done, which closes the sheet from any page (a launcher's
/// line opens Settings right here: one tap back, not two).
struct SettingsPageView: View {
    let page: SettingsPage
    let model: CodingAgentsModel
    @Environment(SceneModel.self) private var scene: SceneModel?

    var body: some View {
        content
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { scene?.showSettings = false }
                        .accessibilityIdentifier("settings-done")
                }
            }
    }

    @ViewBuilder private var content: some View {
        switch page {
        case .codingAgents: CodingAgentsView(model: model)
        case .agent(let id): CodingAgentDetailView(model: model, id: id)
        case .signIns(let harness): SignInsView(model: model, harness: harness)
        }
    }
}

// MARK: - Coding agents

struct CodingAgentsView: View {
    let model: CodingAgentsModel
    @Environment(SettingsRouter.self) private var router

    var body: some View {
        let rows = model.rows
        let versions = CodingAgents.showsVersions(rows)
        Form {
            Section {
                if rows.isEmpty, model.loaded {
                    Text(verbatim: model.loadProblem.isEmpty ? CodingAgents.Words.none : model.loadProblem)
                        .foregroundStyle(XbinColor.muted)
                        .accessibilityIdentifier("coding-agents-none")
                } else if rows.isEmpty {
                    ProgressView().frame(maxWidth: .infinity)
                }
                ForEach(rows) { r in
                    let h = model.signins?.harness(r.id)
                    CodingAgentRowView(row: r, busy: model.busy == r.id, problem: model.problems[r.id] ?? "", showVersion: versions,
                                       own: h?.ownLogin, usage: usage.served && !r.agent.connectorOnly ? usage.binding(for: h, harness: r.id).usage : nil, now: usage.now,
                                       makeDefault: { Task { await model.makeDefault(r.id) } },
                                       setShown: { on in Task { await model.setHidden(r.id, !on) } },
                                       open: { router.open(.agent(r.id)) })
                }
            } header: {
                CodingAgentsColumns(workspace: model.workspace)
            } footer: {
                // none picked: xbind's default, said as xbin's (D342); nothing can start: none
                let footer = CodingAgents.defaultFooter(rows, prefs: model.prefs, prefsKnown: model.prefsKnown)
                if !footer.isEmpty { Text(verbatim: footer).accessibilityIdentifier("coding-agents-no-default") }
            }
            // this device's choice for the rows' account words (D360)
            if usage.served, !rows.isEmpty { ShowEmailSection(usage: usage) }
            // xbin Agent's own agents (D411), then the coding agents it may start (D345)
            if let on = model.workflows { WorkflowsSection(model: model, on: on) }
            if !rows.isEmpty { SubagentsSection(model: model) }
            // what coding agents send their models, kept for Diagnose context (D354)
            KeepRequestsSection(model: model.keep)
            Section {
                Button { router.open(.signIns(nil)) } label: {
                    SettingsLinkLabel(title: CodingAgents.Words.signinsTitle, symbol: "person.badge.key", count: signInsNeedingYou)
                }
                .tint(XbinColor.text)
                .accessibilityIdentifier("coding-agents-signins")
            }
            // the person's scheduled jobs across tiles (D346)
            PersonJobsSection(workspace: model.workspace)
            // an admin's: the workspace's own settings for coding agents (D344, D346)
            if model.turnHold != nil || model.jobsSwitch != nil || model.keep.adminKeep != nil { WorkspaceAgentsSection(model: model) }
        }
        .concreteBackground()
        .navigationTitle(CodingAgents.Words.title)
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await model.load() }
        .task { if !model.loaded { await model.load() } }
        .modifier(UsageFollow(usage: usage))
    }

    private var usage: AgentUsageModel { model.workspace.usage }

    private var signInsNeedingYou: Int { (model.signins?.all ?? []).filter { SignInWords.needsYou($0) }.count }
}

/// The table's column heads over the rows: each column an element, aligned
/// with the rows' controls.
private struct CodingAgentsColumns: View {
    let workspace: WorkspaceModel

    var body: some View {
        // (each row says its columns: VoiceOver reads the controls' own labels, and here the tip alone)
        HStack(spacing: 10) {
            Text(verbatim: CodingAgents.Words.defaultMark).frame(width: CodingAgentRowView.defaultWidth, alignment: .leading).accessibilityHidden(true)
            Text(verbatim: "Coding agent").frame(maxWidth: .infinity, alignment: .leading).accessibilityHidden(true)
            TipLabel(name: CodingAgents.Words.shown, tip: CodingAgents.Words.shownTip)
        }
        .font(.caption)
        .textCase(nil)
    }
}

/// One coding agent: Default (a radio), its name and version, what it signs
/// in with, Shown to me — aligned columns, every fact an element.
struct CodingAgentRowView: View {
    static let defaultWidth: CGFloat = 52
    let row: CodingAgentRow
    let busy: Bool
    let problem: String
    /// The rows show their versions (only where a CLI other than xbin Agent has one, D342).
    var showVersion = true
    /// The CLI's own login in the person's home: before the saved default where it wins, after it otherwise.
    var own: SignInsList.OwnLogin? = nil
    /// What its sessions' sign-in last said of the plan's usage (D360): the meter that binds.
    var usage: AgentUsage? = nil
    var now = Date()
    let makeDefault: () -> Void
    let setShown: (Bool) -> Void
    let open: () -> Void

    var body: some View {
        let name = row.agent.name
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .center, spacing: 10) {
                Button(action: { if !row.isDefault { makeDefault() } }) {
                    Image(systemName: row.isDefault ? "smallcircle.filled.circle" : "circle")
                        .font(.title3)
                        .foregroundStyle(row.isDefault ? XbinColor.accent : XbinColor.muted)
                        .frame(width: Self.defaultWidth, height: 36, alignment: .leading)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .disabled(busy)
                .accessibilityLabel(Text(verbatim: row.isDefault ? "Default: \(name)" : "\(CodingAgents.Words.makeDefault): \(name)"))
                .accessibilityAddTraits(row.isDefault ? [.isSelected] : [])
                .accessibilityIdentifier("coding-agent-default:\(row.id)")
                Button(action: open) {
                    HStack(spacing: 8) {
                        VStack(alignment: .leading, spacing: 4) {
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                Text(verbatim: name).font(.body.weight(.semibold))
                                    .foregroundStyle(row.hidden ? XbinColor.muted : XbinColor.text)
                                if showVersion, !row.agent.version.isEmpty {
                                    Text(verbatim: row.agent.version).font(XbinFont.code).foregroundStyle(XbinColor.muted)
                                        .lineLimit(1).truncationMode(.middle)
                                        .accessibilityLabel(Text(verbatim: "\(CodingAgents.Words.version) \(row.agent.version)"))
                                }
                            }
                            if let own, own.wins { OwnLoginChip(own: own) }
                            CodingAgentSignInLabel(state: row.signIn)
                            if let own, !own.wins { OwnLoginChip(own: own) }
                            CodingAgentUsageLine(usage: usage, now: now)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        Image(systemName: "chevron.right").font(.caption.weight(.semibold)).foregroundStyle(XbinColor.subtle)
                            .accessibilityHidden(true)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .tint(XbinColor.text)
                .accessibilityElement(children: .combine)
                .accessibilityHint(Text(verbatim: "Its mode, model, settings and saved sign-ins"))
                .accessibilityIdentifier("coding-agent:\(row.id)")
                Toggle(isOn: Binding(get: { !row.hidden }, set: { setShown($0) })) { Text(verbatim: CodingAgents.Words.shown) }
                    .labelsHidden()
                    .disabled(busy)
                    .accessibilityLabel(Text(verbatim: "\(CodingAgents.Words.shown): \(name)"))
                    .accessibilityIdentifier("coding-agent-shown:\(row.id)")
            }
            if !problem.isEmpty {
                Text(verbatim: problem).font(.footnote).foregroundStyle(XbinColor.danger)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.leading, Self.defaultWidth + 10)
                    .accessibilityIdentifier("coding-agent-problem:\(row.id)")
            }
        }
    }
}

/// What a coding agent signs in with: a glyph, the words, the saved
/// sign-in's name as an element of its own; a refused or expired default
/// wears the "needs you" mark (D313).
struct CodingAgentSignInLabel: View {
    let state: CodingAgentSignIn

    var body: some View {
        if state.kind != .unknown {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: symbol).font(.caption).foregroundStyle(tone).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: state.words).font(.caption).foregroundStyle(state.needsYou ? XbinColor.text : XbinColor.muted)
                        .fixedSize(horizontal: false, vertical: true)
                    // why it can't run (xbin Agent without a model, D342): xbind's sentence, a line of its own
                    if !state.reason.isEmpty {
                        Text(verbatim: state.reason).font(.caption2).foregroundStyle(XbinColor.muted)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                if !state.name.isEmpty { AgentTag(text: state.name, symbol: "key") }
            }
            .multilineTextAlignment(.leading) // (a button's label centres its lines)
            .padding(.horizontal, state.needsYou ? 6 : 0)
            .padding(.vertical, state.needsYou ? 3 : 0)
            .liveMark(state.needsYou ? .needs : nil)
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("coding-agent-signin")
            .accessibilityValue(Text(verbatim: state.kind.rawValue))
        }
    }

    private var symbol: String {
        switch state.kind {
        case .saved: return "key"
        case .refused, .expired: return "exclamationmark.triangle"
        case .connector: return "server.rack"
        case .own: return "person.crop.circle"
        case .needed: return "person.badge.key"
        case .unavailable, .notAvailable: return "nosign"
        case .workspaceModels: return "server.rack"
        case .unsaved, .unknown: return "key"
        }
    }

    private var tone: Color {
        switch state.kind {
        case .refused, .expired, .needed, .notAvailable: return XbinColor.warn
        case .unavailable: return XbinColor.danger
        case .saved: return XbinColor.ok
        default: return XbinColor.muted
        }
    }
}

/// A Settings row that opens a page: its glyph, its title and, where
/// something waits for the person, a count wearing the "needs you" mark.
struct SettingsLinkLabel: View {
    let title: String
    let symbol: String
    var count: Int = 0

    var body: some View {
        HStack {
            Label(title, systemImage: symbol)
            Spacer(minLength: 8)
            if count > 0 {
                Text(verbatim: "\(count)").font(.caption.weight(.bold)).monospacedDigit()
                    .padding(.horizontal, 6).padding(.vertical, 2)
                    .liveMark(.needs)
                    .accessibilityLabel(Text(verbatim: "\(count) need you"))
            }
            Image(systemName: "chevron.right").font(.caption.weight(.semibold)).foregroundStyle(XbinColor.subtle).accessibilityHidden(true)
        }
        .contentShape(Rectangle())
    }
}

// MARK: - One coding agent

struct CodingAgentDetailView: View {
    let model: CodingAgentsModel
    let id: String
    @State private var adding: AddSignInSheet.Target?

    var body: some View {
        Form {
            if let r = model.row(id) {
                head(r)
                starts(r)
                if r.agent.connectorOnly {
                    // xbin Agent (D342): no sign-in of any kind — the workspace's models
                    Section { Text(verbatim: CodingAgents.Words.noSignIn(r.agent.name, unavailable: r.agent.unavailable)).font(.footnote)
                        .foregroundStyle(XbinColor.muted).accessibilityIdentifier("agent-detail-no-signin") }
                } else if let h = model.signins?.harness(id) {
                    SignInsSection(model: model, harness: h, canChange: (model.signins?.whyNot ?? "").isEmpty) { adding = $0 }
                }
            } else if model.loaded {
                Text(verbatim: CodingAgents.Words.none).foregroundStyle(XbinColor.muted)
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .concreteBackground()
        .navigationTitle(Text(verbatim: model.row(id)?.agent.name ?? id))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                XbinTipButton(XbinTip(text: SignInWords.lead, doc: "/docs/agent-signins.md"), label: CodingAgents.Words.signinsTitle, openDocs: Docs.opener(model.workspace))
            }
        }
        .refreshable { await model.load() }
        .task { if !model.loaded { await model.load() } }
        .modifier(UsageFollow(usage: model.workspace.usage))
        .sheet(item: $adding) { t in AddSignInSheet(model: model, harness: t.harness, start: t.start) }
    }

    @ViewBuilder private func head(_ r: CodingAgentRow) -> some View {
        Section {
            // (an xbind without managed versions, or before D339, says none: nothing is shown)
            if !r.agent.version.isEmpty {
                LabeledContent(CodingAgents.Words.version) {
                    Text(verbatim: r.agent.version).font(XbinFont.code)
                        .accessibilityIdentifier("agent-detail-version")
                }
            }
            if r.signIn.kind != .unknown {
                LabeledContent("Signs in with") { CodingAgentSignInLabel(state: r.signIn) }
            }
            TipToggle(name: CodingAgents.Words.shown, tip: CodingAgents.Words.shownTip,
                      isOn: Binding(get: { !r.hidden }, set: { on in Task { await model.setHidden(r.id, !on) } }))
                .disabled(model.busy == r.id)
                .accessibilityIdentifier("agent-detail-shown")
            if r.isDefault {
                Label { Text(verbatim: CodingAgents.Words.defaultMark) } icon: { Image(systemName: "smallcircle.filled.circle").foregroundStyle(XbinColor.accent) }
                    .accessibilityIdentifier("agent-detail-is-default")
            } else {
                Button(CodingAgents.Words.makeDefault) { Task { await model.makeDefault(r.id) } }
                    .disabled(model.busy == r.id)
                    .accessibilityIdentifier("agent-detail-make-default")
            }
            if let p = model.problems[r.id], !p.isEmpty {
                Text(verbatim: p).font(.footnote).foregroundStyle(XbinColor.danger)
                    .accessibilityIdentifier("agent-detail-problem")
            }
        }
    }

    @ViewBuilder private func starts(_ r: CodingAgentRow) -> some View {
        let a = r.agent
        let saved = CodingAgents.savedMode(a, r.prefs)
        let modes = CodingAgents.startModes(a)
        Section {
            if !modes.isEmpty || !a.defaultMode.isEmpty {
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: CodingAgents.Words.mode).font(.subheadline.weight(.semibold))
                    modeRow(r, "", CodingAgents.Words.agentDefaultMode(a.defaultMode.isEmpty ? "" : a.modeName(a.defaultMode)), on: saved.isEmpty)
                    ForEach(modes) { m in modeRow(r, m.id, m.name, on: saved == m.id) }
                }
            }
            LabeledContent(CodingAgents.Words.model) {
                HStack(spacing: 8) {
                    Text(verbatim: r.prefs.model.isEmpty ? CodingAgents.Words.agentsOwn : r.prefs.model)
                        .font(r.prefs.model.isEmpty ? .body : XbinFont.code)
                        .foregroundStyle(r.prefs.model.isEmpty ? XbinColor.muted : XbinColor.text)
                    if !r.prefs.model.isEmpty {
                        Button(CodingAgents.Words.clear) { Task { await model.clearModel(r.id) } }
                            .buttonStyle(.borderless)
                            .disabled(model.busy == r.id)
                            .accessibilityLabel(Text(verbatim: "\(CodingAgents.Words.clear) the model"))
                            .accessibilityIdentifier("agent-detail-model-clear")
                    }
                }
            }
            ForEach(r.prefs.optionList, id: \.id) { o in
                LabeledContent {
                    HStack(spacing: 8) {
                        Text(verbatim: o.value).font(XbinFont.code)
                        Button(CodingAgents.Words.clear) { Task { await model.clearOption(r.id, o.id) } }
                            .buttonStyle(.borderless)
                            .disabled(model.busy == r.id)
                            .accessibilityLabel(Text(verbatim: "\(CodingAgents.Words.clear) \(o.id)"))
                            .accessibilityIdentifier("agent-detail-option-clear:\(o.id)")
                    }
                } label: {
                    Text(verbatim: o.id)
                }
            }
            if let c = CodingAgents.credentialsChoice(a, r.prefs) {
                Picker(selection: Binding(get: { c.value }, set: { v in Task { await model.setCredentials(r.id, v) } })) {
                    ForEach(c.options) { o in Text(verbatim: o.name).tag(o.value) }
                } label: {
                    Text(verbatim: CodingAgents.Words.credentials)
                }
                .disabled(model.busy == r.id)
                .accessibilityIdentifier("agent-detail-credentials")
            }
        } header: {
            TipLabel(name: CodingAgents.Words.startsTitle,
                     tip: CodingAgents.Words.startsTip + (a.modes.contains(where: \.explicit) ? " " + CodingAgents.Words.bypassTip : ""))
        }
    }

    /// One mode as a radio row: a tap saves it.
    private func modeRow(_ r: CodingAgentRow, _ mode: String, _ label: String, on: Bool) -> some View {
        Button {
            if !on { Task { await model.setMode(r.id, mode) } }
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Image(systemName: on ? "smallcircle.filled.circle" : "circle").foregroundStyle(on ? XbinColor.accent : XbinColor.muted)
                Text(verbatim: label).foregroundStyle(XbinColor.text)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(minHeight: 34)
            .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .disabled(model.busy == r.id)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: "\(CodingAgents.Words.mode): \(label)"))
        .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("agent-detail-mode:\(mode.isEmpty ? "default" : mode)")
    }
}

// MARK: - Saved sign-ins

struct SignInsView: View {
    let model: CodingAgentsModel
    /// One coding agent's (nil: every one's).
    var harness: String?
    @State private var adding: AddSignInSheet.Target?

    var body: some View {
        Form {
            if let l = model.signins {
                banners(l)
                ForEach(l.harnesses.filter { harness == nil || $0.id == harness }) { h in
                    SignInsSection(model: model, harness: h, canChange: l.whyNot.isEmpty) { adding = $0 }
                }
                Section {
                    TipLabel(name: SignInWords.trustOnWeb, tip: SignInWords.trustTip, doc: "/docs/agent-signins.md", workspace: model.workspace)
                        .font(.footnote).foregroundStyle(XbinColor.muted)
                }
            } else if model.loaded {
                Section {
                    Text(verbatim: SignInWords.unreadable).foregroundStyle(XbinColor.danger)
                        .accessibilityIdentifier("signins-unreadable")
                }
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .concreteBackground()
        .navigationTitle(Text(verbatim: harness.flatMap { model.signins?.harness($0)?.name } ?? CodingAgents.Words.signinsTitle))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                XbinTipButton(XbinTip(text: SignInWords.lead, doc: "/docs/agent-signins.md"), label: CodingAgents.Words.signinsTitle, openDocs: Docs.opener(model.workspace))
            }
        }
        .refreshable { await model.load() }
        .task { if !model.loaded { await model.load() } }
        .modifier(UsageFollow(usage: model.workspace.usage))
        .sheet(item: $adding) { t in AddSignInSheet(model: model, harness: t.harness, start: t.start) }
    }

    @ViewBuilder private func banners(_ l: SignInsList) -> some View {
        if !l.notice.isEmpty {
            Section {
                HStack(alignment: .top, spacing: 8) {
                    Text(verbatim: l.notice).fixedSize(horizontal: false, vertical: true).frame(maxWidth: .infinity, alignment: .leading)
                    Button("OK") { Task { await model.dismissNotice() } }.xbinSecondary()
                }
                .accessibilityIdentifier("signins-notice")
            }
        }
        let not = l.whyNot
        if !not.isEmpty {
            Section {
                Label { Text(verbatim: not).fixedSize(horizontal: false, vertical: true) } icon: { Image(systemName: "exclamationmark.triangle").foregroundStyle(XbinColor.warn) }
                    .accessibilityIdentifier("signins-why-not")
            }
        } else if l.unisolated {
            Section {
                Label { Text(verbatim: SignInWords.unisolated).font(.footnote).fixedSize(horizontal: false, vertical: true) } icon: {
                    Image(systemName: "exclamationmark.triangle").foregroundStyle(XbinColor.warn)
                }
                .accessibilityIdentifier("signins-unisolated")
            }
        }
    }
}

/// One coding agent's saved sign-ins: a row each (the default first), and
/// Add — xbind's guided sign-in where it runs one, a pasted key otherwise.
struct SignInsSection: View {
    let model: CodingAgentsModel
    let harness: SignInsList.Harness
    let canChange: Bool
    /// Opens the add sheet (its presenter is the page's: a Section's own
    /// modifiers would land on each of its rows).
    let add: (AddSignInSheet.Target) -> Void

    var body: some View {
        Section {
            if harness.signins.isEmpty {
                Text(verbatim: SignInWords.none(harness)).font(.footnote).foregroundStyle(XbinColor.muted)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("signins-none:\(harness.id)")
            }
            // the CLI's own login in the home: before the saved sign-ins where it comes first there, after them otherwise
            if let own = harness.ownLogin, own.wins { OwnLoginRow(model: model, harness: harness, own: own) }
            ForEach(harness.signins) { sg in
                SignInRow(model: model, signIn: sg, harnessName: harness.name, canChange: canChange)
            }
            if let own = harness.ownLogin, !own.wins { OwnLoginRow(model: model, harness: harness, own: own) }
            if canChange, harness.canAdd {
                HStack(spacing: 10) {
                    if harness.guided {
                        Button { add(.init(harness: harness, start: .guided)) } label: { Label(SignInWords.addGuided, systemImage: "plus") }
                            .xbinSecondary()
                            .accessibilityIdentifier("signin-add:\(harness.id)")
                    }
                    if harness.canPaste {
                        Button { add(.init(harness: harness, start: .paste)) } label: { Label(harness.guided ? "Paste a key" : SignInWords.addKey, systemImage: harness.guided ? "doc.on.clipboard" : "plus") }
                            .xbinSecondary()
                            .accessibilityIdentifier("signin-paste:\(harness.id)")
                    }
                }
            }
        } header: {
            Text(verbatim: harness.name)
        }
    }
}

/// One saved sign-in: its name, the default's badge, its facts (each an
/// element), and Make default, Rename, Remove — Remove says what it does
/// first. Refused or expired: the "needs you" mark.
struct SignInRow: View {
    let model: CodingAgentsModel
    let signIn: SavedSignIn
    let harnessName: String
    let canChange: Bool
    @State private var renaming = false
    @State private var draft = ""
    @State private var removing = false

    var body: some View {
        let sg = signIn
        let busy = model.busy == sg.id
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Text(verbatim: sg.name).font(.body.weight(.semibold))
                if sg.isDefault { AgentTag(text: SignInWords.defaultBadge).accessibilityIdentifier("signin-default:\(sg.id)") }
                Spacer(minLength: 0)
            }
            AgentChipFlow(spacing: 10) {
                ForEach(SignInWords.facts(sg), id: \.self) { f in
                    Text(verbatim: f.text).font(.caption)
                        .foregroundStyle(f.tone.isEmpty ? XbinColor.muted : AgentTone.color(f.tone))
                }
            }
            // its account and plan usage (D360)
            let usage = model.workspace.usage
            if usage.served {
                UsageRowView(row: AgentUsageWords.row(usage.row("saved:\(sg.id)"), kind: sg.kind, showEmail: usage.showEmail, now: usage.now), id: "saved:\(sg.id)")
            }
            if let p = model.problems[sg.id], !p.isEmpty {
                Text(verbatim: p).font(.footnote).foregroundStyle(XbinColor.danger).fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("signin-problem:\(sg.id)")
            }
            HStack(spacing: 8) {
                if !sg.isDefault, canChange {
                    Button(SignInWords.makeDefault) { Task { await model.makeDefault(signIn: sg) } }
                        .xbinSecondary().controlSize(.small)
                        .disabled(busy)
                        .accessibilityHint(Text(verbatim: SignInWords.makeDefaultHint(harnessName)))
                        .accessibilityIdentifier("signin-make-default:\(sg.id)")
                }
                Button(SignInWords.rename) { draft = sg.name; renaming = true }
                    .xbinSecondary().controlSize(.small)
                    .disabled(busy)
                    .accessibilityIdentifier("signin-rename:\(sg.id)")
                Button(SignInWords.remove, role: .destructive) { removing = true }
                    .xbinSecondary().controlSize(.small)
                    .tint(XbinColor.danger)
                    .disabled(busy)
                    .accessibilityIdentifier("signin-remove:\(sg.id)")
            }
        }
        .padding(.vertical, 4)
        .padding(.leading, SignInWords.needsYou(sg) ? 6 : 0)
        .liveMark(SignInWords.needsYou(sg) ? .needs : nil)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("signin:\(sg.id)")
        .alert(SignInWords.rename, isPresented: $renaming) {
            TextField(SignInWords.renamePrompt, text: $draft)
                .accessibilityIdentifier("signin-rename-field")
            Button(SignInWords.save) { Task { await model.rename(sg, to: draft) } }
            Button("Cancel", role: .cancel) {}
        }
        .confirmationDialog(SignInWords.removeTitle(sg), isPresented: $removing, titleVisibility: .visible) {
            Button(SignInWords.remove, role: .destructive) { Task { await model.remove(sg) } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(verbatim: SignInWords.removeConfirm(sg, harness: harnessName))
        }
    }
}

/// Adding a sign-in: xbind's guided sign-in — it starts at once: the page
/// to open in the browser, the code it shows, Finish — or a pasted key or
/// token with an optional name. xbind's words when it refuses.
struct AddSignInSheet: View {
    enum Start: String {
        case guided, paste
    }

    /// What the sheet adds: one coding agent's sign-in, started one way.
    struct Target: Identifiable {
        let harness: SignInsList.Harness
        let start: Start
        var id: String { harness.id + ":" + start.rawValue }
    }

    let model: CodingAgentsModel
    let harness: SignInsList.Harness
    let start: Start
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @State private var mode: Start = .guided
    @State private var secret = ""
    @State private var name = ""
    @State private var code = ""
    @State private var flow: SignInsList.Flow?
    @State private var phase = Phase.idle
    @State private var message = ""
    @State private var saved: SavedSignIn?

    enum Phase: Equatable { case idle, starting, waiting, checking, done, failed }

    var body: some View {
        NavigationStack {
            Form {
                if phase == .done {
                    doneSection
                } else if mode == .paste {
                    pasteSections
                } else {
                    guidedSections
                }
            }
            .concreteBackground()
            .keyboardHideButton()
            .navigationTitle(Text(verbatim: harness.name))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(phase == .done ? "Done" : "Cancel") { close() }
                        .accessibilityIdentifier("signin-add-close")
                }
            }
        }
        .task {
            mode = start
            if start == .guided { await startGuided() }
        }
    }

    private var doneSection: some View {
        Section {
            Label { Text(verbatim: SignInWords.saved(saved?.name ?? harness.name)) } icon: { Image(systemName: "checkmark.circle").foregroundStyle(XbinColor.ok) }
                .accessibilityIdentifier("signin-saved")
        }
    }

    @ViewBuilder private var pasteSections: some View {
        Section {
            SecureField(SignInWords.secretPlaceholder, text: $secret)
                .textInputAutocapitalization(.never).autocorrectionDisabled()
                .disabled(phase == .checking)
                .accessibilityIdentifier("signin-secret")
            TextField(SignInWords.namePlaceholder, text: $name)
                .disabled(phase == .checking)
                .accessibilityIdentifier("signin-name")
        } footer: {
            Text(verbatim: SignInWords.pasteLine(harness))
            // Codex's workspace access token: who can have one (the web's words)
            if harness.keys.contains(where: { $0.kind == "access-token" }) {
                Text(verbatim: DeviceSignInWords.accessTokenWho).accessibilityIdentifier("signin-access-token-who")
            }
        }
        Section {
            Button {
                Task { await paste() }
            } label: {
                HStack {
                    Text(verbatim: phase == .checking ? SignInWords.saving : SignInWords.save)
                    if phase == .checking { Spacer(); ProgressView() }
                }
            }
            .disabled(phase == .checking)
            .accessibilityIdentifier("signin-save")
            status
            if harness.guided {
                Button("Sign in instead") { mode = .guided; Task { await startGuided() } }
                    .accessibilityIdentifier("signin-guided-instead")
            }
        }
    }

    @ViewBuilder private var guidedSections: some View {
        Section {
            switch phase {
            case .idle, .starting:
                HStack(spacing: 10) {
                    ProgressView()
                    Text(verbatim: SignInWords.starting(harness.name))
                }
                .padding(.vertical, 4)
                .liveMark(.work)
            case .waiting, .checking:
                if let f = flow, let url = SignInWords.openable(f.url) {
                    Button { openURL(url) } label: { Label(SignInWords.openPage, systemImage: "arrow.up.right.square") }
                        .xbinPrimary()
                        .accessibilityIdentifier("signin-open-page")
                    Text(verbatim: url.host ?? "").font(XbinFont.code).foregroundStyle(XbinColor.muted)
                }
                TextField(flow?.paste == true ? SignInWords.codePlaceholder : SignInWords.codeWaiting, text: $code)
                    .textInputAutocapitalization(.never).autocorrectionDisabled()
                    .disabled(flow?.paste != true || phase == .checking)
                    .onSubmit { Task { await finish() } }
                    .accessibilityIdentifier("signin-code")
                Button {
                    Task { await finish() }
                } label: {
                    HStack {
                        Text(verbatim: SignInWords.finish)
                        if phase == .checking { Spacer(); ProgressView() }
                    }
                }
                .disabled(flow?.paste != true || phase == .checking || code.trimmingCharacters(in: .whitespaces).isEmpty)
                .accessibilityIdentifier("signin-finish")
            case .failed:
                Button(SignInWords.tryAgain) { Task { await startGuided() } }
                    .accessibilityIdentifier("signin-try-again")
            case .done:
                EmptyView()
            }
            status
        } footer: {
            if phase == .waiting { Text(verbatim: SignInWords.waiting) }
        }
        if harness.canPaste {
            Section {
                Button(SignInWords.pasteInstead) {
                    if let f = flow { Task { await model.cancelGuided(flow: f.id) } }
                    flow = nil
                    phase = .idle
                    message = ""
                    mode = .paste
                }
                .accessibilityIdentifier("signin-paste-instead")
            }
        }
    }

    @ViewBuilder private var status: some View {
        if !message.isEmpty {
            Text(verbatim: message).font(.footnote).foregroundStyle(phase == .failed || mode == .paste ? XbinColor.danger : XbinColor.warn)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("signin-message")
        }
    }

    private func close() {
        if let f = flow, phase != .done { Task { await model.cancelGuided(flow: f.id) } }
        dismiss()
    }

    private func paste() async {
        let s = secret.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !s.isEmpty else { message = SignInWords.pasteFirst; return }
        phase = .checking
        message = ""
        switch await model.paste(harness: harness.id, secret: s, name: name.trimmingCharacters(in: .whitespacesAndNewlines)) {
        case .done(let sg):
            secret = ""
            saved = sg
            phase = .done
        case .failed(let why), .again(let why):
            phase = .idle
            message = why
        }
    }

    private func startGuided() async {
        phase = .starting
        message = ""
        code = ""
        switch await model.startGuided(harness: harness.id, name: "") {
        case .success(let f):
            flow = f
            phase = .waiting
            await waitForPaste()
        case .failure(let e):
            flow = nil
            phase = .failed
            message = e.words
        }
    }

    /// The CLI may still be printing its page when xbind answers: the code
    /// field opens once the list says the flow takes it.
    private func waitForPaste() async {
        var tries = 0
        while flow?.paste == false, phase == .waiting, tries < 30 {
            try? await Task.sleep(nanoseconds: 2_000_000_000)
            tries += 1
            await model.reloadSignIns()
            if let f = model.signins?.flows.first(where: { $0.id == flow?.id }) { flow = f }
        }
    }

    private func finish() async {
        guard let f = flow, f.paste, phase == .waiting else { return }
        let c = code.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !c.isEmpty else { return }
        phase = .checking
        message = ""
        switch await model.finishGuided(flow: f.id, code: c, harness: harness.id) {
        case .done(let sg):
            saved = sg
            flow = nil
            phase = .done
        case .again(let why):
            phase = .waiting
            message = why
        case .failed(let why):
            flow = nil
            phase = .failed
            message = why
        }
    }
}

// MARK: - In a launcher

/// A launcher's line naming the coding agents the person hid (D340) — left
/// out of its offer — which opens Settings → Coding agents, so none is
/// unreachable. Nothing where none is hidden.
struct HiddenAgentsLine: View {
    let names: [String]
    /// Everything this launcher would offer is hidden: said first.
    var allHidden = false
    @Environment(SceneModel.self) private var scene: SceneModel?

    var body: some View {
        if !names.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                if allHidden {
                    Text(verbatim: CodingAgents.Words.allHidden).font(.footnote).foregroundStyle(XbinColor.text)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Button { scene?.openSettings(.codingAgents) } label: {
                    HStack(spacing: 8) {
                        Image(systemName: "eye.slash").foregroundStyle(XbinColor.muted).accessibilityHidden(true)
                        Text(verbatim: CodingAgents.Words.hiddenLine(names)).foregroundStyle(XbinColor.muted)
                            .multilineTextAlignment(.leading)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Text(verbatim: CodingAgents.Words.hiddenLink).fontWeight(.semibold).foregroundStyle(XbinColor.accentText)
                        Image(systemName: "chevron.right").font(.caption2.weight(.semibold)).foregroundStyle(XbinColor.accentText).accessibilityHidden(true)
                    }
                    .font(.footnote)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .accessibilityElement(children: .combine)
                .accessibilityHint(Text(verbatim: "Opens Settings, Coding agents"))
                .accessibilityIdentifier("agents-hidden-line")
            }
        }
    }
}

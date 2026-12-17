import SwiftUI
import XbinCore
import XbinRenderer

// A scheduled job's own view and the new job's form (D346, the web's
// <bx-agent-jobs> detail and form): the proposal's Enable, why xbind
// switched it off, a run that waits for its person; its fields — name,
// cadence (with xbind's words for it), time zone, deployment, time limit,
// model, prompt — changed in place and saved (only what changed is sent);
// Remove through its confirmation; its last runs, each with its outcome,
// why or its summary's first line, and its session to open.

/// A job's view in a sheet of its own (from a list's row).
struct AgentJobSheet: View {
    let model: AgentJobsModel
    let id: String
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            AgentJobView(model: model, id: id, close: { dismiss() })
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { dismiss() }.accessibilityIdentifier("job-done")
                    }
                }
        }
    }
}

/// One job: its notes, its fields (Save), Remove, its last runs.
struct AgentJobView: View {
    let model: AgentJobsModel
    let id: String
    /// Closes what shows the view (a run's session opens in the window behind).
    var close: () -> Void = {}

    @State private var draft = AgentJobDraft()
    @State private var limitText = "30"
    @State private var drafted = ""
    @State private var removing = false
    @Environment(WorkspaceNav.self) private var nav: WorkspaceNav?
    @Environment(SceneModel.self) private var scene: SceneModel?

    var body: some View {
        Group {
            if let j = model.job(id) {
                Form {
                    notes(j)
                    fields(j)
                    runs(j)
                }
                .keyboardHideButton()
                .navigationTitle(Text(verbatim: j.name))
                .onAppear { take(j) }
                .onChange(of: j) { old, now in if AgentJobDraft(old) == draft { take(now) } }
                .confirmationDialog(AgentJobWords.removeTitle(j), isPresented: $removing, titleVisibility: .visible) {
                    Button(AgentJobWords.remove, role: .destructive) {
                        Task {
                            await model.remove(j)
                            if model.job(j.id) == nil { close() }
                        }
                    }
                    .accessibilityIdentifier("job-remove-confirm")
                } message: {
                    Text(verbatim: AgentJobWords.removeMessage(j))
                }
            } else if model.loaded {
                Form { Text(verbatim: AgentJobWords.cardGone).foregroundStyle(XbinColor.muted) }
            } else {
                ProgressView()
            }
        }
        .concreteBackground()
        .navigationBarTitleDisplayMode(.inline)
        .task { if model.job(id) == nil { await model.load() } }
    }

    private func take(_ j: AgentJob) {
        guard drafted != j.id || AgentJobDraft(j) != draft else { return }
        draft = AgentJobDraft(j)
        limitText = String(j.limitMinutes)
        drafted = j.id
    }

    /// The draft with the time limit as typed (a number, else what it was).
    private var edited: AgentJobDraft {
        var d = draft
        if let n = Int(limitText.trimmingCharacters(in: .whitespaces)), n > 0 { d.limitMinutes = n }
        return d
    }

    // MARK: Notes

    @ViewBuilder private func notes(_ j: AgentJob) -> some View {
        let busy = model.busy(j.id)
        if j.isProposed || (j.state == .off && !j.offWhy.isEmpty) || j.running?.outcome == "needs-you" || (model.message?.id == j.id) {
            Section {
                if j.isProposed {
                    VStack(alignment: .leading, spacing: 8) {
                        Text(verbatim: AgentJobWords.proposedHere).font(.subheadline).fixedSize(horizontal: false, vertical: true)
                        HStack(spacing: 10) {
                            Button(AgentJobWords.enable) { Task { await model.setOn(j, true) } }
                                .xbinPrimary()
                                .disabled(busy || !model.on)
                                .accessibilityIdentifier("job-enable:\(j.id)")
                            if !j.proposedIn.isEmpty {
                                Button(AgentJobWords.openSession) { openSession(j.tile, j.proposedIn) }
                                    .xbinSecondary()
                                    .accessibilityIdentifier("job-proposed-in")
                            }
                        }
                    }
                    .padding(.vertical, 4)
                    .padding(.leading, 6)
                    .liveMark(.needs)
                }
                if j.state == .off, !j.offWhy.isEmpty {
                    Text(verbatim: AgentJobWords.offWhy(j.offWhy)).font(.footnote).foregroundStyle(XbinColor.warn)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityIdentifier("job-off-why")
                }
                if let r = j.running, r.outcome == "needs-you" {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(verbatim: AgentJobWords.waits).font(.subheadline).fixedSize(horizontal: false, vertical: true)
                        if !r.session.isEmpty {
                            Button(AgentJobWords.openSession) { openSession(j.tile, r.session) }
                                .xbinPrimary()
                                .accessibilityIdentifier("job-waits-open")
                        }
                    }
                    .padding(.vertical, 4)
                    .padding(.leading, 6)
                    .liveMark(.needs)
                }
                if let msg = model.message, msg.id == j.id { AgentJobMessageLine(message: msg) }
            }
        }
    }

    // MARK: Fields

    @ViewBuilder private func fields(_ j: AgentJob) -> some View {
        let busy = model.busy(j.id)
        Section {
            HStack(spacing: 10) {
                Text(verbatim: AgentJobWords.state(j.state)).font(.subheadline.weight(.semibold))
                Spacer(minLength: 8)
                if !j.isProposed {
                    Toggle(isOn: Binding(get: { j.isOn }, set: { on in Task { await model.setOn(j, on) } })) {
                        Text(verbatim: "\(j.name): on")
                    }
                    .labelsHidden()
                    .disabled(busy || (!model.on && !j.isOn))
                    .accessibilityIdentifier("job-detail-switch")
                }
                Button(AgentJobWords.runNow, systemImage: "play.fill") { Task { await model.runNow(j) } }
                    .xbinSecondary()
                    .disabled(busy || !j.canRunNow(workspaceOn: model.on))
                    .accessibilityIdentifier("job-detail-run")
            }
            field(AgentJobWords.Field.name, text: $draft.name, placeholder: AgentJobWords.Field.namePlaceholder, id: "job-name")
            VStack(alignment: .leading, spacing: 4) {
                field(AgentJobWords.Field.cadence, text: $draft.cadence, placeholder: "0 9 * * 1-5", id: "job-cadence", mono: true)
                Text(verbatim: j.every).font(.caption).foregroundStyle(XbinColor.muted).accessibilityIdentifier("job-every")
            }
            field(AgentJobWords.Field.timezone, text: $draft.timezone, placeholder: AgentJobWords.Field.timezonePlaceholder(model.list?.timezone ?? ""),
                  id: "job-timezone")
            field(AgentJobWords.Field.deployment, text: $draft.deployment, placeholder: AgentJobWords.Field.deploymentPlaceholder, id: "job-deployment")
            HStack(spacing: 8) {
                Text(verbatim: AgentJobWords.Field.limit).frame(minWidth: 90, alignment: .leading)
                TextField("30", text: $limitText)
                    .keyboardType(.numberPad)
                    .frame(maxWidth: 80)
                    .accessibilityIdentifier("job-limit")
                Text(verbatim: AgentJobWords.Field.minutes).foregroundStyle(XbinColor.muted)
            }
            field(AgentJobWords.Field.model, text: $draft.model, placeholder: AgentJobWords.Field.modelPlaceholder, id: "job-model")
            AgentJobNotifyPicker(value: $draft.notify, id: "job-notify")
            VStack(alignment: .leading, spacing: 4) {
                Text(verbatim: AgentJobWords.Field.prompt).font(.subheadline)
                TextEditor(text: $draft.prompt)
                    .font(XbinFont.code)
                    .frame(minHeight: 110)
                    .accessibilityIdentifier("job-prompt")
            }
            HStack(spacing: 10) {
                Button(AgentJobWords.save) { Task { await model.save(j, edited) } }
                    .xbinPrimary()
                    .disabled(busy || !edited.changed(from: j))
                    .accessibilityIdentifier("job-save")
                Spacer(minLength: 8)
                Button(AgentJobWords.remove, role: .destructive) { removing = true }
                    .xbinSecondary()
                    .disabled(busy)
                    .accessibilityIdentifier("job-remove")
            }
        } header: {
            Text(verbatim: j.tile).textCase(nil)
        } footer: {
            Text(verbatim: AgentJobWords.whoRuns)
        }
    }

    private func field(_ label: String, text: Binding<String>, placeholder: String, id: String, mono: Bool = false) -> some View {
        HStack(spacing: 8) {
            Text(verbatim: label).frame(minWidth: 90, alignment: .leading)
            TextField(placeholder, text: text)
                .font(mono ? XbinFont.code : .body)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .accessibilityIdentifier(id)
        }
    }

    // MARK: Runs

    @ViewBuilder private func runs(_ j: AgentJob) -> some View {
        Section {
            if j.allRuns.isEmpty {
                Text(verbatim: AgentJobWords.notRunYet).foregroundStyle(XbinColor.muted)
            }
            ForEach(j.allRuns) { r in
                HStack(alignment: .top, spacing: 10) {
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 8) {
                            AgentJobOutcomeChip(outcome: r.outcome)
                            if let t = r.start { Text(verbatim: AgentJobWords.when(t)).font(.caption).foregroundStyle(XbinColor.muted) }
                            if r.trigger == "now" { Text(verbatim: AgentJobWords.runNowTrigger).font(.caption).foregroundStyle(XbinColor.muted) }
                            if r.trigger == "missed" { Text(verbatim: AgentJobWords.missedTrigger).font(.caption).foregroundStyle(XbinColor.muted) }
                        }
                        Text(verbatim: r.said.isEmpty ? AgentJobWords.none : r.said)
                            .font(.footnote)
                            .foregroundStyle(r.said.isEmpty ? XbinColor.muted : XbinColor.text)
                            .lineLimit(3)
                            .accessibilityIdentifier("job-run-said")
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    if !r.session.isEmpty {
                        Button(AgentJobWords.open) { openSession(j.tile, r.session) }
                            .buttonStyle(.borderless)
                            .accessibilityIdentifier("job-run-open:\(r.id)")
                    }
                }
                .padding(.leading, r.outcome == "needs-you" ? 6 : 0)
                .liveMark(r.outcome == "needs-you" ? .needs : r.outcome == "running" ? .agent : nil)
                .accessibilityElement(children: .contain)
                .accessibilityIdentifier("job-run:\(r.id)")
            }
        } header: {
            Text(verbatim: AgentJobWords.lastRuns)
        } footer: {
            EmptyView()
        }
    }

    /// A run's session — live while it runs, else from the tile's history —
    /// in the window behind (Settings closes first when it shows the job).
    private func openSession(_ tile: String, _ session: String) {
        let w = model.workspace
        let target = nav ?? scene?.nav(for: w)
        close()
        if scene?.showSettings == true { scene?.showSettings = false }
        if let target { w.open(.agent(cwd: tile, session: session), in: target) }
    }
}

/// A new job on the tile (the web's form): Name, Cadence (at least the
/// workspace's gap apart), Prompt, Deployment, Time limit — created and
/// switched on in the device's zone.
struct AgentJobEditor: View {
    let model: AgentJobsModel
    @Environment(\.dismiss) private var dismiss
    @State private var draft = AgentJobDraft()
    @State private var limitText = "30"

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField(AgentJobWords.Field.namePlaceholder, text: $draft.name)
                        .accessibilityIdentifier("job-new-name")
                } header: { Text(verbatim: AgentJobWords.Field.name) } footer: { EmptyView() }
                Section {
                    TextField("0 9 * * 1-5", text: $draft.cadence)
                        .font(XbinFont.code)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .accessibilityIdentifier("job-new-cadence")
                } header: { Text(verbatim: AgentJobWords.Field.cadence) } footer: {
                    Text(verbatim: AgentJobWords.cadenceHint(model.list?.minEvery ?? ""))
                }
                Section {
                    TextEditor(text: $draft.prompt)
                        .frame(minHeight: 120)
                        .accessibilityIdentifier("job-new-prompt")
                } header: { Text(verbatim: AgentJobWords.Field.prompt) } footer: {
                    Text(verbatim: AgentJobWords.Field.promptPlaceholder)
                }
                Section {
                    TextField(AgentJobWords.Field.deploymentPlaceholder, text: $draft.deployment)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .accessibilityIdentifier("job-new-deployment")
                    HStack(spacing: 8) {
                        Text(verbatim: AgentJobWords.Field.limit)
                        TextField("30", text: $limitText)
                            .keyboardType(.numberPad)
                            .frame(maxWidth: 80)
                            .accessibilityIdentifier("job-new-limit")
                        Text(verbatim: AgentJobWords.Field.minutes).foregroundStyle(XbinColor.muted)
                    }
                    AgentJobNotifyPicker(value: $draft.notify, id: "job-new-notify")
                } header: { Text(verbatim: AgentJobWords.Field.deployment) } footer: {
                    Text(verbatim: AgentJobWords.whoRuns)
                }
                if let msg = model.message, msg.id.isEmpty, msg.tone != "ok" {
                    Section { AgentJobMessageLine(message: msg) }
                }
            }
            .concreteBackground()
            .keyboardHideButton()
            .navigationTitle(Text(verbatim: AgentJobWords.newJob))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(AgentJobWords.cancel) { dismiss() }.accessibilityIdentifier("job-new-cancel")
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(AgentJobWords.createAndSwitchOn) {
                        var d = draft
                        if let n = Int(limitText.trimmingCharacters(in: .whitespaces)), n > 0 { d.limitMinutes = n }
                        Task { if await model.create(d) != nil { dismiss() } }
                    }
                    .disabled(!draft.complete || !model.busy.isEmpty || !model.on)
                    .accessibilityIdentifier("job-create")
                }
            }
        }
        .onAppear { model.message = nil }
    }
}

/// "Notify me" (D347): one compact choice — the job's value, a new job's
/// default (failures) preselected — with what it means under it.
struct AgentJobNotifyPicker: View {
    @Binding var value: String
    let id: String
    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Picker(selection: $value) {
                ForEach(AgentJobWords.Notify.choices, id: \.0) { c in Text(verbatim: c.1).tag(c.0) }
            } label: { Text(verbatim: AgentJobWords.Notify.label) }
            .accessibilityIdentifier(id)
            Text(verbatim: AgentJobWords.Notify.words(value)).font(.caption).foregroundStyle(XbinColor.muted)
        }
    }
}

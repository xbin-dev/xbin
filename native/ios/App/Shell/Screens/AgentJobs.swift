import SwiftUI
import XbinCore
import XbinRenderer

// Scheduled tile-agent jobs (D346) in the app — the web's <bx-agent-jobs>
// and <bx-agent-job-card>: a tile's "Scheduled" list beside its agent
// sessions (TileScheduledView), every job of the person's across tiles in
// Settings › Coding agents (PersonJobsSection, PersonJobsView), a job's own
// view with its last runs and its edit (AgentJobView, AgentJobEditor.swift)
// and the proposal an agent made in a transcript, with Enable as the one
// tap (AgentJobProposalCard). Every fact is an element of its own (no
// "·"); a job that waits for its person — a proposal, a run that asked —
// wears the needs-you mark, one a run works on the working mark (D313).
// The words and requests are XbinCore's (AgentJobs, AgentJobWords).

/// The job a sheet shows (Identifiable for `.sheet(item:)`).
struct AgentJobTarget: Identifiable, Hashable {
    let id: String
}

/// A job's live mark as the app draws it.
extension AgentJob {
    var mark: LiveMark? {
        switch live {
        case .needs: return .needs
        case .agent: return .agent
        case nil: return nil
        }
    }
}

// MARK: - The tile's Scheduled list

/// A tile's scheduled jobs — the person's own — as dense rows: name,
/// cadence in words, next run, the last outcome and when, the switch (a
/// proposal's Enable), Run now. A row opens the job; New job makes one.
struct TileScheduledView: View {
    let model: AgentJobsModel
    /// A job to open once the list shows (a push's `agent-jobs/<id>`).
    var openJob: String? = nil
    @State private var opened: AgentJobTarget?
    @State private var creating = false

    var body: some View {
        List {
            AgentJobsSections(model: model, showsTile: false, opened: $opened, creating: $creating)
        }
        .listStyle(.insetGrouped)
        .concreteBackground()
        .refreshable { await model.load() }
        .task {
            if !model.loaded { await model.load() }
            if let id = openJob, !id.isEmpty { opened = AgentJobTarget(id: id) }
        }
        .task { await model.follow() }
        .sheet(item: $opened) { t in AgentJobSheet(model: model, id: t.id) }
        .sheet(isPresented: $creating) { AgentJobEditor(model: model) }
        .accessibilityIdentifier("jobs-list")
    }
}

/// All of the person's jobs across tiles, as a page (Settings › Coding
/// agents can push it, or embed ``PersonJobsSection``).
struct PersonJobsView: View {
    let workspace: WorkspaceModel
    @State private var model: AgentJobsModel?
    @State private var opened: AgentJobTarget?

    var body: some View {
        Group {
            if let m = model {
                List {
                    AgentJobsSections(model: m, showsTile: true, opened: $opened, creating: .constant(false))
                }
                .listStyle(.insetGrouped)
                .refreshable { await m.load() }
                .sheet(item: $opened) { t in AgentJobSheet(model: m, id: t.id) }
            } else {
                ProgressView()
            }
        }
        .concreteBackground()
        .navigationTitle(AgentJobWords.yours)
        .navigationBarTitleDisplayMode(.inline)
        .task {
            let m = model ?? AgentJobsModel(workspace: workspace)
            if model == nil { model = m }
            await m.load()
        }
        .task(id: model == nil) { if let m = model { await m.follow() } }
    }
}

/// All of the person's jobs as one section of a Form (Settings › Coding
/// agents): the rows with their switches; a row opens the job.
struct PersonJobsSection: View {
    let workspace: WorkspaceModel
    @State private var model: AgentJobsModel?
    @State private var opened: AgentJobTarget?

    var body: some View {
        Section {
            if let m = model {
                if !m.loaded {
                    ProgressView().frame(maxWidth: .infinity)
                } else if m.absent {
                    Text(verbatim: AgentJobWords.older).font(.footnote).foregroundStyle(XbinColor.muted)
                } else if m.jobs.isEmpty {
                    Text(verbatim: AgentJobWords.emptyAll).font(.footnote).foregroundStyle(XbinColor.muted)
                        .accessibilityIdentifier("jobs-empty")
                } else {
                    ForEach(m.jobs) { j in
                        AgentJobRow(model: m, job: j, showsTile: true, open: { opened = AgentJobTarget(id: j.id) })
                    }
                }
                if let msg = m.message, msg.id.isEmpty || m.job(msg.id) != nil {
                    AgentJobMessageLine(message: msg)
                }
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        } header: {
            Text(verbatim: AgentJobWords.yours)
        } footer: {
            if let m = model, !m.on { Text(verbatim: AgentJobWords.switchedOff) }
        }
        .task {
            let m = model ?? AgentJobsModel(workspace: workspace)
            if model == nil { model = m }
            await m.load()
        }
        .task(id: model == nil) { if let m = model { await m.follow() } }
        .sheet(item: $opened) { t in if let m = model { AgentJobSheet(model: m, id: t.id) } }
    }
}

/// The list's sections: its head (the count, New job), the workspace's
/// switch when off, what the last act came to, the rows or why there are
/// none, the limits.
private struct AgentJobsSections: View {
    let model: AgentJobsModel
    let showsTile: Bool
    @Binding var opened: AgentJobTarget?
    @Binding var creating: Bool

    var body: some View {
        if !model.loaded {
            Section { HStack { Spacer(); ProgressView(); Spacer() } }
        } else if model.absent {
            Section { Text(verbatim: AgentJobWords.older).foregroundStyle(XbinColor.muted) }
        } else if model.list == nil {
            Section {
                Label { Text(verbatim: model.loadProblem) } icon: { Image(systemName: XbinGlyphs.symbol("error")) }
                    .foregroundStyle(XbinColor.danger)
            }
        } else {
            Section {
                if !model.on {
                    Label { Text(verbatim: AgentJobWords.switchedOff).font(.footnote).fixedSize(horizontal: false, vertical: true) } icon: {
                        Image(systemName: "exclamationmark.triangle").foregroundStyle(XbinColor.warn)
                    }
                    .accessibilityIdentifier("jobs-switched-off")
                }
                if let msg = model.message, msg.id.isEmpty || model.job(msg.id) != nil {
                    AgentJobMessageLine(message: msg)
                }
                if model.jobs.isEmpty {
                    Text(verbatim: showsTile ? AgentJobWords.emptyAll : AgentJobWords.emptyTile)
                        .font(.footnote).foregroundStyle(XbinColor.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityIdentifier("jobs-empty")
                }
                ForEach(model.jobs) { j in
                    AgentJobRow(model: model, job: j, showsTile: showsTile, open: { opened = AgentJobTarget(id: j.id) })
                }
            } header: {
                HStack(spacing: 8) {
                    Text(verbatim: showsTile ? AgentJobWords.yours : AgentJobWords.scheduled)
                    if !model.jobs.isEmpty {
                        Text(verbatim: "\(model.jobs.count)").monospacedDigit()
                            .padding(.horizontal, 5).padding(.vertical, 1)
                            .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1) }
                            .accessibilityLabel(Text(verbatim: "\(model.jobs.count) jobs"))
                    }
                    Spacer(minLength: 8)
                    if !showsTile {
                        Button {
                            creating = true
                        } label: {
                            Label(AgentJobWords.newJob, systemImage: "plus")
                        }
                        .buttonStyle(.borderless)
                        .disabled(!model.on)
                        .accessibilityIdentifier("jobs-new")
                    }
                }
                .textCase(nil)
            } footer: {
                if let v = model.list, !showsTile { Text(verbatim: AgentJobWords.limits(v)) }
            }
        }
    }
}

/// What the last act came to, in its tone.
struct AgentJobMessageLine: View {
    let message: AgentJobsModel.Message

    var body: some View {
        Label { Text(verbatim: message.text).fixedSize(horizontal: false, vertical: true) } icon: {
            Image(systemName: message.tone == "ok" ? "checkmark.circle" : XbinGlyphs.symbol("error"))
        }
        .font(.footnote)
        .foregroundStyle(message.tone == "ok" ? XbinColor.ok : XbinColor.danger)
        .accessibilityIdentifier("jobs-message")
    }
}

/// An outcome as a chip in its tone (Finished, Failed, Needs you…).
struct AgentJobOutcomeChip: View {
    let outcome: String

    var body: some View {
        let o = AgentJobWords.outcome(outcome)
        AgentTag(text: o.word, tone: o.tone)
            .accessibilityIdentifier("job-outcome")
    }
}

/// One job: name (Proposed), cadence in words (its zone when not the
/// device's), next run, the last outcome and when — each its own element —
/// then the switch (a proposal's Enable) and Run now.
struct AgentJobRow: View {
    let model: AgentJobsModel
    let job: AgentJob
    let showsTile: Bool
    let open: () -> Void

    var body: some View {
        let j = job
        let busy = model.busy(j.id)
        HStack(alignment: .center, spacing: 10) {
            Button(action: open) {
                VStack(alignment: .leading, spacing: 4) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(verbatim: j.name).font(.body.weight(.semibold)).lineLimit(1)
                        if j.isProposed { AgentTag(text: AgentJobWords.state(.proposed), tone: "warn").accessibilityIdentifier("job-proposed") }
                    }
                    if showsTile { Text(verbatim: j.tile).font(XbinFont.code).foregroundStyle(XbinColor.muted).lineLimit(1) }
                    HStack(spacing: 8) {
                        Text(verbatim: j.every).font(.caption)
                        if !j.timezone.isEmpty, j.timezone != AgentJobsModel.deviceZone {
                            Text(verbatim: j.timezone).font(.caption).foregroundStyle(XbinColor.muted)
                        }
                    }
                    HStack(spacing: 8) {
                        if let n = j.next {
                            Text(verbatim: AgentJobWords.next(n)).font(.caption).foregroundStyle(XbinColor.muted)
                        }
                        lastRun(j)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .tint(XbinColor.text)
            .accessibilityElement(children: .combine)
            // the job's state is the row's value — on the row's button alone: on the HStack it became the switch's
            // value too ("On" where a switch says 1), and every child's
            .accessibilityValue(Text(verbatim: AgentJobWords.state(j.state)))
            .accessibilityIdentifier("job:\(j.id)")
            if j.isProposed {
                Button(AgentJobWords.enable) { Task { await model.setOn(j, true) } }
                    .xbinPrimary()
                    .controlSize(.small)
                    .disabled(busy || !model.on)
                    .accessibilityIdentifier("job-enable:\(j.id)")
            } else {
                Toggle(isOn: Binding(get: { j.isOn }, set: { on in Task { await model.setOn(j, on) } })) {
                    Text(verbatim: "\(j.name): on")
                }
                .labelsHidden()
                .disabled(busy || (!model.on && !j.isOn))
                .accessibilityLabel(Text(verbatim: "\(j.name): on"))
                .accessibilityIdentifier("job-switch:\(j.id)")
            }
            if !showsTile {
                Button { Task { await model.runNow(j) } } label: {
                    Image(systemName: "play.fill").font(.subheadline)
                        .frame(width: 34, height: 30)
                        .background(XbinColor.fill, in: .xbinPlate)
                }
                .buttonStyle(.borderless)
                .disabled(busy || !j.canRunNow(workspaceOn: model.on))
                .accessibilityLabel(Text(verbatim: AgentJobWords.runNow))
                .accessibilityIdentifier("job-run:\(j.id)")
            }
        }
        .padding(.vertical, 2)
        .padding(.leading, j.mark == .needs ? 6 : 0)
        .liveMark(j.mark)
    }

    /// The Last column: Waiting its turn, the last outcome and its time, or never ran.
    @ViewBuilder private func lastRun(_ j: AgentJob) -> some View {
        if j.queued, j.running == nil {
            AgentTag(text: AgentJobWords.waitingTurn)
        } else if let last = j.last {
            AgentJobOutcomeChip(outcome: last.outcome)
            if let t = last.start { Text(verbatim: AgentJobWords.when(t)).font(.caption).foregroundStyle(XbinColor.muted) }
        } else {
            Text(verbatim: AgentJobWords.neverRan).font(.caption).foregroundStyle(XbinColor.muted)
        }
    }
}

// MARK: - The proposal in a transcript

/// A tool call of the door's `schedule_propose` names a job
/// (``AgentJobs/proposal(named:said:)``): under it, the job's name, its
/// cadence in words, the prompt's first lines — and Enable, the one tap,
/// the person's own act (in the device's zone). "Enabled" once on; nothing
/// at all once it is gone (removed, or not the reader's).
struct AgentJobProposalCard: View {
    let workspace: WorkspaceModel
    let jobID: String
    @State private var model: AgentJobCardModel?

    var body: some View {
        Group {
            if let m = model, let j = m.job {
                card(m, j)
            } else if let m = model, !m.gone.isEmpty, m.gone != AgentJobWords.cardGone {
                Text(verbatim: m.gone).font(.footnote).foregroundStyle(XbinColor.muted)
            } else if model?.gone.isEmpty ?? true {
                Text(verbatim: AgentJobWords.cardReading).font(.footnote).foregroundStyle(XbinColor.muted)
            }
        }
        .task(id: jobID) {
            let m = model?.id == jobID ? model! : AgentJobCardModel(workspace: workspace, id: jobID)
            model = m
            await m.load()
        }
        .task(id: model == nil) { if let m = model { await m.follow() } }
    }

    private func card(_ m: AgentJobCardModel, _ j: AgentJob) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: "clock").foregroundStyle(XbinColor.muted).accessibilityHidden(true)
                Text(verbatim: j.name).font(.subheadline.weight(.semibold)).lineLimit(2)
                Spacer(minLength: 4)
                AgentTag(text: AgentJobWords.state(j.state), tone: j.isProposed ? "warn" : j.isOn ? "ok" : "")
                    .accessibilityIdentifier("job-card-state")
            }
            AgentChipFlow(spacing: 10) {
                Text(verbatim: j.every).font(.caption.weight(.semibold))
                if !j.timezone.isEmpty { Text(verbatim: j.timezone).font(.caption).foregroundStyle(XbinColor.muted) }
                if !j.deployment.isEmpty { Text(verbatim: AgentJobWords.on(j.deployment)).font(.caption).foregroundStyle(XbinColor.muted) }
                Text(verbatim: AgentJobWords.limit(j.limitMinutes)).font(.caption).foregroundStyle(XbinColor.muted)
                if j.next != nil { Text(verbatim: AgentJobWords.next(j.next)).font(.caption).foregroundStyle(XbinColor.muted) }
            }
            Text(verbatim: AgentJobWords.firstLines(j.prompt, 3))
                .font(XbinFont.code)
                .lineLimit(5)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(8)
                .background(XbinColor.surface2, in: .xbinPlate)
                .accessibilityIdentifier("job-card-prompt")
            Text(verbatim: AgentJobWords.cardSentence(j.state)).font(.footnote).foregroundStyle(XbinColor.muted)
                .fixedSize(horizontal: false, vertical: true)
            if j.isProposed {
                Button {
                    Task { await m.enable() }
                } label: {
                    Text(verbatim: AgentJobWords.enable).frame(maxWidth: .infinity, minHeight: 36)
                }
                .xbinPrimary()
                .disabled(m.busy)
                .accessibilityIdentifier("job-enable:\(j.id)")
            } else if j.isOn {
                Label { Text(verbatim: AgentJobWords.enabled) } icon: { Image(systemName: "checkmark.circle") }
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(XbinColor.ok)
                    .accessibilityIdentifier("job-enabled:\(j.id)")
            }
            if !m.problem.isEmpty {
                Text(verbatim: m.problem).font(.footnote).foregroundStyle(XbinColor.danger)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("job-card-problem")
            }
        }
        .padding(12)
        .xbinCard()
        .liveMark(j.mark)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("job-card:\(j.id)")
    }
}

import SwiftUI
import XbinCore
import XbinRenderer

/// Two or more of the workspace agent's tile calls that wait in the
/// conversation on screen, as ONE approval (D372; the web's
/// bx-agent-group.js, its rules XbinCore's DelegationGroup): opened from
/// the dock's Review… where its request is one of them. A line each — the
/// tile, the call, the body when it fits on a line; a longer body holds its
/// line until it is opened and read; hidden characters warn. Allow N sends,
/// one by one and oldest first, exactly the ticked and armed lines with the
/// sheet's own once; Deny what was on screen; a line's own Deny. The
/// standing choices are the sheet's, through a line that was read: "Always,
/// this exact action", and "Always, every change to ‹tile›" through the
/// sheet's own second step (its durations; the local gate as the single
/// sheet asks it). Closing decides nothing.
struct AgentGroupSheet: View {
    let workspace: WorkspaceModel
    let ids: [String]
    @Environment(SceneModel.self) private var scene
    @Environment(\.scenePhase) private var phase
    /// What the group keeps between draws — a reference, so the draw may update it (a @State struct written during a
    /// draw is not kept: every line looked new and nothing ever armed)
    @State private var keep = GroupKeep()
    private var memory: DelegationGroup.Memory {
        get { keep.memory }
        nonmutating set { keep.memory = newValue }
    }
    @State private var tick = 0
    @State private var busy = false
    @State private var problem = ""
    @State private var wider: Wider?

    struct Wider: Equatable { var key: String; var via: String; var count: Int; var duration: String; var at: Double }

    static var now: Double { ProcessInfo.processInfo.systemUptime * 1000 }
    static var arm: Double { AgentArming.seconds * 1000 }

    /// The requests here: what the conversation on screen shows now (the dock's reading), else those the sheet opened with.
    private var requests: [DelegateRequest] {
        let here = workspace.agent.groupHere?() ?? Set(ids)
        return workspace.agent.requests.filter { here.contains($0.id) || ids.contains($0.id) }
    }

    var body: some View {
        let _ = tick
        let reqs = requests
        let v = DelegationGroup.view(reqs, &keep.memory, now: Self.now, arm: Self.arm)
        NavigationStack {
            Group {
                if v.rows.count < 2 {
                    // what is left waits on its own sheet (or nothing does)
                    ContentUnavailableView("Nothing else waits here", systemImage: "checkmark.shield")
                        .onAppear { if let left = v.rows.first { scene.agentReview = .request(left.id) } }
                } else if let w = wider, let req = reqs.first(where: { $0.id == w.via }) {
                    widerStep(w, req)
                } else {
                    list(v, reqs)
                }
            }
            .navigationTitle(DelegationGroup.Words.heading(v.rows.count, tiles: v.tileCount))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close") { scene.agentReview = nil }.accessibilityIdentifier("group-close")
                }
            }
        }
        .onAppear { memory.settledAt = Self.now; tick += 1 }
        // what the conversation shows is the agent's tree, which xbind's lists don't move: read again each second, so a
        // request that arrives late joins once its card is there (marked new, Allow waiting again)
        .task {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                if !Task.isCancelled { tick += 1 }
            }
        }
        .onChange(of: phase) { _, p in if p == .active { memory.settledAt = Self.now; tick += 1 } }
        // the next moment something arms: draw again then
        .task(id: [v.armsAt ?? -1, wider.map { $0.at + Self.arm } ?? -1]) {
            let next = [v.armsAt, wider.map { max($0.at, memory.settledAt) + Self.arm }].compactMap { $0 }.filter { $0 > Self.now }.min()
            guard let next else { return }
            try? await Task.sleep(for: .milliseconds(max(0, next - Self.now) + 5))
            if !Task.isCancelled { tick += 1 }
        }
    }

    private func list(_ v: DelegationGroup.View, _ reqs: [DelegateRequest]) -> some View {
        List {
            if v.readWeb {
                Label { Text(verbatim: DelegationWords.readWeb) } icon: { Image(systemName: "globe") }
                    .font(.footnote).foregroundStyle(XbinColor.warn)
                    .accessibilityIdentifier("group-read-web")
            }
            ForEach(v.rows) { r in line(r, reqs.first { $0.id == r.id }) }
            if !problem.isEmpty {
                Label { Text(verbatim: problem) } icon: { Image(systemName: "exclamationmark.octagon") }
                    .font(.footnote).foregroundStyle(XbinColor.danger)
            }
            if v.unticked > 0 {
                Text(verbatim: DelegationGroup.Words.unticked(v.unticked)).font(.caption).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("group-unticked")
            }
            Section {
                ForEach(v.calls) { a in
                    standingButton(DelegationGroup.Words.call(a.count), armed: a.armed, id: "group-always-call") {
                        decide([a.via], reqs) { DelegationGroup.standingBody($0, .call) }
                    }
                }
                ForEach(v.tiles) { t in
                    standingButton(DelegationGroup.Words.tile(t.tileName, t.count), armed: t.armed, id: "group-always-tile:\(t.key.dropFirst(5))") {
                        wider = Wider(key: t.key, via: t.via, count: t.count, duration: AgentChoices.duration(for: .tile), at: Self.now)
                    }
                }
                HStack(spacing: 8) {
                    // a rejection on the left, the allow on the right (D250)
                    Button(DelegationGroup.Words.deny(v.denyIds.count, all: v.denyIds.count == v.rows.count)) { deny(v.denyIds, reqs) }
                        .xbinSecondary()
                        .disabled(v.denyIds.isEmpty || busy)
                        .accessibilityIdentifier("group-deny")
                    Spacer(minLength: 0)
                    Button(DelegationGroup.Words.allow(v.allowCount)) { decide(v.allowIds, reqs) { DelegationGroup.onceBody($0) } }
                        .xbinPrimary()
                        .disabled(!v.allowArmed || busy || workspace.agent.unreachable)
                        .accessibilityIdentifier("group-allow")
                        .accessibilityValue(Text(verbatim: v.allowArmed ? "armed" : "waiting"))
                }
            }
        }
        .listStyle(.insetGrouped)
        .environment(\.defaultMinListRowHeight, 34)
    }

    private func standingButton(_ title: String, armed: Bool, id: String, _ go: @escaping () -> Void) -> some View {
        Button(action: go) { Text(verbatim: title).font(.footnote.weight(.semibold)) }
            .disabled(!armed || busy || workspace.agent.unreachable)
            .accessibilityIdentifier(id)
            .accessibilityValue(Text(verbatim: armed ? "armed" : "waiting"))
    }

    private func line(_ r: DelegationGroup.Row, _ req: DelegateRequest?) -> some View {
        let open = memory.open.contains(r.id)
        return VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Button {
                    memory.ticks[r.id] = !r.ticked
                    tick += 1
                } label: {
                    Image(systemName: r.ticked ? "checkmark.square.fill" : "square")
                        .foregroundStyle(r.held ? XbinColor.muted.opacity(0.5) : r.ticked ? XbinColor.accent : XbinColor.muted)
                }
                .buttonStyle(.borderless)
                .disabled(r.held || busy)
                .accessibilityLabel(Text(verbatim: "\(r.line.tileName): \(r.line.what)"))
                .accessibilityValue(Text(verbatim: r.held ? "held" : r.ticked ? "ticked" : "not ticked"))
                .accessibilityIdentifier("group-tick:\(r.id)")
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        if r.late { AgentTag(text: DelegationGroup.Words.late, symbol: "", tone: "info") }
                        Text(verbatim: r.line.tileName).font(.footnote.weight(.semibold))
                        Text(verbatim: r.line.tilePath).font(.caption.monospaced()).foregroundStyle(XbinColor.muted).lineLimit(1)
                        if r.line.readWeb { Image(systemName: "globe").font(.caption).foregroundStyle(XbinColor.warn).accessibilityLabel(Text("read the web")) }
                        if !r.line.caution.isEmpty { Image(systemName: "exclamationmark.triangle").font(.caption).foregroundStyle(XbinColor.warn) }
                    }
                    Text(verbatim: r.line.what).font(.caption.monospaced()).lineLimit(2)
                    if r.line.inline, !r.line.text.isEmpty {
                        Text(verbatim: r.line.text).font(.caption.monospaced()).foregroundStyle(XbinColor.muted).lineLimit(1)
                    }
                    if !r.line.caution.isEmpty { Text(verbatim: r.line.caution).font(.caption).foregroundStyle(XbinColor.danger) }
                    if r.held, !open {
                        Text(verbatim: DelegationGroup.Words.held).font(.caption).foregroundStyle(XbinColor.muted)
                            .accessibilityIdentifier("group-held:\(r.id)")
                    }
                }
                Spacer(minLength: 0)
                Button("Deny") { deny([r.id], requests) }
                    .font(.caption.weight(.semibold)).buttonStyle(.borderless)
                    .disabled(busy)
                    .accessibilityIdentifier("group-line-deny:\(r.id)")
            }
            if !r.line.inline || !r.line.text.isEmpty {
                Button(open ? "Close it" : "Open it") {
                    if open { memory.open.remove(r.id) } else { memory.open.insert(r.id) }
                    tick += 1
                }
                .font(.caption.weight(.semibold)).buttonStyle(.borderless)
                .accessibilityIdentifier("group-open:\(r.id)")
            }
            if open, let req {
                // the whole body on screen: what xbind holds an Allow of this line to (seen.textLen)
                Text(verbatim: StartWords.boundText(req).isEmpty ? DelegationWords.sends(req, all: true).note : StartWords.boundText(req))
                    .font(.caption.monospaced())
                    .textSelection(.enabled)
                    .padding(8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(XbinColor.fill, in: .xbinPlate)
                    .accessibilityIdentifier("group-body:\(r.id)")
            }
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("group-line:\(r.id)")
    }

    /// The tile-wide choice's second step: the single sheet's words, its durations, what it also allows here.
    private func widerStep(_ w: Wider, _ req: DelegateRequest) -> some View {
        let words = DelegationWords.widerWords(req)
        let armed = Self.now - max(w.at, memory.settledAt) >= Self.arm
        return List {
            Section {
                Text(verbatim: words.heading).font(.headline)
                Label { Text(verbatim: words.means) } icon: { Image(systemName: "exclamationmark.triangle") }
                    .font(.footnote).foregroundStyle(XbinColor.warn)
                Text(verbatim: DelegationGroup.Words.alsoAllows(w.count - 1)).font(.footnote).accessibilityIdentifier("group-wider-also")
                Picker("For how long", selection: Binding(get: { w.duration }, set: { wider?.duration = $0 })) {
                    ForEach(DelegationWords.durations, id: \.id) { d in Text(verbatim: d.label).tag(d.id) }
                }
                .pickerStyle(.inline)
                Text(verbatim: words.ends).font(.caption).foregroundStyle(XbinColor.muted)
            }
            Section {
                HStack {
                    Button(words.back) { wider = nil; tick += 1 }.xbinSecondary().accessibilityIdentifier("group-wider-back")
                    Spacer(minLength: 0)
                    Button(words.allow) {
                        Task {
                            guard await AgentGate.confirm(words.heading) else { return }
                            let d = w.duration
                            wider = nil
                            decide([w.via], requests) { DelegationGroup.standingBody($0, .tile, duration: d) }
                        }
                    }
                    .xbinPrimary()
                    .disabled(!armed || busy)
                    .accessibilityIdentifier("group-wider-allow")
                    .accessibilityValue(Text(verbatim: armed ? "armed" : "waiting"))
                }
            }
        }
        .listStyle(.insetGrouped)
    }

    /// Decides `ids` one by one, oldest first, each with `body(req)`; one decided meanwhile is passed by; a refusal ends
    /// the run and says why. The lists are read once at the end.
    private func decide(_ ids: [String], _ reqs: [DelegateRequest], _ body: @escaping (DelegateRequest) -> JSONValue) {
        guard !busy, !ids.isEmpty else { return }
        busy = true
        problem = ""
        Task {
            for id in ids {
                guard let r = reqs.first(where: { $0.id == id }) else { continue }
                let out = await workspace.agent.approve(id: r.id, body: body(r), reread: false)
                if case .failed(let why) = out { problem = why; break }
            }
            await workspace.agent.afterGroup()
            busy = false
            tick += 1
        }
    }

    private func deny(_ ids: [String], _ reqs: [DelegateRequest]) {
        guard !busy, !ids.isEmpty else { return }
        busy = true
        problem = ""
        Task {
            for id in ids {
                guard let r = reqs.first(where: { $0.id == id }) else { continue }
                let out = await workspace.agent.deny(r, reread: false)
                if case .failed(let why) = out { problem = why; break }
            }
            await workspace.agent.afterGroup()
            busy = false
            tick += 1
        }
    }
}

/// The group's memory, held by reference (AgentGroupSheet).
final class GroupKeep {
    var memory = DelegationGroup.Memory()
}

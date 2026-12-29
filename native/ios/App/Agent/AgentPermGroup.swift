import SwiftUI
import XbinAgent
import XbinCore
import XbinRenderer

/// Several waiting permission requests of a tile agent's session as ONE
/// approval (D372; the web's /vendor/chat/permgroup.js, ported as
/// XbinAgent's PermGroup): drawn where the first of them stands in the
/// transcript, the others' own cards giving way to it. Every line ticked
/// but one the agent marks to refuse; Allow answers exactly the ticked and
/// armed lines, each with its own allow_once, under the misclick guard
/// (600 ms after it appears, again whenever what it stands for changes or
/// the screen comes back); Deny answers what was seen; one "Always allow
/// ‹what›" per rule two or more lines share. Each answer goes on the
/// existing route, per request.
@MainActor
@Observable
final class AgentPermGroupState {
    @ObservationIgnored var memory = PermGroup.Memory()
    /// Bumped when something arms (the next draw reads the clock again).
    var tick = 0
    var busy = false

    /// A monotonic clock, in ms.
    static var now: Double { ProcessInfo.processInfo.systemUptime * 1000 }
    /// The guard's delay: AgentArming's (a Debug build's UI tests may stretch it, never shorten it).
    static var arm: Double { AgentArming.seconds * 1000 }

    /// The lines of the group now: the transcript's waiting requests, when two or more group (else none).
    static func lines(_ rows: AgentRows) -> [PermissionRequest] {
        let waiting = rows.rows.compactMap { r -> PermissionRequest? in
            if case .permission(let c) = r.item, c.isPending { return c.request }
            return nil
        }
        return PermGroup.group(waiting).lines
    }

    /// The person's attention came back (the screen shown, the app active): everything arms again.
    func settle() { memory.settledAt = Self.now; tick += 1 }
}

/// The group's card (the web's `permGroupView`): its heading, a line per
/// request with its tick, Allow N, Deny, the standing choices.
struct AgentPermGroupCard: View {
    let model: AgentScreenModel
    let lines: [PermissionRequest]
    let agentName: String
    @Environment(\.scenePhase) private var phase

    var body: some View {
        let g = model.permGroup
        let _ = g.tick
        let v = PermGroup.state(lines, &g.memory, now: AgentPermGroupState.now, arm: AgentPermGroupState.arm, tiles: model.on.wire ?? [])
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: "exclamationmark.triangle").foregroundStyle(XbinColor.warn).accessibilityHidden(true)
                Text(verbatim: PermGroup.heading(lines.count, name: agentName)).font(.subheadline.weight(.semibold))
                // (on several tiles each line says its own)
                if let w = model.on.several ? model.on.name : model.cwd, !w.isEmpty { Text(verbatim: w).font(.caption.monospaced()).foregroundStyle(XbinColor.muted).lineLimit(1) }
            }
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isHeader)
            ForEach(v.rows) { r in line(r) }
            // a rejection on the left, the allow on the right (D250), the standing choices between
            HStack(spacing: 8) {
                Button(PermGroup.denyLabel(v.denyPids.count, of: lines.count)) { answer(v.denyPids, allow: false) }
                    .buttonStyle(.bordered)
                    .disabled(v.denyPids.isEmpty || g.busy)
                    .accessibilityIdentifier("perm-group-deny")
                Spacer(minLength: 0)
                Button(PermGroup.allowLabel(v.allowCount)) { answer(v.allowPids, allow: true) }
                    .xbinPrimary()
                    .disabled(!v.allowArmed || g.busy)
                    .accessibilityIdentifier("perm-group-allow")
                    .accessibilityValue(Text(verbatim: v.allowArmed ? "armed" : "waiting"))
            }
            if v.unticked > 0 {
                Text(verbatim: PermGroup.untickedWords(v.unticked)).font(.caption).foregroundStyle(XbinColor.muted)
            }
            ForEach(v.standing) { s in
                Button { always(s) } label: {
                    HStack(spacing: 6) {
                        Text(verbatim: "Always allow \(s.words)").font(.footnote.weight(.semibold))
                        Text(verbatim: "\(s.pids.count)").font(.caption2.monospacedDigit()).foregroundStyle(XbinColor.muted)
                    }
                }
                .buttonStyle(.bordered)
                .disabled(!s.armed || g.busy)
                .accessibilityIdentifier("perm-group-always")
                .accessibilityHint(Text(verbatim: "Answers the \(s.pids.count) requests it covers, and the ones like them later in this session"))
            }
        }
        .padding(12)
        .background(XbinColor.warn.opacity(0.08), in: .xbinPlate)
        .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.warn.opacity(0.6), lineWidth: 1))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("perm-group")
        .onAppear { g.settle() }
        .onChange(of: phase) { _, p in if p == .active { g.settle() } }
        // the next moment something arms: draw again then
        .task(id: v.armsAt) {
            guard let at = v.armsAt else { return }
            try? await Task.sleep(for: .milliseconds(max(0, at - AgentPermGroupState.now) + 5))
            if !Task.isCancelled { g.tick += 1 }
        }
    }

    private func line(_ r: PermGroup.Row) -> some View {
        let g = model.permGroup
        return HStack(alignment: .firstTextBaseline, spacing: 8) {
            Button {
                g.memory.ticks[r.pid] = !r.ticked
                g.tick += 1
            } label: {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Image(systemName: r.ticked ? "checkmark.square.fill" : "square")
                        .foregroundStyle(r.ticked ? XbinColor.accent : XbinColor.muted)
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 6) {
                            if r.late { AgentTag(text: "new", symbol: "", tone: "info") }
                            Text(verbatim: r.verb).font(.caption).foregroundStyle(XbinColor.muted)
                            if r.tiles.count < model.on.count { TileTag(tiles: r.tiles) } // (the head names them all)
                        }
                        Text(verbatim: r.what).font(.footnote.monospaced()).foregroundStyle(XbinColor.text).lineLimit(3)
                        if !r.caution.isEmpty {
                            Label { Text(verbatim: r.caution) } icon: { Image(systemName: "exclamationmark.triangle") }
                                .font(.caption).foregroundStyle(XbinColor.warn)
                        }
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(r.ticked ? [.isSelected] : [])
            .accessibilityIdentifier("perm-line:\(r.pid)")
            // this line alone (asks.js: a line's own Deny)
            Button("Deny") { answer([r.pid], allow: false) }
                .font(.caption.weight(.semibold)).buttonStyle(.borderless)
                .disabled(g.busy)
                .accessibilityIdentifier("perm-line-deny:\(r.pid)")
        }
    }

    private func answer(_ pids: [String], allow: Bool) {
        let byPid = Dictionary(lines.map { ($0.pid, $0) }, uniquingKeysWith: { a, _ in a })
        let answers = pids.compactMap { p in byPid[p].flatMap { allow ? PermGroup.allowAnswer($0) : PermGroup.denyAnswer($0) }.map { (p, $0.wire) } }
        Task { await model.answerPermissions(answers) }
    }

    private func always(_ s: PermGroup.Standing) {
        Task { await model.answerPermissions([(s.viaPid, .option(s.optionId))]) }
    }
}

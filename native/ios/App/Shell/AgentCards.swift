import SwiftUI
import XbinCore
import XbinRenderer

// The two nodes of the agent's conversation that the app draws itself
// (D233; docs/native.md §The workspace agent's nodes): the agent's view
// places a `request` or a `session` and names an id — what the card says
// and the one button on it come from xbind, read here with the device's
// session. Nothing the view's tree says is shown as the request.

/// A card's frame: a left rule in its tone, the theme's surface.
private struct AgentCardFrame<Content: View>: View {
    var tone: String
    /// The live mark the card wears (D313, in the app D324): laid on the
    /// plate itself — inside the row's own vertical margin, under the
    /// plate's clip — so the line runs along the card's top edge and the
    /// warning's tint is the card's fill, not a band around it.
    var mark: LiveMark? = nil
    /// Quiet (D324: `muted` on the node, a card of a summarised turn): no
    /// fill, its edge kept — the renderer's cards' look. The card's words
    /// take ``Quiet``'s colours themselves; one that waits is never quiet.
    var quiet = false
    @ViewBuilder var content: Content

    var body: some View {
        content
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(mark == .needs ? XbinColor.warnBackground : quiet ? Color.clear : XbinColor.surface)
            // the edge first, then the rule in the card's tone and the mark over it, as the renderer's cards lay them:
            // drawn after them, the edge's grey ran down the rule's outer point and across the moving line's top
            .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1) }
            .overlay(alignment: .leading) { Rectangle().fill(AgentTone.color(tone)).frame(width: 3) }
            .liveMark(mark)
            .clipShape(.xbinPlate)
            .padding(.vertical, 4) // (the transcript gives its rows their side margins)
    }
}

/// A status tone as a colour — never the only sign: every status is a
/// glyph and a word too.
enum AgentTone {
    static func color(_ tone: String) -> Color {
        switch tone {
        case "warn": return XbinColor.warn
        case "ok": return XbinColor.ok
        case "danger", "bad": return XbinColor.danger
        default: return XbinColor.borderStrong
        }
    }

    static func symbol(_ glyph: String) -> String {
        switch glyph {
        case "shield": return "checkmark.shield"
        case "clock": return "clock"
        case "check": return "checkmark.square"
        case "xmark": return "xmark.square"
        case "bell": return "bell"
        case "pause": return "pause"
        case "error": return "exclamationmark.octagon"
        case "warning": return "exclamationmark.triangle"
        case "minus": return "minus.square"
        case "lock": return "lock"
        default: return "square"
        }
    }
}

/// A request for the person's approval, in the conversation: that it
/// waits (for what, for which tile, until when) and **Review…** — the
/// app's own sheet — or what came of it. It cannot approve. `dockedBelow`
/// (the view's `docked`, D302): it is the one docked above the composer —
/// while it waits, a quiet line here (the shield, "Waiting for your
/// approval", what waits) with no button of its own: the dock is where it
/// is reviewed. Decided, it is the card as ever.
struct AgentRequestCard: View {
    let workspace: WorkspaceModel
    let id: String
    let isChangeSet: Bool
    var dockedBelow = false
    /// The view's `muted` (request rev 3, D324): it sits in a summarised
    /// turn — drawn as quietly as the rows around it once decided; while it
    /// waits, in full.
    var muted = false
    @Environment(SceneModel.self) private var scene
    @ScaledMetric private var buttonHeight: CGFloat = 32
    @State private var dismissing = false
    @State private var dismissProblem: String?

    var body: some View {
        let agent = workspace.agent
        Group {
            if let card = card(agent), dockedBelow, card.waits, card.button.hasPrefix("Review") {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Image(systemName: AgentTone.symbol(card.glyph)).foregroundStyle(AgentTone.color(card.tone)).accessibilityHidden(true)
                    Text(verbatim: card.head).font(.footnote.weight(.semibold)).foregroundStyle(XbinColor.warn)
                    if !card.what.isEmpty {
                        Text(verbatim: card.what).font(.footnote).foregroundStyle(XbinColor.muted).lineLimit(2)
                    }
                }
                .padding(.vertical, 6)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityElement(children: .combine)
                .accessibilityHint(Text("It is reviewed where the message box is."))
                .accessibilityIdentifier("agent-request:\(id)")
            } else if let card = card(agent) {
                let plan = planCard(agent)
                // a decided plan's failure mark, or its quiet record once dismissed: the page card's glyph and tone (D318)
                let glyph = plan.map { $0.dismiss || !$0.dismissed.isEmpty ? $0.glyph : card.glyph } ?? card.glyph
                let tone = plan.map { $0.dismiss || !$0.dismissed.isEmpty ? $0.tone : card.tone } ?? card.tone
                // a decided one of a summarised turn: quiet, as the rows around it (D324); what waits never is
                let quiet = muted && !card.waits
                // what waits for the person wears the live mark (D313, D324)
                AgentCardFrame(tone: tone, mark: card.waits ? .needs : nil, quiet: quiet) {
                    VStack(alignment: .leading, spacing: 6) {
                        Label {
                            Text(verbatim: card.head).font(.subheadline.weight(.semibold)).foregroundStyle(Quiet.text(quiet))
                        } icon: {
                            Image(systemName: AgentTone.symbol(glyph)).foregroundStyle(AgentTone.color(tone))
                        }
                        if !card.what.isEmpty { Text(verbatim: card.what).font(.callout).foregroundStyle(Quiet.text(quiet)) }
                        if let title = planTitle(agent) {
                            // the agent's words, quoted — never markup, each hidden character as its escape
                            Text(AgentReveal.attributed("“\(title)”", font: .callout.italic()))
                                .foregroundStyle(Quiet.text(quiet))
                                .accessibilityLabel(Text(verbatim: "Your agent's words: \(DelegationWords.revealed(title))"))
                        }
                        if !card.line.isEmpty {
                            Text(verbatim: card.line).font(.caption.monospacedDigit()).foregroundStyle(Quiet.secondary(quiet))
                        }
                        if let outcome = outcome(agent) {
                            // what came of an end (D321), in the agent's backend's words: which ended, which were kept, gone or working
                            Text(AgentReveal.attributed(outcome, font: .callout))
                                .foregroundStyle(Quiet.text(quiet))
                                .fixedSize(horizontal: false, vertical: true)
                                .accessibilityIdentifier("agent-request-outcome:\(id)")
                        }
                        if let plan { AgentPlanLines(card: plan, id: id, quiet: quiet) }
                        if !card.button.isEmpty || plan?.dismiss == true || plan?.dismissed.isEmpty == false {
                            buttons(card, plan: plan, agent: agent, quiet: quiet)
                        }
                        if let dismissProblem {
                            Label { Text(verbatim: dismissProblem) } icon: { Image(systemName: "exclamationmark.octagon") }
                                .font(.caption).foregroundStyle(XbinColor.danger)
                                .accessibilityIdentifier("agent-dismiss-problem:\(id)")
                        }
                    }
                }
                .accessibilityElement(children: .contain)
                .accessibilityIdentifier("agent-request:\(id)")
            } else if agent.missing.contains(id) {
                AgentCardFrame(tone: "") {
                    Label("This request is gone.", systemImage: "xmark.square").font(.callout).foregroundStyle(XbinColor.muted)
                }
            } else {
                AgentCardFrame(tone: "") { ProgressView() }
            }
        }
        .task(id: id) {
            if isChangeSet { await agent.changeset(id) } else { await agent.request(id) }
        }
        // the agent's own record of a decided plan or an end (D325): its Dismiss, what came of it — read once it is
        // decided, and again as the request moves (an end's outcome is written after xbind used its ticket)
        .task(id: pageKey(agent)) { await readPage(agent) }
    }

    /// The card's own buttons: Review… / Results (xbin's sheet), and a decided
    /// plan's Dismiss while it keeps a failure mark — "Dismissed" and the time once dismissed.
    @ViewBuilder private func buttons(_ card: DelegationWords.RequestCard, plan: PageWords.PlanCard?, agent: WorkspaceAgentModel,
                                      quiet: Bool) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            if !card.button.isEmpty { reviewButton(card, agent: agent) }
            if let plan, plan.dismiss, let row = agent.pageCards[id] {
                Button {
                    dismissing = true
                    dismissProblem = nil
                    Task {
                        dismissProblem = await agent.dismiss(row)
                        dismissing = false
                    }
                } label: {
                    Text(verbatim: PageWords.dismiss).frame(maxWidth: .infinity, minHeight: buttonHeight)
                }
                .xbinSecondary()
                .disabled(dismissing || agent.unreachable)
                .accessibilityLabel(Text(verbatim: "\(PageWords.dismiss): \(card.head)"))
                .accessibilityHint(Text("The red mark goes; the card stays as the record, and your agent isn’t told."))
                .accessibilityIdentifier("agent-dismiss:\(id)")
            }
            if let plan, !plan.dismissed.isEmpty {
                HStack(spacing: 6) {
                    Text(verbatim: plan.dismissed)
                    if !plan.dismissedAt.isEmpty { Text(verbatim: plan.dismissedAt).monospacedDigit() }
                }
                .font(.caption).foregroundStyle(Quiet.secondary(quiet))
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("agent-dismissed:\(id)")
            }
        }
    }

    @ViewBuilder private func reviewButton(_ card: DelegationWords.RequestCard, agent: WorkspaceAgentModel) -> some View {
        Button {
            AgentKeyboard.dismiss()
            scene.review(isChangeSet ? .changeset(id) : .request(id))
        } label: {
            Text(verbatim: card.button).frame(maxWidth: .infinity, minHeight: buttonHeight)
        }
        .xbinSecondary()
        .disabled(agent.unreachable)
        // what it reviews, said: "Review: Approve a change to Note"
        .accessibilityLabel(Text(verbatim: card.button.hasPrefix("Review") ? "Review: \(card.what.isEmpty ? card.head : card.what)" : "\(card.button): \(card.head)"))
        .accessibilityHint(agent.unreachable ? Text("Approvals need a connection.") : Text("Opens xbin's own sheet. Nothing is allowed by this."))
        .accessibilityIdentifier("agent-review:\(id)")
        if agent.unreachable {
            Text("Approvals need a connection.").font(.caption).foregroundStyle(XbinColor.muted)
        }
    }

    private func card(_ agent: WorkspaceAgentModel) -> DelegationWords.RequestCard? {
        if isChangeSet { return agent.knownSets[id].map { DelegationWords.changeSetCard($0) } }
        return agent.known[id].map { DelegationWords.requestCard($0) }
    }

    /// A decided plan (applied, in part or whole): xbind's set as its lines,
    /// with the agent's record of whether its person dismissed the failure
    /// mark (D318) — nil for anything else.
    private func decidedPlan(_ agent: WorkspaceAgentModel) -> AdminChangeSet? {
        guard isChangeSet, let c = agent.knownSets[id], c.plan, c.state == .applied || c.state == .partial else { return nil }
        return c
    }

    private func planCard(_ agent: WorkspaceAgentModel) -> PageWords.PlanCard? {
        decidedPlan(agent).map { PageWords.planCard(lines: PageWords.lines(of: $0), dismissedMs: agent.pageCards[id]?.dismissedMs ?? 0) }
    }

    /// A decided plan's title — the agent's words.
    private func planTitle(_ agent: WorkspaceAgentModel) -> String? {
        guard let c = decidedPlan(agent), !c.title.isEmpty else { return nil }
        return c.title
    }

    /// An end's request: allowed, and what came of it in the agent's record
    /// (its `result`, D321) — nil until there is one.
    private func outcome(_ agent: WorkspaceAgentModel) -> String? {
        guard !isChangeSet, let r = agent.known[id], r.kind == .end, r.state == .approved || r.state == .used,
              let result = agent.pageCards[id]?.result, !result.isEmpty else { return nil }
        return result
    }

    /// When the agent's record is worth reading: a decided plan, an allowed end
    /// — again with each move of the request ("" never).
    private func pageKey(_ agent: WorkspaceAgentModel) -> String {
        if let c = decidedPlan(agent) { return "plan:\(c.state.rawValue)" }
        if !isChangeSet, let r = agent.known[id], r.kind == .end, r.state == .approved || r.state == .used { return "end:\(r.state.rawValue)" }
        return ""
    }

    private func readPage(_ agent: WorkspaceAgentModel) async {
        if let c = decidedPlan(agent) {
            await agent.pageCard(ref: id, handle: c.session)
            return
        }
        guard !isChangeSet, let r = agent.known[id], r.kind == .end, r.state == .approved || r.state == .used else { return }
        // the agent writes what came of it once its call returned: read until it says, a little while
        for attempt in 0..<10 {
            if let c = await agent.pageCard(ref: id, handle: r.conversation, fresh: attempt > 0 || agent.pageCards[id] != nil), !c.result.isEmpty { return }
            try? await Task.sleep(nanoseconds: 1_500_000_000)
            if Task.isCancelled { return }
        }
    }
}

/// A decided plan's lines on its card (the agent's page's, D318): each with
/// its outcome — a glyph and a word in a tone, xbind's words for why it wasn't
/// applied — and, while a line failed, went stale or was skipped and the
/// person hasn't dismissed it, what to do next.
struct AgentPlanLines: View {
    let card: PageWords.PlanCard
    let id: String
    /// Its card is quiet (a summarised turn, D324): the words in ``Quiet``'s colours, a status's colour kept.
    var quiet = false

    var body: some View {
        if !card.lines.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(card.lines) { l in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(AgentReveal.attributed("\(l.n). \(l.text)", font: .callout)).foregroundStyle(Quiet.text(quiet))
                            .fixedSize(horizontal: false, vertical: true)
                        Label {
                            Text(verbatim: l.word).font(.caption.weight(.semibold))
                        } icon: {
                            Image(systemName: AgentTone.symbol(l.glyph))
                        }
                        .foregroundStyle(l.tone.isEmpty ? Quiet.secondary(quiet) : AgentTone.color(l.tone))
                        if !l.picked.isEmpty { Text(verbatim: l.picked).font(.caption).foregroundStyle(Quiet.secondary(quiet)) }
                        if !l.note.isEmpty { Text(AgentReveal.attributed(l.note, font: .caption)).foregroundStyle(XbinColor.danger) }
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityIdentifier("agent-plan-line:\(id):\(l.n)")
                }
            }
            .padding(.vertical, 2)
        }
        if !card.todo.isEmpty {
            Text(verbatim: card.todo).font(.callout).foregroundStyle(Quiet.text(quiet)).fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("agent-plan-todo:\(id)")
        }
    }
}

/// A tile agent the workspace agent started, in the conversation: the
/// tile, the coding agent, its status as a glyph and a word, its last
/// line, and **Open** — the app's own agent screen for that session — or
/// **Answer** when it waits: only the person can.
struct AgentSessionCard: View {
    let workspace: WorkspaceModel
    let id: String
    let tileHint: String
    /// The view's `muted` (session rev 2, D324): it sits in a summarised
    /// turn — quiet, as the rows around it, unless it waits for the person.
    var muted = false
    var opened: () -> Void = {}
    @Environment(WorkspaceNav.self) private var nav
    @Environment(\.dynamicTypeSize) private var typeSize
    @ScaledMetric private var buttonHeight: CGFloat = 32

    var body: some View {
        let agent = workspace.agent
        let row = agent.sessionRows[id]
        let tilePath = row.map { $0.tile.isEmpty ? tileHint : $0.tile } ?? tileHint
        let card = row.map { r in
            var c = DelegationWords.sessionCard(r, tileName: agent.tileName(tilePath), harnessName: agent.harnessName(r.provider))
            // one the workspace agent ended itself (D321): the page's words, from its record — xbind's directory says only that it ended
            if r.status == "ended" || r.status == "exited", r.endedBy != "restart", let a = agent.pageAgents[id], let w = PageWords.endedByAgent(a) {
                (c.glyph, c.word, c.tone) = w
            }
            return c
        }
        // of a summarised turn: quiet, as the rows around it (D324) — unless it waits for the person
        let quiet = muted && card?.waits != true
        // waits for the person, or a coding agent at work on it: the live marks (D313, D324)
        AgentCardFrame(tone: card?.tone ?? "", mark: card.flatMap { c -> LiveMark? in c.waits ? .needs : ["working", "starting"].contains(c.word) ? .agent : nil },
                       quiet: quiet) {
            let stacked = typeSize.isAccessibilitySize
            let layout = stacked ? AnyLayout(VStackLayout(alignment: .leading, spacing: 8)) : AnyLayout(HStackLayout(alignment: .top, spacing: 8))
            layout {
                VStack(alignment: .leading, spacing: 4) {
                    HStack(spacing: 6) {
                        Image(systemName: XbinGlyphs.symbol("agent")).foregroundStyle(XbinColor.partAgent)
                        Text(verbatim: agent.tileName(tilePath)).font(.subheadline.weight(.semibold)).foregroundStyle(Quiet.text(quiet)).lineLimit(1)
                        if let card { Text(verbatim: card.harness).font(.caption).foregroundStyle(Quiet.secondary(quiet)).lineLimit(1) }
                    }
                    if let card {
                        Label {
                            Text(verbatim: card.word.prefix(1).uppercased() + card.word.dropFirst()).font(.caption.weight(.semibold))
                        } icon: {
                            Image(systemName: AgentTone.symbol(card.glyph))
                        }
                        .foregroundStyle(card.tone.isEmpty ? Quiet.secondary(quiet) : AgentTone.color(card.tone))
                        if !card.line.isEmpty {
                            Text(verbatim: card.line).font(.callout).foregroundStyle(Quiet.text(quiet)).lineLimit(stacked ? 4 : 1).truncationMode(.tail)
                        }
                        if !card.note.isEmpty { Text(verbatim: card.note).font(.caption).foregroundStyle(Quiet.secondary(quiet)) }
                        // its failures under its state, each with its mark (D334): the page's words, from the agent's record
                        if let a = agent.pageAgents[id] {
                            ForEach(AgentNudgeWords.lines(a)) { l in AgentFailureLine(line: l, card: id, quiet: quiet) }
                        }
                    } else {
                        Text("Looking it up…").font(.caption).foregroundStyle(Quiet.secondary(quiet))
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if let card, workspace.tile(tilePath) != nil {
                    Button {
                        workspace.open(.agent(cwd: tilePath, session: id), in: nav)
                        opened()
                    } label: {
                        Text(verbatim: card.button).frame(minWidth: 56, minHeight: buttonHeight)
                            .frame(maxWidth: stacked ? .infinity : nil)
                    }
                    .xbinSecondary()
                    // "Open Note's tile agent" / "Answer Note's tile agent"
                    .accessibilityLabel(Text(verbatim: "\(card.button) \(agent.tileName(tilePath))'s tile agent"))
                    .accessibilityHint(card.waits ? Text("It waits for you. Only you can answer.") : Text(verbatim: ""))
                    .accessibilityIdentifier("agent-session-open:\(id)")
                }
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("agent-session:\(id)")
        .onAppear { agent.watchSession(id) }
        // ended: was it the workspace agent's own doing? (its record says, D321)
        .task(id: row.map { $0.status == "ended" || $0.status == "exited" ? "\($0.status):\($0.endedBy)" : "" } ?? "") {
            guard let row, row.status == "ended" || row.status == "exited", row.endedBy != "restart" else { return }
            await agent.pageAgent(session: id)
        }
        // at rest after a turn — failed, done or ended: its failures and what resolved them (its record says, D334)
        .task(id: row.map { ["error", "idle", "ended", "exited"].contains($0.status) ? "\($0.status):\($0.turn)" : "" } ?? "") {
            guard let row, ["error", "idle", "ended", "exited"].contains(row.status) else { return }
            await agent.pageAgentFresh(session: id)
            // (its backend follows xbind's directory, which this read may be ahead of: once more, a moment later)
            if row.status == "idle", let f = agent.pageAgents[id]?.failures.first, f.resolvedMs == 0, f.turn < row.turn {
                try? await Task.sleep(for: .seconds(2))
                await agent.pageAgentFresh(session: id)
            }
        }
    }
}

/// One failure of a tile agent on its card (D334): when, the error as it
/// was read then, and its mark — **Resolved** with when and how in the ok
/// tone, or **Not resolved** in the bad tone — each an element of its own.
struct AgentFailureLine: View {
    let line: AgentNudgeWords.Line
    let card: String
    var quiet = false

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(verbatim: line.when).font(.caption.monospacedDigit()).foregroundStyle(Quiet.secondary(quiet))
                Text(verbatim: line.error).font(.caption).foregroundStyle(Quiet.text(quiet)).lineLimit(2).truncationMode(.tail)
            }
            HStack(spacing: 6) {
                Label {
                    Text(verbatim: line.mark.word).font(.caption.weight(.semibold))
                } icon: {
                    Image(systemName: AgentTone.symbol(line.mark.resolved ? "check" : "error"))
                }
                .foregroundStyle(AgentTone.color(line.mark.tone))
                .accessibilityIdentifier("agent-session-failure-mark:\(card):\(line.id)")
                if !line.mark.at.isEmpty { Text(verbatim: line.mark.at).font(.caption.monospacedDigit()).foregroundStyle(Quiet.secondary(quiet)) }
                if !line.mark.how.isEmpty { Text(verbatim: line.mark.how).font(.caption).foregroundStyle(Quiet.secondary(quiet)).lineLimit(1) }
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("agent-session-failure:\(card):\(line.id)")
    }
}

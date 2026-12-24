import SwiftUI
import XbinCore
import XbinRenderer

/// The approval that waits in the workspace agent's conversation, docked
/// above the composer where the input is (D302; the agent's view places a
/// `request` with `dock`, rev 2, and marks its card in the transcript
/// `docked`, which is then a quiet line with no button): what waits, as the
/// app words it from xbind's own reading of the id — the card's words, its
/// facts apart — and ONE
/// action, **Review…**, the app's own sheet with its guards (armed Allow,
/// Face ID for what widens). Nothing here approves. **Not now** sets it
/// aside for the conversation (it shrinks to its quiet line; nothing is
/// declined) — the composer under it is usable either way. **Or tell your
/// agent what to do instead…** (the web foot's words, D335) sets it aside
/// too, puts the caret in the message box and tells the agent's view: the
/// message the person sends next takes the place of what waits — the agent
/// withdraws it before that turn. Review… again undoes that. Filed by the
/// turn that is still running (`busy`, D381) it is shown all the same, from
/// the moment it is filed, its Review… waiting under xbin's line why and
/// when — the web foot's words — without "Or tell your agent…" (the message
/// box under it is the way to say something then), and alive by itself
/// when that turn ends, answering only `AgentChoices.armSeconds` later. One
/// an earlier turn filed is never held. Gone once it no longer waits.
struct AgentRequestDock: View {
    let workspace: WorkspaceModel
    let id: String
    let isChangeSet: Bool
    /// How many more the view says wait there (held to xbind's lists below).
    let more: Int
    /// The turn that filed it is still running (the view says so only for
    /// the turn's own filings): shown, its Review… held (D381).
    let busy: Bool
    /// "Or tell your agent what to do instead…" (D335): the caret in the
    /// message box, the view told; nil: no such control (no view to tell).
    var onInstead: (@MainActor () -> Void)?
    /// Review… was tapped: the view hears the approval is shown again.
    var onReview: (@MainActor () -> Void)?
    /// The requests the conversation on screen shows (the agent's tree): two or more tile calls among them that the
    /// docked one belongs to open as ONE approval (D372, AgentGroupSheet).
    var here: (@MainActor () -> Set<String>)?
    @Environment(SceneModel.self) private var scene
    @Environment(\.dynamicTypeSize) private var typeSize
    /// Came alive at the turn's end: Review… answers only once `arming` armed (the 600 ms rule, D381).
    @State private var waking = false
    @State private var arming = AgentArming()

    /// Held: the turn that filed it still runs — and it was never shown alive (D381: never held again once it was).
    private var held: Bool { busy && !workspace.agent.dockRested.contains(id) }

    /// Review… may be pressed: the turn ended, and a moment has passed since it did.
    private var ready: Bool { !held && !workspace.agent.dockHeld.contains(id) && (!waking || arming.armed) }

    var body: some View {
        let agent = workspace.agent
        let grouped = group(agent)
        let card = card(agent).map { c -> DelegationWords.RequestCard in
            guard grouped.count > 1 else { return c }
            var g = c
            g.head = DelegationGroup.Words.heading(grouped.count, tiles: Set(grouped.map(\.tilePath)).count)
            g.what = ""
            return g
        }
        ZStack {
            Color.clear.frame(height: 0) // (always there: the read below runs before there is anything to show)
            if let card, card.waits, card.button.hasPrefix("Review") {
                let others = Self.others(said: more, requests: agent.requests.count, changesets: agent.changesets.count)
                Group {
                    if agent.isSetAside(id) {
                        quiet(card, others: others)
                    } else {
                        expanded(card, others: others)
                    }
                }
                .padding(.horizontal, 12).padding(.vertical, 8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(XbinColor.warnBackground)
                .liveMark(.needs) // D324: it waits for the person — the live mark (D313)
                .overlay(alignment: .top) { Rectangle().fill(XbinColor.border).frame(height: 1).accessibilityHidden(true) }
                .accessibilityElement(children: .contain)
                .accessibilityLabel(Text(verbatim: "Waiting for your approval in this conversation"))
                .accessibilityIdentifier("agent-request-dock:\(id)")
                .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .animation(.snappy, value: agent.isSetAside(id))
        .task(id: id) {
            if isChangeSet { await agent.changeset(id) } else { await agent.request(id) }
        }
        .onAppear { hold() }
        .onChange(of: busy) { hold() }
        .onChange(of: id) { hold() }
        .onDisappear { workspace.agent.heldHere = [] }
    }

    /// What the turn running now filed and the dock holds: Needs you says so on that row (D381). One that was shown held
    /// and is alive now — this view's, or one drawn before it as the node changed — arms from this moment.
    private func hold() {
        let agent = workspace.agent
        agent.heldHere = held ? [id] : []
        if held { agent.dockHeld.insert(id); agent.dockAlive[id] = nil; waking = false; return } // (held: it arms anew when it comes alive)
        agent.dockRested.insert(id) // (shown alive: never held again)
        if agent.dockHeld.remove(id) != nil { agent.dockAlive[id] = Date() }
        // came alive by itself moments ago — in this view, or one drawn before it as the node changed: a moment before it answers
        if let at = agent.dockAlive[id], Date().timeIntervalSince(at) < AgentArming.seconds, !waking { waking = true; arming.arm() }
    }

    /// The view's count of the others that wait, never more than xbind's own
    /// lists of what waits for the person hold besides this one (S2: only
    /// xbind's reading is shown).
    static func others(said: Int, requests: Int, changesets: Int) -> Int {
        max(0, min(said, requests + changesets - 1))
    }

    /// While the turn runs, or once set aside: one line — what waits, and Review….
    private func quiet(_ card: DelegationWords.RequestCard, others: Int) -> some View {
        HStack(spacing: 10) {
            glyph(card)
            VStack(alignment: .leading, spacing: 1) {
                Text(verbatim: card.head).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.warn)
                Text(verbatim: card.what.isEmpty ? card.head : card.what).font(.footnote)
                    .lineLimit(typeSize.isAccessibilitySize ? 3 : 1).truncationMode(.tail)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .combine)
            moreChip(others)
            reviewButton(card, prominent: false)
        }
    }

    /// The approval in the input's place: what waits, when it was asked,
    /// Review… — and Not now, which sets it aside; under them, "Or tell your
    /// agent what to do instead…" (D335).
    private func expanded(_ card: DelegationWords.RequestCard, others: Int) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                glyph(card)
                Text(verbatim: "\(card.head) in this conversation").font(.subheadline.weight(.semibold))
                    .frame(maxWidth: .infinity, alignment: .leading)
                moreChip(others)
            }
            if !card.what.isEmpty { Text(verbatim: card.what).font(.callout) }
            if held { heldLine }
            // when it was asked and when it expires, each its own (no "·" in new UI): apart on one row, one under the
            // other where they don't fit
            if !card.facts.isEmpty {
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 12) {
                        ForEach(Array(card.facts.enumerated()), id: \.offset) { i, f in
                            if i > 0 { Spacer(minLength: 0) }
                            Text(verbatim: f).fixedSize()
                        }
                    }
                    VStack(alignment: .leading, spacing: 2) {
                        ForEach(Array(card.facts.enumerated()), id: \.offset) { _, f in Text(verbatim: f) }
                    }
                }
                .font(.caption.monospacedDigit()).foregroundStyle(XbinColor.muted)
            }
            // Review… can't be pressed while xbind is out of reach: why, beside it (as the transcript's card says it)
            if workspace.agent.unreachable {
                Text("Approvals need a connection.").font(.caption).foregroundStyle(XbinColor.muted)
            }
            let buttons = Group {
                Button {
                    workspace.agent.setAside(id)
                } label: {
                    Text("Not now").font(.subheadline).frame(minHeight: 36)
                }
                .buttonStyle(.plain)
                .foregroundStyle(XbinColor.muted)
                .accessibilityLabel(Text("Not now, decide later"))
                .accessibilityHint(Text("Nothing is declined. It stays waiting, in a line above the message box."))
                .accessibilityIdentifier("agent-dock-later:\(id)")
                reviewButton(card, prominent: true)
            }
            if typeSize.isAccessibilitySize {
                VStack(alignment: .trailing, spacing: 8) { buttons }.frame(maxWidth: .infinity, alignment: .trailing)
            } else {
                HStack(spacing: 12) {
                    Spacer(minLength: 0)
                    buttons
                }
            }
            if let onInstead, !held { // (held: the message box under it is the way to say something, D381)
                // what the person does instead of deciding now (D335), the web foot's words — drawn as a quiet line of
                // text, not as a box: here the message box stays under the dock (D302), and a second field-like box
                // above it would read as two places to type
                Button {
                    workspace.agent.setAside(id)
                    onInstead()
                } label: {
                    Text(verbatim: AgentBridge.insteadLabel).font(.subheadline).foregroundStyle(XbinColor.accent)
                        .frame(maxWidth: .infinity, minHeight: 36, alignment: .leading)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityHint(Text("Nothing is declined now. The message you send next takes its place: your agent withdraws it."))
                .accessibilityIdentifier("agent-dock-instead:\(id)")
            }
        }
    }

    /// While the turn runs (D381): why Review… waits, and when — the web foot's line — then, smaller, that the agent may
    /// still change it. A line of its own, read with the button it explains.
    private var heldLine: some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(verbatim: AgentBridge.holdLine).font(.footnote.weight(.semibold))
            Text(verbatim: AgentBridge.holdSub).font(.caption).foregroundStyle(XbinColor.muted)
        }
        .fixedSize(horizontal: false, vertical: true)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("agent-dock-held:\(id)")
    }

    private func glyph(_ card: DelegationWords.RequestCard) -> some View {
        Image(systemName: AgentTone.symbol(card.glyph)).foregroundStyle(AgentTone.color(card.tone))
            .font(.subheadline.weight(.semibold)).accessibilityHidden(true)
    }

    @ViewBuilder private func moreChip(_ others: Int) -> some View {
        if others > 0 {
            Text(verbatim: "\(others) more")
                .font(.caption.monospacedDigit()).foregroundStyle(XbinColor.muted)
                .padding(.horizontal, 6).padding(.vertical, 2)
                .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
                .fixedSize()
                .accessibilityLabel(Text(verbatim: others == 1 ? "1 more waits in this conversation" : "\(others) more wait in this conversation"))
        }
    }

    /// Review…: the app's own sheet (as the transcript card's), never a decision.
    @ViewBuilder private func reviewButton(_ card: DelegationWords.RequestCard, prominent: Bool) -> some View {
        let button = Button {
            AgentKeyboard.dismiss()
            onReview?() // (shown again: a message written meanwhile no longer takes its place, D335)
            let g = group(workspace.agent)
            if g.count > 1 {
                workspace.agent.groupHere = here
                scene.review(.group(g.map(\.id)))
            } else {
                scene.review(isChangeSet ? .changeset(id) : .request(id))
            }
        } label: {
            Text(verbatim: card.button).font(.subheadline.weight(.semibold)).frame(minHeight: prominent ? 36 : 30)
        }
        Group {
            if prominent { button.xbinPrimary() } else { button.xbinSecondary() }
        }
        .fixedSize()
        .disabled(workspace.agent.unreachable || !ready) // (while the turn runs, and a moment after: D381 — the label stays)
        .accessibilityLabel(Text(verbatim: "Review: \(card.what.isEmpty ? card.head : card.what)"))
        .accessibilityHint(workspace.agent.unreachable ? Text("Approvals need a connection.")
            : held ? Text(verbatim: "\(AgentBridge.holdLine). \(AgentBridge.holdSub)") : Text(verbatim: ""))
        .accessibilityIdentifier("agent-dock-review:\(id)")
    }

    /// The group the docked request belongs to (empty: it is its own sheet).
    private func group(_ agent: WorkspaceAgentModel) -> [DelegateRequest] {
        guard !isChangeSet, let here = here?() else { return [] }
        let g = DelegationGroup.group(agent.requests.filter { here.contains($0.id) })
        return g.contains { $0.id == id } ? g : []
    }

    private func card(_ agent: WorkspaceAgentModel) -> DelegationWords.RequestCard? {
        if isChangeSet { return agent.knownSets[id].map { DelegationWords.changeSetCard($0) } }
        return agent.known[id].map { DelegationWords.requestCard($0) }
    }
}

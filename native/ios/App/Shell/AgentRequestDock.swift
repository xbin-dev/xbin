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
/// declined) — the composer under it is usable either way. Quiet too while
/// the agent's turn runs. Gone once it no longer waits.
struct AgentRequestDock: View {
    let workspace: WorkspaceModel
    let id: String
    let isChangeSet: Bool
    /// How many more the view says wait there (held to xbind's lists below).
    let more: Int
    /// The agent's turn runs: the quiet line.
    let busy: Bool
    @Environment(SceneModel.self) private var scene
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let agent = workspace.agent
        let card = card(agent)
        ZStack {
            Color.clear.frame(height: 0) // (always there: the read below runs before there is anything to show)
            if let card, card.waits, card.button.hasPrefix("Review") {
                let others = Self.others(said: more, requests: agent.requests.count, changesets: agent.changesets.count)
                Group {
                    if busy || agent.isSetAside(id) {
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
        .animation(.snappy, value: busy || agent.isSetAside(id))
        .task(id: id) {
            if isChangeSet { await agent.changeset(id) } else { await agent.request(id) }
        }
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
    /// Review… — and Not now, which sets it aside.
    private func expanded(_ card: DelegationWords.RequestCard, others: Int) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                glyph(card)
                Text(verbatim: "\(card.head) in this conversation").font(.subheadline.weight(.semibold))
                    .frame(maxWidth: .infinity, alignment: .leading)
                moreChip(others)
            }
            if !card.what.isEmpty { Text(verbatim: card.what).font(.callout) }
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
            let buttons = Group {
                Button {
                    workspace.agent.setAside(id)
                } label: {
                    Text("Not now").font(.subheadline).frame(minHeight: 36)
                }
                .buttonStyle(.plain)
                .foregroundStyle(XbinColor.muted)
                .accessibilityLabel(Text("Not now — decide later"))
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
        }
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
            scene.review(isChangeSet ? .changeset(id) : .request(id))
        } label: {
            Text(verbatim: card.button).font(.subheadline.weight(.semibold)).frame(minHeight: prominent ? 36 : 30)
        }
        Group {
            if prominent { button.xbinPrimary() } else { button.xbinSecondary() }
        }
        .fixedSize()
        .disabled(workspace.agent.unreachable)
        .accessibilityLabel(Text(verbatim: "Review: \(card.what.isEmpty ? card.head : card.what)"))
        .accessibilityIdentifier("agent-dock-review:\(id)")
    }

    private func card(_ agent: WorkspaceAgentModel) -> DelegationWords.RequestCard? {
        if isChangeSet { return agent.knownSets[id].map { DelegationWords.changeSetCard($0) } }
        return agent.known[id].map { DelegationWords.requestCard($0) }
    }
}

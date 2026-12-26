#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// What stands over a screen's end (D425, D426): a `dock` — what waits for the
// person — and a composer's box. The rows run on under both.

/// The room a screen has for its dock (``DockRoom``), as measured.
struct DockSpace: Equatable {
    var full: CGFloat = 0
    var free: CGFloat = 0
    var composer: CGFloat = 0
    /// The screen ends at the phone's own foot: the room of the home indicator is under it.
    var foot = false

    var fit: DockRoom.Fit {
        guard full > 0 else { return .open(400) } // (not measured yet)
        return DockRoom.fit(full: Double(full), free: Double(free), composer: Double(composer))
    }
}

private struct DockSpaceKey: EnvironmentKey {
    static let defaultValue = DockSpace()
}

private struct InDockKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    var xbinDockSpace: DockSpace {
        get { self[DockSpaceKey.self] }
        set { self[DockSpaceKey.self] = newValue }
    }

    /// In a dock: the dock is the card, so what stands in it draws no frame of its own.
    var xbinInDock: Bool {
        get { self[InDockKey.self] }
        set { self[InDockKey.self] = newValue }
    }
}

/// A screen's docked children, over its end or on the bar's material.
struct DockedStack: View {
    let layout: ScreenLayout
    /// A tab's bottom toolbar, which is the screen's own to draw (``TabBottomBar``).
    let foot: [XbinNode]
    let screen: DockSpace
    @State private var composer: CGFloat = 0

    var body: some View {
        let space = DockSpace(full: screen.full, free: screen.free, composer: composer > 0 ? composer + 16 : 8)
        let docked = space.fit == .away ? layout.docked.filter { $0.type != "dock" } : layout.docked
        VStack(spacing: 0) {
            ForEach(docked) { n in
                VStack(spacing: 0) {
                    // the gap between two of them is the screen's own: a slice of a row passing under it would be read
                    if layout.floats, n !== docked.first { Rectangle().fill(XbinColor.background).frame(height: 8) }
                    NodeView(node: n)
                        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { if n.type == "composer" { composer = $0 } }
                }
                .padding(.horizontal, layout.floats && (ScreenLayout.floats(n) || n.type == "request") ? 16 : 0)
                .zIndex(n.type == "composer" ? 1 : 0)
                .transition(n.type == "dock" ? .offset(y: 24).combined(with: .opacity) : .identity) // (not its whole height: that went by under the box)
            }
            if !foot.isEmpty { TabBottomBar(items: foot).padding(.top, layout.floats ? 8 : 0) }
        }
        // (over the keyboard or the tabs a little room; over the phone's foot there is some)
        .padding(.bottom, layout.docked.last.map(ScreenLayout.floats) == true ? screen.foot ? 0 : 8 : 0)
        .background(alignment: .bottom) { if layout.floats, layout.docked.last?.type == "composer" { under } }
        .environment(\.xbinPlacement, .dock)
        .environment(\.xbinDockSpace, space)
    }

    /// Under the box and beside it the screen's own colour, from the middle of the box down: rows that went on
    /// below it were read there, in a strip a line high.
    private var under: some View {
        VStack(spacing: 0) {
            LinearGradient(colors: [XbinColor.background.opacity(0), XbinColor.background], startPoint: .top, endPoint: .bottom)
                .frame(height: composer / 2)
            XbinColor.background.frame(height: composer / 2 + (screen.foot ? 0 : 8))
        }
        .ignoresSafeArea(edges: .bottom)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

/// `dock`: a plate over the composer, a rule along its top in its tone. As
/// tall as what it holds, up to ``DockRoom``; past that it scrolls, and what
/// one answers with stays at its foot.
struct DockNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinDockSpace) private var space
    @State private var feedback: [String: String] = [:]
    @AccessibilityFocusState private var read: Bool
    @Environment(\.accessibilityVoiceOverEnabled) private var spoken

    var body: some View {
        let words = DockWords(node)
        let tone = node.props.tone()
        VStack(spacing: 0) {
            Rectangle().fill(tone.map(XbinColor.tone) ?? .clear).frame(height: tone == nil ? 0.5 : 2)
                .accessibilityElement()
                .accessibilityLabel(Text(verbatim: words.spoken))
                .accessibilityAddTraits(.isHeader)
                .accessibilityFocused($read)
                .accessibilityIdentifier("dock")
            if case .open(let most) = space.fit {
                AtMost(height: CGFloat(most)) { content }
            } else {
                folded(words)
            }
        }
        .background(XbinColor.surface, in: .xbinPlate)
        .overlay(alignment: .top) { edge(tone != nil) }
        .clipShape(.xbinPlate)
        .environment(\.xbinInDock, true)
        // VoiceOver goes to what waits, as it comes and when the next one takes its place (after its way up)
        .task(id: words.asks) {
            guard spoken else { return }
            try? await Task.sleep(for: .milliseconds(400))
            if !Task.isCancelled { read = true }
        }
    }

    /// The plate's edge; along the top the tone's rule is it.
    private func edge(_ toned: Bool) -> some View {
        RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1).padding(.top, toned ? 2 : 0)
            .allowsHitTesting(false)
    }

    /// A phone on its side with the keyboard up: what waits, in a line; a tap puts the keyboard away.
    private func folded(_ words: DockWords) -> some View {
        Button { XbinKeyboard.hide() } label: {
            HStack(spacing: 8) {
                Text(verbatim: words.line).font(.subheadline.weight(.semibold)).foregroundStyle(XbinColor.text).lineLimit(1)
                Spacer(minLength: 8)
                Image(systemName: "chevron.up").font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
            }
            .padding(.horizontal, 14)
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder private var content: some View {
        let asks = DockWords.answered(node)
        let above = node.children.filter { $0 !== asks }
        if let asks, asks.type == "question" {
            QuestionNodeView(node: asks, above: above.isEmpty ? nil : AnyView(VStack(spacing: 0) { ForEach(above) { child($0, first: $0 === above.first) }; Divider() }))
        } else {
            VStack(spacing: 0) {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(above) { child($0, first: $0 === above.first) }
                        if let asks {
                            if !above.isEmpty { Divider() }
                            ApprovalWords(approval: ChatApproval(id: asks.key, props: asks.props))
                                .padding(.horizontal, 14).padding(.top, 12).padding(.bottom, 10)
                        }
                    }
                }
                .modifier(DockScroll())
                if let asks {
                    let approval = ChatApproval(id: asks.key, props: asks.props)
                    let key = asks.key + "\n" + approval.title + "\n" + (approval.code ?? "") // (the next one asked in its place starts empty)
                    ApprovalAnswers(approval: approval, feedback: mainBinding(get: { feedback[key] ?? "" }, set: { feedback[key] = $0 })) { id, why in
                        cx?.emit(asks, "choose", ["id": .string(id), "feedback": .string(why)])
                    }
                    .padding(.horizontal, 14).padding(.bottom, 14)
                }
            }
        }
    }

    @ViewBuilder private func child(_ n: XbinNode, first: Bool) -> some View {
        if !first { Divider() }
        switch n.type {
        case "text", "button", "steps", "row":
            NodeView(node: n).padding(.horizontal, 14).padding(.vertical, n.type == "row" ? 0 : 10)
                .frame(maxWidth: .infinity, alignment: .leading)
        default:
            NodeView(node: n)
        }
    }
}

/// What scrolls in a dock fades out over what stands at its foot.
struct DockScroll: ViewModifier {
    func body(content: Content) -> some View {
        content
            .scrollBounceBehavior(.basedOnSize)
            .overlay(alignment: .bottom) {
                LinearGradient(colors: [XbinColor.surface.opacity(0), XbinColor.surface], startPoint: .top, endPoint: .bottom)
                    .frame(height: 10)
                    .allowsHitTesting(false)
            }
    }
}

/// As tall as its content wants, up to `height`.
struct AtMost: Layout {
    var height: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let s = subviews.first?.sizeThatFits(ProposedViewSize(width: proposal.width, height: nil)) ?? .zero
        return CGSize(width: proposal.width ?? s.width, height: min(s.height, height))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for v in subviews { v.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size)) }
    }
}
#endif

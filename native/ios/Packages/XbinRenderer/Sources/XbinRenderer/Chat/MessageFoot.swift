#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// The line under a message (`message` rev 5, `actions menu="foot"`, D425):
/// its quiet word (how long the answer took), then the first buttons of its
/// menu as quiet glyphs. The long press has them all. A copy says "Copied"
/// where it was tapped.
struct MessageFoot: View {
    let meta: String?
    let glyphs: [XbinNode]
    var muted = false
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        Group {
            if typeSize.isAccessibilitySize { // the glyphs need the line
                VStack(alignment: .leading, spacing: 2) { words; buttons }
            } else {
                HStack(spacing: 0) { words; buttons }
            }
        }
        .dynamicTypeSize(...DynamicTypeSize.accessibility2)
    }

    @ViewBuilder
    private var words: some View {
        if let meta {
            Text(verbatim: meta)
                .font(.footnote)
                .monospacedDigit()
                .foregroundStyle(XbinColor.subtle)
                .lineLimit(1)
                .padding(.trailing, 8)
                .accessibilityIdentifier("message-meta")
        }
    }

    @ViewBuilder
    private var buttons: some View {
        if !glyphs.isEmpty {
            HStack(spacing: 0) { ForEach(glyphs) { FootGlyph(node: $0) } }
                // the first glyph's ink stands where the words above begin
                .padding(.leading, meta == nil || typeSize.isAccessibilitySize ? -FootGlyph.inkInset : 0)
        }
    }
}

/// One button of a message as a glyph: 32 points high to the eye, 44 to a finger.
private struct FootGlyph: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinConfirm) private var confirm
    @State private var copiedAt: Date?
    @State private var running = false
    @ScaledMetric(relativeTo: .footnote) private var width: CGFloat = 40
    @ScaledMetric(relativeTo: .footnote) private var height: CGFloat = 32

    static let inkInset: CGFloat = 12

    var body: some View {
        let p = node.props
        let done = copiedAt != nil
        let off = p.bool("disabled") || p.bool("busy") || running
        Button {
            ButtonPress.press(node, cx: cx, confirm: confirm, copied: said, running: { running = $0 })
        } label: {
            HStack(spacing: 4) {
                if p.bool("busy") || running {
                    ProgressView().controlSize(.mini)
                } else {
                    Image(systemName: done ? XbinIcons.UI.checkmark : XbinIcons.symbol(p.string("icon")) ?? "doc.on.doc")
                        .font(.footnote.weight(.medium))
                        .contentTransition(.symbolEffect(.replace))
                }
                if done { Text(CopyWords.done).font(.footnote) }
            }
            .foregroundStyle(done ? XbinColor.ok : p.string("role") == "destructive" ? XbinColor.toneText(.danger) : XbinColor.muted)
            .padding(.horizontal, done ? 8 : 0)
            .frame(minWidth: width, minHeight: height)
            .contentShape(Rectangle().inset(by: -6))
        }
        .buttonStyle(.plain)
        .disabled(off)
        .animation(.snappy(duration: 0.2), value: done)
        .hoverEffect(.highlight)
        .accessibilityLabel(Text(verbatim: done ? CopyWords.done : p.nonEmpty("spoken") ?? p.string("label") ?? ""))
        .accessibilityIdentifier("message-glyph")
    }

    private func said() {
        let at = Date()
        copiedAt = at
        cx?.services.haptic?(.success)
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(CopyWords.doneSeconds))
            if copiedAt == at { copiedAt = nil }
        }
    }
}

/// On an iPad with a pointer, a message whose menu is a long press shows its
/// glyphs while the pointer is on it, over its top edge: nothing moves.
struct PointerGlyphs: ViewModifier {
    let menu: XbinNode?
    @State private var over = false

    func body(content: Content) -> some View {
        if let menu {
            content
                .overlay(alignment: .topTrailing) {
                    if over {
                        HStack(spacing: 0) { ForEach(StepsRules.glyphs(menu)) { FootGlyph(node: $0) } }
                            .glassEffect(.regular.interactive(), in: Capsule())
                            .offset(y: -18)
                            .transition(.opacity)
                    }
                }
                .onHover { inside in withAnimation(.easeOut(duration: 0.12)) { over = inside } }
        } else {
            content
        }
    }
}

/// A tile's own way back to the end of its transcript (`transcript` rev 5
/// `latest`): the reader is away from it, or it isn't loaded.
struct TranscriptLatest {
    let count: Int
    let action: @MainActor @Sendable () -> Void

    @MainActor
    init?(_ node: XbinNode, _ cx: XbinRenderContext?) {
        guard let latest = node.props.object("latest"), !node.children.isEmpty else { return nil }
        count = max(0, latest["count"]?.doubleValue.map { $0.isFinite ? Int($0.rounded()) : 0 } ?? 0)
        let tell = cx?.action(node, "latest")
        action = { tell?() }
    }
}

/// The round button back to a transcript's end, in the system's glass over
/// its trailing corner, where the fewest words are; how many came since
/// stands on its edge.
struct LatestButton: View {
    let count: Int
    let action: @MainActor () -> Void
    static let side: CGFloat = 44

    var body: some View {
        Button(action: action) {
            Image(systemName: "arrow.down")
                .font(.body.weight(.semibold))
                .foregroundStyle(XbinColor.text)
                .frame(width: Self.side, height: Self.side)
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .glassEffect(.regular.interactive(), in: Circle())
        .overlay(alignment: .top) {
            if count > 0 {
                Text(verbatim: count > 99 ? "99+" : String(count))
                    .font(.caption2.weight(.bold))
                    .monospacedDigit()
                    .foregroundStyle(XbinColor.onTint)
                    .contentTransition(.numericText())
                    .padding(.horizontal, 5)
                    .frame(minWidth: 18, minHeight: 18)
                    .background(XbinColor.tint, in: Capsule())
                    .offset(y: -8)
                    .allowsHitTesting(false)
                    .accessibilityHidden(true)
            }
        }
        .animation(.snappy, value: count)
        .dynamicTypeSize(...DynamicTypeSize.xxLarge)
        .padding(.trailing, 12)
        .padding(.bottom, 10)
        .transition(.scale(scale: 0.8).combined(with: .opacity))
        // (in the words the wide button had)
        .accessibilityLabel(Text(verbatim: count > 0 ? "\(count) new, jump to latest" : "Jump to latest"))
        .accessibilityIdentifier("transcript-jump")
    }
}
#endif

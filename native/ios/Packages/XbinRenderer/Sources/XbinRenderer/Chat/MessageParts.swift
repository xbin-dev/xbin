#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

// A chat between people (message rev 4, D419): what a message has besides its
// words. Each part is drawn only where the tile gives it or listens for it:
// the app's own agent screen and a tile of before look as they did. The rules
// are XbinRendererModel's (ChatPeople.swift).

/// What a message does and shows besides its words (``MessageView/with(_:)``).
/// Everything absent: a message as before rev 4.
public struct MessageExtras {
    /// The sender's picture beside the bubble, or its place (``ChatRuns``).
    public var beside: ChatRuns.Beside = .none
    public var onQuote: (@MainActor () -> Void)?
    public var onReact: (@MainActor (String) -> Void)?
    public var onRetry: (@MainActor () -> Void)?
    /// A swipe to the right, and Reply first in its menu.
    public var onReply: (@MainActor () -> Void)?
    /// What a tap on the file at a place of ``ChatMessage/files`` does; nil,
    /// or nil for that file: a picture opens in the preview, another file
    /// doesn't open.
    public var tapOnFile: (@MainActor (Int) -> (@MainActor () -> Void)?)?
    /// A long press on the bubble opens a menu: `emojis` in a row, Reply,
    /// `items`, Select text.
    public var press = false
    public var emojis: [String] = []
    /// The tile's own items.
    public var items: AnyView?
    /// The same for VoiceOver, as actions of the message.
    public var actions: AnyView?
    public var haptic: (@MainActor (XbinHaptic) -> Void)?

    public init() {}
}

/// The size and the gap of a sender's picture.
enum MessageAvatarMetrics {
    static let side: CGFloat = 28
    static let gap: CGFloat = 8
}

/// Whom a message is from: a round picture, else initials on their tint.
struct MessageAvatar: View {
    let person: ChatPerson
    /// The name stands over the bubble: it isn't read twice.
    let named: Bool
    @Environment(\.xbinImages) private var images
    @State private var loaded: XbinImages.Loaded?

    var body: some View {
        let side = MessageAvatarMetrics.side
        let tone = person.tone ?? .accent
        let letters = XbinKit.initials(person.name)
        ZStack {
            XbinColor.toneBackground(tone)
            if let image = loaded?.image {
                Image(uiImage: image).resizable().scaledToFill()
            } else if !letters.isEmpty {
                Text(verbatim: letters).font(.system(size: 12, weight: .semibold)).foregroundStyle(XbinColor.toneText(tone))
            } else {
                Image(systemName: "person").font(.system(size: 14)).foregroundStyle(XbinColor.toneText(tone))
            }
        }
        .frame(width: side, height: side)
        .clipShape(Circle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: person.name))
        .accessibilityHidden(named || person.name.isEmpty)
        .task(id: person.src ?? "") {
            guard let src = person.src else { loaded = nil; return }
            loaded = await XbinImages.load(src, with: images)
        }
    }
}

/// What a message answers: a line at the leading edge, who said it and one
/// line of it, over the message's own words.
struct MessageQuoteView: View {
    let quote: ChatQuote
    let onTap: (@MainActor () -> Void)?

    var body: some View {
        let face = VStack(alignment: .leading, spacing: 1) {
            if !quote.sender.isEmpty { Text(verbatim: quote.sender).fontWeight(.semibold).foregroundStyle(XbinColor.accentText) }
            if !quote.text.isEmpty { Text(verbatim: quote.text).foregroundStyle(XbinColor.muted) }
        }
        .font(.footnote)
        .lineLimit(1)
        .truncationMode(.tail)
        .padding(.leading, 10)
        .padding(.vertical, 1)
        .overlay(alignment: .leading) { Rectangle().fill(XbinColor.accentText).frame(width: 2) }
        .contentShape(Rectangle().inset(by: -6))
        if let onTap {
            Button(action: onTap) { face }
                .buttonStyle(.plain)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: quote.spoken))
                .accessibilityAddTraits(.isButton)
                .accessibilityAction { onTap() }
                .accessibilityIdentifier("message-quote")
        } else {
            face
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: quote.spoken))
        }
    }
}

/// The reactions under a bubble: a chip each, the person's own outlined and
/// its count bold.
struct MessageReactions: View {
    let reactions: [ChatReaction]
    let onReact: (@MainActor (String) -> Void)?

    var body: some View {
        FlowLayout(spacing: 6, hug: true) {
            ForEach(reactions) { r in
                if let onReact {
                    Button { onReact(r.emoji) } label: { chip(r) }
                        .buttonStyle(.plain)
                        .modifier(Spoken(reaction: r))
                } else {
                    chip(r).modifier(Spoken(reaction: r))
                }
            }
        }
    }

    private func chip(_ r: ChatReaction) -> some View {
        HStack(spacing: 4) {
            Text(verbatim: r.emoji)
            if r.count > 1 {
                Text(verbatim: String(r.count)).monospacedDigit().fontWeight(r.mine ? .bold : .regular)
                    .foregroundStyle(r.mine ? XbinColor.accentText : XbinColor.muted)
            }
        }
        .font(.footnote)
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .background(r.mine ? XbinColor.toneBackground(.accent) : XbinColor.fill, in: .xbinPlate)
        .overlay { if r.mine { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.accentText, lineWidth: 1.5) } }
        .contentShape(Rectangle().inset(by: -8)) // (44 points to a finger, 28 to the eye)
    }

    private struct Spoken: ViewModifier {
        let reaction: ChatReaction

        func body(content: Content) -> some View {
            content
                .accessibilityElement(children: .combine)
                .accessibilityLabel(Text(verbatim: reaction.spoken))
                .accessibilityAddTraits(reaction.mine ? .isSelected : [])
                .accessibilityIdentifier("message-reaction")
        }
    }
}

/// What became of the person's own message: a quiet word under it. One that
/// failed says so in danger, with a glyph and Try again.
struct MessageStatusView: View {
    let status: ChatDelivery
    let onRetry: (@MainActor () -> Void)?

    var body: some View {
        if status == .failed {
            HStack(spacing: 10) {
                Label(status.word, systemImage: "exclamationmark.circle.fill")
                    .foregroundStyle(XbinColor.toneText(.danger))
                if let onRetry {
                    Button(action: onRetry) {
                        Text("Try again").fontWeight(.semibold).foregroundStyle(XbinColor.accentText)
                            .contentShape(Rectangle().inset(by: -12))
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("message-retry")
                }
            }
            .font(.caption)
        } else {
            Text(verbatim: status.word).font(.caption).foregroundStyle(XbinColor.muted)
                .accessibilityIdentifier("message-status")
        }
    }
}

// MARK: - The long press

/// A long press on the bubble opens the message's menu, as in Messages: the
/// reactions in a row, Reply, the tile's items, and Select text — a long
/// press on the words opens the menu, so that is the way to a part of them.
struct MessagePress: ViewModifier {
    let message: ChatMessage
    let extras: MessageExtras
    @State private var selecting = false

    func body(content: Content) -> some View {
        if extras.press {
            content
                .contentShape(.contextMenuPreview, RoundedRectangle.xbinPlate)
                .contextMenu { items }
                .sheet(isPresented: $selecting) { SelectWordsSheet(message: message) }
        } else {
            content
        }
    }

    @ViewBuilder
    private var items: some View {
        if !extras.emojis.isEmpty, let react = extras.onReact {
            ControlGroup {
                ForEach(extras.emojis, id: \.self) { e in
                    Button { react(e) } label: {
                        Label { Text(verbatim: e) } icon: { if let glyph = EmojiGlyph.image(e) { Image(uiImage: glyph) } }
                    }
                }
            }
            .controlGroupStyle(.palette)
            .menuActionDismissBehavior(.enabled) // (a palette's buttons leave the menu open by themselves)
        }
        if let reply = extras.onReply { ReplyItem(reply: reply) }
        if let items = extras.items { items }
        if !message.words.isEmpty {
            Divider()
            Button("Select text", systemImage: "selection.pin.in.out") { selecting = true }
        }
    }
}

/// Reply, first in a message's menu.
struct ReplyItem: View {
    let reply: @MainActor () -> Void

    var body: some View {
        Button("Reply", systemImage: XbinIcons.symbol("reply") ?? "arrowshape.turn.up.left") { reply() }
    }
}

/// An emoji as a picture in its own colours: a menu's row draws a button's
/// picture, and tints one that is a template.
@MainActor
enum EmojiGlyph {
    private static let cache = NSCache<NSString, UIImage>()

    static func image(_ emoji: String) -> UIImage? {
        if let hit = cache.object(forKey: emoji as NSString) { return hit }
        let renderer = ImageRenderer(content: Text(verbatim: emoji).font(.system(size: 26)))
        renderer.scale = 3
        guard let drawn = renderer.uiImage?.withRenderingMode(.alwaysOriginal) else { return nil }
        cache.setObject(drawn, forKey: emoji as NSString)
        return drawn
    }
}

/// VoiceOver has what a press and a swipe do as actions of the message.
struct MessageSpokenActions: ViewModifier {
    let extras: MessageExtras

    func body(content: Content) -> some View {
        if extras.press || extras.onReply != nil {
            content.accessibilityActions {
                if let reply = extras.onReply { Button("Reply") { reply() } }
                if let react = extras.onReact {
                    ForEach(extras.emojis, id: \.self) { e in Button { react(e) } label: { Text(verbatim: "React \(e)") } }
                }
                if extras.press, let actions = extras.actions { actions }
            }
        } else {
            content
        }
    }
}

/// Select text: the message's words, any part of them to select and copy.
struct SelectWordsSheet: View {
    let message: ChatMessage
    @Environment(\.xbin) private var cx
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        // the tile's own items for selected words (`selectionMenu`) are here too: one chosen, the sheet has done its work
        let offers = cx?.model.node(message.id).map { !SelectionMenu.items($0.props).isEmpty } ?? false
        NavigationStack {
            Group {
                if offers {
                    ScrollView {
                        MessageWords(message: message, onLink: nil, chosen: { dismiss() }).padding(16)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                } else {
                    SelectableWords(words: message.words)
                }
            }
                .accessibilityIdentifier("message-words")
                .background(XbinColor.background)
                .navigationTitle("Select text")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
                }
        }
        .presentationDetents([.medium, .large])
    }
}

/// Words in a text view of the system's: a press selects one, the handles as much as wanted.
private struct SelectableWords: UIViewRepresentable {
    let words: String

    func makeUIView(context: Context) -> UITextView {
        let v = UITextView(frame: .zero, textContainer: nil)
        v.isEditable = false
        v.backgroundColor = .clear
        v.textColor = .label
        v.tintColor = XbinColor.uiTint
        v.font = .preferredFont(forTextStyle: .body)
        v.adjustsFontForContentSizeCategory = true
        v.textContainerInset = UIEdgeInsets(top: 12, left: 12, bottom: 24, right: 12)
        return v
    }

    func updateUIView(_ v: UITextView, context: Context) {
        if v.text != words { v.text = words }
    }
}

// MARK: - The swipe

/// A message pulled to the right is answered: the arrow comes in beside it,
/// the app's haptic at the point of no return, and letting go past it
/// replies. ``ReplyPan`` keeps it off the transcript's scrolling, the swipe
/// back and what scrolls sideways inside the message.
struct MessageReplySwipe: ViewModifier {
    let onReply: (@MainActor () -> Void)?
    let haptic: (@MainActor (XbinHaptic) -> Void)?
    @State private var swipe = ReplySwipe()

    func body(content: Content) -> some View {
        if let onReply {
            content
                .offset(x: swipe.offset)
                .overlay(alignment: .leading) { if swipe.offset > 0 { arrow } }
                .contentShape(Rectangle())
                .gesture(ReplyPan { x in
                    if swipe.moved(Double(x)) { haptic?(.medium) }
                } onEnd: { cancelled in
                    var s = swipe
                    let reply = s.ended(cancelled: cancelled)
                    withAnimation(.snappy(duration: 0.25)) { swipe = s }
                    if reply { onReply() }
                })
        } else {
            content
        }
    }

    private var arrow: some View {
        Image(systemName: XbinIcons.symbol("reply") ?? "arrowshape.turn.up.left")
            .font(.subheadline.weight(.semibold))
            .foregroundStyle(swipe.armed ? XbinColor.onAccent : XbinColor.muted)
            .frame(width: 32, height: 32)
            .background(swipe.armed ? XbinColor.accent : XbinColor.fill, in: Circle())
            .scaleEffect(0.6 + 0.4 * swipe.progress)
            .opacity(swipe.progress)
            .offset(x: swipe.offset - 40)
            .accessibilityHidden(true)
    }
}

/// The pan of a swipe to reply. It begins only clearly to the right
/// (``ReplySwipe/begins(vx:vy:)``) and waits for a swipe from the screen's
/// edge; the system's swipe back from anywhere in the content waits for it.
/// On something of the message that scrolls sideways itself (a wide code
/// block, a table) it never replies: where that was scrolled, it runs beside
/// its scrolling only to keep the swipe back away.
private struct ReplyPan: UIGestureRecognizerRepresentable {
    let onMove: @MainActor (CGFloat) -> Void
    let onEnd: @MainActor (_ cancelled: Bool) -> Void

    init(onMove: @escaping @MainActor (CGFloat) -> Void, onEnd: @escaping @MainActor (Bool) -> Void) {
        self.onMove = onMove
        self.onEnd = onEnd
    }

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Rules { Rules() }

    func makeUIGestureRecognizer(context: Context) -> UIPanGestureRecognizer {
        let g = UIPanGestureRecognizer(target: nil, action: nil)
        g.maximumNumberOfTouches = 1
        g.delegate = context.coordinator
        return g
    }

    func handleUIGestureRecognizerAction(_ g: UIPanGestureRecognizer, context: Context) {
        guard context.coordinator.sideways == nil else { return }
        switch g.state {
        case .began, .changed: onMove(g.translation(in: g.view).x)
        case .ended: onEnd(false)
        case .cancelled, .failed: onEnd(true)
        default: break
        }
    }

    final class Rules: NSObject, UIGestureRecognizerDelegate {
        /// What scrolls sideways under the finger, when it isn't at its start.
        private(set) weak var sideways: UIScrollView?

        func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
            guard let pan = g as? UIPanGestureRecognizer else { return false }
            let v = pan.velocity(in: pan.view)
            return ReplySwipe.begins(vx: Double(v.x), vy: Double(v.y))
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
            sideways = nil
            var v = touch.view
            while let at = v {
                if let s = at as? UIScrollView {
                    if s.alwaysBounceVertical || s.contentSize.height > s.bounds.height + 1 { return true } // (the transcript)
                    if s.contentSize.width > s.bounds.width + 1 {
                        guard s.contentOffset.x > 1 else { return false }
                        sideways = s
                        return true
                    }
                }
                v = at.superview
            }
            return true
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
            sideways != nil && other === sideways?.panGestureRecognizer
        }

        /// The system's swipes back: from the screen's edge, and (iOS 26)
        /// from anywhere in the content — two recognizers of one class, so
        /// their navigation controller tells which is which.
        private enum Back { case edge, content }

        private func back(_ g: UIGestureRecognizer) -> Back? {
            var r: UIResponder? = g.view
            while let at = r {
                if let nc = at as? UINavigationController {
                    if nc.interactiveContentPopGestureRecognizer === g { return .content }
                    if nc.interactivePopGestureRecognizer === g { return .edge }
                    break
                }
                r = at.next
            }
            return g is UIScreenEdgePanGestureRecognizer ? .edge : nil
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRequireFailureOf other: UIGestureRecognizer) -> Bool {
            back(other) == .edge
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldBeRequiredToFailBy other: UIGestureRecognizer) -> Bool {
            switch back(other) {
            case .content?: true
            case .edge?: false
            case nil: other is UIPanGestureRecognizer && !(other.view is UIScrollView)
            }
        }
    }
}
#endif

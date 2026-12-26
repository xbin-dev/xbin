#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// The chat family (plans/native.md §8.4): public components with plain view
// models, drawn the same for a native tile's tree (ChatNodes.swift) and the
// app's own ACP agent screen (§13).

/// A chat transcript: a lazy column that starts at (and, with `follow`,
/// sticks to) the bottom. It holds what the reader looks at in place (D130):
/// the rows are scroll targets identified by `ID` (the content's ForEach
/// ids) and the scroll position follows the row at the top, so rows loaded
/// above (`older` + `onMore`, asked for at rest within a screen and a half
/// of the top, again every half second while it stays so) or unloaded above
/// or below never move it; only at the bottom does it stick to the bottom
/// as content grows. `newer` + `onNewer` is the same below (rows the host
/// unloaded). `onScrolled` reports whether the reader is at the bottom (on
/// every change), `onVisible` the ids on screen once the list is at rest
/// (for the host to unload far rows). Away from the bottom,
/// `fresh` new rows (or rows unloaded below) show the round button back to
/// it with their count: it scrolls to the bottom and calls `onJump` (for the
/// host to read the tail again when it had unloaded it). `nested` (a subagent
/// inside a tool card) doesn't scroll itself. Rev 2 (a tile's transcript):
/// `anchor` names the row it opens at — while one is set it stops sticking
/// to the bottom, so rows arriving below never scroll it away; `jump`
/// scrolls to a row or an end whenever its token changes; `onEdge` reports
/// the start or the end coming into or out of view.
public struct TranscriptView<ID: Hashable & Sendable, Content: View>: View {
    public var follow: Bool
    public var older: Bool
    public var newer: Bool
    public var nested: Bool
    public var fresh: Int
    public var onMore: (@MainActor () -> Void)?
    public var onNewer: (@MainActor () -> Void)?
    public var onScrolled: (@MainActor (Bool) -> Void)?
    public var onVisible: (@MainActor ([ID]) -> Void)?
    public var onJump: (@MainActor () -> Void)?
    /// Rev 2: the row the transcript opens at and keeps in place.
    public var anchor: ID?
    /// Rev 2: a jump — when `token` changes, scroll to `target`.
    public var jump: TranscriptJump<ID>?
    /// Rev 2: `(edge, at)` — "start"/"end" reached (true) or left.
    public var onEdge: (@MainActor (String, Bool) -> Void)?
    /// A tile's: with `follow`, held at its end until something moves it (``EndKeeper``).
    public var holdsEnd: Bool
    /// The room between two of its rows (0: the rows bring their own).
    public var spacing: CGFloat = 14
    /// A tile's: the button back to the end is there as soon as the reader
    /// is well away from it, with nothing new too.
    var offersEnd = false
    /// Rev 5: the tile's own way back (``TranscriptLatest``), in place of ours.
    var latest: TranscriptLatest?
    let content: Content

    @State private var position: ScrollPosition
    @State private var atBottom = true
    /// Something moved the list (a finger, VoiceOver, a jump). Until then a
    /// transcript that follows IS at its bottom: a small first page lands in
    /// an empty list, and what a frame of that layout says — estimated
    /// heights, an offset not caught up — is no reader who left (2026-12-24:
    /// it then stopped following). Nothing scrolls it there: the anchors
    /// hold it, and a scroll of ours would re-anchor the reader's first drag.
    @State private var moved = false
    /// The geometry's last word on the bottom, taken once the list is at rest after a move.
    @State private var said = Said()

    private final class Said { var bottom = true }

    /// Puts a list nothing has moved at its end again (`holdsEnd`).
    @State private var end = EndKeeper()

    /// The pill was tapped while rows below were unloaded: scroll to the
    /// bottom again once the host brought them back.
    @State private var jumping = false
    /// The scroll view is at rest (no finger, no deceleration).
    @State private var idle = true
    /// The ids last on screen, reported when the scroll view comes to rest.
    @State private var seen: [ID] = []
    /// The reader is near the top or the bottom of what is loaded.
    @State private var near = Near()
    @State private var edges = ScrollEdges()
    /// On the way to the end (a jump).
    @State private var ending = false
    /// Something opens or closes under the reader's finger: the rows above it stay.
    @State private var folding = false
    /// Well away from the end: more than half a screen of rows is below.
    @State private var far = false
    /// Keeps the reader's place while a fold opens under their finger (Steps.swift).
    @State private var hold = TranscriptHold()
    /// The tile's button stands at the end of what is loaded: room for it under the last row.
    @State private var latestRoom = false
    /// The edges as the geometry says now, reported once they hold (below).
    @State private var edgesNow: [Bool]?

    struct Near: Equatable {
        var top = false
        var bottom = false
        /// What is loaded doesn't fill the view: the next page is wanted at once.
        var short = false
    }

    public init(follow: Bool = true, older: Bool = false, newer: Bool = false, nested: Bool = false, fresh: Int = 0,
                idType: ID.Type,
                onMore: (@MainActor () -> Void)? = nil, onNewer: (@MainActor () -> Void)? = nil,
                onScrolled: (@MainActor (Bool) -> Void)? = nil, onVisible: (@MainActor ([ID]) -> Void)? = nil,
                onJump: (@MainActor () -> Void)? = nil,
                anchor: ID? = nil, jump: TranscriptJump<ID>? = nil, onEdge: (@MainActor (String, Bool) -> Void)? = nil,
                holdsEnd: Bool = false,
                @ViewBuilder content: () -> Content) {
        self.follow = follow
        self.older = older
        self.newer = newer
        self.nested = nested
        self.fresh = fresh
        self.onMore = onMore
        self.onNewer = onNewer
        self.onScrolled = onScrolled
        self.onVisible = onVisible
        self.onJump = onJump
        self.anchor = anchor
        self.jump = jump
        self.onEdge = onEdge
        self.holdsEnd = holdsEnd
        self.content = content()
        // No edge: defaultScrollAnchor places it (an edge-based position
        // re-anchored the first drag by a row's worth — seen on iOS 27).
        _position = State(initialValue: ScrollPosition(idType: ID.self))
    }

    public var body: some View {
        if nested {
            VStack(alignment: .leading, spacing: spacing == 0 ? 0 : 10) { content }
                .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            let scrolled = onScrolled, visible = onVisible, more = onMore, newerRows = onNewer
            // Load at rest and early: within a screen and a half of either
            // end, so a page lands out of sight and the rows the reader then
            // scrolls into are laid out already (a page scrolled into during
            // the same drag it landed in shifted it — seen on iOS 27).
            let loadTop = older && more != nil && near.top && idle
            let loadBottom = newer && newerRows != nil && near.bottom && idle
            ScrollView {
                // The more rows are not scroll targets: the position always
                // names a row of the content.
                VStack(alignment: .leading, spacing: 14) {
                    // the web's loading row (agent-top.js: KEPT_WORDS.loading), grey, at the height of a line
                    if older, onMore != nil { MoreRow(label: "loading earlier messages…") }
                    LazyVStack(alignment: .leading, spacing: spacing) { content }
                        .scrollTargetLayout()
                    if newer, onNewer != nil { MoreRow(label: "loading later messages…", id: "transcript-more-later") }
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
                .padding(.bottom, latestRoom ? LatestButton.side + 8 : 0)
                .background { if holdsEnd { EndProbe(keeper: end) } }
            }
            .scrollPosition($position, anchor: .top)
            .scrollDismissesKeyboard(.interactively) // a drag down takes the composer's keyboard with it (#30)
            // each for itself: one for all of them has the last word over the one for a change of size, and what opened
            // at the end then pushed the line under the finger up (2026-12-26). A tile's short conversation begins at
            // the top, so what opens in it goes down too.
            .defaultScrollAnchor(follow && anchor == nil ? .bottom : .top, for: .initialOffset)
            .defaultScrollAnchor(folding ? .top : follow && atBottom && anchor == nil ? .bottom : nil, for: .sizeChanges)
            .defaultScrollAnchor(follow && anchor == nil && !holdsEnd ? .bottom : .top, for: .alignment)
            .environment(\.xbinTranscriptHold, hold)
            .onAppear {
                if let anchor {
                    // At once, whatever brings the screen: in the animation of a push it was a scroll of its own, to where
                    // the row stood before the navigation bar was there, and went on to it — the message a search had
                    // found stood under the bar (2026-12-26). Placed, the row is held as the bars come.
                    var still = Transaction(animation: nil)
                    still.disablesAnimations = true
                    withTransaction(still) { position.scrollTo(id: anchor, anchor: .top) }
                }
                // (a fold is a move of the reader's: the end isn't held through it, and is again when they are still at it)
                hold.willFold = { y in
                    moved = true
                    folding = true
                    // (positioned by us: where it opened is no longer where the next update takes it. Both ways: with
                    // its height alone a second fold stood a margin, 16 points, too far left — 2026-12-26)
                    if let y { position.scrollTo(point: CGPoint(x: 0, y: y)) }
                }
                // (still away from the end, it stays so until a finger or a jump moves the list: FoldKeeper.swift)
                hold.didFold = {
                    atBottom = said.bottom
                    folding = !said.bottom
                    if said.bottom { hold.keeper.release(); position.scrollTo(edge: .bottom) } // (it follows again)
                }
            }
            .onChange(of: jump?.token ?? "") { _, _ in
                moved = true
                folding = false
                hold.keeper.release()
                switch jump?.target {
                case .start?, .row?: // away from the end, whatever the geometry last said: what lays out on the way must not hold it
                    atBottom = false
                    scrolled?(false)
                case .end?, nil: break
                }
                switch jump?.target {
                case .start?: withAnimation { position.scrollTo(edge: .top) }
                case .end?: toEnd()
                case .row(let id)?: withAnimation { position.scrollTo(id: id, anchor: .center) }
                case nil: break
                }
            }
            .onScrollGeometryChange(for: [Bool].self) { geo in
                let at = ScrollEdges.at(offset: Double(geo.clearTop), viewport: Double(geo.containerSize.height),
                                        content: Double(geo.contentSize.height))
                return [at.start, at.end]
            } action: { _, at in
                if onEdge != nil { edgesNow = at }
            }
            // reported once they held for a moment: while rows lay out and
            // the bottom anchor catches up, the end reads as left for a frame
            // or two — reported, the tile counted the answer arriving as
            // news and a just-started conversation showed "↓ 1 new" at its
            // end (2026-10-07)
            .task(id: edgesNow) {
                guard let onEdge, let at = edgesNow, at.count == 2 else { return }
                try? await Task.sleep(for: .milliseconds(200))
                guard !Task.isCancelled else { return }
                for e in edges.update(start: at[0], end: at[1]) { onEdge(e.edge, e.at) }
            }
            .onScrollGeometryChange(for: EndKeeper.Room.self) { geo in
                EndKeeper.Room(top: geo.contentInsets.top, bottom: geo.contentInsets.bottom, height: geo.containerSize.height, content: geo.contentSize.height,
                               away: abs(geo.contentSize.height - geo.clearBottom) > 1)
            } action: { _, _ in
                guard holdsEnd, follow, anchor == nil, !moved else { return }
                end.keep()
                // (a layout pass under way may put its own offset back)
                Task { @MainActor in if !moved { end.keep() } }
            }
            .onScrollGeometryChange(for: Bool.self) { geo in
                geo.clearBottom >= geo.contentSize.height - 32
            } action: { _, bottom in
                said.bottom = bottom
                navTrace("transcript at its end: \(bottom), was \(atBottom), moved \(moved)")
                if !bottom, follow, anchor == nil, !moved { return }
                atBottom = bottom
                scrolled?(bottom)
            }
            .onScrollGeometryChange(for: Near.self) { geo in
                let reach = geo.containerSize.height * 1.5
                return Near(top: geo.clearTop < reach,
                            bottom: geo.contentSize.height - geo.clearBottom < reach,
                            short: geo.contentSize.height < geo.containerSize.height)
            } action: { _, n in
                near = n
            }
            // asks again every half second while it stays so (the host
            // ignores a request while one runs; a short page asks for the next)
            .task(id: Near(top: loadTop, bottom: loadBottom, short: near.short)) {
                // …once it has held for a moment: while a long first page lays out against the bottom anchor, the
                // lazy stack's estimates read the content as short and the top as near for a frame or two; a page
                // asked for then landed above mid-layout and left the list blank at its bottom (a phone, a first
                // page of ~470 rows with more above, 2026-12-20). A list that really is short still asks.
                let hold = Duration.milliseconds(near.short ? 150 : 400)
                try? await Task.sleep(for: hold)
                while !Task.isCancelled, loadTop || loadBottom {
                    if loadTop { more?() }
                    if loadBottom { newerRows?() }
                    try? await Task.sleep(for: hold)
                }
            }
            .onScrollTargetVisibilityChange(idType: ID.self, threshold: 0.01) { ids in
                seen = ids
                if idle { visible?(ids) }
            }
            .onScrollPhaseChange { _, phase in
                idle = phase == .idle
                if hold.idle != idle { hold.idle = idle }
                if phase == .interacting { ending = false; folding = false; hold.keeper.release() }
                if idle, ending {
                    ending = false
                    if !said.bottom { position.scrollTo(edge: .bottom) } // (the rows on the way were taller than thought)
                }
                if !idle { moved = true }
                if idle, moved, atBottom != said.bottom {
                    atBottom = said.bottom
                    scrolled?(atBottom)
                }
                if idle { visible?(seen) } // unloading waits for rest too
            }
            .onChange(of: newer) { _, more in
                if jumping, !more {
                    jumping = false
                    position.scrollTo(edge: .bottom)
                }
            }
            .onScrollGeometryChange(for: Bool.self) { geo in
                geo.contentSize.height - geo.clearBottom > geo.containerSize.height * 0.5
            } action: { _, away in far = away }
            .overlay(alignment: .bottomTrailing) {
                if let latest {
                    LatestButton(count: latest.count, action: latest.action)
                } else if back {
                    LatestButton(count: fresh) {
                        jumping = newer
                        if offersEnd { toEnd() } else { position.scrollTo(edge: .bottom) }
                        onJump?()
                    }
                }
            }
            .animation(.snappy, value: back || latest != nil)
            // At the end of what is loaded with the tile's button still there: more isn't loaded yet, and the last row
            // is read under it. (One that goes as the reader arrives, as most do, moves nothing.)
            .task(id: latest != nil && atBottom) {
                guard latest != nil, atBottom else {
                    if latestRoom { withAnimation(.snappy) { latestRoom = false } }
                    return
                }
                try? await Task.sleep(for: .milliseconds(600))
                if !Task.isCancelled { withAnimation(.snappy) { latestRoom = true } }
            }
        }
    }

    /// Scrolls to the end, and to the end again where the rows it passed made it further away.
    private func toEnd() {
        ending = true
        folding = false
        hold.keeper.release()
        withAnimation(.snappy) { position.scrollTo(edge: .bottom) }
    }

    /// Our own button is there.
    private var back: Bool { follow && !atBottom && (fresh > 0 || newer || (offersEnd && far)) }

    /// A tile's: it offers the way back by itself, or shows the tile's.
    func leading(back latest: TranscriptLatest?) -> TranscriptView {
        var v = self
        v.offersEnd = true
        v.latest = latest
        return v
    }

    /// Its rows bring the room between them.
    func tight() -> TranscriptView {
        var v = self
        v.spacing = 0
        return v
    }
}

extension ScrollGeometry {
    // `containerSize` is what is clear of the bars, and the offset counts from
    // under the top one: with a composer and a navigation bar over it (116
    // points and 122), a list at its end has 116 less than its content above
    // its container's foot (measured, iOS 27.2). These are what a reader sees.

    /// Where the content begins to be seen, clear of the bar.
    var clearTop: CGFloat { contentOffset.y + contentInsets.top }
    /// Where it ceases to be.
    var clearBottom: CGFloat { clearTop + containerSize.height }
}

/// Holds a transcript that nothing has moved yet at its end while the bars
/// around it come and its rows are laid out. A room pushed with its messages
/// there already opened 150 points short of its end (2026-12-25): the bottom
/// anchor placed it before the navigation bar's inset was there, and the
/// inset then moved it down. It is moved by its UIScrollView: a jump of the
/// ScrollPosition re-anchors the reader's first drag (see `moved`).
@MainActor
final class EndKeeper {
    /// What moves the end — the bars' insets, the view's height, the rows' —
    /// and whether the list has left it.
    struct Room: Equatable {
        var top, bottom, height, content: CGFloat
        var away: Bool
    }

    fileprivate(set) weak var probe: UIView?

    func keep() {
        var v = probe?.superview
        while let at = v, !(at is UIScrollView) { v = at.superview }
        guard let s = v as? UIScrollView, !s.isTracking, !s.isDecelerating else { return }
        let inset = s.adjustedContentInset
        let end = max(-inset.top, s.contentSize.height + inset.bottom - s.bounds.height)
        if abs(end - s.contentOffset.y) > 1 { s.contentOffset.y = end }
    }
}

private struct EndProbe: UIViewRepresentable {
    let keeper: EndKeeper

    func makeUIView(context: Context) -> UIView {
        let v = UIView()
        v.isUserInteractionEnabled = false
        return v
    }

    func updateUIView(_ v: UIView, context: Context) { keeper.probe = v }
}

/// A transcript's jump (rev 2 `scrollTo`): where to, and the value whose
/// change triggers it.
public struct TranscriptJump<ID: Hashable & Sendable>: Equatable {
    public enum Target: Equatable {
        case start
        case end
        case row(ID)
    }

    public var token: String
    public var target: Target

    public init(token: String, target: Target) {
        self.token = token
        self.target = target
    }
}

extension TranscriptView where ID == String {
    /// A transcript whose rows are identified by strings (or that has none to anchor on).
    public init(follow: Bool = true, older: Bool = false, nested: Bool = false,
                onMore: (@MainActor () -> Void)? = nil, onScrolled: (@MainActor (Bool) -> Void)? = nil,
                @ViewBuilder content: () -> Content) {
        self.init(follow: follow, older: older, nested: nested, idType: String.self, onMore: onMore, onScrolled: onScrolled,
                  content: content)
    }
}

/// Where more rows will be (the transcript asks for them near either end,
/// at rest — never mid-gesture: rows landing under a moving finger or a
/// deceleration are what makes a list jump; the web waits for scroll idle
/// on touch too, D124).
/// Where a page is on its way (D371): the house's grey loading layout —
/// grey bars around its words, no spinner and no working mark (it loads, it
/// isn't work) — one line high, so nothing under it moves when it lands.
struct MoreRow: View {
    let label: String
    var id = "transcript-more"

    var body: some View {
        HStack(spacing: 10) {
            Rectangle().fill(XbinColor.fill).frame(maxWidth: 72, maxHeight: 8)
            Text(verbatim: label).font(.footnote).foregroundStyle(XbinColor.muted).lineLimit(1)
            Rectangle().fill(XbinColor.fill).frame(maxWidth: 72, maxHeight: 8)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 4)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: label))
        .accessibilityIdentifier(id)
    }
}

/// One chat message: the user's turns as trailing bubbles, the assistant's
/// full width (markdown when it has blocks), system notes centred; sender,
/// time, files (image thumbnails load through the environment's
/// ``XbinImages`` — `data:` ones without it — and open in Quick Look;
/// other files are chips), a queued marker and an optional actions view
/// under the bubble (a native tile's message: its ⋯ menu). Rev 4 (a chat
/// between people, MessageParts.swift): what it answers over its words, the
/// reactions and what became of it under the bubble, and by ``with(_:)`` the
/// sender's picture, the long press's menu and the swipe that replies.
public struct MessageView<Actions: View>: View {
    public let message: ChatMessage
    public var onLink: (@MainActor (URL) -> Void)?
    public var onTap: (@MainActor () -> Void)?
    /// An assistant message's reasoning, folded into its meta line: the
    /// "Thought for Ns" toggle sits beside sender and time, its text under
    /// the line when open.
    public var thinking: ChatThinking?
    public var thinkingOpen: Binding<Bool> = .constant(false)
    /// Rev 4: what it does and shows besides its words.
    public var extras = MessageExtras()
    let actions: Actions
    @Environment(\.dynamicTypeSize) private var typeSize

    public init(message: ChatMessage, onLink: (@MainActor (URL) -> Void)? = nil, onTap: (@MainActor () -> Void)? = nil,
                thinking: ChatThinking? = nil, thinkingOpen: Binding<Bool> = .constant(false),
                @ViewBuilder actions: () -> Actions) {
        self.thinking = thinking
        self.thinkingOpen = thinkingOpen
        self.message = message
        self.onLink = onLink
        self.onTap = onTap
        self.actions = actions()
    }

    public var body: some View {
        row
            .modifier(MessageReplySwipe(onReply: extras.onReply, haptic: extras.haptic))
            .modifier(MessageSpokenActions(extras: extras))
    }

    @ViewBuilder
    private var row: some View {
        switch message.role {
        case .system:
            Text(verbatim: message.text)
                .font(.footnote)
                .foregroundStyle(Quiet.secondary(message.muted))
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 4)
        case .user:
            VStack(alignment: .trailing, spacing: 4) {
                meta
                HStack {
                    Spacer(minLength: 48)
                    // Panel-2 with a 1 pt edge, as the web's agent chat
                    // draws a person's turn: in Day, panel-2 alone barely
                    // differs from the transcript's panel.
                    // muted (rev 2, D324): its edge alone, the words in the muted colour
                    bubble
                        .padding(.horizontal, 14)
                        .padding(.vertical, 10)
                        .background(message.muted ? Color.clear : XbinColor.bubble, in: RoundedRectangle.xbinPlate)
                        .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
                        .opacity(message.queued ? 0.6 : 1)
                        .modifier(MessagePress(message: message, extras: extras))
                }
                if !message.reactions.isEmpty { MessageReactions(reactions: message.reactions, onReact: extras.onReact) }
                if message.queued {
                    Label("queued", systemImage: XbinIcons.UI.queued)
                        .font(.caption)
                        .foregroundStyle(XbinColor.muted)
                }
                if let status = message.delivery { MessageStatusView(status: status, onRetry: extras.onRetry) }
                actions
                extras.foot
            }
            .frame(maxWidth: .infinity, alignment: .trailing)
            .modifier(TapIf(action: onTap))
        case .assistant where extras.beside != .none:
            // Another person's (rev 4 `avatar`): in a bubble as wide as its
            // words, the picture at its foot — or its place, where a later
            // message of the sender shows it.
            VStack(alignment: .leading, spacing: 4) {
                assistantMeta.zIndex(1)
                if let thinking, thinkingOpen.wrappedValue { ThinkingText(thinking: thinking) }
                bubble
                    .padding(.horizontal, 14)
                    .padding(.vertical, 10)
                    .background(message.muted ? Color.clear : XbinColor.surface, in: RoundedRectangle.xbinPlate)
                    .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
                    .modifier(MessagePress(message: message, extras: extras))
                    .overlay(alignment: .bottomLeading) {
                        if extras.beside == .shown, let who = message.person {
                            MessageAvatar(person: who, named: message.sender != nil)
                                .offset(x: -(MessageAvatarMetrics.side + MessageAvatarMetrics.gap))
                        }
                    }
                if !message.reactions.isEmpty { MessageReactions(reactions: message.reactions, onReact: extras.onReact) }
                extras.foot
            }
            .padding(.leading, MessageAvatarMetrics.side + MessageAvatarMetrics.gap)
            .padding(.trailing, 24)
            .frame(maxWidth: .infinity, alignment: .leading)
            .modifier(TapIf(action: onTap))
        case .assistant:
            VStack(alignment: .leading, spacing: 4) {
                // Above the bubble for touches: the selectable words below
                // reach up over this line on an iPad's dock (its Copy and ⋯
                // took no tap, 2026-12-21), so the line comes first.
                assistantMeta.zIndex(1)
                if let thinking, thinkingOpen.wrappedValue { ThinkingText(thinking: thinking) }
                bubble.modifier(MessagePress(message: message, extras: extras))
                if !message.reactions.isEmpty { MessageReactions(reactions: message.reactions, onReact: extras.onReact) }
                extras.foot
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .modifier(TapIf(action: onTap))
        }
    }

    /// The one line above an assistant's bubble: the thought toggle, sender,
    /// time and the actions (copy, Why?) at the trailing edge.
    /// This message with a thought folded onto its meta line.
    public func folding(thought: ChatThinking?, isOpen: Binding<Bool>) -> MessageView {
        var v = self
        v.thinking = thought
        v.thinkingOpen = isOpen
        return v
    }

    /// This message with what rev 4 gives it.
    public func with(_ extras: MessageExtras) -> MessageView {
        var v = self
        v.extras = extras
        return v
    }

    @ViewBuilder
    private var assistantMeta: some View {
        if typeSize.isAccessibilitySize {
            // one line had pushed the actions out of the screen: they have their own under it
            VStack(alignment: .leading, spacing: 4) {
                assistantWho
                HStack(spacing: 8) {
                    Spacer(minLength: 0)
                    actions
                }
            }
        } else {
            HStack(spacing: 8) {
                assistantWho
                Spacer(minLength: 0)
                actions
            }
        }
    }

    @ViewBuilder
    private var assistantWho: some View {
        if let thinking { ThinkingToggle(thinking: thinking, isOpen: thinkingOpen) }
        if message.sender != nil || message.time != nil || message.note != nil {
            HStack(spacing: 6) {
                if let s = message.sender {
                    let short = ChatFormat.shortAgentName(s)
                    Text(verbatim: short).fontWeight(.semibold)
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .accessibilityLabel(s)
                }
                if let t = message.time { Text(verbatim: t).lineLimit(1).layoutPriority(1) }
                if let n = message.note { Text(verbatim: n).lineLimit(1) }
            }
            .font(.caption)
            .foregroundStyle(Quiet.secondary(message.muted))
        }
    }

    @ViewBuilder
    private var meta: some View {
        if message.sender != nil || message.time != nil || message.note != nil {
            HStack(spacing: 6) {
                if let s = message.sender { Text(verbatim: s).fontWeight(.semibold) }
                if let t = message.time { Text(verbatim: t) }
                if let n = message.note { Text(verbatim: n) }
            }
            .font(.caption)
            .foregroundStyle(Quiet.secondary(message.muted))
        }
    }

    private var bubble: some View {
        bubbleContent.modifier(QuietText(muted: message.muted))
    }

    @ViewBuilder
    private var bubbleContent: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let quote = message.quote { MessageQuoteView(quote: quote, onTap: extras.onQuote) }
            if message.markdown != nil || !message.text.isEmpty || message.files.isEmpty {
                MessageWords(message: message, onLink: onLink, selectable: !extras.press) // (SelectableText.swift)
            }
            if !message.files.isEmpty {
                // Images with a source as thumbnails (tap: Quick Look),
                // anything else as a chip, in their order.
                FlowLayout(spacing: 6, hug: true) {
                    // Rev 4: a tap on any of them may be the tile's, or open the app's viewer.
                    ForEach(Array(message.files.enumerated()), id: \.offset) { i, f in
                        let open = extras.tapOnFile?(i)
                        if f.thumbnailSource != nil {
                            FileThumbnail(file: f, onOpen: open)
                        } else {
                            FileChip(file: f, onOpen: open)
                        }
                    }
                }
            }
            if message.streaming {
                Image(systemName: "ellipsis")
                    .foregroundStyle(XbinColor.muted)
                    .symbolEffect(.variableColor.iterative)
                    .accessibilityLabel("Writing")
            }
        }
    }
}

/// A tap gesture only when there is something to do (so links and text
/// selection keep working otherwise).
struct TapIf: ViewModifier {
    let action: (@MainActor () -> Void)?

    func body(content: Content) -> some View {
        if let action {
            content.contentShape(Rectangle()).onTapGesture { action() }
        } else {
            content
        }
    }
}

extension MessageView where Actions == EmptyView {
    public init(message: ChatMessage, onLink: (@MainActor (URL) -> Void)? = nil, onTap: (@MainActor () -> Void)? = nil) {
        self.init(message: message, onLink: onLink, onTap: onTap) { EmptyView() }
    }
}

/// A model's reasoning: "Thinking…" while live, "Thought for Ns" after,
/// folded unless opened. Its label and the chevron, as the reference draws
/// it: no glyph (the sparkles it had are none of the brand's, brand §9).
public struct ThinkingView: View {
    public let thinking: ChatThinking
    @Binding public var isOpen: Bool

    public init(thinking: ChatThinking, isOpen: Binding<Bool>) {
        self.thinking = thinking
        _isOpen = isOpen
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ThinkingToggle(thinking: thinking, isOpen: $isOpen)
            if isOpen { ThinkingText(thinking: thinking) }
        }
    }
}

/// The "Thought for Ns" label and chevron, as one button.
struct ThinkingToggle: View {
    let thinking: ChatThinking
    @Binding var isOpen: Bool

    var body: some View {
        Button {
            withAnimation(.snappy) { isOpen.toggle() }
        } label: {
            HStack(spacing: 6) {
                Text(verbatim: thinking.label).lineLimit(1)
                Image(systemName: XbinIcons.UI.chevronForward)
                    .font(.caption2.weight(.semibold))
                    .rotationEffect(.degrees(isOpen ? 90 : 0))
            }
            .font(.subheadline)
            .foregroundStyle(Quiet.secondary(thinking.muted))
            .fixedSize()
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityValue(isOpen ? "expanded" : "collapsed")
    }
}

/// A thought's text, in the quote rule.
struct ThinkingText: View {
    let thinking: ChatThinking

    var body: some View {
        if !thinking.text.isEmpty {
            Text(verbatim: thinking.text)
                .font(.subheadline)
                .foregroundStyle(Quiet.secondary(thinking.muted))
                .fixedSize(horizontal: false, vertical: true)
                .padding(.leading, 10)
                .overlay(alignment: .leading) {
                    Rectangle().fill(XbinColor.border).frame(width: 2)
                }
        }
    }
}

/// The one "what's happening" line under a running turn.
public struct ActivityView: View {
    public let activity: ChatActivity

    public init(activity: ChatActivity) { self.activity = activity }

    public var body: some View {
        HStack(spacing: 8) {
            if activity.live { ProgressView().controlSize(.small) }
            Text(verbatim: activity.text).font(.footnote).foregroundStyle(XbinColor.muted)
        }
    }
}

/// A step line: a glyph in a tone and a short text (rolled back, retried,
/// compacted …).
public struct StepView: View {
    public let step: ChatStep
    /// In a muted row (a card of a summarised turn, D324): its words quieter still.
    @Environment(\.xbinMuted) private var muted

    public init(step: ChatStep) { self.step = step }

    public var body: some View {
        // (facts: top-aligned, the row and the text both footnote, one line each where they fit)
        HStack(alignment: step.facts.isEmpty ? .firstTextBaseline : .top, spacing: 8) {
            Text(verbatim: step.glyph)
                .font(.footnote.weight(.semibold))
                .foregroundStyle(step.tone.map(XbinColor.toneText) ?? XbinColor.muted)
                .frame(minWidth: 14)
            if !step.facts.isEmpty {
                FactsRow(step.facts)
                    .font(.footnote)
                    .foregroundStyle(Quiet.secondary(muted))
                    .fixedSize()
            }
            if step.facts.isEmpty || !step.text.isEmpty {
                Text(verbatim: step.text)
                    .font(.footnote)
                    .foregroundStyle(Quiet.secondary(muted))
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }
}
#endif

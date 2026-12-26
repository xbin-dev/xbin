#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// The chat family's tree adapters: a node's props → the view models in
// XbinRendererModel → the public components, with events back to the tile.

/// `transcript`: sticks to the bottom with `follow`; `more` when `older`
/// scrolls into view (and again while it stays there); `scrolled
/// {atBottom}`. The row at the top stays put while the tile adds or drops
/// children above or below it (they are anchored by node identity, D130).
/// Inside a tool card (a subagent) it is a plain column. The work behind an
/// answer that is open (`steps`, a tool's line, D425) lies in the column as
/// a row for each step (``TranscriptRows``). A reader well away from the end
/// has a button back to it, with how many messages came meanwhile, or (rev 5
/// `latest`) the tile's own.
struct TranscriptNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    /// The last row there was as the reader left the end.
    @State private var left: ObjectIdentifier?

    var body: some View {
        let p = node.props
        // Rev 2: the anchor and jump name rows by key (ScrollKeys).
        let anchor = p.nonEmpty("anchor").flatMap { ScrollKeys.child(of: node, key: $0) }?.id
        let jump = Self.jump(node)
        let onEdge = Self.edgeAction(node, cx)
        let scrolled = cx?.action(node, "scrolled") { (atBottom: Bool) in ["atBottom": .bool(atBottom)] }
        let n = node
        TranscriptView(follow: p.bool("follow"), older: p.bool("older"), nested: placement == .toolcard,
                       fresh: StepsRules.came(after: left, in: node.children),
                       idType: ObjectIdentifier.self,
                       onMore: cx?.action(node, "more"),
                       onScrolled: { atBottom in
                           left = atBottom ? nil : left ?? n.children.last?.id
                           scrolled?(atBottom)
                       },
                       anchor: anchor, jump: jump, onEdge: onEdge, holdsEnd: true) {
            // Rev 3 (D233): with no children, the `empty` slot — a heading,
            // short lists, suggestions that report `suggestion {id}`.
            if node.children.isEmpty, let empty = TranscriptEmpty(props: p) {
                TranscriptEmptyView(empty: empty,
                                    onSuggestion: cx?.action(node, "suggestion") { (id: String) in ["id": .string(id)] })
            } else {
                // a thought right before an assistant message rides on that message's meta line
                let kids = node.children
                let folds = ChatFold.thoughts(kids.map { ($0.type, $0.props.string("role")) })
                let leads = Dictionary(uniqueKeysWithValues: folds.map { (kids[$0.value].id, kids[$0.key]) })
                // rev 4: whose picture shows, by the last of a sender's messages in a row
                let beside = Self.beside(kids)
                ForEach(TranscriptRows.rows(kids.indices.filter { folds[$0] == nil }.map { kids[$0] })) { row in
                    TranscriptRowView(row: row) {
                        let kid = row.node
                        let lead = leads[kid.id], at = beside[kid.id]
                        if lead != nil || at != nil {
                            MessageNodeView(node: kid, lead: lead, beside: at ?? .none)
                        } else if Self.wide.contains(kid.type) {
                            NodeView(node: kid).frame(maxWidth: .infinity, alignment: .leading)
                        } else {
                            NodeView(node: kid)
                        }
                    }
                }
            }
        }
        .tight()
        .leading(back: TranscriptLatest(node, cx))
        .environment(\.xbinPlacement, .chat)
    }

    /// Rev 4's children that take the transcript's width.
    private static let wide: Set<String> = ["separator", "files", "player", "edits"]

    /// The messages that have a sender's picture beside them, or its place
    /// (``ChatRuns``); empty where no message has an `avatar`.
    private static func beside(_ kids: [XbinNode]) -> [ObjectIdentifier: ChatRuns.Beside] {
        let people = kids.map { $0.type == "message" ? ChatMessage.person($0.props) : nil }
        guard people.contains(where: { $0 != nil }) else { return [:] }
        return Dictionary(uniqueKeysWithValues: zip(kids, ChatRuns.beside(people)).compactMap { $1 == .none ? nil : ($0.id, $1) })
    }

    /// The rev-2 `edge` event, when the tile listens.
    static func edgeAction(_ node: XbinNode, _ cx: XbinRenderContext?) -> (@MainActor (String, Bool) -> Void)? {
        guard node.listens(to: "edge"), let cx else { return nil }
        return { edge, at in cx.emit(node, "edge", ["edge": .string(edge), "at": .bool(at)]) }
    }

    /// The rev-2 `scrollTo` as a transcript jump.
    static func jump(_ node: XbinNode) -> TranscriptJump<ObjectIdentifier>? {
        guard let raw = node.props.nonEmpty("scrollTo") else { return nil }
        switch ScrollTarget(raw) {
        case .start?: return TranscriptJump(token: raw, target: .start)
        case .end?: return TranscriptJump(token: raw, target: .end)
        case .key(let k)?:
            guard let row = ScrollKeys.child(of: node, key: k) else { return nil }
            return TranscriptJump(token: raw, target: .row(row.id))
        case nil: return nil
        }
    }
}

/// `message`: `tap`, `link {href}`, and its `actions` under the bubble: a
/// copy action (a `button` with `copy`, a message's Copy as Markdown) drawn
/// as a direct button with its "Copied" feedback, the rest folded behind a
/// ⋯ (however many there are: a line of buttons overflows a narrow bubble),
/// which lists the copy too. VoiceOver has the copy as an action of the
/// message. Rev 4 (D419): `avatar`, `quote`, `reactions`, `status`, a swipe
/// that reports `reply`, a tap on a file (`file {index}`, else the app's
/// viewer), and with `actions menu="press"`, `emojis` or `@reply` the menu
/// on a long press (``ChatPressRules``) — with `press` nothing stands by the
/// message, with `foot` (D425) its first buttons do under it, as glyphs after
/// its `meta` (MessageFoot.swift).
struct MessageNodeView: View {
    let node: XbinNode
    /// The `thinking` node folded onto this message's meta line.
    var lead: XbinNode?
    /// The sender's picture beside it; nil: a message outside a transcript shows its own.
    var beside: ChatRuns.Beside?
    @Environment(\.xbin) private var cx
    @Environment(\.xbinConfirm) private var confirm

    var body: some View {
        let context = cx
        let n = node
        let message = ChatMessage(id: node.key, props: node.props)
        let menu = node.children.first { $0.type == "actions" }
        let rules = ChatPressRules(items: menu.map { MenuItems.items($0).count } ?? 0, menu: menu?.props.string("menu"),
                                   emojis: node.props.array("emojis").compactMap { Props.text($0) },
                                   reacts: node.listens(to: "react"), replies: node.listens(to: "reply"))
        let buttons = rules.button ? menu?.children(of: "button") ?? [] : []
        let feet = StepsRules.footed(menu)
        let copyAt = CopyWords.copyAction(buttons) { $0.props.string("copy") }
        let copyNode = copyAt.map { buttons[$0] }
        let copyIt: @MainActor (XbinNode) -> Void = { b in
            let t = b.props.string("copy") ?? ""
            if b.props.string("copyFormat") == "markdown" { context?.services.copyMarkdown(t) } else { context?.services.copy(t) }
        }
        let reply = cx?.action(node, "reply")
        // (the copy button alone: no ⋯ that would list only it)
        let more = rules.button && (reply != nil || (menu?.children.count ?? 0) > (copyNode == nil ? 0 : 1))
        MessageView(message: message,
                    onLink: { url in context?.link(url, in: n) }, onTap: cx?.action(node, "tap"),
                    thinking: lead.map { ChatThinking(id: $0.key, props: $0.props) },
                    thinkingOpen: lead.map { openBinding($0, context) } ?? .constant(false)) {
            if copyNode != nil || more {
                HStack(spacing: 2) {
                    if let c = copyNode {
                        CopyMarkdownButton(label: c.props.nonEmpty("label") ?? CopyWords.label,
                                           text: { c.props.string("copy") ?? "" }, copy: { _ in copyIt(c) })
                    }
                    if more, let menu {
                        MessageMenuButton(menu: menu, reply: reply, cx: context, confirm: confirm)
                    }
                }
            }
        }
        .with(extras(message, rules: rules, menu: menu, reply: reply, feet: feet))
        .modifier(PointerGlyphs(menu: rules.press && feet.isEmpty ? menu : nil))
        .modifier(CopyAction(label: copyNode.map { $0.props.nonEmpty("label") ?? CopyWords.label }, copy: { if let c = copyNode { copyIt(c) } }))
    }

    /// What rev 4 gives this message; for one that uses none of it, nothing.
    private func extras(_ message: ChatMessage, rules: ChatPressRules, menu: XbinNode?, reply: (@MainActor () -> Void)?, feet: [XbinNode]) -> MessageExtras {
        var x = MessageExtras()
        x.beside = beside ?? (message.person == nil ? .none : .shown)
        x.onQuote = cx?.action(node, "quote")
        x.onReact = cx?.action(node, "react") { (emoji: String) in ["emoji": .string(emoji)] }
        x.onRetry = cx?.action(node, "retry")
        x.onReply = reply
        x.haptic = cx?.services.haptic
        if !message.files.isEmpty { x.tapOnFile = tapOnFile(message) }
        x.press = rules.press
        x.emojis = rules.emojis
        if message.meta != nil || !feet.isEmpty { x.foot = AnyView(MessageFoot(meta: message.meta, glyphs: feet, muted: message.muted)) }
        if rules.press, let menu, !menu.children.isEmpty {
            x.items = AnyView(MenuItemsView(menu: menu, cx: cx, confirm: confirm))
            x.actions = AnyView(SpokenMenuItems(menu: menu, cx: cx, confirm: confirm))
        }
        return x
    }

    /// A tap on a file: the tile's where it listens, else the app's viewer
    /// with all the message's files (a swipe goes to the next); without one
    /// a picture opens as before.
    private func tapOnFile(_ message: ChatMessage) -> (@MainActor (Int) -> (@MainActor () -> Void)?)? {
        if let tell = cx?.action(node, "file", { (i: Int) in ["index": .int(Int64(i))] }) {
            return { i in { tell(i) } }
        }
        guard let open = cx?.services.openFiles else { return nil }
        return { i in
            guard let (files, at) = message.opening(i) else { return nil }
            return { open(files.map { XbinFileRef(src: $0.src ?? "", name: $0.name, mime: $0.mime.isEmpty ? nil : $0.mime) }, at) }
        }
    }
}

/// A message's ⋯: Reply first where the tile listens for it, then its
/// `actions` — buttons, dividers, submenus.
struct MessageMenuButton: View {
    let menu: XbinNode
    let reply: (@MainActor () -> Void)?
    let cx: XbinRenderContext?
    let confirm: ConfirmHost?
    @ScaledMetric(relativeTo: .body) private var side: CGFloat = 30

    var body: some View {
        Menu {
            if let reply { ReplyItem(reply: reply) }
            MenuItemsView(menu: menu, cx: cx, confirm: confirm)
        } label: {
            Image(systemName: XbinIcons.UI.more)
                .font(.footnote.weight(.semibold))
                .foregroundStyle(XbinColor.muted)
                .frame(minWidth: side, minHeight: side * 0.8)
                .contentShape(Rectangle())
        }
        .menuStyle(.button)
        .buttonStyle(.borderless)
        .menuOrder(.fixed)
        .fixedSize()
        .accessibilityLabel("Message actions")
    }
}

/// A menu's buttons as VoiceOver's actions of the message, a submenu's
/// among them by both names ("Snooze: Tomorrow").
struct SpokenMenuItems: View {
    let menu: XbinNode
    let cx: XbinRenderContext?
    let confirm: ConfirmHost?

    var body: some View {
        ForEach(MenuItems.flat(menu), id: \.button.id) { item in
            Button { ButtonPress.press(item.button, cx: cx, confirm: confirm, copied: {}) } label: { Text(verbatim: item.words) }
        }
    }
}

/// The message's copy as a VoiceOver action of the message (nil: none).
private struct CopyAction: ViewModifier {
    let label: String?
    let copy: @MainActor () -> Void

    func body(content: Content) -> some View {
        if let label {
            content.accessibilityAction(named: Text(verbatim: label)) { copy() }
        } else {
            content
        }
    }
}

/// `thinking`: `open` is controlled (`toggle {open}`).
struct ThinkingNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        ThinkingView(thinking: ChatThinking(id: node.key, props: node.props), isOpen: openBinding(node, cx))
    }
}

/// `toolcard`: `open` is controlled (`toggle {open}`); `open` (the event)
/// adds the open-full-screen button; children fold inside.
struct ToolCardNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        ToolCardView(card: ChatToolCard(id: node.key, props: node.props), isOpen: openBinding(node, cx),
                     hasContent: !node.children.isEmpty, onOpen: cx?.action(node, "open")) {
            ForEach(node.children) { NodeView(node: $0) }
                .environment(\.xbinPlacement, .toolcard)
        }
    }
}

/// The `open` prop of a thinking or tool card as a binding.
@MainActor
private func openBinding(_ node: XbinNode, _ cx: XbinRenderContext?) -> Binding<Bool> {
    mainBinding(
        get: { node.value("open")?.boolValue ?? false },
        set: { cx?.emit(node, "toggle", ["open": .bool($0)]) }
    )
}

/// `approval`: `choose {id, feedback}`.
struct ApprovalNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        let context = cx
        let n = node
        ApprovalView(approval: ChatApproval(id: node.key, props: node.props)) { id, feedback in
            context?.emit(n, "choose", ["id": .string(id), "feedback": .string(feedback)])
        }
    }
}

/// `question`: `submit {content}`, `skip` when listened to.
struct QuestionNodeView: View {
    let node: XbinNode
    /// In a dock, at its foot: what stands over it there.
    var above: AnyView?
    var atFoot = false
    @Environment(\.xbin) private var cx

    var body: some View {
        let context = cx
        let n = node
        var view = QuestionView(question: ChatQuestion(id: node.key, props: node.props),
                                onSubmit: { content in context?.emit(n, "submit", ["content": content]) },
                                onSkip: cx?.action(node, "skip"))
        view.above = above
        view.atFoot = atFoot
        return view
            .id(node.props["schema"].map(\.jsonString) ?? "")
    }
}

/// `diff`: `open-file {path}` when listened to.
struct DiffNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        DiffView(diff: ChatDiff(props: node.props),
                 onOpenFile: cx?.action(node, "open-file") { (path: String) in ["path": .string(path)] })
    }
}

/// `composer`: `value` is controlled (`input`, `send`); `stop` while busy;
/// attachments are uploaded by the app (``XbinServices/attach``) and
/// handed over as `uploaded {name, response}`; `remove {id}`; its button
/// children are chips. Rev 2 (D233): `context` chips in the box (`context
/// {id}` on a tap, `remove-context {id}` on its ✕), quick `replies` above
/// it (`reply {id}`), a `hint` under it. Rev 4: `focus`, a token that puts
/// the caret in the box, and its event of the same name. Rev 5 (D426):
/// `style="box"` (``ComposerBoxView``) and `dictate`.
struct ComposerNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        let p = node.props
        let context = cx
        let n = node
        let composer = ChatComposer(props: p)
        let text = mainBinding(
            get: { Props.text(n.value("value")) ?? "" },
            set: { context?.emit(n, "input", ["value": .string($0)]) }
        )
        let stop = cx?.action(node, "stop")
        let remove = cx?.action(node, "remove") { (id: String) in ["id": .string(id)] }
        let send: @MainActor (String) -> Void = { value in
            context?.emit(n, "send", ["value": .string(value)])
            // An unbound composer clears itself; a bound one waits for the tile.
            context?.model.setRendererValue(n.key, "value", "")
        }
        let bar = ComposerBar(node)
        let byID: @Sendable (String) -> JSONValue = { id in ["id": .string(id)] }
        let live = cx?.takesFocus == true
        let said = cx?.action(node, "focus") { (on: Bool) in ["value": .bool(on)] }
        let extras = ComposerExtras(onContext: cx?.action(node, "context", byID),
                                    onRemoveContext: cx?.action(node, "remove-context", byID),
                                    onReply: cx?.action(node, "reply", byID),
                                    dictation: ear(composer), repliesLabel: cx?.services.suggestionsLabel,
                                    focus: cx?.services.composerFocus,
                                    controls: bar.isEmpty ? nil : composer.box ? AnyView(BoxControls(bar: bar)) : AnyView(ComposerControls(bar: bar)),
                                    onPasteFiles: Attach.paste(to: node, cx: cx),
                                    focusToken: p.string("focus"),
                                    onFocus: { on in
                                        if on { n.memory.focus.had() }
                                        said?(on)
                                    },
                                    takesCaret: { live && n.memory.focus.asks($0) })
        Group {
            if bar.chips.isEmpty {
                ComposerView(composer: composer, text: text, onSend: send, onStop: stop, onAttach: attachAction(p),
                             onRemoveAttachment: remove, extras: extras)
            } else {
                ComposerView(composer: composer, text: text, onSend: send, onStop: stop, onAttach: attachAction(p),
                             onRemoveAttachment: remove, extras: extras) {
                    ForEach(bar.chips) { NodeView(node: $0) }
                        .environment(\.xbinPlacement, .chips)
                }
            }
        }
        // it goes, or no longer asks for the mic: what was on is off, and nobody is left to see the words
        .onDisappear { context?.services.dictation?.cancel(n.key) }
        .onChange(of: extras.dictation == nil) { _, none in if none { context?.services.dictation?.cancel(n.key) } }
    }

    /// The app's mic for this composer: where it asked (rev 5 `dictate`), or
    /// the app gives it unasked (the person's workspace agent's, D241).
    private func ear(_ c: ChatComposer) -> ComposerEar? {
        guard let s = cx?.services, let app = s.dictation, c.dictate || s.dictatesUnasked else { return nil }
        return ComposerEar(app: app, composer: node.key)
    }

    /// The attach button's action: the app's pickers and upload, then one
    /// `uploaded` per file. Nil without an upload target or an app handler.
    private func attachAction(_ p: Props) -> (@MainActor () -> Void)? {
        guard let upload = p.object("upload"), let path = Props.text(upload["path"]), !path.isEmpty,
              let attach = cx?.services.attach else { return nil }
        let context = cx
        let n = node
        let request = XbinAttachRequest(key: node.key, method: Props.text(upload["method"]) ?? "PUT", path: path,
                                        accept: p.nonEmpty("accept"))
        return {
            Task { @MainActor in
                for file in await attach(request) {
                    context?.emit(n, "uploaded", ["name": .string(file.name), "response": file.response])
                }
            }
        }
    }
}
#endif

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
/// Inside a tool card (a subagent) it is a plain column.
struct TranscriptNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement

    var body: some View {
        let p = node.props
        // Rev 2: the anchor and jump name rows by key (ScrollKeys).
        let anchor = p.nonEmpty("anchor").flatMap { ScrollKeys.child(of: node, key: $0) }?.id
        let jump = Self.jump(node)
        let onEdge = Self.edgeAction(node, cx)
        TranscriptView(follow: p.bool("follow"), older: p.bool("older"), nested: placement == .toolcard,
                       idType: ObjectIdentifier.self,
                       onMore: cx?.action(node, "more"),
                       onScrolled: cx?.action(node, "scrolled") { (atBottom: Bool) in ["atBottom": .bool(atBottom)] },
                       anchor: anchor, jump: jump, onEdge: onEdge) {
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
                ForEach(kids.indices.filter { folds[$0] == nil }.map { kids[$0] }) { kid in
                    if let lead = leads[kid.id] { MessageNodeView(node: kid, lead: lead) } else { NodeView(node: kid) }
                }
            }
        }
        .environment(\.xbinPlacement, .chat)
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
/// message.
struct MessageNodeView: View {
    let node: XbinNode
    /// The `thinking` node folded onto this message's meta line.
    var lead: XbinNode?
    @Environment(\.xbin) private var cx
    @Environment(\.xbinConfirm) private var confirm

    var body: some View {
        let context = cx
        let n = node
        let buttons = node.children.first { $0.type == "actions" }?.children.filter { $0.type == "button" } ?? []
        let copyAt = CopyWords.copyAction(buttons) { $0.props.string("copy") }
        let copyNode = copyAt.map { buttons[$0] }
        let copyIt: @MainActor (XbinNode) -> Void = { b in
            let t = b.props.string("copy") ?? ""
            if b.props.string("copyFormat") == "markdown" { context?.services.copyMarkdown(t) } else { context?.services.copy(t) }
        }
        let rest = buttons.enumerated().filter { $0.offset != copyAt }.map(\.element)
        MessageView(message: ChatMessage(id: node.key, props: node.props),
                    onLink: { url in context?.link(url, in: n) }, onTap: cx?.action(node, "tap"),
                    thinking: lead.map { ChatThinking(id: $0.key, props: $0.props) },
                    thinkingOpen: lead.map { openBinding($0, context) } ?? .constant(false)) {
            if copyNode != nil || !rest.isEmpty {
                HStack(spacing: 2) {
                    if let c = copyNode {
                        CopyMarkdownButton(label: c.props.nonEmpty("label") ?? CopyWords.label,
                                           text: { c.props.string("copy") ?? "" }, copy: { _ in copyIt(c) })
                    }
                    if !rest.isEmpty {
                        ActionsMenu(buttons: buttons, cx: context, confirm: confirm, label: "Message actions", compact: true)
                    }
                }
            }
        }
        .modifier(CopyAction(label: copyNode.map { $0.props.nonEmpty("label") ?? CopyWords.label }, copy: { if let c = copyNode { copyIt(c) } }))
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
    @Environment(\.xbin) private var cx

    var body: some View {
        let context = cx
        let n = node
        QuestionView(question: ChatQuestion(id: node.key, props: node.props),
                     onSubmit: { content in context?.emit(n, "submit", ["content": content]) },
                     onSkip: cx?.action(node, "skip"))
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
/// it (`reply {id}`), a `hint` under it.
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
        let extras = ComposerExtras(onContext: cx?.action(node, "context", byID),
                                    onRemoveContext: cx?.action(node, "remove-context", byID),
                                    onReply: cx?.action(node, "reply", byID),
                                    dictation: cx?.services.dictation, repliesLabel: cx?.services.suggestionsLabel,
                                    focus: cx?.services.composerFocus,
                                    controls: bar.isEmpty ? nil : AnyView(ComposerControls(bar: bar)),
                                    onPasteFiles: Attach.paste(to: node, cx: cx))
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

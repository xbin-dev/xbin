#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// A native tile's UI: the tree its runtime renders (a ``TreeStore`` fed
/// from the runtime's `xbn` messages), drawn with SwiftUI — one view per
/// primitive of the vocabulary (plans/native.md §8), user actions sent back
/// through `send` (`callAsyncJavaScript(call.functionBody, …)` on the
/// tile's runtime WebView).
///
/// ```swift
/// let store = TreeStore(savedState: saved)
/// // WKScriptMessageHandler "xbn": store.receive(body: message.body)
/// XbinTreeView(store: store, send: { call in runtime.call(call) }, services: services)
/// ```
///
/// The view observes the store: feed it messages as they arrive. When the
/// store fails (``TreeStore/failure``) the app shows the web tile instead
/// (§7.6); the view itself only draws a placeholder. Create the view once
/// per store (or pass an ``XbinTreeModel`` you keep): the model it builds is
/// kept for the view's lifetime, with the `send` and services it was given.
/// Its options follow what it is given each time (a card's kept copy
/// becoming live in the same view: ``XbinRenderOptions/live``, D350).
public struct XbinTreeView: View {
    @State private var context: XbinRenderContext
    private let options: XbinRenderOptions

    public init(store: TreeStore, send: @escaping @MainActor (RuntimeCall) -> Void,
                services: XbinServices = XbinServices(), options: XbinRenderOptions = XbinRenderOptions()) {
        let model = XbinTreeModel(store: store, send: send)
        _context = State(initialValue: XbinRenderContext(model: model, services: services, options: options))
        self.options = options
    }

    public init(model: XbinTreeModel, services: XbinServices = XbinServices(),
                options: XbinRenderOptions = XbinRenderOptions()) {
        _context = State(initialValue: XbinRenderContext(model: model, services: services, options: options))
        self.options = options
    }

    public var body: some View {
        RootView(model: context.model, compact: options.compact)
            .environment(\.xbin, context)
            .environment(\.xbinCompact, options.compact)
            .environment(\.xbinImages, context.images)
            .modifier(ConfirmHostModifier())
            .tint(XbinColor.tint)
            .onChange(of: options) { _, now in context.options = now }
    }
}

extension View {
    /// A tile's widget inside its card (D125): the card's inset around an
    /// ``XbinTreeView`` drawn with ``XbinRenderOptions/compact``, filling
    /// what's left. The card itself — frame, background, shape, the tap
    /// that opens the tile — is the screen grid's (``xbinWidgetCard()``
    /// draws one for snapshots and previews).
    public func xbinWidgetInset() -> some View {
        padding(XbinWidgetMetrics.inset)
            .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity, alignment: .topLeading)
    }

    /// A tile's card on a mobile screen (D350): the card body's 8-point
    /// inset around an ``XbinTreeView`` drawn with
    /// ``XbinRenderOptions/card``, filling the body under the app's title
    /// bar (``XbinCardGrid/bodySize(_:)``). The title bar, the card's
    /// frame, its fill and its accessibility container are the app's.
    public func xbinCardInset() -> some View {
        padding(XbinCardGrid.inset)
            .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity, alignment: .topLeading)
    }

    /// A tile's widget as a phone screen's card, as the app's grid draws
    /// one: its inset, the card's height and background, clipped to the
    /// card's rounded shape. The width is the grid's (one column, or both).
    public func xbinWidgetCard() -> some View {
        modifier(WidgetCard())
    }
}

/// A card’s height at the reader’s text size (D128): 132 pt at the default
/// size and below, growing with Dynamic Type above it
/// (``XbinWidgetMetrics/cardHeight(textScale:)``), so large text grows the
/// card instead of clipping the widget. The screen grid and
/// ``View/xbinWidgetCard()`` use it.
@propertyWrapper
public struct XbinCardHeight: DynamicProperty {
    @ScaledMetric(relativeTo: .body) private var scaled: CGFloat = CGFloat(XbinWidgetMetrics.cardHeight)

    public init() {}

    public var wrappedValue: CGFloat {
        CGFloat(XbinWidgetMetrics.cardHeight(textScale: Double(scaled) / XbinWidgetMetrics.cardHeight))
    }
}

private struct WidgetCard: ViewModifier {
    @XbinCardHeight private var height

    func body(content: Content) -> some View {
        let shape = RoundedRectangle(cornerRadius: XbinWidgetMetrics.cornerRadius, style: .continuous)
        content.xbinWidgetInset()
            .frame(height: height)
            .background(XbinColor.surface, in: shape)
            .clipShape(shape)
            .contentShape(shape)
    }
}

/// The root: full-screen primitives lay themselves out; anything else gets
/// a scrolling body with margins (the reference renderer's "loose" root). A
/// widget (compact) fills its card from the top, clipped, and never scrolls.
private struct RootView: View {
    let model: XbinTreeModel
    let compact: CardSize?

    static let fullScreen: Set<String> = ["screen", "nav", "fragment", "split", "tabs", "sheet", "transcript"]

    var body: some View {
        if let root = model.root {
            if compact != nil {
                // A widget with several top-level nodes comes as a fragment
                // root: they stack, as a vertical `stack` would.
                let top = root.type == "fragment" ? root.children : [root]
                // (Minimum 0 too: a frame with only a maximum grows to a
                // taller child, which the card would then center.)
                VStack(alignment: .leading, spacing: 8) { ForEach(top) { NodeView(node: $0) } }
                    .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity, alignment: .topLeading)
                    .clipped()
            } else if Self.fullScreen.contains(root.type) {
                TopLevelView(root: root)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) { NodeView(node: root) }
                        .padding(16)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .background(XbinColor.background)
            }
        } else if model.failure != nil {
            if compact != nil {
                Image(systemName: "exclamationmark.triangle").foregroundStyle(XbinColor.muted)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ContentUnavailableView("Native view unavailable", systemImage: "exclamationmark.triangle")
            }
        } else {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}

/// The tree's top level, full screen: one node, or a `fragment` of several —
/// the runtime makes it a fragment only while there are several (a sheet
/// beside the view, say). Both are drawn here as a fragment's content and
/// sheets, so the view keeps its identity when a sheet comes or goes: drawn
/// as the node itself, then as a fragment, everything under it was a new
/// view — the agent's split on a phone dropped the conversation pushed over
/// its list the moment Share opened (2026-10-08), a screen its scroll
/// position. A `split`, a bar of tabs or a `nav` that is all the tree draws, in the
/// app's stack, presents the sheets itself — from the screen in front
/// (``SplitSheets``).
private struct TopLevelView: View {
    let root: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        let layout = FragmentLayout(root.type == "fragment" ? root.children : [root])
        if root.type != "fragment" && layout.content.isEmpty {
            // A sheet on its own (a drawer draws itself in place).
            NodeView(node: root)
        } else if layout.content.count == 1 && (["split", "nav"].contains(layout.content[0].type) || TabsState.isBar(layout.content[0]))
            && cx?.options.hostNavigation == true && cx?.options.inlineSheets != true {
            NodeView(node: layout.content[0])
                .environment(\.xbinSplitSheets, true)
                .modifier(DrawersModifier(drawers: layout.drawers))
        } else if layout.content.count == 1 {
            NodeView(node: layout.content[0])
                .modifier(SheetsModifier(sheets: layout.sheets, drawers: layout.drawers))
        } else {
            VStack(spacing: 0) { ForEach(layout.content) { NodeView(node: $0) } }
                .modifier(SheetsModifier(sheets: layout.sheets, drawers: layout.drawers))
        }
    }
}

/// Draws one node: dispatches on the primitive. A primitive this renderer
/// doesn't know (a newer runtime) draws a neutral placeholder (tree.md §2).
struct NodeView: View {
    let node: XbinNode

    static let structure: Set<String> = [
        "fragment", "nav", "screen", "toolbar", "section", "stack", "list", "row", "actions", "disclosure",
        "tabs", "tab", "sheet", "split", "spacer", "divider", "separator", "pager",
    ]
    static let content: Set<String> = [
        "text", "markdown", "image", "icon", "badge", "notice", "progress", "chart", "code", "empty",
        "terminal", "canvas", "edits", "files", "player", "map",
    ]
    static let controls: Set<String> = ["button", "toggle", "field", "picker", "menu", "tokenfield"]
    static let chat: Set<String> = [
        "transcript", "message", "thinking", "toolcard", "approval", "question", "plan", "diff", "activity",
        "step", "steps", "dock", "composer", "card", "connection", "request", "session",
    ]
    // the control kit (D350, KitViews.swift)
    static let kit: Set<String> = [
        "grid", "group", "stat", "kv", "meter", "time", "avatar", "stepper", "slider", "skeleton", "agenda",
    ]

    var body: some View {
        let t = node.type
        if Self.structure.contains(t) {
            StructureNode(node: node)
        } else if Self.content.contains(t) {
            ContentNode(node: node)
        } else if Self.controls.contains(t) {
            ControlNode(node: node)
        } else if Self.chat.contains(t) {
            ChatNode(node: node)
        } else if Self.kit.contains(t) {
            KitNode(node: node)
        } else {
            UnknownNodeView(node: node)
        }
    }
}

/// The children of `node`, drawn in place.
struct ChildrenView: View {
    let node: XbinNode

    var body: some View {
        ForEach(node.children) { NodeView(node: $0) }
    }
}

private struct StructureNode: View {
    let node: XbinNode

    var body: some View {
        switch node.type {
        case "fragment": FragmentView(node: node)
        case "nav": NavView(node: node)
        case "screen": ScreenView(node: node)
        case "toolbar": ToolbarInline(node: node)
        // (inside these the screen's edges are not next to the content any more: xbinBleed)
        case "section": SectionView(node: node).environment(\.xbinBleed, 0)
        case "stack": StackView(node: node)
        case "list": ListNodeView(node: node).environment(\.xbinBleed, 0)
        case "row": RowView(node: node).environment(\.xbinBleed, 0)
        case "disclosure": DisclosureNodeView(node: node)
        case "tabs": TabsView(node: node)
        case "tab": ChildrenView(node: node)
        case "sheet": SheetView(node: node)
        case "split": SplitView(node: node)
        case "spacer": Spacer(minLength: 0)
        case "divider": Divider()
        case "separator": SeparatorNodeView(node: node)
        case "pager": PagerNodeView(node: node)
        default: EmptyView() // `actions`: drawn by its row or message
        }
    }
}

private struct ContentNode: View {
    let node: XbinNode
    @Environment(\.xbinPlacement) private var placement

    var body: some View {
        switch node.type {
        case "text": TextNodeView(node: node)
        case "markdown": MarkdownNodeView(node: node)
        case "image": ImageNodeView(node: node)
        case "icon": IconNodeView(node: node)
        case "badge": Pill(text: node.props.string("text") ?? "", tone: node.props.tone(), pulse: node.props.bool("pulse"),
                           small: placement == .toolbar)
        case "notice": NoticeView(node: node)
        case "progress": ProgressNodeView(node: node)
        case "chart": XbinChart(model: ChartModel(props: node.props))
        case "code": CodeNodeView(node: node)
        case "empty": EmptyNodeView(node: node).listRowSeparator(.hidden) // (it stands alone, wherever in a list)
        case "terminal": TerminalNodeView(node: node)
        case "edits": EditsNodeView(node: node)
        case "files": FilesNodeView(node: node)
        case "player": PlayerNodeView(node: node)
        case "map": MapNodeView(node: node)
        default: CanvasNodeView(node: node)
        }
    }
}

private struct ControlNode: View {
    let node: XbinNode

    var body: some View {
        switch node.type {
        case "button": ButtonNodeView(node: node)
        case "toggle": ToggleNodeView(node: node)
        case "field": FieldNodeView(node: node)
        case "picker": PickerNodeView(node: node)
        case "tokenfield": TokenFieldNodeView(node: node)
        default: MenuNodeView(node: node)
        }
    }
}

private struct ChatNode: View {
    let node: XbinNode

    var body: some View {
        switch node.type {
        case "transcript": TranscriptNodeView(node: node)
        case "message": MessageNodeView(node: node)
        case "thinking": ThinkingNodeView(node: node)
        case "toolcard": ToolCardNodeView(node: node)
        case "approval": ApprovalNodeView(node: node)
        case "question": QuestionNodeView(node: node)
        case "plan": PlanView(plan: ChatPlan(props: node.props))
        case "diff": DiffNodeView(node: node)
        case "steps": StepsNodeView(node: node)
        case "dock": DockNodeView(node: node)
        case "activity": ActivityView(activity: ChatActivity(props: node.props))
        case "step": StepView(step: ChatStep(props: node.props))
        case "card": CardNodeView(node: node)
        case "connection": ConnectionNodeView(node: node)
        case "request": TrustedNodeView(node: node)
        case "session": TrustedNodeView(node: node)
        default: ComposerNodeView(node: node)
        }
    }
}

private struct KitNode: View {
    let node: XbinNode

    var body: some View {
        switch node.type {
        case "grid": GridNodeView(node: node).environment(\.xbinBleed, 0)
        case "group": GroupNodeView(node: node).environment(\.xbinBleed, 0)
        case "stat": StatNodeView(node: node)
        case "kv": KVNodeView(node: node)
        case "agenda": AgendaNodeView(node: node)
        case "meter": MeterNodeView(node: node)
        case "time": TimeNodeView(node: node)
        case "avatar": AvatarNodeView(node: node)
        case "stepper": StepperNodeView(node: node)
        case "slider": SliderNodeView(node: node)
        default: SkeletonNodeView(node: node)
        }
    }
}

/// A primitive this renderer doesn't draw.
struct UnknownNodeView: View {
    let node: XbinNode

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: XbinIcons.UI.unknown)
            Text(verbatim: node.type)
        }
        .font(.footnote)
        .foregroundStyle(XbinColor.muted)
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(XbinColor.border, style: StrokeStyle(lineWidth: 1, dash: [4, 3])))
    }
}
#endif

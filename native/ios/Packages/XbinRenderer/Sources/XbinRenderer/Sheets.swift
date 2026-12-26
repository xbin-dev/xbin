#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

/// `sheet`: presented while `open` (default true); swiping it away reports
/// `dismiss` (→ `open: false`). Its `toolbar` goes to the sheet's bar: a
/// plain button as the cancel action, primary ones as the confirm action.
/// Rev 3 (D419): `detents="fit"` is as tall as what it holds
/// (``SheetDetents``); one that `hold`s stays when it is swiped down and
/// reports `attempt` (``SheetHoldProbe``) — both beside the content, whose
/// identity they never touch.
/// `edge="leading"` is a drawer (``DrawerLayer``), laid over its container
/// rather than presented.
struct SheetView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinNav) private var nav

    var body: some View {
        let props = SheetProps(node)
        if cx?.options.still == true && !props.isDrawer {
            // a kept copy presents nothing (XbinRenderOptions.still)
            EmptyView()
        } else if props.isDrawer {
            // A drawer reached here (not laid over a container: the root,
            // a list row) draws itself in place.
            DrawerLayer(node: node)
        } else if cx?.options.inlineSheets == true {
            if props.isOpen { InlineSheet(node: node) }
        } else {
            let presented = mainBinding(
                get: { SheetProps(node).isOpen },
                set: { open in
                    if !open && SheetProps(node).isOpen { cx?.emit(node, "dismiss") }
                }
            )
            let context = cx
            Group {
                if props.isFull {
                    // `full` (rev 2): a full-screen cover — no swipe to dismiss.
                    Color.clear
                        .frame(width: 0, height: 0)
                        .fullScreenCover(isPresented: presented) {
                            SheetContent(node: node)
                                .modifier(FrontLayer())
                                .environment(\.xbin, context)
                                .environment(\.xbinImages, context?.images)
                                .environment(\.xbinInTabBar, false)
                                .modifier(ConfirmHostModifier())
                                .tint(XbinColor.tint)
                        }
                } else {
                    Color.clear
                        .frame(width: 0, height: 0)
                        .sheet(isPresented: presented) {
                            SheetContent(node: node)
                                .modifier(FrontLayer())
                                .modifier(SheetDetents(detents: props.detents))
                                .interactiveDismissDisabled(props.holds)
                                .background {
                                    if node.binds("hold") || node.listens(to: "attempt") {
                                        SheetHoldProbe { if SheetProps(node).holds { context?.emit(node, "attempt") } }
                                            .frame(width: 0, height: 0)
                                            .accessibilityHidden(true)
                                    }
                                }
                                .environment(\.xbin, context)
                                .environment(\.xbinImages, context?.images)
                                .environment(\.xbinInTabBar, false)
                                .modifier(ConfirmHostModifier())
                                .tint(XbinColor.tint)
                        }
                }
            }
            .modifier(PenDown(open: props.isOpen))
        }
    }
}

/// As a sheet or a drawer opens, who was writing under it has put the pen
/// down: the keyboard is of what is under it, and would stand over it. A
/// field of its own with `focus` asks for the caret after this, once it is on
/// the screen; closing it brings the keyboard back to nobody.
private struct PenDown: ViewModifier {
    let open: Bool

    func body(content: Content) -> some View {
        content.onChange(of: open, initial: true) { _, now in if now { XbinKeyboard.hide() } }
    }
}

/// What a sheet shows: its one screen/nav as is, else its children in a
/// form with the sheet's title and toolbar; a sheet among its children
/// (rev 2) presents over it.
///
/// Closed and emptied in one go by the tile, it shows what it held until it
/// has slid away: it went as a white page with a cross alone (2026-12-26).
struct SheetContent: View {
    let node: XbinNode
    @State private var held = Held()

    private final class Held { var props: SheetProps? }

    var body: some View {
        SheetContentBody(node: node, props: shown)
            .modifier(SheetsModifier(sheets: SheetProps(node).nested))
    }

    private var shown: SheetProps {
        let now = SheetProps(node)
        if !now.isOpen, now.body.isEmpty, let was = held.props { return was }
        held.props = now
        return now
    }
}

private struct SheetContentBody: View {
    let node: XbinNode
    let props: SheetProps
    @Environment(\.xbin) private var cx

    var body: some View {
        if props.isWhole {
            NodeView(node: props.body[0])
                .environment(\.xbinNav, XbinNavFlags(inNavigation: false, pushed: false, inSheet: true))
        } else {
            NavigationStack {
                SheetBody(nodes: props.body, fits: props.fits)
                    .navigationTitle(props.title ?? "")
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        SheetToolbar(toolbar: props.toolbar) { cx?.emit(node, SheetProps(node).closing) }
                    }
            }
            .environment(\.xbinNav, XbinNavFlags(inNavigation: true, pushed: false, inSheet: true))
        }
    }
}

/// A sheet's children: a form, unless it holds a transcript (which scrolls
/// itself), or fits what it holds (rev 3): then as on a scroll screen, a
/// layout whose height is known at once — a form's isn't until its rows
/// were drawn.
private struct SheetBody: View {
    let nodes: [XbinNode]
    var fits = false

    var body: some View {
        if nodes.contains(where: { $0.type == "transcript" }) {
            VStack(spacing: 0) { ForEach(nodes) { NodeView(node: $0) } }
                .environment(\.xbinPlacement, .free)
        } else if fits {
            FittedBody(nodes: nodes)
        } else {
            Form { ForEach(nodes) { NodeView(node: $0) } }
                .environment(\.xbinPlacement, .list)
        }
    }
}

private struct SheetToolbar: ToolbarContent {
    let toolbar: XbinNode?
    let dismiss: () -> Void

    var body: some ToolbarContent {
        let items = toolbar?.children ?? []
        let cancel = items.first { $0.type == "button" && $0.props.string("role") == "plain" }
        let confirm = items.filter { $0 !== cancel && $0.type == "button" && $0.props.string("role") == "primary" }
        let rest = items.filter { n in n !== cancel && !confirm.contains { $0 === n } }
        ToolbarItem(placement: .cancellationAction) {
            Group {
                if let cancel {
                    NodeView(node: cancel).fixedSize()
                } else {
                    Button(action: dismiss) { Image(systemName: XbinIcons.UI.close) }
                        .accessibilityLabel("Close")
                }
            }
            .environment(\.xbinPlacement, .toolbar)
        }
        ToolbarItemGroup(placement: .primaryAction) {
            ForEach(rest) { NodeView(node: $0).fixedSize() }.environment(\.xbinPlacement, .toolbar)
        }
        ToolbarItemGroup(placement: .confirmationAction) {
            ForEach(confirm) { NodeView(node: $0).fixedSize() }.environment(\.xbinPlacement, .toolbar)
        }
    }
}

/// An open sheet drawn in place — a card over the bottom of the view with a
/// scrim — for snapshots and previews (``XbinRenderOptions/inlineSheets``).
private struct InlineSheet: View {
    let node: XbinNode
    @State private var fit = SheetFit()

    var body: some View {
        let props = SheetProps(node)
        let fraction: CGFloat = props.isFull ? 1 : props.detents.first == .medium ? 0.56 : 0.92
        let fitted = props.fits && fit.height > 0 ? fit.height + 17 : nil // (its grabber)
        ZStack(alignment: .bottom) {
            Color.black.opacity(0.28).ignoresSafeArea()
            VStack(spacing: 0) {
                if !props.isFull {
                    Capsule().fill(XbinColor.muted.opacity(0.5)).frame(width: 36, height: 5).padding(.vertical, 6)
                }
                SheetContent(node: node).environment(\.xbinSheetFit, props.fits ? fit : nil)
            }
            .frame(maxWidth: .infinity)
            .containerRelativeFrame(.vertical) { length, _ in min(fitted ?? length * fraction, length) }
            .background(XbinColor.background,
                        in: UnevenRoundedRectangle(topLeadingRadius: 14, topTrailingRadius: 14, style: .continuous))
            .modifier(ConfirmHostModifier())
        }
    }
}

/// `sheet edge="leading"`: a drawer that slides in from the leading edge
/// over the view it is laid on (the reference renderer's
/// `.sheet.edge-leading`: 86 % of the width, at most 400 points), over a
/// dimmed backdrop. A tap on the backdrop, dragging the backdrop towards
/// the leading edge, or the accessibility escape gesture closes it and
/// reports `dismiss` (→ `open: false`); its own content is the sheet's (a
/// whole screen, or its children in a form with its title and toolbar).
/// The drawer itself doesn't follow drags: its rows' swipe actions go the
/// same way.
struct DrawerLayer: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @State private var offset: CGFloat = 0

    var body: some View {
        let open = SheetProps(node).isOpen
        GeometryReader { geo in
            let width = CGFloat(DrawerMetrics.width(container: Double(geo.size.width)))
            ZStack(alignment: .leading) {
                if open {
                    Color.black
                        .opacity(DrawerMetrics.scrim(offset: Double(offset), width: Double(width)))
                        .ignoresSafeArea()
                        .contentShape(Rectangle())
                        .onTapGesture { dismiss() }
                        .gesture(backdropDrag(width: width))
                        .accessibilityHidden(true)
                        .transition(.opacity)
                    DrawerPanel(node: node)
                        .frame(width: width)
                        .frame(maxHeight: .infinity)
                        .background(XbinColor.background)
                        .clipShape(UnevenRoundedRectangle(bottomTrailingRadius: 16, topTrailingRadius: 16, style: .continuous))
                        .shadow(color: Color.black.opacity(0.18), radius: 18, x: 0, y: 0)
                        .ignoresSafeArea(edges: .vertical)
                        .offset(x: -offset)
                        .accessibilityAddTraits(.isModal)
                        .accessibilityAction(.escape) { dismiss() }
                        .transition(.move(edge: .leading))
                }
            }
            .frame(width: geo.size.width, height: geo.size.height, alignment: .leading)
        }
        .allowsHitTesting(open)
        .animation(.snappy(duration: 0.3), value: open)
        .onChange(of: open) { offset = 0 }
        .modifier(PenDown(open: open))
    }

    private func dismiss() {
        let props = SheetProps(node)
        guard props.isOpen else { return }
        if props.holds { withAnimation(.snappy) { offset = 0 } } // (rev 3: it stays, and the tile hears of it)
        cx?.emit(node, props.closing)
    }

    /// The backdrop follows a drag towards the leading edge; letting go
    /// past a third of the drawer (or flinging it) closes it.
    private func backdropDrag(width: CGFloat) -> some Gesture {
        DragGesture(minimumDistance: 8)
            .onChanged { value in
                offset = CGFloat(DrawerMetrics.offset(translation: Double(value.translation.width)))
            }
            .onEnded { value in
                let moved = DrawerMetrics.offset(translation: Double(value.translation.width))
                let predicted = DrawerMetrics.offset(translation: Double(value.predictedEndTranslation.width))
                if DrawerMetrics.dismisses(offset: moved, predicted: predicted, width: Double(width)) {
                    dismiss()
                } else {
                    withAnimation(.snappy) { offset = 0 }
                }
            }
    }
}

/// A drawer's content: the sheet's, with its own confirmation host.
private struct DrawerPanel: View {
    let node: XbinNode

    var body: some View {
        SheetContent(node: node)
            .modifier(FrontLayer())
            .environment(\.xbinInTabBar, false)
            .modifier(ConfirmHostModifier())
    }
}

// MARK: - As tall as what it holds (rev 3)

/// What a sheet that fits needs: its content's height and its bar's, as they
/// are drawn. The body writes them, ``SheetDetents`` reads the sum.
@MainActor
@Observable
final class SheetFit {
    var content: CGFloat = 0
    var bar: CGFloat = 0
    /// 0 until the body was measured.
    var height: CGFloat { content > 0 ? (content + bar).rounded(.up) : 0 }
}

private struct SheetFitKey: EnvironmentKey {
    static var defaultValue: SheetFit? { nil }
}

extension EnvironmentValues {
    /// The sheet this content is in fits it: measure into this.
    var xbinSheetFit: SheetFit? {
        get { self[SheetFitKey.self] }
        set { self[SheetFitKey.self] = newValue }
    }
}

/// A sheet's detents. With `fit` among them the sheet starts as tall as its
/// content and follows it; one taller than the screen allows is held to that
/// by the system, and its body scrolls.
struct SheetDetents: ViewModifier {
    let detents: [SheetProps.Detent]
    @State private var fit = SheetFit()
    /// The detent the person dragged it to; nil: the fitted one.
    @State private var other: PresentationDetent?

    func body(content: Content) -> some View {
        if detents.contains(.fit) {
            let fitted: PresentationDetent = fit.height > 0 ? .height(fit.height) : .medium
            let all = Set(detents.map { $0 == .fit ? fitted : Self.system($0) })
            let selection = mainBinding(get: { other.flatMap { all.contains($0) ? $0 : nil } ?? fitted },
                                        set: { other = $0 == fitted ? nil : $0 })
            content
                .environment(\.xbinSheetFit, fit)
                .presentationDetents(all, selection: selection)
        } else {
            content.presentationDetents(Set(detents.map(Self.system)))
        }
    }

    private static func system(_ d: SheetProps.Detent) -> PresentationDetent { d == .medium ? .medium : .large }
}

/// The children of a sheet that fits them: laid out as a scroll screen's,
/// rows that follow each other in one card.
private struct FittedBody: View {
    let nodes: [XbinNode]
    @Environment(\.xbinSheetFit) private var fit

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                ForEach(Array(FittedRuns.runs(nodes).enumerated()), id: \.offset) { _, run in
                    if run[0].type == "row" { CardGroup(nodes: run) } else { ForEach(run) { NodeView(node: $0) } }
                }
            }
            .padding(.horizontal, 16)
            .padding(.top, 8)
            .padding(.bottom, 16)
            .frame(maxWidth: .infinity, alignment: .leading)
            .environment(\.xbinBleed, 16)
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { fit?.content = $0 }
        }
        .scrollBounceBehavior(.basedOnSize)
        .onGeometryChange(for: CGFloat.self) { $0.safeAreaInsets.top } action: { fit?.bar = $0 }
        .environment(\.xbinPlacement, .free)
    }
}

/// A whole `screen` in a sheet that fits: its own scroll view says how tall
/// it is (a list's height settles as its rows are drawn).
struct SheetFitMeasure: ViewModifier {
    let active: Bool
    @Environment(\.xbinSheetFit) private var fit

    func body(content: Content) -> some View {
        if active, let fit {
            content.onScrollGeometryChange(for: CGFloat.self) { $0.contentSize.height + $0.contentInsets.top } action: { _, h in
                fit.content = h
            }
        } else {
            content
        }
    }
}

// MARK: - One that holds (rev 3)

/// Tells when the person tried to close a sheet that holds: a swipe down, or
/// a tap outside on an iPad. SwiftUI's `interactiveDismissDisabled` keeps the
/// sheet up but says nothing; UIKit tells the presentation controller's
/// delegate, which is SwiftUI's own. This view, of no size, behind the
/// sheet's content, puts itself in between: it hears of the attempt and
/// passes everything on, so the sheet closes, reports and moves between its
/// detents as ever.
private struct SheetHoldProbe: UIViewControllerRepresentable {
    let attempt: @MainActor () -> Void

    func makeUIViewController(context: Context) -> Probe {
        let p = Probe()
        p.attempt = attempt
        return p
    }

    func updateUIViewController(_ probe: Probe, context: Context) {
        probe.attempt = attempt
        probe.listen()
    }

    final class Probe: UIViewController {
        var attempt: @MainActor () -> Void = {}
        /// The delegate in between: UIKit holds it weakly.
        private var between: Between?

        override func didMove(toParent parent: UIViewController?) {
            super.didMove(toParent: parent)
            listen()
        }

        override func viewDidAppear(_ animated: Bool) {
            super.viewDidAppear(animated)
            listen()
        }

        /// Between the presentation and its delegate — again whenever SwiftUI
        /// has put its own back.
        func listen() {
            var presented: UIViewController = self
            while let p = presented.parent { presented = p }
            guard presented.presentingViewController != nil, let presentation = presented.presentationController else { return }
            if presentation.delegate is Between { return }
            let b = Between(next: presentation.delegate) { [weak self] in self?.attempt() }
            between = b
            presentation.delegate = b
        }
    }

    final class Between: NSObject, UISheetPresentationControllerDelegate {
        nonisolated(unsafe) private weak var next: (any UIAdaptivePresentationControllerDelegate)?
        private let attempt: @MainActor () -> Void

        init(next: (any UIAdaptivePresentationControllerDelegate)?, attempt: @escaping @MainActor () -> Void) {
            self.next = next
            self.attempt = attempt
        }

        func presentationControllerDidAttemptToDismiss(_ presentationController: UIPresentationController) {
            attempt()
            next?.presentationControllerDidAttemptToDismiss?(presentationController)
        }

        // everything else is SwiftUI's
        #if canImport(ObjectiveC) // (not in the type check on Linux)
        nonisolated override func responds(to aSelector: Selector!) -> Bool {
            super.responds(to: aSelector) || next?.responds(to: aSelector) == true
        }

        nonisolated override func forwardingTarget(for aSelector: Selector!) -> Any? {
            if let next, next.responds(to: aSelector) { return next }
            return super.forwardingTarget(for: aSelector)
        }
        #endif
    }
}
#endif

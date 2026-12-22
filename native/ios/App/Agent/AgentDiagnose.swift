import SwiftUI
import UIKit
import WebKit
import XbinAgent
import XbinCore
import XbinRenderer

// "Diagnose context" in the app (D355; the owner: "right click (on chat
// name/project/tab/some-relevant-ux-element) -> menu -> diagnose context
// pulls up a very sophisticated agent context debug screen"). The app has
// the entries and a compact native sheet with "Why?" (AgentTraceSheet);
// the full graph and the 3D views are the web debugger, shown here full
// screen in a web view of its own, signed in, with the app's own Done.
//
// Where it opens (TraceOpen, XbinCore): a tile agent session's debugger is
// xbind's page `/xbin/trace#s=<session>` (`#h=` for an ended one), reached
// by a one-shot web ticket as "Edit on the web" is (XbindPage.trace); a
// conversation of an agent template — the workspace agent's — is that
// tile's own page in debug mode (`#debug&trace=<run>`), a page of the tile
// under its frame token. Neither page strands the person: the app's Done
// (and Esc on a keyboard) always leaves; xbind's page has no Close of its
// own, and a conversation's page says "Closed" in place when its own Close
// is used.

/// Whether the entries show: this xbind serves the debugger (`trace/1`).
@MainActor
enum Diagnose {
    static func served(_ w: WorkspaceModel) -> Bool { TraceFeature.served(w.whoami) }
}

/// The menu item every native agent menu carries.
struct DiagnoseMenuItem: View {
    let action: () -> Void
    var body: some View {
        Button(TraceWords.item, systemImage: "chart.xyaxis.line", action: action)
            .accessibilityIdentifier("diagnose-context")
    }
}

/// "Why?" on an agent's message (D355): the compact sheet asks an analysis
/// about it. The session's screen hands its rows the way to ask
/// (`agentWhy`, nil where there is no debugger); a message is named as the
/// debugger's sources name it (web/trace/open.js `msgRef`).
enum AgentWhy {
    static func ref(_ m: XbinAgent.Message) -> String { "msg:" + (m.messageId.isEmpty ? m.id : m.messageId) }
}

private struct AgentWhyKey: EnvironmentKey {
    static let defaultValue: (@MainActor (String, TraceAbout?) -> Void)? = nil
}
extension EnvironmentValues {
    /// Asks Why? about a ref, with what it is about as the screen has it.
    var agentWhy: (@MainActor (String, TraceAbout?) -> Void)? {
        get { self[AgentWhyKey.self] }
        set { self[AgentWhyKey.self] = newValue }
    }
}

/// The message's Why?, beside its Copy as Markdown.
struct AgentWhyButton: View {
    let ref: String
    /// The message's text, read at the tap (a message still being written: what has arrived).
    var about: (@MainActor () -> TraceAbout?)? = nil
    @Environment(\.agentWhy) private var why
    var body: some View {
        if let why {
            Button { why(ref, about?()) } label: {
                Image(systemName: "questionmark.circle").font(.footnote.weight(.semibold))
                    .foregroundStyle(XbinColor.muted)
                    .frame(minWidth: 30, minHeight: 30)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .accessibilityLabel(Text(verbatim: TraceWords.why))
            .accessibilityHint(Text(verbatim: TraceWords.whyTitle))
            .accessibilityIdentifier("agent-why")
        }
    }
}

/// A screen whose bar has no ⋯ of its own (a past session's, read-only):
/// one with Diagnose context and, where its agent read images, Recent media.
struct DiagnoseOnlyMenu: ViewModifier {
    let open: TraceOpen?
    @Binding var diagnose: TraceOpen?
    var media: AgentMediaModel? = nil
    func body(content: Content) -> some View {
        content.toolbar {
            if open != nil || media != nil {
                ToolbarItem(placement: .primaryAction) {
                    Menu {
                        if let media { RecentMediaMenuItem(media: media) }
                        if let o = open { DiagnoseMenuItem { diagnose = o } }
                    } label: { Image(systemName: "ellipsis.circle") }
                        .accessibilityLabel("More")
                }.preferVerticalBar()
            }
        }
    }
}

extension View {
    /// Presents "Diagnose context" for `item`: on an iPhone a tile agent
    /// session's compact sheet first (its "Open the full debugger" one tap
    /// further); anywhere else — an iPad, a conversation's own page — the
    /// full debugger at once.
    func diagnoseCover(_ item: Binding<TraceOpen?>, workspace: WorkspaceModel) -> some View {
        modifier(DiagnoseCover(item: item, workspace: workspace))
    }
}

struct DiagnoseCover: ViewModifier {
    @Binding var item: TraceOpen?
    let workspace: WorkspaceModel
    @Environment(\.horizontalSizeClass) private var size
    @State private var sheet: TraceOpen?
    @State private var full: TraceOpen?
    @State private var thenFull: TraceOpen?

    func body(content: Content) -> some View {
        content
            .onChange(of: item) { _, v in
                guard let v else { return }
                item = nil
                if size == .compact, v.pageFragment != nil { sheet = v } else { full = v }
            }
            .sheet(item: $sheet, onDismiss: {
                if let o = thenFull { thenFull = nil; full = o }
            }) { o in
                TraceSheetView(workspace: workspace, open: o) { at in
                    var f = o
                    if let at { f = TraceOpen(o.target, at: at.at, view: at.view, title: o.title) }
                    thenFull = f
                    sheet = nil
                }
            }
            .fullScreenCover(item: $full) { o in
                TraceFullScreen(workspace: workspace, open: o) { full = nil }
            }
    }
}

/// The web debugger, full screen: xbind's page or the conversation's own,
/// with Done (Esc), Reload, and the page's own back.
struct TraceFullScreen: View {
    let workspace: WorkspaceModel
    let open: TraceOpen
    let done: () -> Void

    @State private var controller: WebTileController?

    var body: some View {
        NavigationStack {
            ZStack(alignment: .top) {
                if let c = controller {
                    WebViewHost(webView: c.webView)
                        .ignoresSafeArea(.container, edges: .bottom)
                        .accessibilityIdentifier("trace-web")
                    if c.isLoading, c.progress < 1 {
                        ProgressView(value: c.progress).progressViewStyle(.linear).tint(.accentColor)
                    }
                    if let err = c.loadError {
                        ContentUnavailableView {
                            Label("Can't open the debugger", systemImage: "exclamationmark.triangle")
                        } description: {
                            Text(verbatim: err)
                        } actions: {
                            Button("Try again") { c.reload() }.xbinPrimary()
                        }
                        .background(.background)
                    }
                } else {
                    ProgressView().controlSize(.large).padding(.top, 80)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            .background(XbinColor.surface)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(TraceWords.done, action: done)
                        .keyboardShortcut(.cancelAction)
                        .accessibilityIdentifier("trace-done")
                }
                ToolbarItem(placement: .principal) {
                    VStack(spacing: 0) {
                        Text(verbatim: TraceWords.item).font(.headline).lineLimit(1)
                        if !open.title.isEmpty {
                            Text(verbatim: open.title).font(.caption).foregroundStyle(XbinColor.muted).lineLimit(1)
                        }
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityAddTraits(.isHeader)
                }
                ToolbarItemGroup(placement: .primaryAction) {
                    if controller?.canGoBack == true {
                        Button { controller?.goBack() } label: { Image(systemName: "arrow.uturn.backward") }
                            .accessibilityLabel("Page back")
                    }
                    Button { controller?.reload() } label: { Image(systemName: "arrow.clockwise") }
                        .accessibilityLabel("Reload")
                }
            }
            .alert(controller?.jsDialog?.message ?? "", isPresented: Binding(get: { controller?.jsDialog != nil }, set: { _ in })) {
                JSDialogButtons(dialog: controller?.jsDialog) { ok, text in
                    let d = controller?.jsDialog
                    controller?.jsDialog = nil
                    d?.answer(ok, text)
                }
            }
        }
        .onAppear { if controller == nil { start() } }
        .onDisappear { controller?.close() }
    }

    private func start() {
        let c: WebTileController
        if let frag = open.pageFragment {
            // xbind's own page, signed in by its web ticket (never the plain page)
            workspace.setPageFragment(.trace, frag)
            c = WebTileController(page: .trace, workspace: workspace)
        } else if case .run(let tile, _) = open.target, let frag = open.tileFragment {
            // the conversation's own page in debug mode: a page of its tile
            c = WebTileController(workspace: workspace, tile: tile, canOpenLinks: workspace.tile(tile)?.canOpenLinks ?? false,
                                  fragment: frag)
        } else {
            return
        }
        controller = c
        c.load()
    }
}

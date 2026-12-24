import SwiftUI
import UIKit
import XbinCore
import XbinRenderer
import XbinRendererModel

// A tip's **Learn more** (D414): a page of xbin's own docs, over whatever
// the person reads. The docs are the workspace's (`/docs/…`, behind its
// sign-in), so the page opens in a web view of the app's own, signed in by a
// one-shot web ticket as a chrome tile is (WebTileController); it is shown,
// and changes nothing.

/// The docs page, with Done.
struct DocsSheet: View {
    @State private var controller: WebTileController
    let done: () -> Void

    init(workspace: WorkspaceModel, href: String, done: @escaping () -> Void) {
        _controller = State(initialValue: WebTileController(docs: href, workspace: workspace))
        self.done = done
    }

    var body: some View {
        NavigationStack {
            WebViewHost(webView: controller.webView)
                .ignoresSafeArea(.container, edges: .bottom)
                .overlay(alignment: .top) {
                    if controller.isLoading, controller.progress < 1 { ProgressView(value: controller.progress).progressViewStyle(.linear) }
                }
                .overlay {
                    if let err = controller.loadError {
                        ContentUnavailableView {
                            Label("Can't open the docs", systemImage: "exclamationmark.triangle")
                        } description: {
                            Text(verbatim: err)
                        } actions: {
                            Button("Try again") { controller.reload() }.xbinPrimary()
                        }
                        .background(.background)
                    }
                }
                .navigationTitle("Docs")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    if controller.canGoBack {
                        ToolbarItem(placement: .topBarLeading) {
                            Button { controller.goBack() } label: { Image(systemName: "chevron.backward") }.accessibilityLabel("Back")
                        }
                    }
                    ToolbarItem(placement: .confirmationAction) { Button("Done", action: done) }
                }
        }
        .accessibilityIdentifier("docs-sheet")
        .onAppear { controller.load() }
        .onDisappear { controller.close() }
    }
}

/// Presents it over what is on top: a tip sits in a popover, that in a
/// sheet or a screen, so no view of theirs holds the sheet.
@MainActor
enum Docs {
    /// Learn more for the tips of `workspace`'s screens.
    static func opener(_ workspace: WorkspaceModel) -> @MainActor (String) -> Void {
        { [weak workspace] href in
            guard let workspace, XbinTip.isDoc(href) else { return }
            Task { await show(href, workspace) }
        }
    }

    private static func show(_ href: String, _ workspace: WorkspaceModel) async {
        // (the tip's popover is going: UIKit presents nothing from a controller that is)
        for _ in 0..<40 {
            if let top = top(), !(top is UIAlertController), top.transitionCoordinator == nil {
                let host = UIHostingController(rootView: AnyView(EmptyView()))
                host.rootView = AnyView(DocsSheet(workspace: workspace, href: href) { [weak host] in host?.dismiss(animated: true) }
                    .tint(XbinColor.accentText))
                top.present(host, animated: true)
                return
            }
            try? await Task.sleep(nanoseconds: 25_000_000)
        }
    }

    /// The controller on top of the window in front; nil while one is leaving.
    private static func top() -> UIViewController? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        guard let window = (scenes.first { $0.activationState == .foregroundActive } ?? scenes.first)?.windows.first(where: \.isKeyWindow),
              var top = window.rootViewController else { return nil }
        while let next = top.presentedViewController {
            if next.isBeingDismissed { return nil }
            top = next
        }
        return top
    }
}

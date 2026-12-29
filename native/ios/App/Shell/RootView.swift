import SwiftUI
import UIKit
import XbinCore
import XbinRenderer

/// One window's root: its workspace full screen (the Welcome when there is
/// none, Onboarding.swift), the switcher over it (a two-finger swipe down,
/// a tap on the title, ⌘1…⌘9 — never a docked rail, §4), the add-workspace
/// sheet, the lock. Every window (iPad, Stage
/// Manager, the Mac) has its own selection and navigation — windows are
/// tabs — kept across launches in `@SceneStorage`; a window opened with
/// `openWindow(value:)` (a dragged tile, "Open in New Window") starts on
/// that value.
struct RootView: View {
    /// The window's `WindowGroup(for:)` value (nil for the first window).
    @Binding var target: WindowTarget?

    @Environment(AppModel.self) private var app
    @Environment(\.scenePhase) private var phase
    @State private var scene = SceneModel()
    @State private var restored = false
    @SceneStorage("xbin.workspace") private var storedWorkspace = ""
    @SceneStorage("xbin.surface") private var storedTarget = ""

    var body: some View {
        @Bindable var scene = scene
        ZStack {
            if let w = scene.selected {
                WorkspaceView(workspace: w, nav: scene.nav(for: w))
                    .id(w.id)
                    .modifier(DuoOpenGeometry())
            } else {
                WelcomeView()
            }
            if scene.showSwitcher {
                SwitcherOverlay()
                    .transition(.move(edge: .top).combined(with: .opacity))
                    .zIndex(1)
            }
            if app.locked {
                LockView().zIndex(2)
            }
        }
        .animation(.snappy, value: scene.showSwitcher)
        .background(TwoFingerSwipeDown { withAnimation { scene.showSwitcher = true } })
        .background { WorkspaceShortcuts() }
        .background(KeyWindowReporter { app.focus(scene) })
        .background(TileAnchor()) // a tile's undo answers a shake here; a choice's popover points at the last touch (D421)
        .sheet(item: $scene.addRequest) { request in
            AddWorkspaceSheet(request: request).environment(scene)
        }
        .sheet(isPresented: $scene.showInbox, onDismiss: { scene.inboxDismissed() }) { InboxView().environment(scene) }
        .sheet(isPresented: $scene.showSettings) { SettingsView().environment(scene) }
        .sheet(isPresented: $scene.showConnection) {
            if let w = scene.selected { ConnectionSheet(workspace: w).environment(scene) }
        }
        // Links and Handoff go to a window already open (the one in front)
        // rather than making a new one; a dragged tile still makes its own.
        .handlesExternalEvents(preferring: ["*"], allowing: ["*"])
        .onOpenURL { scene.open(url: $0) }
        .onContinueUserActivity(HandoffActivity.type) { activity in
            restored = true
            if let link = HandoffActivity.link(activity) { scene.open(link: link) }
        }
        // A web URL handed over (Handoff from a browser, a universal link where
        // the app's link domain allows one): the workspace agent's page of a
        // workspace this app has opens the agent (D241); anything else stays
        // the browser's.
        .onContinueUserActivity(NSUserActivityTypeBrowsingWeb) { activity in
            guard let url = activity.webpageURL,
                  let link = HandoffLink.agentLink(webURL: url, origins: app.workspaces.map { ($0.id, $0.origin) }) else { return }
            restored = true
            scene.open(link: link)
        }
        .userActivity(HandoffActivity.type, isActive: AppSettings.handoff && scene.selected != nil) { activity in
            if let w = scene.selected {
                HandoffActivity.fill(activity, w, scene.existingNav(w.id)?.surface, agent: scene.showAgent && w.agent.chip.shown)
            }
        }
        .onAppear(perform: appeared)
        .onChange(of: phase) { _, p in phaseChanged(p) }
        .onChange(of: scene.current) { _, t in remember(t) }
        // The person's theme in the workspace this window shows, else the
        // phone's (D185).
        .preferredColorScheme(WindowAppearance.colorScheme(for: scene.selected?.appearance))
        // Outermost, so the backgrounds (the ⌘ shortcuts) and the sheets
        // above see this window's model too.
        .environment(scene)
    }

    private func appeared() {
        if app.register(scene) { restored = true }
        phaseChanged(phase)
        guard !restored else { return }
        restored = true
        // This window's own last place, else the value it was opened with,
        // else where the user was last. After a run that ended in the
        // foreground (a crash), just the workspace until the remote switch
        // has been read (AppModel.cautiousRestore).
        if let t = WindowTarget(encoded: storedTarget), app.workspace(t.workspace) != nil {
            scene.show(t.restoring(afterUncleanExit: app.cautiousRestore))
        } else if !storedWorkspace.isEmpty, app.workspace(storedWorkspace) != nil {
            scene.select(storedWorkspace)
        } else if let t = target, app.workspace(t.workspace) != nil {
            scene.show(t.restoring(afterUncleanExit: app.cautiousRestore))
        } else if let id = app.lastSelectedID ?? app.workspaces.first?.id {
            scene.select(id)
        }
    }

    private func phaseChanged(_ p: ScenePhase) {
        scene.isForeground = p != .background
        if p == .active { app.focus(scene) }
        app.updateSockets()
    }

    private func remember(_ t: WindowTarget?) {
        storedWorkspace = t?.workspace ?? ""
        storedTarget = t?.encoded ?? ""
        // The window's value follows what it shows, so "open in a new
        // window" for a place already open brings that window forward.
        if target != t { target = t }
    }
}

/// A window's appearance (D185): Debug builds' `-XbinAppearance`, else the
/// person's theme in the workspace the window shows (the web shell's
/// Settings → Theme), else the phone's (nil) — as the tiles' own pages
/// follow it through xbind's injected meta.
enum WindowAppearance {
    static func colorScheme(for theme: AppearancePref?) -> ColorScheme? {
        if let d = debugColorScheme { return d }
        switch theme {
        case .light?: return .light
        case .dark?: return .dark
        case .system?, nil: return nil
        }
    }

    /// Debug builds' `-XbinAppearance light|dark`: the UI tests take their
    /// screenshots in both (a simulator's own appearance is set from outside).
    static var debugColorScheme: ColorScheme? {
        #if DEBUG
        switch UserDefaults.standard.string(forKey: "XbinAppearance") {
        case "dark": return .dark
        case "light": return .light
        default: return nil
        }
        #else
        return nil
        #endif
    }
}

/// ⌘1…⌘9 jump straight to a workspace (hardware keyboards).
private struct WorkspaceShortcuts: View {
    @Environment(SceneModel.self) private var scene

    var body: some View {
        ZStack {
            ForEach(0..<9, id: \.self) { i in
                Button("") { scene.select(index: i) }
                    .keyboardShortcut(KeyEquivalent(Character("\(i + 1)")), modifiers: .command)
            }
            Button("") { withAnimation { scene.showSwitcher.toggle() } }
                .keyboardShortcut("k", modifiers: [.command, .shift])
        }
        .opacity(0)
        .accessibilityHidden(true)
    }
}

/// One workspace in one window: its panels (PanelStack) — Home, a screen,
/// a tile, terminal or agent full screen. The window's navigation is in
/// the environment for the screens under it (`@Environment(WorkspaceNav.self)`).
/// Debug builds' `-XbinDuoOpenGeometry YES` — for recordings, never a test
/// of the layout (native/AGENTS.md → "Recording the app"): no simulator can
/// open an iPhone Duo without DeviceHub's GUI, so this draws the workspace
/// on the open Duo's inner-screen geometry (669 × 951 pt, a regular width:
/// the agent in its half beside the panels, D233) scaled down into the
/// closed Duo's outer screen, whose vertical bar stays the system's. The
/// sheets still come up on the real (outer) screen. Release builds have
/// none of it.
struct DuoOpenGeometry: ViewModifier {
    static let inner = CGSize(width: 669, height: 951)

    static var on: Bool {
        #if DEBUG
        return UserDefaults.standard.bool(forKey: "XbinDuoOpenGeometry")
        #else
        return false
        #endif
    }

    func body(content: Content) -> some View {
        if Self.on {
            GeometryReader { geo in
                let s = min(geo.size.width / Self.inner.width, geo.size.height / Self.inner.height)
                content
                    .environment(\.horizontalSizeClass, .regular)
                    .frame(width: Self.inner.width, height: Self.inner.height)
                    .scaleEffect(s, anchor: .topLeading)
                    .frame(width: Self.inner.width * s, height: Self.inner.height * s, alignment: .topLeading)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        } else {
            content
        }
    }
}

struct WorkspaceView: View {
    let workspace: WorkspaceModel
    @Bindable var nav: WorkspaceNav
    @Environment(AppModel.self) private var app
    @Environment(SceneModel.self) private var scene

    @Environment(\.horizontalSizeClass) private var sizeClass

    /// The agent has an agent to show (or its setup, for an admin) and the
    /// person opened it.
    private var agentOpen: Bool { scene.showAgent && workspace.agent.chip.shown }

    var body: some View {
        // The workspace agent beside the panels (D233): a trailing column
        // on a regular width (an iPad; the second pane of an open Duo); on a
        // compact one it is a sheet over them, below.
        let wide = sizeClass == .regular
        XbinTwoPanes(showsSecondary: agentOpen && wide, fraction: AgentChoices.iPadColumnFraction) {
            panels
        } secondary: {
            AgentPane(workspace: workspace, asSheet: false)
                .environment(\.horizontalSizeClass, .compact)
                .environment(nav)
        }
        .environment(nav)
        .sheet(isPresented: Binding(get: { agentOpen && !wide }, set: { if !$0 { scene.showAgent = false } })) {
            AgentSheet(workspace: workspace).environment(scene).environment(nav)
        }
        // xbin's own sheets for the agent (an approval, an admin batch, the
        // panels) come from the window unless the agent's sheet is up and
        // presents them itself.
        .modifier(AgentChromeSheets(workspace: workspace, active: !(agentOpen && !wide)))
        // a tile's Disable…, Delete…, its Undo notice and the Deleted tiles screen (D351, D352)
        .modifier(TileLifecycleSheets(workspace: workspace))
        // The person has no agent any more (access taken back, an admin's
        // own entry gone): its container closes and stays closed.
        .onChange(of: workspace.agent.chip.shown) { _, shown in if !shown { scene.showAgent = false } }
        .overlay(alignment: .bottom) {
            if let p = workspace.signInProblem {
                SignInProblemBar(workspace: workspace, problem: p)
            }
        }
        .task { app.firstRefresh(workspace) }
        .onChange(of: nav.surface) { _, s in
            if let s { app.visited(workspace, s, title: s.title) }
        }
    }

    private var panels: some View {
        PanelStack(nav: nav, enabled: !scene.showSwitcher && !app.locked) { panel in
            switch panel {
            case .home:
                NavigationStack {
                    HomeView(workspace: workspace).modifier(PanelBar(workspace: workspace, level: 0))
                }
            case .screen(let id):
                NavigationStack {
                    ScreenView(workspace: workspace, screenID: id).modifier(PanelBar(workspace: workspace, level: 1))
                }
            case .surface(let s):
                NavigationStack(path: $nav.windows) {
                    surface(s)
                        .modifier(PanelBar(workspace: workspace, level: 2))
                        .navigationDestination(for: PushedWindow.self) { w in
                            WindowScreen(workspace: workspace, window: w).modifier(PushedPanelBar(workspace: workspace))
                        }
                }
                // what a native tile pushes onto this stack keeps the bar's
                // standing items (XbinPushedChrome)
                .environment(\.xbinPushedChrome, pushedChrome)
            }
        }
    }

    /// The bar's standing items on a screen a native tile pushes (a
    /// collapsed split's detail, a nav's next screen): the system's Back
    /// pops it, the agent's button stays (D233), and the switcher where the
    /// bar has room (PushedPanelBar).
    private var pushedChrome: XbinPushedChrome {
        let ws = workspace
        return XbinPushedChrome { AnyView($0.modifier(PushedPanelBar(workspace: ws))) }
    }

    @ViewBuilder private func surface(_ s: Surface) -> some View {
        switch s {
        case .tile(let path, let sub, let fragment):
            TileScreen(workspace: workspace, path: path, subpath: sub, fragment: fragment)
                .id(path + "|" + sub)
        case .terminal(let cwd, let session):
            TerminalScreen(workspace: workspace, cwd: cwd, sessionID: session)
                .id("term|" + cwd + "|" + (session ?? ""))
        case .agent(let cwd, let session):
            AgentScreen(workspace: workspace, cwd: cwd, sessionID: session)
                .id("agent|" + (cwd ?? "") + "|" + (session.map(nav.screen(of:)) ?? ""))
        case .build(let tile):
            BuildChooser(workspace: workspace, tile: tile)
                .id("build|" + tile)
        case .sessions(let tile, let show):
            TileWorkspaceScreen(workspace: workspace, tile: tile, focus: show)
                .id("sessions|" + tile)
        case .page(let page):
            XbindPageScreen(workspace: workspace, page: page)
                .id("page|" + page.rawValue)
        }
    }
}

/// A panel's bar, leading side (D125): the workspace switcher — small, with
/// what needs you — then the way back: ▦ Home on a screen, ‹ the screen's
/// name on a tile (on a phone, ‹ alone: the tile's name and plate keep the
/// middle). The title and the trailing items are the panel's own.
struct PanelBar: ViewModifier {
    let workspace: WorkspaceModel
    let level: Int
    @Environment(WorkspaceNav.self) private var nav
    @Environment(\.panelActive) private var panelActive
    /// An iPhone Duo's vertical bar holds the items (D200).
    @State private var verticalBar = false
    /// A phone's bar: the tile's name and plate in its middle come first.
    @Environment(\.horizontalSizeClass) private var sizeClass

    func body(content: Content) -> some View {
        content
            .trackVerticalBar($verticalBar)
            // Base Two's concrete under the panel's own lists and forms,
            // inside its NavigationStack, where the page paints it (D185).
            .concreteBackground()
            .background(PanelAccessibility(hidden: !panelActive).accessibilityHidden(true))
            .navigationBarTitleDisplayMode(.inline)
            // Where the bar runs out of room — a Duo's vertical bar with the
            // keyboard up has three places, or two — the agent's button stays
            // longest, then the way back (`hold`); the switcher and the
            // panel's own items go into the system's ⋯ first.
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    WorkspacesBarButton(workspace: workspace)
                }.preferVerticalBar()
                if level == 1 {
                    ToolbarItem(placement: .topBarLeading) {
                        Button { nav.back() } label: { Image(systemName: "square.grid.2x2") }
                            .accessibilityLabel("Home")
                            .accessibilityIdentifier("panel-home")
                    }.preferVerticalBar(hold: .high)
                } else if level == 2 {
                    ToolbarItem(placement: .topBarLeading) {
                        Button { nav.back() } label: {
                            HStack(spacing: 2) {
                                Image(systemName: "chevron.backward").font(.body.weight(.semibold))
                                // the vertical bar is one glyph wide: its
                                // name spilled out of the item (2026-11-16);
                                // and a phone's bar gives the screen's name
                                // up first, as iOS collapses a back title: with
                                // the switcher, More and the agent's button
                                // beside it, a long one pushed the tile's name
                                // and plate out of the middle. VoiceOver still
                                // says it
                                if !verticalBar && sizeClass != .compact { Text(verbatim: backTitle).lineLimit(1) }
                            }
                        }
                        .accessibilityLabel(Text(verbatim: backTitle))
                        .accessibilityIdentifier("panel-back")
                    }.preferVerticalBar(hold: .high)
                }
            }
            .modifier(AgentBarItem(workspace: workspace))
    }

    /// Where back goes: the screen under the surface, or Home.
    private var backTitle: String {
        if case .screen(let id)? = nav.below { return workspace.home.screen(id)?.name ?? "Screen" }
        return "Home"
    }
}

/// The workspace switcher, the first item of every panel's bar: small, with
/// what needs you.
struct WorkspacesBarButton: View {
    let workspace: WorkspaceModel
    @Environment(AppModel.self) private var app
    @Environment(SceneModel.self) private var scene

    var body: some View {
        Button { withAnimation { scene.showSwitcher = true } } label: {
            HStack(spacing: 3) {
                Image(systemName: "arrow.left.arrow.right").font(.footnote.weight(.semibold))
                if app.needsYouCount > 0 {
                    Text(verbatim: "\(app.needsYouCount)").font(.caption2.bold().monospacedDigit())
                        .padding(.horizontal, 5).padding(.vertical, 1)
                        .background(XbinColor.accent, in: .xbinPlate).foregroundStyle(XbinColor.onAccent)
                }
            }
        }
        .accessibilityLabel("Workspaces")
        .accessibilityValue(app.needsYouCount > 0 ? Text("\(app.needsYouCount) need you") : Text(verbatim: workspace.title))
    }
}

/// The workspace agent (D233): the trailing-most item of every panel's bar —
/// on a Duo, of the vertical bar, always in view, even where the bar runs
/// out of room (`hold: .highest`). Not there at all for a person without an agent, or
/// on an xbind that has none. Its item comes from a view AFTER the panel's
/// content, in the placement the panels' own trailing items use: a bar lays
/// its items out in the order their views come (an ancestor's first — which
/// would put it before the panel's own Edit or ⋯).
struct AgentBarItem: ViewModifier {
    let workspace: WorkspaceModel

    func body(content: Content) -> some View {
        content.overlay(alignment: .topTrailing) {
            Color.clear.frame(width: 0, height: 0).accessibilityHidden(true)
                .toolbar {
                    if workspace.agent.chip.shown {
                        ToolbarItem(placement: .primaryAction) {
                            AgentBarButton(workspace: workspace)
                        }.preferVerticalBar(hold: .highest)
                    }
                }
        }
    }
}

/// A screen pushed over a tile's panel (a native tile's window, a split's
/// detail, a nav's next screen): the system's Back pops it; the agent's
/// button stays, as on the panel (on an iPhone Duo's vertical bar,
/// 2026-11-30, such a screen had only its Back there). The switcher too
/// where the bar has room for it — a Duo's vertical bar, a regular width —
/// but not in a phone's top bar: beside Back, the screen's own items and
/// the agent's button it took the title's place, and the bar dropped the
/// title (the agent template's conversation lost its name and status,
/// 2026-11-30). Back leads to the panel, which has it.
struct PushedPanelBar: ViewModifier {
    let workspace: WorkspaceModel
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var verticalBar = false

    func body(content: Content) -> some View {
        content
            .trackVerticalBar($verticalBar)
            .toolbar {
                if verticalBar || sizeClass == .regular {
                    ToolbarItem(placement: .topBarLeading) {
                        WorkspacesBarButton(workspace: workspace)
                    }.preferVerticalBar()
                }
            }
            .modifier(AgentBarItem(workspace: workspace))
    }
}

/// Signing in needs the user: re-enroll, SSO, or just try again.
private struct SignInProblemBar: View {
    let workspace: WorkspaceModel
    let problem: SignInError
    @Environment(SceneModel.self) private var scene

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(verbatim: problem.description).font(.footnote)
            HStack {
                if case .tunnelRequired = problem {
                    // QR pairing only (D204): Log in, to scan a pairing code;
                    // the pairing replaces this record.
                    Button("Pair again") { scene.addRequest = .pairAgain(workspace: workspace.id) }
                        .xbinPrimary()
                } else if problem.needsEnrollment || problem == .ssoRequired {
                    Button("Sign in again") {
                        scene.addRequest = .signInAgain(workspace: workspace.id, server: workspace.origin)
                    }
                    .xbinPrimary()
                } else {
                    Button("Try again") { Task { await workspace.signIn() } }.xbinPrimary()
                }
                Button("Dismiss") { workspace.signInProblem = nil }
            }
        }
        .padding()
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.regularMaterial)
    }
}

/// The workspace's branding icon (D76) — its `data:` image (BrandImages),
/// an emoji, or else its initial on a neutral plate (no field colour: the
/// cobalt tile is xbin's own mark).
struct BrandIcon: View {
    let workspace: WorkspaceModel
    var size: CGFloat = 28

    var body: some View {
        let icon = workspace.record.branding?.icon
        ZStack {
            if let image = BrandImages.shared.image(icon) {
                Image(uiImage: image).resizable().interpolation(.high).scaledToFit()
            } else {
                RoundedRectangle.xbinPlate.fill(XbinColor.surface2)
                RoundedRectangle.xbinPlate.strokeBorder(XbinColor.borderStrong, lineWidth: 1)
                if let icon, icon.count <= 4, !icon.isEmpty {
                    Text(verbatim: icon).font(.system(size: size * 0.6))
                } else {
                    Text(verbatim: String(workspace.title.prefix(1)).uppercased())
                        .font(.system(size: size * 0.55, weight: .bold)).foregroundStyle(XbinColor.text)
                }
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

/// "Require Face ID when opening the app".
private struct LockView: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        ZStack {
            Rectangle().fill(.background).ignoresSafeArea()
            VStack(spacing: 16) {
                Image(systemName: "lock.fill").font(.largeTitle)
                Button("Unlock") { Task { await app.unlock() } }.xbinPrimary()
            }
        }
    }
}

/// A two-finger swipe down anywhere opens the switcher: a recognizer on
/// the window, alongside everything else (web views and the terminal keep
/// their own gestures) — but not over a list whose rows can be picked: there
/// two fingers drawn down the rows pick them (list rev 3 `selecting`, the
/// system's own gesture).
struct TwoFingerSwipeDown: UIViewRepresentable {
    let action: () -> Void

    func makeUIView(context: Context) -> Installer { Installer(action: action) }
    func updateUIView(_ uiView: Installer, context: Context) { uiView.action = action }

    final class Installer: UIView, UIGestureRecognizerDelegate {
        var action: () -> Void
        private var recognizer: UISwipeGestureRecognizer?

        init(action: @escaping () -> Void) {
            self.action = action
            super.init(frame: .zero)
            isUserInteractionEnabled = false
        }

        required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            if let r = recognizer { r.view?.removeGestureRecognizer(r) }
            guard let window else { return }
            let r = UISwipeGestureRecognizer(target: self, action: #selector(fire))
            r.direction = .down
            r.numberOfTouchesRequired = 2
            r.cancelsTouchesInView = false
            r.delegate = self
            window.addGestureRecognizer(r)
            recognizer = r
        }

        @objc private func fire() { action() }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
            var v = touch.view
            while let at = v {
                if let list = at as? UICollectionView, list.allowsMultipleSelection || list.allowsMultipleSelectionDuringEditing { return false }
                v = at.superview
            }
            return true
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
            true
        }
    }
}

/// Tells its window's model when the window becomes key (the user is in
/// it): code outside a window then acts on this one (AppModel.focus).
struct KeyWindowReporter: UIViewRepresentable {
    let becameKey: () -> Void

    func makeUIView(context: Context) -> Reporter { Reporter(becameKey: becameKey) }
    func updateUIView(_ uiView: Reporter, context: Context) { uiView.becameKey = becameKey }

    final class Reporter: UIView {
        var becameKey: () -> Void

        init(becameKey: @escaping () -> Void) {
            self.becameKey = becameKey
            super.init(frame: .zero)
            isUserInteractionEnabled = false
        }

        required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

        // A selector observer: NotificationCenter drops it with the view.
        override func didMoveToWindow() {
            super.didMoveToWindow()
            NotificationCenter.default.removeObserver(self, name: UIWindow.didBecomeKeyNotification, object: nil)
            guard let window else { return }
            NotificationCenter.default.addObserver(self, selector: #selector(keyChanged(_:)),
                                                   name: UIWindow.didBecomeKeyNotification, object: window)
            if window.isKeyWindow { becameKey() }
        }

        @objc private func keyChanged(_ note: Notification) { becameKey() }
    }
}

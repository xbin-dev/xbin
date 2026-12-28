import SwiftUI
import XbinRenderer
import UIKit
import XbinCore
import XbinTerm

/// Hosts the terminal's UIKit view (SwiftTerm + the prediction overlay).
struct TerminalHost: UIViewRepresentable {
    let controller: TerminalController
    func makeUIView(context: Context) -> UIView { controller.container }
    func updateUIView(_ uiView: UIView, context: Context) {}
}

/// One full-screen terminal (plans/native.md §12, §15): more screen means
/// more columns and rows, never a second pane (on a Duo in tabletop, the
/// terminal above the fold and keys below: TerminalArea). Sessions, the
/// network scope and the VM toggle live in a sheet over it; scrollback search
/// (⌘F) and the precise selection mode in a bar under it. Hosted as a tab
/// of a tile's sessions screen (`\.sessionTab`, D132) it is one session:
/// the screen's tabs switch sessions, and the sheet keeps its settings.
struct TerminalScreen: View {
    let workspace: WorkspaceModel
    let cwd: String
    var sessionID: String?
    /// Typed into a fresh session once (an agent's sign-in command).
    var initialInput: String?
    var onExit: (() -> Void)?
    /// How a new session starts (the sessions screen's VM choice).
    var newSession: TermNewSession?

    @State private var controller: TerminalController?
    @State private var showSessions = false
    /// Its tiles' list, the picker of more, and more that wait for the person's yes.
    @State private var showTiles = false
    @State private var adding: TilePickModel?
    @State private var added: TilePick?
    @State private var home = TilesHomeModel()
    /// One sheet leaves before the next comes.
    @State private var after: (@MainActor () -> Void)?
    @State private var showKeyboardSettings = false
    @State private var fullScreen = false
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.openURL) private var openURL
    /// The panel is in front (PanelStack): out of it, the terminal lets go
    /// of the keyboard and VoiceOver.
    @Environment(\.panelActive) private var panelActive
    /// Hosted as a tab (D132): nil for a screen of its own.
    @Environment(\.sessionTab) private var tab
    /// This window's navigation (nil in a sheet of another screen's).
    @Environment(WorkspaceNav.self) private var nav: WorkspaceNav?

    var body: some View {
        ZStack(alignment: .top) {
            Color(uiColor: UIColor(terminalHex: XbinPalette.Terminal.background)).ignoresSafeArea()
            if let c = controller {
                TerminalArea(controller: c)
                    .ignoresSafeArea(.container, edges: fullScreen ? .all : [])
                status(c)
            }
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            // its tiles' icons, where it has several
            if let c = controller, c.on.several, !fullScreen {
                SessionTilesButton(workspace: workspace, on: c.on) { showTiles = true }
                    .padding(.horizontal, 10).padding(.vertical, 5)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(XbinColor.surface)
                    .overlay(alignment: .bottom) { Rectangle().fill(XbinColor.border).frame(height: 1) }
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if let c = controller {
                if c.selecting {
                    TerminalSelectionBar(controller: c)
                } else if c.find.visible {
                    TerminalFindBar(controller: c)
                }
            }
        }
        .modifier(SessionTitle(title: controller?.title.isEmpty == false ? controller!.title
                : "Terminal — \((controller?.on).flatMap { $0.several ? workspace.name(of: $0) : nil } ?? TileInfo.humanize(cwd))"))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar(fullScreen ? .hidden : .visible, for: .navigationBar)
        .statusBarHidden(fullScreen)
        .persistentSystemOverlays(fullScreen ? .hidden : .automatic)
        .toolbar {
            // A tab puts its items in the bar only while it is in front.
            if tab == nil || panelActive {
                ToolbarItemGroup(placement: .primaryAction) {
                    if let c = controller, c.lagging, let rtt = c.rtt {
                        LagLabel(ms: Int(rtt))
                    }
                    Menu {
                        Button("Find", systemImage: "magnifyingglass") { controller?.openFind() }
                        Button("Select Text", systemImage: "selection.pin.in.out") { controller?.enterSelectionMode() }
                        Button("Keyboard", systemImage: "keyboard") { showKeyboardSettings = true }
                        if tab != nil {
                            Button("Network and VM…", systemImage: "network") { showSessions = true }
                        }
                        if controller?.info != nil {
                            Button("Add tiles", systemImage: "plus.square.on.square") { addTiles() }
                        }
                    } label: {
                        Image(systemName: "ellipsis")
                    }
                    .accessibilityLabel("More")
                    if tab == nil {
                        Button { showSessions = true } label: { Image(systemName: "rectangle.stack") }
                            .accessibilityLabel("Sessions")
                        Button { withAnimation { fullScreen.toggle() } } label: {
                            Image(systemName: fullScreen ? "arrow.down.right.and.arrow.up.left" : "arrow.up.left.and.arrow.down.right")
                        }
                        .accessibilityLabel("Full screen")
                    }
                }.preferVerticalBar()
            }
        }
        .overlay(alignment: .topTrailing) {
            if fullScreen {
                Button { withAnimation { fullScreen = false } } label: {
                    Image(systemName: "arrow.down.right.and.arrow.up.left").padding(8).background(.ultraThinMaterial, in: Circle())
                }
                .padding(8)
            }
        }
        .onAppear {
            if controller == nil {
                let c = TerminalController(workspace: workspace, cwd: cwd, initialInput: initialInput)
                controller = c
                Task { await c.start(session: sessionID, options: newSession) }
            }
            controller?.reopen() // back after a disappear: reattach
            controller?.setVisible(true)
            // (a tab mounted behind the one in front leaves the keyboard be)
            if panelActive, controller?.selecting != true, controller?.find.visible != true {
                _ = controller?.terminalView.becomeFirstResponder()
            }
        }
        // A tab tells its screen which session it shows (a new shell's id
        // arrives with its session frame).
        .onChange(of: controller?.info?.id) { _, id in if let id { tab?.shows(session: id) } }
        // Gone from the screen: this client lets go of the session (it lives
        // on server-side; the screen reattaches if it comes back). Before,
        // the socket outlived the screen — the controller and its session
        // hold each other — attached, and reconnecting, for nobody.
        .onDisappear {
            controller?.setVisible(false)
            controller?.detach()
        }
        .onChange(of: scenePhase) { _, p in controller?.setVisible(p == .active) }
        .onChange(of: panelActive) { _, active in
            controller?.container.accessibilityElementsHidden = !active
            if !active { _ = controller?.terminalView.resignFirstResponder() }
            // A tab switched to takes the keyboard, as the web focuses it.
            if active, tab != nil, controller?.selecting != true, controller?.find.visible != true {
                _ = controller?.terminalView.becomeFirstResponder()
            }
        }
        .sheet(isPresented: $showSessions) {
            if let c = controller { TermSessionsSheet(controller: c, embedded: tab != nil) }
        }
        .sheet(isPresented: $showTiles, onDismiss: follow) {
            if let c = controller {
                SessionTilesSheet(workspace: workspace, on: c.on, add: { after = { addTiles() } }) { t in
                    after = { if let nav { workspace.open(.tile(t), in: nav) } }
                }
            }
        }
        .sheet(item: $adding, onDismiss: follow) { p in AddTilesSheet(model: p) { after = { added = p.pick } } }
        .sheet(isPresented: Binding(get: { home.asking }, set: { home.asking = $0 })) { TilesHomeSheet(model: home) }
        .confirmationDialog("Restart on \(added?.tiles.countWords ?? "")?", isPresented: Binding(get: { added != nil }, set: { if !$0 { added = nil } }), titleVisibility: .visible) {
            Button("Restart the session") {
                if let p = added, let c = controller {
                    Task {
                        guard await home.settle(workspace, p.tiles) else { return }
                        await c.restart(with: TermNewSession(cwd: c.cwd, net: c.info?.net, vm: c.info?.vm ?? false, tiles: p.tiles.all))
                    }
                }
                added = nil
            }
        } message: { Text("The tiles are fixed when a session starts: this one ends and a new one opens.") }
        .sheet(isPresented: $showKeyboardSettings) {
            NavigationStack {
                TerminalKeyboardSettingsView()
                    .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { showKeyboardSettings = false } } }
            }
            .presentationDetents([.medium, .large])
        }
        .alert("Open this link?", isPresented: Binding(get: { controller?.pendingLink != nil }, set: { if !$0 { controller?.pendingLink = nil } })) {
            Button("Cancel", role: .cancel) { controller?.pendingLink = nil }
            Button("Open Link") {
                if let u = controller?.pendingLink { openURL(u) }
                controller?.pendingLink = nil
            }
        } message: {
            Text(verbatim: controller?.pendingLink?.absoluteString ?? "")
        }
        // ⌘K/⌘T/⌘⇧[ ]/⌘F/⌘G: handled by the terminal view itself (hardware keys).
    }

    private func addTiles() {
        guard let c = controller else { return }
        adding = TilePickModel(workspace: workspace, first: c.on.first, has: c.on.others)
    }

    private func follow() {
        let then = after
        after = nil
        then?()
    }

    @ViewBuilder private func status(_ c: TerminalController) -> some View {
        switch c.phase {
        case .connecting, .handshaking:
            Banner(text: "Connecting…", busy: true)
        case .reconnecting(let attempt, _):
            Banner(text: "Reconnecting (\(attempt))…", busy: true)
        case .exited:
            Banner(text: "The session ended.", action: ("New session", { Task { await c.newSession() } }))
        case .failed(let f):
            if let words = c.refusal {
                // refused at a limit on open sessions (D320): which one, whose, and what to do — whole and selectable
                Banner(text: SessionLimitWords.notStarted(words), lines: nil, action: ("Retry", { Task { await c.start(session: c.info?.id) } }))
                    .accessibilityIdentifier("terminal-refusal")
            } else {
                Banner(text: Self.describe(f, notice: c.notice), action: ("Retry", { Task { await c.start(session: c.info?.id) } }))
            }
        default:
            if let n = c.notice {
                Banner(text: n, action: ("OK", { c.notice = nil }))
            } else if !c.netNote.isEmpty {
                Banner(text: c.netNote, action: ("OK", { c.netNote = "" }))
            }
        }
    }

    static func describe(_ f: TermSession.Failure, notice: String?) -> String {
        switch f {
        case .disconnected: return "Disconnected."
        case .unauthorized: return notice ?? "Signed out — signing in again…"
        case .forbidden(let why): return "Not allowed: \(why.isEmpty ? "no terminal on this tile" : why)"
        case .sessionGone: return "That session is gone."
        case .refused(let status, let reason): return "Refused (\(status))\(reason.isEmpty ? "" : ": \(reason)")"
        }
    }
}

struct Banner: View {
    var text: String
    var busy = false
    /// The most lines it shows (nil: all of it, selectable — xbind's words).
    var lines: Int? = 3
    var action: (String, () -> Void)?

    var body: some View {
        HStack(spacing: 10) {
            if busy { ProgressView().controlSize(.small) }
            if let lines {
                Text(verbatim: text).font(.footnote).lineLimit(lines)
            } else {
                Text(verbatim: text).font(.footnote).fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
            }
            if let action {
                Button(action.0, action: action.1).font(.footnote.bold())
            }
        }
        .padding(.horizontal, 14).padding(.vertical, 8)
        .background(XbinColor.surface, in: .xbinPlate)
        .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.borderStrong, lineWidth: 1))
        .padding(.top, 8)
    }
}

/// Sessions on this tile (D73) — attach, rename, end, start another — and
/// the new-session pickers: network scope (D54/D65) and the VM sandbox
/// (D89/D90). A change of either restarts the session, so it asks first.
struct TermSessionsSheet: View {
    let controller: TerminalController
    /// The terminal is a tab of the tile's sessions screen (D132): its
    /// tabs are the sessions; the sheet keeps the settings.
    var embedded = false
    @Environment(\.dismiss) private var dismiss
    @State private var renaming: TermDirectoryEntry?
    @State private var newName = ""
    @State private var confirmNet: TermNetChoice?
    @State private var confirmVM = false
    @State private var confirmReset = false

    var workspace: WorkspaceModel { controller.workspace }

    var body: some View {
        NavigationStack {
            List {
                if !embedded {
                Section("Sessions on \(TileInfo.humanize(controller.cwd))") {
                    ForEach(TermDirectory.forTile(workspace.sessions, cwd: controller.cwd).filter { $0.kind == .shell }) { s in
                        Button {
                            Task { await controller.attach(s.id) }
                            dismiss()
                        } label: {
                            HStack {
                                VStack(alignment: .leading) {
                                    Text(verbatim: s.title).font(.body)
                                    FactsRow([s.label.isEmpty ? s.net : s.label, s.vm ? "VM" : "", "\(s.clients) attached"])
                                        .font(.caption).foregroundStyle(.secondary)
                                }
                                Spacer()
                                if s.id == controller.info?.id { Image(systemName: "checkmark").foregroundStyle(.tint) }
                            }
                        }
                        .swipeActions {
                            Button("End", role: .destructive) {
                                Task {
                                    _ = try? await workspace.auth.send(APIRequest("DELETE", TermDirectory.sessionPath(s.id)))
                                    await workspace.refreshSessions()
                                }
                            }
                            Button("Rename") { newName = s.name; renaming = s }.tint(XbinColor.accent)
                        }
                    }
                    Button("New session", systemImage: "plus") {
                        Task { await controller.newSession() }
                        dismiss()
                    }
                }
                }
                Section {
                    NavigationLink {
                        TerminalKeyboardSettingsView()
                    } label: {
                        Label("Keyboard", systemImage: "keyboard")
                    }
                }
                if let info = controller.info {
                    Section {
                        ForEach(TermNetChoice.choices(info)) { n in
                            Button {
                                if !n.current { confirmNet = n }
                            } label: {
                                HStack {
                                    VStack(alignment: .leading) {
                                        Text(verbatim: n.label)
                                        if !n.desc.isEmpty { Text(verbatim: n.desc).font(.caption).foregroundStyle(.secondary) }
                                    }
                                    Spacer()
                                    if n.current { Image(systemName: "checkmark").foregroundStyle(.tint) }
                                }
                            }
                        }
                    } header: { Text("Network") } footer: {
                        if !controller.netNote.isEmpty { Text(verbatim: controller.netNote) }
                    }
                    let vm = TermVMChoice(env: controller.env, session: info)
                    Section {
                        Toggle("VM sandbox", isOn: Binding(get: { vm.on }, set: { _ in confirmVM = true }))
                            .disabled(!vm.available && !vm.on)
                        Button("Reset the environment…", role: .destructive) { confirmReset = true }
                    } footer: {
                        if !vm.note.isEmpty { Text(verbatim: vm.note) }
                    }
                }
            }
            .concreteBackground()
            .navigationTitle("Terminal")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
            .task { await workspace.refreshSessions(); await controller.loadEnv() }
            .alert("Rename session", isPresented: Binding(get: { renaming != nil }, set: { if !$0 { renaming = nil } })) {
                TextField("Name", text: $newName)
                Button("Cancel", role: .cancel) { renaming = nil }
                Button("Save") {
                    if let s = renaming {
                        Task {
                            _ = try? await workspace.auth.send(APIRequest("PATCH", TermDirectory.sessionPath(s.id),
                                                                         headers: ["Content-Type": "application/json"],
                                                                         body: TermDirectory.renameBody(newName)))
                            await workspace.refreshSessions()
                        }
                    }
                    renaming = nil
                }
            }
            .confirmationDialog("Restart on \(confirmNet?.label ?? "")?", isPresented: Binding(get: { confirmNet != nil }, set: { if !$0 { confirmNet = nil } }), titleVisibility: .visible) {
                Button("Restart the session") {
                    if let n = confirmNet, let info = controller.info {
                        Task { await controller.restart(with: controller.options(net: n.id, vm: info.vm)) }
                    }
                    confirmNet = nil
                }
            } message: { Text("The network is fixed when a session starts: this one ends and a new one opens.") }
            .confirmationDialog("Restart \(controller.info?.vm == true ? "without" : "in") a VM?", isPresented: $confirmVM, titleVisibility: .visible) {
                Button("Restart the session") {
                    if let info = controller.info {
                        Task { await controller.restart(with: controller.options(net: info.net, vm: !info.vm)) }
                    }
                }
            } message: { Text("The sandbox is fixed when a session starts: this one ends and a new one opens.") }
            .confirmationDialog("Reset this tile's terminal environment?", isPresented: $confirmReset, titleVisibility: .visible) {
                Button("Reset", role: .destructive) { Task { await controller.resetEnvironment() } }
            } message: { Text("Installed packages and files outside the tile are wiped; the tile's own files stay.") }
        }
        .presentationDetents([.medium, .large])
    }
}

/// The round trip while the link lags: the measured time in the warn
/// colour, on one line (a bar item has little room).
private struct LagLabel: View {
    let ms: Int

    var body: some View {
        Text(verbatim: String(ms) + " ms")
            .font(.caption.monospacedDigit())
            .foregroundStyle(XbinColor.warn)
            .lineLimit(1)
            .fixedSize()
            .accessibilityLabel(Text("Round trip \(ms) milliseconds"))
    }
}

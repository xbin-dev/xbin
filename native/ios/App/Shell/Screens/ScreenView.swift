import SwiftUI
import XbinCore
import XbinRenderer

/// A mobile screen, the second panel (D125, D348): its tiles as cards on
/// the column grid (ScreenGrid) — each with the app's title bar, the
/// tile's own card under it when it draws one. Edit: drag a card's bar to
/// reorder it, its corner to resize it, its badge to remove it; add a tile
/// or create one; the screen's name and emoji; the same as a list (the
/// accessible path). On an iPad the screens are a sidebar beside the grid.
/// Every write keeps the rules of docs/protocol/workspace.md §Mobile
/// screens (WorkspaceModel.saveCards).
struct ScreenView: View {
    let workspace: WorkspaceModel
    let screenID: String

    @Environment(WorkspaceNav.self) private var nav
    @Environment(\.panelActive) private var active
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var editor: MobileScreenEditor?
    @State private var problem: String?
    @State private var adding = false
    @State private var creating = false
    @State private var naming = false
    @State private var confirmDelete = false
    /// An iPhone Duo's vertical bar holds the bar's items (D200).
    @State private var verticalBar = false
    /// The deleted-tile records the person may see (D351), read while a
    /// card of the screen stands for a tile no longer here.
    @State private var deleted: [DeletedTileRecord] = []

    private var screen: ScreenInfo? { workspace.home.screen(screenID) }
    /// The person may change it: their own, or an org's they may edit.
    private var editable: Bool { screen.map { $0.kind == .personal || $0.canEdit } ?? false }

    /// The bar's title: the screen's icon (when `icon`) and its name in one
    /// line (narrowed to `scale` before it is cut).
    private func screenTitle(icon: Bool, scale: CGFloat) -> some View {
        HStack(spacing: 6) {
            if icon, let i = screen?.icon { Text(verbatim: i).accessibilityHidden(true) }
            Text(verbatim: screen?.name ?? "Screen").font(.headline).lineLimit(1).minimumScaleFactor(scale)
                .accessibilityIdentifier("screen-title")
        }
    }

    var body: some View {
        HStack(spacing: 0) {
            if sizeClass == .regular, !workspace.home.isEmpty {
                ScreensSidebar(workspace: workspace, current: screenID)
                    .frame(width: 260)
                Rectangle().fill(XbinColor.border).frame(width: 1)
            }
            main
        }
        .navigationTitle(Text(verbatim: screen?.name ?? "Screen"))
        .trackVerticalBar($verticalBar)
        .toolbar {
            ToolbarItem(placement: .principal) {
                // a phone's bar between its buttons holds about ten letters: the
                // icon goes first, then the name narrows a little, before it is cut;
                // the refreshing mark beside it gives way to the name first (D395)
                HStack(spacing: 0) {
                    ViewThatFits(in: .horizontal) {
                        screenTitle(icon: true, scale: 1)
                        screenTitle(icon: false, scale: 1)
                        screenTitle(icon: false, scale: 0.8)
                    }
                    .layoutPriority(1)
                    if workspace.homeLoaded { WorkspaceMarkView(workspace: workspace) }
                }
            }
            if let s = screen, editable {
                ToolbarItem(placement: .primaryAction) {
                    // The vertical bar is one glyph wide: Done's word reached
                    // its capsule's edges there (2026-11-30) — a glyph there,
                    // the word for VoiceOver.
                    if let editor {
                        Button { save(editor) } label: {
                            if verticalBar { Image(systemName: "checkmark") } else { Text("Done") }
                        }
                        .fontWeight(.semibold)
                        .accessibilityLabel(Text("Done"))
                    } else {
                        Button { startEditing(s) } label: {
                            if verticalBar { Image(systemName: "pencil") } else { Text("Edit") }
                        }
                        .accessibilityLabel(Text("Edit"))
                    }
                }.preferVerticalBar()
            }
        }
        // Leaving the panel mid-edit (a swipe back) keeps the edit.
        .onChange(of: active) { _, now in if !now, let editor { save(editor) } }
        // The code of the tiles on it, before they are opened (D348; not in Low Data Mode, per Settings).
        .task(id: screen?.tiles ?? []) { if let s = screen { await workspace.preload(s) } }
        // A card whose tile is gone: why, when the person may know (its deleted record's dates, D351).
        .task(id: goneCards) { await readDeleted() }
        // why a card's act did nothing (a link its tile may not open), for a moment
        .overlay(alignment: .bottom) { CardNoticeBar(notice: CardNotice.shared) }
        .alert("Couldn't save the screen", isPresented: Binding(get: { problem != nil }, set: { if !$0 { problem = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(verbatim: problem ?? "")
        }
        .sheet(isPresented: $adding) {
            AddTileSheet(workspace: workspace, excluded: Set((editor?.cards ?? screen?.cards ?? []).map(\.path))) { p in
                guard let s = screen else { return }
                let e = startEditing(s)
                withAnimation { e.add(p, size: workspace.defaultCardSize(p)) }
            }
        }
        .sheet(isPresented: $creating) {
            if let s = screen {
                CreateTileSheet(workspace: workspace, screen: s) { path in
                    // On this screen, saved, and open on "What should this be?".
                    let e = startEditing(s)
                    e.add(path, size: workspace.defaultCardSize(path))
                    save(e)
                    nav.open(.build(tile: path), on: s.id)
                }
            }
        }
        .sheet(isPresented: $naming) {
            if let s = screen {
                ScreenNameSheet(title: "Name and emoji", name: s.name, icon: s.icon) { name, icon in
                    Task {
                        do { try await workspace.renameScreen(s, name: name, icon: icon) } catch { problem = workspace.describe(error) }
                    }
                }
            }
        }
        .confirmationDialog("Delete this screen?", isPresented: $confirmDelete, titleVisibility: .visible) {
            Button("Delete screen", role: .destructive) { deleteScreen() }
        } message: {
            Text("Its tiles stay in the workspace; only this phone screen goes. Web screens are not touched.")
        }
    }

    @ViewBuilder private var main: some View {
        if let s = screen {
            if let editor, editor.asList {
                VStack(spacing: 0) {
                    ScreenListEditor(workspace: workspace, editor: editor, columns: MobileGrid.maxSpan)
                    editFooter(s).padding(.bottom, 8)
                }
            } else {
                GeometryReader { geo in
                    ScrollView {
                        VStack(alignment: .leading, spacing: 0) {
                            let cards = editor?.cards ?? s.cards
                            if cards.isEmpty, editor == nil { empty(s) }
                            ScreenGrid(workspace: workspace, cards: cards, width: geo.size.width, editor: editor,
                                       open: { path, route in workspace.open(.tile(path, fragment: route.isEmpty ? nil : route), in: nav) },
                                       web: { path, sub, f in workspace.open(.tile(path, sub: sub, fragment: f), in: nav) },
                                       deleted: deleted)
                            if editor != nil { editFooter(s) }
                        }
                    }
                    .background(XbinColor.background)
                    .refreshable {
                        // the live cards hear it (D350), and what the screen was painted from is read again
                        NativeRuntimePool.shared.pullToRefresh(workspace, tiles: s.tiles)
                        await workspace.refresh()
                    }
                }
            }
        } else if !workspace.homeLoaded {
            // nothing on the device yet: a screen's layout in grey, and what the app is doing (D395)
            ScreenLoadingLayout(workspace: workspace)
        } else {
            ContentUnavailableView("This screen is gone", systemImage: "square.dashed",
                                   description: Text("It was removed, or you no longer see it."))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func empty(_ s: ScreenInfo) -> some View {
        ContentUnavailableView {
            Label("No tiles here", systemImage: "square.grid.2x2")
        } description: {
            Text(editable ? "Add tiles to this screen, or create one." : "Nothing on this screen yet.")
        } actions: {
            if editable {
                Button("Add tiles") { adding = true }.xbinPrimary()
            }
        }
        .padding(.top, 60)
    }

    /// Edit mode's actions under the grid.
    private func editFooter(_ s: ScreenInfo) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Rectangle().fill(XbinColor.border).frame(height: 1).padding(.vertical, 8)
            footerButton("Add tiles", "plus.square.on.square") { adding = true }
            footerButton("Create tile", "plus") { creating = true }
            footerButton("Name and emoji…", "character.cursor.ibeam") { naming = true }
            footerButton(editor?.asList == true ? "Edit on the grid" : "Edit as a list", editor?.asList == true ? "square.grid.2x2" : "list.bullet") {
                editor?.asList.toggle()
            }
            if workspace.whoami?.nativeCard != nil {
                // the web's mobile screen editor at this screen (D348): the cards' previews, sizes by the keyboard
                footerButton("Edit on the web", "safari") { workspace.openPage(.mobile, fragment: s.id, in: nav) }
                    .accessibilityIdentifier("edit-on-web")
            }
            if s.kind == .personal {
                footerButton("Delete screen", "trash", role: .destructive) { confirmDelete = true }
            }
        }
        .padding(.horizontal, MobileGrid.margin)
        .padding(.bottom, 24)
    }

    private func footerButton(_ title: LocalizedStringKey, _ symbol: String, role: ButtonRole? = nil,
                              action: @escaping () -> Void) -> some View {
        Button(role: role, action: action) {
            Label(title, systemImage: symbol).frame(maxWidth: .infinity, minHeight: 36, alignment: .leading).contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
    }

    /// The screen's cards whose tile is no longer in the workspace.
    private var goneCards: [String] {
        (screen?.cards ?? []).map(\.path).filter { MobileCardKind(path: $0, catalog: workspace.catalog) == .gone }
    }

    /// Reads the deleted-tile records (`GET /tiles/deleted`): a workspace
    /// admin's, a manager's, a person's whose partition data one holds —
    /// anyone else, and an xbind before tile deletes, gets none (the card
    /// then says only that the tile is no longer here).
    private func readDeleted() async {
        guard !goneCards.isEmpty, workspace.catalogLoaded else { return }
        let json = try? await workspace.auth.json(APIRequest("GET", DeletedTileRecord.route))
        let records = DeletedTileRecord.list(json)
        if records != deleted { deleted = records }
    }

    @discardableResult
    private func startEditing(_ s: ScreenInfo) -> MobileScreenEditor {
        if let editor { return editor }
        // every card with the size it shows now: what Done writes
        let e = MobileScreenEditor(screen: s, cards: s.cards.map { MobileCard(path: $0.path, size: workspace.cardSize($0)) })
        editor = e
        return e
    }

    private func save(_ e: MobileScreenEditor) {
        editor = nil
        let before = e.screen.cards.map { MobileCard(path: $0.path, size: workspace.cardSize($0)) }
        guard e.cards != before || e.screen.cards.contains(where: { $0.size == nil }) else { return }
        Task {
            do {
                try await workspace.saveCards(e.screen, e.cards)
            } catch {
                problem = workspace.describe(error)
            }
        }
    }

    private func deleteScreen() {
        guard let s = screen else { return }
        editor = nil
        Task {
            do {
                try await workspace.deleteScreen(s)
                nav.goHome()
            } catch {
                problem = workspace.describe(error)
            }
        }
    }
}

/// An iPad's screens beside the grid (D348): the same rows as Home's, the
/// screen shown marked; a tap shows another.
struct ScreensSidebar: View {
    let workspace: WorkspaceModel
    let current: String

    var body: some View {
        List {
            ForEach(workspace.home.sections) { s in
                Section {
                    ForEach(s.folders) { f in folder(f) }
                    ForEach(s.screens) { row($0) }
                } header: { Text(verbatim: s.title) }
            }
        }
        .compactList()
        .accessibilityIdentifier("screens-sidebar")
    }

    private func folder(_ f: HomeModel.Folder) -> AnyView {
        AnyView(Group {
            HStack(spacing: 4) {
                if let icon = f.icon { Text(verbatim: icon) } else { Image(systemName: "folder").foregroundStyle(.secondary) }
                Text(verbatim: f.name).font(.footnote.weight(.semibold)).foregroundStyle(.secondary)
            }
            .accessibilityAddTraits(.isHeader)
            ForEach(f.children) { c in folder(c) }
            ForEach(f.screens) { row($0) }
        })
    }

    private func row(_ s: ScreenInfo) -> some View {
        ScreenRow(workspace: workspace, screen: s)
            .listRowBackground(s.id == current ? XbinColor.accent.opacity(0.14) : Color.clear)
            .accessibilityAddTraits(s.id == current ? .isSelected : [])
    }
}

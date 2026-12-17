import SwiftUI
import XbinCore
import XbinRenderer

// Disable and Delete… in a tile's menu (D351, D352; the owner: "delete — by
// default disables tile and unbinds related tiles, related data wipe is
// scheduled for one week later, and before that data can be retrieved from
// admin UI as recovery archive … admin can override data wipe to happen
// immediately (from confirmation dialog and later from admin UI)"). Offered
// to the tile's managers where xbind lists `tile-delete/1`; the window
// presents what they ask (TileLifecycleSheets), the Undo notice while the
// record stands, and the Deleted tiles screen on a record a link names.

/// The tile menu's lifecycle lines (its managers only): Disable…, Delete….
/// A disabled tile leaves every listing — the app's too — and is enabled
/// again from the admin console, as the confirmation says.
struct TileLifecycleItems: View {
    let workspace: WorkspaceModel
    let tile: TileInfo
    @Environment(SceneModel.self) private var scene

    var body: some View {
        if TileManage.canManage(path: tile.path, owner: tile.owner, who: workspace.whoami), TileManage.deletable(tile.path) {
            Section {
                Button("Disable…", systemImage: "pause.circle", role: .destructive) { scene.tileAct = .disable(tile.path) }
                    .accessibilityIdentifier("tile-disable")
                if workspace.whoami?.features.contains(TileDeleteWords.feature) == true {
                    Button("Delete…", systemImage: "trash", role: .destructive) { scene.tileAct = .delete(tile.path) }
                        .accessibilityIdentifier("tile-delete")
                }
            }
        }
    }
}

/// The window's half: the disable confirmation, the Delete… sheet, the
/// Deleted tiles screen, and the notices of this person's deletes.
struct TileLifecycleSheets: ViewModifier {
    let workspace: WorkspaceModel
    @Environment(SceneModel.self) private var scene
    @State private var disableProblem: String?

    func body(content: Content) -> some View {
        @Bindable var scene = scene
        content
            .alert("Disable", isPresented: Binding(get: { disabling != nil }, set: { if !$0, disabling != nil { scene.tileAct = nil } })) {
                Button("Cancel", role: .cancel) { scene.tileAct = nil }
                Button("Disable", role: .destructive) {
                    let p = disabling ?? ""
                    scene.tileAct = nil
                    Task { await disable(p) }
                }
            } message: {
                Text(verbatim: TileManage.disableQuestion(disabling ?? ""))
            }
            .alert("Not disabled", isPresented: Binding(get: { disableProblem != nil }, set: { if !$0 { disableProblem = nil } })) {
                Button("OK", role: .cancel) {}
            } message: { Text(verbatim: disableProblem ?? "") }
            .sheet(item: Binding(get: { sheetAct }, set: { if $0 == nil { scene.tileAct = nil } })) { act in
                switch act {
                case .delete(let p):
                    TileDeleteSheet(workspace: workspace, tile: p) { ans in
                        scene.tileAct = nil
                        if let ans { TileLifecycleStore.shared.deleted(ans, in: workspace); leave(p) }
                    }
                case .deleted(let focus):
                    NavigationStack {
                        TilesDeletedView(workspace: workspace, focus: focus)
                            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Done") { scene.tileAct = nil } } }
                    }
                case .disable:
                    EmptyView()
                }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) { TileDeleteNotices(workspace: workspace) }
    }

    private var disabling: String? { if case .disable(let p)? = scene.tileAct { return p } else { return nil } }
    private var sheetAct: TileAct? {
        switch scene.tileAct {
        case .delete?, .deleted?: return scene.tileAct
        default: return nil
        }
    }

    private func disable(_ path: String) async {
        do {
            let r = try await workspace.auth.send(TileManage.lifecycle(path, "disabled"))
            if r.isSuccess {
                Haptics.settle()
                leave(path)
                await workspace.refresh()
            } else {
                disableProblem = TileDeleteWords.error(r)
            }
        } catch {
            disableProblem = workspace.describe(error)
        }
    }

    /// The tile left: a screen showing it goes back home.
    private func leave(_ path: String) {
        let nav = scene.nav(for: workspace)
        if nav.surface?.tilePath == path { nav.goHome() }
    }
}

/// The notices above the window's foot: "apps/x was deleted. Its data is
/// held until …, then wiped." with Undo (none for a wipe asked at once) and
/// Dismiss; then what an Undo came to.
struct TileDeleteNotices: View {
    let workspace: WorkspaceModel

    var body: some View {
        let store = TileLifecycleStore.shared
        let notices = store.notices(workspace), results = store.results(workspace)
        if !notices.isEmpty || !results.isEmpty {
            VStack(spacing: 6) {
                ForEach(notices) { n in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Image(systemName: "trash").foregroundStyle(XbinColor.muted)
                        Text(verbatim: n.text).font(.footnote).fixedSize(horizontal: false, vertical: true)
                            .accessibilityIdentifier("tile-deleted-notice")
                        Spacer(minLength: 4)
                        if n.undo {
                            let busy = store.busy.contains(n.id)
                            Button(busy ? TileDeleteSay.restoring : TileDeleteSay.undo) { Task { await store.undo(n, in: workspace) } }
                                .xbinPrimary().controlSize(.small).disabled(busy)
                                .accessibilityIdentifier("tile-deleted-undo")
                        }
                        Button { store.dismiss(n.id, in: workspace) } label: { Image(systemName: "xmark") }
                            .buttonStyle(.borderless)
                            .accessibilityLabel(TileDeleteSay.dismiss)
                    }
                    .padding(10)
                    .background(XbinColor.surface, in: .xbinPlate)
                    .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
                }
                ForEach(results) { r in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Image(systemName: XbinGlyphs.symbol(r.ok ? "ok" : r.warn ? "warn" : "error"))
                            .foregroundStyle(r.ok ? XbinColor.ok : r.warn ? XbinColor.warn : XbinColor.danger)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: r.text).font(.footnote).accessibilityIdentifier("tile-restored-notice")
                            ForEach(r.lines, id: \.self) { Text(verbatim: $0).font(.caption).foregroundStyle(XbinColor.muted) }
                        }
                        Spacer(minLength: 4)
                        Button { store.dismiss(r.id, in: workspace) } label: { Image(systemName: "xmark") }
                            .buttonStyle(.borderless)
                            .accessibilityLabel(TileDeleteSay.dismiss)
                    }
                    .padding(10)
                    .background(XbinColor.surface, in: .xbinPlate)
                    .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
                }
            }
            .padding(.horizontal, 12).padding(.bottom, 6)
        }
    }
}

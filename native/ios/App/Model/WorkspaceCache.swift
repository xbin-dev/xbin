import Foundation
import XbinCore

// What the app keeps of a workspace on the device so it paints at once and
// stays quick on a poor network (D348, D349): Home's snapshot and the
// workspace's packs of native code. One directory per workspace in
// Application Support — out of backups, with the protection class of the
// workspace list — never shared with another workspace, and removed at
// sign-out and when the workspace is removed.
//
//     Application Support/workspace-cache/<workspace>/home-<person>.json   HomeSnapshot
//     Application Support/workspace-cache/<workspace>/packs/…              PackStore

/// The answers Home was built from, as they came (what the snapshot keeps).
struct HomeRaw {
    var whoami: JSONValue?
    var components: JSONValue?
    var screens: JSONValue?
    var layout: JSONValue?
    var legacy: JSONValue?
    var report: JSONValue?
}

enum WorkspaceCacheDir {
    static var root: URL {
        FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("workspace-cache", isDirectory: true)
    }

    /// The workspace's directory, made (and kept out of backups) on first use.
    static func url(_ workspace: String) -> URL {
        let safe = workspace.replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "..", with: "_")
        let u = root.appendingPathComponent(safe, isDirectory: true)
        if !FileManager.default.fileExists(atPath: u.path) {
            try? FileManager.default.createDirectory(at: u, withIntermediateDirectories: true)
            excludeFromBackup(root)
            excludeFromBackup(u)
        }
        return u
    }

    /// The tiles' stores (`xbin.native.store`, D350): inside the workspace's
    /// directory (out of backups), readable after the phone's first unlock
    /// — a card refreshed in the background still reads it.
    static func tileStore(_ workspace: String) -> URL {
        let u = url(workspace).appendingPathComponent("tile-store", isDirectory: true)
        if !FileManager.default.fileExists(atPath: u.path) {
            #if os(iOS)
            let attrs: [FileAttributeKey: Any] = [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication]
            #else
            let attrs: [FileAttributeKey: Any] = [:]
            #endif
            try? FileManager.default.createDirectory(at: u, withIntermediateDirectories: true, attributes: attrs)
        }
        return u
    }

    static func remove(_ workspace: String) {
        try? FileManager.default.removeItem(at: root.appendingPathComponent(workspace.replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "..", with: "_"), isDirectory: true))
    }

    /// Caches, not the person's data: iCloud and device backups leave it out.
    static func excludeFromBackup(_ u: URL) {
        #if os(iOS)
        var u = u
        var v = URLResourceValues()
        v.isExcludedFromBackup = true
        try? u.setResourceValues(v)
        #endif
    }
}

@MainActor
extension WorkspaceModel {
    // MARK: Home from the device

    /// The snapshot file for the person this workspace is signed in as.
    private var snapshotURL: URL? {
        let user = record.user.id
        guard !user.isEmpty else { return nil }
        return WorkspaceCacheDir.url(id).appendingPathComponent(HomeSnapshot.fileName(user: user))
    }

    /// Paints Home from what the device kept (launch): whoami, the catalog,
    /// the screens, the layout, the reports — the refresh that follows
    /// replaces them in place. Whether there was a snapshot.
    @discardableResult
    func restoreSnapshot() -> Bool {
        guard let url = snapshotURL, let d = try? Data(contentsOf: url),
              let s = HomeSnapshot(data: d, user: record.user.id) else { return false }
        if let w = s.whoami { whoami = Whoami(json: w) }
        if let c = s.components {
            catalog = Catalog(json: c)
            catalogLoaded = true
        }
        shared = SharedScreens(json: s.screens)
        layout = PersonalLayout(json: s.layout)
        mobile = MobileScreens(json: s.legacy)
        if let r = s.report { statuses = TileStatuses(json: r) }
        raw = HomeRaw(whoami: s.whoami, components: s.components, screens: s.screens, layout: s.layout, legacy: s.legacy, report: s.report)
        rebuildHome()
        paintedAt = s.takenAt
        return true
    }

    /// Keeps what Home was just built from (after a refresh, a write).
    func saveSnapshot() {
        guard let url = snapshotURL, let user = whoami?.userID, !user.isEmpty, user == record.user.id else { return }
        let s = HomeSnapshot(user: user, takenAt: Date(), whoami: raw.whoami, components: raw.components, screens: raw.screens,
                             layout: raw.layout, legacy: raw.legacy, report: raw.report)
        guard let d = s.encoded() else { return }
        Task.detached(priority: .utility) {
            try? d.write(to: url, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        }
    }

    /// The layout pref as now stored (a write of the app's, a `prefs`
    /// event's re-read): the model and the snapshot follow.
    func layoutChanged(_ json: JSONValue?) {
        raw.layout = json
        layout = PersonalLayout(json: json)
        rebuildHome()
        saveSnapshot()
    }

    /// Sign-out and removal: Home's snapshot, the packs and the tiles' stores go.
    func clearDeviceCache() {
        let packs = self.packs
        Task { await packs.removeAll() }
        tileStore.removeAll()
        WorkspaceCacheDir.remove(id)
    }

    /// Tiles the person no longer sees (gone from `/components`): what the
    /// device kept of them goes — their store (D350), their kept cards.
    func forgetTilesGone(from old: Catalog, to new: Catalog) {
        guard !old.tiles.isEmpty else { return }
        let now = Set(new.tiles.map(\.path))
        for t in old.tiles where !now.contains(t.path) { forgetDeviceData(t.path) }
    }

    /// What the device kept of `tile` — its kept cards and screens, its
    /// store in either scope — goes: the tile left, or its partitions
    /// changed and what was kept was another partition's.
    func forgetDeviceData(_ tile: String) {
        NativeRuntimePool.shared.widgets(self).remove(tile)
        tileStore.remove(tile)
        tileStore.remove(storeScope(tile, partitioned: true))
    }

    /// The scope a tile's store answers in (`xbin.native.store`, D350): the
    /// tile's path, and the person's partition on a partitioned tile.
    func storeScope(_ tile: String, partitioned: Bool) -> String {
        partitioned ? "\(tile)#user:\(whoami?.userID ?? "")" : tile
    }

    // MARK: Packs (D349)

    /// This workspace's packs of native code: what the device holds and
    /// fetches, by hash (the tile's frame token signs each request).
    func makePacks() -> PackLibrary {
        let dir = WorkspaceCacheDir.url(id).appendingPathComponent("packs", isDirectory: true)
        let tokens = frameTokens
        let transport = self.transport
        // (the workspace's public origin: its transport sends there, through a tunnel when there is one)
        let origin = self.origin
        let client = AppInfo.clientHeader
        let store = PackStore(directory: dir, hasher: PackHash.hex)
        return PackLibrary(store: store) { tile, path in
            let token = try await tokens.token(for: tile)
            let r = try await transport.send(APIRequest("GET", path, headers: [TileScheme.frameTokenHeader: token,
                                                                               TileScheme.clientHeader: client]), to: origin)
            guard r.status == 401 else { return r }
            // the token died with the session behind it: once more with a fresh one
            await tokens.invalidate(tile, token: token)
            let fresh = try await tokens.renew(tile)
            return try await transport.send(APIRequest("GET", path, headers: [TileScheme.frameTokenHeader: fresh,
                                                                              TileScheme.clientHeader: client]), to: origin)
        }
    }

    /// This xbind serves packs (whoami `native.packs`); before them the
    /// app loads code by URL, as it always did.
    var packsServed: Bool { (whoami?.nativePacks ?? 0) >= 1 }

    /// How `tile` opens, once that can be known (D348): nil while whoami
    /// and the catalog haven't been read (``TileSurface/pickWhenKnown``).
    func surfaceWhenKnown(for tile: TileInfo) -> TileSurface? {
        let known = catalog[tile.path] != nil || tile.chrome
        return TileSurface.pickWhenKnown(known ? tile : nil, whoamiLoaded: whoami != nil, catalogLoaded: catalogLoaded,
                                         serverRuntime: whoami?.nativeRuntime, forceWeb: AppSettings.forcesWeb(id, tile.path),
                                         runtimeOff: AppModel.shared.runtimeGate != nil)
    }

    /// The marks Home and the screens show (D348): "Refreshing" while what
    /// they painted is read again, "Offline" when it couldn't be.
    var refreshMark: RefreshMark.State? {
        if offline || !NetworkWatch.shared.online { return .offline }
        return loading && homeLoaded ? .refreshing : nil
    }

    // MARK: Preloading (D348)

    /// The packs of the native tiles on screen `s`, fetched before they are
    /// opened — one `GET /native/packs`, then only the files the device
    /// lacks — unless the person's setting or the network says not now
    /// (Low Data Mode, an expensive path: ``PreloadSetting``). At most once
    /// a minute per screen.
    func preload(_ s: ScreenInfo) async {
        guard packsServed, NetworkWatch.shared.mayPreload else { return }
        let now = Date()
        if let last = preloadedAt[s.id], now.timeIntervalSince(last) < 60 { return }
        preloadedAt[s.id] = now
        let tiles = s.tiles.filter { p in catalog[p].map { $0.isListed && surfaceKind(for: $0) == .native } ?? false }
        guard !tiles.isEmpty else { return }
        let auth = self.auth
        await packs.preload(tiles: tiles) { path in try await auth.send(APIRequest("GET", path)) }
    }
}

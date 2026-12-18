import Foundation
import XbinCore

// The app's own screens (D348; docs/protocol/workspace.md §Mobile screens):
// what the workspace model writes for them. A person's mobile screens live
// in their `layout` pref, written read-modify-write — the pref read fresh,
// MobileLayout's edit applied (every rule of the protocol page kept, every
// field another client wrote kept), written with this install as the writer
// (its own `prefs` event is skipped). An org's mobile screen is an org
// screen: its cards go with `PUT /screens/org` under its revision (D55) —
// a stale one is refused and the screen read again.

/// A write the workspace refused because the screen changed meanwhile.
struct ScreenChangedError: Error, CustomStringConvertible {
    var description: String { "Someone changed this screen meanwhile; it shows their version now. Make your change again." }
}

@MainActor
extension WorkspaceModel {
    // MARK: Reading

    /// A card's size on the grid: the one its entry keeps, else the tile's
    /// own default (what it proposes; a card of its own 2 × 3, the default
    /// card 2 × 2), within what the tile allows.
    func cardSize(_ c: MobileCard) -> CardSpan {
        let p = catalog[c.path]?.mobile?.card
        if let s = c.size { return MobileGrid.clamp(s, to: p) }
        return defaultCardSize(c.path)
    }

    func defaultCardSize(_ path: String) -> CardSpan {
        let t = catalog[path]
        return MobileGrid.defaultSize(proposal: t?.mobile?.card, drawsOwnCard: t.map { cardRuns($0) } ?? false)
    }

    /// The tile's card is its own code's, run for the card (D348, D350):
    /// it opens as its native view, or it is a card alone (a card entry
    /// and no native view, ``TileInfo/cardAlone``) on an xbind that boots
    /// card entries (`whoami.native.card`) — runtimes not off, the tile not
    /// paused. Such a card's runtime boots its card entry; opening a card
    /// alone opens its web page.
    func cardRuns(_ t: TileInfo) -> Bool {
        if surfaceKind(for: t) == .native { return true }
        guard t.cardAlone, !t.isPaused, (whoami?.nativeCard ?? 0) >= 1, (whoami?.nativeRuntime ?? 0) >= 1 else { return false }
        return AppModel.shared.runtimeGate == nil
    }

    /// The widget size class a card of `span` columns tells an app before
    /// D348's API (`xbin.native.widgetSize`): one or two columns are small.
    static func widgetSize(_ s: CardSpan) -> CardSize { s.span <= 2 ? .small : .wide }

    /// The web screens arranged for the phone under the old pref (D125):
    /// "From a web screen…" marks them.
    func arrangedOnPhone(_ s: ScreenInfo) -> Bool { mobile.screens[s.id] != nil }

    // MARK: Writing a person's mobile screens

    /// "New screen", and "From a web screen…"'s copy: a mobile screen in the
    /// layout pref (a web "Home" seeded first when the layout has none). Its id.
    func addMobileScreen(name: String, icon: String? = nil, cards: [MobileCard] = []) async throws -> String {
        let stored = try await storedLayout()
        let id = LayoutPref.newScreenID()
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        let next = MobileLayout.addingScreen(id: id, name: trimmed.isEmpty ? "Screen \(home.screens.count + 1)" : String(trimmed.prefix(80)),
                                             icon: icon, cards: cards, to: stored, seed: shared.workspaceDefaultTiles,
                                             homeID: LayoutPref.newScreenID())
        try await writeLayout(next)
        return id
    }

    /// "From a web screen…": a COPY as a new mobile screen — the web screen
    /// stays as it is, and so does the old phone arrangement (its sizes and
    /// order are taken from it when there is one). Its id.
    func copyWebScreen(_ web: ScreenInfo) async throws -> String {
        let visible = Set(catalog.listed.map(\.path))
        let cards = MobileLayout.copyCards(of: web, legacy: mobile, visible: { visible.contains($0) }) { self.defaultCardSize($0) }
        return try await addMobileScreen(name: web.name, icon: web.icon, cards: cards)
    }

    /// A mobile screen's cards, in order, with their sizes.
    func saveCards(_ s: ScreenInfo, _ cards: [MobileCard]) async throws {
        if s.kind == .org {
            try await saveOrgScreen(s, ["tiles": MobileLayout.orgTiles(cards, existing: storedOrgTiles(s.id)), "rev": .int(Int64(s.rev ?? 0))])
            return
        }
        let stored = try await storedLayout()
        guard let next = MobileLayout.settingCards(cards, screen: s.id, in: stored) else { throw ScreenGoneError() }
        try await writeLayout(next)
    }

    /// A mobile screen's name and emoji (`icon` "" clears it).
    func renameScreen(_ s: ScreenInfo, name: String?, icon: String?) async throws {
        if s.kind == .org {
            var body: [String: JSONValue] = [:]
            if let name { body["name"] = .string(name) }
            if let icon { body["icon"] = .string(ScreenIcon.valid(icon) ?? "") }
            try await saveOrgScreen(s, body)
            return
        }
        let stored = try await storedLayout()
        guard let next = MobileLayout.renaming(screen: s.id, name: name, icon: icon, in: stored) else { throw ScreenGoneError() }
        try await writeLayout(next)
    }

    /// Removes a person's mobile screen (and the folder items filing it).
    func deleteScreen(_ s: ScreenInfo) async throws {
        guard s.kind == .personal else { return }
        let stored = try await storedLayout()
        guard let next = MobileLayout.removingScreen(s.id, from: stored) else { return }
        try await writeLayout(next)
    }

    // MARK: -

    /// The layout pref as stored now (nil: none yet) — read naming this
    /// app as its writes do, so a screen line xbind applied counts as seen
    /// by the write that follows (D363).
    private func storedLayout() async throws -> JSONValue? {
        let r = try await auth.send(LayoutPref.get(LayoutPref.path, writer: AppSettings.installID))
        guard r.status == 200 || r.status == 404 else { throw APIError(r) }
        return r.status == 200 ? try r.json() : nil
    }

    private func writeLayout(_ next: JSONValue) async throws {
        _ = try await auth.call(LayoutPref.put(LayoutPref.path, next, writer: AppSettings.installID))
        layoutChanged(next)
    }

    /// An org mobile screen's tiles as `/screens` last gave them.
    private func storedOrgTiles(_ id: String) -> JSONValue? {
        (raw.screens?["orgMobile"]?.arrayValue ?? []).first { $0["id"]?.stringValue == id }?["tiles"]
    }

    /// `PUT /screens/org` for org mobile screen `s` with `fields`; a stale
    /// revision (409) reads the screens again and says so.
    private func saveOrgScreen(_ s: ScreenInfo, _ fields: [String: JSONValue]) async throws {
        var body = fields
        body["id"] = .string(s.id)
        body["org"] = .string(s.org ?? "")
        let r = try await auth.send(APIRequest.json("PUT", "/api/xbin/screens/org", .object(body)))
        if r.status == 409 {
            await reloadSharedScreens()
            throw ScreenChangedError()
        }
        guard r.isSuccess else { throw APIError(r) }
        await reloadSharedScreens()
    }

    /// `GET /screens` again: org screens (web and mobile), folders, the default.
    func reloadSharedScreens() async {
        guard let j = try? await auth.json(APIRequest("GET", "/api/xbin/screens")) else { return }
        raw.screens = j
        shared = SharedScreens(json: j)
        rebuildHome()
        saveSnapshot()
    }
}

/// The screen being written isn't in the layout any more (removed on
/// another device).
struct ScreenGoneError: Error, CustomStringConvertible {
    var description: String { "This screen was removed meanwhile." }
}

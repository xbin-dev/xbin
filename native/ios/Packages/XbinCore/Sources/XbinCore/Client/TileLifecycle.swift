import Foundation

// Disable and delete in the app's tile menu (D351, D352): who is offered
// them, the confirmation's words, and the words of the Delete… sheet, the
// Undo notice and the Deleted tiles screen — the web's own
// (workspace-template/shell/menus.js, web/bx-tile-delete.js,
// workspace-template/shell/shell-delete.js, web/bx-tiles-deleted.js,
// web/tiles-deleted-sheets.js), said here once. The logic is
// TileDeleteWords (held to web/tile-delete-words.js by vectors).

public enum TileManage {
    /// A tile manager (D24, the shell's `_canAdminTile`): a workspace admin,
    /// the tile's user-owner, or an admin of the org that owns it.
    public static func canManage(path: String, owner: String, who: Whoami?) -> Bool {
        guard let who else { return false }
        if who.admin { return true }
        if (who.json["owned"]?.arrayValue ?? []).contains(where: { $0.stringValue == path }) { return true }
        if owner.hasPrefix("org:") {
            let org = String(owner.dropFirst(4))
            return who.orgs.contains { $0.id == org && $0.admin }
        }
        return false
    }

    /// Someone who may see Deleted tiles: an admin, or a manager of some tile
    /// (they see the records of tiles they managed; the server says which).
    public static func seesDeleted(_ who: Whoami?) -> Bool {
        guard let who, who.features.contains(TileDeleteWords.feature) else { return false }
        return who.admin || !(who.json["owned"]?.arrayValue ?? []).isEmpty || who.orgs.contains(where: \.admin)
    }

    /// `deletable(path)`: never the workspace's chrome (root, shell) nor an
    /// essential tile under tiles/ — the dialog says when xbind refuses others.
    public static func deletable(_ path: String) -> Bool {
        !path.isEmpty && path != "root" && path != "shell" && !path.hasPrefix("tiles/") && !path.hasPrefix("xbin/")
    }

    /// The web shell's confirmation (menus.js `disableQuestion`).
    public static func disableQuestion(_ path: String) -> String {
        "Disable \(path)? It stops now and leaves everyone's screens; an admin enables it again in the admin console. Its terminals and agent sessions keep working."
    }

    /// `POST /lifecycle {component, state}`.
    public static func lifecycle(_ path: String, _ state: String) -> APIRequest {
        .json("POST", "/api/xbin/lifecycle", ["component": .string(path), "state": .string(state)])
    }
}

/// The Delete… sheet's, the Undo notice's and the Deleted tiles screen's words.
public enum TileDeleteSay {
    // the sheet (bx-tile-delete.js)
    public static func title(_ tile: String) -> String { "Delete \(tile)" }
    public static func refusedTitle(_ tile: String) -> String { "\(tile) can’t be deleted" }
    public static func reading(_ tile: String) -> String { "Reading what deleting \(tile) does…" }
    public static func lead(date: String, until: String) -> String {
        "It stops now and leaves every screen. Everything of it is held, restorable in place, until \(date)\(until.isEmpty ? "" : " (\(until))"); then it is wiped."
    }
    public static let stopsNow = "Stops now"
    public static func unboundHead(bindings: Int, grants: Int) -> String {
        "Unbound and revoked: \(TileDeleteWords.plural(bindings, "binding")), \(TileDeleteWords.plural(grants, "grant"))"
    }
    public static let nothingBound = "Nothing is bound to it, and no grant names it."
    public static let offeredBack = "A restore offers each one back, ticked, to re-apply in one click."
    /// …where `n` of them only a workspace admin may put back after this person's restore (bx-tile-delete.js).
    public static func offeredBack(except n: Int) -> String {
        n <= 0 ? offeredBack
            : "A restore offers each one back to re-apply in one click, except the \(n == 1 ? "one" : String(n)) marked: only a workspace admin may put \(n == 1 ? "it" : "those") back."
    }
    /// A line only a workspace admin may put back after this person's restore (its mark).
    public static let needsAdminMark = "needs an admin to put back"
    public static func heldUntil(_ date: String) -> String { "Held until \(date)" }
    public static let neverHeld = "Never held or wiped"
    public static let notBack = "Not brought back by a restore"
    public static let wipeNowToggle = "Wipe now instead of in 7 days"
    public static func typeToDelete(_ tile: String) -> String { "Type \(tile) to delete it" }
    public static func typeAgain(_ tile: String) -> String { "Type \(tile) again to wipe it now" }
    public static func deleteButton(_ tile: String, wipeNow: Bool) -> String { wipeNow ? "Delete and wipe now" : "Delete \(tile)" }
    public static let deleting = "Deleting…"
    public static let cancel = "Cancel"
    public static let close = "Close"
    public static let missingTail = "Until then, switch it off instead (Admin, Disable)."
    public static let unreachable = "xbind could not be reached: try again."
    public static let unreachableDelete = "xbind could not be reached: nothing was deleted. Try again."
    public static let boundTo = "bound to"
    public static let mayUse = "may use"

    // the Undo notice (shell-delete.js)
    public static let undo = "Undo"
    public static let restoring = "Restoring…"
    public static let dismiss = "Dismiss"
    public static let unreachableRestore = "xbind could not be reached: nothing was restored. Try again."
    public static func notRestored(_ tile: String, _ error: String) -> String { "\(tile) wasn’t restored: \(error)" }
    public static func adminPutsBack(_ text: String) -> String { "Only a workspace admin puts this back: \(text)" }
    /// The Undo's line for a checklist row the person may not re-apply (shell-delete.js): an admin's to put back,
    /// or — xbind's verdict said no one may as things stand — its own words, which say so.
    public static func leftLine(_ row: TileDeleteWords.OfferRow) -> String {
        row.of != nil && !row.needsAdmin ? row.text : adminPutsBack(row.text)
    }

    // the Deleted tiles screen (bx-tiles-deleted.js, tiles-deleted-sheets.js)
    public static let screenTitle = "Deleted tiles"
    public static let screenAbout = "Tiles deleted in this workspace, held until their wipe: restore one in place, postpone its wipe, or wipe it now."
    public static let empty = "No deleted tiles: nothing is held."
    /// For a person who is no workspace admin (deleted-page.js, bx-tiles-deleted.js): the records xbind gives them.
    public static let screenAboutPerson = "The deleted tiles you managed, and the ones with your data in them, until their wipe. Restore puts a tile back where it was, with what you may re-apply of its bindings and grants; downloading a whole tile’s archive, or wiping it sooner or later, is a workspace admin’s."
    public static let emptyPerson = "No deleted tiles of yours: nothing you managed, and nothing with your data in it, is held."
    /// The person's own partition data in a record (act `mine`): their partitions page downloads it.
    public static let downloadMine = "Download my data"
    public static let linkGone = "The deleted tile in this link is no longer held: it was restored or wiped."
    public static let restore = "Restore"
    public static let postpone = "Postpone…"
    public static let wipeNow = "Wipe now…"
    /// The recovery archive is a large download with a password: the app
    /// opens the admin console's Deleted tiles on the web for it, and says so.
    public static let downloadOnWeb = "Download on the web"
    public static let downloadOnWebAbout = "The recovery archive is a large download with a password: the admin console's Deleted tiles opens on the web for it."
    public static let unreadable = "Records xbind couldn’t read"
    public static let unboundByDelete = "Unbound by the delete"
    public static let restoredAsk = "The delete unbound these. Each is re-applied as you, under your own checks: untick what should stay unbound."
    public static let restoredNothing = "The delete unbound nothing: there is nothing to re-apply."
    public static let adminOnly = "Only a workspace admin puts these back"
    /// The checklist's rows the person may not re-apply (tiles-deleted-sheets.js).
    public static let needsAdminHead = "Needs a workspace admin"
    public static func needsAdminAbout(_ n: Int) -> String {
        "Left unbound: a workspace admin puts \(n == 1 ? "it" : "these") back (the admin console, or bx bind and bx grant)."
    }
    public static let notAsThingsStand = "Can’t be re-applied as things stand"
    public static let nothingYours = "Nothing the delete unbound is yours to re-apply."
    public static let skip = "Skip"
    public static func reapply(_ n: Int) -> String { "Re-apply \(n)" }
    public static let reapplying = "Re-applying…"
    public static func postponeTitle(_ tile: String) -> String { "Postpone the wipe of \(tile)" }
    public static func postponeDue(_ dateTime: String, _ until: String) -> String {
        "Its wipe is due \(dateTime) (\(until)). It stays restorable, and its archive downloadable, until the new date."
    }
    public static let daysLater = "Days later (1 to 30)"
    public static func movesTo(_ dateTime: String) -> String { "The wipe moves to \(dateTime)." }
    public static let wholeDays = "A whole number of days, 1 to 30."
    public static func postponeButton(_ days: Int) -> String { "Postpone \(days > 0 ? TileDeleteWords.plural(days, "day") : "")" }
    public static let postponing = "Postponing…"
    public static func wipeTitle(_ tile: String) -> String { "Wipe \(tile) now" }
    public static func wipeInstead(_ date: String) -> String { "Instead of on \(date), everything of it is destroyed now:" }
    public static let keepACopy = "To keep a copy, download its recovery archive first."
    public static func typeToWipe(_ tile: String) -> String { "Type \(tile) to wipe it now" }
    public static func wipeButton(_ tile: String) -> String { "Wipe \(tile) now" }
    public static let wiping = "Wiping…"
    public static func wipeRuns(_ tile: String) -> String { "\(tile): the wipe runs now." }
    public static func postponed(_ tile: String) -> String { "\(tile): the wipe is postponed." }
    public static func restoredNote(_ tile: String) -> String { "\(tile) is restored." }
    public static let unreachableShort = "xbind could not be reached: nothing was restored."
    /// A person's own data in a deleted partitioned tile: their partitions page.
    public static let yourData = "Your data in it: download it from Your partitions on the web."
}

/// A deleted tile's record (`GET /tiles/deleted`), the parts the app shows.
public struct DeletedTile: Sendable, Equatable, Identifiable {
    public var id: String
    public var tile: String
    public var json: JSONValue
    public init?(json: JSONValue) {
        guard let id = json["id"]?.stringValue, let tile = json["tile"]?.stringValue else { return nil }
        self.id = id
        self.tile = tile
        self.json = json
    }
    /// A person's own record (partition data in it; nothing of who did what).
    public var mine: Bool { json["mine"]?.boolValue == true }
    public var when: String { json["committed"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } ?? json["at"]?.stringValue ?? "" }
    public var by: String { TileDeleteWords.by(json["by"]) }
    public var unbound: (bindings: [TileDeleteWords.Binding], grants: [TileDeleteWords.Grant]) {
        ((json["unbound"]?["bindings"]?.arrayValue ?? []).map(TileDeleteWords.binding),
         (json["unbound"]?["grants"]?.arrayValue ?? []).map(TileDeleteWords.grant))
    }
    public var kept: [String] { (json["kept"]?.arrayValue ?? []).compactMap(\.stringValue).map(TileDeleteWords.sentence) }

    public static func list(_ j: JSONValue?) -> [DeletedTile] { (j?["deleted"]?.arrayValue ?? []).compactMap(DeletedTile.init(json:)) }
    public static func unreadable(_ j: JSONValue?) -> [(String, String)] {
        (j?["unreadable"]?.objectValue ?? [:]).map { ($0.key, $0.value.stringValue ?? "") }.sorted { $0.0 < $1.0 }
    }
}

/// Where a link about a deleted tile lands — `c/tiles/admin/#deleted=<id>`
/// (an admin's inbox rows of D352) or xbind's deleted tiles page
/// `xbin/deleted#deleted=<id>` (a manager's who is no admin;
/// ``DeepLink/deletedTiles(workspace:record:)``): the record's id, or nil.
public enum DeletedLink {
    /// xbind's deleted tiles page's name under `xbin/` (protocol/core.md).
    public static let pageName = "deleted"

    public static func record(tile: String, fragment: String?) -> String? {
        guard tile == "tiles/admin" else { return nil }
        return record(fragment: fragment)
    }

    /// The `deleted=<id>` of a fragment (`a=b&deleted=<id>`), when it is an id.
    public static func record(fragment: String?) -> String? {
        guard let f = fragment else { return nil }
        for pair in f.split(separator: "&") {
            let kv = pair.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false)
            if kv.count == 2, kv[0] == "deleted" {
                let id = String(kv[1]).removingPercentEncoding ?? String(kv[1])
                return TraceTarget.isID(id) ? id : nil
            }
        }
        return nil
    }
    /// The inbox kinds about a deleted tile (sender `xbin`).
    public static let kinds: Set<String> = ["tile.deleted", "tile.wipe-soon", "tile.wipe-grace", "tile.wipe-failed", "tile.wiped", "tile.deleted-mine"]
}

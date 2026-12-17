import Foundation

/// The rules and words of a plan's lines that disable or delete a tile
/// (D353; docs/protocol/delegation.md §Lines that disable or delete a
/// tile): a port of the web chrome's `agent-danger-words.js`, held to it by
/// the vectors `native/tools/delegation-words.mjs --danger-words` writes
/// (danger-words.json; DelegationDangerWordsTests).
///
/// Such a line is never preticked and never covered by Apply: it is chosen
/// only by its own confirmation — the tile's path typed (a delete), a
/// toggle naming the tile (a disable) — and the approve carries that path
/// for each (``body(_:given:)``), which xbind checks. Everything said of
/// what it does is xbind's (the line's effects); the agent's reason is the
/// agent's, labelled so.
public enum DangerWords {
    /// The kinds of a line that disables or deletes a tile.
    public static let kinds = ["tile.disable", "tile.delete"]

    /// The line disables or deletes a tile.
    public static func isDanger(_ item: AdminChangeSet.Item?) -> Bool { item.map { kinds.contains($0.kind) } ?? false }

    private static func plural(_ n: Int, _ one: String) -> String { "\(n) \(n == 1 ? one : one + "s")" }
    private static func verbOf(_ kind: String) -> String { kind == "tile.delete" ? "delete" : kind == "tile.disable" ? "disable" : "" }

    /// The tile the line names — its argument, as xbind keeps it ("" none).
    public static func tile(_ item: AdminChangeSet.Item?) -> String {
        guard let t = item?.args?["tile"]?.stringValue else { return "" }
        var s = Substring(t.trimmingCharacters(in: .whitespacesAndNewlines))
        while s.hasPrefix("/") { s = s.dropFirst() }
        while s.hasSuffix("/") { s = s.dropLast() }
        return String(s)
    }

    /// The set's lines that disable or delete a tile and are not decided
    /// yet, a delete first — what the frame of the review stands for. None
    /// on a request from another person (xbind never makes one) or a set no
    /// longer waiting.
    public static func of(_ c: AdminChangeSet?) -> [AdminChangeSet.Item] {
        guard let c, c.from.isEmpty, c.state == .proposed else { return [] }
        let out = c.items.filter { isDanger($0) && $0.result.isEmpty }
        return out.filter { $0.kind == "tile.delete" } + out.filter { $0.kind != "tile.delete" }
    }

    /// What the person gave for the line — typed, or toggled — is its tile's path, exactly.
    public static func confirmed(_ item: AdminChangeSet.Item, _ given: String?) -> Bool {
        let t = tile(item)
        return isDanger(item) && item.blocked.isEmpty && !t.isEmpty && given == t
    }

    private static func item(_ c: AdminChangeSet, _ n: Int) -> AdminChangeSet.Item? { c.items.indices.contains(n - 1) ? c.items[n - 1] : nil }

    /// The lines an approve names: the ticked lines that aren't danger
    /// lines, and each danger line its person confirmed, in order.
    public static func chosen(_ c: AdminChangeSet, ticks: [Int], given: [Int: String] = [:]) -> [Int] {
        let plain = ticks.filter { !isDanger(item(c, $0)) }
        let danger = of(c).filter { confirmed($0, given[$0.n]) }.map(\.n)
        return Set(plain + danger).sorted()
    }

    /// The approve's confirm: each danger line its person confirmed, its tile's path.
    public static func body(_ c: AdminChangeSet, given: [Int: String] = [:]) -> [Int: String] {
        var out: [Int: String] = [:]
        for it in of(c) where confirmed(it, given[it.n]) { out[it.n] = tile(it) }
        return out
    }

    /// The red button may be pressed: a danger line is confirmed, and no
    /// path typed is half-right (a typo never goes ahead without its line).
    public static func armed(_ c: AdminChangeSet, given: [Int: String] = [:]) -> Bool {
        let lines = of(c)
        let typedWrong = lines.contains { $0.kind == "tile.delete" && given[$0.n].map { !$0.isEmpty } == true && !confirmed($0, given[$0.n]) }
        return !typedWrong && lines.contains { confirmed($0, given[$0.n]) }
    }

    // MARK: The words

    /// The word the hazard bands repeat.
    public static let band = "DANGER"
    public static let facts = "What xbin says this does"
    public static let reason = "The agent’s reason — not checked by xbin"
    /// The default, at the bar's primary place.
    public static let decline = "Decline"
    /// The web's line about its keyboard (the app says ``tap``).
    public static let enter = "Enter declines. Nothing is deleted or switched off until you confirm the line and press its red button."
    /// The app's line under the lines: what decides here.
    public static let tap = "Nothing is deleted or switched off until you confirm the line and press its red button."
    public static let stale = "What this line does changed since your agent proposed it: xbin shows it as it is now. Read it again, and confirm it again."

    /// The plain headline: "The workspace agent wants to DELETE the tile apps/x".
    public static func heading(_ c: AdminChangeSet) -> String {
        let lines = of(c)
        guard let first = lines.first else { return "" }
        let more = lines.count - 1, t = tile(first)
        return "The workspace agent wants to \(verbOf(first.kind).uppercased()) the tile \(t.isEmpty ? "(unnamed)" : t)\(more > 0 ? " — and \(plural(more, "more tile"))" : "")"
    }

    /// DELETE | DISABLE ("" another kind).
    public static func verb(_ item: AdminChangeSet.Item?) -> String { verbOf(item?.kind ?? "").uppercased() }
    /// A delete's confirmation, typed.
    public static func type(_ item: AdminChangeSet.Item) -> String { "Type \(tile(item)) to delete it" }
    /// A disable's confirmation, toggled.
    public static func tick(_ item: AdminChangeSet.Item) -> String { "Yes, disable \(tile(item))" }
    /// What stays, and how it comes back.
    public static func stays(_ item: AdminChangeSet.Item?) -> String {
        item?.kind == "tile.delete"
            ? "It is held for 7 days after you delete it: until then its managers restore it from Deleted tiles (/xbin/deleted), a workspace admin also from the admin console, or with bx tile restore."
            : "Nothing is deleted or unbound: a workspace admin turns it back on in the admin console."
    }

    /// The red button, by what is confirmed (the first line's words while
    /// nothing is), with how many other ticked lines it applies.
    public static func button(_ c: AdminChangeSet, given: [Int: String] = [:], others: Int = 0) -> String {
        let done = of(c).filter { confirmed($0, given[$0.n]) }
        let pick = done.isEmpty ? Array(of(c).prefix(1)) : done
        guard !pick.isEmpty else { return "" }
        func list(_ ts: [String]) -> String { ts.count > 2 ? "\(ts[0]), \(ts[1]) and \(plural(ts.count - 2, "more"))" : ts.joined(separator: " and ") }
        let del = pick.filter { $0.kind == "tile.delete" }.map(tile), off = pick.filter { $0.kind != "tile.delete" }.map(tile)
        let head = [del.isEmpty ? "" : "Delete \(list(del))", off.isEmpty ? "" : "\(del.isEmpty ? "Disable" : "disable") \(list(off))"].filter { !$0.isEmpty }.joined(separator: " and ")
        return others > 0 ? "\(head), and apply \(plural(others, "other change"))" : head
    }

    /// The quiet Apply of the other ticked lines, which never takes a danger line.
    public static func others(_ n: Int) -> String { "Apply \(plural(n, "other change")) — not this" }

    /// The Needs row's title: what is asked ("" none).
    public static func need(_ c: AdminChangeSet) -> String {
        let lines = of(c)
        guard let first = lines.first else { return "" }
        return "Your agent wants to \(verbOf(first.kind)) the tile \(tile(first))\(lines.count > 1 ? " (and \(plural(lines.count - 1, "more tile")))" : "")"
    }

    /// "delete" | "disable" — the first danger line's act ("" none): the
    /// tone of a Needs row, a notification's.
    public static func act(_ c: AdminChangeSet) -> String { of(c).first.map { verbOf($0.kind) } ?? "" }

    /// An applied line's outcome in words — where a deleted tile is held
    /// and how it comes back ("" for another line, or one not applied).
    public static func text(_ item: AdminChangeSet.Item) -> String {
        guard item.result == "applied", isDanger(item) else { return "" }
        if item.kind == "tile.disable" { return "Switched off: a workspace admin turns it back on in the admin console." }
        let o = item.out
        var when = "for 7 days"
        if let at = DelegateTime.date(o?["wipesAt"].flatMap { $0.stringValue != nil ? $0 : nil }) {
            let f = DateFormatter()
            f.locale = Locale(identifier: "en_US_POSIX")
            f.timeZone = TimeZone(identifier: "UTC")
            f.dateFormat = "yyyy-MM-dd HH:mm"
            when = "until \(f.string(from: at)) UTC"
        }
        let id = o?["id"]?.stringValue ?? ""
        return "Deleted. It is held \(when); until then its managers restore it from Deleted tiles (/xbin/deleted), a workspace admin also from the admin console, or with bx tile restore\(id.isEmpty ? "" : " \(id)")."
    }

    /// The lines a 409 `{changed: [n…], danger: true}` named, as
    /// ``DelegateOutcome/changed(what:message:)`` carries them ("danger:1,2");
    /// nil: another change.
    public static func changedLines(_ what: String) -> [Int]? {
        guard what.hasPrefix("danger:") else { return nil }
        return what.dropFirst("danger:".count).split(separator: ",").compactMap { Int($0) }
    }
}

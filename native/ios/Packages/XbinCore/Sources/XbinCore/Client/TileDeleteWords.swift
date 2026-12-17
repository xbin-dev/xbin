import Foundation

// Deleting a tile in the app (D351, D352): the words and the pure logic the
// web's dialog, Undo notice and Deleted tiles tab share
// (web/tile-delete-words.js), ported line for line and held to it by
// native/tools/app-words.mjs's vectors (tile-delete-words.json). The routes
// (docs/protocol/tiles.md §Deleting a tile, docs/protocol/tile-wipe.md) are
// a person's own: the app calls them with the device's session.

public enum TileDeleteWords {
    // MARK: Routes

    public enum Route {
        static func enc(_ s: String) -> String { URLComponent.encode(s) }
        public static func preview(_ tile: String) -> String { "/api/xbin/tiles/delete-preview?tile=\(enc(tile))" }
        public static let del = "/api/xbin/tiles/delete"
        public static let list = "/api/xbin/tiles/deleted"
        public static func one(_ id: String) -> String { "/api/xbin/tiles/deleted/\(enc(id))" }
        public static func restore(_ id: String) -> String { "/api/xbin/tiles/deleted/\(enc(id))/restore" }
        public static func wipe(_ id: String) -> String { "/api/xbin/tiles/deleted/\(enc(id))/wipe" }
        public static func postpone(_ id: String) -> String { "/api/xbin/tiles/deleted/\(enc(id))/postpone" }
        public static func archive(_ id: String) -> String { "/api/xbin/tiles/deleted/\(enc(id))/archive" }
        public static let bindings = "/api/xbin/bindings"
        public static let grants = "/api/xbin/grants"
    }

    /// `tile-delete/1` in GET /whoami's features: this xbind deletes tiles.
    public static let feature = "tile-delete/1"

    // MARK: Answers

    /// `routeMissing`: an older xbind (a plain 404/405, not one of xbind's
    /// JSON refusals), or a 501.
    public static func routeMissing(_ status: Int, _ body: JSONValue?) -> Bool {
        if status == 501 { return true }
        return (status == 404 || status == 405) && body?["error"]?.stringValue == nil
    }

    static let acts = ["delete": "deleting tiles", "list": "a list of deleted tiles", "restore": "restoring a deleted tile",
                       "wipe": "wiping a deleted tile at once", "postpone": "postponing a wipe", "archive": "recovery archives",
                       "mine": "downloading your data from a deleted tile", "gpg": "encrypting a recovery archive to a GPG key"]
    /// `missingWords`.
    public static func missing(_ act: String) -> String { "This xbind does not offer \(acts[act] ?? act) yet: update xbind." }

    /// `answer`: an answer's own words, or a line naming the status.
    public static func error(_ r: APIResponse) -> String {
        (try? r.json())?["error"]?.stringValue ?? "xbind answered \(r.status)"
    }

    // MARK: Time (local time, as the web's)

    static let days = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"]
    static let months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]

    public static func plural(_ n: Int, _ one: String, _ many: String? = nil) -> String { "\(n) \(n == 1 ? one : (many ?? one + "s"))" }

    static func ms(_ v: JSONValue?) -> Double? {
        guard let v else { return nil }
        if let n = v.doubleValue { return n }
        guard let d = DelegateTime.date(v) else { return nil }
        return d.timeIntervalSince1970 * 1000
    }
    public static func ms(_ s: String) -> Double? { s.isEmpty ? nil : ms(.string(s)) }

    static func parts(_ ms: Double, _ tz: TimeZone) -> DateComponents {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = tz
        return c.dateComponents([.year, .month, .day, .weekday, .hour, .minute], from: Date(timeIntervalSince1970: ms / 1000))
    }

    /// `dateWords`: "Wed 23 Dec 2026" ('' for no time).
    public static func date(_ at: String, tz: TimeZone = .current) -> String {
        guard let t = ms(at), t > 0 else { return "" }
        let c = parts(t, tz)
        return "\(days[(c.weekday ?? 1) - 1]) \(c.day ?? 0) \(months[(c.month ?? 1) - 1]) \(c.year ?? 0)"
    }

    /// `dateTimeWords`: "Wed 23 Dec 2026, 14:05".
    public static func dateTime(_ at: String, tz: TimeZone = .current) -> String {
        let d = date(at, tz: tz)
        guard !d.isEmpty, let t = ms(at) else { return "" }
        let c = parts(t, tz)
        return d + ", " + String(format: "%02d:%02d", c.hour ?? 0, c.minute ?? 0)
    }

    static func jsRound(_ x: Double) -> Int { Int((x + 0.5).rounded(.down)) }

    static func span(_ x: Int) -> String {
        x < 60 ? plural(x, "minute") : x < 48 * 60 ? plural(jsRound(Double(x) / 60), "hour") : plural(jsRound(Double(x) / 1440), "day")
    }

    /// `untilWords`: "in 6 days", "due now", "overdue by 2 days".
    public static func until(_ at: String, now: Double) -> String {
        guard let t = ms(at), t > 0 else { return "" }
        let m = jsRound((t - now) / 60000)
        if m >= 1 { return "in \(span(m))" }
        if m > -1 { return "due now" }
        return "overdue by \(span(-m))"
    }

    /// `agoWords`: "just now", "5 minutes ago", "3 hours ago", "2 days ago".
    public static func ago(_ at: String, now: Double) -> String {
        guard let t = ms(at), t > 0 else { return "" }
        let m = jsRound((now - t) / 60000)
        if m < 1 { return "just now" }
        if m < 60 { return "\(plural(m, "minute")) ago" }
        if m < 48 * 60 { return "\(plural(jsRound(Double(m) / 60), "hour")) ago" }
        return "\(plural(jsRound(Double(m) / 1440), "day")) ago"
    }

    /// `soon`: under a day away (or past) — the countdown's warn tint.
    public static func soon(_ at: String, now: Double) -> Bool {
        guard let t = ms(at) else { return false }
        return t - now < 24 * 3600e3
    }

    /// `byWords`: a user id, "the root token", or "xbind".
    public static func by(_ by: JSONValue?) -> String {
        if let u = by?["user"]?.stringValue, !u.isEmpty { return u }
        return by?["owner"]?.boolValue == true ? "the root token" : "xbind"
    }

    // MARK: The preview

    /// One unbound binding by name (`bindingLine`). needsAdmin, why: only a
    /// workspace admin may put it back after this person's restore, and the
    /// route's words (xbind's verdict, a preview's or an offer's; an older
    /// xbind says nothing).
    public struct Binding: Sendable, Equatable {
        public var consumer: String, slot: String, provider: String, route: String, cap: String, mine: Bool
        public var needsAdmin = false, why = ""
    }
    /// One revoked grant (`grantLine`), with the same verdict.
    public struct Grant: Sendable, Equatable {
        public var from: String, target: String, role: String
        public var needsAdmin = false, why = ""
    }

    struct Ref { var ref: String, host = "", zone = "", listen = ""; var route: String { !host.isEmpty ? host : !zone.isEmpty ? zone : listen } }
    static func refOf(_ b: JSONValue?) -> Ref {
        let r = b?["ref"]
        if let s = r?.stringValue { return Ref(ref: s) }
        if let s = r?["ref"]?.stringValue {
            return Ref(ref: s, host: r?["host"]?.stringValue ?? "", zone: r?["zone"]?.stringValue ?? "", listen: r?["listen"]?.stringValue ?? "")
        }
        return Ref(ref: b?["provider"]?.stringValue ?? "")
    }

    public static func binding(_ b: JSONValue?) -> Binding {
        let r = refOf(b)
        let c = b?["consumer"]?.stringValue ?? ""
        return Binding(consumer: c == "*" ? "every tile (the workspace default)" : c, slot: b?["slot"]?.stringValue ?? "",
                       provider: r.ref.isEmpty ? (b?["provider"]?.stringValue ?? "") : r.ref, route: r.route,
                       cap: b?["cap"]?.stringValue ?? "", mine: b?["mine"]?.boolValue ?? false,
                       needsAdmin: b?["needsAdmin"]?.boolValue ?? false, why: b?["why"]?.stringValue ?? "")
    }
    public static func grant(_ g: JSONValue?) -> Grant {
        Grant(from: g?["from"]?.stringValue ?? "", target: g?["target"]?.stringValue ?? "", role: g?["role"]?.stringValue ?? "",
              needsAdmin: g?["needsAdmin"]?.boolValue ?? false, why: g?["why"]?.stringValue ?? "")
    }

    /// A warning: its key and a sentence (`warningOf`).
    public struct Warning: Sendable, Equatable { public var key: String, text: String }
    static let warn = ["ARCHIVER": "It is the workspace’s archiver: every scheduled backup stops until another is bound.",
                       "PUBLIC": "Its public hosts go offline.",
                       "IMPORTED": "It follows a repository: its import goes with it, and comes back with a restore."]
    public static func warning(_ w: String) -> Warning {
        var key = "", rest = w
        if let i = w.firstIndex(of: ":"), i > w.startIndex {
            let head = String(w[..<i])
            if head == head.uppercased() {
                key = head
                rest = String(w[w.index(after: i)...]).trimmingCharacters(in: .whitespacesAndNewlines)
            }
        }
        if let t = warn[key] { return Warning(key: key, text: t) }
        guard let f = rest.first else { return Warning(key: key, text: "") }
        let s = f.uppercased() + rest.dropFirst()
        return Warning(key: key, text: s + (rest.hasSuffix(".") || rest.hasSuffix("!") ? "" : "."))
    }

    /// `refusalHint`.
    public static func refusalHint(_ s: String) -> String {
        func has(_ p: String) -> Bool { s.range(of: p, options: .regularExpression) != nil }
        if has("system component") { return "Switch it off instead: Admin, Disable." }
        if has("holds other tiles") { return "Delete or move the tiles inside it first." }
        if has("offloaded") { return "Restore it first (Admin, Enable), then delete it." }
        if has("under way|runs on it|runs —|is being") { return "Try again when that is done." }
        if has("another filesystem") { return "Ask a workspace admin: this version moves a tile’s stores by rename only." }
        if has("chrome|essential") { return "The shell and the admin console are how a workspace undoes things: they stay." }
        if has("storage name|tile-names") { return "Settle its name first: bx tile-names." }
        return ""
    }

    /// `sentence`: first letter up, a full stop.
    public static func sentence(_ s: String) -> String {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let f = t.first else { return "" }
        return f.uppercased() + t.dropFirst() + (t.hasSuffix(".") || t.hasSuffix("!") || t.hasSuffix("?") ? "" : ".")
    }

    /// What the Delete… sheet draws (`previewModel`).
    public struct Preview: Sendable, Equatable {
        public var tile = "", refusal = "", hint = ""
        public var stops: [String] = []
        public var consumers: [Binding] = [], own: [Binding] = [], grants: [Grant] = []
        public var people = "", held = "", wipeAt = "", partitions = ""
        public var notHeld: [String] = [], notBack: [String] = []
        public var warnings: [Warning] = []
        /// The admin's second confirmation's words (nil: not an admin).
        public var wipeNow: [String]?
        /// How many of the lines only a workspace admin may put back after
        /// this person's restore (each line's needsAdmin; NEEDS AN ADMIN, a
        /// warning, names them).
        public var needsAdmin = 0
    }

    static func int(_ v: JSONValue?) -> Int { v?.intValue.map { Int($0) } ?? 0 }

    public static func preview(_ pv: JSONValue?, admin: Bool) -> Preview {
        var m = Preview()
        m.tile = pv?["tile"]?.stringValue ?? ""
        if let r = pv?["refusal"]?.stringValue, !r.isEmpty {
            m.refusal = r
            m.hint = refusalHint(r)
            return m
        }
        let deps = (pv?["deployments"]?.arrayValue ?? []).compactMap(\.stringValue).filter { !$0.isEmpty }
        m.stops = [deps.count > 1 ? "Its backend stops now, with every deployment (\(deps.joined(separator: ", ")))." : "Its backend stops now.",
                   "Its terminal and agent sessions end, and no new one opens on it."]
        let parts = int(pv?["partitions"]), jobs = int(pv?["jobs"]), boxes = int(pv?["sandboxes"]), keys = int(pv?["backupKeys"]), people = int(pv?["people"])
        if parts > 0 { m.stops.append("\(plural(parts, "person’s partition", "people’s partitions")) stop.") }
        if jobs > 0 { m.stops.append("\(plural(jobs, "scheduled agent job")) \(jobs == 1 ? "is" : "are") switched off.") }
        if boxes > 0 { m.stops.append("\(plural(boxes, "tile sandbox", "tile sandboxes")) \(boxes == 1 ? "is" : "are") parked.") }
        m.stops.append("It leaves every screen and listing, for everyone. The path is free at once: a new tile there starts empty.")
        m.held = "Its code, data, vault, history and deployment state\(keys > 0 ? ", " + plural(keys, "backup key") : ""): moved aside, never copied, and restorable in place until the wipe."
        m.warnings = (pv?["warnings"]?.arrayValue ?? []).compactMap(\.stringValue).map(warning).filter { $0.key != "PEOPLE'S DATA" && !$0.text.isEmpty }
        m.partitions = parts > 0 ? "\(plural(parts, "person has", "people have")) data in it. It is held with the tile and never goes into an admin’s recovery archive: each of them can download their own from Your partitions until the wipe." : ""
        m.notBack = ["The terminal and agent sessions that end now."]
        if parts > 0 { m.notBack.append("People’s consents to it: a restore asks again.") }
        m.consumers = (pv?["consumers"]?.arrayValue ?? []).map(binding)
        m.own = (pv?["own"]?.arrayValue ?? []).map(binding)
        m.grants = (pv?["grants"]?.arrayValue ?? []).map(grant)
        m.people = people > 0 ? plural(people, "person or org", "people and orgs") + " have access to it; their entries are held and come back with it." : ""
        m.wipeAt = pv?["wipesAt"]?.stringValue ?? ""
        m.notHeld = (pv?["kept"]?.arrayValue ?? []).compactMap(\.stringValue).filter { !$0.isEmpty }.map(sentence)
        m.wipeNow = admin ? wipeNow(backupKeys: keys, partitions: parts, shred: nil) : nil
        m.needsAdmin = m.consumers.filter(\.needsAdmin).count + m.own.filter(\.needsAdmin).count + m.grants.filter(\.needsAdmin).count
        return m
    }

    /// `wipeNowWords` of a record (its backupKeys and partitions as counts
    /// or lists, its wipe's shred).
    public static func wipeNow(record r: JSONValue?) -> [String] {
        func count(_ v: JSONValue?) -> Int { v?.arrayValue?.count ?? int(v) }
        return wipeNow(backupKeys: count(r?["backupKeys"]), partitions: count(r?["partitions"]), shred: r?["wipe"]?["shred"])
    }

    static func wipeNow(backupKeys keys: Int, partitions people: Int, shred: JSONValue?) -> [String] {
        let why = shred?["why"]?.stringValue ?? ""
        var lines = ["Its encryption keys are destroyed: its encrypted data\(keys > 0 ? " and " + plural(keys, "archived backup") : " and its archived backups") become unreadable.",
                     shred?["viable"]?.boolValue == true ? "Its files are overwritten, then removed." : "Its files are removed\(why.isEmpty ? "" : " (not overwritten: \(why))")."]
        if people > 0 { lines.append("\(plural(people, "person’s", "people’s")) partition data in it goes too.") }
        lines.append("No restore and no recovery archive afterwards. This cannot be undone.")
        return lines
    }

    // MARK: The delete

    /// `typedOK`: the path typed exactly (spaces around it forgiven).
    public static func typedOK(_ tile: String, _ typed: String) -> Bool {
        !tile.isEmpty && typed.trimmingCharacters(in: .whitespacesAndNewlines) == tile
    }

    /// `deleteBody`: the body, or nil while what was typed doesn't say the
    /// path (both times for wipe now).
    public static func body(_ tile: String, typed: String, wipeNow: Bool = false, typedWipe: String = "") -> JSONValue? {
        guard typedOK(tile, typed) else { return nil }
        if !wipeNow { return ["tile": .string(tile), "confirm": .string(tile)] }
        guard typedOK(tile, typedWipe) else { return nil }
        return ["tile": .string(tile), "confirm": .string(tile), "wipe": "now", "confirmWipe": .string(tile)]
    }

    /// `deletedLine`: the notice after a delete, and whether it offers Undo.
    public static func deletedLine(_ ans: JSONValue?, now: Double, tz: TimeZone = .current) -> (text: String, undo: Bool) {
        let tile = ans?["tile"]?.stringValue ?? ""
        if ans?["wipeNow"]?.boolValue == true { return ("\(tile) was deleted; its data is wiped now.", false) }
        let at = ans?["wipesAt"]?.stringValue ?? ""
        let on = date(at, tz: tz), inN = until(at, now: now)
        return ("\(tile) was deleted. Its data is held until \(on)\(inN.isEmpty ? "" : " (\(inN))"), then wiped.", true)
    }

    // MARK: The restore's checklist

    /// One row of the re-apply checklist — every binding and grant the
    /// restorer may re-apply PRESELECTED; an admin's row is told, not
    /// applied: what only an admin puts back, and each entry xbind's offer
    /// says this person may not (`may: false`; of names its kind, its
    /// binding or grant by name, why and needsAdmin xbind's words).
    public struct OfferRow: Sendable, Equatable, Identifiable {
        public enum Kind: String, Sendable { case binding, grant, admin }
        public var key: String, kind: Kind
        public var binding: Binding?
        public var grant: Grant?
        public var text = ""
        public var url = ""
        public var body: JSONValue = .null
        public var checked: Bool
        /// Of an admin row xbind's verdict held back: binding | grant (nil: the record's own admin entry).
        public var of: Kind? = nil
        public var why = "", needsAdmin = false
        public var id: String { key }

        /// The row in words (shell-delete.js `rowWords`).
        public var words: String {
            switch kind {
            case .grant: return "\(grant?.from ?? "") may use \(grant?.target ?? "") (\(grant?.role ?? ""))"
            case .binding: return "\(binding?.consumer ?? "") \(binding?.slot ?? "") → \(binding?.provider ?? "")"
            case .admin: return text
            }
        }
    }

    /// `offerRows`: bindings first (re-applied with add: true), then
    /// grants, then what only an admin puts back.
    public static func offerRows(_ offer: JSONValue?) -> [OfferRow] {
        var rows: [OfferRow] = [], held: [OfferRow] = [], seen = Set<String>()
        for b in offer?["bindings"]?.arrayValue ?? [] {
            let r = refOf(b)
            let comp = b["consumer"]?.stringValue ?? "", slot = b["slot"]?.stringValue ?? ""
            let prov = r.ref.isEmpty ? (b["provider"]?.stringValue ?? "") : r.ref
            var body: [String: JSONValue] = ["component": .string(comp), "slot": .string(slot), "provider": .string(prov), "add": true]
            if !r.host.isEmpty { body["host"] = .string(r.host) }
            if !r.zone.isEmpty { body["zone"] = .string(r.zone) }
            if !r.listen.isEmpty { body["listen"] = .string(r.listen) }
            let key = "b:\(comp)\n\(slot)\n\(prov)\n\(r.route)"
            if seen.contains(key) || comp.isEmpty || slot.isEmpty || prov.isEmpty { continue }
            seen.insert(key)
            let line = binding(b)
            if b["may"]?.boolValue == false {
                held.append(OfferRow(key: "a:" + key, kind: .admin, binding: line, text: heldWords(.binding, binding: line), checked: false,
                                     of: .binding, why: line.why, needsAdmin: line.needsAdmin))
            } else {
                rows.append(OfferRow(key: key, kind: .binding, binding: line, url: Route.bindings, body: .object(body), checked: true))
            }
        }
        for g in offer?["grants"]?.arrayValue ?? [] {
            let f = g["from"]?.stringValue ?? "", t = g["target"]?.stringValue ?? "", role = g["role"]?.stringValue ?? ""
            let key = "g:\(f)\n\(t)\n\(role)"
            if seen.contains(key) || f.isEmpty || t.isEmpty || role.isEmpty { continue }
            seen.insert(key)
            let line = grant(g)
            if g["may"]?.boolValue == false {
                held.append(OfferRow(key: "a:" + key, kind: .admin, grant: line, text: heldWords(.grant, grant: line), checked: false,
                                     of: .grant, why: line.why, needsAdmin: line.needsAdmin))
            } else {
                rows.append(OfferRow(key: key, kind: .grant, grant: line, url: Route.grants,
                                     body: ["from": .string(f), "target": .string(t), "role": .string(role)], checked: true))
            }
        }
        for text in (offer?["admin"]?.arrayValue ?? []).compactMap(\.stringValue) where !text.isEmpty {
            held.append(OfferRow(key: "a:\(text)", kind: .admin, text: text, checked: false))
        }
        return rows + held
    }

    /// `heldWords`: an entry the restorer may not re-apply, in one line.
    public static func heldWords(_ of: OfferRow.Kind, binding b: Binding? = nil, grant g: Grant? = nil) -> String {
        let what = of == .grant ? "\(g?.from ?? "") may use \(g?.target ?? "") (\(g?.role ?? ""))"
            : "\(b?.consumer ?? "") \(b?.slot ?? "") bound to \(b?.provider ?? "")\((b?.route ?? "").isEmpty ? "" : " (\(b!.route))")"
        let needs = of == .grant ? g?.needsAdmin ?? false : b?.needsAdmin ?? false, why = of == .grant ? g?.why ?? "" : b?.why ?? ""
        if needs { return why.isEmpty ? what : "\(what): \(why)" }
        return "\(what): no one can re-apply it as things stand\(why.isEmpty ? "" : " (\(why))")"
    }

    /// One re-apply's outcome.
    public struct Result: Sendable, Equatable { public var key: String, ok: Bool, error: String
        public init(key: String, ok: Bool, error: String = "") { self.key = key; self.ok = ok; self.error = error } }

    /// `reapplySummary`: "2 bindings and 1 grant re-applied", with what couldn't be.
    public static func reapplySummary(_ rows: [OfferRow], _ results: [Result]) -> String {
        let kind = Dictionary(rows.map { ($0.key, $0.kind) }, uniquingKeysWith: { a, _ in a })
        let ok = results.filter(\.ok), bad = results.filter { !$0.ok }
        func n(_ k: OfferRow.Kind) -> Int { ok.filter { kind[$0.key] == k }.count }
        var parts: [String] = []
        if n(.binding) > 0 { parts.append(plural(n(.binding), "binding")) }
        if n(.grant) > 0 { parts.append(plural(n(.grant), "grant")) }
        var s = !parts.isEmpty ? "\(parts.joined(separator: " and ")) re-applied" : !results.isEmpty ? "nothing re-applied" : "nothing to re-apply"
        if !bad.isEmpty { s += "; \(plural(bad.count, "row")) couldn’t be" }
        return s
    }

    /// `restoredLine`: "apps/x is back where it was (disabled, as it was)."
    public static func restoredLine(_ ans: JSONValue?) -> String {
        let lc = ans?["lifecycle"]?.stringValue ?? ""
        return "\(ans?["tile"]?.stringValue ?? "") is back where it was\(!lc.isEmpty && lc != "enabled" ? " (\(lc), as it was)" : "")."
    }

    // MARK: A record

    /// How a Deleted tiles row reads (`recordView`).
    public struct RecordView: Sendable, Equatable {
        public var state = "", word = "", tone = "", detail = "", wipeAt = ""
        public var working = false
        public var restore = false, archive = false, postpone = false, wipe = false
        /// The person's own partition data in it, to download (part: mine).
        public var mine = false
    }

    /// admin: the viewer is a workspace admin (the admin console); false
    /// for /xbin/deleted's person who is none — no postpone or wipe, the
    /// whole archive only where the record says it is theirs.
    public static func record(_ rec: JSONValue?, now: Double, tz: TimeZone = .current, admin: Bool = true) -> RecordView {
        let w = rec?["wipe"]
        let hasWipe = w?.objectValue != nil
        let at = (w?["at"]?.stringValue).flatMap { $0.isEmpty ? nil : $0 } ?? rec?["wipesAt"]?.stringValue ?? ""
        let state = rec?["state"]?.stringValue ?? ""
        let held = state == "deleted"
        var v = RecordView()
        v.wipeAt = at
        switch state {
        case "deleting": (v.state, v.word, v.working, v.detail) = ("deleting", "deleting", true, "the delete is under way")
        case "restoring": (v.state, v.word, v.working, v.detail) = ("restoring", "restoring", true, "a restore is under way")
        case "failed":
            let e = rec?["error"]?.stringValue ?? ""
            (v.state, v.word, v.tone, v.detail) = ("failed", "failed", "danger", e.isEmpty ? "a rollback could not put everything back" : e)
        default:
            let ws = w?["state"]?.stringValue ?? ""
            if !hasWipe { (v.state, v.word, v.detail) = ("held", "held", "held until its wipe") }
            else if ws == "wiping" { (v.state, v.word, v.working, v.detail) = ("wiping", "wiping", true, "its keys are destroyed first, then its files removed") }
            else if ws == "failed" {
                let e = w?["error"]?.stringValue ?? ""
                (v.state, v.word, v.tone, v.detail) = ("wipe-failed", "wipe failed", "danger", e.isEmpty ? "the wipe failed" : e)
            } else if ws == "grace" {
                let since = w?["overdueSince"]?.stringValue ?? ""
                v.state = "grace"; v.word = "waiting 24 hours"; v.tone = "warn"
                v.detail = "its wipe was overdue when xbind started\(since.isEmpty ? "" : " (since \(dateTime(since, tz: tz)))"): it waits 24 hours, until \(dateTime(at, tz: tz))"
            } else { (v.state, v.word, v.detail) = ("scheduled", "scheduled", "its wipe is scheduled") }
        }
        if v.tone.isEmpty, held, !at.isEmpty, soon(at, now: now) { v.tone = "warn" }
        let live = held && v.state != "wiping", ownOnly = rec?["mine"]?.boolValue == true
        let available = rec?["archive"]?["available"]?.boolValue
        v.restore = live && !ownOnly
        v.archive = live && !ownOnly && (admin ? available != false : available == true)
        v.mine = live && rec?["archive"]?["mine"]?.boolValue == true
        v.postpone = live && admin
        v.wipe = live && admin
        if let re = rec?["restoreError"]?.stringValue, !re.isEmpty { v.detail += "; the last restore was refused: \(re)" }
        return v
    }

    // MARK: Postpone

    /// `postponeDays`: 1…30 whole days, else 0.
    public static func postponeDays(_ v: String) -> Int {
        let s = v.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let n = Int(s), (1...30).contains(n) else { return 0 }
        return n
    }

    /// `postponedTo`: the wipe's new time.
    public static func postponedTo(_ at: String, days: Int, now: Double) -> String {
        let from = max(ms(at) ?? 0, now)
        return DelegateTime.rfc3339(Date(timeIntervalSince1970: (from + Double(days) * 864e5) / 1000))
    }
}

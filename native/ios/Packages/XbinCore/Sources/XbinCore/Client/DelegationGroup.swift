import Foundation

/// Several of the workspace agent's requests that wait at once as ONE
/// approval in the app's chrome (D372) — a port of web/agent-group-words.js
/// (its rules over the chat kit's permgroup.js), held to
/// hack/agent-group.test.mjs's cases by DelegationGroupTests:
///   - only a pending tile call whose body is text goes in (a start, a
///     message, a new tile, a web page, an MCP tool, an end and a binary
///     body keep their own sheet); a call asked after the conversation read
///     the web goes in under the sheet's READ_WEB banner, its line marked;
///   - a call whose body is more than a line (or 120 characters) is HELD —
///     unticked, its tick off — until its line is opened and the whole body
///     is on screen; one whose words hold a hidden character starts
///     unticked, warned;
///   - Allow answers exactly the ticked and armed lines with the sheet's own
///     once; Deny what was on screen 600 ms; a late arrival — one that
///     joined once the group had been on screen `armMs`, when its first
///     lines could be answered (the tail of the burst it came with, drawn
///     a frame later, is not) — is marked new and re-arms;
///   - "Always, this exact action" for the same call twice or more, "Always,
///     every change to ‹tile›" for a tile twice or more (through the sheet's
///     second step), each sent as the approval of the first line it covers
///     that was read — through a line that read the web where one does
///     (xbind sweeps such a request only for a decision made on one).
public enum DelegationGroup {
    /// A body this short, on one line, is shown whole on the line itself.
    public static let inlineMax = 120
    /// How long a control that allows something answers nothing after it appears (ms).
    public static let armMs: Double = 600

    /// A request one plain Allow decides as its sheet would.
    public static func groupable(_ r: DelegateRequest) -> Bool {
        r.state == .pending && r.kind == .call && !r.tilePath.isEmpty && !r.bodyBinary && r.preview["body"]?["binary"]?.boolValue != true
    }

    /// Asked in a conversation that read the web or an outside server: the banner, the line's mark.
    public static func readsWeb(_ r: DelegateRequest) -> Bool { r.preview["readWeb"]?.boolValue == true }

    /// The requests one approval holds, oldest first — two or more, else none.
    public static func group(_ requests: [DelegateRequest]) -> [DelegateRequest] {
        let g = requests.filter(groupable)
        return g.count > 1 ? g : []
    }

    /// The call a standing "this exact action" is for.
    static func callKey(_ r: DelegateRequest) -> String {
        "\(r.tilePath)|\(r.method) \(r.target.split(separator: "?", maxSplits: 1, omittingEmptySubsequences: false).first ?? "")"
    }

    /// A request as a line: its tile, its text, whether it shows on the line itself, why it is held ("" none), its warning.
    public struct Line: Sendable, Equatable {
        public var id: String
        public var tilePath: String
        public var tileName: String
        public var what: String
        public var text: String
        public var inline: Bool
        public var hold: String
        public var caution: String
        public var readWeb: Bool
    }

    public static let heldWhy = "open it to read what it sends"
    public static let hiddenWhy = "Its words hold hidden characters: open it and read them before you allow it."

    public static func line(_ r: DelegateRequest, opened: Bool = false) -> Line {
        let t = DelegationWords.tile(r), text = StartWords.boundText(r)
        let inline = text.count <= inlineMax && !text.contains("\n")
        let hidden = DelegationWords.reveal("\(r.summary)\n\(text)").hidden > 0
        return Line(id: r.id, tilePath: r.tilePath, tileName: t.name.isEmpty ? r.tilePath : t.name, what: "\(r.method) \(r.target)",
                    text: text, inline: inline, hold: inline || opened ? "" : heldWhy, caution: hidden ? hiddenWhy : "", readWeb: readsWeb(r))
    }

    /// What the host keeps between draws.
    public struct Memory: Sendable, Equatable {
        public var seen: [String: Double] = [:]
        public var first: Double?
        public var ticks: [String: Bool] = [:]
        /// The lines opened (their whole body on screen).
        public var open: Set<String> = []
        /// When the person's attention last came back.
        public var settledAt: Double = 0
        var allowKey: String?
        var allowAt: Double = 0
        var standing: [String: String] = [:]
        var standingAt: [String: Double] = [:]
        public init() {}
    }

    public struct Row: Sendable, Equatable, Identifiable {
        public var line: Line
        public var ticked: Bool
        public var held: Bool
        public var armed: Bool
        public var late: Bool
        public var id: String { line.id }
    }

    /// "Always, this exact action" (scope call) or "Always, every change to ‹tile›" (scope tile).
    public struct Standing: Sendable, Equatable, Identifiable {
        public var key: String
        public var ids: [String]
        public var via: String
        public var armed: Bool
        public var tileName: String
        public var count: Int { ids.count }
        public var id: String { key }
    }

    public struct View: Sendable, Equatable {
        public var rows: [Row]
        public var allowIds: [String]
        public var allowCount: Int
        public var allowArmed: Bool
        public var denyIds: [String]
        public var unticked: Int
        public var calls: [Standing]
        public var tiles: [Standing]
        public var armsAt: Double?
        public var readWeb: Bool
        public var tileCount: Int
    }

    /// The group as drawn at `now` (a monotonic ms clock).
    public static func view(_ requests: [DelegateRequest], _ st: inout Memory, now: Double, arm: Double = armMs) -> View {
        let lines = group(requests).map { line($0, opened: st.open.contains($0.id)) }
        if st.first == nil { st.first = now }
        let settled = st.settledAt
        var armsAt: Double?
        func due(_ t: Double) { if t > now, armsAt == nil || t < armsAt! { armsAt = t } }
        var rows: [Row] = []
        for l in lines {
            if st.seen[l.id] == nil { st.seen[l.id] = now }
            let from = max(st.seen[l.id]!, settled) + arm
            due(from)
            let held = !l.hold.isEmpty
            rows.append(Row(line: l, ticked: !held && (st.ticks[l.id] ?? l.caution.isEmpty), held: held, armed: now >= from,
                            late: st.seen[l.id]! >= (st.first ?? now) + arm))
        }
        let ticked = rows.filter(\.ticked)
        let key = ticked.map(\.id).joined(separator: ",")
        if key != st.allowKey { st.allowKey = key; st.allowAt = now }
        let allowFrom = max(st.allowAt, settled) + arm
        due(allowFrom)
        let allowArmed = !ticked.isEmpty && now >= allowFrom && ticked.allSatisfy(\.armed)
        // a standing choice goes through a line read (not held) — through one that read the web where one does
        func via(_ rs: [Row]) -> Row? {
            rs.contains { $0.line.readWeb } ? rs.first { $0.line.readWeb && !$0.held } : rs.first { !$0.held }
        }
        func standing(_ k: String, _ rs: [Row]) -> Standing? {
            guard rs.count >= 2, let v = via(rs) else { return nil }
            let ids = rs.map(\.id), joined = ids.joined(separator: ",")
            if st.standing[k] != joined { st.standing[k] = joined; st.standingAt[k] = now }
            let from = max(st.standingAt[k] ?? now, settled) + arm
            due(from)
            return Standing(key: k, ids: ids, via: v.id, armed: now >= from && rs.allSatisfy(\.armed), tileName: v.line.tileName)
        }
        var callOrder: [String] = [], byCall: [String: [Row]] = [:], tileOrder: [String] = [], byTile: [String: [Row]] = [:]
        let reqs = Dictionary(group(requests).map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        for r in rows {
            let ck = "call:" + callKey(reqs[r.id]!)
            if byCall[ck] == nil { callOrder.append(ck) }
            byCall[ck, default: []].append(r)
            let tk = "tile:" + r.line.tilePath
            if byTile[tk] == nil { tileOrder.append(tk) }
            byTile[tk, default: []].append(r)
        }
        let calls = callOrder.compactMap { standing($0, byCall[$0]!) }
        let tiles = tileOrder.compactMap { standing($0, byTile[$0]!) }
        let armed = rows.filter(\.armed)
        return View(rows: rows, allowIds: allowArmed ? ticked.map(\.id) : [], allowCount: ticked.count, allowArmed: allowArmed,
                    denyIds: armed.map(\.id), unticked: rows.count - ticked.count, calls: calls, tiles: tiles, armsAt: armsAt,
                    readWeb: lines.contains { $0.readWeb }, tileCount: tileOrder.count)
    }

    /// What Allow sends for a line: the sheet's own once, all of its text seen.
    public static func onceBody(_ r: DelegateRequest) -> JSONValue {
        StartWords.sheetBody(r, pick: nil, onScreen: StartWords.boundText(r), base: DelegationWords.approveBody(r, choice: .once))
    }

    /// A standing choice, sent as the sheet sends it for that line.
    public static func standingBody(_ r: DelegateRequest, _ scope: GrantChoice.ID, duration: String = "") -> JSONValue {
        let d = duration.isEmpty ? AgentChoices.duration(for: scope) : duration
        return StartWords.sheetBody(r, pick: nil, onScreen: StartWords.boundText(r), base: DelegationWords.approveBody(r, choice: scope, duration: d))
    }

    /// The group's words (agent-group-words.js GROUP).
    public enum Words {
        public static func heading(_ n: Int, tiles: Int) -> String { "Your agent asks for \(n) changes" + (tiles > 1 ? " in \(tiles) tiles" : "") }
        public static func allow(_ n: Int) -> String { n > 0 ? "Allow \(n)" : "Tick one to allow" }
        public static func deny(_ n: Int, all: Bool) -> String { all || n == 0 ? "Deny all" : "Deny \(n)" }
        public static func unticked(_ n: Int) -> String {
            "\(n == 1 ? "One request" : "\(n) requests") not ticked \(n == 1 ? "stays" : "stay") waiting: \(n == 1 ? "it is" : "they are") not allowed or denied."
        }
        public static let held = "Open it to read what it sends — then it can be allowed"
        public static func call(_ n: Int) -> String { "Always, this exact action (\(n))" }
        public static func tile(_ name: String, _ n: Int) -> String { "Always, every change to \(name) (\(n))" }
        public static let late = "new"
        public static func alsoAllows(_ others: Int) -> String {
            "It also allows the \(others) other \(others == 1 ? "request" : "requests") for this tile waiting here."
        }
    }
}

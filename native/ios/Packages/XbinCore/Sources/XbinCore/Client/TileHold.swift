import Foundation

// A tile held while a coding agent works on it (D344; docs/protocol/runtime.md
// §Build now and the turn hold; the web's web/frame-hold.js): from the
// moment an agent session on the tile takes a prompt until its turn ends,
// it stops to ask its person, or it ends, the tile's saves — the agent's
// and a person's — neither reload its frames nor rebuild its backend; xbind
// remembers them and builds once when the last working session stops. The
// app says so where it shows a tile's state next to its agent: "Reload
// held" with the number of changed files, and Reload now (`POST
// /api/xbin/tile-build?tile=`), one tap. Read with `GET
// /api/xbin/tile-build?tile=` (nothing shown on a 403 or 404: an xbind
// before D344, or a viewer who may not build the tile), followed by the
// `hold` event on /ws/events. The admin's switch is `agentTurnHold` in
// `/workspace-settings` ("Builds while an agent works").

/// A tile's hold, as `GET /tile-build` answers it and the `hold` event says it.
public struct TileHold: Sendable, Equatable {
    /// A coding agent session works on the tile.
    public var held: Bool
    /// Files saved and not built since.
    public var changed: Int
    /// The agent sessions working on it.
    public var sessions: Int
    /// A build now runs.
    public var building: Bool
    /// The workspace's setting (`agentTurnHold`); an event doesn't say it (nil).
    public var enabled: Bool?

    public init(held: Bool = false, changed: Int = 0, sessions: Int = 0, building: Bool = false, enabled: Bool? = nil) {
        self.held = held
        self.changed = changed
        self.sessions = sessions
        self.building = building
        self.enabled = enabled
    }

    /// The answer of `GET /tile-build`, or a `hold` event's `data`.
    public init(json: JSONValue?) {
        held = json?["held"]?.boolValue == true
        changed = max(0, Int(json?["changed"]?.intValue ?? 0))
        sessions = max(0, Int(json?["sessions"]?.intValue ?? 0))
        building = json?["building"]?.boolValue == true
        enabled = json?["enabled"]?.boolValue
    }

    /// An event's facts over what was read (the setting stays as read).
    public func updated(by e: TileHold) -> TileHold {
        var n = e
        n.enabled = e.enabled ?? enabled
        return n
    }

    /// The chip shows: the tile is held and files wait, or a build now
    /// runs (`busy`: this app's own Reload now on its way).
    public func shown(busy: Bool = false) -> Bool { held && (changed > 0 || building || busy) }

    /// `GET`/`POST /api/xbin/tile-build?tile=<tile>`.
    public static func path(_ tile: String) -> String { "/api/xbin/tile-build?tile=" + URLComponent.encode(tile) }
}

/// What `POST /tile-build` answered: the build's result (200 whether it
/// built or not).
public struct TileBuildResult: Sendable, Equatable {
    public var ok: Bool
    /// false: the tile has no backend — the frames reloaded, nothing built.
    public var backend: Bool
    /// Where it failed: "build" | "start" ("" it didn't).
    public var phase: String
    /// The compiler's output, or why the backend didn't start.
    public var error: String
    /// The generation serving now (after a failure, the one that keeps serving).
    public var gen: Int?
    /// The new generation's first lines.
    public var log: String
    public var durationMs: Int

    public init(json: JSONValue?) {
        ok = json?["ok"]?.boolValue == true
        backend = json?["backend"]?.boolValue ?? false
        phase = json?["phase"]?.stringValue ?? ""
        error = json?["error"]?.stringValue ?? ""
        gen = json?["gen"]?.intValue.map { Int($0) }
        log = json?["log"]?.stringValue ?? ""
        durationMs = Int(json?["durationMs"]?.intValue ?? 0)
    }

    /// What a failed build says on the chip ("" it built): the phase and
    /// the first line of the error (the web's frame-hold.js).
    public var failure: String {
        guard !ok else { return "" }
        let first = TileHoldWords.firstLine(error)
        return phase == "start" ? "It built, and the backend didn't start: \(first)" : "The build failed: \(first)"
    }
}

/// The hold's words — the web's frame-hold.js and harness-admin.js; none has "·".
public enum TileHoldWords {
    public static let label = "Reload held"
    public static let reloadNow = "Reload now"
    public static let reloading = "Reloading"
    public static let unreachable = "xbind could not be reached. Check the connection and try again."

    /// "1 file", "3 files".
    public static func files(_ n: Int) -> String { n == 1 ? "1 file" : "\(n) files" }

    /// What the chip says in full (its accessibility hint, the web's tooltip).
    public static func explanation(_ h: TileHold) -> String {
        let who = h.sessions > 1 ? "\(h.sessions) coding agents work" : "a coding agent works"
        return "\(who.prefix(1).uppercased() + who.dropFirst()) on this tile: saves wait for the end of the turn to reload and rebuild it (\(files(h.changed)) changed). Reload now builds and reloads it at once."
    }

    /// A refusal of `POST /tile-build`: xbind's words, else the status.
    public static func refused(status: Int, error: String) -> String {
        error.isEmpty ? "Reload now didn't work (\(status))." : error
    }

    /// The first line of an error, at most 200 characters.
    public static func firstLine(_ s: String) -> String {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        let line = t.split(separator: "\n", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? ""
        return String(line.prefix(200))
    }

    /// The admin's setting (`agentTurnHold`, the web's harness-admin.js row).
    public enum Setting {
        public static let name = "Builds while an agent works"
        public static let about = "Hold: while a coding agent works on a tile, its saves and people's wait for the end of its turn, and the tile then reloads and rebuilds once; the tile window offers Reload now. Off: every save reloads and rebuilds at once."
        public static let toggle = "Hold until the turn ends"
        /// The section it sits in, in the app's Settings → Coding agents (admins only).
        public static let section = "This workspace"
        /// `PUT /workspace-settings`.
        public static func patch(_ on: Bool) -> JSONValue { .object(["agentTurnHold": .bool(on)]) }
        /// The switch's state in `GET /workspace-settings`; nil: an xbind before D344 (no row).
        public static func value(_ settings: JSONValue?) -> Bool? { settings?["agentTurnHold"]?.boolValue }
    }
}

import Foundation

/// What Home needs, kept on the device per workspace and person (D348's
/// "paint from cache"): the last answers of `whoami`, `/components`,
/// `/screens`, the `layout` pref, the old `mobile-screens` pref and the
/// tile report, with the time they were taken. The app paints Home and
/// the last screen from it at launch — no spinner, no web page first for a
/// restored native tile — and refreshes underneath with one quiet
/// "Refreshing" mark. Kept in Application Support, out of backups, with the
/// workspace list's protection class; removed at sign-out and when the
/// workspace is removed. Nothing secret is in it (no token, no session).
public struct HomeSnapshot: Sendable, Equatable {
    public static let version: Int64 = 1
    /// A snapshot bigger than this isn't kept (a workspace with thousands of
    /// tiles paints from the network, as before).
    public static let maxBytes = 8 << 20

    /// The person it was taken for (whoami's id): a snapshot of another
    /// person's Home is never painted.
    public var user: String
    public var takenAt: Date
    public var whoami: JSONValue?
    public var components: JSONValue?
    public var screens: JSONValue?
    public var layout: JSONValue?
    public var legacy: JSONValue?
    public var report: JSONValue?

    public init(user: String, takenAt: Date, whoami: JSONValue? = nil, components: JSONValue? = nil, screens: JSONValue? = nil,
                layout: JSONValue? = nil, legacy: JSONValue? = nil, report: JSONValue? = nil) {
        self.user = user
        self.takenAt = takenAt
        self.whoami = whoami
        self.components = components
        self.screens = screens
        self.layout = layout
        self.legacy = legacy
        self.report = report
    }

    /// The file's bytes; nil when too big to keep.
    public func encoded() -> Data? {
        var o: [String: JSONValue] = ["v": .int(Self.version), "user": .string(user),
                                      "at": .int(Int64((takenAt.timeIntervalSince1970 * 1000).rounded()))]
        for (k, v) in [("whoami", whoami), ("components", components), ("screens", screens), ("layout", layout),
                       ("legacy", legacy), ("report", report)] {
            if let v { o[k] = v }
        }
        let d = JSONValue.object(o).jsonData
        return d.count <= Self.maxBytes ? d : nil
    }

    /// A snapshot read back — nil when it isn't one, is of another version,
    /// or was taken for someone else than `user` (when given).
    public init?(data: Data, user expected: String? = nil) {
        guard data.count <= Self.maxBytes, let j = try? JSONValue(parsing: data), j["v"]?.intValue == Self.version,
              let u = j["user"]?.stringValue, !u.isEmpty else { return nil }
        if let expected, expected != u { return nil }
        self.init(user: u, takenAt: Date(timeIntervalSince1970: (j["at"]?.doubleValue ?? 0) / 1000),
                  whoami: j["whoami"], components: j["components"], screens: j["screens"], layout: j["layout"],
                  legacy: j["legacy"], report: j["report"])
    }

    /// The file's name for `user` in its workspace's directory: their id,
    /// made safe for a file name.
    public static func fileName(user: String) -> String {
        let safe = user.unicodeScalars.map { c -> String in
            switch c {
            case "a"..."z", "A"..."Z", "0"..."9", "-", "_", ".": return String(c)
            default: return "%" + String(c.value, radix: 16)
            }
        }.joined()
        return "home-" + (safe.isEmpty ? "_" : String(safe.prefix(120))) + ".json"
    }
}

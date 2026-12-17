import Foundation

// xbin's informational lines in an agent session (docs/protocol/agents.md
// → `notice`, `info: true`): the person hides one by its words, in every
// later session too, on every device — their `dismissed` pref, kind
// `notices` (GET|PUT /api/xbin/prefs/dismissed, the shell's bucket, read-
// modify-write keeping every other kind and unknown key). The rules are the
// web's (web/bx-dismiss.js: noticeKey, NOTICES, dismissNotice,
// boundNotices, noticeStale; web/agent-fold.js noticeOffer), held to it by
// native/tools/app-words.mjs's vectors (dismiss-words.json).

public enum NoticeDismiss {
    public static let path = "/api/xbin/prefs/dismissed"
    public static let kinds = ["grants", "bindings", "alerts", "limits", "notices"]
    /// The bound (bx-dismiss.js `NOTICES`): the newest 100, none older than
    /// 180 days, a dismissal still applied renewed once 30 days old.
    public static let max = 100, days = 180, renew = 30

    /// The × (web/agent-notices.js `NOTICE_WORDS`).
    public static let label = "Don't show this again"
    public static let title = "Don't show this again: hide this line here and in every session that says the same, on all your devices (Settings, Notifications brings it back)"

    /// `noticeKey`: the line's words, white space runs as one space, trimmed.
    public static func key(_ text: String) -> String {
        var out = "", space = false
        for c in text.unicodeScalars {
            if isSpace(c) { space = true; continue }
            if space, !out.isEmpty { out.append(" ") }
            space = false
            out.unicodeScalars.append(c)
        }
        return out
    }

    /// JavaScript's `\s`.
    static func isSpace(_ c: Unicode.Scalar) -> Bool {
        switch c.value {
        case 0x09...0x0D, 0x20, 0xA0, 0x1680, 0x2000...0x200A, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF: return true
        default: return false
        }
    }

    /// `noticeOffer`: the key a line may be hidden by, or nil (no ×) — only a
    /// line xbind marked information alone, with words.
    public static func offer(text: String, info: Bool) -> String? {
        guard info else { return nil }
        let k = key(text)
        return k.isEmpty ? nil : k
    }

    /// `normDismissed`: every known kind an object of string dates (anything
    /// else dropped), every other top-level key kept as it was.
    public static func normalize(_ v: JSONValue?) -> [String: JSONValue] {
        var out = v?.objectValue ?? [:]
        for k in kinds {
            var m: [String: JSONValue] = [:]
            for (key, at) in v?[k]?.objectValue ?? [:] where !key.isEmpty { if case .string = at { m[key] = at } }
            out[k] = .object(m)
        }
        return out
    }

    public static func isDismissed(_ d: JSONValue?, _ key: String) -> Bool { d?["notices"]?[key] != nil }

    /// `dismissNotice(d, key, at)` then `boundNotices`.
    public static func dismiss(_ d: JSONValue?, key: String, at now: Date) -> JSONValue {
        var n = normalize(d)
        var m = n["notices"]?.objectValue ?? [:]
        m[key] = .string(DelegateTime.rfc3339(now))
        n["notices"] = .object(m)
        return bound(.object(n), now: now)
    }

    /// `boundNotices`: none older than `days`, then the newest `max` (one
    /// whose date can't be read goes).
    public static func bound(_ d: JSONValue, now: Date) -> JSONValue {
        var n = normalize(d)
        let floor = now.timeIntervalSince1970 * 1000 - Double(days) * 864e5
        let kept = (n["notices"]?.objectValue ?? [:]).compactMap { k, v -> (String, JSONValue, Double)? in
            guard let s = v.stringValue, let t = DelegateTime.date(.string(s)) else { return nil }
            let ms = t.timeIntervalSince1970 * 1000
            return ms >= floor ? (k, v, ms) : nil
        }.sorted { $0.2 > $1.2 }.prefix(max)
        n["notices"] = .object(Dictionary(uniqueKeysWithValues: kept.map { ($0.0, $0.1) }))
        return .object(n)
    }

    /// `noticeStale`: the dismissal is due for renewal (30 days old, or of a
    /// date that can't be read).
    public static func stale(_ d: JSONValue?, key: String, now: Date) -> Bool {
        guard let s = d?["notices"]?[key]?.stringValue, let t = DelegateTime.date(.string(s)) else { return true }
        return !(now.timeIntervalSince(t) * 1000 < Double(renew) * 864e5)
    }

    /// The write after a change (`updateDismissed`): DELETE when nothing at
    /// all is left, else PUT of the whole value.
    public static func write(_ next: JSONValue) -> APIRequest {
        let o = next.objectValue ?? [:]
        let empty = o.count == kinds.count && kinds.allSatisfy { (o[$0]?.objectValue ?? [:]).isEmpty }
        return empty ? APIRequest("DELETE", path) : .json("PUT", path, next)
    }
}

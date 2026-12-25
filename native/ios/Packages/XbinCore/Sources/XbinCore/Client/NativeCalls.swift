import Foundation

// What the app does when a tile's code asks (D421, D422; native/spec/tree.md
// §5): the arguments of each call, read and bounded here before anything is
// shown — the runtime checks them too (web/xb/calls.js `checkCall`: the same
// answers, action-vectors.json `calls`), but a tile's code can post what it
// likes to the app, so what reaches a screen passed THIS check.

/// One of a tile's calls, checked.
public enum NativeTileCall: Sendable, Equatable {
    /// A bar at the foot of the screen for a moment: answers `action`,
    /// `gone` or `replaced`.
    case toast(NativeToast)
    /// The system's "Undo <label>", until it is taken back.
    case undo(id: String, label: String)
    case dropUndo(id: String)
    case haptic(NativeHaptic)
    /// The system's sheet of actions: answers an option's id, or null.
    case choose(NativeChoice)
    /// The system's viewer over the tile's own files, at `index`.
    case preview(files: [NativeFile], index: Int)
    /// The person's contacts: answers `[{name, value}]` of who was picked.
    case contact(NativeContactKind, multiple: Bool)
    /// The camera, for one code: answers `{text, format}`, or null.
    case scan
    /// The system's calendar sheet: answers `saved` or `cancelled`.
    case addEvent(NativeEvent)

    /// The calls, each a wire feature of its own (tree.md §8).
    public static let names = ["toast", "undo", "haptic", "choose", "preview", "contact", "scan", "addEvent"]
    public static let optionsMax = 12
    public static let filesMax = 100
    /// How many undos a tile may have waiting; a new one past it drops the oldest.
    public static let undoMax = 20

    /// Whether it opens a screen: only for the tile in front, one at a time.
    public var showsScreen: Bool {
        switch self {
        case .choose, .preview, .contact, .scan, .addEvent: return true
        case .toast, .undo, .dropUndo, .haptic: return false
        }
    }

    /// The call `what` with `args`, for `tile` (`known`: the workspace's tile
    /// paths, for nested tiles) — or why not.
    public static func check(_ what: String, _ args: JSONValue, tile: String, known: [String] = [],
                             calendar: Calendar = .current) -> Result<NativeTileCall, NativeActionError> {
        switch what {
        case "toast": return NativeToast.check(args).map { .toast($0) }
        case "undo":
            guard let id = args["id"]?.stringValue, (1...64).contains(id.utf16.count) else { return .failure("no id") }
            if args["drop"] == true { return .success(.dropUndo(id: id)) }
            let label = NativeWords.line(args["label"], 60)
            return label.isEmpty ? .failure("no label") : .success(.undo(id: id, label: label))
        case "haptic":
            guard let kind = args["kind"]?.stringValue.flatMap(NativeHaptic.init(rawValue:)) else {
                return .failure("no such kind (\(NativeHaptic.allCases.map(\.rawValue).joined(separator: ", ")))")
            }
            return .success(.haptic(kind))
        case "choose": return NativeChoice.check(args).map { .choose($0) }
        case "preview": return NativeFile.check(args, tile: tile, known: known).map { .preview(files: $0.0, index: $0.1) }
        case "contact":
            return .success(.contact(args["kind"] == "tel" ? .tel : .email, multiple: args["multiple"] == true))
        case "scan": return .success(.scan)
        case "addEvent": return NativeEvent.check(args, calendar: calendar).map { .addEvent($0) }
        default: return .failure("no such call")
        }
    }

    /// The call's arguments as the vectors write them.
    public var json: JSONValue {
        switch self {
        case .toast(let t): return t.json
        case .undo(let id, let label): return ["id": .string(id), "label": .string(label)]
        case .dropUndo(let id): return ["id": .string(id), "drop": true]
        case .haptic(let k): return ["kind": .string(k.rawValue)]
        case .choose(let c): return c.json
        case .preview(let files, let index): return ["files": .array(files.map(\.json)), "index": .int(Int64(index))]
        case .contact(let kind, let multiple): return ["kind": .string(kind.rawValue), "multiple": .bool(multiple)]
        case .scan: return [:]
        case .addEvent(let e): return e.json
        }
    }
}

public enum NativeHaptic: String, Sendable, CaseIterable { case success, warning, error, light, medium, heavy, selection }
public enum NativeContactKind: String, Sendable { case email, tel }

/// A tile's words where the app draws them: bounded, and never able to break
/// a line the app means as one, or to turn it around.
public enum NativeWords {
    /// One line of at most `max` code points: control characters, line breaks
    /// and direction overrides become a space.
    public static func line(_ v: JSONValue?, _ max: Int) -> String {
        guard let s = plain(v) else { return "" }
        var out = String.UnicodeScalarView()
        for u in s.unicodeScalars {
            let c: Unicode.Scalar = NativeLink.turnsOrBreaks(u) ? " " : u
            if c == " ", out.last == " " { continue }
            out.append(c)
        }
        return cut(trim(String(out)), max)
    }

    /// Words that may have line breaks.
    public static func text(_ v: JSONValue?, _ max: Int) -> String {
        guard case .string(let s)? = v else { return "" }
        var out = String.UnicodeScalarView()
        var ran = false, cr = false
        for u in s.unicodeScalars {
            defer { cr = u == "\r" }
            if u == "\r" || u == "\n" {
                if u == "\r" || !cr { out.append("\n") }
                ran = false
            } else if NativeLink.isControl(u) {
                if !ran { out.append(" ") }
                ran = true
            } else {
                out.append(u)
                ran = false
            }
        }
        return cut(trim(String(out)), max)
    }

    private static func plain(_ v: JSONValue?) -> String? {
        switch v {
        case .string(let s)?: return s
        case .int?, .double?: return v?.jsonString
        default: return nil
        }
    }

    /// What JavaScript's `trim` takes off (Foundation's set takes more: a zero-width space).
    private static func blank(_ u: Unicode.Scalar) -> Bool {
        (0x09...0x0D).contains(u.value) || u.value == 0xFEFF || u.value == 0x2028 || u.value == 0x2029 || u.properties.generalCategory == .spaceSeparator
    }

    private static func trim(_ s: String) -> String {
        var t = Substring(s).unicodeScalars
        while let f = t.first, blank(f) { t.removeFirst() }
        while let l = t.last, blank(l) { t.removeLast() }
        return String(t)
    }

    private static func cut(_ s: String, _ max: Int) -> String {
        guard s.unicodeScalars.count > max else { return s }
        var t = s.unicodeScalars.prefix(max - 1)
        while let l = t.last, blank(l) { t.removeLast() }
        return String(t) + "…"
    }
}

/// A toast: a bar above what the screen keeps at its foot.
public struct NativeToast: Sendable, Equatable {
    public var text: String
    /// Its button's words; nil: no button.
    public var action: String?
    /// The undo its button (and a shake) runs.
    public var undo: String?
    public var icon: String?
    /// `muted`, `accent`, `ok`, `warn`, `danger`.
    public var tone: String?
    public var seconds: Double?

    static func check(_ a: JSONValue) -> Result<NativeToast, NativeActionError> {
        let text = NativeWords.line(a["text"], 200)
        if text.isEmpty { return .failure("no text") }
        var t = NativeToast(text: text)
        if case .string(let id)? = a["undo"], (1...64).contains(id.utf16.count) { t.undo = id }
        let action = NativeWords.line(a["action"], 30)
        t.action = !action.isEmpty ? action : t.undo != nil ? "Undo" : nil
        let icon = NativeWords.line(a["icon"], 40)
        if !icon.isEmpty { t.icon = icon }
        if let tone = a["tone"]?.stringValue, ["muted", "accent", "ok", "warn", "danger"].contains(tone) { t.tone = tone }
        if let s = a["seconds"]?.doubleValue, s.isFinite { t.seconds = min(30, max(2, s)) }
        return .success(t)
    }

    public init(text: String, action: String? = nil, undo: String? = nil, icon: String? = nil, tone: String? = nil, seconds: Double? = nil) {
        self.text = text
        self.action = action
        self.undo = undo
        self.icon = icon
        self.tone = tone
        self.seconds = seconds
    }

    /// How long it stays: 4 s, 8 with a button, or what the tile said; with
    /// VoiceOver running three times that and 12 s at least — it is read out
    /// first, and its button found after.
    public func stays(voiceOver: Bool) -> Double {
        let s = seconds ?? (action == nil ? 4 : 8)
        return voiceOver ? max(12, s * 3) : s
    }

    /// What VoiceOver says as it comes.
    public var announcement: String { action.map { "\(text). \($0) available." } ?? text }

    /// The icon it draws: the tile's, else its tone's own — a colour alone
    /// says nothing.
    public var glyph: String? {
        if let icon { return icon }
        switch tone {
        case "ok": return "check-circle"
        case "warn": return "warning"
        case "danger": return "error"
        default: return nil
        }
    }

    var json: JSONValue {
        var o: [String: JSONValue] = ["text": .string(text)]
        for (k, v) in [("action", action), ("undo", undo), ("icon", icon), ("tone", tone)] { if let v { o[k] = .string(v) } }
        if let seconds { o["seconds"] = Int64(exactly: seconds).map(JSONValue.int) ?? .double(seconds) }
        return .object(o)
    }
}

/// A choice among up to twelve options.
public struct NativeChoice: Sendable, Equatable {
    public struct Option: Sendable, Equatable {
        public var id: String
        public var label: String
        /// A curated icon name; the system's sheet draws none today.
        public var icon: String?
        public var destructive = false
        public var disabled = false
    }

    public var title: String?
    public var message: String?
    public var options: [Option]
    /// The words of the way out.
    public var cancel: String

    static func check(_ a: JSONValue) -> Result<NativeChoice, NativeActionError> {
        guard let list = a["options"]?.arrayValue, !list.isEmpty else { return .failure("no options") }
        if list.count > NativeTileCall.optionsMax { return .failure("at most \(NativeTileCall.optionsMax) options (got \(list.count))") }
        var seen: Set<String> = []
        var options: [Option] = []
        for o in list {
            guard case .object = o, case .string(let id)? = o["id"], (1...200).contains(id.utf16.count) else {
                return .failure("an option is {id, label, icon, role, disabled}, its id a string")
            }
            guard seen.insert(id).inserted else { return .failure("two options with one id") }
            let label = NativeWords.line(o["label"], 80)
            if label.isEmpty { return .failure("an option has no label") }
            let icon = NativeWords.line(o["icon"], 40)
            options.append(Option(id: id, label: label, icon: icon.isEmpty ? nil : icon, destructive: o["role"] == "destructive", disabled: o["disabled"] == true))
        }
        let title = NativeWords.line(a["title"], 120), message = NativeWords.text(a["message"], 600), cancel = NativeWords.line(a["cancel"], 30)
        return .success(NativeChoice(title: title.isEmpty ? nil : title, message: message.isEmpty ? nil : message, options: options,
                                     cancel: cancel.isEmpty ? "Cancel" : cancel))
    }

    var json: JSONValue {
        var o: [String: JSONValue] = ["cancel": .string(cancel)]
        if let title { o["title"] = .string(title) }
        if let message { o["message"] = .string(message) }
        o["options"] = .array(options.map { x in
            var p: [String: JSONValue] = ["id": .string(x.id), "label": .string(x.label)]
            if let i = x.icon { p["icon"] = .string(i) }
            if x.destructive { p["role"] = "destructive" }
            if x.disabled { p["disabled"] = true }
            return .object(p)
        })
        return .object(o)
    }
}

/// A file of the tile's own for the system's viewer.
public struct NativeFile: Sendable, Equatable {
    /// Its path, resolved (``TileResource/assetPath(_:tile:known:)``).
    public var src: String
    public var name: String?
    public var mime: String?

    /// The name the viewer shows: the tile's, else the path's own.
    public var shownName: String { name.map { TileResource.fileName($0, fallback: "file") } ?? TileResource.shareName(src) }

    static func check(_ a: JSONValue, tile: String, known: [String]) -> Result<([NativeFile], Int), NativeActionError> {
        let list: [JSONValue]
        switch a["files"] {
        case .array(let l)?: list = l
        case nil, .null?: list = []
        case let one?: list = [one]
        }
        if list.isEmpty { return .failure("no files") }
        if list.count > NativeTileCall.filesMax { return .failure("at most \(NativeTileCall.filesMax) files (got \(list.count))") }
        var files: [NativeFile] = []
        for f in list {
            let raw = f.stringValue ?? f["src"]?.stringValue
            guard let raw, !raw.isEmpty else { return .failure("a file is a path of the tile, or {src, name, mime}") }
            guard let path = TileResource.assetPath(raw, tile: tile, known: known) else {
                return .failure("\"\(NativeWords.line(.string(raw), 80))\" is not a file of this tile")
            }
            var x = NativeFile(src: path)
            let name = NativeWords.line(f["name"], 200)
            if !name.isEmpty { x.name = name }
            if let m = f["mime"]?.stringValue, isMime(m) { x.mime = m.lowercased() }
            files.append(x)
        }
        let i = a["index"]?.intValue.flatMap { Int(exactly: $0) } ?? 0
        return .success((files, i > 0 && i < files.count ? i : 0))
    }

    private static func isMime(_ s: String) -> Bool {
        let parts = s.split(separator: "/", omittingEmptySubsequences: false)
        return parts.count == 2 && parts.allSatisfy { p in
            !p.isEmpty && p.utf8.allSatisfy { ($0 | 0x20) >= 0x61 && ($0 | 0x20) <= 0x7A || (0x30...0x39).contains($0) || "_.+-".utf8.contains($0) }
        }
    }

    var json: JSONValue {
        var o: [String: JSONValue] = ["src": .string(src)]
        if let name { o["name"] = .string(name) }
        if let mime { o["mime"] = .string(mime) }
        return .object(o)
    }
}

/// A calendar entry for the system's own sheet: the person sees every field
/// and saves it, or doesn't; the tile never reads a calendar.
public struct NativeEvent: Sendable, Equatable {
    /// A moment (ms since the epoch), or a day by itself (`2026-12-25`).
    public enum Moment: Sendable, Equatable {
        case at(Int64)
        case day(String)
    }

    public var title: String
    public var start: Moment
    public var end: Moment
    public var allDay: Bool
    public var location: String?
    public var notes: String?
    public var url: String?

    static func check(_ a: JSONValue, calendar: Calendar) -> Result<NativeEvent, NativeActionError> {
        let title = NativeWords.line(a["title"], 200)
        if title.isEmpty { return .failure("no title") }
        guard var start = moment(a["start"]) else { return .failure("start is milliseconds since the epoch, or a day (2026-12-25)") }
        var end: Moment?
        if let e = a["end"], e != .null {
            guard let m = moment(e) else { return .failure("end is milliseconds since the epoch, or a day (2026-12-25)") }
            end = m
        }
        var allDay = a["allDay"] == true
        if case .day = start { allDay = true }
        let last: Moment
        if allDay {
            start = .day(day(start, calendar))
            last = end.map { .day(day($0, calendar)) } ?? start
        } else if case .at(let ms) = start {
            last = end ?? .at(ms + 3_600_000)
            if case .day = last { return .failure("end is a day, start a time") }
        } else {
            last = start
        }
        switch (start, last) {
        case (.at(let a), .at(let b)) where b < a: return .failure("it ends before it starts")
        case (.day(let a), .day(let b)) where b < a: return .failure("it ends before it starts")
        default: break
        }
        var e = NativeEvent(title: title, start: start, end: last, allDay: allDay)
        let location = NativeWords.line(a["location"], 300), notes = NativeWords.text(a["notes"], 8000)
        if !location.isEmpty { e.location = location }
        if !notes.isEmpty { e.notes = notes }
        if let u = a["url"], u != .null, u != "" {
            guard let s = u.stringValue, case .success(let l) = NativeLink.checkOpen(s), l.scheme == .https || l.scheme == .http else {
                return .failure("url: https or http only")
            }
            e.url = l.url
        }
        return .success(e)
    }

    /// When it starts and ends, on the phone's calendar: an all-day entry
    /// from its first day's midnight to its last day's.
    public func dates(_ calendar: Calendar = .current) -> (Date, Date) { (Self.date(start, calendar), Self.date(end, calendar)) }

    static func date(_ m: Moment, _ calendar: Calendar) -> Date {
        switch m {
        case .at(let ms): return Date(timeIntervalSince1970: Double(ms) / 1000)
        case .day(let d):
            let p = d.split(separator: "-").compactMap { Int($0) }
            var c = Calendar(identifier: .gregorian)
            c.timeZone = calendar.timeZone
            return p.count == 3 ? c.date(from: DateComponents(year: p[0], month: p[1], day: p[2])) ?? Date() : Date()
        }
    }

    private static func day(_ m: Moment, _ calendar: Calendar) -> String {
        guard case .at = m else { if case .day(let d) = m { return d } else { return "" } }
        var c = Calendar(identifier: .gregorian)
        c.timeZone = calendar.timeZone
        let p = c.dateComponents([.year, .month, .day], from: date(m, calendar))
        return NativeEvent.pad(p.year ?? 0, 4) + "-" + NativeEvent.pad(p.month ?? 0, 2) + "-" + NativeEvent.pad(p.day ?? 0, 2)
    }

    private static func pad(_ n: Int, _ width: Int) -> String {
        let s = String(n)
        return String(repeating: "0", count: max(0, width - s.count)) + s
    }

    /// From 1900 to 2200: what a calendar holds, and no overflow anywhere.
    private static let range = -2_208_988_800_000.0...7_258_118_400_000.0

    private static func moment(_ v: JSONValue?) -> Moment? {
        switch v {
        case .string(let s)?: return isDay(s) ? .day(s) : nil
        case .int?, .double?:
            guard let ms = v?.doubleValue, ms.isFinite, range.contains(ms) else { return nil }
            return .at(Int64((ms + 0.5).rounded(.down)))
        default: return nil
        }
    }

    private static func isDay(_ s: String) -> Bool {
        let b = Array(s.utf8)
        guard b.count == 10, b[4] == 0x2D, b[7] == 0x2D, b.enumerated().allSatisfy({ $0.offset == 4 || $0.offset == 7 || (0x30...0x39).contains($0.element) }),
              let y = Int(s.prefix(4)), let m = Int(s.dropFirst(5).prefix(2)), let d = Int(s.suffix(2)) else { return false }
        let leap = y % 4 == 0 && (y % 100 != 0 || y % 400 == 0)
        let days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31]
        return (1900...2199).contains(y) && (1...12).contains(m) && (1...days[m - 1]).contains(d)
    }

    var json: JSONValue {
        func m(_ x: Moment) -> JSONValue { switch x { case .at(let ms): return .int(ms); case .day(let d): return .string(d) } }
        var o: [String: JSONValue] = ["title": .string(title), "start": m(start), "end": m(end), "allDay": .bool(allDay)]
        if let location { o["location"] = .string(location) }
        if let notes { o["notes"] = .string(notes) }
        if let url { o["url"] = .string(url) }
        return .object(o)
    }
}

/// How often a tile may ask: its haptics, and the screens and links it opens
/// with nobody having touched it since. A tile in a loop would otherwise buzz
/// without end, or put a sheet up again as soon as it is closed.
public struct NativeCallGate: Sendable, Equatable {
    public static let hapticsPerSecond = 10
    /// Screens and links in a row without a tap, a typed word, a swipe.
    public static let unasked = 3

    private var haptics: [Date] = []
    private var left = NativeCallGate.unasked
    private var touched = false

    public init() {}

    /// The person did something in the tile.
    public mutating func acted() {
        left = Self.unasked
        touched = true
    }

    public mutating func admitHaptic(at now: Date) -> Bool {
        haptics.removeAll { now.timeIntervalSince($0) >= 1 || $0 > now }
        guard haptics.count < Self.hapticsPerSecond else { return false }
        haptics.append(now)
        return true
    }

    /// `card`: the tile shows its card alone, among others': it opens
    /// something for a touch, once, and never by itself.
    public mutating func admitScreen(card: Bool = false) -> Bool {
        guard left > 0, touched || !card else { return false }
        left -= 1
        touched = false
        return true
    }
}

/// Which scanned codes never reach a tile: xbin's own — an enrolment, a
/// pairing, an invite, a sign-in ticket — are credentials of the person's.
public enum NativeScan {
    /// The most of a code's text a tile gets (a QR code holds 7089 digits).
    public static let textMax = 8192

    public static func isOwn(_ text: String) -> Bool {
        var s = text
        // as it is, and as a link carries it inside another (percent-encoded, twice)
        for _ in 0..<3 {
            if own(s.lowercased().unicodeScalars.filter { $0.value > 0x20 && $0.properties.generalCategory != .format }.map(String.init).joined()) { return true }
            guard let d = s.removingPercentEncoding, d != s else { break }
            s = d
        }
        return false
    }

    private static func own(_ s: String) -> Bool {
        if s.hasPrefix("xbin:") || s.contains("xbin:/") || s.contains("xbin-ws:/") { return true }
        if s.contains("/login") && ["invite=", "ticket=", "impersonate="].contains(where: s.contains) { return true }
        return s.contains("xbin_ticket=") || s.contains("/api/~")
    }
}

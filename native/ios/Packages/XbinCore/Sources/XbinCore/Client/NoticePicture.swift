import Foundation

// A notification's picture (D438; native/spec/push.md §2.4, docs/protocol/
// notifications.md §Pictures): the tile's icon in the sealed payload, or a
// picture of the notification's own, which the extension fetches from the
// workspace by a link made for it — and, where it is someone's message, the
// words it is drawn with as theirs. Whatever a picture comes to, the
// notification goes without waiting on it longer than its time: every way it
// can end is an outcome here, with its words for the diagnostics. Foundation
// only, tested on Linux; Shared/NoticePictures.swift draws and fetches.

/// Whom a notification is from: a name of one line.
public enum NoticePerson {
    /// `{"name": …}`; "" for anything else.
    static func name(_ j: JSONValue?) -> String { clean(j?["name"]?.stringValue ?? "") }

    static func clean(_ s: String) -> String {
        let shown = s.unicodeScalars.filter { !CharacterSet.controlCharacters.contains($0) && !CharacterSet.newlines.contains($0) }
        return String(String(String.UnicodeScalarView(shown)).trimmingCharacters(in: .whitespaces).prefix(80))
    }

    /// The words of a notification drawn as `person`'s message: iOS puts
    /// their name where the title was, so the title goes on the second line,
    /// without the name when it began with it ("Ann Smith: lunch on Friday?");
    /// a title that is the name alone leaves the line to where it is from.
    public static func words(person: String, title: String, subtitle: String) -> (title: String, subtitle: String) {
        var rest = title.trimmingCharacters(in: .whitespaces)
        if rest.lowercased().hasPrefix(person.lowercased()) {
            let after = rest.dropFirst(person.count)
            let marks: Set<Character> = [":", ",", "-", "–", "—", "|"]
            let cut = after.drop { $0 == " " }
            if cut.isEmpty {
                rest = ""
            } else if let m = cut.first, marks.contains(m) {
                rest = String(cut.dropFirst()).trimmingCharacters(in: .whitespaces)
            }
        }
        return (person, rest.isEmpty ? subtitle : rest)
    }

    /// What tells one sender from another for iOS, saying nothing itself: the
    /// workspace, the tile and the name, hashed.
    public static func handle(app: String, tile: String, person: String) -> String {
        SHA256Hex.hex(Data("xbin-person\n\(app)\n\(tile)\n\(person)".utf8))
    }
}

public enum NoticePicture {
    /// The payload's icon: a PNG of at most this, in base64.
    static let maxIcon = 4 << 10
    /// The picture's answer: at most this many bytes, and this many pixels a
    /// side (xbind makes them 128 by 128 at most; nothing larger is decoded).
    public static let maxBytes = 128 << 10
    public static let maxSide = 256
    /// Seconds the fetch may take, of the 30 or so the extension has.
    public static let limit: Double = 5
    public static let route = "/api/xbin/push/picture/"

    /// The link's token as xbind makes them: 32 bytes, base64url.
    static func token(_ j: JSONValue?) -> String {
        guard let s = j?.stringValue, s.count == 43, s.allSatisfy({ $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "-" || $0 == "_") }) else { return "" }
        return s
    }

    static func icon(_ j: JSONValue?) -> Data? {
        guard let s = j?.stringValue, s.utf8.count <= (maxIcon * 4) / 3 + 4, let d = Data(base64Encoded: s), d.count <= maxIcon, type(of: d) == .png else { return nil }
        return d
    }

    public enum Kind: String, Sendable { case png, jpeg }

    /// What the bytes are, by their first ones alone: a PNG, a JPEG, or
    /// nothing that is drawn.
    public static func type(of d: Data) -> Kind? {
        if d.starts(with: [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]) { return .png }
        if d.starts(with: [0xFF, 0xD8, 0xFF]) { return .jpeg }
        return nil
    }

    /// Why a notification's own picture isn't drawn.
    public enum Why: String, Sendable, CaseIterable {
        /// The keyring holds no address for the workspace (an app that hasn't run since it was updated).
        case address
        /// The workspace is reached through its tunnel, which an extension has not.
        case tunnel
        case offline
        case time
        /// 404: its day is over, or its row is gone.
        case gone
        /// 429.
        case busy
        case redirect
        case status
        case size
        case type
        case bad

        public var words: String {
            switch self {
            case .address: return "the workspace's address wasn't known yet"
            case .tunnel: return "the workspace is reached through its tunnel"
            case .offline: return "the workspace couldn't be reached"
            case .time: return "no answer in time"
            case .gone: return "it was gone"
            case .busy: return "too many were asked for at once"
            case .redirect: return "the workspace pointed elsewhere"
            case .status: return "the workspace gave an error"
            case .size: return "it was too large"
            case .type: return "it wasn't a PNG or a JPEG"
            case .bad: return "it couldn't be read"
            }
        }
    }

    /// The one request: the workspace's own address, no credential, nothing
    /// else said. `address`: the keyring's ("" it has only a tunnel; nil: not
    /// known).
    public static func url(token: String, address: String?) -> Result<URL, WhyError> {
        guard let address else { return .failure(WhyError(.address)) }
        if address.isEmpty { return .failure(WhyError(.tunnel)) }
        guard let o = try? ServerOrigin(string: address), let u = APIRequest("GET", route + token).url(on: o) else { return .failure(WhyError(.address)) }
        return .success(u)
    }

    /// The address the extension may fetch a workspace's pictures from: its
    /// own; "" for one the phone reaches through a tunnel and whose plain
    /// `http` address is another network's when it is away.
    public static func address(of w: WorkspaceRecord) -> String {
        w.tunnel != nil && !w.server.isEncryptedInTransit ? "" : w.server.origin
    }

    /// Whether an answer's head may be read further (nil), or why not.
    /// `length`: what it says it holds (nil or below 0: it doesn't).
    public static func refusal(status: Int, type: String, length: Int64?) -> Why? {
        switch status {
        case 200: break
        case 300..<400: return .redirect
        case 404: return .gone
        case 429: return .busy
        default: return .status
        }
        let t = type.split(separator: ";").first.map { $0.trimmingCharacters(in: .whitespaces).lowercased() } ?? ""
        guard t == "image/png" || t == "image/jpeg" else { return .type }
        if let length, length > Int64(maxBytes) { return .size }
        return nil
    }

    /// Whether whole bytes may go to the decoder.
    public static func refusal(_ d: Data) -> Why? {
        if d.count > maxBytes { return .size }
        return type(of: d) == nil ? .type : nil
    }

    public struct WhyError: Error, Equatable {
        public var why: Why
        public init(_ why: Why) { self.why = why }
    }
}

/// What a notification was drawn with, for the received record (D394):
/// content-free, a code of at most 16 characters.
public struct NoticePictureOutcome: Sendable, Equatable {
    public enum Drawn: String, Sendable { case own, icon, none }

    public var drawn: Drawn
    /// Its own picture was named and isn't what was drawn.
    public var why: NoticePicture.Why?
    /// It names a person: drawn as their message, or iOS refused that.
    public var person: Bool?

    public init(_ drawn: Drawn, why: NoticePicture.Why? = nil, person: Bool? = nil) {
        self.drawn = drawn
        self.why = why
        self.person = person
    }

    /// `own`, `icon`, `none`; `+p` as a person's, `-p` that refused; `/<why>`.
    public var code: String {
        drawn.rawValue + (person.map { $0 ? "+p" : "-p" } ?? "") + (why.map { "/" + $0.rawValue } ?? "")
    }

    public init?(code: String) {
        let parts = code.split(separator: "/", maxSplits: 1).map(String.init)
        guard var d = parts.first else { return nil }
        person = d.hasSuffix("+p") ? true : d.hasSuffix("-p") ? false : nil
        if person != nil { d.removeLast(2) }
        guard let v = Drawn(rawValue: d) else { return nil }
        drawn = v
        why = parts.count > 1 ? NoticePicture.Why(rawValue: parts[1]) : nil
    }

    /// The facts of it, each an element of its own ([] a notification that has
    /// no picture: nothing to say).
    public var words: [String] {
        var out: [String] = []
        switch drawn {
        case .own: out.append("With its picture")
        case .icon: out.append("With the tile's icon")
        case .none: break
        }
        if let why { out.append("Its own picture: \(why.words)") }
        switch person {
        case true?: out.append("As a person's message")
        case false?: out.append("iOS didn't take it as a person's message")
        case nil: break
        }
        return out
    }
}

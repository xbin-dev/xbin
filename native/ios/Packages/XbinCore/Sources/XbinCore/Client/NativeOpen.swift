import Foundation

// What a tile's code may hand to the system (D420, native/spec/tree.md §5
// `open`): one rule for `xbin.native.open`, a `link` action and a tapped link
// of the tile's words — `web/xb/actions.js` `checkOpen` gives the same answers
// (action-vectors.json `opens`; NativeCallsTests). Each ends in the system's
// own app, where the person sends or calls, or doesn't.

extension NativeLink {
    /// The longest page address: the links of letters carry their whole tracking in them.
    public static let openMax = 16 * 1024
    /// The longest draft a `mailto:` may carry (UTF-16 units).
    public static let mailMax = 64 * 1024
    static let numberMax = 64
    static let addressesMax = 100
    static let mailFields = ["to", "cc", "bcc", "subject", "body", "in-reply-to"]

    /// Whether `s` may be opened, and where it goes:
    ///
    /// - `https:`, `http:` — a page, by a link's rules (host, no user), 16 KiB, and a
    ///   host may have an underscore in it;
    /// - `mailto:` — a draft: `to`, `cc`, `bcc` (plain addresses), `subject`,
    ///   `body`, `in-reply-to`, each once, percent-encoded; line breaks in
    ///   `body` alone (elsewhere they would be headers of the tile's own); no
    ///   other field (`attach`, `from`, …); 64 KiB;
    /// - `tel:` — digits after an optional `+`, then also `* # , ;` (an
    ///   extension); one that begins with `*` or `#` is a code to the
    ///   operator (call forwarding), never opened; what only parts the digits
    ///   (`- . ( )` and `%20`) is left out, and the (0) after a country's code;
    /// - `sms:` — such a number, and at most a `body`.
    ///
    /// Anything else is refused, whatever its scheme's case and whatever
    /// blank it hides behind.
    public static func checkOpen(_ s: String) -> Result<NativeLink, NativeActionError> {
        guard let colon = s.firstIndex(of: ":"), let scheme = Scheme(rawValue: s[..<colon].lowercased()),
              s[..<colon].utf8.allSatisfy({ $0 < 0x80 }) else {
            return .failure("https, http, mailto, tel or sms only (no other scheme, no relative URL)")
        }
        switch scheme {
        case .https, .http: return web(s, scheme, max: openMax, underscores: true)
        case .mailto, .tel, .sms: break
        }
        let cap = scheme == .mailto ? mailMax : max
        if s.utf16.count > cap { return .failure(NativeActionError(scheme == .mailto ? "over 64 KiB" : "over \(max) characters")) }
        if hides(s) { return .failure("\(noHidden) (percent-encode them)") }
        let rest = s[s.index(after: colon)...]
        if scheme == .tel {
            let number = plainNumber(rest)
            if let bad = badNumber(number) { return .failure(NativeActionError(bad)) }
            return .success(NativeLink(url: "tel:\(number)", scheme: .tel, number: number))
        }
        // (by scalars, not by characters: "?" with an accent on it is still where the system's parser cuts)
        let q = rest.unicodeScalars.firstIndex(of: "?")
        let head = q.map { rest[..<$0] } ?? rest
        let fields: [String: String]
        switch openFields(q.map { rest[rest.index(after: $0)...] } ?? "", allowed: scheme == .sms ? ["body"] : mailFields) {
        case .failure(let e): return .failure(e)
        case .success(let f): fields = f
        }
        if scheme == .sms {
            let number = plainNumber(head)
            if !head.isEmpty || fields["body"] == nil, let bad = badNumber(number) { return .failure(NativeActionError(bad)) }
            return .success(NativeLink(url: "sms:\(number)\(q.map { String(rest[$0...]) } ?? "")", scheme: .sms, number: number))
        }
        guard !head.unicodeScalars.contains("#"), let to = TileResource.decode(head) else { return .failure("not a percent-encoded address") }
        for list in [to, fields["to"], fields["cc"], fields["bcc"]] {
            if let list, !list.isEmpty, !addresses(list) { return .failure("an address is name@host, several with commas between") }
        }
        if let subject = fields["subject"], subject.unicodeScalars.contains(where: turnsOrBreaks) {
            return .failure("the subject is one line, no control characters")
        }
        if let id = fields["in-reply-to"], !(1...998).contains(id.unicodeScalars.count) || id.unicodeScalars.contains(where: { !(0x21...0x7E).contains($0.value) }) {
            return .failure("in-reply-to is one message id")
        }
        return .success(NativeLink(url: "mailto:\(rest)", scheme: .mailto))
    }

    /// A number as it is dialled: without what only parts its digits (RFC
    /// 3966's), and without the (0) one leaves out behind a country's code.
    static func plainNumber(_ s: Substring) -> String {
        var n = String(s)
        if n.hasPrefix("+"), let r = n.range(of: "(0)") { n.removeSubrange(r) }
        n = n.replacingOccurrences(of: "%20", with: "")
        n.unicodeScalars.removeAll { "-.()".unicodeScalars.contains($0) }
        return n
    }

    static func badNumber(_ s: String) -> String? {
        if s.utf16.count > numberMax { return "a number is at most \(numberMax) characters" }
        let digits = s.hasPrefix("+") ? s.dropFirst() : Substring(s)
        guard let first = digits.utf8.first, isDigit(first), digits.utf8.allSatisfy({ isDigit($0) || "*#,;".utf8.contains($0) }) else {
            return "a number is digits (a + before them; * # , ; after the first)"
        }
        return nil
    }

    private static func isDigit(_ b: UInt8) -> Bool { (0x30...0x39).contains(b) }

    /// Control characters (C0, DEL, C1), and what breaks a line or turns it around.
    static func turnsOrBreaks(_ u: Unicode.Scalar) -> Bool {
        isControl(u) || (0x2028...0x202E).contains(u.value) || (0x2066...0x2069).contains(u.value)
    }

    static func isControl(_ u: Unicode.Scalar) -> Bool { u.value < 0x20 || (0x7F...0x9F).contains(u.value) }

    /// `name=value&…`: every field named once, plainly, and one of
    /// `allowed`; a line break only in `body`.
    private static func openFields(_ query: Substring, allowed: [String]) -> Result<[String: String], NativeActionError> {
        var out: [String: String] = [:]
        if query.isEmpty { return .success(out) }
        if query.unicodeScalars.contains("#") { return .failure("a # is written %23") }
        for part in query.unicodeScalars.split(separator: "&", omittingEmptySubsequences: false).map({ Substring($0) }) {
            let eq = part.unicodeScalars.firstIndex(of: "=")
            let name = (eq.map { part[..<$0] } ?? part).lowercased()
            guard allowed.contains(name) else { return .failure("only \(allowed.joined(separator: ", "))") }
            guard out[name] == nil else { return .failure("\(name) twice") }
            guard let v = TileResource.decode(eq.map { part[part.index(after: $0)...] } ?? "") else { return .failure("\(name) is not percent-encoded text") }
            if name == "body", v.unicodeScalars.contains(where: { isControl($0) && $0 != "\n" && $0 != "\r" && $0 != "\t" }) {
                return .failure("no control characters in the body")
            }
            out[name] = v
        }
        return .success(out)
    }

    /// Plain addresses with commas between: no names beside them (a name
    /// could say another address), no comments, nothing that hides.
    private static func addresses(_ list: String) -> Bool {
        let l = list.unicodeScalars.split(separator: ",", omittingEmptySubsequences: false)
            .map { String($0).trimmingCharacters(in: CharacterSet(charactersIn: " ")) }
        return l.count <= addressesMax && l.allSatisfy { a in
            let parts = a.unicodeScalars.split(separator: "@", omittingEmptySubsequences: false)
            return a.utf16.count <= 320 && parts.count == 2 && !parts[0].isEmpty && !parts[1].isEmpty && !hides(a)
                && !a.unicodeScalars.contains { "<>()[]:;\"\\".unicodeScalars.contains($0) }
        }
    }

    /// The URL as the system takes it: a `#` of a number is no fragment, and
    /// iOS reads a message's words from `&body=`.
    var systemURL: URL? {
        switch scheme {
        case .https, .http, .mailto: return URL(string: url)
        case .tel: return URL(string: "tel:" + number.replacingOccurrences(of: "#", with: "%23"))
        case .sms:
            guard let q = url.unicodeScalars.firstIndex(of: "?") else { return URL(string: "sms:" + number.replacingOccurrences(of: "#", with: "%23")) }
            let body = url[url.index(after: q)...]
            return URL(string: "sms:" + number.replacingOccurrences(of: "#", with: "%23") + (body.isEmpty ? "" : "&" + body))
        }
    }
}

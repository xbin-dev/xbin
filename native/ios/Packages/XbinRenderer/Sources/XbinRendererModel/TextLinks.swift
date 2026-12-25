import Foundation

/// A link found in plain text (`links` on `text` and `message`, D419).
public struct TextLink: Sendable, Hashable {
    /// Where, in UTF-16 units.
    public let range: Range<Int>
    public let href: String

    public init(range: Range<Int>, href: String) {
        self.range = range
        self.href = href
    }
}

/// What in plain text is a link. The system finds the candidates
/// (NSDataDetector); each is kept only if it passes the rules of the
/// reference's own finder (web/xb/text-links.js), so an app and a preview
/// agree: a sentence's punctuation and a bracket opened outside are no part
/// of an address, nothing inside an identifier or a path is one, an address
/// without a scheme needs `www.`, a path or an ending that is seldom a
/// file's, a number a `+` or groups. native/spec/text-link-vectors.json.
public enum TextLinks {
    /// What a candidate was taken for.
    public enum Kind: Sendable { case web, mail, phone }

    /// Endings an address without a scheme may have (text-links.js `ENDINGS`).
    static let endings = Set("com org net edu gov int info biz io dev app ai co me tv xyz site online shop store tech cloud blog news eu uk de fr es it nl be at ch li lu ie pt gr cz sk si hr hu ro bg pl lt lv ee fi se no dk is ua us ca mx br ar cl au nz jp cn hk tw kr sg in id th vn il tr za".split(separator: " ").map(String.init))

    /// The links of `text`, in order (none without the system's finder: Linux).
    public static func find(in text: String) -> [TextLink] {
        #if canImport(Darwin)
        guard !text.isEmpty, let detector = try? NSDataDetector(types: NSTextCheckingResult.CheckingType.link.rawValue
            | NSTextCheckingResult.CheckingType.phoneNumber.rawValue) else { return [] }
        let all = detector.matches(in: text, range: NSRange(location: 0, length: text.utf16.count))
        return keep(all.map { m in
            (m.range.location..<m.range.location + m.range.length,
             m.resultType == .phoneNumber ? .phone : m.url?.scheme?.lowercased() == "mailto" ? .mail : .web)
        }, in: text)
        #else
        return []
        #endif
    }

    /// The candidates that hold, each with its href.
    public static func keep(_ found: [(range: Range<Int>, kind: Kind)], in text: String) -> [TextLink] {
        let units = Array(text.utf16)
        func at(_ i: Int) -> String { units.indices.contains(i) ? String(decoding: [units[i]], as: UTF16.self) : "" }
        var out: [TextLink] = []
        for (range, kind) in found where range.lowerBound >= (out.last?.range.upperBound ?? 0) && range.upperBound <= units.count {
            let whole = String(decoding: units[range], as: UTF16.self)
            let s = kind == .phone ? whole : trim(whole)
            guard !s.isEmpty else { continue }
            let end = range.lowerBound + s.utf16.count
            let before = at(range.lowerBound - 1), after = at(end)
            let href: String?
            switch kind {
            case .web: href = web(s, before, after)
            case .mail: href = mail(s, before, after, at(end + 1))
            case .phone: href = phone(s, before, after)
            }
            if let href { out.append(TextLink(range: range.lowerBound..<end, href: href)) }
        }
        return out
    }

    /// An address without what the sentence put after it.
    static func trim(_ s: String) -> String {
        let pairs: [Character: Character] = [")": "(", "]": "[", "}": "{"]
        var closed: [Character: Int] = [:] // closed and never opened
        for c in s {
            if pairs[c] != nil { closed[c, default: 0] += 1 }
            if let close = pairs.first(where: { $0.value == c })?.key { closed[close, default: 0] -= 1 }
        }
        var out = Substring(s)
        while let last = out.last {
            if ".,;:!?'’*_~…".contains(last) {
                out.removeLast()
            } else if (closed[last] ?? 0) > 0 {
                closed[last, default: 0] -= 1
                out.removeLast()
            } else {
                break
            }
        }
        return String(out)
    }

    static func web(_ s: String, _ before: String, _ after: String) -> String? {
        if has(s, "^https?://") { return has(s, "^https?://[^/?#\\s]*[^/?#\\s.:@]") && !has(before, "[a-z0-9_]") ? s : nil }
        if has(s, "^[a-z][a-z0-9+.-]*:(?!\\d)") { return nil } // another scheme
        if has(before, "[a-z0-9_@/\\\\.$#&=%+~-]") || has(after, "[a-z0-9_@\\\\-]") { return nil }
        let host = s.prefix { !"/?#:".contains($0) }.lowercased()
        guard has(host, "^(?:[a-z0-9-]+\\.)+[a-z]{2,24}$") else { return nil }
        let known = endings.contains(String(host[(host.lastIndex(of: ".").map(host.index(after:)) ?? host.startIndex)...]))
        return host.hasPrefix("www.") || known || has(s, "^[^/?#]+/\\S") ? "http://\(s)" : nil
    }

    static func mail(_ raw: String, _ before: String, _ after: String, _ next: String) -> String? {
        let s = has(raw, "^mailto:") ? String(raw.dropFirst(7)) : raw
        if has(before, "[a-z0-9_@/\\\\=%]") || has(after, "[a-z0-9_@\\\\/-]") { return nil }
        if after == ":" && has(next, "\\S") { return nil } // git@host:path
        guard has(s, "^[a-z0-9._%+-]+@(?:[a-z0-9-]+\\.)+[a-z]{2,24}$") else { return nil }
        return has(s, "^[._%+-]|[.]@|[.]{2}") ? nil : "mailto:\(s)"
    }

    static func phone(_ s: String, _ before: String, _ after: String) -> String? {
        let digits = s.filter { $0.isASCII && $0.isNumber }.count, abroad = s.hasPrefix("+")
        if has(before, "[a-z0-9_@/\\\\.$€£#&=%+:~*-]") || has(after, "[a-z0-9_@/\\\\%€$£:*-]") { return nil }
        if digits < (abroad ? 8 : 9) || digits > 15 { return nil }
        if has(s, "[^\\d()\\s./+-]|\\s{2}|\\n") || s.count(where: { $0 == "(" }) != s.count(where: { $0 == ")" }) { return nil }
        let groups = s.split { !($0.isASCII && $0.isNumber) }
        if !abroad && (groups.count < 2 || groups.count > 5 || !(s.hasPrefix("0") || s.hasPrefix("(") || groups.count > 2)) { return nil }
        if has(s, "^\\d{4}[-./]\\d{1,2}[-./]\\d{1,2}|^\\d{1,2}[-./]\\d{1,2}[-./]\\d{4}") { return nil } // a date
        if has(s, "^\\d{1,3}(?:\\.\\d{1,3}){3}$") || (has(s, "^\\d{1,3}(?:[. ]\\d{3})+$") && !s.hasPrefix("0")) { return nil } // an address of the net, a sum
        if groups.count == 4 && groups.allSatisfy({ $0.count == 4 }) { return nil } // a card
        let own = abroad ? s.replacingOccurrences(of: "(0)", with: "") : s
        return "tel:\(abroad ? "+" : "")\(own.filter { $0.isASCII && $0.isNumber })"
    }

    private static func has(_ s: String, _ pattern: String) -> Bool {
        s.range(of: pattern, options: [.regularExpression, .caseInsensitive]) != nil
    }
}

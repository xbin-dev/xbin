import Foundation

/// Where long unbroken words may wrap. iOS hyphenates a word that doesn't
/// fit its line ("llmgw_active_re-quests"), which misreads an identifier —
/// the hyphen isn't in the value — and a monospaced value breaks at odd
/// points. The reference renderer wraps such words anywhere
/// (`overflow-wrap: anywhere`). SwiftUI has no switch for that, so the
/// renderer puts a zero-width space between the characters of the words
/// that need it: each character becomes its own word, which is never
/// hyphenated, and the line breaks where it is full.
///
/// Only for text that is shown, never selected or copied (the spaces
/// would come along): selectable text and code keep their bytes.
///
/// Like `overflow-wrap: anywhere`, a word breaks inside only when it is
/// wider than the line (D350's second round: "reading ap|ps/calendar" broke
/// where the reference moves the word to the next line): the view measures
/// the ``candidates(_:mono:)`` and passes the ones that don't fit as
/// `only` to ``anywhere(_:mono:only:)``; the others wrap at spaces.
public enum TextBreaks {
    /// U+200B ZERO WIDTH SPACE.
    public static let breakOpportunity: Character = "\u{200B}"

    /// `text` with break opportunities inside its long identifier-like
    /// words (``needsBreaks(_:mono:)``); other words and all whitespace
    /// are kept as they are.
    public static func anywhere(_ text: String, mono: Bool, only: Set<String>? = nil) -> String {
        var out = ""
        out.reserveCapacity(text.count)
        var word = ""
        func flush() {
            if needsBreaks(word, mono: mono) && (only?.contains(word) ?? true) {
                var first = true
                for ch in word {
                    if !first { out.append(breakOpportunity) }
                    out.append(ch)
                    first = false
                }
            } else {
                out += word
            }
            word = ""
        }
        for ch in text {
            if ch.isWhitespace {
                flush()
                out.append(ch)
            } else {
                word.append(ch)
            }
        }
        flush()
        return out
    }

    /// The words of `text` that may wrap at any character, each once, in
    /// order: what a view measures against its line.
    public static func candidates(_ text: String, mono: Bool) -> [String] {
        var seen = Set<String>(), out: [String] = []
        for w in text.split(whereSeparator: \.isWhitespace) where needsBreaks(w, mono: mono) {
            if seen.insert(String(w)).inserted { out.append(String(w)) }
        }
        return out
    }

    /// The candidates wider than the line (`width` points), from their
    /// measured widths; all of them while nothing is measured yet.
    public static func tooWide(_ words: [String], widths: [String: Double], line width: Double) -> Set<String> {
        guard width > 0 else { return Set(words) }
        return Set(words.filter { (widths[$0] ?? .infinity) > width + 0.5 })
    }

    /// Whether `text` changes under ``anywhere(_:mono:only:)``.
    public static func applies(to text: String, mono: Bool) -> Bool {
        text.split(whereSeparator: \.isWhitespace).contains { needsBreaks($0, mono: mono) }
    }

    /// A word that may wrap at any character: in monospaced text, any word
    /// of 10 characters or more (hashes, hostnames, paths); in proportional
    /// text, a word of 12 or more that reads as an identifier rather than
    /// prose — it holds `_ . / : @ = # \` or a digit, or changes case
    /// inside (`camelCase`). Prose keeps the platform's hyphenation.
    public static func needsBreaks<S: StringProtocol>(_ word: S, mono: Bool) -> Bool {
        let n = word.count
        if mono { return n >= 10 }
        guard n >= 12 else { return false }
        var previousLower = false
        for ch in word {
            if "_./:@=#\\".contains(ch) || ch.isNumber { return true }
            if previousLower && ch.isUppercase { return true }
            previousLower = ch.isLowercase
        }
        return false
    }
}

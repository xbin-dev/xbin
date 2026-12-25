#if canImport(UIKit)
import UIKit
import XbinRendererModel

/// How a `field format="markdown"` draws what is typed (D419): the marks
/// quieter, the words between them bold, italic, struck out or in the code
/// face. Only the drawing: TextKit asks for each paragraph as it lays it out
/// and gets a copy with these looks, the text view's own text and its
/// attributes stay as typed — so an input method's composition, undo and the
/// value never see it. A paragraph is drawn again when it changes.
final class MarkdownLook: NSObject, NSTextContentStorageDelegate {
    private let quiet: UIColor

    init(quiet: UIColor) { self.quiet = quiet }

    func textContentStorage(_ textContentStorage: NSTextContentStorage, textParagraphWith range: NSRange) -> NSTextParagraph? {
        guard let text = textContentStorage.textStorage?.attributedSubstring(from: range) else { return nil }
        let looks = MarkdownEdit.looks(ofLine: text.string)
        guard !looks.isEmpty else { return nil }
        let drawn = NSMutableAttributedString(attributedString: text)
        for l in looks where l.range.upperBound <= drawn.length {
            let at = NSRange(location: l.range.lowerBound, length: l.range.count)
            switch l.look {
            case .mark: drawn.addAttribute(.foregroundColor, value: quiet, range: at)
            case .strike: drawn.addAttribute(.strikethroughStyle, value: NSUnderlineStyle.single.rawValue, range: at)
            case .bold: restyle(drawn, at) { Self.adding(.traitBold, to: $0) }
            case .italic: restyle(drawn, at) { Self.adding(.traitItalic, to: $0) }
            case .code: restyle(drawn, at) { XbinFont.monoUIFont(size: $0.pointSize * 0.94) }
            }
        }
        return NSTextParagraph(attributedString: drawn)
    }

    /// Each run's font by what it is already: bold in italic is both.
    private func restyle(_ s: NSMutableAttributedString, _ at: NSRange, _ change: (UIFont) -> UIFont) {
        var fonts: [(NSRange, UIFont)] = []
        s.enumerateAttribute(.font, in: at) { value, r, _ in if let f = value as? UIFont { fonts.append((r, change(f))) } }
        for (r, f) in fonts { s.addAttribute(.font, value: f, range: r) }
    }

    private static func adding(_ t: UIFontDescriptor.SymbolicTraits, to f: UIFont) -> UIFont {
        f.fontDescriptor.withSymbolicTraits(f.fontDescriptor.symbolicTraits.union(t)).map { UIFont(descriptor: $0, size: 0) } ?? f
    }
}
#endif

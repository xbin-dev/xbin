// TextKit 2 as the markdown field draws with it (MarkdownLook.swift, D419),
// and the attributes the terminal's stubs use as well.
public struct NSUnderlineStyle: OptionSet, Sendable {
    public let rawValue: Int
    public init(rawValue: Int) { self.rawValue = rawValue }
    public static let single = NSUnderlineStyle(rawValue: 1)
}
extension NSAttributedString.Key {
    public static let font = NSAttributedString.Key("NSFont")
    public static let foregroundColor = NSAttributedString.Key("NSColor")
    public static let strikethroughStyle = NSAttributedString.Key("NSStrikethrough")
}
extension UIFontDescriptor {
    public struct SymbolicTraits: OptionSet, Sendable {
        public let rawValue: UInt32
        public init(rawValue: UInt32) { self.rawValue = rawValue }
        public static let traitItalic = SymbolicTraits(rawValue: 1), traitBold = SymbolicTraits(rawValue: 2)
    }
    public var symbolicTraits: SymbolicTraits { [] }
    public func withSymbolicTraits(_ symbolicTraits: SymbolicTraits) -> UIFontDescriptor? { self }
}
public final class NSTextStorage: NSMutableAttributedString, @unchecked Sendable {}
public class NSTextElement: NSObject {}
public final class NSTextParagraph: NSTextElement { public init(attributedString: NSAttributedString?) { super.init() } }
public class NSTextContentManager: NSObject {}
public final class NSTextContentStorage: NSTextContentManager {
    public var textStorage: NSTextStorage? { nil }
    public weak var delegate: (any NSTextContentStorageDelegate)?
}
public protocol NSTextContentStorageDelegate: NSObjectProtocol {
    func textContentStorage(_ textContentStorage: NSTextContentStorage, textParagraphWith range: NSRange) -> NSTextParagraph?
}
public final class NSTextLayoutManager: NSObject { public var textContentManager: NSTextContentManager? { nil } }
extension UITextView { public var textLayoutManager: NSTextLayoutManager? { nil } }

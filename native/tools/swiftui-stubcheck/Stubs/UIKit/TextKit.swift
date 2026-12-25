// TextKit 2 as the markdown field draws with it (MarkdownLook.swift, D419); the rest of it: Words.swift.
public final class NSTextStorage: NSMutableAttributedString, @unchecked Sendable {}
public class NSTextElement: NSObject {}
public final class NSTextParagraph: NSTextElement { public init(attributedString: NSAttributedString?) { super.init() } }
public final class NSTextContentStorage: NSTextContentManager {
    public var textStorage: NSTextStorage? { nil }
    public weak var delegate: (any NSTextContentStorageDelegate)?
}
public protocol NSTextContentStorageDelegate: NSObjectProtocol {
    func textContentStorage(_ textContentStorage: NSTextContentStorage, textParagraphWith range: NSRange) -> NSTextParagraph?
}

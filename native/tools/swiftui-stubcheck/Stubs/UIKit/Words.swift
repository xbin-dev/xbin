import Foundation

// Text a person selects (SelectableText.swift, Edits.swift, D419): attributed
// strings, TextKit 2, the edit menu, and VoiceOver's own elements.

public struct NSUnderlineStyle: OptionSet, Sendable { public let rawValue: Int; public init(rawValue: Int) { self.rawValue = rawValue }; public static let single = NSUnderlineStyle(rawValue: 1) }
extension NSAttributedString.Key {
    public static let font = NSAttributedString.Key("NSFont")
    public static let foregroundColor = NSAttributedString.Key("NSColor")
    public static let backgroundColor = NSAttributedString.Key("NSBackgroundColor")
    public static let underlineStyle = NSAttributedString.Key("NSUnderline")
    public static let strikethroughStyle = NSAttributedString.Key("NSStrikethrough")
    public static let paragraphStyle = NSAttributedString.Key("NSParagraphStyle")
    public static let kern = NSAttributedString.Key("NSKern")
    public static let link = NSAttributedString.Key("NSLink")
    public static let underlineColor = NSAttributedString.Key("NSUnderlineColor")
    public static let textItemTag = NSAttributedString.Key("NSTextItemTag")
}
public final class NSTextTab: NSObject {
    public init(textAlignment alignment: NSTextAlignment, location loc: CGFloat, options: [Int: Any] = [:]) {}
}
public final class NSMutableParagraphStyle: NSObject {
    public var alignment: NSTextAlignment = .natural
    public var headIndent: CGFloat = 0, firstLineHeadIndent: CGFloat = 0, paragraphSpacingBefore: CGFloat = 0
    public var minimumLineHeight: CGFloat = 0, maximumLineHeight: CGFloat = 0, lineSpacing: CGFloat = 0
    public var tabStops: [NSTextTab]!
}
public final class NSTextAttachment: NSObject { public convenience init(image: UIImage) { self.init() } }
extension NSAttributedString {
    public convenience init(attachment: NSTextAttachment) { self.init(string: "\u{FFFC}") }
    public func size() -> CGSize { .zero }
}
extension UIImage {
    public final class SymbolConfiguration: NSObject { public convenience init(font: UIFont) { self.init() } }
    public convenience init?(systemName name: String, withConfiguration configuration: SymbolConfiguration?) { self.init(systemName: name) }
    public convenience init() { self.init(data: Data())! }
}
extension UIFont.TextStyle {
    public static let title1 = UIFont.TextStyle(), title2 = UIFont.TextStyle(), title3 = UIFont.TextStyle(), callout = UIFont.TextStyle(), caption2 = UIFont.TextStyle()
}
extension UIFont { public var leading: CGFloat { 0 } }
extension UIFontMetrics {
    public func scaledFont(for font: UIFont, compatibleWith traitCollection: UITraitCollection?) -> UIFont { font }
}
extension UIFontDescriptor {
    public struct SymbolicTraits: OptionSet, Sendable {
        public let rawValue: UInt32
        public init(rawValue: UInt32) { self.rawValue = rawValue }
        public static let traitItalic = SymbolicTraits(rawValue: 1), traitBold = SymbolicTraits(rawValue: 2)
    }
    public enum SystemDesign: Sendable { case `default`, monospaced, rounded, serif }
    public struct FeatureKey: Hashable, Sendable { public static let type = FeatureKey(), selector = FeatureKey() }
    public class func preferredFontDescriptor(withTextStyle style: UIFont.TextStyle, compatibleWith traitCollection: UITraitCollection?) -> UIFontDescriptor { UIFontDescriptor() }
    public var symbolicTraits: SymbolicTraits { [] }
    public func withSymbolicTraits(_ symbolicTraits: SymbolicTraits) -> UIFontDescriptor? { self }
    public func withDesign(_ design: SystemDesign) -> UIFontDescriptor? { self }
}
extension UIFontDescriptor.AttributeName { public static let featureSettings = UIFontDescriptor.AttributeName() }
// CoreText's, which UIKit re-exports
public let kNumberSpacingType = 6, kMonospacedNumbersSelector = 0

@MainActor public class UIMenuElement: NSObject {}
@MainActor public final class UIMenu: UIMenuElement {
    public struct Options: OptionSet, Sendable { public let rawValue: UInt; public init(rawValue: UInt) { self.rawValue = rawValue }; public static let displayInline = Options(rawValue: 1) }
    public struct Identifier: Hashable, Sendable { public static let standardEdit = Identifier() }
    public init(title: String = "", image: UIImage? = nil, identifier: Identifier? = nil, options: Options = [], children: [UIMenuElement] = []) {}
}
@MainActor public final class UIMenuSystem: NSObject { public static let context = UIMenuSystem() }
@MainActor public protocol UIMenuBuilder {
    var system: UIMenuSystem { get }
    func insertSibling(_ siblingMenu: UIMenu, beforeMenu siblingIdentifier: UIMenu.Identifier)
}
@MainActor public class UITextItem: NSObject {
    public enum Content { case link(URL), textAttachment(NSTextAttachment), tag(String) }
    public var content: Content { .tag("") }
    public final class MenuConfiguration: NSObject {}
}

// TextKit 2
public protocol NSTextLocation {}
public final class NSTextRange: NSObject { public init?(location: any NSTextLocation, end: (any NSTextLocation)?) {}; public var location: any NSTextLocation { fatalError() } }
public class NSTextContentManager: NSObject {
    public var documentRange: NSTextRange { fatalError() }
    public func location(_ location: any NSTextLocation, offsetBy offset: Int) -> (any NSTextLocation)? { nil }
}
public class NSTextLayoutManager: NSObject {
    public enum SegmentType: Int, Sendable { case standard, selection, highlight }
    public struct SegmentOptions: OptionSet, Sendable { public let rawValue: UInt; public init(rawValue: UInt) { self.rawValue = rawValue }; public static let rangeNotRequired = SegmentOptions(rawValue: 1) }
    public var textContentManager: NSTextContentManager? { nil }
    public func ensureLayout(for range: NSTextRange) {}
    public func enumerateTextSegments(in textRange: NSTextRange, type: SegmentType, options: SegmentOptions = [],
                                      using block: (NSTextRange?, CGRect, CGFloat, NSTextContainer) -> Bool) {}
}
extension NSTextContainer {
    public var maximumNumberOfLines: Int { get { 0 } set {} }
    public var lineBreakMode: NSLineBreakMode { get { .byWordWrapping } set {} }
}
public enum NSLineBreakMode: Int, Sendable { case byWordWrapping, byCharWrapping, byClipping, byTruncatingHead, byTruncatingTail, byTruncatingMiddle }
extension UITextView {
    public var attributedText: NSAttributedString! { get { nil } set {} }
    public var textStorage: NSMutableAttributedString { NSMutableAttributedString(string: "") }
    public var textLayoutManager: NSTextLayoutManager? { nil }
    public var linkTextAttributes: [NSAttributedString.Key: Any]! { get { [:] } set {} }
    public var isSelectable: Bool { get { true } set {} }
    public var selectedRange: NSRange { get { NSRange() } set {} }
}

@MainActor public final class UITapGestureRecognizer: UIGestureRecognizer { public var numberOfTapsRequired = 1 }
public struct UIAccessibilityTraits: OptionSet, Sendable {
    public let rawValue: UInt64
    public init(rawValue: UInt64) { self.rawValue = rawValue }
    public static let button = UIAccessibilityTraits(rawValue: 1), selected = UIAccessibilityTraits(rawValue: 8), image = UIAccessibilityTraits(rawValue: 4),
                      staticText = UIAccessibilityTraits(rawValue: 64), header = UIAccessibilityTraits(rawValue: 65536)
}
@MainActor public final class UIAccessibilityCustomAction: NSObject { public init(name: String, actionHandler: ((UIAccessibilityCustomAction) -> Bool)?) {} }
@MainActor open class UIAccessibilityElement: UIResponder {
    public init(accessibilityContainer container: Any) { super.init() }
    public weak var accessibilityContainer: AnyObject?
    public var accessibilityLabel: String?
    public var accessibilityTraits: UIAccessibilityTraits = []
    public var accessibilityCustomActions: [UIAccessibilityCustomAction]?
    public var accessibilityHint: String?
    open var accessibilityFrame: CGRect = .zero
    open func accessibilityActivate() -> Bool { false }
}
extension UIAccessibility { public static func convertToScreenCoordinates(_ rect: CGRect, in view: UIView) -> CGRect { rect } }
extension UIView { public func insertSubview(_ view: UIView, at index: Int) {} }
extension UITraitCollection {
    public var displayScale: CGFloat { 3 }
    public var preferredContentSizeCategory: UIContentSizeCategory { UIContentSizeCategory() }
}
extension CALayer {
    public var cornerRadius: CGFloat { get { 0 } set {} }
    public var borderWidth: CGFloat { get { 0 } set {} }
    public var borderColor: CGColor? { get { nil } set {} }
}

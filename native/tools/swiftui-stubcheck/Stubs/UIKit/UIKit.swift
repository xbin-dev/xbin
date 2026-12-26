@_exported import Foundation

public final class CGContext {}
public final class CGColor {}

public enum UIUserInterfaceStyle: Int, Sendable { case unspecified, light, dark }
public final class UITraitCollection: Sendable { public init() {}; public var userInterfaceStyle: UIUserInterfaceStyle { .light }; public var verticalSizeClass: UIUserInterfaceSizeClass { .regular } }
public enum UIUserInterfaceSizeClass: Int, Sendable { case unspecified, compact, regular }
public final class UIColor: NSObject, @unchecked Sendable {
    public init(red: CGFloat, green: CGFloat, blue: CGFloat, alpha: CGFloat) {}
    public init(dynamicProvider: @escaping @Sendable (UITraitCollection) -> UIColor) {}
    public static let systemGroupedBackground = UIColor(red: 0, green: 0, blue: 0, alpha: 1)
    public static let systemBackground = UIColor(red: 0, green: 0, blue: 0, alpha: 1)
    public static let secondarySystemGroupedBackground = systemGroupedBackground
    public static let tertiarySystemGroupedBackground = systemGroupedBackground
    public static let separator = systemGroupedBackground
    public static let label = systemGroupedBackground
    public static let secondaryLabel = systemGroupedBackground
    public static let tertiarySystemFill = systemGroupedBackground
    public static let systemGreen = systemGroupedBackground
    public static let systemOrange = systemGroupedBackground
    public static let systemRed = systemGroupedBackground
    public static let systemGray = systemGroupedBackground
    public static let systemGray4 = systemGroupedBackground
    public static let systemBlue = systemGroupedBackground
    public static let clear = systemGroupedBackground
    public static let placeholderText = systemGroupedBackground
    public func resolvedColor(with traitCollection: UITraitCollection) -> UIColor { self }
    public func getRed(_ red: UnsafeMutablePointer<CGFloat>?, green: UnsafeMutablePointer<CGFloat>?, blue: UnsafeMutablePointer<CGFloat>?,
                       alpha: UnsafeMutablePointer<CGFloat>?) -> Bool { true }
    public var cgColor: CGColor { CGColor() }
}
public final class CGImage: @unchecked Sendable {}
public final class UIImage: Sendable {
    public convenience init(cgImage: CGImage) { self.init(data: Data())! }
    public init?(data: Data) {}
    public init?(systemName name: String) {}
    public func pngData() -> Data? { nil }
    public var size: CGSize { .zero }
}
@MainActor public final class UIPasteboard {
    public static let general = UIPasteboard()
    public var string: String?
    public struct OptionsKey: Hashable, Sendable { public static let localOnly = OptionsKey(), expirationDate = OptionsKey() }
    public func setItems(_ items: [[String: Any]], options: [OptionsKey: Any] = [:]) {}
    public func types(forItemSet itemSet: IndexSet?) -> [[String]]? { nil }
    public func values(forPasteboardType pasteboardType: String, inItemSet itemSet: IndexSet?) -> [Any]? { nil }
    public var itemProviders: [NSItemProvider] = []
}
public enum UIKeyboardType: Int, Sendable { case `default`, decimalPad, emailAddress, URL, webSearch, numberPad, numbersAndPunctuation, phonePad }
public struct UITextContentType: Sendable, Hashable { public static let password = UITextContentType(), emailAddress = UITextContentType(), URL = UITextContentType(),
    name = UITextContentType(), telephoneNumber = UITextContentType(), fullStreetAddress = UITextContentType(), organizationName = UITextContentType(),
    username = UITextContentType(), newPassword = UITextContentType(), oneTimeCode = UITextContentType() }
public enum UITextSmartQuotesType: Int, Sendable { case `default`, no, yes }
public enum UITextSmartDashesType: Int, Sendable { case `default`, no, yes }
public struct UIContentSizeCategory: Sendable, Hashable { public init() {} }
public enum UITextAutocapitalizationType: Int, Sendable { case none, words, sentences, allCharacters }
public enum UITextAutocorrectionType: Int, Sendable { case `default`, no, yes }
public enum UIReturnKeyType: Int, Sendable { case `default`, go, google, join, next, route, search, send, yahoo, done, emergencyCall, `continue` }
public enum NSTextAlignment: Int, Sendable { case left, center, right, justified, natural }

@MainActor open class UIResponder: NSObject {
    open var inputAccessoryView: UIView? { nil }
    open var inputView: UIView? { nil }
    @discardableResult open func becomeFirstResponder() -> Bool { true }
    @discardableResult open func resignFirstResponder() -> Bool { true }
    open var isFirstResponder: Bool { false }
    open var canBecomeFirstResponder: Bool { false }
    open func motionEnded(_ motion: UIEvent.EventSubtype, with event: UIEvent?) {}
    open func reloadInputViews() {}
    open func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {}
    open func copy(_ sender: Any?) {}
    open func paste(_ sender: Any?) {}
    open func canPerformAction(_ action: Selector, withSender sender: Any?) -> Bool { true }
    open var next: UIResponder? { nil }
    public static let keyboardDidShowNotification = NSNotification.Name("UIKeyboardDidShowNotification")
    open func buildMenu(with builder: any UIMenuBuilder) {}
}
public struct UIEdgeInsets: Sendable, Equatable {
    public var top: CGFloat = 0, left: CGFloat = 0, bottom: CGFloat = 0, right: CGFloat = 0
    public init() {}
    public static let zero = UIEdgeInsets()
}
public struct UILayoutPriority: Sendable { public static let defaultLow = UILayoutPriority(), defaultHigh = UILayoutPriority(), required = UILayoutPriority() }
@MainActor public class NSLayoutConstraint {
    public enum Axis: Int, Sendable { case horizontal, vertical }
    public var isActive = false
    public var constant: CGFloat = 0
    public class func activate(_ constraints: [NSLayoutConstraint]) {}
}
public enum UIUserInterfaceLayoutDirection: Int, Sendable { case leftToRight, rightToLeft }
@MainActor open class UIView: UIResponder {
    public var effectiveUserInterfaceLayoutDirection: UIUserInterfaceLayoutDirection { .leftToRight }
    public init(frame: CGRect) { self.frame = frame; super.init() }
    public required init?(coder: NSCoder) { super.init() }
    public convenience override init() { self.init(frame: .zero) }
    public var frame: CGRect = CGRect(x: 0, y: 0, width: 0, height: 0)
    public var bounds: CGRect = .zero
    public var safeAreaInsets: UIEdgeInsets { UIEdgeInsets() }
    public var layoutMargins = UIEdgeInsets()
    public var preservesSuperviewLayoutMargins = false
    public func isDescendant(of view: UIView) -> Bool { false }
    public func drawHierarchy(in rect: CGRect, afterScreenUpdates afterUpdates: Bool) -> Bool { false }
    open class var layerClass: AnyClass { CALayer.self }
    public var layer: CALayer { CALayer() }
    public var clipsToBounds = false
    public func setNeedsLayout() {}
    public func layoutIfNeeded() {}
    open func layoutSubviews() {}
    open func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? { nil }
    public func addSubview(_ view: UIView) {}
    public func removeFromSuperview() {}
    public func setNeedsDisplay() {}
    open func draw(_ rect: CGRect) {}
    public var overrideUserInterfaceStyle: UIUserInterfaceStyle = .unspecified
    public var backgroundColor: UIColor?
    public var tintColor: UIColor!
    public var isHidden = false
    public var isOpaque = true
    public var contentMode: UIView.ContentMode = .scaleToFill
    public var isUserInteractionEnabled = true
    public var translatesAutoresizingMaskIntoConstraints = true
    public var tag = 0
    public var superview: UIView? { nil }
    public var subviews: [UIView] { [] }
    public var window: UIWindow? { nil }
    open func didMoveToWindow() {}
    public var accessibilityLabel: String?
    public var accessibilityHint: String?
    open var isAccessibilityElement = false
    open var accessibilityElements: [Any]?
    public var layoutMarginsGuide: UILayoutGuide { UILayoutGuide() }
    public var leadingAnchor: NSLayoutXAxisAnchor { NSLayoutXAxisAnchor() }
    public var trailingAnchor: NSLayoutXAxisAnchor { NSLayoutXAxisAnchor() }
    public var topAnchor: NSLayoutYAxisAnchor { NSLayoutYAxisAnchor() }
    public var bottomAnchor: NSLayoutYAxisAnchor { NSLayoutYAxisAnchor() }
    public var widthAnchor: NSLayoutDimension { NSLayoutDimension() }
    public var heightAnchor: NSLayoutDimension { NSLayoutDimension() }
    public func convert(_ point: CGPoint, from view: UIView?) -> CGPoint { point }
    public func convert(_ point: CGPoint, to view: UIView?) -> CGPoint { point }
    public func convert(_ rect: CGRect, from view: UIView?) -> CGRect { rect }
    public var keyboardLayoutGuide: UIKeyboardLayoutGuide { UIKeyboardLayoutGuide() }
    public func addGestureRecognizer(_ g: UIGestureRecognizer) {}
    public func removeGestureRecognizer(_ g: UIGestureRecognizer) {}
    public var gestureRecognizers: [UIGestureRecognizer]?
    public enum ContentMode: Int, Sendable { case scaleToFill, redraw }
    open var intrinsicContentSize: CGSize { .zero }
    public func invalidateIntrinsicContentSize() {}
    open func sizeThatFits(_ size: CGSize) -> CGSize { size }
    public func sizeToFit() {}
    public var traitCollection: UITraitCollection { UITraitCollection() }
    public func setContentHuggingPriority(_ priority: UILayoutPriority, for axis: NSLayoutConstraint.Axis) {}
    public func setContentCompressionResistancePriority(_ priority: UILayoutPriority, for axis: NSLayoutConstraint.Axis) {}
}
// Auto Layout anchors and gestures (the app's UIKit views: the terminal).
@MainActor public class NSLayoutAnchor<T> {
    public func constraint(equalTo anchor: NSLayoutAnchor<T>) -> NSLayoutConstraint { NSLayoutConstraint() }
    public func constraint(equalTo anchor: NSLayoutAnchor<T>, constant c: CGFloat) -> NSLayoutConstraint { NSLayoutConstraint() }
}
@MainActor public class NSLayoutXAxisAnchor: NSLayoutAnchor<NSLayoutXAxisAnchor> {}
@MainActor public class NSLayoutYAxisAnchor: NSLayoutAnchor<NSLayoutYAxisAnchor> {}
@MainActor public class NSLayoutDimension: NSLayoutAnchor<NSLayoutDimension> {
    public func constraint(equalToConstant c: CGFloat) -> NSLayoutConstraint { NSLayoutConstraint() }
    public func constraint(equalTo anchor: NSLayoutDimension, multiplier m: CGFloat) -> NSLayoutConstraint { NSLayoutConstraint() }
}
@MainActor public final class UIKeyboardLayoutGuide: UILayoutGuide {}
@MainActor public class UILayoutGuide {
    public var layoutFrame: CGRect { .zero }
    public var leadingAnchor: NSLayoutXAxisAnchor { NSLayoutXAxisAnchor() }
    public var trailingAnchor: NSLayoutXAxisAnchor { NSLayoutXAxisAnchor() }
}
@MainActor open class UIGestureRecognizer: NSObject {
    public enum State: Int, Sendable { case possible, began, changed, ended, cancelled, failed }
    public init(target: Any?, action: Selector?) { super.init() }
    public var state: State = .possible // (settable in a subclass: UIGestureRecognizerSubclass)
    public var view: UIView? { nil }
    open func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {}
    open func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent) {}
    open func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent) {}
    open func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent) {}
    public var delaysTouchesBegan = false, delaysTouchesEnded = true
    public func require(toFail otherGestureRecognizer: UIGestureRecognizer) {}
    public weak var delegate: (any UIGestureRecognizerDelegate)?
    public var cancelsTouchesInView = true
    public var isEnabled = true
    public func location(in view: UIView?) -> CGPoint { .zero }
    public var numberOfTouches: Int { 0 }
}
@MainActor open class UITouch: NSObject { public var view: UIView? { nil }; public func location(in view: UIView?) -> CGPoint { .zero } }
@MainActor public protocol UIGestureRecognizerDelegate: NSObjectProtocol {}
public struct Selector: Sendable, Equatable { public init(_ s: String) {} }
public struct UIKeyModifierFlags: OptionSet, Sendable { public let rawValue: Int; public init(rawValue: Int) { self.rawValue = rawValue }
    public static let shift = UIKeyModifierFlags(rawValue: 1), control = UIKeyModifierFlags(rawValue: 2), alternate = UIKeyModifierFlags(rawValue: 4), command = UIKeyModifierFlags(rawValue: 8) }
public struct UIKeyboardHIDUsage: RawRepresentable, Sendable { public var rawValue: Int; public init(rawValue: Int) { self.rawValue = rawValue } }
@MainActor public class UIKey {
    public var modifierFlags: UIKeyModifierFlags { [] }
    public var keyCode: UIKeyboardHIDUsage { UIKeyboardHIDUsage(rawValue: 0) }
    public var characters: String { "" }
    public var charactersIgnoringModifiers: String { "" }
}
@MainActor public class UIPress: Hashable {
    public var key: UIKey? { nil }
    nonisolated public static func == (a: UIPress, b: UIPress) -> Bool { a === b }
    nonisolated public func hash(into h: inout Hasher) { h.combine(ObjectIdentifier(self)) }
}
@MainActor public class UIPressesEvent {}

// MARK: Text input (the renderer's IME-aware fields)

public final class UIFont: NSObject, @unchecked Sendable {
    public struct TextStyle: Sendable, Hashable {
        public static let body = TextStyle(), subheadline = TextStyle(), footnote = TextStyle(), caption1 = TextStyle(), headline = TextStyle(),
            largeTitle = TextStyle()
    }
    public struct Weight: Sendable { public static let regular = Weight(), medium = Weight(), semibold = Weight(), bold = Weight(), heavy = Weight() }
    public override init() { super.init() }
    public init?(name fontName: String, size fontSize: CGFloat) { super.init() }
    public class func preferredFont(forTextStyle style: TextStyle, compatibleWith traitCollection: UITraitCollection? = nil) -> UIFont { UIFont() }
    public class func monospacedSystemFont(ofSize fontSize: CGFloat, weight: UIFont.Weight) -> UIFont { UIFont() }
    public class func systemFont(ofSize fontSize: CGFloat, weight: UIFont.Weight) -> UIFont { UIFont() }
    public var lineHeight: CGFloat { 20 }
    public var pointSize: CGFloat { 17 }
    public func withSize(_ fontSize: CGFloat) -> UIFont { self }
    public init(descriptor: UIFontDescriptor, size pointSize: CGFloat) { super.init() }
    public var fontDescriptor: UIFontDescriptor { UIFontDescriptor() }
}
public final class UIFontDescriptor: NSObject, @unchecked Sendable {
    public struct AttributeName: Hashable, Sendable { public static let name = AttributeName(), cascadeList = AttributeName() }
    public override init() { super.init() }
    public init(name fontName: String, size: CGFloat) { super.init() }
    public init(fontAttributes attributes: [AttributeName: Any]) { super.init() }
    public func addingAttributes(_ attributes: [AttributeName: Any]) -> UIFontDescriptor { self }
}
extension UITraitCollection {
    public convenience init(preferredContentSizeCategory: UIContentSizeCategory) { self.init() }
}
public final class UIFontMetrics: Sendable {
    public init(forTextStyle textStyle: UIFont.TextStyle) {}
    public static let `default` = UIFontMetrics(forTextStyle: .body)
    public func scaledValue(for value: CGFloat, compatibleWith traitCollection: UITraitCollection? = nil) -> CGFloat { value }
    public func scaledFont(for font: UIFont, maximumPointSize: CGFloat) -> UIFont { font }
    public func scaledFont(for font: UIFont) -> UIFont { font }
}
@MainActor open class UITextPosition: NSObject {}
@MainActor open class UITextRange: NSObject {
    public var start: UITextPosition { UITextPosition() }
    public var end: UITextPosition { UITextPosition() }
}
public typealias UIActionHandler = @MainActor (UIAction) -> Void
@MainActor public final class UIAction: UIMenuElement {
    public init(title: String = "", image: UIImage? = nil, handler: @escaping UIActionHandler) {}
}
@MainActor open class UIControl: UIView {
    public struct Event: OptionSet, Sendable {
        public let rawValue: UInt
        public init(rawValue: UInt) { self.rawValue = rawValue }
        public static let editingChanged = Event(rawValue: 1 << 17), valueChanged = Event(rawValue: 1 << 12), touchUpInside = Event(rawValue: 1 << 6)
    }
    public var isEnabled = true
    public func addAction(_ action: UIAction, for controlEvents: Event) {}
}
@MainActor public protocol UITextInput: AnyObject {
    var markedTextRange: UITextRange? { get }
    var selectedTextRange: UITextRange? { get set }
    var beginningOfDocument: UITextPosition { get }
    func unmarkText()
    func replace(_ range: UITextRange, withText text: String)
    func position(from position: UITextPosition, offset: Int) -> UITextPosition?
    func offset(from: UITextPosition, to: UITextPosition) -> Int
    func textRange(from: UITextPosition, to: UITextPosition) -> UITextRange?
    func caretRect(for position: UITextPosition) -> CGRect
}
@MainActor public protocol UITextFieldDelegate: AnyObject {}
@MainActor public protocol UITextViewDelegate: AnyObject {
    func textView(_ textView: UITextView, editMenuForTextIn range: NSRange, suggestedActions: [UIMenuElement]) -> UIMenu?
    func textView(_ textView: UITextView, primaryActionFor textItem: UITextItem, defaultAction: UIAction) -> UIAction?
    func textView(_ textView: UITextView, menuConfigurationFor textItem: UITextItem, defaultMenu: UIMenu) -> UITextItem.MenuConfiguration?
}
extension UITextViewDelegate {
    public func textView(_ textView: UITextView, editMenuForTextIn range: NSRange, suggestedActions: [UIMenuElement]) -> UIMenu? { nil }
    public func textView(_ textView: UITextView, primaryActionFor textItem: UITextItem, defaultAction: UIAction) -> UIAction? { nil }
    public func textView(_ textView: UITextView, menuConfigurationFor textItem: UITextItem, defaultMenu: UIMenu) -> UITextItem.MenuConfiguration? { nil }
}
@MainActor open class UITextField: UIControl, UITextInput {
    public enum ViewMode: Int, Sendable { case never, whileEditing, unlessEditing, always }
    public var clearButtonMode: ViewMode = .never
    public var smartQuotesType: UITextSmartQuotesType = .default
    public var smartDashesType: UITextSmartDashesType = .default
    public var spellCheckingType: UITextSpellCheckingType = .default
    public var smartInsertDeleteType: UITextSmartInsertDeleteType = .default
    public var inlinePredictionType: UITextInlinePredictionType = .default
    public var selectedTextRange: UITextRange?
    public var beginningOfDocument: UITextPosition { UITextPosition() }
    public func replace(_ range: UITextRange, withText text: String) {}
    public func position(from position: UITextPosition, offset: Int) -> UITextPosition? { nil }
    public func offset(from: UITextPosition, to: UITextPosition) -> Int { 0 }
    public func textRange(from: UITextPosition, to: UITextPosition) -> UITextRange? { nil }
    public func caretRect(for position: UITextPosition) -> CGRect { .zero }
    open func deleteBackward() {}
    public enum BorderStyle: Int, Sendable { case none, line, bezel, roundedRect }
    public var text: String?
    public var placeholder: String?
    public var font: UIFont?
    public var textColor: UIColor?
    public var textAlignment: NSTextAlignment = .natural
    public var borderStyle: BorderStyle = .none
    public weak var delegate: (any UITextFieldDelegate)?
    public var keyboardType: UIKeyboardType = .default
    public var textContentType: UITextContentType!
    public var autocapitalizationType: UITextAutocapitalizationType = .sentences
    public var autocorrectionType: UITextAutocorrectionType = .default
    public var returnKeyType: UIReturnKeyType = .default
    public var isSecureTextEntry = false
    public var markedTextRange: UITextRange? { nil }
    public func unmarkText() {}
    public func insertText(_ text: String) {}
    public weak var pasteDelegate: (any UITextPasteDelegate)?
    public var pasteConfiguration: UIPasteConfiguration?
    private var _accessory: UIView?
    public override var inputAccessoryView: UIView? { get { _accessory } set { _accessory = newValue } }
}
@MainActor open class NSTextContainer: NSObject {
    public var lineFragmentPadding: CGFloat = 5
}
@MainActor open class UIScrollView: UIView {
    public var isScrollEnabled = true
    public var contentOffset: CGPoint = .zero
    public var contentSize: CGSize = .zero
    public var adjustedContentInset: UIEdgeInsets { UIEdgeInsets() }
    public func setContentOffset(_ contentOffset: CGPoint, animated: Bool) {}
}
@MainActor open class UITextView: UIScrollView, UITextInput {
    open var accessibilityFrame: CGRect = .zero
    open var accessibilityActivationPoint: CGPoint = .zero
    public var writingToolsBehavior: UIWritingToolsBehavior = .default
    public var smartQuotesType: UITextSmartQuotesType = .default
    public var smartDashesType: UITextSmartDashesType = .default
    public var spellCheckingType: UITextSpellCheckingType = .default
    public var smartInsertDeleteType: UITextSmartInsertDeleteType = .default
    public var inlinePredictionType: UITextInlinePredictionType = .default
    public var selectedTextRange: UITextRange?
    public var endOfDocument: UITextPosition { UITextPosition() }
    public var beginningOfDocument: UITextPosition { UITextPosition() }
    public func replace(_ range: UITextRange, withText text: String) {}
    public func position(from position: UITextPosition, offset: Int) -> UITextPosition? { nil }
    public func offset(from: UITextPosition, to: UITextPosition) -> Int { 0 }
    public func textRange(from: UITextPosition, to: UITextPosition) -> UITextRange? { nil }
    public func caretRect(for position: UITextPosition) -> CGRect { .zero }
    public init(frame: CGRect, textContainer: NSTextContainer?) { super.init(frame: frame) }
    public required init?(coder: NSCoder) { nil }
    public var text: String!
    public var font: UIFont?
    public var textColor: UIColor?
    public weak var delegate: (any UITextViewDelegate)?
    public var isEditable = true
    public var keyboardType: UIKeyboardType = .default
    public var textContentType: UITextContentType!
    public var autocapitalizationType: UITextAutocapitalizationType = .sentences
    public var autocorrectionType: UITextAutocorrectionType = .default
    public var textContainerInset = UIEdgeInsets()
    public var textContainer = NSTextContainer()
    public var markedTextRange: UITextRange? { nil }
    public func unmarkText() {}
    public func insertText(_ text: String) {}
    public weak var pasteDelegate: (any UITextPasteDelegate)?
    public var pasteConfiguration: UIPasteConfiguration?
    private var _accessory: UIView?
    public override var inputAccessoryView: UIView? { get { _accessory } set { _accessory = newValue } }
}
@MainActor open class UILabel: UIView {
    public var text: String?
    public var font: UIFont!
    public var textColor: UIColor!
    public var numberOfLines = 1
    public var textAlignment: NSTextAlignment = .natural
}
// QuartzCore, which UIKit re-exports (the live line, D402).
public typealias CFTimeInterval = Double
public class CAAnimation {
    public var duration: CFTimeInterval = 0, beginTime: CFTimeInterval = 0
    public var repeatCount: Float = 0
    public var timingFunction: CAMediaTimingFunction?
    public var isRemovedOnCompletion = true
}
public class CABasicAnimation: CAAnimation {
    public convenience init(keyPath path: String?) { self.init() }
    public var fromValue: Any?, toValue: Any?
}
public struct CAMediaTimingFunctionName: Sendable { public static let easeInEaseOut = CAMediaTimingFunctionName() }
public final class CAMediaTimingFunction { public init(name: CAMediaTimingFunctionName) {} }
public enum CATransaction {
    public static func begin() {}
    public static func commit() {}
    public static func setDisableActions(_ flag: Bool) {}
}
public func CACurrentMediaTime() -> CFTimeInterval { 0 }
open class CALayer: NSObject {
    public override init() {}
    public var bounds: CGRect = .zero
    public var position: CGPoint = .zero
    public var backgroundColor: CGColor?
    public func addSublayer(_ layer: CALayer) {}
    public func add(_ anim: CAAnimation, forKey key: String?) {}
    public func removeAllAnimations() {}
    public func convertTime(_ t: CFTimeInterval, from l: CALayer?) -> CFTimeInterval { t }
    public func render(in ctx: CGContext) {}
}
@MainActor open class UIScene: UIResponder {}
@MainActor open class UIWindowScene: UIScene {}
@MainActor open class UIApplication: UIResponder {
    nonisolated public static let didEnterBackgroundNotification = Notification.Name("UIApplicationDidEnterBackgroundNotification")
    public static let shared = UIApplication()
    public var connectedScenes: Set<UIScene> { [] }
    @discardableResult public func sendAction(_ action: Selector, to target: Any?, from sender: Any?, for event: UIEvent?) -> Bool { true }
}
@MainActor open class UIEvent: NSObject { public enum EventSubtype: Int, Sendable { case none, motionShake } }

// The keyboard's accessory bar (#30): a toolbar with Hide keyboard.
@MainActor open class UIBarItem: NSObject {
    public var accessibilityLabel: String?
    public var accessibilityIdentifier: String?
}
@MainActor open class UIBarButtonItem: UIBarItem {
    public enum SystemItem: Int, Sendable { case done, cancel, edit, save, add, flexibleSpace, fixedSpace, action, close }
    public convenience init(title: String? = nil, image: UIImage? = nil, primaryAction: UIAction? = nil) { self.init() }
    public convenience init(systemItem: SystemItem, primaryAction: UIAction? = nil) { self.init() }
}
@MainActor open class UIToolbar: UIView {
    public var items: [UIBarButtonItem]?
}
extension UIView {
    public struct AutoresizingMask: OptionSet, Sendable {
        public let rawValue: UInt
        public init(rawValue: UInt) { self.rawValue = rawValue }
        public static let flexibleWidth = AutoresizingMask(rawValue: 2), flexibleHeight = AutoresizingMask(rawValue: 16)
    }
    public var autoresizingMask: AutoresizingMask { get { [] } set {} }
}

// VoiceOver told, the month in place (D419).
@MainActor public enum UIAccessibility {
    public struct Notification: Sendable { public static let announcement = Notification(), layoutChanged = Notification() }
    public static func post(notification: Notification, argument: Any?) {}
}
public enum UITextSpellCheckingType: Int, Sendable { case `default`, no, yes }
public enum UITextSmartInsertDeleteType: Int, Sendable { case `default`, no, yes }
public enum UITextInlinePredictionType: Int, Sendable { case `default`, no, yes }
public enum UIWritingToolsBehavior: Int, Sendable { case none = -1, `default` = 0, complete, limited }
@MainActor public protocol UICalendarSelectionSingleDateDelegate: AnyObject {}
@MainActor public protocol UICalendarViewDelegate: AnyObject {
    func calendarView(_ calendarView: UICalendarView, decorationFor dateComponents: DateComponents) -> UICalendarView.Decoration?
    func calendarView(_ calendarView: UICalendarView, didChangeVisibleDateComponentsFrom previousDateComponents: DateComponents)
}
extension UICalendarViewDelegate {
    public func calendarView(_ calendarView: UICalendarView, didChangeVisibleDateComponentsFrom previousDateComponents: DateComponents) {}
}
@MainActor open class UICalendarSelection: NSObject {}
@MainActor public final class UICalendarSelectionSingleDate: UICalendarSelection {
    public init(delegate: (any UICalendarSelectionSingleDateDelegate)?) { super.init() }
    public var selectedDate: DateComponents?
    public func setSelected(_ dateComponents: DateComponents?, animated: Bool) {}
}
@MainActor public final class UICalendarView: UIView {
    public var calendar = Calendar(identifier: .gregorian)
    public var timeZone: TimeZone?
    public var locale = Locale(identifier: "en")
    public var selectionBehavior: UICalendarSelection?
    public var visibleDateComponents = DateComponents()
    public var availableDateRange = DateInterval()
    public weak var delegate: (any UICalendarViewDelegate)?
    public var wantsDateDecorations = true
    public func setVisibleDateComponents(_ dateComponents: DateComponents, animated: Bool) {}
    public func reloadDecorations(forDateComponents dates: [DateComponents], animated: Bool) {}
    @MainActor public class Decoration: NSObject {
        public static func customView(_ customViewProvider: @escaping () -> UIView) -> Self { fatalError() }
    }
}
@MainActor public protocol UIViewControllerTransitionCoordinatorContext {}
@MainActor public protocol UIViewControllerTransitionCoordinator: UIViewControllerTransitionCoordinatorContext {
    @discardableResult
    func animate(alongsideTransition animation: ((any UIViewControllerTransitionCoordinatorContext) -> Void)?,
                 completion: ((any UIViewControllerTransitionCoordinatorContext) -> Void)?) -> Bool
}
extension UIViewController { public var transitionCoordinator: (any UIViewControllerTransitionCoordinator)? { nil } }

// The iPhone Duo's vertical bar (iOS 27.1 SDK — as the SDK
// declares it: UIVerticalBarEdge.h, UITraitCollection (VerticalBar)).
public protocol UITraitDefinition {}
public typealias UITrait = any UITraitDefinition.Type
public enum UIVerticalBarEdge: Int, Sendable { case unspecified, leading, trailing }
public enum UITraitUserInterfaceStyle: UITraitDefinition {}
extension UITraitCollection {
    public var verticalBarEdge: UIVerticalBarEdge { .unspecified }
    public static var systemTraitsAffectingVerticalBarEdge: [UITrait] { [] }
}
public protocol UITraitChangeRegistration: Sendable {}
extension UIView {
    @discardableResult
    public func registerForTraitChanges<Self: UIView>(_ traits: [UITrait], handler: @escaping @MainActor (Self, UITraitCollection) -> Void) -> any UITraitChangeRegistration {
        fatalError()
    }
}
@MainActor open class UIWindow: UIView {
    @available(iOS, deprecated: 26.0, message: "Use init(windowScene:) instead.")
    public override init(frame: CGRect) { super.init(frame: frame) }
    public init(windowScene: UIWindowScene) { super.init(frame: .zero) }
    public required init?(coder: NSCoder) { super.init(coder: coder) }
    public var rootViewController: UIViewController?
}
public struct UITraitOverrides { public var preferredContentSizeCategory = UIContentSizeCategory() }
@MainActor open class UIViewController: UIResponder {
    public override init() { super.init() }
    public init(nibName: String?, bundle: Bundle?) { super.init() }
    open func viewDidLoad() {}
    open func viewDidLayoutSubviews() {}
    public var additionalSafeAreaInsets = UIEdgeInsets()
    public var view: UIView! = UIView()
    public var overrideUserInterfaceStyle: UIUserInterfaceStyle = .unspecified
    public var traitOverrides = UITraitOverrides()
    public var parent: UIViewController? { nil }
    public var presentingViewController: UIViewController? { nil }
    public var presentationController: UIPresentationController? { nil }
    open func didMove(toParent parent: UIViewController?) {}
    open func viewDidAppear(_ animated: Bool) {}
    open func viewDidDisappear(_ animated: Bool) {}
    public var modalPresentationStyle: UIModalPresentationStyle = .automatic
    public var presentedViewController: UIViewController? { nil }
    public var isBeingDismissed: Bool { false }
    public func present(_ vc: UIViewController, animated: Bool, completion: (() -> Void)? = nil) {}
    public func dismiss(animated: Bool, completion: (() -> Void)? = nil) {}
}
public enum UIModalPresentationStyle: Sendable { case fullScreen, pageSheet, overFullScreen, automatic }
@MainActor open class UIPresentationController: NSObject {
    public weak var delegate: (any UIAdaptivePresentationControllerDelegate)?
}
@MainActor public protocol UIAdaptivePresentationControllerDelegate: NSObjectProtocol {}
// (an optional requirement of the ObjC protocol: `delegate.method?(…)`)
extension UIAdaptivePresentationControllerDelegate {
    public var presentationControllerDidAttemptToDismiss: ((UIPresentationController) -> Void)? { nil }
}
@MainActor public protocol UISheetPresentationControllerDelegate: UIAdaptivePresentationControllerDelegate {}
public final class UIGraphicsImageRendererFormat { public init() {}; public var scale: CGFloat = 1; public var opaque = false }
public final class UIGraphicsImageRendererContext { public var cgContext: CGContext { CGContext() }; public func fill(_ rect: CGRect) {} }
public final class UIGraphicsImageRenderer {
    public init(size: CGSize, format: UIGraphicsImageRendererFormat) {}
    public func image(actions: (UIGraphicsImageRendererContext) -> Void) -> UIImage { UIImage(data: Data())! }
    public func jpegData(withCompressionQuality: CGFloat, actions: (UIGraphicsImageRendererContext) -> Void) -> Data { Data() }
}
extension UIImage {
    public func draw(in rect: CGRect) {}
}

// Files in and out of a text and a drag (D419): Foundation's item providers
// (Linux has none) and the text view's paste delegate.
public protocol NSItemProviderWriting: NSObjectProtocol {}
public enum NSItemProviderRepresentationVisibility: Int, Sendable { case all, team, group, ownProcess }
public struct NSItemProviderFileOptions: OptionSet, Sendable { public let rawValue: Int; public init(rawValue: Int) { self.rawValue = rawValue } }
open class NSItemProvider: NSObject {
    public override init() {}
    open var registeredTypeIdentifiers: [String] { [] }
    open var suggestedName: String?
    open func registerObject(_ object: any NSItemProviderWriting, visibility: NSItemProviderRepresentationVisibility) {}
    open func registerFileRepresentation(forTypeIdentifier typeIdentifier: String, fileOptions: NSItemProviderFileOptions = [], visibility: NSItemProviderRepresentationVisibility,
                                         loadHandler: @escaping @Sendable (@escaping @Sendable (URL?, Bool, (any Error)?) -> Void) -> Progress?) {}
    @discardableResult open func loadFileRepresentation(forTypeIdentifier typeIdentifier: String, completionHandler: @escaping @Sendable (URL?, (any Error)?) -> Void) -> Progress { Progress(totalUnitCount: 1) }
}
@MainActor public final class UIPasteConfiguration: NSObject { public init(acceptableTypeIdentifiers: [String]) {} }
@MainActor public protocol UITextPasteConfigurationSupporting: NSObjectProtocol { var pasteDelegate: (any UITextPasteDelegate)? { get set } }
@MainActor public protocol UITextPasteItem: NSObjectProtocol {
    var itemProvider: NSItemProvider { get }
    func setDefaultResult()
    func setNoResult()
}
@MainActor public protocol UITextPasteDelegate: NSObjectProtocol {
    func textPasteConfigurationSupporting(_ textPasteConfigurationSupporting: any UITextPasteConfigurationSupporting, transform item: any UITextPasteItem)
}
extension UIColor { public func setFill() {} }
extension UIImage { public func byPreparingThumbnail(ofSize size: CGSize) async -> UIImage? { nil } }

// (no key-value observing on Linux: what `observe` is there)
public struct NSKeyValueObservingOptions: OptionSet, Sendable { public let rawValue: UInt; public init(rawValue: UInt) { self.rawValue = rawValue }; public static let new = NSKeyValueObservingOptions(rawValue: 1), initial = NSKeyValueObservingOptions(rawValue: 4) }
public final class NSKeyValueObservation: NSObject { public func invalidate() {} }
public struct NSKeyValueObservedChange<Value> { public var newValue: Value? }
extension NSObjectProtocol where Self: NSObject {
    public func observe<V>(_ keyPath: KeyPath<Self, V>, options: NSKeyValueObservingOptions = [], changeHandler: @escaping @Sendable (Self, NSKeyValueObservedChange<V>) -> Void) -> NSKeyValueObservation { NSKeyValueObservation() }
}

// The UIKit the app uses beyond swiftui-stubcheck's (the renderer's) and
// term-stubcheck's (the terminal's) stubs — declarations from memory of the
// SDK, like the rest of these stubs. Plus the Foundation types Apple
// platforms have and Linux's Foundation lacks (NSUserActivity,
// NSItemProvider), and FoundationNetworking re-exported (URLSession).
#if canImport(FoundationNetworking)
@_exported import FoundationNetworking
import UniformTypeIdentifiers
#endif

public final class CGImage: @unchecked Sendable {}
extension UIImage {
    public convenience init(cgImage: CGImage) { self.init(data: Data())! }
    public func jpegData(compressionQuality: CGFloat) -> Data? { nil }
    public var scale: CGFloat { 1 }
}
extension UIGraphicsImageRendererFormat {
    public static func `default`() -> UIGraphicsImageRendererFormat { UIGraphicsImageRendererFormat() }
}

// Scenes, windows, the application.
extension UIScene {
    public enum ActivationState: Sendable { case unattached, foregroundActive, foregroundInactive, background }
    public var activationState: ActivationState { .foregroundActive }
}
extension UIWindowScene {
    public var keyWindow: UIWindow? { nil }
    public var windows: [UIWindow] { [] }
}
extension UIApplication {
    public func open(_ url: URL, options: [String: Any] = [:], completionHandler: (@MainActor @Sendable (Bool) -> Void)? = nil) {}
    // the SDK's async form, which a bare call in an async context picks
    @discardableResult public func open(_ url: URL, options: [String: Any] = [:]) async -> Bool { true }
    public static var openNotificationSettingsURLString: String { "app-settings:notifications" }
    public var supportsMultipleScenes: Bool { true }
    public func beginBackgroundTask(withName taskName: String?,
                                    expirationHandler handler: (@MainActor @Sendable () -> Void)? = nil) -> UIBackgroundTaskIdentifier {
        .invalid
    }
    public func endBackgroundTask(_ identifier: UIBackgroundTaskIdentifier) {}
}
public struct UIBackgroundTaskIdentifier: RawRepresentable, Hashable, Sendable {
    public var rawValue: Int
    public init(rawValue: Int) { self.rawValue = rawValue }
    public static let invalid = UIBackgroundTaskIdentifier(rawValue: 0)
}
extension UIView {
    public func insertSubview(_ view: UIView, at index: Int) {}
}
extension UIScrollView {
    public enum ContentInsetAdjustmentBehavior: Sendable { case automatic, scrollableAxes, never, always }
    public var contentInsetAdjustmentBehavior: ContentInsetAdjustmentBehavior { get { .automatic } set {} }
}
extension UIWindow {
    public var isKeyWindow: Bool { false }
    nonisolated public static let didBecomeKeyNotification = Notification.Name("UIWindowDidBecomeKeyNotification")
}
extension UIViewController {
    public var presentedViewController: UIViewController? { nil }
    public var isBeingDismissed: Bool { false }
    public func present(_ vc: UIViewController, animated: Bool, completion: (() -> Void)? = nil) {}
    public func dismiss(animated: Bool, completion: (() -> Void)? = nil) {}
    public var transitionCoordinator: (any UIViewControllerTransitionCoordinator)? { nil }
}
@MainActor public protocol UIViewControllerTransitionCoordinator {}
@MainActor public final class UIAlertAction: NSObject {
    public enum Style: Int, Sendable { case `default`, cancel, destructive }
    public init(title: String?, style: Style, handler: (@MainActor (UIAlertAction) -> Void)? = nil) {}
    public var isEnabled = true
}
@MainActor open class UIAlertController: UIViewController {
    public enum Style: Int, Sendable { case actionSheet, alert }
    public init(title: String?, message: String?, preferredStyle: Style) { super.init() }
    public func addAction(_ action: UIAlertAction) {}
}
@MainActor open class UINavigationController: UIViewController {}
public struct UIPopoverArrowDirection: OptionSet, Sendable {
    public var rawValue: UInt
    public init(rawValue: UInt) { self.rawValue = rawValue }
}
@MainActor public final class UIPopoverPresentationController {
    public var sourceView: UIView?
    public var sourceRect = CGRect.zero
    public var permittedArrowDirections = UIPopoverArrowDirection(rawValue: 15)
}
@MainActor open class UIActivityViewController: UIViewController {
    public init(activityItems: [Any], applicationActivities: [Any]?) { super.init() }
    public var completionWithItemsHandler: ((String?, Bool, [Any]?, (any Error)?) -> Void)?
}
// Files in and out, and what lies over a file on its way (D419).
@MainActor public protocol UIDocumentPickerDelegate: NSObjectProtocol {
    func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL])
    func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController)
}
@MainActor open class UIDocumentPickerViewController: UIViewController {
    public init(forOpeningContentTypes contentTypes: [UTType], asCopy: Bool = false) { super.init() }
    public init(forExporting urls: [URL], asCopy: Bool = false) { super.init() }
    public weak var delegate: (any UIDocumentPickerDelegate)?
    public var allowsMultipleSelection = false
}
public enum UIModalPresentationStyle: Sendable { case fullScreen, pageSheet, overFullScreen, automatic }
@MainActor open class UIPresentationController: NSObject { public weak var delegate: (any UIAdaptivePresentationControllerDelegate)? }
@MainActor public protocol UIAdaptivePresentationControllerDelegate: NSObjectProtocol { func presentationControllerDidDismiss(_ presentationController: UIPresentationController) }
extension UIViewController {
    public var modalPresentationStyle: UIModalPresentationStyle { get { .automatic } set {} }
    public var presentationController: UIPresentationController? { nil }
}
public struct UIContentUnavailableConfiguration {
    public static func empty() -> UIContentUnavailableConfiguration { .init() }
    public static func loading() -> UIContentUnavailableConfiguration { .init() }
    public var image: UIImage?, text: String?, secondaryText: String?
    public var button = UIButton.Configuration.filled()
    public struct ButtonProperties { public var primaryAction: UIAction? }
    public var buttonProperties = ButtonProperties()
}
@MainActor open class UIContentUnavailableView: UIView {
    public init(configuration: UIContentUnavailableConfiguration) { self.configuration = configuration; super.init(frame: .zero) }
    public required init?(coder: NSCoder) { nil }
    public var configuration: UIContentUnavailableConfiguration
}
public final class UIGraphicsPDFRendererContext { public func beginPage(withBounds bounds: CGRect, pageInfo: [String: Any]) {} }
public final class UIGraphicsPDFRenderer {
    public init(bounds: CGRect) {}
    public func pdfData(actions: (UIGraphicsPDFRendererContext) -> Void) -> Data { Data() }
}
extension UIView {
    public func bringSubviewToFront(_ view: UIView) {}
    public var safeAreaLayoutGuide: UILayoutGuide { UILayoutGuide() }
}
extension UILayoutGuide {
    public var topAnchor: NSLayoutYAxisAnchor { NSLayoutYAxisAnchor() }
    public var bottomAnchor: NSLayoutYAxisAnchor { NSLayoutYAxisAnchor() }
}
public func autoreleasepool<R>(invoking body: () throws -> R) rethrows -> R { try body() }
extension UIViewController {
    public var popoverPresentationController: UIPopoverPresentationController? { nil }
}
@MainActor public protocol UINavigationControllerDelegate: AnyObject {}
@MainActor public protocol UIImagePickerControllerDelegate: AnyObject {
    func imagePickerController(_ picker: UIImagePickerController, didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any])
    func imagePickerControllerDidCancel(_ picker: UIImagePickerController)
}
@MainActor open class UIImagePickerController: UINavigationController {
    public enum SourceType: Sendable { case photoLibrary, camera }
    public struct InfoKey: Hashable, Sendable { public static let originalImage = InfoKey() }
    public static func isSourceTypeAvailable(_ t: SourceType) -> Bool { true }
    public var sourceType: SourceType = .photoLibrary
    public var mediaTypes: [String] = []
    public weak var delegate: (any UIImagePickerControllerDelegate & UINavigationControllerDelegate)?
}
@MainActor public final class UIRefreshControl: UIControl {}
extension UIScrollView {
    public var refreshControl: UIRefreshControl? { get { nil } set {} }
}

// The device and haptics.
public enum UIUserInterfaceIdiom: Sendable { case phone, pad, mac, unspecified }
extension UIDevice {
    public var userInterfaceIdiom: UIUserInterfaceIdiom { .phone }
    public var name: String { "" }
    public var model: String { "iPhone" }
}
@MainActor open class UIFeedbackGenerator { public init() {} }
@MainActor public final class UIImpactFeedbackGenerator: UIFeedbackGenerator {
    public enum FeedbackStyle: Sendable { case light, medium, heavy, soft, rigid }
    public init(style: FeedbackStyle) { super.init() }
    public func impactOccurred() {}
}
@MainActor public final class UINotificationFeedbackGenerator: UIFeedbackGenerator {
    public enum FeedbackType: Sendable { case success, warning, error }
    public func notificationOccurred(_ t: FeedbackType) {}
}
@MainActor public final class UISelectionFeedbackGenerator: UIFeedbackGenerator {
    public func selectionChanged() {}
}
@MainActor public final class UISwipeGestureRecognizer: UIGestureRecognizer {
    public struct Direction: OptionSet, Sendable { public let rawValue: UInt; public init(rawValue: UInt) { self.rawValue = rawValue }
        public static let right = Direction(rawValue: 1), left = Direction(rawValue: 2), up = Direction(rawValue: 4), down = Direction(rawValue: 8) }
    public var direction: Direction = .down
    public var numberOfTouchesRequired = 1
}
extension ProcessInfo { public var isiOSAppOnMac: Bool { false } }
extension URL {
    public func startAccessingSecurityScopedResource() -> Bool { false }
    public func stopAccessingSecurityScopedResource() {}
}

/// Foundation's on Apple platforms; absent on Linux.
public let NSUserActivityTypeBrowsingWeb = "NSUserActivityTypeBrowsingWeb"
open class NSUserActivity: NSObject, @unchecked Sendable {
    public init(activityType: String) {}
    open var activityType: String { "" }
    open var title: String?
    open var webpageURL: URL?
    open var userInfo: [AnyHashable: Any]?
    open var requiredUserInfoKeys: Set<String>?
    open var isEligibleForHandoff = true
    open var isEligibleForSearch = false
    open var isEligibleForPublicIndexing = false
    open var targetContentIdentifier: String?
}
extension NSUserActivity: NSItemProviderWriting {}

// The onboarding's sign-in and invite fields (Shell/SignInPages.swift).
extension UITextContentType {
    public static let username = UITextContentType(), newPassword = UITextContentType()
}
extension UIImage {
    // The help screenshots (App/Resources/Help).
    public convenience init?(named name: String) { self.init(data: Data()) }
}

// The panels' edge swipes (Shell/PanelStack.swift).
// UIEvent, UIApplication.sendAction: swiftui-stubcheck's UIKit.swift (the renderer hides the keyboard too)
public struct UIRectEdge: OptionSet, Sendable {
    public let rawValue: UInt
    public init(rawValue: UInt) { self.rawValue = rawValue }
    public static let top = UIRectEdge(rawValue: 1), left = UIRectEdge(rawValue: 2), bottom = UIRectEdge(rawValue: 4),
                      right = UIRectEdge(rawValue: 8), all = UIRectEdge(rawValue: 15)
}
@MainActor open class UIScreenEdgePanGestureRecognizer: UIPanGestureRecognizer {
    public var edges: UIRectEdge = []
}
extension UIGestureRecognizer {
    public func addTarget(_ target: Any, action: Selector) {}
}
extension UIPanGestureRecognizer {
    public func velocity(in view: UIView?) -> CGPoint { .zero }
}
extension UIResponder {
    public var next: UIResponder? { nil }
}
extension UIView {
}
extension UINavigationController {
    public var viewControllers: [UIViewController] { [] }
}
extension UIColor {
    public static let secondarySystemBackground = UIColor(red: 0, green: 0, blue: 0, alpha: 1)
    public func getRed(_ red: UnsafeMutablePointer<CGFloat>?, green: UnsafeMutablePointer<CGFloat>?,
                       blue: UnsafeMutablePointer<CGFloat>?, alpha: UnsafeMutablePointer<CGFloat>?) -> Bool { false }
}

// The software keyboard is about to show (the workspace agent's sheet rises
// for its composer, D233).
extension UIResponder {
    public static let keyboardWillShowNotification = Notification.Name("UIKeyboardWillShowNotification")
}

// The large picture's zooming scroll view (Agent/AgentPictures.swift, D398).
extension UIImage { public var cgImage: CGImage? { nil } }
extension CGImage {
    public var bytesPerRow: Int { 0 }
    public var height: Int { 0 }
}
@MainActor open class UIImageView: UIView { public var image: UIImage? }
@MainActor public final class UITapGestureRecognizer: UIGestureRecognizer { public var numberOfTapsRequired = 1 }
public struct UIAccessibilityTraits: OptionSet, Sendable {
    public let rawValue: UInt64
    public init(rawValue: UInt64) { self.rawValue = rawValue }
    public static let image = UIAccessibilityTraits(rawValue: 4)
}
extension UIView {
    public var accessibilityTraits: UIAccessibilityTraits { get { [] } set {} }
    public var accessibilityIdentifier: String? { get { nil } set {} }
}
extension UIEdgeInsets { public init(top: CGFloat, left: CGFloat, bottom: CGFloat, right: CGFloat) { self.init() } }
@MainActor public protocol UIScrollViewDelegate: NSObjectProtocol {}
extension UIScrollView {
    public var contentInset: UIEdgeInsets { get { UIEdgeInsets() } set {} }
    public var showsVerticalScrollIndicator: Bool { get { true } set {} }
    public var showsHorizontalScrollIndicator: Bool { get { true } set {} }
    public var bouncesZoom: Bool { get { true } set {} }
    public var zoomScale: CGFloat { get { 1 } set {} }
    public var minimumZoomScale: CGFloat { get { 1 } set {} }
    public var maximumZoomScale: CGFloat { get { 1 } set {} }
    public func setZoomScale(_ scale: CGFloat, animated: Bool) {}
}
// (a protocol's member, so UITextView's own `delegate` is no override of it)
@MainActor public protocol _ScrollDelegating: AnyObject {}
extension UIScrollView: _ScrollDelegating {}
extension _ScrollDelegating { public var delegate: (any UIScrollViewDelegate)? { get { nil } set {} } }

// What the app does when a tile's code asks (Tiles/TileCalls.swift, TileToast.swift, TileUndo.swift: D421).
extension UIViewController {
    public var isBeingPresented: Bool { false }
    public var presentingViewController: UIViewController? { nil }
    public var traitCollection: UITraitCollection { UITraitCollection() }
}
public enum UIUserInterfaceSizeClass: Int, Sendable { case unspecified, compact, regular }
extension UITraitCollection {
    public var horizontalSizeClass: UIUserInterfaceSizeClass { .compact }
}
extension UIApplication {
    public enum State: Int, Sendable { case active, inactive, background }
    public var applicationState: State { .active }
}
/// Foundation's on Apple platforms; absent on Linux.
@MainActor open class UndoManager: NSObject {
    public var groupsByEvent = true
    public func beginUndoGrouping() {}
    public func endUndoGrouping() {}
    public func registerUndo<T: AnyObject>(withTarget target: T, handler: @escaping @MainActor (T) -> Void) {}
    public func removeAllActions(withTarget target: Any) {}
    public func setActionName(_ name: String) {}
    public var canUndo: Bool { false }
    public var undoMenuItemTitle: String { "Undo" }
    public func undo() {}
}
@MainActor public protocol _Responding: AnyObject {}
extension UIResponder: _Responding {
    public var undoManager: UndoManager? { nil }
    public static let keyboardWillChangeFrameNotification = Notification.Name("UIKeyboardWillChangeFrameNotification")
    public static let keyboardDidHideNotification = Notification.Name("UIKeyboardDidHideNotification")
    public static let keyboardFrameEndUserInfoKey = "UIKeyboardFrameEndUserInfoKey"
}
extension UITextField { public static let textDidEndEditingNotification = Notification.Name("UITextFieldTextDidEndEditingNotification") }
extension UITextView { public static let textDidEndEditingNotification = Notification.Name("UITextViewTextDidEndEditingNotification") }
extension NSValue { public var cgRectValue: CGRect { .zero } }
@MainActor public protocol UICoordinateSpace: AnyObject { var bounds: CGRect { get } }
@MainActor public final class UIScreen: NSObject, UICoordinateSpace {
    public var bounds: CGRect { .zero }
    public var coordinateSpace: any UICoordinateSpace { self }
}
extension UIWindowScene { public var screen: UIScreen { UIScreen() } }
extension UIWindow { public var windowScene: UIWindowScene? { nil } }
/// Foundation's on Apple platforms; absent on Linux.
public final class NSHashTable<T: AnyObject> {
    public static func weakObjects() -> NSHashTable<T> { NSHashTable() }
    public func add(_ object: T?) {}
    public var allObjects: [T] { [] }
}
extension UIView {
    public func convert(_ rect: CGRect, from space: any UICoordinateSpace) -> CGRect { rect }
    public func convert(_ rect: CGRect, to view: UIView?) -> CGRect { rect }
    public func convert(_ rect: CGRect, from view: UIView?) -> CGRect { rect }
    public func insertSubview(_ view: UIView, aboveSubview sibling: UIView) {}
    public var alpha: CGFloat { get { 1 } set {} }
    public var transform: CGAffineTransform { get { .identity } set {} }
    public func systemLayoutSizeFitting(_ size: CGSize, withHorizontalFittingPriority h: UILayoutPriority, verticalFittingPriority v: UILayoutPriority) -> CGSize { size }
    public struct AnimationOptions: OptionSet, Sendable {
        public let rawValue: UInt
        public init(rawValue: UInt) { self.rawValue = rawValue }
        public static let curveEaseOut = AnimationOptions(rawValue: 1), allowUserInteraction = AnimationOptions(rawValue: 2), beginFromCurrentState = AnimationOptions(rawValue: 4)
    }
    public class func animate(withDuration d: TimeInterval, delay: TimeInterval, options: AnimationOptions = [], animations: @escaping () -> Void,
                              completion: ((Bool) -> Void)? = nil) {}
    public class func animate(withDuration d: TimeInterval, animations: @escaping () -> Void, completion: ((Bool) -> Void)? = nil) {}
}
public struct CGAffineTransform: Sendable, Equatable {
    public static let identity = CGAffineTransform(translationX: 0, y: 0)
    public init(translationX: CGFloat, y: CGFloat) {}
    public var isIdentity: Bool { true }
}
extension UILayoutPriority { public static let fittingSizeLevel = UILayoutPriority() }
@MainActor open class UITabBar: UIView {}
extension UIGestureRecognizer {
    public var delaysTouchesBegan: Bool { get { false } set {} }
    public var delaysTouchesEnded: Bool { get { false } set {} }
}
public enum UIAccessibility {
    public struct AssistiveTechnologyIdentifier: Sendable { public static let notificationVoiceOver = AssistiveTechnologyIdentifier() }
    @MainActor public static var isVoiceOverRunning: Bool { false }
    @MainActor public static var isReduceMotionEnabled: Bool { false }
    @MainActor public static var isShakeToUndoEnabled: Bool { true }
    @MainActor public static func focusedElement(using assistiveTechnologyIdentifier: AssistiveTechnologyIdentifier?) -> Any? { nil }
    @MainActor public static func convertToScreenCoordinates(_ rect: CGRect, in view: UIView) -> CGRect { rect }
}
extension NSObject { @MainActor public var accessibilityFrame: CGRect { .zero } }

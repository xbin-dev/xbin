import Foundation

// Pans and touches: a message's swipe to reply (the renderer), the panels'
// edge swipes (App/Shell/PanelStack.swift), the terminal's.

@MainActor open class UITouch: NSObject {
    public var view: UIView? { nil }
}
@MainActor open class UIPanGestureRecognizer: UIGestureRecognizer {
    public var minimumNumberOfTouches = 1
    public var maximumNumberOfTouches = Int.max
    public func translation(in view: UIView?) -> CGPoint { .zero }
    public func setTranslation(_ t: CGPoint, in view: UIView?) {}
    public func velocity(in view: UIView?) -> CGPoint { .zero }
}
public struct UIRectEdge: OptionSet, Sendable {
    public let rawValue: UInt
    public init(rawValue: UInt) { self.rawValue = rawValue }
    public static let top = UIRectEdge(rawValue: 1), left = UIRectEdge(rawValue: 2), bottom = UIRectEdge(rawValue: 4),
                      right = UIRectEdge(rawValue: 8), all = UIRectEdge(rawValue: 15)
}
@MainActor open class UIScreenEdgePanGestureRecognizer: UIPanGestureRecognizer {
    public var edges: UIRectEdge = []
}
extension UIScrollView {
    public var alwaysBounceVertical: Bool { get { false } set {} }
    public var isTracking: Bool { false }
    public var panGestureRecognizer: UIPanGestureRecognizer { UIPanGestureRecognizer(target: nil, action: nil) }
    public var isDecelerating: Bool { false }
}
extension UITextView {
    public var adjustsFontForContentSizeCategory: Bool { get { false } set {} }
}
extension UIImage {
    public enum RenderingMode: Int, Sendable { case automatic, alwaysOriginal, alwaysTemplate }
    public func withRenderingMode(_ renderingMode: RenderingMode) -> UIImage { self }
}
extension UIEdgeInsets { public init(top: CGFloat, left: CGFloat, bottom: CGFloat, right: CGFloat) { self.init() } }
extension UIResponder {
    public var next: UIResponder? { nil }
}
@MainActor open class UINavigationController: UIViewController {
    public var interactivePopGestureRecognizer: UIGestureRecognizer? { nil }
    public var interactiveContentPopGestureRecognizer: UIGestureRecognizer? { nil } // (iOS 26)
}

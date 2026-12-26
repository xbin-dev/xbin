import Foundation

// The bar of tabs' controller, and the list the navigation bar follows (D425: BarTabs.swift).

@MainActor open class UITabBarController: UIViewController {}
public struct NSDirectionalRectEdge: OptionSet, Sendable {
    public let rawValue: UInt
    public init(rawValue: UInt) { self.rawValue = rawValue }
    public static let top = NSDirectionalRectEdge(rawValue: 1), bottom = NSDirectionalRectEdge(rawValue: 4)
}
extension UIViewController {
    public func contentScrollView(for edge: NSDirectionalRectEdge) -> UIScrollView? { nil }
    public func setContentScrollView(_ scrollView: UIScrollView?, for edge: NSDirectionalRectEdge) {}
}

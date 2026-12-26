import Foundation

// The bar of tabs' controller, and the list the navigation bar follows (D425: BarTabs.swift).

@MainActor open class UITabBarController: UIViewController {}
public struct NSDirectionalRectEdge: OptionSet, Sendable {
    public let rawValue: UInt
    public init(rawValue: UInt) { self.rawValue = rawValue }
    public static let top = NSDirectionalRectEdge(rawValue: 1), bottom = NSDirectionalRectEdge(rawValue: 4)
}
@MainActor public final class UINavigationItem: NSObject {
    public var title: String?
    public var subtitle: String? // (iOS 26)
    public var hidesSearchBarWhenScrolling = true
    public var searchController: UISearchController?
}
@MainActor public class UISearchController: UIViewController { public var isActive = false }
extension UINavigationController {
    public var navigationBar: UIView { UIView() }
    public var topViewController: UIViewController? { nil }
}
extension UIViewController {
    public var navigationItem: UINavigationItem { UINavigationItem() }
    public var navigationController: UINavigationController? { nil }
    public func contentScrollView(for edge: NSDirectionalRectEdge) -> UIScrollView? { nil }
    public func setContentScrollView(_ scrollView: UIScrollView?, for edge: NSDirectionalRectEdge) {}
}

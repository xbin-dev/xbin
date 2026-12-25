// The SwiftUI that screens, menus and pickers use (D419): a search field's
// tokens and focus, a menu with a primary action, keyboard shortcuts, a
// fitted sheet, paging, sideways margins, glass buttons — declared as the SDK
// does. (keyboardShortcut, the view-controller representable and a sheet's
// selection were app-stubcheck's and term-stubcheck's before the renderer
// used them.)
import UIKit

// MARK: Keys

public struct EventModifiers: OptionSet, Sendable {
    public let rawValue: Int
    public init(rawValue: Int) { self.rawValue = rawValue }
    public static let shift = EventModifiers(rawValue: 1), control = EventModifiers(rawValue: 2), option = EventModifiers(rawValue: 4), command = EventModifiers(rawValue: 8)
}
public struct KeyEquivalent: Hashable, Sendable, ExpressibleByExtendedGraphemeClusterLiteral {
    public init(_ character: Character) {}
    public init(extendedGraphemeClusterLiteral: Character) {}
    public static let `return` = KeyEquivalent("\r"), escape = KeyEquivalent("\u{1b}"), upArrow = KeyEquivalent("u"), downArrow = KeyEquivalent("d"), leftArrow = KeyEquivalent("l"), rightArrow = KeyEquivalent("r")
    public static let delete = KeyEquivalent("\u{8}"), tab = KeyEquivalent("\t"), space = KeyEquivalent(" "), home = KeyEquivalent("h"), end = KeyEquivalent("e"),
        pageUp = KeyEquivalent("p"), pageDown = KeyEquivalent("q")
}
public struct KeyboardShortcut: Hashable, Sendable {
    public init(_ key: KeyEquivalent, modifiers: EventModifiers = .command) {}
    public static let defaultAction = KeyboardShortcut("\r"), cancelAction = KeyboardShortcut("\u{1b}")
}
extension View {
    public func keyboardShortcut(_ key: KeyEquivalent, modifiers: EventModifiers = .command) -> some View { _V(self) }
    public func keyboardShortcut(_ shortcut: KeyboardShortcut) -> some View { _V(self) }
    public func keyboardShortcut(_ shortcut: KeyboardShortcut?) -> some View { _V(self) }
}

// MARK: Search

extension View {
    public func searchable<C, T>(text: Binding<String>, tokens: Binding<C>, isPresented: Binding<Bool>, placement: SearchFieldPlacement = .automatic,
                                 prompt: Text? = nil, @ViewBuilder token: @escaping (C.Element) -> T) -> some View
        where C: MutableCollection, C: RandomAccessCollection, C: RangeReplaceableCollection, T: View, C.Element: Identifiable { _V(self) }
    public func searchFocused(_ binding: FocusState<Bool>.Binding) -> some View { _V(self) }
}
extension SearchFieldPlacement {
    public enum NavigationBarDrawerDisplayMode: Sendable { case automatic, always }
    public static func navigationBarDrawer(displayMode: NavigationBarDrawerDisplayMode) -> SearchFieldPlacement { .automatic }
}

// MARK: Menus and pickers

extension Section where Parent: View, Content: View, Footer == EmptyView {
    public init(@ViewBuilder content: () -> Content, @ViewBuilder header: () -> Parent) {}
}
extension Menu {
    public init(@ViewBuilder content: () -> Content, @ViewBuilder label: () -> Label, primaryAction: @escaping () -> Void) {}
}
extension Toggle where Label == Text {
    @_disfavoredOverload public init<S: StringProtocol>(_ title: S, isOn: Binding<Bool>) {}
}
extension PickerStyle where Self == _PickerStyle { public static var wheel: _PickerStyle { .init() } }
public struct GlassProminentButtonStyle: PrimitiveButtonStyle {}
extension PrimitiveButtonStyle where Self == GlassProminentButtonStyle { public static var glassProminent: GlassProminentButtonStyle { .init() } }
extension AccessibilityTraits { public static let updatesFrequently = AccessibilityTraits(rawValue: 32) }
extension View {
    public func accessibilityActions<Content: View>(@ViewBuilder _ content: () -> Content) -> some View { _V(self) }
}

// MARK: Sheets

extension PresentationDetent { public static func height(_ h: CGFloat) -> PresentationDetent { PresentationDetent() } }
extension View {
    public func presentationDetents(_ detents: Set<PresentationDetent>, selection: Binding<PresentationDetent>) -> some View { _V(self) }
    public func interactiveDismissDisabled(_ isDisabled: Bool = true) -> some View { _V(self) }
}

// UIKit view controllers in SwiftUI (views: Interaction.swift).
@MainActor public struct UIViewControllerRepresentableContext<Representable: UIViewControllerRepresentable> {
    public var coordinator: Representable.Coordinator { fatalError() }
}
@MainActor @preconcurrency
public protocol UIViewControllerRepresentable: View where Body == Never {
    associatedtype UIViewControllerType: UIViewController
    associatedtype Coordinator = Void
    typealias Context = UIViewControllerRepresentableContext<Self>
    func makeUIViewController(context: Context) -> UIViewControllerType
    func updateUIViewController(_ vc: UIViewControllerType, context: Context)
    func makeCoordinator() -> Coordinator
}
extension UIViewControllerRepresentable where Coordinator == Void { public func makeCoordinator() {} }
extension UIViewControllerRepresentable { public var body: Never { fatalError() } }

// MARK: Sideways and pages

public struct LazyHStack<Content: View>: _Leaf {
    public init(alignment: VerticalAlignment = .center, spacing: CGFloat? = nil, @ViewBuilder content: () -> Content) {}
}
public struct ContentMarginPlacement: Sendable { public static let automatic = ContentMarginPlacement(), scrollContent = ContentMarginPlacement(), scrollIndicators = ContentMarginPlacement() }
public protocol ScrollTargetBehavior {}
public struct PagingScrollTargetBehavior: ScrollTargetBehavior { public init() {} }
public struct ViewAlignedScrollTargetBehavior: ScrollTargetBehavior {
    public struct LimitBehavior: Sendable { public static let automatic = LimitBehavior(), always = LimitBehavior(), never = LimitBehavior(), alwaysByFew = LimitBehavior(), alwaysByOne = LimitBehavior() }
}
extension ScrollTargetBehavior where Self == PagingScrollTargetBehavior { public static var paging: PagingScrollTargetBehavior { .init() } }
extension ScrollTargetBehavior where Self == ViewAlignedScrollTargetBehavior {
    public static func viewAligned(limitBehavior: ViewAlignedScrollTargetBehavior.LimitBehavior) -> Self { .init() }
}
public struct ListSectionSpacing: Sendable { public static let `default` = ListSectionSpacing(), compact = ListSectionSpacing() }
extension View {
    public func contentMargins(_ edges: Edge.Set = .all, _ length: CGFloat?, for placement: ContentMarginPlacement = .automatic) -> some View { _V(self) }
    public func scrollEdgeEffectHidden(_ hidden: Bool = true, for edges: Edge.Set = .all) -> some View { _V(self) }
    public func scrollTargetBehavior(_ behavior: some ScrollTargetBehavior) -> some View { _V(self) }
    public func scrollPosition(id: Binding<(some Hashable)?>, anchor: UnitPoint? = nil) -> some View { _V(self) }
    public func listSectionMargins(_ edges: Edge.Set = .all, _ length: CGFloat?) -> some View { _V(self) }
    public func listSectionSpacing(_ spacing: ListSectionSpacing) -> some View { _V(self) }
}
extension Rectangle { public func inset(by amount: CGFloat) -> some Shape { self } }
public struct SpatialTapGesture: Gesture {
    public struct Value: Equatable, Sendable { public var location: CGPoint }
    public init(count: Int = 1) {}
}

// MARK: Bars

extension View { public func onDisappear(perform action: (() -> Void)? = nil) -> some View { _V(self) } }

extension View { public func toolbarBackgroundVisibility(_ visibility: Visibility, for bars: ToolbarPlacement...) -> some View { _V(self) } }

extension ToolbarContent {
    public func sharedBackgroundVisibility(_ visibility: Visibility) -> some ToolbarContent { _ToolbarAxis<Self>() }
}

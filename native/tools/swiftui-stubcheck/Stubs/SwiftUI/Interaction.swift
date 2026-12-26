// Stubs for the renderer's interaction pieces: gestures, transitions and
// animation, geometry, UIKit representables, the iOS 26 toolbar spacer,
// menus' styles and order, and (the iOS 27.1 SDK's) the iPhone Duo's
// ArrangementView and toolbar axis behavior, as the iOS 27.1 SDK declares
// them (D200).

// MARK: Geometry

public enum CoordinateSpace: Sendable { case global, local }
public struct Anchor<Value> {}
public struct GeometryProxy {
    public subscript<T>(anchor: Anchor<T>) -> T { fatalError() }
    public var size: CGSize { .zero }
    public var safeAreaInsets: EdgeInsets { EdgeInsets() }
    public func frame(in coordinateSpace: CoordinateSpace) -> CGRect { .zero }
}
public struct GeometryReader<Content: View>: _Leaf {
    public init(@ViewBuilder content: @escaping (GeometryProxy) -> Content) {}
}

// MARK: Gestures

@MainActor @preconcurrency public protocol Gesture {
    associatedtype Value
}
public struct _Gesture<V>: Gesture { public typealias Value = V }
public struct DragGesture: Gesture {
    public struct Value: Equatable, Sendable {
        public var translation: CGSize
        public var predictedEndTranslation: CGSize
        public var location: CGPoint
        public var startLocation: CGPoint
    }
    public enum CoordinateSpaceKind: Sendable { case local, global }
    public init(minimumDistance: CGFloat = 10) {}
}
extension Gesture {
    public func onChanged(_ action: @escaping (Value) -> Void) -> _Gesture<Value> { _Gesture() }
    public func onEnded(_ action: @escaping (Value) -> Void) -> _Gesture<Value> { _Gesture() }
}

// MARK: Transitions and animation

public struct AnyTransition: Sendable {
    public static let opacity = AnyTransition()
    public static func move(edge: Edge) -> AnyTransition { AnyTransition() }
    public func combined(with other: AnyTransition) -> AnyTransition { self }
}
extension Animation {
    public static func snappy(duration: TimeInterval = 0.5, extraBounce: Double = 0) -> Animation { Animation() }
}

// MARK: Accessibility

public struct AccessibilityActionKind: Sendable { public static let `default` = AccessibilityActionKind(), escape = AccessibilityActionKind(), magicTap = AccessibilityActionKind() }
extension AccessibilityTraits {
    public static let isModal = AccessibilityTraits(rawValue: 8)
}

// MARK: Menus

public protocol MenuStyle {}
public struct _MenuStyle: MenuStyle {}
extension MenuStyle where Self == _MenuStyle {
    public static var button: _MenuStyle { .init() }
    public static var automatic: _MenuStyle { .init() }
}
public struct MenuOrder: Sendable { public static let automatic = MenuOrder(), fixed = MenuOrder(), priority = MenuOrder() }

extension View {
    public func gesture<T: Gesture>(_ gesture: T) -> some View { _V(self) }
    public func transition(_ t: AnyTransition) -> some View { _V(self) }
    public func animation<V: Equatable>(_ animation: Animation?, value: V) -> some View { _V(self) }
    public func animation<V: View>(_ animation: Animation?, @ViewBuilder body: (PlaceholderContentView<Self>) -> V) -> some View { _V(self) }
    public func offset(x: CGFloat = 0, y: CGFloat = 0) -> some View { _V(self) }
    public func shadow(color: Color = Color(white: 0, opacity: 0.33), radius: CGFloat, x: CGFloat = 0, y: CGFloat = 0) -> some View { _V(self) }
    public func allowsHitTesting(_ enabled: Bool) -> some View { _V(self) }
    public func safeAreaPadding(_ edges: Edge.Set = .all, _ length: CGFloat? = nil) -> some View { _V(self) }
    public func accessibilityHint(_ hint: LocalizedStringKey) -> some View { _V(self) }
    @_disfavoredOverload public func accessibilityHint<S: StringProtocol>(_ hint: S) -> some View { _V(self) }
    public func accessibilityHint(_ hint: Text) -> some View { _V(self) }
    public func hidden() -> some View { _V(self) }
    public func gridCellUnsizedAxes(_ axes: Axis.Set) -> some View { _V(self) }
    public func aspectRatio(_ aspectRatio: CGFloat? = nil, contentMode: ContentMode) -> some View { _V(self) }
    public func onGeometryChange<T: Equatable>(for type: T.Type, of transform: @escaping (GeometryProxy) -> T,
                                               action: @escaping (T) -> Void) -> some View { _V(self) }
    public func accessibilityAction(_ actionKind: AccessibilityActionKind = .default, _ handler: @escaping () -> Void) -> some View { _V(self) }
    public func accessibilityAction(named name: Text, _ handler: @escaping () -> Void) -> some View { _V(self) }
    public func menuStyle<S: MenuStyle>(_ style: S) -> some View { _V(self) }
    public func menuOrder(_ order: MenuOrder) -> some View { _V(self) }
}

extension EnvironmentValues {
    public var isEnabled: Bool { get { true } set {} }
}

// MARK: Toolbar (iOS 26)

public struct SpacerSizing: Sendable { public static let fixed = SpacerSizing(), flexible = SpacerSizing() }
public struct ToolbarSpacer: _ToolbarLeaf {
    public init(_ sizing: SpacerSizing = .flexible, placement: ToolbarItemPlacement = .automatic) {}
}
public struct ToolbarDefaultItemKind: Sendable { public static let search = ToolbarDefaultItemKind(), sidebarToggle = ToolbarDefaultItemKind() }
public struct SearchToolbarBehavior: Sendable { public static let automatic = SearchToolbarBehavior(), minimize = SearchToolbarBehavior() }
extension View { public func searchToolbarBehavior(_ behavior: SearchToolbarBehavior) -> some View { _V(self) } }
public struct DefaultToolbarItem: _ToolbarLeaf {
    public init(kind: ToolbarDefaultItemKind, placement: ToolbarItemPlacement = .automatic) {}
}
public struct ToolbarPlacement: Sendable { public static let bottomBar = ToolbarPlacement(), navigationBar = ToolbarPlacement(), tabBar = ToolbarPlacement() }
extension View {
    public func toolbar(_ visibility: Visibility, for bars: ToolbarPlacement...) -> some View { _V(self) }
}
extension Optional: ToolbarContent where Wrapped: ToolbarContent {
    public typealias Body = Never
    @_disfavoredOverload public var body: Never { fatalError() }
}
public struct _ToolbarConditional<T, F>: _ToolbarLeaf {}
extension ToolbarContentBuilder {
    public static func buildIf<C: ToolbarContent>(_ content: C?) -> C? { content }
    public static func buildEither<T: ToolbarContent, F: ToolbarContent>(first: T) -> _ToolbarConditional<T, F> { _ToolbarConditional() }
    public static func buildEither<T: ToolbarContent, F: ToolbarContent>(second: F) -> _ToolbarConditional<T, F> { _ToolbarConditional() }
}

extension UIColor { public convenience init(_ color: Color) { self.init(red: 0, green: 0, blue: 0, alpha: 1) } }
public struct PlaceholderContentView<Value>: View { public var body: Never { fatalError() } }

// MARK: UIKit views in SwiftUI

public struct UIViewRepresentableContext<Representable: UIViewRepresentable> {
    public var coordinator: Representable.Coordinator { fatalError() }
    public var environment: EnvironmentValues { fatalError() }
}
@MainActor @preconcurrency public protocol UIViewRepresentable: View where Body == Never {
    associatedtype UIViewType: UIView
    associatedtype Coordinator = Void
    typealias Context = UIViewRepresentableContext<Self>
    func makeUIView(context: Context) -> UIViewType
    func updateUIView(_ uiView: UIViewType, context: Context)
    func makeCoordinator() -> Coordinator
    func sizeThatFits(_ proposal: ProposedViewSize, uiView: UIViewType, context: Context) -> CGSize?
    static func dismantleUIView(_ uiView: UIViewType, coordinator: Coordinator)
}
extension UIViewRepresentable {
    public var body: Never { fatalError() }
    public func sizeThatFits(_ proposal: ProposedViewSize, uiView: UIViewType, context: Context) -> CGSize? { nil }
    public static func dismantleUIView(_ uiView: UIViewType, coordinator: Coordinator) {}
}
extension UIViewRepresentable where Coordinator == Void {
    public func makeCoordinator() {}
}

// MARK: iPhone Duo (iOS 27.1 SDK; the views reach it when run.sh builds this
// module as the 27.1 SDK's, -user-module-version 8.0.85) — as the 27.1 SDK declares it
// (Xcode 27.1, 27A9269: SwiftUICore's ArrangementView, SwiftUI's
// ToolbarItemAxisBehavior)

@available(iOS 27.1, *)
public struct ArrangementView<Primary: View, Secondary: View>: _Leaf {
    public init(@ViewBuilder primary: () -> Primary, @ViewBuilder secondary: () -> Secondary) {}
}
@available(iOS 27.1, *)
extension View {
    public func splitArrangementLayoutSize(minWidth: CGFloat? = nil, idealWidth: CGFloat? = nil, maxWidth: CGFloat? = nil,
                                           minHeight: CGFloat? = nil, idealHeight: CGFloat? = nil, maxHeight: CGFloat? = nil) -> some View { self }
}
@available(iOS 27.1, *)
public struct ToolbarItemAxisBehavior: Hashable, Sendable {
    public static let automatic = ToolbarItemAxisBehavior(), horizontalOnly = ToolbarItemAxisBehavior(),
        verticalPreferred = ToolbarItemAxisBehavior()
}
public struct _ToolbarAxis<C>: _ToolbarLeaf {}
@available(iOS 27.1, *)
extension ToolbarContent {
    public func axisBehavior(_ behavior: ToolbarItemAxisBehavior) -> some ToolbarContent { _ToolbarAxis<Self>() }
}
extension ToolbarContentBuilder {
    public static func buildLimitedAvailability(_ content: any ToolbarContent) -> some ToolbarContent { _ToolbarTuple(()) }
}
// iOS 27.0 SDK: which items a crowded bar keeps in view
@available(iOS 27.0, *)
public struct ToolbarItemVisibilityPriority: Hashable, Sendable {
    public static let automatic = ToolbarItemVisibilityPriority(), low = ToolbarItemVisibilityPriority(),
        high = ToolbarItemVisibilityPriority()
    init() {}
    public init(lowerThan other: ToolbarItemVisibilityPriority) {}
    public init(higherThan other: ToolbarItemVisibilityPriority) {}
}
public struct _ToolbarPriority<C>: _ToolbarLeaf {}
@available(iOS 27.0, *)
extension ToolbarContent {
    @MainActor public func visibilityPriority(_ priority: ToolbarItemVisibilityPriority) -> some ToolbarContent { _ToolbarPriority<Self>() }
}

public enum ContentMode: Sendable { case fit, fill }

// UIKit view controllers in SwiftUI (the film's player, D419; the app's pickers).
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

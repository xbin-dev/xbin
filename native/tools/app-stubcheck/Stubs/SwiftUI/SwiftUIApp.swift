// The SwiftUI the app uses beyond swiftui-stubcheck's (the renderer's) and
// term-stubcheck's (the terminal's) stubs — declarations from memory of the
// SDK, like the rest of these stubs.
import Observation
import UniformTypeIdentifiers

// Observable objects in the environment.
extension Environment where Value: AnyObject & Observable {
    public init(_ objectType: Value.Type) {}
}
// …and one that may be missing (iOS 17's `init<T>(_:) where Value == T?`): nil there
extension Environment {
    public init<T: AnyObject & Observable>(_ objectType: T.Type) where Value == T? {}
}
extension View {
    public func environment<T: AnyObject & Observable>(_ object: T?) -> some View { _V(self) }
}

@propertyWrapper
public struct SceneStorage<Value>: DynamicProperty {
    public init(wrappedValue: Value, _ key: String) where Value == String {}
    public init(wrappedValue: Value, _ key: String) where Value == Bool {}
    public var wrappedValue: Value { get { fatalError() } nonmutating set {} }
    public var projectedValue: Binding<Value> { fatalError() }
}

@MainActor @preconcurrency
public struct OpenWindowAction {
    public func callAsFunction<D: Decodable & Encodable & Hashable>(value: D) {}
    public func callAsFunction(id: String) {}
}
extension EnvironmentValues {
    public var openWindow: OpenWindowAction { fatalError() }
    public var supportsMultipleWindows: Bool { false }
}

// UIKit view controllers in SwiftUI (views: swiftui-stubcheck's Interaction.swift).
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


extension View {
    public func sheet<Item: Identifiable, Content: View>(item: Binding<Item?>, onDismiss: (() -> Void)? = nil,
                                                        @ViewBuilder content: @escaping (Item) -> Content) -> some View { _V(self) }
    public func fullScreenCover<Item: Identifiable, Content: View>(item: Binding<Item?>, onDismiss: (() -> Void)? = nil,
                                                                  @ViewBuilder content: @escaping (Item) -> Content) -> some View { _V(self) }
    // (zIndex: the renderer's stubs declare it, Modifiers.swift)
    /// (a popover on a regular width, a sheet on a compact one: the agent screen's sign-in menu, D361)
    public func popover<Content: View>(isPresented: Binding<Bool>, arrowEdge: Edge? = nil,
                                       @ViewBuilder content: @escaping () -> Content) -> some View { _V(self) }
    public func blur(radius: CGFloat, opaque: Bool = false) -> some View { _V(self) }
    // Deprecated in the SDK, so a Color (a view and a style) takes the style overload.
    @_disfavoredOverload public func background<V: View>(_ background: V, alignment: Alignment = .center) -> some View { _V(self) }
    public func onOpenURL(perform action: @escaping (URL) -> ()) -> some View { _V(self) }
    public func onContinueUserActivity(_ activityType: String, perform action: @escaping (NSUserActivity) -> ()) -> some View { _V(self) }
    public func userActivity(_ activityType: String, isActive: Bool = true, _ update: @escaping (NSUserActivity) -> ()) -> some View { _V(self) }
    public func onDrag(_ data: @escaping () -> NSItemProvider) -> some View { _V(self) }
    public func searchable(text: Binding<String>, placement: SearchFieldPlacement = .automatic, prompt: LocalizedStringKey) -> some View { _V(self) }
    public func presentationDetents(_ detents: Set<PresentationDetent>, selection: Binding<PresentationDetent>) -> some View { _V(self) }
    public func presentationSizing(_ sizing: some PresentationSizing) -> some View { _V(self) }
    public func handlesExternalEvents(preferring: Set<String>, allowing: Set<String>) -> some View { _V(self) }
    public func interactiveDismissDisabled(_ disabled: Bool = true) -> some View { _V(self) }
    public func fileImporter(isPresented: Binding<Bool>, allowedContentTypes: [UTType], allowsMultipleSelection: Bool,
                             onCompletion: @escaping (Result<[URL], any Error>) -> Void,
                             onCancellation: @escaping () -> Void) -> some View { _V(self) }
    public func confirmationDialog<S: StringProtocol, A: View>(_ title: S, isPresented: Binding<Bool>, titleVisibility: Visibility = .automatic,
                                                             @ViewBuilder actions: () -> A) -> some View { _V(self) }
    @_disfavoredOverload public func alert<S: StringProtocol, A: View>(_ title: S, isPresented: Binding<Bool>, @ViewBuilder actions: () -> A) -> some View { _V(self) }
    @_disfavoredOverload public func alert<S: StringProtocol, A: View, M: View>(_ title: S, isPresented: Binding<Bool>, @ViewBuilder actions: () -> A,
                                                                             @ViewBuilder message: () -> M) -> some View { _V(self) }
}

public struct ShareLink<Label: View>: _Leaf {
    public init(item: String, subject: Text? = nil, message: Text? = nil, @ViewBuilder label: () -> Label) {}
    public init(item: URL, subject: Text? = nil, message: Text? = nil, @ViewBuilder label: () -> Label) {}
}

extension Text {
    public enum DateStyle: Sendable { case time, date, relative, offset, timer }
    public init(_ date: Date, style: DateStyle) {}
}
extension LocalizedStringKey {
    public struct StringInterpolation: StringInterpolationProtocol {
        public init(literalCapacity: Int, interpolationCount: Int) {}
        public mutating func appendLiteral(_ literal: String) {}
        public mutating func appendInterpolation<T>(_ value: T) {}
        public mutating func appendInterpolation(_ date: Date, style: Text.DateStyle) {}
    }
    public init(stringInterpolation: StringInterpolation) {}
}
extension Image {
    public func interpolation(_ i: Interpolation) -> Image { self }
    public enum Interpolation: Sendable { case none, low, medium, high }
}
extension ProgressView where Label == Text, CurrentValueLabel == EmptyView {
    public init(_ titleKey: LocalizedStringKey) {}
}
extension SecureField where Label == Text {
    public init(_ titleKey: LocalizedStringKey, text: Binding<String>) {}
}
extension Color { public static let green = Color(white: 0) }
extension ShapeStyle where Self == Color {
    public static var white: Color { .white }
}
extension ShapeStyle where Self == Material { public static var thinMaterial: Material { .init() } }
public struct BackgroundStyle: ShapeStyle { public init() {} }
extension ShapeStyle where Self == BackgroundStyle { public static var background: BackgroundStyle { .init() } }
public struct LabeledContent<Label: View, Content: View>: _Leaf {}
extension LabeledContent where Label == Text, Content: View {
    public init(_ titleKey: LocalizedStringKey, @ViewBuilder content: () -> Content) {}
}
// Button(_:systemImage:action:): swiftui-stubcheck's Controls.swift
extension ForEach where Content: View {
    public func onMove(perform action: ((IndexSet, Int) -> Void)?) -> some View { _V(self) }
}
extension DisclosureGroup where Label == Text {
    public init(_ titleKey: LocalizedStringKey, isExpanded: Binding<Bool>, @ViewBuilder content: @escaping () -> Content) {}
}
extension DisclosureGroup {
    public init(@ViewBuilder content: @escaping () -> Content, @ViewBuilder label: () -> Label) {}
}
extension SearchFieldPlacement {
    public enum NavigationBarDrawerDisplayMode: Sendable { case automatic, always }
    public static func navigationBarDrawer(displayMode: NavigationBarDrawerDisplayMode) -> SearchFieldPlacement { .automatic }
}

// The onboarding (Shell/Onboarding.swift): the busy overlay's words, the
// xbin mark drawn as shapes.
extension ProgressView where Label == Text, CurrentValueLabel == EmptyView {
    @_disfavoredOverload public init<S: StringProtocol>(_ title: S) {}
}
extension Color {
    public init(red: Double, green: Double, blue: Double, opacity: Double = 1) { self.init(white: 0) }
}
public struct Path: Shape {
    nonisolated public init() {}
    nonisolated public mutating func move(to point: CGPoint) {}
    nonisolated public mutating func addLine(to point: CGPoint) {}
    nonisolated public mutating func addArc(center: CGPoint, radius: CGFloat, startAngle: Angle, endAngle: Angle, clockwise: Bool) {}
    nonisolated public mutating func addEllipse(in rect: CGRect) {}
    nonisolated public mutating func addRect(_ rect: CGRect) {}
    nonisolated public mutating func addCurve(to end: CGPoint, control1: CGPoint, control2: CGPoint) {}
    nonisolated public mutating func addQuadCurve(to end: CGPoint, control: CGPoint) {}
    nonisolated public mutating func closeSubpath() {}
}
// The brand mark (Shell/BrandMark.swift): an even-odd fill, a fixed aspect.
extension Shape {
    public func fill<S: ShapeStyle>(_ content: S, style: FillStyle) -> some View { _V(self) }
}
public enum ContentMode: Sendable { case fit, fill }
extension View {
    public func aspectRatio(_ aspectRatio: CGFloat? = nil, contentMode: ContentMode) -> some View { _V(self) }
    // A window's appearance (Shell/RootView.swift, D185).
    public func preferredColorScheme(_ colorScheme: ColorScheme?) -> some View { _V(self) }
}

// "Ask for changes…"'s field (Shell/AgentDecide.swift, D269): Return is a new line.
public struct TextEditor: _Leaf {
    public init(text: Binding<String>) {}
}

// The panels, Home and the screens (Shell/PanelStack.swift, Shell/Screens).
extension TextField where Label == Text {
    public init(_ titleKey: LocalizedStringKey, text: Binding<String>, prompt: Text?) {}
}
// String titles — the SDK's StringProtocol overloads (Settings → Coding agents and Sign-ins, D340)
extension TextField where Label == Text {
    @_disfavoredOverload public init<S: StringProtocol>(_ title: S, text: Binding<String>) {}
}
extension SecureField where Label == Text {
    @_disfavoredOverload public init<S: StringProtocol>(_ title: S, text: Binding<String>) {}
}
extension LabeledContent where Label == Text, Content: View {
    @_disfavoredOverload public init<S: StringProtocol>(_ title: S, @ViewBuilder content: () -> Content) {}
}
extension LabeledContent {
    public init(@ViewBuilder content: () -> Content, @ViewBuilder label: () -> Label) {}
}
// a value-pushing link (Settings' own pages, D340)
extension NavigationLink where Destination == Never {
    public init<P: Hashable>(value: P?, @ViewBuilder label: () -> Label) {}
}
extension Text {
    public enum Case: Sendable { case uppercase, lowercase }
}
extension View {
    public func textCase(_ textCase: Text.Case?) -> some View { _V(self) }
}
extension View {
    public func accessibilityValue(_ value: Text) -> some View { _V(self) }
    public func accessibilityAction(_ handler: @escaping () -> Void) -> some View { _V(self) }
    public func symbolRenderingMode(_ mode: SymbolRenderingMode?) -> some View { _V(self) }
}
public struct SymbolRenderingMode: Sendable {
    public static let monochrome = SymbolRenderingMode(), hierarchical = SymbolRenderingMode(), palette = SymbolRenderingMode()
}
extension Image {
    public func symbolRenderingMode(_ mode: SymbolRenderingMode?) -> Image { self }
}
public enum EditMode: Sendable, Hashable { case inactive, transient, active }
extension EnvironmentValues {
    public var editMode: Binding<EditMode>? { get { nil } set {} }
    public var defaultMinListRowHeight: CGFloat { get { 44 } set {} }
    public var displayScale: CGFloat { get { 3 } set {} }
}
// Compact lists (Shell/Screens/HomeView.swift, D128): the sidebar style
// and its foldable sections.
extension ListStyle where Self == _ListStyle {
    public static var sidebar: _ListStyle { .init() }
}
extension Section where Parent: View, Content: View, Footer == EmptyView {
    public init(isExpanded: Binding<Bool>, @ViewBuilder content: () -> Content, @ViewBuilder header: () -> Parent) {}
}
extension MutableCollection where Self: RangeReplaceableCollection {
    public mutating func move(fromOffsets source: IndexSet, toOffset destination: Int) {}
}
extension Animation {
    public static func smooth(duration: TimeInterval = 0.5, extraBounce: Double = 0) -> Animation { Animation() }
}
public enum AnimationCompletionCriteria: Sendable { case logicallyComplete, removed }
public func withAnimation<Result>(_ animation: Animation? = .default, completionCriteria: AnimationCompletionCriteria = .logicallyComplete,
                                  _ body: () throws -> Result, completion: @escaping () -> Void) rethrows -> Result { try body() }
public struct Transaction {
    public init() {}
    public init(animation: Animation?) {}
    public var animation: Animation?
    public var disablesAnimations = false
}
public func withTransaction<Result>(_ transaction: Transaction, _ body: () throws -> Result) rethrows -> Result { try body() }
extension Animation {
    public static func linear(duration: TimeInterval) -> Animation { Animation() }
    public func delay(_ delay: TimeInterval) -> Animation { self }
}

// A tile's sessions screen (D132): the tab strip scrolls to the tab in
// front (ScrollViewReader: in the renderer's stubs since D189) and takes a
// swipe beside its own scrolling.
extension View {
    public func simultaneousGesture<T: Gesture>(_ gesture: T) -> some View { _V(self) }
}
extension ContentUnavailableView where Label == SwiftUI.Label<Text, Image>, Description == Text?, Actions == EmptyView {
    @_disfavoredOverload public init<S: StringProtocol>(_ title: S, systemImage name: String, description: Text? = nil) {}
}
// a search's "no results" (HomeView)
extension ContentUnavailableView where Label == SearchUnavailableContent.Label, Description == SearchUnavailableContent.Description, Actions == SearchUnavailableContent.Actions {
    public static func search(text: String) -> Self { fatalError() }
}
public enum SearchUnavailableContent {
    public struct Label: _Leaf {}
    public struct Description: _Leaf {}
    public struct Actions: _Leaf {}
}

// xbind's partitions page (Shell/XbindPageScreen.swift, D181): its load
// progress as a bar, as a tile page's (Tiles/TileScreens.swift).
public protocol ProgressViewStyle {}
public struct _ProgressViewStyle: ProgressViewStyle {}
extension ProgressViewStyle where Self == _ProgressViewStyle {
    public static var linear: _ProgressViewStyle { .init() }
    public static var circular: _ProgressViewStyle { .init() }
}
extension View {
    public func progressViewStyle<S: ProgressViewStyle>(_ style: S) -> some View { _V(self) }
}
// …and its bar following the page's colour and scheme (ToolbarPlacement:
// term-stubcheck's SwiftUITerm.swift).
extension View {
    public func toolbarBackground<S: ShapeStyle>(_ style: S, for bars: ToolbarPlacement...) -> some View { _V(self) }
    public func toolbarBackgroundVisibility(_ visibility: Visibility, for bars: ToolbarPlacement...) -> some View { _V(self) }
    public func toolbarColorScheme(_ colorScheme: ColorScheme?, for bars: ToolbarPlacement...) -> some View { _V(self) }
}

// A layout chosen at run time (the workspace agent's sheets stack their
// rows and buttons at accessibility sizes, D233): AnyLayout over the two
// stack layouts, called with content as the SDK's are.
public struct VStackLayout: Sendable {
    public init(alignment: HorizontalAlignment = .center, spacing: CGFloat? = nil) {}
}
public struct HStackLayout: Sendable {
    public init(alignment: VerticalAlignment = .center, spacing: CGFloat? = nil) {}
}
public struct AnyLayout: Sendable {
    public init(_ layout: VStackLayout) {}
    public init(_ layout: HStackLayout) {}
    public func callAsFunction<V: View>(@ViewBuilder _ content: () -> V) -> some View { content() }
}

// The workspace agent's sheet (D233): a drag indicator, and a medium detent
// that leaves what is behind it usable.
public struct PresentationBackgroundInteraction: Sendable {
    public static let automatic = PresentationBackgroundInteraction(), enabled = PresentationBackgroundInteraction(),
        disabled = PresentationBackgroundInteraction()
    public static func enabled(upThrough detent: PresentationDetent) -> PresentationBackgroundInteraction { PresentationBackgroundInteraction() }
}
extension View {
    public func presentationDragIndicator(_ visibility: Visibility) -> some View { _V(self) }
    public func presentationBackgroundInteraction(_ interaction: PresentationBackgroundInteraction) -> some View { _V(self) }
}

// A hint as Text (the workspace agent's armed controls say "Available in a
// moment" while they are not; D233): in the shared stubs since the
// renderer's kit uses it too (swiftui-stubcheck, D350).

// A sheet's size where sheets are cards (iOS 18): the app's grant sheets ask for a page at accessibility sizes.
public protocol PresentationSizing {}
public struct PagePresentationSizing: PresentationSizing {}
extension PresentationSizing where Self == PagePresentationSizing {
    public static var page: PagePresentationSizing { PagePresentationSizing() }
}

// A tile's agent note (D301, Shell/Screens/TileAgentStrip.swift): the
// first of its layouts that fits, a repeating animation, and VoiceOver
// told when the note comes.
// (ViewThatFits: swiftui-stubcheck's Controls.swift — the renderer draws one too)
// (Animation's easeInOut and repeatForever: swiftui-stubcheck's State.swift, D324)
public protocol AccessibilityNotification {}
extension AccessibilityNotification {
    @MainActor public func post() {}
}
public struct _AccessibilityAnnouncement: AccessibilityNotification {
    public init(_ announcement: String) {}
}
extension AccessibilityNotification where Self == _AccessibilityAnnouncement {
    public typealias Announcement = _AccessibilityAnnouncement
}

// A decided plan's table on the agent's card (D337, App/Shell/AgentCards.swift): a grid aligned on the first text
// baseline, and a Layout's own first baseline from its first subview's dimensions.
// (Alignment.leadingFirstTextBaseline: in the shared stubs, as the renderer's agenda uses it, D350)
public struct ViewDimensions {
    public var width: CGFloat { 0 }
    public var height: CGFloat { 0 }
    public subscript(guide: VerticalAlignment) -> CGFloat { 0 }
    public subscript(guide: HorizontalAlignment) -> CGFloat { 0 }
}
extension LayoutSubview {
    public func dimensions(in proposal: ProposedViewSize) -> ViewDimensions { ViewDimensions() }
}

// Stepper (the mobile screen's list editor, D348): the SDK's
// init(label:onIncrement:onDecrement:onEditingChanged:).
public struct Stepper<Label: View>: _Leaf {
    public init(@ViewBuilder label: () -> Label, onIncrement: (() -> Void)?, onDecrement: (() -> Void)?,
                onEditingChanged: @escaping (Bool) -> Void = { _ in }) {}
}

// A press, then a drag (the mobile screen's grid editor, D348): the SDK's
// LongPressGesture, SequenceGesture and Gesture.sequenced(before:).
public struct LongPressGesture: Gesture {
    public typealias Value = Bool
    public init(minimumDuration: Double = 0.5, maximumDistance: CGFloat = 10) {}
}
public struct SequenceGesture<First: Gesture, Second: Gesture>: Gesture {
    public enum Value {
        case first(First.Value)
        case second(First.Value, Second.Value?)
    }
}
extension Gesture {
    public func sequenced<Other: Gesture>(before other: Other) -> SequenceGesture<Self, Other> { SequenceGesture() }
}

// The agent screen's sign-in menu, as big as what it holds (D361): a sheet's
// detent of a height, a scroll view that bounces only when it scrolls, and
// the safe-area insets it reads.
extension PresentationDetent {
    public static func height(_ height: CGFloat) -> PresentationDetent { .medium }
}
public struct ScrollBounceBehavior: Sendable {
    public static let automatic = ScrollBounceBehavior(), always = ScrollBounceBehavior(), basedOnSize = ScrollBounceBehavior()
}
extension View {
    public func scrollBounceBehavior(_ behavior: ScrollBounceBehavior, axes: Axis.Set = [.vertical]) -> some View { _V(self) }
}
extension EdgeInsets {
    public var top: CGFloat { 0 }
    public var leading: CGFloat { 0 }
    public var bottom: CGFloat { 0 }
    public var trailing: CGFloat { 0 }
}

// A workflow's card (Agent/AgentFlow*.swift): an agent's mark stands on the
// line of its name, a part is drawn again when its values changed, a glyph
// inside a line of text.
extension View {
    public func alignmentGuide(_ g: VerticalAlignment, computeValue: @escaping (ViewDimensions) -> CGFloat) -> some View { _V(self) }
}
extension View where Self: Equatable {
    public func equatable() -> some View { _V(self) }
}
extension View {
    public func padding(_ insets: EdgeInsets) -> some View { _V(self) }
}
extension Text {
    public init(_ image: Image) {}
}

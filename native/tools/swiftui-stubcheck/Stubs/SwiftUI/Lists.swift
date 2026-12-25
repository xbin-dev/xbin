import Foundation

// Lists whose rows are picked, dragged and indexed, their edit mode and guides (D419: the renderer's
// ListSelection.swift, RowFull.swift, Separator.swift; the app's screens use some too).

public enum EditMode: Sendable, Hashable {
    case inactive, transient, active
    public var isEditing: Bool { self != .inactive }
}

extension EnvironmentValues {
    public var editMode: Binding<EditMode>? { get { nil } set {} }
    public var defaultMinListRowHeight: CGFloat { get { 0 } set {} }
}

extension List {
    public init(selection: Binding<Set<SelectionValue>>?, @ViewBuilder content: () -> Content) {}
}

@MainActor @preconcurrency
public protocol DynamicViewContent: View {}
extension ForEach: DynamicViewContent where Content: View {}
extension DynamicViewContent {
    public func onMove(perform action: Optional<(IndexSet, Int) -> Void>) -> some DynamicViewContent { ForEach<[Int], Int, EmptyView>(_stub: ()) }
}

public enum TimelineScheduleMode: Sendable { case normal, lowFrequency }

public struct ViewDimensions {
    public var width: CGFloat { 0 }
    public var height: CGFloat { 0 }
    public subscript(guide: HorizontalAlignment) -> CGFloat { 0 }
    public subscript(guide: VerticalAlignment) -> CGFloat { 0 }
}
extension HorizontalAlignment {
    public static let listRowSeparatorLeading = HorizontalAlignment()
}

extension View {
    public func textCase(_ textCase: Text.Case?) -> some View { _V(self) }
    public func selectionDisabled(_ isDisabled: Bool = true) -> some View { _V(self) }
    public func moveDisabled(_ isDisabled: Bool) -> some View { _V(self) }
    public func sectionIndexLabel(_ label: Text?) -> some View { _V(self) }
    public func listRowInsets(_ edges: Edge.Set = .all, _ length: CGFloat?) -> some View { _V(self) }
    public func alignmentGuide(_ g: HorizontalAlignment, computeValue: @escaping @Sendable (ViewDimensions) -> CGFloat) -> some View { _V(self) }
    public func accessibilityActions<Content: View>(@ViewBuilder _ content: () -> Content) -> some View { _V(self) }
    public func accessibilitySortPriority(_ sortPriority: Double) -> some View { _V(self) }
}

extension Text {
    public enum Case: Sendable { case uppercase, lowercase }
}

extension AnyTransition {
    public static var identity: AnyTransition { fatalError() }
}

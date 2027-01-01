import Foundation

// What floats over a screen's end (a dock, a composer's box: D425, D426) uses
// of SwiftUI beyond the rest: masks, a fade, VoiceOver's own focus.

public struct LinearGradient: ShapeStyle, View {
    public init(colors: [Color], startPoint: UnitPoint, endPoint: UnitPoint) {}
    public var body: Never { fatalError() }
}
extension Text { public func strikethrough(_ isActive: Bool = true, color: Color? = nil) -> Text { self } }

extension UnitPoint {
    public static let leading = UnitPoint(), trailing = UnitPoint()
}

@propertyWrapper
public struct AccessibilityFocusState<Value: Hashable>: DynamicProperty {
    public init() where Value == Bool {}
    public init<T: Hashable>() where Value == T? {}
    public var wrappedValue: Value { get { fatalError() } nonmutating set {} }
    public var projectedValue: Binding { Binding() }
    public struct Binding {}
}

extension Glass { public func tint(_ color: Color?) -> Glass { self } }

extension View {
    public func mask<M: View>(alignment: Alignment = .center, @ViewBuilder _ mask: () -> M) -> some View { _V(self) }
    public func accessibilityFocused(_ condition: AccessibilityFocusState<Bool>.Binding) -> some View { _V(self) }
    public func accessibilityFocused<Value: Hashable>(_ binding: AccessibilityFocusState<Value>.Binding, equals value: Value) -> some View { _V(self) }
    public func scrollClipDisabled(_ disabled: Bool = true) -> some View { _V(self) }
}

// A Layout that knows its parts by a value they carry.
public protocol LayoutValueKey {
    associatedtype Value
    static var defaultValue: Value { get }
}
extension LayoutSubview { public subscript<K: LayoutValueKey>(key: K.Type) -> K.Value { K.defaultValue } }
extension View {
    public func layoutValue<K: LayoutValueKey>(key: K.Type, value: K.Value) -> some View { _V(self) }
    public func scaleEffect(x: CGFloat = 1, y: CGFloat = 1, anchor: UnitPoint = .center) -> some View { _V(self) }
}
extension AnyTransition { public static func offset(x: CGFloat = 0, y: CGFloat = 0) -> AnyTransition { AnyTransition() } }

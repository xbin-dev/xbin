import Foundation
import UIKit

// A message's long press and swipe (rev 4): UIKit's recognizers in SwiftUI
// (iOS 18), a menu's row of pictures, VoiceOver's actions.

public struct UIGestureRecognizerRepresentableCoordinateSpaceConverter {
    public var localLocation: CGPoint { .zero }
    public var localTranslation: CGPoint? { nil }
    public var localVelocity: CGPoint? { nil }
}
public struct UIGestureRecognizerRepresentableContext<Representable: UIGestureRecognizerRepresentable> {
    public var coordinator: Representable.Coordinator { fatalError() }
    public var converter: UIGestureRecognizerRepresentableCoordinateSpaceConverter { .init() }
}
@preconcurrency @MainActor public protocol UIGestureRecognizerRepresentable {
    associatedtype UIGestureRecognizerType: UIGestureRecognizer
    associatedtype Coordinator = Void
    typealias Context = UIGestureRecognizerRepresentableContext<Self>
    typealias CoordinateSpaceConverter = UIGestureRecognizerRepresentableCoordinateSpaceConverter
    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator
    func makeUIGestureRecognizer(context: Context) -> UIGestureRecognizerType
    func updateUIGestureRecognizer(_ recognizer: UIGestureRecognizerType, context: Context)
    func handleUIGestureRecognizerAction(_ recognizer: UIGestureRecognizerType, context: Context)
}
extension UIGestureRecognizerRepresentable {
    public func updateUIGestureRecognizer(_ recognizer: UIGestureRecognizerType, context: Context) {}
    public func handleUIGestureRecognizerAction(_ recognizer: UIGestureRecognizerType, context: Context) {}
}
extension UIGestureRecognizerRepresentable where Coordinator == Void {
    public func makeCoordinator(converter: CoordinateSpaceConverter) {}
}

public struct ControlGroup<Content: View>: _Leaf { public init(@ViewBuilder content: () -> Content) {} }
@MainActor @preconcurrency public protocol ControlGroupStyle {}
public struct PaletteControlGroupStyle: ControlGroupStyle { nonisolated public init() {} }
extension ControlGroupStyle where Self == PaletteControlGroupStyle { public static var palette: PaletteControlGroupStyle { .init() } }

public struct ContentShapeKinds: OptionSet, Sendable {
    public let rawValue: Int
    public init(rawValue: Int) { self.rawValue = rawValue }
    public static let interaction = ContentShapeKinds(rawValue: 1), contextMenuPreview = ContentShapeKinds(rawValue: 2)
}

public struct MenuActionDismissBehavior: Sendable, Equatable {
    public static let automatic = MenuActionDismissBehavior(), enabled = MenuActionDismissBehavior(), disabled = MenuActionDismissBehavior()
}

extension View {
    public func menuActionDismissBehavior(_ behavior: MenuActionDismissBehavior) -> some View { _V(self) }
    public func gesture(_ representable: some UIGestureRecognizerRepresentable) -> some View { _V(self) }
    public func controlGroupStyle<S: ControlGroupStyle>(_ style: S) -> some View { _V(self) }
    public func contentShape<S: Shape>(_ kind: ContentShapeKinds, _ shape: S, eoFill: Bool = false) -> some View { _V(self) }
    public func accessibilityActions<Content: View>(@ViewBuilder _ content: () -> Content) -> some View { _V(self) }
}

extension Rectangle { public func inset(by amount: CGFloat) -> some Shape { self } }

extension ScrollGeometry { public var contentInsets: EdgeInsets { EdgeInsets() } }
extension EdgeInsets {
    public var top: CGFloat { 0 }
    public var leading: CGFloat { 0 }
    public var bottom: CGFloat { 0 }
    public var trailing: CGFloat { 0 }
}

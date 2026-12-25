@_exported import CoreLocation
import SwiftUI

// MapKit for SwiftUI as the renderer uses it (D419, MapNode.swift), as the
// iOS 27.2 SDK declares it.
public struct MKCoordinateSpan: Sendable { public init(latitudeDelta: Double, longitudeDelta: Double) {} }
public struct MKCoordinateRegion: Sendable { public init(center: CLLocationCoordinate2D, span: MKCoordinateSpan) {} }
public final class MKAddress: NSObject {}
public final class MKMapItem: NSObject {
    public init(location: CLLocation, address: MKAddress?) {}
    public var name: String?
    @discardableResult public func openInMaps(launchOptions: [String: Any]? = nil) -> Bool { true }
}
public struct MapCameraPosition: Equatable, Sendable { public static func region(_ region: MKCoordinateRegion) -> MapCameraPosition { MapCameraPosition() } }
public struct MapInteractionModes: OptionSet, Sendable {
    public let rawValue: Int
    public init(rawValue: Int) { self.rawValue = rawValue }
    public static let pan = MapInteractionModes(rawValue: 1), zoom = MapInteractionModes(rawValue: 2), all = MapInteractionModes(rawValue: 15)
}
@MainActor public protocol MapContent {}
@resultBuilder public struct MapContentBuilder { @MainActor public static func buildBlock<C: MapContent>(_ c: C) -> C { c } }
@MainActor @preconcurrency public struct Annotation<Label: View, Content: View>: MapContent {
    public init<S: StringProtocol>(_ title: S, coordinate: CLLocationCoordinate2D, anchor: UnitPoint = .center, @ViewBuilder content: () -> Content) where Label == Text {}
}
extension ForEach: MapContent where Content: MapContent {
    public init(_ data: Data, @MapContentBuilder content: @escaping (Data.Element) -> Content) where Data.Element: Identifiable, ID == Data.Element.ID { fatalError() }
}
public struct MapContentView<C: MapContent>: View { public var body: some View { EmptyView() } }
public struct Map<Content: View>: View {
    public var body: some View { EmptyView() }
    public init<C: MapContent>(position: Binding<MapCameraPosition>, interactionModes: MapInteractionModes = .all, @MapContentBuilder content: () -> C) where Content == MapContentView<C> {}
}

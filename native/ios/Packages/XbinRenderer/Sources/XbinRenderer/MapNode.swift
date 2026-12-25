#if canImport(UIKit)
import CoreLocation
import MapKit
import SwiftUI
import XbinCore
import XbinRendererModel

/// `map` (D419): places on Apple Maps' tiles, all of them in the frame
/// (``MapFit``). It stands still unless the tile lets it move. A tapped place
/// is the tile's to answer; without a listener it offers Apple Maps. Where the
/// person is, is neither asked nor shown.
struct MapNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        let p = node.props
        let places = MapPlace.list(p)
        Group {
            if let fit = MapFit(places), cx?.options.maps == false {
                PlacesPlate(places: places, fit: fit)
            } else if let fit = MapFit(places) {
                PlacesMap(places: places, region: fit.region, interactive: p.bool("interactive"),
                          tap: cx?.action(node, "tap") { (id: String) in ["id": .string(id)] })
            } else {
                Rectangle().fill(XbinColor.fill)
                    .overlay { Image(systemName: "map").foregroundStyle(XbinColor.muted) }
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel("Map")
            }
        }
        .frame(maxWidth: .infinity)
        .frame(height: CGFloat((XbinHeight(p.string("height")) ?? .m).points))
        .clipShape(.xbinPlate)
        .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1).allowsHitTesting(false) }
    }
}

private struct PlacesMap: View {
    let places: [MapPlace]
    let interactive: Bool
    let tap: (@MainActor (String) -> Void)?
    private let region: MKCoordinateRegion
    @State private var camera: MapCameraPosition

    init(places: [MapPlace], region r: (latitude: Double, longitude: Double, latitudeSpan: Double, longitudeSpan: Double),
         interactive: Bool, tap: (@MainActor (String) -> Void)?) {
        self.places = places
        self.interactive = interactive
        self.tap = tap
        region = MKCoordinateRegion(center: CLLocationCoordinate2D(latitude: r.latitude, longitude: r.longitude),
                                    span: MKCoordinateSpan(latitudeDelta: r.latitudeSpan, longitudeDelta: r.longitudeSpan))
        _camera = State(initialValue: .region(region))
    }

    var body: some View {
        Map(position: $camera, interactionModes: interactive ? [.pan, .zoom] : []) {
            ForEach(places) { p in
                Annotation(p.title, coordinate: CLLocationCoordinate2D(latitude: p.latitude, longitude: p.longitude)) {
                    PlaceMark(place: p, tap: tap)
                }
            }
        }
        .onChange(of: places) { _, _ in camera = .region(region) } // other places: the frame is theirs
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Map")
    }
}

/// The places where they lie, on nothing (``XbinRenderOptions/maps``).
private struct PlacesPlate: View {
    let places: [MapPlace]
    let fit: MapFit

    var body: some View {
        GeometryReader { g in
            Rectangle().fill(XbinColor.surface2)
            ForEach(places) { p in
                let at = fit.point(p, width: Double(g.size.width), height: Double(g.size.height))
                PlaceMark(place: p, tap: nil).position(x: CGFloat(at.x), y: CGFloat(at.y))
            }
        }
    }
}

/// A place: a plate in its tone with its icon.
private struct PlaceMark: View {
    let place: MapPlace
    let tap: (@MainActor (String) -> Void)?

    var body: some View {
        Group {
            if let tap {
                Button { tap(place.placeID) } label: { plate }
            } else {
                Menu {
                    Button("Open in Maps", systemImage: "map") { open() }
                } label: { plate }
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(verbatim: place.title.isEmpty ? "Place" : place.title))
        .accessibilityIdentifier("place:\(place.placeID)")
    }

    private var plate: some View {
        Image(systemName: XbinIcons.symbol(place.icon) ?? "mappin")
            .font(.system(size: 14, weight: .semibold))
            .foregroundStyle(XbinColor.surface)
            .frame(width: 28, height: 28)
            .background(place.tone.map(XbinColor.tone) ?? XbinColor.accentText, in: .xbinPlate)
            .padding(2)
            .background(XbinColor.surface, in: .xbinPlate)
            .frame(width: 44, height: 44)
            .contentShape(Rectangle())
    }

    private func open() {
        let item = MKMapItem(location: CLLocation(latitude: place.latitude, longitude: place.longitude), address: nil)
        item.name = place.title.isEmpty ? nil : place.title
        item.openInMaps()
    }
}
#endif

import Foundation
import XbinCore

/// A place on a `map` (D419).
public struct MapPlace: Sendable, Equatable, Identifiable {
    /// Its place in the list, a key of its own even where two share an `id`.
    public var index: Int
    /// What `tap` says.
    public var placeID: String
    public var latitude: Double
    public var longitude: Double
    public var title: String
    public var icon: String?
    public var tone: XbinTone?

    public var id: String { "\(index) \(placeID)" }

    public init(index: Int = 0, placeID: String = "", latitude: Double, longitude: Double, title: String = "", icon: String? = nil, tone: XbinTone? = nil) {
        self.index = index
        self.placeID = placeID
        self.latitude = latitude
        self.longitude = longitude
        self.title = title
        self.icon = icon
        self.tone = tone
    }

    /// The places that are on Earth.
    public static func list(_ p: Props) -> [MapPlace] {
        p.objects("markers").enumerated().compactMap { i, o in
            let q = Props(o)
            guard let lat = q.number("lat"), let lon = q.number("lon"), abs(lat) <= 90, abs(lon) <= 180 else { return nil }
            return MapPlace(index: i, placeID: q.nonEmpty("id") ?? "\(i)", latitude: lat, longitude: lon, title: q.string("title") ?? "",
                            icon: q.nonEmpty("icon"), tone: q.tone())
        }
    }
}

/// The frame round a map's places, with room round them (web/xb/
/// media-format.js `mapFit`; native/spec/media-vectors.json holds both). On
/// the world as a square of side 1 (Web Mercator): x from the date line
/// east, y from 85° north down.
public struct MapFit: Sendable, Equatable {
    /// Its middle and its size.
    public var x: Double
    public var y: Double
    public var width: Double
    public var height: Double

    static let edge = 85.05112878
    /// It is this much wider and taller than the places…
    static let room = 1.4
    /// …and never closer than about 1.6 km across the equator.
    static let nearest = 0.00004

    /// Nil without a place.
    public init?(_ places: [MapPlace]) {
        guard !places.isEmpty else { return nil }
        // the shortest way round that holds them all: it begins after the widest gap
        let xs = places.map { Self.unitX($0.longitude) }.sorted()
        var from = xs[0], gap = xs[0] + 1 - xs[xs.count - 1]
        for i in 1..<max(1, xs.count) where i < xs.count && xs[i] - xs[i - 1] > gap { (gap, from) = (xs[i] - xs[i - 1], xs[i]) }
        let ys = places.map { Self.unitY($0.latitude) }
        let top = ys.min()!, tall = ys.max()! - top, wide = 1 - gap
        let middle = from + wide / 2
        x = middle >= 1 ? middle - 1 : middle
        y = top + tall / 2
        width = min(1, max(Self.nearest, wide * Self.room))
        height = min(1, max(Self.nearest, tall * Self.room))
    }

    static func unitX(_ lon: Double) -> Double { (lon + 180) / 360 }
    static func unitY(_ lat: Double) -> Double {
        let r = max(-edge, min(edge, lat)) * .pi / 180
        return 0.5 - log(tan(.pi / 4 + r / 2)) / (2 * .pi)
    }
    static func latitude(_ y: Double) -> Double { atan(sinh(.pi * (1 - 2 * min(1, max(0, y))))) * 180 / .pi }

    /// MapKit's region: the middle and the spans, in degrees. (Its map takes
    /// the middle latitude halfway between the edges', not the square's.)
    public var region: (latitude: Double, longitude: Double, latitudeSpan: Double, longitudeSpan: Double) {
        let north = Self.latitude(y - height / 2), south = Self.latitude(y + height / 2)
        return ((north + south) / 2, x * 360 - 180, max(0.0001, north - south), min(360, width * 360))
    }

    /// Where a place lies in a box of this size.
    public func point(_ p: MapPlace, width w: Double, height h: Double) -> (x: Double, y: Double) {
        let scale = min(w / width, h / height)
        var dx = Self.unitX(p.longitude) - x
        dx -= dx.rounded() // the near side of the date line
        return (w / 2 + dx * scale, h / 2 + (Self.unitY(p.latitude) - y) * scale)
    }
}

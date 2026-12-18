import Foundation

/// A tile's icon (D368, D369; docs/protocol/tiles.md §Tile icons): the square
/// plate xbind serves as a PNG it encoded itself, at ten fixed sizes, under a
/// URL that never changes while the icon doesn't (`v=` names the row's
/// `iconImage`). The web's element is `web/bx-tile-icon.js`; this is its
/// URL arithmetic, held to the same cases (TileIconTests).
///
/// How the app draws it (TilePlate): edge to edge, square, never tinted or
/// recoloured; a grey square of the same size while it loads; a switched-off
/// tile dimmed by opacity; the app's glyph only where the row has no
/// `iconImage` (``state(_:)`` `.none`).
public enum TileIcon {
    /// The sizes xbind serves, in pixels.
    public static let sizes = [16, 24, 32, 48, 64, 96, 128, 180, 256, 512]

    /// The smallest served size at least `px` (512 above it).
    public static func servedSize(_ px: Double) -> Int {
        let want = Int(max(0, px).rounded(.up))
        return sizes.first { $0 >= want } ?? sizes[sizes.count - 1]
    }

    /// The pixels to ask for a plate drawn `points` wide on a screen of
    /// `scale` pixels a point.
    public static func pixels(points: Double, scale: Double) -> Int { servedSize(points * max(1, scale)) }

    /// `GET /api/xbin/tile-icon?tile=<t>&size=<n>[&ground=night]&v=<tag>`
    /// for a plate `px` pixels wide — the web's `tileIconSrc` (the tile's
    /// slashes kept, everything else as `encodeURIComponent` leaves it).
    public static func path(tile: String, px: Double, tag: String, night: Bool) -> String {
        let g = night ? "&ground=night" : ""
        return "/api/xbin/tile-icon?tile=\(enc(tile))&size=\(servedSize(px))\(g)&v=\(enc(tag))"
    }

    /// What a place shows for a tile: the plate (its tag), or — a row
    /// without `iconImage` (not listed, an xbind before icons) — `.none`,
    /// the app's glyph as before.
    public enum State: Equatable, Sendable {
        case plate(tag: String)
        case none
    }

    public static func state(_ tile: TileInfo?) -> State {
        guard let tag = tile?.iconImage else { return .none }
        return .plate(tag: tag)
    }

    /// The row's tag as the server sent it, if it is one (32 hex today; any
    /// short token of URL-safe characters is taken as is).
    public static func validTag(_ s: String) -> String? {
        guard !s.isEmpty, s.count <= 128, s.unicodeScalars.allSatisfy({ tagChars.contains($0) }) else { return nil }
        return s
    }

    /// The listed tile a path belongs to: itself, else the nearest listed
    /// parent (a sub-path window `apps/x/compose` is `apps/x`'s) — the web's
    /// `tileIconTag` walk.
    public static func owner(_ path: String, in find: (String) -> TileInfo?) -> TileInfo? {
        var p = path
        while true {
            if let t = find(p) { return t }
            guard let i = p.lastIndex(of: "/"), i > p.startIndex else { return nil }
            p = String(p[..<i])
        }
    }

    // encodeURIComponent's unreserved set, and the slash the web puts back
    private static let unreserved = CharacterSet(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.!~*'()/")
    private static let tagChars = CharacterSet(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.")

    static func enc(_ s: String) -> String {
        s.addingPercentEncoding(withAllowedCharacters: unreserved) ?? ""
    }
}

import XbinCore

/// The box a picture is drawn in (D416): made before the picture is there,
/// from what the tile says of it, and the same once it is — what comes is
/// fitted into the box, never the box to what comes.
public enum PictureBox: Equatable, Sendable {
    /// Its `height` token: as wide as there is room.
    case tall(Double)
    /// The picture's own shape (rev 2: `w`, `h`): as wide as there is room,
    /// never wider than the picture's pixels are points.
    case shape(width: Double, height: Double)

    /// The box of an image whose size nobody told: it stays.
    public static let plate = PictureBox.tall(160)

    public init(height: XbinHeight?, w: Double?, h: Double?) {
        if let height {
            self = .tall(height.points)
        } else if let w, let h, w >= 1, h >= 1 {
            self = .shape(width: w, height: h)
        } else {
            self = .plate
        }
    }

    /// The box where `width` points are free.
    public func size(in width: Double) -> (width: Double, height: Double) {
        switch self {
        case .tall(let h): return (width, h)
        case .shape(let w, let h): return (min(width, w), min(width, w) * h / w)
        }
    }

    /// A message's thumbnail: at most `maxHeight` tall and 220 points wide,
    /// in the picture's shape (a panorama cropped to 2:1), never enlarged;
    /// 4:3 of three quarters of that height, and staying so, where its size
    /// isn't told.
    public static func thumbnail(w: Double?, h: Double?, maxHeight: Double) -> (width: Double, height: Double) {
        guard let w, let h, w >= 1, h >= 1 else { return (maxHeight * 4 / 3, maxHeight * 3 / 4) }
        let maxWidth = 220.0
        var th = min(maxHeight, h), tw = th * w / h
        if tw > maxWidth {
            tw = maxWidth
            th = max(tw / 2, min(th, tw * h / w))
        }
        return (max(44, tw), max(44, th))
    }
}

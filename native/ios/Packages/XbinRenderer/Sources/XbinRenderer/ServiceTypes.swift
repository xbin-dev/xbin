#if canImport(UIKit)
import Foundation

// What the renderer hands to the app's services, and gets back (D419).

/// A file of the tile's to show in the system's viewer.
public struct XbinFileRef: Sendable, Hashable {
    /// A path of the tile's own, as an image's `src`.
    public var src: String
    public var name: String
    public var mime: String?

    public init(src: String, name: String, mime: String? = nil) {
        self.src = src
        self.name = name
        self.mime = mime
    }
}

/// What a long press on a file asks of the app.
public enum XbinFileAction: Sendable, CaseIterable {
    case share, save
    /// A picture, onto the clipboard.
    case copy
}

/// A `player` to draw (D419).
public struct XbinPlayerRequest: Sendable, Hashable {
    /// The node key: one player per key while the element exists.
    public let key: String
    /// A path of the tile's own, as an image's `src`.
    public let src: String
    public let video: Bool
    /// Seconds, as the tile says; nil: not told.
    public let duration: Double?

    public init(key: String, src: String, video: Bool, duration: Double? = nil) {
        self.key = key
        self.src = src
        self.video = video
        self.duration = duration
    }
}

/// Which contacts to pick.
public struct XbinContactRequest: Sendable, Hashable {
    public enum Kind: String, Sendable { case email, tel }
    public var kind: Kind
    public var multiple: Bool

    public init(kind: Kind, multiple: Bool = true) {
        self.kind = kind
        self.multiple = multiple
    }
}

/// One chosen contact: the name, and the one address or number asked for.
public struct XbinContact: Sendable, Hashable {
    public var name: String
    public var value: String

    public init(name: String, value: String) {
        self.name = name
        self.value = value
    }
}

/// What a haptic says (`xbin.native.haptic`).
public enum XbinHaptic: String, Sendable, CaseIterable {
    case success, warning, error, light, medium, heavy, selection
}
#endif

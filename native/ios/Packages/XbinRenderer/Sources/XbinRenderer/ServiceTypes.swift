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

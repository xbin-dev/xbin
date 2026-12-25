import Foundation

/// How far something that scrolls sideways can still go (D419): while it can
/// go the way a finger draws it, the finger is its own; at its edge a message's
/// swipe to reply may have it. Numbers of a scroll view, so the rule is tested
/// without one.
public struct SidewaysRoom: Sendable, Equatable {
    /// What a finger drawn to the right would still bring in from the left.
    public let left: Double
    /// …and to the left, from the right.
    public let right: Double

    /// Less than this is no room: an offset is never quite a whole number.
    static let hair = 1.0

    /// A scroll view `width` wide over `content`, scrolled to `offset`, with
    /// margins before and after.
    public init(offset: Double, content: Double, width: Double, before: Double = 0, after: Double = 0) {
        left = max(0, offset + before)
        right = max(0, content + after - width - offset)
    }

    /// Whether it scrolls sideways at all.
    public var scrolls: Bool { left + right > Self.hair }

    /// Whether it still moves under a finger drawn to the right (or the left).
    public func gives(toTheRight: Bool) -> Bool { (toTheRight ? left : right) > Self.hair }
}

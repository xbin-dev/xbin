import Foundation

/// A secret a workspace's pushes are sealed with beside this phone's X25519
/// key (native/spec/push.md §1.1): what a hybrid exchange (ML-KEM-768 and
/// X25519) made, so that the relay and Apple keep nothing they could read
/// once X25519 is broken. In the key ring the app shares with its extensions
/// (Keychain.swift); it keeps the last few, for what was sealed before a new
/// one.
struct PushSecret: Codable, Equatable, Sendable {
    /// What phone and workspace call it.
    var id: String
    /// 32 bytes.
    var key: Data
    /// When this phone made it (seconds, its own clock).
    var made: Double

    static let good: Double = 7 * 86400
    static let kept = 4

    /// Whether to make another: the workspace uses none that this phone has,
    /// or one that is a week old (or from the future: the clock was moved).
    static func wanted(_ have: [PushSecret], used: String?, now: Double) -> Bool {
        guard let s = have.first(where: { $0.id == used }) else { return true }
        return abs(now - s.made) > good
    }

    /// `have`, newest first, with `s`.
    static func adding(_ s: PushSecret, to have: [PushSecret]) -> [PushSecret] { Array(([s] + have).prefix(kept)) }
}

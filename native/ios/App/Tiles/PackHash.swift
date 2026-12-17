import CryptoKit
import Foundation

/// A native pack file's SHA-256 (D349), in lowercase hex as xbind names it:
/// CryptoKit's — XbinCore's own (``SHA256Hex``) is the same digest, slower.
enum PackHash {
    static let hex: @Sendable (Data) -> String = { data in
        SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }
}

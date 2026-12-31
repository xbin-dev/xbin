import Foundation
#if canImport(CryptoKit)
import CryptoKit
#else
import Crypto
#endif
import XbinCore

// The device-login keys when there is no Secure Enclave (the simulator) — and
// the reference the enclave path must agree with: SPKI DER public keys,
// ECDSA P-256 / SHA-256 signatures in ASN.1 DER, and ML-DSA-65 keys and
// signatures in FIPS 204's encodings (native/spec/device-login.md §1). Shared with native/tools/app-check, which verifies it against the
// spec's test vector and a live xbind on Linux.

struct SoftwareDeviceKey {
    let key: P256.Signing.PrivateKey

    init() { key = P256.Signing.PrivateKey() }

    /// From the raw 32-byte scalar (Keychain storage; the spec's vector).
    init(rawRepresentation raw: Data) throws { key = try P256.Signing.PrivateKey(rawRepresentation: raw) }

    var rawRepresentation: Data { key.rawRepresentation }

    /// `publicKey` for `POST /api/xbin/devices/enroll`.
    var publicKeySPKI: Data { key.publicKey.derRepresentation }

    /// The login signature over the message bytes (SHA-256 inside).
    func sign(_ message: Data) throws -> Data { try key.signature(for: message).derRepresentation }

    /// Checks a DER signature against an SPKI public key.
    static func verify(signature der: Data, message: Data, publicKeySPKI spki: Data) -> Bool {
        guard let pub = try? P256.Signing.PublicKey(derRepresentation: spki),
              let sig = try? P256.Signing.ECDSASignature(derRepresentation: der) else { return false }
        return pub.isValidSignature(sig, for: message)
    }
}

/// The second key: ML-DSA-65, its signature over the same message, and the
/// first key's signature that says the second is the device's.
struct SoftwareSecondKey {
    let key: MLDSA65.PrivateKey

    init() throws { key = try .init() }

    /// From the 32-byte seed (Keychain storage; the spec's vector).
    init(seed: Data) throws { key = try .init(seedRepresentation: seed, publicKey: nil) }

    var seed: Data { key.seedRepresentation }

    func sign(_ message: Data, vouched first: SoftwareDeviceKey) throws -> DeviceSignature.Second {
        let pub = key.publicKey.rawRepresentation
        return try .init(publicKey: pub, signature: key.signature(for: message),
                         proof: first.sign(DeviceLogin.secondKeyMessage(message, publicKey: pub)))
    }

    /// As the workspace checks it: `first` is the device's P-256 key (SPKI).
    static func verify(_ s: DeviceSignature.Second, message: Data, first: Data) -> Bool {
        guard let pub = try? MLDSA65.PublicKey(rawRepresentation: s.publicKey), pub.isValidSignature(s.signature, for: message) else { return false }
        return SoftwareDeviceKey.verify(signature: s.proof, message: DeviceLogin.secondKeyMessage(message, publicKey: s.publicKey), publicKeySPKI: first)
    }
}

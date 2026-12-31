import Foundation
#if canImport(CryptoKit)
import CryptoKit
#else
import Crypto
#endif
import XbinCore

// Opening (and, for tests, sealing) push envelopes — native/spec/push.md §3 —
// and the exchange their secret comes of (§1.1). Compiled into the app and the
// Notification Service Extension, and into native/tools/app-check on Linux
// (swift-crypto has the same API), which checks it against
// native/spec/push-vectors.json.

enum PushCrypto {
    /// Opens `env` with the device's X25519 private key (raw, 32 bytes) and
    /// each of `secrets`, then with the key alone, as a workspace that knows
    /// none of them sealed it: the GCM tag tells. nil = not sealed to this
    /// phone or malformed.
    static func open(_ env: PushEnvelope, privateKey raw: Data, secrets: [Data] = []) -> Data? {
        guard let priv = try? Curve25519.KeyAgreement.PrivateKey(rawRepresentation: raw),
              let shared = agree(priv: priv, epk: env.epk),
              let nonce = try? AES.GCM.Nonce(data: env.nonce),
              let box = try? AES.GCM.SealedBox(nonce: nonce, ciphertext: env.ciphertext, tag: env.tag)
        else { return nil }
        let salt = env.salt(recipientPublicKey: priv.publicKey.rawRepresentation)
        for secret in secrets.map(Optional.some) + [nil] {
            if let plain = try? AES.GCM.open(box, using: key(shared, secret: secret, salt: salt)) { return plain }
        }
        return nil
    }

    /// X25519(r, E). An all-zero secret means a low-order point: refused.
    static func agree(priv: Curve25519.KeyAgreement.PrivateKey, epk: Data) -> Data? {
        guard let e = try? Curve25519.KeyAgreement.PublicKey(rawRepresentation: epk),
              let shared = try? priv.sharedSecretFromKeyAgreement(with: e) else { return nil }
        let raw = shared.withUnsafeBytes { Data($0) }
        return raw.allSatisfy { $0 == 0 } ? nil : raw
    }

    /// The AES key: HKDF-SHA256(secret ‖ shared, salt: E ‖ R, info) — a
    /// hybrid shared secret as NIST SP 800-56C Rev. 2 §2 has it — or of the
    /// agreement alone, with version 1's info.
    static func key(_ shared: Data, secret: Data?, salt: Data) -> SymmetricKey {
        HKDF<SHA256>.deriveKey(inputKeyMaterial: SymmetricKey(data: (secret ?? Data()) + shared), salt: salt,
                               info: secret == nil ? PushEnvelope.info : PushEnvelope.infoSecret, outputByteCount: 32)
    }

    /// Seals `plaintext` to `recipient` with a given ephemeral key and nonce
    /// — what xbind does; here to reproduce the vectors.
    static func seal(_ plaintext: Data, to recipient: Data, secret: Data? = nil, ephemeral: Data, nonce: Data) -> PushEnvelope? {
        guard let e = try? Curve25519.KeyAgreement.PrivateKey(rawRepresentation: ephemeral),
              let shared = agree(priv: e, epk: recipient) else { return nil }
        let epk = e.publicKey.rawRepresentation
        guard let n = try? AES.GCM.Nonce(data: nonce),
              let box = try? AES.GCM.seal(plaintext, using: key(shared, secret: secret, salt: epk + recipient), nonce: n)
        else { return nil }
        return PushEnvelope(epk: epk, nonce: nonce, sealed: box.ciphertext + box.tag)
    }

    /// A new device key pair: (private raw, public raw), 32 bytes each.
    static func newKeyPair() -> (privateKey: Data, publicKey: Data) {
        let k = Curve25519.KeyAgreement.PrivateKey()
        return (k.rawRepresentation, k.publicKey.rawRepresentation)
    }

    static func publicKey(of privateKey: Data) -> Data? {
        (try? Curve25519.KeyAgreement.PrivateKey(rawRepresentation: privateKey))?.publicKey.rawRepresentation
    }

    /// The phone's half of an exchange: HPKE (RFC 9180) in base mode with
    /// X-Wing, which combines ML-KEM-768 and X25519, to a key that lives for
    /// this one exchange, in memory. The secret and its id are the context's
    /// exports; nothing is encrypted with it.
    struct Exchange {
        private let key: XWingMLKEM768X25519.PrivateKey

        init() throws { key = try .init() }

        /// The vector's.
        init(seed: Data) throws { key = try .init(seedRepresentation: seed, publicKey: nil) }

        /// What the workspace is sent.
        var publicKey: Data { key.publicKey.rawRepresentation }

        /// What its answer makes.
        func secret(from encapsulated: Data, at now: Double) throws -> PushSecret {
            let r = try HPKE.Recipient(privateKey: key, ciphersuite: .XWingMLKEM768X25519_SHA256_AES_GCM_256,
                                       info: PushEnvelope.infoSecret, encapsulatedKey: encapsulated)
            func export(_ what: String, _ n: Int) throws -> Data {
                try r.exportSecret(context: Data(what.utf8), outputByteCount: n).withUnsafeBytes { Data($0) }
            }
            return PushSecret(id: Base64URL.encode(try export("id", 12)), key: try export("secret", 32), made: now)
        }
    }
}

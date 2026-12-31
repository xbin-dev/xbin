import Foundation
import CryptoKit
import LocalAuthentication
import Security
import XbinCore

/// The device-login keys (native/spec/device-login.md §1; plans/native.md
/// §5): one P-256 key per workspace in the Secure Enclave, usable only after
/// Face ID/Touch ID with the biometrics enrolled today (`.biometryCurrentSet`
/// — re-enrolling biometrics invalidates it), never exportable. The
/// Keychain keeps the enclave's wrapped key blob, which is useless off this
/// device. Beside it an ML-DSA-65 key of the same kind signs too, for when
/// P-256 is no longer enough: made at the first sign-in, and never what a
/// sign-in fails for. The simulator (no enclave) uses software keys.
struct EnclaveKeyStore: DeviceKeyStore {
    static let service = "dev.xbin.devicekey"
    static let secondService = "dev.xbin.devicekey.mldsa65"

    func createKey(workspace: String) async throws -> Data {
        Keychain.delete(service: Self.secondService, account: workspace) // (another device: another second key)
        #if targetEnvironment(simulator)
        let k = SoftwareDeviceKey()
        Keychain.write(k.rawRepresentation, service: Self.service, account: workspace)
        return k.publicKeySPKI
        #else
        guard SecureEnclave.isAvailable else {
            throw SignInError.keyUnavailable("this device has no Secure Enclave")
        }
        let key = try Self.guarded { try SecureEnclave.P256.Signing.PrivateKey(compactRepresentable: false, accessControl: $0) }
        Keychain.write(key.dataRepresentation, service: Self.service, account: workspace)
        return key.publicKey.derRepresentation
        #endif
    }

    func hasKey(workspace: String) async -> Bool {
        Keychain.read(service: Self.service, account: workspace) != nil
    }

    func sign(_ message: Data, workspace: String, reason: String) async throws -> DeviceSignature {
        guard let blob = Keychain.read(service: Self.service, account: workspace) else {
            throw SignInError.keyUnavailable("the key for this workspace is gone")
        }
        // Signing blocks while the biometric sheet is up: off the main actor.
        return try await Task.detached(priority: .userInitiated) {
            #if targetEnvironment(simulator)
            #if DEBUG
            try await FakeSignInPrompt.ask(reason, workspace: workspace) // (a UI test's stand-in for the prompt, else nothing: D408)
            #endif
            do {
                let key = try SoftwareDeviceKey(rawRepresentation: blob)
                return DeviceSignature(p256: try key.sign(message), mldsa65: Self.second(message, workspace: workspace, first: key))
            } catch {
                throw SignInError.keyUnavailable(error.localizedDescription)
            }
            #else
            let ctx = LAContext()
            ctx.localizedReason = reason
            do {
                let key = try SecureEnclave.P256.Signing.PrivateKey(dataRepresentation: blob, authenticationContext: ctx)
                return DeviceSignature(p256: try key.signature(for: message).derRepresentation,
                                       mldsa65: Self.second(message, workspace: workspace, confirmed: ctx, first: key))
            } catch {
                throw Self.map(error)
            }
            #endif
        }.value
    }

    /// The second key's signature, and `first`'s that it is this device's
    /// (`DeviceLogin.secondKeyMessage`); the key is made when the workspace
    /// has none. nil when it can't be had: the sign-in goes on with the
    /// first alone.
    #if targetEnvironment(simulator)
    private static func second(_ message: Data, workspace: String, first: SoftwareDeviceKey) -> DeviceSignature.Second? {
        if let seed = Keychain.read(service: secondService, account: workspace) {
            return try? SoftwareSecondKey(seed: seed).sign(message, vouched: first)
        }
        guard let key = try? SoftwareSecondKey(), Keychain.write(key.seed, service: secondService, account: workspace) else { return nil }
        return try? key.sign(message, vouched: first)
    }
    #else
    /// `ctx` is what the person confirmed for the first key. It counts for
    /// this one and for the first key's second signature, too, and may show
    /// nothing more: one prompt, whatever happens.
    private static func second(_ message: Data, workspace: String, confirmed ctx: LAContext,
                               first: SecureEnclave.P256.Signing.PrivateKey) -> DeviceSignature.Second? {
        ctx.interactionNotAllowed = true
        let pub: Data, signature: Data
        do {
            let key: SecureEnclave.MLDSA65.PrivateKey
            if let blob = Keychain.read(service: secondService, account: workspace) {
                key = try .init(dataRepresentation: blob, authenticationContext: ctx)
            } else {
                key = try guarded { try .init(accessControl: $0, authenticationContext: ctx) }
                guard Keychain.write(key.dataRepresentation, service: secondService, account: workspace) else { return nil }
            }
            pub = key.publicKey.rawRepresentation
            signature = try key.signature(for: message)
        } catch {
            // One that is no good is made anew at the next sign-in; not one
            // that only wanted to ask (a key from before Face ID was set up).
            let e = error as NSError
            if e.domain != LAErrorDomain, e.code != Int(errSecInteractionNotAllowed) {
                Keychain.delete(service: secondService, account: workspace)
            }
            return nil
        }
        // (the second key stays whatever becomes of this: it signed)
        guard let proof = try? first.signature(for: DeviceLogin.secondKeyMessage(message, publicKey: pub)).derRepresentation else { return nil }
        return .init(publicKey: pub, signature: signature, proof: proof)
    }

    /// A new enclave key that Face ID or Touch ID guards, with the biometrics
    /// enrolled today; the device passcode where none are.
    private static func guarded<K>(_ make: (SecAccessControl) throws -> K) throws -> K {
        do { return try make(access([.privateKeyUsage, .biometryCurrentSet])) } catch {
            return try make(access([.privateKeyUsage, .userPresence]))
        }
    }
    #endif

    func deleteKey(workspace: String) async {
        Keychain.delete(service: Self.service, account: workspace)
        Keychain.delete(service: Self.secondService, account: workspace)
    }

    static func access(_ flags: SecAccessControlCreateFlags) throws -> SecAccessControl {
        var err: Unmanaged<CFError>?
        guard let ac = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenUnlockedThisDeviceOnly, flags, &err) else {
            throw SignInError.keyUnavailable(err?.takeRetainedValue().localizedDescription ?? "access control")
        }
        return ac
    }

    /// LocalAuthentication cancel codes → `.cancelled`; the rest (biometrics
    /// changed, key invalidated) → `.keyUnavailable`, which offers re-enrolling.
    static func map(_ error: any Error) -> SignInError {
        let ns = error as NSError
        if ns.domain == LAErrorDomain {
            switch LAError.Code(rawValue: ns.code) {
            case .userCancel?, .appCancel?, .systemCancel?, .userFallback?: return .cancelled
            // the key is as good as before: not "add this device again"
            case .authenticationFailed?, .biometryLockout?, .notInteractive?: return .notConfirmed(ns.localizedDescription)
            default: break
            }
        }
        if ns.domain == NSOSStatusErrorDomain, ns.code == Int(errSecUserCanceled) { return .cancelled }
        return .keyUnavailable(ns.localizedDescription)
    }
}

/// "Require Face ID when opening the app" (a separate setting, §5).
enum AppLock {
    static func unlock(reason: String) async -> Bool {
        #if DEBUG && targetEnvironment(simulator)
        if FakeSignInPrompt.on { // (the UI tests': a simulator has no passcode, and unlocks by itself)
            return (try? await AppModel.signInGate.turn { try await FakeSignInPrompt.ask(reason, workspace: nil) }) != nil
        }
        #endif
        let ctx = LAContext()
        var err: NSError?
        guard ctx.canEvaluatePolicy(.deviceOwnerAuthentication, error: &err) else { return true }
        // its turn among the workspaces' sign-ins: two prompts at once cancel each other (D408)
        return (try? await AppModel.signInGate.turn {
            let ctx = LAContext()
            return try await ctx.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason)
        }) ?? false
    }
}

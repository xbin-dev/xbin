import Foundation

// Device login, the app side (native/spec/device-login.md; plans/native.md
// §5): the session a workspace's Swift code uses, re-signed automatically on
// a 401 with the workspace's enclave key — one Face ID prompt however many
// requests hit the 401 together.

/// A workspace's session, as the app keeps it (the Keychain).
public struct SessionCredential: Sendable, Equatable, Codable {
    public enum Kind: String, Sendable, Codable {
        /// `POST /login/device` — renewable with the device key.
        case device
        /// `POST /api/xbin/login` or an SSO ticket before a device exists.
        case password
        case sso
        /// A raw bearer token (build 1's development "server URL + token"
        /// login, gone since): still read from the Keychain; nothing renews it.
        case token
    }

    public var token: String
    public var kind: Kind
    public var userID: String
    public var userName: String
    public var role: String
    /// When it ends unused, as the app knows it: the workspace moves it on
    /// with every request, and the app with what it sent (``used(at:)``).
    public var expiresIdle: Date?
    public var expiresMax: Date?
    /// How long it may lie unused (seconds), as given at the sign-in; nil in
    /// one kept by an older app.
    public var idleFor: Double?

    public init(token: String, kind: Kind, userID: String = "", userName: String = "", role: String = "",
                expiresIdle: Date? = nil, expiresMax: Date? = nil) {
        self.token = token
        self.kind = kind
        self.userID = userID
        self.userName = userName
        self.role = role
        self.expiresIdle = expiresIdle
        self.expiresMax = expiresMax
    }

    public init(_ s: AppSession, kind: Kind, at now: Date? = nil) {
        self.init(token: s.token, kind: kind, userID: s.user.id, userName: s.user.name, role: s.user.role,
                  expiresIdle: s.expiresIdle, expiresMax: s.expiresMax)
        if let now, let i = s.expiresIdle, i > now { idleFor = i.timeIntervalSince(now) }
    }

    public var authorization: String { "Bearer \(token)" }

    /// Known to be over: past its last day. Sign in before using it.
    public func isExpired(at now: Date) -> Bool { expiresMax.map { now >= $0 } ?? false }

    /// Perhaps over: unused for as long as it may be, as far as this device
    /// knows. Another use may have kept it alive, so the workspace is asked
    /// (``WorkspaceAuth/signInIfNeeded()``). Taken for the end, as it was
    /// stated at the sign-in and never moved, it ended every session 12 hours
    /// after its sign-in however much it was used, and each end asked for
    /// Face ID (D408).
    public func mayHaveLapsed(at now: Date) -> Bool { expiresIdle.map { now >= $0 } ?? false }

    /// This session after the workspace took it at `now`; nil: near enough as it is.
    func used(at now: Date) -> SessionCredential? {
        guard let i = expiresIdle else { return nil }
        let window = idleFor ?? 3600
        guard i.timeIntervalSince(now) < window / 2 else { return nil } // (kept twice a window, not at every request)
        var c = self
        c.expiresIdle = now.addingTimeInterval(window)
        return c
    }
}

/// Where sessions live (the Keychain in the app, memory in tests).
public protocol SessionStore: Sendable {
    func loadSession(workspace: String) async -> SessionCredential?
    func saveSession(_ session: SessionCredential?, workspace: String) async
}

/// The workspace's device key: a P-256 key in the Secure Enclave with
/// `.biometryCurrentSet` in the app (a software key on the simulator and in
/// tests). Public keys are SPKI DER; signatures ECDSA-SHA256, ASN.1 DER.
/// Beside it an ML-DSA-65 key signs too, which the workspace learns with the
/// sign-in (``DeviceSignature/mldsa65``).
public protocol DeviceKeyStore: Sendable {
    /// Creates the workspace's key, replacing any old one; returns its SPKI.
    func createKey(workspace: String) async throws -> Data
    func hasKey(workspace: String) async -> Bool
    /// Signs `message` — one biometric prompt, with `reason` as its text.
    func sign(_ message: Data, workspace: String, reason: String) async throws -> DeviceSignature
    func deleteKey(workspace: String) async
}

/// A sign-in's signatures over the one message (device-login.md §3).
public struct DeviceSignature: Sendable, Equatable {
    /// The ML-DSA-65 key's, and that key (FIPS 204's encodings).
    public struct Second: Sendable, Equatable {
        public var publicKey: Data
        public var signature: Data
        /// The P-256 key's signature over
        /// ``DeviceLogin/secondKeyMessage(_:publicKey:)``, ASN.1 DER: its
        /// word that this key is the device's. The workspace takes no
        /// second key without it.
        public var proof: Data

        public init(publicKey: Data, signature: Data, proof: Data) {
            self.publicKey = publicKey
            self.signature = signature
            self.proof = proof
        }
    }

    /// The P-256 key's, ASN.1 DER: what lets the device in.
    public var p256: Data
    /// nil: this device has no such key, or it didn't sign. It signs in without.
    public var mldsa65: Second?

    public init(p256: Data, mldsa65: Second? = nil) {
        self.p256 = p256
        self.mldsa65 = mldsa65
    }
}

/// Why signing in failed — each case is something the UI says differently.
public enum SignInError: Error, Sendable, Equatable, CustomStringConvertible {
    /// No device is enrolled for this workspace (a password/token session
    /// ended): sign in again from the add-workspace screen.
    case notEnrolled
    /// `POST /login/device/challenge` answered 404: the device was removed
    /// on the server. Enroll again.
    case deviceRemoved
    /// 403 `{reauth:"sso"}`: an SSO-only workspace wants a fresh SSO sign-in.
    case ssoRequired
    /// 403: the account is disabled.
    case disabled(String)
    /// 401 on `POST /login/device`: the signature didn't verify (the key was
    /// replaced, e.g. biometrics changed) — enroll again.
    case rejected(String)
    /// The key can't sign: gone, or invalidated by a biometry change.
    case keyUnavailable(String)
    /// The user cancelled the Face ID prompt.
    case cancelled
    /// Face ID or Touch ID ran and didn't confirm it is the owner (too many
    /// tries, or the prompt couldn't show): the system's words. The key is fine.
    case notConfirmed(String)
    /// The owner confirmed, and no session came of it: the signature didn't
    /// reach the workspace, or its answer didn't come back (its words). A
    /// next try is a next prompt, so it is the person's to ask for.
    case interrupted(String)
    /// The person signed out here: nothing signs in again by itself.
    case signedOut
    /// Not the workspace open in front (``SignInGate``): it signs in once it
    /// is opened. Nothing was sent; not a problem to show.
    case notOpen
    /// 429 — too many failed attempts from this address.
    case throttled
    /// 403 `{tunnel: "required"}` (D204): the workspace accepts this app
    /// only over its encrypted tunnel, and this device isn't paired to it —
    /// pair again with a QR code.
    case tunnelRequired(String)
    /// Any other answer.
    case server(APIError)

    public var description: String {
        switch self {
        case .notEnrolled: return "This device isn't enrolled in the workspace. Sign in again."
        case .deviceRemoved: return "This device was removed from the workspace. Add it again."
        case .ssoRequired: return "This workspace wants you to sign in with SSO again."
        case .disabled(let m): return "The account is disabled (\(m))."
        case .rejected(let m): return "The workspace didn't accept this device's key (\(m)). Add the device again."
        case .keyUnavailable(let m): return "The device key can't be used: \(m)"
        case .cancelled: return "Sign-in cancelled."
        case .notConfirmed(let m): return "This device didn't confirm it's you: \(m)"
        case .interrupted(let m): return "The sign-in was interrupted: \(m)"
        case .signedOut: return "You signed out of this workspace on this device."
        case .notOpen: return "This workspace signs in when you open it."
        case .throttled: return "Too many attempts — wait a little and try again."
        case .tunnelRequired:
            return "This workspace now accepts the app only over its encrypted tunnel. Pair this device again "
                + "with a QR code from a computer (settings → add a device)."
        case .server(let e): return e.description
        }
    }

    /// The device's enrollment is over: the UI offers "add again".
    public var needsEnrollment: Bool {
        switch self {
        case .notEnrolled, .deviceRemoved, .rejected, .keyUnavailable, .tunnelRequired: return true
        default: return false
        }
    }
}

/// A device sign-in as it happens (``WorkspaceAuth/observeSignIns(_:)``):
/// no token, no key, no nonce — what the diagnostics may keep.
public enum SignInEvent: Sendable, Equatable {
    /// It asks the workspace for a challenge — once the way there is up. Not
    /// yet "Signing in": nothing has answered (D402).
    case reaching
    /// The workspace answered: the device's key signs (Face ID), and the
    /// signature goes back.
    case signing(milliseconds: Int)
    /// The key signed (how long Face ID took), `both`: the second one too;
    /// the signature is on its way.
    case signed(milliseconds: Int, both: Bool)
    case succeeded(milliseconds: Int)
    /// Its words (``SignInError``'s, or the transport's).
    case failed(String)

    /// The diagnostics' line.
    public var logLine: String {
        switch self {
        case .reaching: return "sign-in: asking the workspace for a challenge"
        case .signing(let ms): return "sign-in: the workspace answered in \(ms) ms; signing with this device's key"
        case .signed(let ms, let both):
            return "sign-in: signed in \(ms) ms with \(both ? "both keys (P-256, ML-DSA-65)" : "the P-256 key"); sending the signature"
        case .succeeded(let ms): return "sign-in: signed in (\(ms) ms)"
        case .failed(let why): return "sign-in: failed: \(why)"
        }
    }
}

/// One workspace's authenticated HTTP: attaches the session, and on a 401
/// signs in again with the device key (single flight) and retries once.
public actor WorkspaceAuth {
    public private(set) var record: WorkspaceRecord
    public private(set) var credential: SessionCredential?
    /// Signed in within this process (a fresh session backs the tiles).
    public private(set) var signInCount = 0

    /// It has no session, and may ask for one only once it is opened: what a
    /// notification's button says then, instead of "couldn't reach it".
    public private(set) var waitsToBeOpened = false

    private let transport: any APITransport
    private let keys: any DeviceKeyStore
    private let sessions: any SessionStore
    private let clientHeader: String
    private let now: @Sendable () -> Date
    private let sleep: Deadline.Sleep
    /// Who may ask for the owner's face or finger, and when (nil: anyone, at any time).
    private let gate: SignInGate?
    private var inflight: Task<SessionCredential, any Error>?
    /// The device the server said it doesn't know (404 on the challenge,
    /// ``SignInError/deviceRemoved``): every later sign-in for it fails at
    /// once, with no request. Back in front the app sends several requests
    /// together, and each 401 that came after the first sign-in had failed
    /// asked for one of its own — four or five refused challenges in 40 ms,
    /// each counted by xbind's sign-in throttle; at five the person's own
    /// password, typed into "Sign in again" within 30 s, was refused as too
    /// many attempts (D275). Enrolling again brings another device id.
    private var removedDevice: String?
    private var loaded = false
    private var observers: [UUID: @Sendable (SessionCredential?) -> Void] = [:]
    private var signInObservers: [UUID: @Sendable (SignInEvent) -> Void] = [:]

    /// `clientHeader` is sent as `X-XBin-Client` (`app/<version>`).
    public init(record: WorkspaceRecord, transport: any APITransport, keys: any DeviceKeyStore,
                sessions: any SessionStore, clientHeader: String, gate: SignInGate? = nil,
                now: @escaping @Sendable () -> Date = Date.init,
                sleep: @escaping Deadline.Sleep = Deadline.realSleep) {
        self.sleep = sleep
        self.gate = gate
        self.record = record
        workspaceID = record.id
        self.transport = transport
        self.keys = keys
        self.sessions = sessions
        self.clientHeader = clientHeader
        self.now = now
    }

    public var origin: ServerOrigin { record.server }

    /// Replaces the record (a rename, branding, a re-enrollment).
    public func update(record r: WorkspaceRecord) { record = r }

    /// Adopts a session obtained elsewhere (enrollment, password, SSO, token).
    public func adopt(_ c: SessionCredential?) async {
        credential = c
        loaded = true
        waitsToBeOpened = false
        await sessions.saveSession(c, workspace: record.id)
        notify()
    }

    /// Called with the new credential whenever it changes (nil = signed out).
    @discardableResult
    public func observe(_ f: @escaping @Sendable (SessionCredential?) -> Void) -> UUID {
        let id = UUID()
        observers[id] = f
        return id
    }

    public func removeObserver(_ id: UUID) { observers[id] = nil }

    /// Called at each point of a device sign-in (D395, D402: the mark's
    /// "Signing in", the diagnostics' lines) — never with a secret.
    @discardableResult
    public func observeSignIns(_ f: @escaping @Sendable (SignInEvent) -> Void) -> UUID {
        let id = UUID()
        signInObservers[id] = f
        return id
    }

    private func notify(_ e: SignInEvent) {
        for f in signInObservers.values { f(e) }
    }

    private func notify() {
        for f in observers.values { f(credential) }
    }

    /// The kept session, until there is one: a store that has none now may
    /// have it in a moment. iOS starts the app behind a locked screen (a
    /// background refresh, a push), where the Keychain gives nothing, and the
    /// process then lives on to the person's next use of it: "none" kept from
    /// then asked for Face ID with a good session in the Keychain (D408).
    /// Requests that come during the read wait for it too.
    private func loadIfNeeded() async {
        guard !loaded else { return }
        let c = await sessions.loadSession(workspace: record.id)
        guard !loaded else { return } // (one came meanwhile)
        credential = c
        loaded = c != nil
    }

    /// Whether a 401 can be healed without the user typing anything.
    public var canResign: Bool { record.deviceId != nil }

    // MARK: Requests

    /// Sends with the session. A 401 (or no session at all) triggers one
    /// device sign-in — shared by every request waiting on it — and one
    /// retry; the answer after that is returned as is (never a loop).
    public func send(_ request: APIRequest) async throws -> APIResponse {
        await loadIfNeeded()
        var used = credential
        var signedHere = false
        if used == nil || used!.isExpired(at: now()), canResign {
            used = try await session(replacing: used?.token)
            signedHere = true
        }
        let first = try Self.refusingOffTunnel(await transport.send(stamped(request, used), to: origin))
        // A 401 on a session signed in for this very request won't heal by
        // signing in again.
        if first.status != 401, let used { await took(used) }
        guard first.status == 401, !signedHere else { return first }
        guard canResign else {
            if credential?.token == used?.token, credential != nil { await adopt(nil) }
            return first
        }
        let fresh = try await session(replacing: used?.token)
        return try Self.refusingOffTunnel(await transport.send(stamped(request, fresh), to: origin))
    }

    /// The workspace took session `c`: it is good for a while more.
    private func took(_ c: SessionCredential) async {
        guard credential?.token == c.token, let next = credential?.used(at: now()) else { return }
        credential = next
        await sessions.saveSession(next, workspace: record.id)
    }

    /// 403 `{tunnel: "required"}` ends every request alike: the workspace
    /// wants this device paired to its tunnel (D204, tunnel.md §8).
    static func refusingOffTunnel(_ r: APIResponse) throws -> APIResponse {
        if r.status == 403, APIError(r).isTunnelRequired { throw SignInError.tunnelRequired(APIError(r).message) }
        return r
    }

    /// `send`, then a non-2xx answer becomes an ``APIError``.
    public func call(_ request: APIRequest) async throws -> APIResponse {
        let r = try await send(request)
        guard r.isSuccess else { throw APIError(r) }
        return r
    }

    /// `call`, decoded as JSON.
    public func json(_ request: APIRequest) async throws -> JSONValue {
        try await call(request).json()
    }

    /// Sends without any credential (the sign-in routes; the body is the
    /// credential) — only the client header.
    public func sendAnonymous(_ request: APIRequest) async throws -> APIResponse {
        try await transport.send(stamped(request, nil), to: origin)
    }

    private func stamped(_ request: APIRequest, _ c: SessionCredential?) -> APIRequest {
        var r = request
        r.setHeader("X-XBin-Client", clientHeader)
        if let c { r.setHeader("Authorization", c.authorization) }
        return r
    }

    // MARK: Signing in

    /// A usable session: the current one unless it is `stale` (the token a
    /// 401 answered), else a device sign-in — joined when one is running.
    /// One that nobody asked for (`asked` false: a request's own) runs only
    /// where the ``SignInGate`` lets it: the workspace open in front, and not
    /// after a prompt that gave no session.
    public func session(replacing stale: String?, asked: Bool = false) async throws -> SessionCredential {
        await loadIfNeeded()
        if let c = credential, c.token != stale, !c.isExpired(at: now()) { return c }
        if let t = inflight { return try await t.value }
        if let gone = removedDevice, gone == record.deviceId { throw SignInError.deviceRemoved }
        if asked { gate?.release(record.id) } else {
            do { try gate?.check(record.id) } catch {
                waitsToBeOpened = (error as? SignInError) == .notOpen
                throw error
            }
        }
        let t = Task { try await self.deviceSignIn(asked: asked) }
        inflight = t
        defer { inflight = nil }
        let started = now()
        notify(.reaching)
        do {
            let c = try await t.value
            notify(.succeeded(milliseconds: Int(now().timeIntervalSince(started) * 1000)))
            return c
        } catch {
            notify(.failed(Self.words(error)))
            throw error
        }
    }

    /// Signs in with the device key when there is no usable session and one
    /// can be had (a refresh's sign-in step, D395): whether it signed in. A
    /// token session, or none that can be renewed, is left as it is.
    public func signInIfNeeded() async throws -> Bool {
        await loadIfNeeded()
        if let c = credential, !c.isExpired(at: now()) {
            guard canResign, c.mayHaveLapsed(at: now()) else { return false }
            // asked here, where a prompt has its time: whoami's own step has 20 s
            _ = try await send(APIRequest("GET", "/api/xbin/whoami"))
            return credential?.token != c.token
        }
        guard canResign else { return false }
        _ = try await session(replacing: credential?.token)
        return true
    }

    static func words(_ error: any Error) -> String {
        if let e = error as? SignInError { return e.description }
        if let e = error as? APIError { return e.description }
        return ConnectProblem.text(error)
    }

    /// Challenge → sign (Face ID) → login, because the person asked for it.
    /// Stores the new session.
    public func signIn() async throws -> SessionCredential {
        try await session(replacing: credential?.token, asked: true)
    }

    /// How long each of a sign-in's two requests may take (seconds): both
    /// are one small answer. They had URLSession's 60 s idle timeout, whose
    /// "The request timed out." doesn't say what did.
    public static let answerDeadline: Double = 15
    /// How long after a challenge came its signature is worth sending
    /// (seconds): xbind takes it for 60.
    static let challengeGood: Double = 55

    /// One of the sign-in's requests, answered within ``answerDeadline`` or
    /// a timed-out URL error with `words` under it. The way there is up
    /// first and not on this clock; unanswered, the transport checks its
    /// connection (``APITransport/doubt(_:)``).
    private func ask(_ request: APIRequest, words: String) async throws -> APIResponse {
        try await transport.prepare()
        do {
            return try await Deadline.run(Self.answerDeadline, "the sign-in's request", words: words, sleep: sleep,
                                          cancelOnTimeout: true) { try await self.sendAnonymous(request) }
        } catch let e as DeadlineExceeded {
            await transport.doubt(words)
            throw NetworkFailure.error(.timedOut, underlying: e)
        }
    }

    /// The challenge, asked for once more when nobody answered: a connection
    /// that died without saying so is replaced by then. The signature is
    /// never sent twice: its nonce is spent with the first, and a second
    /// would read as a refused key.
    private func askChallenge(_ deviceId: String) async throws -> APIResponse {
        let request = APIRequest.json("POST", AppAuthRoute.challenge, ["deviceId": .string(deviceId)])
        let words = "the workspace didn't answer the sign-in in \(Deadline.secondsText(Self.answerDeadline))"
        do { return try await ask(request, words: words) } catch {
            guard NetworkFailure.reason(error) == words else { throw error }
            return try await ask(request, words: words)
        }
    }

    /// A challenge and its signature: what holds the one prompt's turn. The
    /// challenge is asked for inside it — it is good for a minute, and
    /// another workspace's prompt may stand for longer.
    private func signedChallenge(_ deviceId: String) async throws -> (nonce: String, signature: DeviceSignature) {
        let started = now()
        let ch = try await askChallenge(deviceId)
        switch ch.status {
        case 200: break
        case 404:
            removedDevice = deviceId
            throw SignInError.deviceRemoved
        case 429: throw SignInError.throttled
        case 403 where APIError(ch).isTunnelRequired: throw SignInError.tunnelRequired(APIError(ch).message)
        default: throw SignInError.server(APIError(ch))
        }
        let challenge = try DeviceChallenge(json: ch.json())
        let message = try record.deviceLoginMessage(nonce: challenge.nonce)
        let answered = now()
        notify(.signing(milliseconds: Int(answered.timeIntervalSince(started) * 1000)))
        do {
            let signature = try await keys.sign(message, workspace: record.id,
                                                reason: "Sign in to \(record.displayTitle)")
            let took = now().timeIntervalSince(answered)
            notify(.signed(milliseconds: Int(took * 1000), both: signature.mldsa65 != nil))
            // (sent, the workspace would refuse it as it refuses a wrong key: "add the device again")
            guard took < Self.challengeGood else { throw SignInError.interrupted("the prompt stood for longer than a minute") }
            return (challenge.nonce, signature)
        } catch {
            gate?.hold(record.id, (error as? SignInError) ?? .keyUnavailable(Self.words(error)))
            throw error
        }
    }

    private func deviceSignIn(asked: Bool) async throws -> SessionCredential {
        guard let deviceId = record.deviceId else { throw SignInError.notEnrolled }
        // the way there first, outside the turn: a workspace that can't be reached keeps nobody else waiting
        try await transport.prepare()
        let signed: (nonce: String, signature: DeviceSignature)
        if let gate {
            signed = try await gate.turn {
                // while it waited: another workspace opened, or this one's own prompt was turned down
                if !asked { try gate.check(self.workspaceID) }
                return try await self.signedChallenge(deviceId)
            }
        } else {
            signed = try await signedChallenge(deviceId)
        }
        do {
            let c = try await login(deviceId, signed.nonce, signed.signature)
            gate?.release(record.id)
            return c
        } catch {
            // (the prompt is spent: the next is the person's to ask for)
            gate?.hold(record.id, (error as? SignInError) ?? .interrupted(Self.words(error)))
            throw error
        }
    }

    private nonisolated let workspaceID: String

    private func login(_ deviceId: String, _ nonce: String, _ signature: DeviceSignature) async throws -> SessionCredential {
        var fields: [String: JSONValue] = ["deviceId": .string(deviceId), "nonce": .string(nonce),
                                           "signature": .string(Base64URL.encode(signature.p256))]
        if let second = signature.mldsa65 { // (an xbind from before it ignores it)
            fields["mldsa65"] = ["publicKey": .string(Base64URL.encode(second.publicKey)),
                                 "signature": .string(Base64URL.encode(second.signature)),
                                 "proof": .string(Base64URL.encode(second.proof))]
        }
        let body = JSONValue.object(fields)
        let r = try await ask(.json("POST", AppAuthRoute.deviceLogin, body),
                              words: "the workspace didn't answer this device's signature in \(Deadline.secondsText(Self.answerDeadline))")
        switch r.status {
        case 200:
            let c = SessionCredential(try AppSession(json: r.json()), kind: .device, at: now())
            signInCount += 1
            if !c.userName.isEmpty || !c.userID.isEmpty {
                record.user = WorkspaceUser(id: c.userID.isEmpty ? record.user.id : c.userID,
                                            name: c.userName.isEmpty ? record.user.name : c.userName)
            }
            await adopt(c)
            return c
        case 401: throw SignInError.rejected(APIError(r).message)
        case 403:
            let e = APIError(r)
            if e.isTunnelRequired { throw SignInError.tunnelRequired(e.message) }
            if e.reauth == "sso" { throw SignInError.ssoRequired }
            throw SignInError.disabled(e.message)
        case 429: throw SignInError.throttled
        default: throw SignInError.server(APIError(r))
        }
    }

    /// `POST /logout` with the session (the device stays enrolled), then
    /// forgets it.
    public func signOut() async {
        await loadIfNeeded()
        if let c = credential {
            _ = try? await transport.send(stamped(APIRequest("POST", AppAuthRoute.logout), c), to: origin)
        }
        gate?.hold(record.id, .signedOut)
        await adopt(nil)
    }
}

// MARK: - Adding a workspace

/// The flows that end with a new workspace record: redeeming an enrollment
/// code — a QR code from a signed-in browser, or one the app mints after a
/// password, invite or SSO sign-in (Onboarding.swift has discovery and
/// invites). Every workspace the app adds has a device key: there is no
/// token login.
public struct Enrollment: Sendable {
    public let transport: any APITransport
    public let keys: any DeviceKeyStore
    public let clientHeader: String
    /// `ios` / `ipados`.
    public let platform: String
    /// The first sign-in waits its turn for the prompt like any other (nil: no others).
    public let gate: SignInGate?

    public init(transport: any APITransport, keys: any DeviceKeyStore, clientHeader: String, platform: String, gate: SignInGate? = nil) {
        self.gate = gate
        self.transport = transport
        self.keys = keys
        self.clientHeader = clientHeader
        self.platform = platform
    }

    public enum Failure: Error, Sendable, Equatable, CustomStringConvertible {
        case badCode
        case codeRefused(String)
        case badKey(String)
        case deviceLimit(String)
        case stepUp(String)
        case notAUser(String)
        case invalidCredentials
        /// The invite link is unknown, expired or used (403 on the invite routes).
        case inviteInvalid(String)
        /// The password policy refused the new password (400; the invite isn't spent).
        case passwordRejected(String)
        /// The workspace's xbin predates app invites: set the password in a browser.
        case inviteNeedsBrowser
        /// The workspace runs without sign-in (`--no-auth`): no account to enroll.
        case noAccounts
        case server(APIError)

        public var description: String {
            switch self {
            case .badCode: return "That isn't an enrollment code (26 letters and digits)."
            case .codeRefused(let m): return "The code wasn't accepted — it may have expired or been used (\(m)). Make a new one."
            case .badKey(let m): return "The workspace refused this device's key (\(m))."
            case .deviceLimit(let m): return "Can't add the device: \(m)"
            case .stepUp(let s): return s == "password" ? "Confirm your password to add this device." : "Sign in again to add this device."
            case .notAUser(let m): return "This sign-in can't enroll a device (\(m))."
            case .invalidCredentials: return "Wrong username or password."
            case .inviteInvalid: return "This invite link is invalid, has expired or was already used. Ask for a new one."
            case .passwordRejected(let m): return "The workspace refused that password: \(m)."
            case .inviteNeedsBrowser:
                return "This workspace's xbin is older than invites in the app. Open the invite link in a browser to "
                    + "set your password, then come back and log in."
            case .noAccounts:
                return "This workspace runs without sign-in, and the app signs in to an account: it needs a workspace "
                    + "with accounts. Ask its operator."
            case .server(let e): return e.description
            }
        }
    }

    private func send(_ r: APIRequest, _ origin: ServerOrigin, bearer: String? = nil) async throws -> APIResponse {
        var r = r
        r.setHeader("X-XBin-Client", clientHeader)
        if let bearer { r.setHeader("Authorization", "Bearer \(bearer)") }
        return try await transport.send(r, to: origin)
    }

    /// Redeems `code` on `server` with a fresh key for workspace `id`, then
    /// signs in with it. Returns the enrolled record and its first session.
    public func enroll(server: ServerOrigin, code typed: String, deviceName: String,
                       workspaceID id: String = UUID().uuidString.lowercased()) async throws -> (WorkspaceRecord, SessionCredential) {
        let code = DeviceLogin.normalizeEnrollCode(typed)
        guard DeviceLogin.isEnrollCode(code) else { throw Failure.badCode }
        let spki = try await keys.createKey(workspace: id)
        let body = DeviceEnrollRequest(code: code, name: deviceName, platform: platform, publicKeySPKI: spki)
        let req = APIRequest.json("POST", AppAuthRoute.enroll, [
            "code": .string(body.code), "name": .string(body.name), "platform": .string(body.platform),
            "publicKey": .string(body.publicKey),
        ])
        let r: APIResponse
        do { r = try await send(req, server) } catch {
            await keys.deleteKey(workspace: id)
            throw error
        }
        guard r.status == 200 else {
            await keys.deleteKey(workspace: id)
            let e = APIError(r)
            switch r.status {
            case 400: throw Failure.badKey(e.message)
            case 401: throw Failure.codeRefused(e.message)
            case 409: throw Failure.deviceLimit(e.message)
            default: throw Failure.server(e)
            }
        }
        let enrollment = try DeviceEnrollment(json: r.json())
        var record = WorkspaceRecord(id: id, server: server, user: WorkspaceUser(id: enrollment.user))
        record.enrolled(enrollment, name: deviceName)
        return (record, try await firstSignIn(record))
    }

    /// Signs in once with a just-enrolled record (an in-memory store: the
    /// caller persists what it keeps) — over `transport` when given: a
    /// device paired through the tunnel signs in through it (D204).
    public func firstSignIn(_ record: WorkspaceRecord, over transport: (any APITransport)? = nil) async throws -> SessionCredential {
        let auth = WorkspaceAuth(record: record, transport: transport ?? self.transport, keys: keys,
                                 sessions: MemorySessionStore(), clientHeader: clientHeader, gate: gate)
        return try await auth.signIn()
    }

    /// `POST /api/xbin/login` — a password session (before a device exists).
    public func passwordLogin(server: ServerOrigin, username: String, password: String) async throws -> SessionCredential {
        let r = try await send(.json("POST", AppAuthRoute.passwordLogin,
                                     ["username": .string(username), "password": .string(password)]), server)
        switch r.status {
        case 200: return SessionCredential(try AppSession(json: r.json()), kind: .password)
        case 401: throw Failure.invalidCredentials
        default: throw Failure.server(APIError(r))
        }
    }

    /// `POST /login/ticket` — the end of an SSO sign-in.
    public func redeemTicket(server: ServerOrigin, ticket: String, verifier: String) async throws -> SessionCredential {
        let r = try await send(.json("POST", AppAuthRoute.ticket,
                                     ["ticket": .string(ticket), "verifier": .string(verifier)]), server)
        guard r.status == 200 else { throw Failure.server(APIError(r)) }
        return SessionCredential(try AppSession(json: r.json()), kind: .sso)
    }

    /// Mints an enrollment code with a fresh session (a step-up: within 10
    /// minutes of the sign-in, or with the password), then enrolls this
    /// device with it. On success the device session replaces `session`.
    public func enrollSignedIn(server: ServerOrigin, session: SessionCredential, deviceName: String,
                               password: String? = nil,
                               workspaceID id: String = UUID().uuidString.lowercased()) async throws -> (WorkspaceRecord, SessionCredential) {
        var body: JSONValue = [:]
        if let password { body = ["password": .string(password)] }
        let r = try await send(.json("POST", AppAuthRoute.enrollCode, body), server, bearer: session.token)
        guard r.status == 200 else {
            let e = APIError(r)
            if r.status == 403, let s = e.stepUp { throw Failure.stepUp(s) }
            if r.status == 403 { throw Failure.notAUser(e.message) }
            throw Failure.server(e)
        }
        let code = try EnrollCode(json: r.json())
        // Redeemed at the address the user gave; the origin every login
        // signs comes back from the enrollment itself (DeviceEnrollment).
        let enrolled = try await enroll(server: server, code: code.code, deviceName: deviceName, workspaceID: id)
        // The device session replaces the password/SSO one: end that.
        _ = try? await send(APIRequest("POST", AppAuthRoute.logout), server, bearer: session.token)
        return enrolled
    }
}

/// An in-memory ``SessionStore`` (tests, and the first sign-in of an
/// enrollment before the record is saved).
public actor MemorySessionStore: SessionStore {
    private var sessions: [String: SessionCredential] = [:]
    public init() {}
    public func loadSession(workspace: String) async -> SessionCredential? { sessions[workspace] }
    public func saveSession(_ session: SessionCredential?, workspace: String) async { sessions[workspace] = session }
}

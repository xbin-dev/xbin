import Foundation
import Testing
@testable import XbinCore

@Suite struct ClientAuthTests {
    @Test func apiErrorReadsSignInFields() {
        let e = APIError(json(403, ["error": "sign-in too old", "stepUp": "password"]))
        #expect(e.status == 403 && e.message == "sign-in too old" && e.stepUp == "password" && e.reauth == nil)
        let s = APIError(json(403, ["error": "sso", "reauth": "sso"]))
        #expect(s.reauth == "sso")
        let plain = APIError(APIResponse(status: 502, body: Data("bad gateway\n".utf8)))
        #expect(plain.message == "bad gateway")
        let empty = APIError(APIResponse(status: 429))
        #expect(empty.message.contains("too many"))
    }

    @Test func requestHeadersAreCaseInsensitive() {
        var r = APIRequest("get", "/x", headers: ["authorization": "a"])
        r.setHeader("Authorization", "b")
        #expect(r.method == "GET" && r.headers == ["Authorization": "b"] && r.header("AUTHORIZATION") == "b")
        #expect(r.url(on: testOrigin)?.absoluteString == "https://xbin.example.com/x")
        #expect(URLComponent.encode("apps/dev box?&") == "apps%2Fdev%20box%3F%26")
        #expect(URLComponent.encodePath("/apps/dev box/") == "apps/dev%20box")
    }

    /// No session yet: the first request signs in with the device, attaches
    /// the bearer and the client header, and remembers the user.
    @Test func firstRequestSignsIn() async throws {
        let s = FakeServer()
        await deviceLoginRoutes(s)
        await s.on("GET /api/xbin/whoami") { r in
            r.header("Authorization") == "Bearer tok-1" ? json(200, ["id": "alice"]) : json(401, ["error": "no"])
        }
        let keys = FakeKeys()
        await keys.add(enrolledRecord().id)
        let store = MemorySessionStore()
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: store, clientHeader: "app/1.0")
        let r = try await auth.call(APIRequest("GET", "/api/xbin/whoami"))
        #expect(try r.json()["id"] == "alice")
        let log = await s.log
        #expect(log.map(\.path) == ["/login/device/challenge", "/login/device", "/api/xbin/whoami"])
        #expect(log.allSatisfy { $0.header("X-XBin-Client") == "app/1.0" })
        #expect(log[0].header("Authorization") == nil && log[1].header("Authorization") == nil)
        #expect(await store.loadSession(workspace: enrolledRecord().id)?.token == "tok-1")
        #expect(await auth.record.user.name == "Alice")
        #expect(await keys.prompts == 1)
    }

    /// Many requests hit the 401 of a dead session together (an xbind
    /// restart): one sign-in, one prompt, every request retried once.
    @Test func concurrent401sShareOneSignIn() async throws {
        let s = FakeServer()
        let logins = Box(0)
        await deviceLoginRoutes(s, logins: logins, delay: 20_000_000)
        await s.on("GET /api/xbin/components") { r in
            r.header("Authorization") == "Bearer tok-1" ? json(200, []) : json(401, ["error": "signed out"])
        }
        let keys = FakeKeys()
        await keys.add(enrolledRecord().id)
        let store = MemorySessionStore()
        await store.saveSession(SessionCredential(token: "dead", kind: .device), workspace: enrolledRecord().id)
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: store, clientHeader: "app/1")
        let statuses = try await withThrowingTaskGroup(of: Int.self) { g in
            for _ in 0..<8 { g.addTask { try await auth.send(APIRequest("GET", "/api/xbin/components")).status } }
            return try await g.reduce(into: [Int]()) { $0.append($1) }
        }
        #expect(statuses == Array(repeating: 200, count: 8))
        #expect(logins.value == 1)
        #expect(await keys.prompts == 1)
        #expect(await s.count("POST /login/device/challenge") == 1)
    }

    /// The device removed on the server: requests whose 401 comes after the
    /// first sign-in has failed take its answer instead of each asking
    /// again — every refused challenge counts against the address's sign-in
    /// throttle, and five of them locked out the person's own password for
    /// 30 s (D275). A new enrollment (another device id) signs in.
    @Test func aRemovedDeviceIsAskedOnce() async throws {
        let s = FakeServer()
        await deviceLoginRoutes(s, deviceId: "dev-2")
        let n = Box(0)
        await s.on("GET /api/xbin/components") { r in
            if r.header("Authorization") == "Bearer tok-1" { return json(200, []) }
            // (one after another: each 401 lands once the sign-in before it has failed)
            let i = n.value
            n.mutate { $0 += 1 }
            try? await Task.sleep(nanoseconds: UInt64(i) * 5_000_000)
            return json(401, ["error": "signed out"])
        }
        let keys = FakeKeys()
        await keys.add(enrolledRecord().id)
        let store = MemorySessionStore()
        await store.saveSession(SessionCredential(token: "dead", kind: .device), workspace: enrolledRecord().id)
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: store, clientHeader: "app/1")
        let refused = await withTaskGroup(of: Bool.self) { g in
            for _ in 0..<6 {
                g.addTask {
                    do { _ = try await auth.send(APIRequest("GET", "/api/xbin/components")); return false } catch {
                        return (error as? SignInError) == .deviceRemoved
                    }
                }
            }
            return await g.reduce(into: 0) { $0 += $1 ? 1 : 0 }
        }
        #expect(refused == 6)
        #expect(await s.count("POST /login/device/challenge") == 1)
        await #expect(throws: SignInError.deviceRemoved) { try await auth.signIn() }
        #expect(await s.count("POST /login/device/challenge") == 1)
        // enrolled again: another device id, which signs in
        await auth.update(record: enrolledRecord(deviceId: "dev-2"))
        #expect(try await auth.signIn().token == "tok-1")
        #expect(await s.count("POST /login/device/challenge") == 2)
    }

    /// A 401 after a successful re-sign is returned, not retried forever.
    @Test func noRetryLoop() async throws {
        let s = FakeServer()
        await deviceLoginRoutes(s)
        await s.on("GET /api/xbin/secret") { _ in json(401, ["error": "nope"]) }
        let keys = FakeKeys()
        await keys.add(enrolledRecord().id)
        let store = MemorySessionStore()
        await store.saveSession(SessionCredential(token: "stale", kind: .device), workspace: enrolledRecord().id)
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: store, clientHeader: "app/1")
        let r = try await auth.send(APIRequest("GET", "/api/xbin/secret"))
        #expect(r.status == 401)
        #expect(await s.count("GET /api/xbin/secret") == 2)            // stale → sign in → one retry
        #expect(await keys.prompts == 1)
        // A request that signs in first and still gets 401 isn't retried.
        let fresh = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: MemorySessionStore(),
                                  clientHeader: "app/1")
        #expect(try await fresh.send(APIRequest("GET", "/api/xbin/secret")).status == 401)
        #expect(await s.count("GET /api/xbin/secret") == 3)
        #expect(await keys.prompts == 2)
    }

    /// A device with a second key sends its signature and that key along; one
    /// without signs in as before, and the diagnostics say which it was.
    @Test func bothKeysSign() async throws {
        let keys = FakeKeys()
        await keys.add(enrolledRecord().id)
        for second in [DeviceSignature.Second(publicKey: Data([1, 2]), signature: Data([3]), proof: Data([4])), nil] {
            let s = FakeServer()
            await deviceLoginRoutes(s)
            await keys.setSecond(second)
            let auth = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: MemorySessionStore(), clientHeader: "x")
            let lines = Box<[String]>([])
            await auth.observeSignIns { e in lines.mutate { $0.append(e.logLine) } }
            _ = try await auth.signIn()
            let sent = body(try #require(await s.log.last { $0.path == "/login/device" }))
            #expect(sent["mldsa65"] == (second == nil ? nil : ["publicKey": "AQI", "signature": "Aw", "proof": "BA"]))
            #expect(lines.value.contains { $0.contains(second == nil ? "with the P-256 key;" : "with both keys (P-256, ML-DSA-65);") })
        }
    }

    @Test func signInFailuresAreTyped() async throws {
        let keys = FakeKeys()
        await keys.add(enrolledRecord().id)
        // 404 on the challenge: the device was removed.
        let gone = FakeServer()
        await deviceLoginRoutes(gone, deviceId: "dev-other")
        let a = WorkspaceAuth(record: enrolledRecord(), transport: gone, keys: keys, sessions: MemorySessionStore(), clientHeader: "x")
        await #expect(throws: SignInError.deviceRemoved) { try await a.signIn() }

        // 403 {reauth:"sso"} and a plain 403.
        for (resp, want) in [(json(403, ["error": "sso", "reauth": "sso"]), SignInError.ssoRequired),
                             (json(403, ["error": "account disabled"]), SignInError.disabled("account disabled")),
                             (json(401, ["error": "signature"]), SignInError.rejected("signature")),
                             (json(429, ["error": "slow down"]), SignInError.throttled)] {
            let s = FakeServer()
            await deviceLoginRoutes(s)
            await s.on("POST /login/device") { _ in resp }
            let b = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: MemorySessionStore(), clientHeader: "x")
            await #expect(throws: want) { try await b.signIn() }
        }

        // The user cancels Face ID.
        let s = FakeServer()
        await deviceLoginRoutes(s)
        await keys.setFailNext(.cancelled)
        let c = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: MemorySessionStore(), clientHeader: "x")
        await #expect(throws: SignInError.cancelled) { try await c.signIn() }
        #expect(SignInError.deviceRemoved.needsEnrollment && !SignInError.cancelled.needsEnrollment)
    }

    // MARK: A workspace that doesn't answer (D402)

    /// The first ask goes into a dead connection: after 15 s the transport
    /// is told, and the ask on the connection it then has signs in.
    @Test func aChallengeNobodyAnswersIsAskedForAgain() async throws {
        let s = FakeServer(), clock = ManualClock(), keys = FakeKeys()
        await deviceLoginRoutes(s)
        await keys.add(enrolledRecord().id)
        let t = DeadUntilDoubted(s, dead: "/login/device/challenge")
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: t, keys: keys, sessions: MemorySessionStore(), clientHeader: "x",
                                 sleep: { await clock.sleep($0) })
        let events = Box<[SignInEvent]>([])
        await auth.observeSignIns { e in events.mutate { $0.append(e) } }
        let run = Task { try await auth.signIn() }
        await until("the challenge unanswered") { t.hung.value == 1 && clock.sleeping == 1 }
        #expect(events.value == [.reaching], "nothing says it signs yet")
        clock.advance(15)
        #expect(try await run.value.token == "tok-1")
        #expect(t.doubts.value == ["the workspace didn't answer the sign-in in 15 s"] && t.prepared.value == 4)
        #expect(await keys.prompts == 1)
        #expect(events.value.map(\.kind) == ["reaching", "signing", "signed", "succeeded"])
    }

    /// Never answered: a network failure that says which request, tried
    /// twice, and Face ID never asked.
    @Test func aWorkspaceThatNeverAnswersSaysSo() async throws {
        let s = FakeServer(), clock = ManualClock(), keys = FakeKeys()
        await keys.add(enrolledRecord().id)
        let t = DeadUntilDoubted(s, dead: "/login/device/challenge", revives: false)
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: t, keys: keys, sessions: MemorySessionStore(), clientHeader: "x",
                                 sleep: { await clock.sleep($0) })
        let run = Task { try await auth.signIn() }
        for n in 1...2 {
            await until("ask \(n)") { t.hung.value == n && clock.sleeping == 1 }
            clock.advance(15)
        }
        let f = await #expect(throws: (any Error).self) { try await run.value }
        let r = RefreshFailure(try #require(f))
        #expect(r == .network(text: "The request timed out.", reason: "the workspace didn't answer the sign-in in 15 s", offline: false))
        #expect(r.retries && RefreshWords.headline(r, step: .signIn) == "Can't connect")
        #expect(await keys.prompts == 0)
    }

    /// The signature is sent once: its nonce is spent, and a second answer
    /// would read as a refused key ("add the device again").
    @Test func theSignatureIsNeverSentTwice() async throws {
        let s = FakeServer(), clock = ManualClock(), keys = FakeKeys()
        await deviceLoginRoutes(s)
        await keys.add(enrolledRecord().id)
        let t = DeadUntilDoubted(s, dead: "/login/device")
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: t, keys: keys, sessions: MemorySessionStore(), clientHeader: "x",
                                 sleep: { await clock.sleep($0) })
        let run = Task { try await auth.signIn() }
        await until("the signature unanswered") { t.hung.value == 1 && clock.sleeping == 1 }
        clock.advance(15)
        let f = await #expect(throws: (any Error).self) { try await run.value }
        #expect(NetworkFailure.reason(try #require(f)) == "the workspace didn't answer this device's signature in 15 s")
        #expect(t.hung.value == 1 && t.doubts.value.count == 1)
        #expect(try await auth.signIn().token == "tok-1", "the next sign-in starts afresh")
    }

    /// The way there down: its own failure, no request sent, nothing timed.
    @Test func noRequestBeforeTheWayThereIsUp() async throws {
        let s = FakeServer(), keys = FakeKeys()
        await deviceLoginRoutes(s)
        await keys.add(enrolledRecord().id)
        let t = DeadUntilDoubted(s, dead: "-")
        let down = NetworkFailure.error(.timedOut, underlying: DeadlineExceeded(what: "reaching the workspace through its relay", seconds: 30))
        t.down.value = down
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: t, keys: keys, sessions: MemorySessionStore(), clientHeader: "x")
        let f = await #expect(throws: (any Error).self) { try await auth.signIn() }
        #expect(NetworkFailure.reason(try #require(f)) == "reaching the workspace through its relay took longer than 30 s")
        #expect(await s.log.isEmpty)
        #expect(t.prepared.value == 1 && t.doubts.value.isEmpty)
    }

    /// Without a device (a development token), a 401 ends the session.
    @Test func tokenSessionCannotResign() async throws {
        let s = FakeServer()
        await s.on("GET /api/xbin/whoami") { _ in json(401, ["error": "bad token"]) }
        var rec = enrolledRecord()
        rec.deviceId = nil
        let store = MemorySessionStore()
        await store.saveSession(SessionCredential(token: "t", kind: .token), workspace: rec.id)
        let auth = WorkspaceAuth(record: rec, transport: s, keys: FakeKeys(), sessions: store, clientHeader: "x")
        #expect(await auth.canResign == false)
        let r = try await auth.send(APIRequest("GET", "/api/xbin/whoami"))
        #expect(r.status == 401)
        #expect(await auth.credential == nil)
        await #expect(throws: SignInError.notEnrolled) { try await auth.signIn() }
    }

    @Test func expiredSessionIsRenewedBeforeUse() async throws {
        let s = FakeServer(), clock = TestClock()
        await deviceLoginRoutes(s, now: { clock.now })
        await s.on("GET /x") { r in json(r.header("Authorization") == "Bearer tok-1" ? 200 : 401, [:]) }
        let keys = FakeKeys()
        await keys.add(enrolledRecord().id)
        let store = MemorySessionStore()
        await store.saveSession(SessionCredential(token: "old", kind: .device, expiresMax: clock.now.addingTimeInterval(-1)),
                                workspace: enrolledRecord().id)
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: store, clientHeader: "x",
                                 now: { clock.now })
        #expect(try await auth.send(APIRequest("GET", "/x")).status == 200)
        #expect(await s.count("GET /x") == 1) // no wasted 401 round trip
    }

    /// A session used all day lives on: its idle end moves with its use, here as on the workspace, and is kept.
    @Test func aUsedSessionDoesNotLapse() async throws {
        let s = FakeServer(), clock = TestClock(), keys = FakeKeys(), store = MemorySessionStore(), id = enrolledRecord().id
        await deviceLoginRoutes(s, now: { clock.now })
        await s.on("GET /x") { r in json(r.header("Authorization") == "Bearer tok-1" ? 200 : 401, [:]) }
        await s.on("GET /api/xbin/whoami") { r in json(r.header("Authorization") == "Bearer tok-1" ? 200 : 401, ["id": "alice"]) }
        await keys.add(id)
        func app() -> WorkspaceAuth {
            WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: store, clientHeader: "x", now: { clock.now })
        }
        let auth = app()
        #expect(try await auth.signInIfNeeded())
        for _ in 0..<10 { // two and a half days, a request every 6 h and a bit
            clock.advance(6.1 * 3600)
            _ = try await auth.send(APIRequest("GET", "/x"))
        }
        #expect(await store.loadSession(workspace: id)?.mayHaveLapsed(at: clock.now) == false, "what is kept says so too")
        #expect(try await app().signInIfNeeded() == false)
        #expect(await keys.prompts == 1)
        #expect(await s.count("GET /api/xbin/whoami") == 0)
        // unused for longer than that, as far as the app knows, but alive (another use kept it): asked, no prompt
        clock.advance(13 * 3600)
        #expect(try await app().signInIfNeeded() == false)
        #expect(await keys.prompts == 1)
        #expect(await s.count("GET /api/xbin/whoami") == 1)
        // and over: one prompt, in the sign-in's own step
        clock.advance(13 * 3600)
        await s.on("GET /api/xbin/whoami") { r in json(r.header("Authorization") == "Bearer tok-2" ? 200 : 401, ["id": "alice"]) }
        let logins = Box(1)
        await deviceLoginRoutes(s, logins: logins, now: { clock.now })
        #expect(try await app().signInIfNeeded())
        #expect(await keys.prompts == 2)
    }

    /// The app started behind a locked screen, where the Keychain gives nothing: unlocked, the session is there.
    @Test func aStoreThatCouldNotBeReadIsReadAgain() async throws {
        final class Locked: SessionStore {
            let locked = Box(true), inner = MemorySessionStore()
            func loadSession(workspace: String) async -> SessionCredential? { locked.value ? nil : await inner.loadSession(workspace: workspace) }
            func saveSession(_ c: SessionCredential?, workspace: String) async { await inner.saveSession(c, workspace: workspace) }
        }
        let s = FakeServer(), keys = FakeKeys(), store = Locked(), gate = SignInGate(), id = enrolledRecord().id
        await deviceLoginRoutes(s)
        await s.on("GET /x") { r in json(r.header("Authorization") == "Bearer kept" ? 200 : 401, [:]) }
        await keys.add(id)
        await store.inner.saveSession(SessionCredential(token: "kept", kind: .device), workspace: id)
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: store, clientHeader: "x", gate: gate)
        await #expect(throws: SignInError.notOpen) { try await auth.send(APIRequest("GET", "/x")) } // the background refresh
        #expect(await auth.waitsToBeOpened)
        store.locked.value = false
        gate.setOpen(id)
        #expect(try await auth.send(APIRequest("GET", "/x")).status == 200)
        #expect(await keys.prompts == 0)
    }

    /// Requests that come while the kept session is being read wait for it.
    @Test func requestsDuringTheReadWaitForIt() async throws {
        final class Slow: SessionStore {
            func loadSession(workspace: String) async -> SessionCredential? {
                for _ in 0..<50 { await Task.yield() }
                return SessionCredential(token: "kept", kind: .device)
            }
            func saveSession(_ c: SessionCredential?, workspace: String) async {}
        }
        let s = FakeServer(), keys = FakeKeys()
        await deviceLoginRoutes(s)
        await keys.add(enrolledRecord().id)
        await s.on("GET /x") { r in json(r.header("Authorization") == "Bearer kept" ? 200 : 401, [:]) }
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: keys, sessions: Slow(), clientHeader: "x")
        let got = try await withThrowingTaskGroup(of: Int.self) { g in
            for _ in 0..<8 { g.addTask { try await auth.send(APIRequest("GET", "/x")).status } }
            return try await g.reduce(into: Set<Int>()) { $0.insert($1) }
        }
        #expect(got == [200])
        #expect(await keys.prompts == 0)
    }

    @Test func signOutPostsLogoutAndForgets() async throws {
        let s = FakeServer()
        let seen = Box<String?>(nil)
        await s.on("POST /logout") { r in seen.value = r.header("Authorization"); return APIResponse(status: 204) }
        let store = MemorySessionStore()
        await store.saveSession(SessionCredential(token: "t1", kind: .device), workspace: enrolledRecord().id)
        let auth = WorkspaceAuth(record: enrolledRecord(), transport: s, keys: FakeKeys(), sessions: store, clientHeader: "x")
        await auth.signOut()
        #expect(seen.value == "Bearer t1")
        #expect(await store.loadSession(workspace: enrolledRecord().id) == nil)
    }

    // MARK: Enrollment

    @Test func enrollRedeemsTheCodeThenSignsIn() async throws {
        let s = FakeServer()
        let seen = Box<JSONValue>(.null)
        await s.on("POST /api/xbin/devices/enroll") { r in
            seen.value = body(r)
            return json(200, ["deviceId": "dev-1", "user": "alice", "origin": "https://xbin.example.com", "name": "Phone"])
        }
        await deviceLoginRoutes(s)
        let keys = FakeKeys()
        let e = Enrollment(transport: s, keys: keys, clientHeader: "app/1", platform: "ios")
        let (rec, session) = try await e.enroll(server: testOrigin, code: "k3dq-aaaa bbbb cccc dddd eeee ff",
                                                deviceName: "Phone", workspaceID: "abc")
        #expect(seen.value["code"] == "K3DQAAAABBBBCCCCDDDDEEEEFF")
        #expect(seen.value["platform"] == "ios" && seen.value["name"] == "Phone")
        #expect(seen.value["publicKey"]?.stringValue.flatMap(Base64URL.decode) == keys.spki)
        #expect(rec.id == "abc" && rec.deviceId == "dev-1" && rec.deviceOrigin == "https://xbin.example.com")
        #expect(session.token == "tok-1" && session.kind == .device && session.userName == "Alice")
        #expect(await keys.hasKey(workspace: "abc"))
    }

    @Test func enrollFailuresDropTheKey() async throws {
        let keys = FakeKeys()
        let e0 = Enrollment(transport: FakeServer(), keys: keys, clientHeader: "x", platform: "ios")
        await #expect(throws: Enrollment.Failure.badCode) {
            try await e0.enroll(server: testOrigin, code: "short", deviceName: "p")
        }
        for (status, want) in [(401, Enrollment.Failure.codeRefused("used")), (400, .badKey("used")), (409, .deviceLimit("used"))] {
            let s = FakeServer()
            await s.on("POST /api/xbin/devices/enroll") { _ in json(status, ["error": "used"]) }
            let e = Enrollment(transport: s, keys: keys, clientHeader: "x", platform: "ios")
            await #expect(throws: want) {
                try await e.enroll(server: testOrigin, code: String(repeating: "A", count: 26), deviceName: "p", workspaceID: "w\(status)")
            }
            #expect(await keys.hasKey(workspace: "w\(status)") == false)
        }
    }

    @Test func enrollAfterPasswordSignIn() async throws {
        let s = FakeServer()
        await s.on("POST /api/xbin/login") { r in
            body(r)["password"] == "pw" ? json(200, try! Resources.json("server/login.json")) : json(401, ["error": "invalid"])
        }
        let minted = Box(0)
        await s.on("POST /api/xbin/devices/enroll-code") { r in
            guard r.header("Authorization") == "Bearer 0123456789abcdef-session-token" else { return json(401, [:]) }
            minted.mutate { $0 += 1 }
            if minted.value == 1 { return json(403, ["error": "too old", "stepUp": "password"]) }
            guard body(r)["password"] == "pw" else { return json(403, ["error": "wrong", "stepUp": "password"]) }
            return json(200, try! Resources.json("server/enroll-code.json"))
        }
        await s.on("POST /api/xbin/devices/enroll") { r in
            body(r)["code"] == "5LFWAATWHIMB7TQTXQUOCXCR7U"
                ? json(200, ["deviceId": "dev-1", "user": "admin", "origin": "https://xbin.example.com", "name": "P"])
                : json(401, ["error": "code"])
        }
        await deviceLoginRoutes(s)
        let loggedOut = Box(false)
        await s.on("POST /logout") { _ in loggedOut.value = true; return APIResponse(status: 204) }
        let e = Enrollment(transport: s, keys: FakeKeys(), clientHeader: "x", platform: "ios")
        await #expect(throws: Enrollment.Failure.invalidCredentials) {
            try await e.passwordLogin(server: testOrigin, username: "admin", password: "no")
        }
        let pw = try await e.passwordLogin(server: testOrigin, username: "admin", password: "pw")
        #expect(pw.kind == .password && pw.userID == "admin" && pw.role == "admin")
        await #expect(throws: Enrollment.Failure.stepUp("password")) {
            try await e.enrollSignedIn(server: testOrigin, session: pw, deviceName: "P")
        }
        let (rec, dev) = try await e.enrollSignedIn(server: testOrigin, session: pw, deviceName: "P", password: "pw")
        #expect(rec.deviceId == "dev-1" && dev.kind == .device)
        #expect(loggedOut.value)
    }

    @Test func credentialExpiry() {
        let now = Date(timeIntervalSince1970: 1000)
        #expect(!SessionCredential(token: "t", kind: .device).isExpired(at: now))
        let idle = SessionCredential(token: "t", kind: .device, expiresIdle: now)
        #expect(!idle.isExpired(at: now) && idle.mayHaveLapsed(at: now) && !idle.mayHaveLapsed(at: now.addingTimeInterval(-1)))
        #expect(SessionCredential(token: "t", kind: .device, expiresMax: now.addingTimeInterval(-1)).isExpired(at: now))
        let s = SessionCredential(try! AppSession(json: Resources.json("server/login.json")), kind: .password)
        #expect(s.expiresIdle == Date(timeIntervalSince1970: 1_790_451_918) && s.userName == "Dev Admin")
        let round = try! JSONDecoder().decode(SessionCredential.self, from: JSONEncoder().encode(s))
        #expect(round == s)
    }
}

/// A transport whose connection is dead for one path (requests to it hang
/// until cancelled) until it is told to doubt it.
final class DeadUntilDoubted: APITransport {
    let server: FakeServer
    let dead: String
    let revives: Bool
    let hung = Box(0), prepared = Box(0), doubts = Box<[String]>([]), down = Box<NSError?>(nil)

    init(_ server: FakeServer, dead: String, revives: Bool = true) {
        self.server = server
        self.dead = dead
        self.revives = revives
    }

    func prepare() async throws {
        prepared.mutate { $0 += 1 }
        if let e = down.value { throw e }
    }

    func doubt(_ why: String) async { doubts.mutate { $0.append(why) } }

    func send(_ request: APIRequest, to origin: ServerOrigin) async throws -> APIResponse {
        if request.path == dead, !revives || doubts.value.isEmpty {
            hung.mutate { $0 += 1 }
            try await Task.sleep(nanoseconds: .max / 2) // (ends as it is cancelled)
        }
        return try await server.send(request, to: origin)
    }
}

extension SignInEvent {
    var kind: String { "\(self)".split(separator: "(").first.map(String.init) ?? "" }
}

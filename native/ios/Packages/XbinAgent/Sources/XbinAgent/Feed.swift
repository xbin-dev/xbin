import Foundation

// AgentSessionFeed keeps one session's transcript current (plans/native.md
// §13: "applies by seq, refetches on gaps, reconnect and foreground"). It
// holds a WINDOW of the log (D130, AgentWindow): it opens on the tail page
// (an xbind that does not page answers the whole replay instead), a small
// one, so a phone on a slow link reads the end within a second (D416), and
// follows the log from there (`?follow=1`, reconnecting with backoff). Older
// pages load as the reader nears the top (`loadOlder`), whole pages far from
// what the reader sees unload (`keep`), and those below come back
// (`loadNewer`) or the tail is read again (`jumpToLatest`). The live tail
// grown past a few pages is split where the server cuts its tail page, so
// its top can go.
//
// The follow stream is what a conversation reads, and all it reads: the
// app's `/ws/events` socket asks for no `session` events (`skip=session`),
// so each event comes to the phone once, and no other conversation's comes
// at all. What the socket is still good for is to say that something was
// missed: it reopened after a gap, or the session's status it tells of is
// not the one the stream brought (`told`): then, as when the app returns to
// the foreground, the stream is opened anew from the cursor (`reconnect`).
// When more was missed than a page weighs (a night's work, a resume's
// replay), the stream is let go and the tail page read instead (`Flood`).
// (An xbind that knows no `skip=` sends the frames too: `receive` takes them,
// and one the stream brought already changes nothing.)
//
// The screen observes `updates()` — published only when the window changed;
// the actions answer through the client and then catch up at once (the web
// does the same), so the answer shows even before the live stream carries
// it. `followStates()` says whether the live stream is open.
//
// A past session (`past`) is read the same way, a page at a time, with
// nothing to follow.

public actor AgentSessionFeed {
    public nonisolated let client: AgentClient
    public nonisolated let sessionID: String
    /// What a page is asked for at most: its events, and their weight.
    public struct PageSize: Sendable, Hashable {
        public var events: Int
        public var bytes: Int
        public init(events: Int, bytes: Int) { (self.events, self.bytes) = (events, bytes) }
    }

    /// A past session's log, by its history entry: read-only.
    public nonisolated let past: Bool
    /// An older page.
    public nonisolated let olderPage: PageSize
    /// The tail page: the first read, a re-read of the tail.
    public nonisolated let tailPage: PageSize
    /// The older pages' event limit.
    public nonisolated var pageLimit: Int { olderPage.events }
    /// What is loaded of the log, and the session's digest.
    public private(set) var window = AgentWindow()
    /// The session is gone server-side (404) or reported exited/error: no
    /// more polling; the transcript stays readable.
    public private(set) var ended = false
    /// The session it was opened again as (docs/protocol/agents.md §A session
    /// opened again), by its own last word or by xbind's to a read of it. It
    /// isn't read or followed any more, and hasn't ended.
    public private(set) var next: String?
    /// The last refusal an action or a catch-up hit (shown in the status line).
    public private(set) var lastError: AgentAPIError?
    /// Plan feedback waiting for the rejected turn to settle.
    public private(set) var followUp: FollowUp?
    /// Text handed back to the composer (a follow-up that could not be sent).
    public private(set) var returnedDraft: String?

    public struct FollowUp: Sendable, Hashable {
        public var text: String
        /// Send once a status after this seq says idle.
        public var after: UInt64
    }

    /// The live stream (`run()`), as a screen shows it.
    public enum FollowState: Sendable, Hashable {
        /// Opening it (the first time, or again after it ended).
        case connecting
        /// Open: events arrive as the agent logs them.
        case live
        /// It can't be opened (retrying with backoff): why. Also when an
        /// attempt has had no answer for `stallAfter`.
        case failing(String)
        /// The session is gone: nothing more to follow.
        case ended
        /// It was opened again as another session, whose log goes on.
        case goesOn(String)
    }

    /// The live stream's state now.
    public private(set) var followState = FollowState.connecting

    private var subscribers: [Int: AsyncStream<AgentWindow>.Continuation] = [:]
    private var followSubscribers: [Int: AsyncStream<FollowState>.Continuation] = [:]
    private var nextSub = 0
    private var attempt = 0
    /// The stream's turn now (one opening of it, or the wait before the next), while `run()` runs.
    private var turn: Task<Next, Never>?
    private var again = false
    /// The status the workspace last told of (`told`).
    private var lastTold: SessionStatus?
    private var loadingOlder = false
    private var loadingNewer = false
    private var splitting = false
    private var reading: Task<Void, any Error>?
    private let sleep: @Sendable (Duration) async throws -> Void
    private let stallAfter: Duration

    /// `sleep` is injectable for tests (reconnect backoff); `stallAfter` is
    /// how long an attempt to open the stream may go unanswered before it
    /// counts as failing (it keeps waiting).
    public init(client: AgentClient, sessionID: String, past: Bool = false,
                pageLimit: Int = AgentWindow.pageLimit, pageBytes: Int = AgentWindow.pageBytes,
                tailLimit: Int = AgentWindow.tailLimit, tailBytes: Int = AgentWindow.tailBytes,
                stallAfter: Duration = .seconds(10),
                sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }) {
        self.client = client
        self.sessionID = sessionID
        self.past = past
        olderPage = PageSize(events: pageLimit, bytes: pageBytes)
        tailPage = PageSize(events: tailLimit, bytes: tailBytes)
        self.stallAfter = stallAfter
        self.sleep = sleep
    }

    /// The transcript now and after every change.
    public func updates() -> AsyncStream<AgentWindow> {
        let (stream, cont) = AsyncStream<AgentWindow>.makeStream(bufferingPolicy: .bufferingNewest(1))
        let k = nextSub
        nextSub += 1
        subscribers[k] = cont
        cont.yield(window)
        cont.onTermination = { [weak self] _ in
            Task { await self?.unsubscribe(k) }
        }
        return stream
    }

    private func unsubscribe(_ k: Int) { subscribers[k] = nil }

    /// The live stream's state now and after every change.
    public func followStates() -> AsyncStream<FollowState> {
        let (stream, cont) = AsyncStream<FollowState>.makeStream(bufferingPolicy: .bufferingNewest(1))
        let k = nextSub
        nextSub += 1
        followSubscribers[k] = cont
        cont.yield(followState)
        cont.onTermination = { [weak self] _ in
            Task { await self?.unfollow(k) }
        }
        return stream
    }

    private func unfollow(_ k: Int) { followSubscribers[k] = nil }

    private func setFollow(_ s: FollowState) {
        guard s != followState else { return }
        followState = s
        for c in followSubscribers.values { c.yield(s) }
    }

    /// An attempt still unanswered after `stallAfter` counts as failing.
    private func stalled(_ n: Int) {
        guard n == attempt, followState == .connecting else { return }
        setFollow(.failing("no answer from the server"))
    }

    private func publish() {
        for c in subscribers.values { c.yield(window) }
    }

    // MARK: sync

    /// Reads the tail page and starts over from it — the open, a resume's
    /// replay, "jump to latest". Concurrent calls share one read.
    private func readTail() async throws {
        if let r = reading { return try await r.value }
        let r = Task { try await self.readTailOnce() }
        reading = r
        defer { reading = nil }
        try await r.value
    }

    private func readTailOnce() async throws {
        await start(at: try await page(tailPage))
    }

    /// Starts over from a tail page. By weight it can end up with nothing
    /// to read in it — a status, the card before it heavier than a page —
    /// so the page before it is asked for at once.
    private func start(at p: EventsPage) async {
        window.open(tail: p)
        lastError = nil
        afterApply(changed: true)
        for _ in 0..<4 where window.items.isEmpty && window.hasOlder {
            guard await loadOlder() else { return }
        }
    }

    private func page(_ size: PageSize, before: UInt64 = 0) async throws -> EventsPage {
        if past {
            let t = try await client.historyPage(sessionID, before: before, limit: size.events, bytes: size.bytes)
            meta = t.meta
            return t.page
        }
        return try await client.page(sessionID, before: before, limit: size.events, bytes: size.bytes)
    }

    /// A past session's entry, once a page of it was read.
    public private(set) var meta: HistoryEntry?

    /// Re-reads the tail page and starts over from it (a resume's replay,
    /// the jump to latest). A 404 ends the feed.
    public func openTail() async {
        do {
            try await readTail()
        } catch let e as AgentAPIError {
            refused(e)
            publish()
        } catch {
            publish()
        }
    }

    /// Re-reads the log after the cursor (on a skipped seq, a reconnect, a
    /// return to the foreground); before anything was read, the tail. A 404
    /// ends the feed.
    public func catchUp() async {
        if next != nil { return }
        guard window.isOpen else { return await openTail() }
        if past { return }
        let v = window.version, hadError = lastError != nil
        do {
            let since = window.lastSeq
            let page = try await client.events(sessionID, since: since)
            window.apply(page: page, since: since)
            lastError = nil
            afterApply(changed: window.version != v || hadError)
        } catch let e as AgentAPIError {
            refused(e)
            publish()
        } catch {
            publish()
        }
    }

    /// A `/ws/events` frame (ignored unless it is this session's). One the
    /// follow stream already delivered changes nothing and publishes nothing.
    public func receive(_ hub: SessionHubEvent) async {
        guard hub.sessionID == sessionID else { return }
        if hub.isReplayed { return await openTail() }
        guard window.isOpen else { return } // the first read brings it
        let v = window.version
        if case .refetch = window.receiveLive(hub.event) {
            await catchUp()
            return
        }
        afterApply(changed: window.version != v)
    }

    /// Follows the log until the session ends or the task is cancelled:
    /// the tail page first, then the stream from its cursor; on a drop
    /// re-read and reconnect with backoff (0.5 s doubling to 15 s; reset
    /// once events flow, and by ``reconnect()``). A past session: its tail
    /// page, and that is all.
    ///
    /// It asks from one event before the cursor: the answer then starts with
    /// an event it already has (skipped by seq), so the stream opens at once
    /// even on a session with nothing new to say — xbind before 2026-09-27
    /// sent a follow's response head only with its first event, and a client
    /// waiting for it hung until its request timed out.
    public func run() async {
        var backoff = Duration.milliseconds(500)
        while past, !Task.isCancelled, !ended {
            if !window.isOpen { await openTail() }
            if window.isOpen || ended {
                markEnded()
                return publish()
            }
            setFollow(.failing(lastError?.description ?? "no answer from the server"))
            try? await sleep(backoff)
            backoff = min(backoff * 2, .seconds(15))
        }
        var missing = 0 // reads that found it gone while another was to take its place
        while !Task.isCancelled, !ended, next == nil {
            // its agent is gone and what waited has begun: which session goes on is said in a moment, or by nobody
            if window.state.goesOn {
                missing += 1
                if missing > Self.nextAsked { markEnded(); return publish() }
            }
            let wait = backoff
            let t = Task { await self.follow(thenWait: wait) }
            turn = t
            let next = await withTaskCancellationHandler { await t.value } onCancel: { t.cancel() }
            turn = nil
            if again {
                again = false
                backoff = .milliseconds(500)
                continue
            }
            switch next {
            case .now: backoff = .milliseconds(500)
            case .flowed: backoff = .seconds(1)
            case .nothing: backoff = min(backoff * 2, .seconds(15))
            }
        }
    }

    /// How a turn of the stream ended.
    private enum Next {
        /// Open it again at once (a page took the place of what it was bringing).
        case now
        /// It had brought events, and the wait after it is over.
        case flowed
        case nothing
    }

    /// One turn: the stream opened and read to its end, then the wait before
    /// the next (`wait`; half a second once events flowed).
    private func follow(thenWait wait: Duration) async -> Next {
        if case .failing = followState {} else { setFollow(.connecting) }
        var flowed = false
        do {
            switch try await read(try await open()) {
            case .overtaken:
                if await rejoin() { return .now }
            case .ended(let some):
                flowed = some
                if Task.isCancelled { return .nothing }
                // the server ends the stream when the session goes; a proxy may cut it too
                await catchUp()
                if window.state.isEnded, !window.state.goesOn, !ended { markEnded(); publish() }
            case .dropped(let some):
                // A drop (an idle stream timing out included): reconnect
                // quietly — the stream was open, and the next one replays
                // from the cursor.
                flowed = some
            }
        } catch let e as AgentAPIError where e.isNotFound {
            refused(e)
            publish()
        } catch {
            // Not opened: the screen says why while it retries.
            if !Task.isCancelled { setFollow(.failing((error as? AgentAPIError)?.description ?? error.localizedDescription)) }
        }
        if ended || next != nil || Task.isCancelled { return .nothing }
        try? await sleep(flowed ? .milliseconds(500) : wait)
        return flowed ? .flowed : .nothing
    }

    private enum Read {
        case ended(flowed: Bool)
        case dropped(flowed: Bool)
        /// It was bringing more than a page weighs: let go.
        case overtaken
    }

    private func read(_ stream: AsyncThrowingStream<AgentClient.Followed, any Error>) async throws -> Read {
        setFollow(.live)
        var flowed = false
        var flood = Flood(limit: olderPage.bytes)
        do {
            for try await l in stream {
                if flowed { flood.took(l.bytes) } // (the first is the one asked from: it is here already)
                flowed = true
                let v = window.version
                if case .refetch = window.receiveStream(l.event) {
                    await catchUp()
                } else {
                    afterApply(changed: window.version != v)
                }
                if window.paged, window.following, flood.over { return .overtaken }
            }
            return .ended(flowed: flowed)
        } catch {
            return .dropped(flowed: flowed)
        }
    }

    /// Says when a stream brings more than a page weighs, faster than an
    /// agent works: what it brings then is what was missed.
    struct Flood {
        /// Bytes it may bring at once; `perSecond` more each second.
        let limit: Int
        var perSecond = 16 << 10
        private var room: Double
        private var at: ContinuousClock.Instant

        init(limit: Int, at: ContinuousClock.Instant = .now) {
            self.limit = limit
            room = Double(limit)
            self.at = at
        }

        /// It brought an event of `bytes`.
        mutating func took(_ bytes: Int, at now: ContinuousClock.Instant = .now) {
            let d = (now - at).components
            let secs = Double(d.seconds) + Double(d.attoseconds) / 1e18
            room = min(Double(limit), room + secs * Double(perSecond)) - Double(bytes)
            at = now
        }

        var over: Bool { limit > 0 && room < 0 }
    }

    /// The tail page in place of what was missed: the events after the
    /// cursor when it reaches back to it, else the window starts over from
    /// it, its older pages read as the reader goes up. False: it could not be read.
    private func rejoin() async -> Bool {
        guard let p = try? await page(tailPage) else { return false }
        if p.isPage, let first = p.events.first?.seq, first > window.lastSeq + 1, window.following {
            await start(at: p)
        } else {
            window.apply(events: p.events, since: window.lastSeq)
            lastError = nil
            afterApply(changed: true)
        }
        return true
    }

    /// Opens the stream anew, at once: the app is in front again, or the
    /// workspace's socket reopened after a gap. A stream the network let go
    /// of can look open for a minute; the new one starts at the cursor, so
    /// nothing is lost and nothing comes twice.
    public func reconnect() async {
        guard !ended, !past, next == nil else { return }
        guard let turn else { return await catchUp() }
        again = true
        turn.cancel()
    }

    /// The workspace says the session's status is `s` (the directory's
    /// `term` event). When the stream has not brought it two seconds later,
    /// and nothing else either, it is held up on the way: it is opened anew.
    public func told(status s: SessionStatus) async {
        lastTold = s
        guard !ended, window.isOpen, window.state.status != s else { return }
        let seen = window.lastSeq
        try? await sleep(.seconds(2))
        guard !ended, lastTold == s, window.state.status != s, window.lastSeq == seen else { return }
        await reconnect()
    }

    /// Reads the tail when nothing is loaded yet, then opens the stream from
    /// one event before the cursor. An attempt with no answer after
    /// `stallAfter` counts as failing while it keeps waiting.
    private func open() async throws -> AsyncThrowingStream<AgentClient.Followed, any Error> {
        attempt += 1
        let n = attempt, stallAfter = self.stallAfter
        let watchdog = Task { [weak self] in
            try? await Task.sleep(for: stallAfter)
            if Task.isCancelled { return }
            await self?.stalled(n)
        }
        defer { watchdog.cancel() }
        if !window.isOpen { try await readTail() }
        let last = window.lastSeq
        return try await client.followed(sessionID, since: last > 0 ? last - 1 : 0)
    }

    // MARK: the reader's window

    /// Loads the page above the loaded ones (the reader nears the top).
    /// False: nothing older, a load already running, or it failed.
    @discardableResult
    public func loadOlder() async -> Bool {
        guard window.isOpen, window.paged, window.hasOlder, !loadingOlder else { return false }
        loadingOlder = true
        defer { loadingOlder = false }
        let before = window.firstSeq
        do {
            let p = try await page(olderPage, before: before)
            let v = window.version
            window.prepend(p, before: before)
            if window.version != v { publish() }
            return true
        } catch let e as AgentAPIError {
            refused(e)
            publish()
            return false
        } catch {
            return false
        }
    }

    /// Fetches back the first dropped page below the loaded ones (the
    /// reader scrolls down towards it); the old tail comes back live.
    @discardableResult
    public func loadNewer() async -> Bool {
        guard let req = window.newerRequest, !loadingNewer else { return false }
        loadingNewer = true
        defer { loadingNewer = false }
        do {
            let evs: [AgentEvent]
            switch req {
            case .page(let before, let limit): evs = try await page(PageSize(events: limit, bytes: 0), before: before).events
            case .since(let s): evs = past ? try await page(tailPage).events : try await client.events(sessionID, since: s).events
            }
            let v = window.version
            window.appendNewer(evs, for: req)
            afterApply(changed: window.version != v)
            return true
        } catch let e as AgentAPIError {
            refused(e)
            publish()
            return false
        } catch {
            return false
        }
    }

    /// "Jump to latest": the reader follows the bottom again; what is
    /// below the loaded rows (the tail among it) is read again from the tail.
    public func jumpToLatest() async {
        window.setFollowing(true)
        if window.hasNewer { await openTail() } else { publish() }
    }

    /// The reader is at the bottom (nothing is new any more), or left it.
    public func setAtBottom(_ on: Bool) {
        let v = window.version
        window.setFollowing(on)
        if window.version != v { publish() }
    }

    /// The rows the reader sees (by id): whole pages more than `margin`
    /// items beyond them unload — the live tail too while the reader is not
    /// at the bottom.
    public func keep(visible first: String, _ last: String, margin: Int = AgentWindow.keepMargin) {
        let v = window.version
        window.keep(visible: first, last, margin: margin, canDetach: !window.following)
        if window.version != v { publish() }
    }

    /// A read of its log was refused: 404 — it is another session now, or
    /// gone (said by nobody yet while another is to take its place: `run()`
    /// asks again).
    private func refused(_ e: AgentAPIError) {
        guard e.isNotFound else { lastError = e; return }
        if !e.to.isEmpty { goesOn(as: e.to) } else if next == nil, !window.state.goesOn { markEnded() }
    }

    /// How often it is asked which session goes on when none was named.
    static let nextAsked = 8

    private func goesOn(as id: String) {
        guard !past, id != next, id != sessionID else { return } // (a past session's log ends with that word: it is read all the same)
        next = id
        ended = false // (its last status said so a moment before its last word)
        setFollow(.goesOn(id))
        giveBack()
    }

    /// Plan feedback that waited for its turn isn't lost: back to the composer.
    private func giveBack() {
        guard let f = followUp else { return }
        followUp = nil
        returnedDraft = f.text
    }

    private func markEnded() {
        ended = true
        setFollow(.ended)
        giveBack()
    }

    private func afterApply(changed: Bool) {
        if !window.state.to.isEmpty { goesOn(as: window.state.to) } else if window.state.isEnded, !window.state.goesOn, !ended { markEnded() }
        guard changed else { return }
        publish()
        splitIfLong()
        guard let f = followUp else { return }
        switch window.lastStatus(after: f.after) {
        case .idle?:
            followUp = nil
            Task { await self.sendFollowUp(f.text) }
        case .error?, .exited?:
            followUp = nil
            returnedDraft = f.text
            publish()
        default:
            break
        }
    }

    /// A live tail grown past three pages while the reader follows it is
    /// split where the server's tail page starts (its older part can then
    /// unload like any page).
    private func splitIfLong() {
        guard window.paged, window.following, !splitting, window.tailEvents > 3 * pageLimit else { return }
        splitting = true
        Task { await self.splitTail() }
    }

    private func splitTail() async {
        defer { splitting = false }
        guard let p = try? await page(tailPage), p.hasOlder == true else { return }
        let v = window.version
        window.split(at: p.nextBefore, state: p.state)
        if window.version != v { publish() }
    }

    private func sendFollowUp(_ text: String) async {
        do {
            _ = try await client.prompt(sessionID, text: text)
            await catchUp()
        } catch let e as AgentAPIError {
            lastError = e
            returnedDraft = text
            publish()
        } catch {
            returnedDraft = text
            publish()
        }
    }

    /// The composer took the returned text.
    public func takeReturnedDraft() -> String? {
        defer { returnedDraft = nil }
        return returnedDraft
    }

    // MARK: actions (each answers, then catches up)

    /// Sends a prompt (or a slash command as text). Throws the refusal (409
    /// while a turn runs; the composer keeps the draft).
    @discardableResult
    public func send(_ text: String) async throws -> PromptAccepted {
        let r = try await act { try await self.client.prompt(self.sessionID, text: text) }
        return r
    }

    /// Sends a prompt with files (text may then be empty). Over a limit it
    /// throws without a request (``PromptAttachment/check(_:)``).
    @discardableResult
    public func send(_ text: String, attachments: [PromptAttachment]) async throws -> PromptAccepted {
        try await act { try await self.client.prompt(self.sessionID, text: text, attachments: attachments) }
    }

    /// Sends a message while a turn runs (D197, ``AgentClient/queue(_:text:attachments:)``).
    @discardableResult
    public func queue(_ text: String, attachments: [PromptAttachment] = []) async throws -> QueueAccepted {
        try await act { try await self.client.queue(self.sessionID, text: text, attachments: attachments) }
    }

    /// Takes a held message back (D197) → its text, whole.
    public func unqueue(_ qid: String) async throws -> [QueuedMessage] {
        try await act { try await self.client.unqueue(self.sessionID, qid: qid) }
    }

    /// Takes every held message back (D197: what Stop does before it cancels).
    public func unqueueAll() async throws -> [QueuedMessage] {
        try await act { try await self.client.unqueue(self.sessionID) }
    }

    public func cancel() async throws { try await act { try await self.client.cancel(self.sessionID) } }

    /// Answers a permission (404: another client answered first — the
    /// catch-up shows who).
    public func answer(_ card: PermissionCard, choice: PermissionChoice) async throws {
        try await act { try await self.client.answerPermission(self.sessionID, pid: card.pid, choice.answer) }
    }

    /// "Keep planning" with feedback: rejects the plan, then sends the
    /// feedback as the next prompt once the rejected turn settles (the
    /// prompt route refuses while it runs); if the session ends first the
    /// text comes back as `returnedDraft`.
    public func keepPlanning(_ card: PermissionCard, choice: PermissionChoice, feedback: String) async throws {
        let text = trim(feedback)
        if !text.isEmpty { followUp = FollowUp(text: text, after: window.lastSeq) }
        do {
            try await act { try await self.client.answerPermission(self.sessionID, pid: card.pid, choice.answer) }
        } catch {
            if !text.isEmpty { followUp = nil }
            throw error
        }
    }

    /// Answers a question: accept with the form's values (required fields
    /// checked first — `FormError` lists the missing), decline or cancel.
    public func answer(_ card: QuestionCard, action: QuestionAction, values: [String: JSONValue] = [:]) async throws {
        var content: JSONValue?
        if action == .accept {
            let c = FormField.content(card.fields, values: values)
            let missing = FormField.missingRequired(card.fields, content: c)
            if !missing.isEmpty { throw FormError(missing: missing) }
            content = c
        }
        let body = content
        try await act { try await self.client.answerQuestion(self.sessionID, eid: card.eid, action: action, content: body) }
    }

    /// Changes a setting (a picker's id and value; "mode" for the mode picker).
    public func set(_ picker: String, to value: String) async throws {
        try await act { try await self.client.setOption(self.sessionID, option: picker, value: value) }
    }

    private func act<T: Sendable>(_ f: @Sendable () async throws -> T) async throws -> T {
        do {
            let r = try await f()
            lastError = nil
            await catchUp()
            return r
        } catch let e as AgentAPIError {
            lastError = e
            publish()
            throw e
        }
    }
}

/// An accept whose required answers are missing ("answer Name, Port").
public struct FormError: Error, Sendable, Hashable, CustomStringConvertible {
    public var missing: [String]
    public var description: String { "answer " + missing.joined(separator: ", ") }
}

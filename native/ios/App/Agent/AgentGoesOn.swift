import Foundation
import SwiftUI
import XbinAgent
import XbinCore
import XbinRenderer
import XbinTerm

// A session opened again as another (docs/protocol/agents.md §A session opened
// again): given more tiles, another sign-in, other settings — from this
// screen, from another client, or by xbind once the turn it waited for was
// over. The screen goes on with the one that takes its place: what was said
// stays until the new one's agent is up (it replays the conversation into its
// own log as it starts), the reader stays where they are in it, and the words
// being typed are the new session's.
//
// Which one that is comes from the old one's last word, from xbind's answer to
// a read of it (after the app was away), or from the row that says what it
// goes on from — whichever this screen hears first.

/// On its way from one session to the next.
struct AgentGoing: Equatable {
    var to: String
    /// The new one is there, and everything of this screen names it.
    var named = false
    /// The messages that wait for it: what the old one held, and what was
    /// sent since.
    var held: [QueuedMessage]
}

extension AgentScreenModel {
    /// It is between two sessions: neither ended nor to be read. (Where none
    /// took its place after all it has ended, whatever its last words were.)
    var between: Bool { going != nil || historyID == nil && !feedEnded && rows.state.goesOn }

    /// The messages held for later, as the composer shows them.
    var held: [QueuedMessage] { going?.held ?? Self.held(rows.state) }
    private static func held(_ s: AgentSessionState) -> [QueuedMessage] { s.queue.isEmpty && s.goesOn ? s.handed : s.queue }

    /// This screen's session is `to` from here on (`row`: xbind's answer to a
    /// restart of ours, which has it).
    func goesOn(as to: String, row: SessionInfo? = nil) {
        guard historyID == nil, let now = sessionID, !to.isEmpty else { return }
        if to == going?.to ?? now {
            if let row { take(row) }
            return
        }
        ownWait = nil
        going = AgentGoing(to: to, held: held)
        goTask?.cancel()
        goTask = Task { await goOn(row) }
    }

    /// The directory's word: another session goes on from the one here.
    func goesOnInDirectory() -> Bool {
        guard let id = sessionID, let r = workspace.sessions.first(where: { $0.id != id && $0.stands(for: id) }) else { return false }
        goesOn(as: r.id)
        return true
    }

    /// Waits for the new session: it is there a moment after its name, and is
    /// read once its agent has replayed the conversation.
    private func goOn(_ row: SessionInfo?) async {
        if let row { take(row) }
        var asked = 0
        var start: Task<String?, Never>? // heard while it starts: why it didn't
        defer { start?.cancel() }
        while !Task.isCancelled, let to = going?.to {
            do {
                let s = try await client.session(to).session
                take(s)
                if s.status != .starting { return await arrive(at: to) }
                if start == nil { start = Task { [client] in await client.whyNotStarted(to) } }
            } catch let e as AgentAPIError where e.isNotFound {
                if !e.to.isEmpty {
                    going?.to = e.to
                    going?.named = false
                    start?.cancel()
                    start = nil
                    continue
                }
                // it was there and has ended, or it couldn't be opened: which is said a moment later, or never
                asked += 1
                if going?.named == true {
                    if let why = await start?.value { return stays(why) }
                    return stays(await client.lastWord(to) ?? "")
                }
                if asked >= 5, let why = await client.lastWord(sessionID ?? "") { return stays(why) }
                if asked >= 40 { return stays("") }
            } catch {
                // no way to the workspace now: asked again
            }
            await word(of: to)
        }
    }

    /// What this screen says of its session is the new one's: the head, the
    /// tab, back and restore, what is sent.
    private func take(_ s: SessionInfo) {
        guard going?.named == false, s.id == going?.to else { return }
        going?.named = true
        let was = sessionID ?? ""
        sessionID = s.id
        if !s.cwd.isEmpty { cwd = s.cwd }
        several = s.tiles
        if !s.provider.isEmpty { providerID = s.provider }
        homeIsFresh = s.homeIsFresh
        startedSignedOut = s.waitsForSignin
        replaced(was, by: s.id)
        Task { await workspace.refreshSessions() }
    }

    /// Its agent is up: its log takes the old one's place.
    private func arrive(at id: String) async {
        let next = feed(id), changed = tiles.tally
        while !Task.isCancelled {
            await next.openTail()
            if await next.window.isOpen { break }
            if await next.ended { break }
            if await next.next != nil { break }
            try? await Task.sleep(for: .seconds(1))
        }
        // the reader is up in the conversation: the pages down to what they see come first
        var there = saidBottom
        for _ in 0..<Self.placePages where !there {
            there = rows.finds(onScreen, in: await next.window)
            guard !there, await next.loadOlder() else { break }
        }
        guard !Task.isCancelled, going?.to == id else { return }
        guard await next.window.isOpen else { return stays("") }
        rows.goOn(await next.window, ended: await next.ended)
        attach(next, goingOn: true)
        tiles.reset(after: changed)
        going = nil
        if !there { jump = TranscriptJump(token: UUID().uuidString, target: .end) } // (its agent replays nothing of what they read)
        Haptics.settle()
    }

    /// The older pages read at most for the reader's place.
    private static let placePages = 40

    /// None takes its place after all, or the one that did is gone: this one
    /// has ended, and why.
    private func stays(_ why: String) {
        going = nil
        feedEnded = true
        rows.apply(rows.window, ended: true)
        if !why.isEmpty { error = why }
    }

    /// Until the workspace says something of session `id`, a second at most.
    private func word(of id: String) async {
        let said = workspace.events.termEvents()
        await withTaskGroup(of: Void.self) { g in
            g.addTask { for await t in said where t.id == id { return } }
            g.addTask { try? await Task.sleep(for: .seconds(1)) }
            await g.next()
            g.cancelAll()
        }
    }

    // MARK: what waits for the turn's end

    /// xbind keeps a restart for the turn's end itself. One that doesn't: this screen does, as long as it is there.
    var keepsWaits: Bool {
        #if DEBUG
        if UserDefaults.standard.bool(forKey: "XbinNoRestartWaits") { return false } // (a UI test's knob: an xbind before it)
        #endif
        return workspace.whoami?.features.contains(RestartOptions.waitsFeature) ?? false
    }

    /// What the session waits for at its turn's end, whoever asked for it.
    var waits: RestartWait? { between ? nil : state?.restart ?? ownWait }

    /// Opens the session again with `options`: now, or — while a turn runs —
    /// once it has ended. `wait`: what is shown until then where xbind doesn't
    /// keep it.
    func reopen(_ options: RestartOptions, wait: RestartWait) async throws {
        guard state?.isBusy == true else {
            try await restart(options)
            return
        }
        guard keepsWaits else { ownWait = wait; return }
        var o = options
        o.whenIdle = true
        try await restart(o)
    }

    /// "Restart now": what waits, at once; the turn stops.
    func restartNow() async throws {
        guard let w = waits else { return }
        ownWait = nil
        try await restart(RestartOptions(signin: w.signin?.use, tiles: w.tiles.isEmpty ? nil : w.tiles, homeAsk: !w.tiles.isEmpty))
    }

    /// Cancel: every client sees it go.
    func takeBackRestart() async throws {
        if ownWait != nil { ownWait = nil; return }
        guard let feed else { return }
        do { try await client.cancelRestart(feed.sessionID) } catch let e as AgentAPIError where e.isNotFound {} // (it happened, or somebody else did)
        await feed.catchUp()
    }

    /// The feed moved, on an xbind that keeps no waits: the turn ended — what waited goes.
    func followOwnWait() {
        guard let w = ownWait else { return }
        if rows.ended { ownWait = nil; return }
        guard !rows.state.isBusy else { return }
        ownWait = nil
        Task {
            do { try await restart(RestartOptions(signin: w.signin?.use, tiles: w.tiles.isEmpty ? nil : w.tiles)) } catch { self.error = describe(error) }
        }
    }

    /// Restarts this session in place and goes on with the one that takes its
    /// place; or it waits for the turn's end (`whenIdle`), which its log says.
    /// False: one is on its way, or the person cancelled the question.
    @discardableResult
    func restart(_ options: RestartOptions) async throws -> Bool {
        guard var id = sessionID, !restarting else { return false }
        // what its sandbox has stays (xbind keeps the tiles and the kind of sandbox by itself, not these)
        var options = options
        if let row = workspace.sessions.first(where: { $0.id == id }) {
            if options.net == nil, !row.net.isEmpty { options.net = row.net }
            if options.gpu == nil, row.gpu != "none" { options.gpu = row.gpu }
            if options.api == nil, !row.api { options.api = false }
            options.deployment = row.deployment
        }
        restarting = !options.whenIdle
        defer { restarting = false }
        var again = 0
        while true {
            again += 1
            do {
                let r = try await client.restart(id, options)
                if r.waits { await feed?.catchUp() } else { goesOn(as: r.session.id, row: r.session) }
                return true
            } catch let e as AgentAPIError where again < 4 && !e.to.isEmpty {
                id = e.to // opened again meanwhile
            } catch let e as AgentAPIError where again < 4 && e.needsHome {
                // a tile changed since it was answered
                guard let t = options.tiles, await tiles.home.settle(workspace, SessionTiles(cwd ?? "", t), talk: !homeIsFresh) else { return false }
            }
        }
    }
}

/// Hears the directory say that another session goes on from this one.
struct AgentGoesOnWatch: View {
    let model: AgentScreenModel

    var body: some View {
        let id = model.sessionID ?? ""
        Color.clear.frame(width: 0, height: 0)
            .onChange(of: model.workspace.sessions.first { $0.id != id && $0.stands(for: id) }?.id) { _, next in if next != nil { _ = model.goesOnInDirectory() } }
    }
}

/// What waits for the turn's end, with its two ways out: taken back, or now
/// (which stops the turn, asked first).
struct AgentWaitLine: View {
    let words: RestartWords
    /// What its parts are called: `<id>-pending`, `<id>-cancel`, `<id>-now`.
    let id: String
    let cancel: @MainActor () -> Void
    let now: @MainActor () -> Void
    @State private var asking = false

    var body: some View {
        // on the words' first line: where they wrap (a narrow phone, a long name) the mark and the
        // actions stay with the line they belong to, not centred on the pair
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            WorkingMark()
            Text(verbatim: words.line).font(.caption).foregroundStyle(XbinColor.text)
                .accessibilityIdentifier("\(id)-pending")
            Spacer(minLength: 4)
            Button(RestartWords.cancel, action: cancel).font(.caption).accessibilityIdentifier("\(id)-cancel")
            Button(words.now) { asking = true }.font(.caption.weight(.semibold)).accessibilityIdentifier("\(id)-now")
        }
        .padding(.vertical, 2)
        .alert(words.title, isPresented: $asking) {
            Button(words.ok, role: .destructive, action: now)
            Button(RestartWords.cancel, role: .cancel) {}
        } message: {
            Text(verbatim: words.body)
        }
    }
}

/// Over the composer while the session is opened again.
struct AgentGoingLine: View {
    let model: AgentScreenModel

    var body: some View {
        if model.between {
            HStack(spacing: 8) {
                WorkingMark()
                Text("Restarting").font(.footnote).foregroundStyle(XbinColor.muted)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 16).padding(.top, 6)
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("agent-restarting")
        }
    }
}

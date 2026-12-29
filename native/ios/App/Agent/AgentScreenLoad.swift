import SwiftUI
import XbinAgent
import XbinCore
import XbinRenderer
import XbinTerm

// What the agent screen reads, and in which order (D130, D416). On a phone's
// slow link everything asked for at once shares the line, so a conversation's
// last page goes first and alone: what the screen knows of the session before
// it comes is the workspace's own directory, and what it can do without for a
// moment — the coding agents' list for the pickers, the session's row, the
// usage line, the sign-in line's switch — is asked for once the page is
// drawn, together, none waiting for another. The composer is there from the
// start: it needs nothing but the session's id.

extension AgentScreenModel {
    func load() async {
        if let h = historyID {
            // a past session, read-only (a sub-agent's that ended, D345)
            attach(feed(h, past: true))
            await lastPage()
            await namePast()
            if !rows.loaded { error = await why(past: h) }
            providers = (try? await client.providers(cwd: cwd, all: true)) ?? []
        } else if let id = sessionID {
            if let row = workspace.sessions.first(where: { $0.id == id }) {
                cwd = row.cwd
                several = row.tiles
                providerID = row.provider
            }
            attach(id)
            await lastPage()
            if !rows.loaded, let next = await feed?.next { // it was opened again as another: that one
                goesOn(as: next)
                await goTask?.value
            }
            if !rows.loaded, feedEnded { return await loadGone(id) }
            let id = sessionID ?? id
            async let row = session(id)
            async let prefs = client.prefs()
            if cwd == nil { cwd = await row?.cwd } // (what may run is the tile's)
            // what may start on the tile, the rest with why not, the default marked (D229, D342)
            async let offer = client.providers(cwd: cwd, all: true)
            if let s = await row {
                cwd = s.cwd
                several = s.tiles
                providerID = s.provider
                homeIsFresh = s.homeIsFresh
                startedSignedOut = s.waitsForSignin
                if waitsForSignin { await loadSignIns() }
            }
            do { providers = try await offer } catch { self.error = workspace.describe(error) }
            startPrefs = await prefs
        } else {
            await loadLauncher()
        }
    }

    private func loadLauncher() async {
        do {
            async let prefs = client.prefs()
            async let past = cwd == nil ? [] : (try? client.history(cwd: cwd)) ?? []
            providers = try await client.providers(cwd: cwd, all: true)
            startPrefs = await prefs
            guard cwd != nil else { return }
            // (a scheduled job's runs are listed under their job, D346)
            history = await past.filter { $0.job.isEmpty }
            // Eager: the session exists before the first prompt, so the
            // pickers and slash commands load while the user types (§13)
            // — never for a launcher the workspace agent's view opened.
            let offer = offered
            if AgentLaunch.startsAtOnce(providers: offer.count, openedByAgentView: openedByAgentView) {
                await create(provider: offer[0].id)
            }
        } catch {
            self.error = workspace.describe(error)
        }
    }

    /// The session's row as xbind has it now.
    private func session(_ id: String) async -> SessionInfo? { try? await client.session(id).session }

    /// Waits until the conversation's last page is there, or can't be: three
    /// seconds at most, the rest of the screen comes then all the same.
    private func lastPage() async {
        defer {
            opened = true
            tabLink?.hasOpened()
        }
        guard let feed else { return }
        await withTaskGroup(of: Void.self) { g in
            g.addTask { for await w in await feed.updates() where w.isOpen { return } }
            g.addTask {
                for await s in await feed.followStates() {
                    switch s {
                    case .failing, .ended, .goesOn: return
                    case .connecting, .live: break
                    }
                }
            }
            g.addTask { try? await Task.sleep(for: .seconds(3)) }
            await g.next()
            g.cancelAll()
        }
        if !rows.loaded { rows.apply(await feed.window, ended: await feed.ended) } // (the followers below tell the rows a moment later)
        if await feed.ended { feedEnded = true }
    }

    /// The session is gone: its transcript from history, read-only (a
    /// sub-agent that ended, D345; a scheduled job's run, D346).
    private func loadGone(_ id: String) async {
        let past = feed(id, past: true)
        await past.openTail()
        guard await past.window.isOpen else {
            error = await why(gone: id)
            return
        }
        historyID = id
        sessionID = nil
        attach(past)
        rows.apply(await past.window, ended: true)
        await namePast()
        providers = (try? await client.providers(cwd: cwd, all: true)) ?? []
    }

    /// What a past session's entry says of it.
    private func namePast() async {
        guard let meta = await feed?.meta else { return }
        cwd = cwd ?? meta.cwd
        several = meta.tiles
        providerID = meta.provider
    }

    private func why(gone id: String) async -> String? {
        do { _ = try await client.session(id); return nil } catch { return workspace.describe(error) }
    }

    private func why(past id: String) async -> String? {
        do { _ = try await client.historyPage(id, limit: 1); return nil } catch { return workspace.describe(error) }
    }

    /// The launcher's offer again (a change in Settings → Coding agents, D340).
    func reloadOffer() async {
        async let p: [AgentProvider]? = try? await client.providers(cwd: cwd, all: true)
        async let sp: AgentStartPrefs? = client.prefs()
        if let list = await p { providers = list }
        startPrefs = await sp
    }

    func create(provider: String, resume: String? = nil) async {
        guard let cwd, !starting else { return }
        starting = true
        defer { starting = false }
        do {
            // the person's saved mode, model and settings for it (D229; never on a resume, never a bypass mode)
            let req = providers.first { $0.id == provider }.map { AgentOffer.create(cwd: cwd, provider: $0, prefs: startPrefs, resume: resume) }
                ?? CreateAgentSession(cwd: cwd, provider: provider, resume: resume)
            let info = try await client.create(req)
            providerID = provider
            several = info.tiles
            homeIsFresh = info.homeIsFresh
            // What the workspace agent's view suggested goes with the person
            // to the session they just started — into its composer, still
            // labelled, still unsent (the session's screen is a new one).
            if suggestionShown { workspace.setPendingDraft(draft, session: info.id) }
            sessionID = info.id
            attach(info.id)
            // This window shows the new session, if it still shows the launcher.
            nav?.started(session: info.id, cwd: cwd)
        } catch let e as AgentAPIError {
            error = e.description
            if e.looksLikeAuth { signInCommand = state?.signIn(provider: providers.first { $0.id == provider }, lastError: e.message) }
        } catch {
            self.error = workspace.describe(error)
        }
    }

    /// The pages asked for and the rows kept beyond the visible ones
    /// (AgentWindow's). A Debug build takes -XbinAgentPageLimit /
    /// -XbinAgentKeepMargin, so a UI test crosses pages and unloads within a
    /// few screens, and -XbinAgentFirstPageLimit: a first page larger than
    /// the older ones. One that says how many events takes them whatever they weigh.
    static var pageLimit: Int { debugOverride("XbinAgentPageLimit") ?? AgentWindow.pageLimit }
    static var keepMargin: Int { debugOverride("XbinAgentKeepMargin") ?? AgentWindow.keepMargin }

    private static func debugOverride(_ key: String) -> Int? {
        #if DEBUG
        let n = UserDefaults.standard.integer(forKey: key)
        return n > 0 ? n : nil
        #else
        return nil
        #endif
    }

    func feed(_ id: String, past: Bool = false) -> AgentSessionFeed {
        let older = Self.debugOverride("XbinAgentPageLimit"), first = Self.debugOverride("XbinAgentFirstPageLimit") ?? older
        return AgentSessionFeed(client: client, sessionID: id, past: past, pageLimit: older ?? AgentWindow.pageLimit,
                                pageBytes: older == nil ? AgentWindow.pageBytes : 0, tailLimit: first ?? AgentWindow.tailLimit,
                                tailBytes: first == nil ? AgentWindow.tailBytes : 0)
    }

    func attach(_ id: String) { attach(feed(id)) }

    /// `goingOn`: its rows took the last session's place already (``goesOn(as:row:)``).
    func attach(_ f: AgentSessionFeed, goingOn: Bool = false) {
        stop()
        if !goingOn { rows.startOver() }
        media.reset()
        tiles.reset()
        awaited = nil
        feed = f
        feedEnded = f.past
        bottomTask = nil
        if !saidBottom { deliverBottom() }
        let id = f.sessionID
        // A build chooser started this session with its first message: send
        // it now (the server waits for the agent's handshake); a failure
        // leaves it in the composer.
        if !f.past, let first = workspace.takePendingPrompt(id) {
            draft = first
            Task { await send() }
        }
        tasks.append(Task { await f.run() })
        if !f.past {
            tasks.append(workspace.events.deliver(to: f)) // the socket's word that something was missed
            tasks.append(LiveActivities.shared.follow(f, in: workspace)) // the turn's Live Activity (push.md §7)
        }
        tasks.append(Task { [weak self] in
            for await w in await f.updates() {
                guard let self else { return }
                self.rows.apply(w, ended: self.feedEnded) // touches only the rows (and facts) that changed
                self.media.take(w.items)
                self.tiles.take(w.items)
                if f.past { continue }
                self.followOwnWait()
                if self.rows.ended { self.saidSeen(ended: id) } // /clear's "Starting…" goes with a start that died
                let login = w.state.signIn(provider: self.provider, lastError: nil)
                if self.signInCommand != login { self.signInCommand = login }
            }
        })
        if f.past { return }
        tasks.append(Task { [weak self] in
            for await s in await f.followStates() {
                guard let self else { return }
                switch s {
                case .failing(let why): self.streamProblem = "Can't follow the session (\(why)). Trying again"
                case .live: self.streamProblem = nil
                case .goesOn(let next):
                    self.streamProblem = nil
                    self.goesOn(as: next)
                case .ended:
                    if self.goesOnInDirectory() { break }
                    // gone (ended here, elsewhere, by the person's workspace agent, D321): the tab is in its ended state
                    // even when its last status never said so — xbind's answer was a 404
                    self.streamProblem = nil
                    self.feedEnded = true
                    self.rows.apply(self.rows.window, ended: true)
                    self.saidSeen(ended: id)
                    self.ownWait = nil
                case .connecting: break
                }
            }
        })
    }

    func stop() {
        tasks.forEach { $0.cancel() }
        tasks = []
    }

    // MARK: the reader's window (D130)

    /// The reader nears the top of the loaded rows (at rest): the page above.
    func loadOlder() {
        guard let feed else { return }
        Task { await feed.loadOlder() }
    }

    /// The reader nears the bottom of the loaded rows while rows below were unloaded.
    func loadNewer() {
        guard let feed else { return }
        Task { await feed.loadNewer() }
    }

    /// The list says whether the reader is at the bottom. Delivered in
    /// order, the last word winning: a flip and its correction around a
    /// page landing must not reach the feed the other way round.
    func atBottom(_ on: Bool) {
        saidBottom = on
        deliverBottom()
    }

    /// Sends the list's last word to the feed (also on attach: the list
    /// reports only changes, and one may come before the feed exists).
    private func deliverBottom() {
        guard let feed, bottomTask == nil else { return }
        bottomTask = Task { [weak self] in
            var sent: Bool?
            while let self, sent != self.saidBottom {
                let v = self.saidBottom
                await feed.setAtBottom(v)
                sent = v
            }
            self?.bottomTask = nil
        }
    }

    /// The rows on screen (reported at rest): pages far from them unload
    /// (once there are enough rows for that to matter).
    func visible(_ ids: [String]) {
        onScreen = ids
        if let a = awaited {
            guard ids.contains(a) else { return }
            awaited = nil
        }
        let margin = Self.keepMargin
        guard let feed, rows.rows.count > margin * 2, let span = rows.span(ids) else { return }
        Task { await feed.keep(visible: span.first, span.last, margin: margin) }
    }

    /// The pill: follow the bottom again (the tail is read again when it was unloaded).
    func jumpToLatest() {
        guard let feed else { return }
        Task { await feed.jumpToLatest() }
    }
}

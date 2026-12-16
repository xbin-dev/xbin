import Observation
import SwiftUI
import UIKit
import XbinAgent
import XbinCore
import XbinRenderer

/// One ACP agent session (plans/native.md §13): XbinAgent keeps it current
/// (the tail page, follow, catch-up, older pages, the D77 card rules); this
/// model drives the screen's actions. The transcript is `rows` — one
/// observable object per row, so an event re-renders its own row (D130).
@MainActor
@Observable
final class AgentScreenModel {
    let workspace: WorkspaceModel
    var cwd: String?
    var sessionID: String?
    var providerID: String?
    /// The session is on the tile's fresh home (D255): its sign-in banner says where a login goes.
    var homeIsFresh = false
    /// The loaded window of the transcript, row by row, and the session's facts.
    let rows = AgentRows()
    var providers: [AgentProvider] = []
    /// What the person's new sessions start with (`GET /agent/prefs`; nil:
    /// none read — a session starts as its provider's).
    var startPrefs: AgentStartPrefs?
    var history: [HistoryEntry] = []
    var error: String?
    /// The session's live events can't be followed (their stream won't
    /// open): why, shown over the composer while the feed retries.
    var streamProblem: String?
    var draft = ""
    /// The draft as the workspace agent's view handed it over (D233): text
    /// its page SUGGESTS — what a model wrote, untrusted — never the
    /// person's own words. While the composer still holds exactly this, the
    /// screen labels it so (``suggestionShown``); the person editing it, or
    /// sending it, makes it theirs.
    var suggested: String?
    var suggestionShown: Bool { suggested.map { !$0.isEmpty && $0 == draft } ?? false }
    var starting = false
    /// The workspace agent's view opened this launcher (D233): nothing is
    /// created here until the person taps Start or Send (AgentLaunch).
    let openedByAgentView: Bool
    /// Open cards nested in a subagent's (a row's own is `AgentRow.isOpen`).
    var openNested: Set<String> = []
    var detail: ToolCall?
    /// The change set under review (D210): a sheet over the transcript.
    var review: ReviewRequest?
    var signInCommand: LoginNeeded?
    /// The session's row said it waits for its person's sign-in when it was
    /// read (D267: its workspace agent started it, its coding agent is
    /// signed out); ``waitsForSignin`` follows the directory live.
    var startedSignedOut = false
    /// The person's saved sign-in that would serve this session's coding
    /// agent (its default, not refused, not expired), what xbind says of a
    /// saved sign-in on this tile (`here`), and the default that can't serve
    /// any more — read for a session that waits for its person's sign-in.
    var usableSignIn: SavedSignIn?
    var signInHere: SavedSignIns.Here?
    var staleSignIn: SavedSignIn?
    /// Why the person's sign-in didn't go in (xbind's words, a 409's).
    var signInProblem: String?
    var restarting = false
    /// Files waiting to ride the next prompt (§13): photos, the camera, Files.
    var attachments: [PendingAttachment] = []
    /// The workspace's xbind takes messages while a turn runs (`POST …/queue`,
    /// D197) — until one answers 404 (older): then Send waits for the turn's
    /// end again, as before.
    var queueSupported = true
    let picker = AttachPicker()
    /// What the last of xbin's slash commands came to (D316): a line over
    /// the composer, said to VoiceOver; the person's next keystroke clears it.
    var said: AgentSaid?
    /// /help's list (XbinCommands.help), in a sheet.
    var help: XbinCommands.Help?
    /// The picker a command opened (/model, /mode, /effort), in a sheet.
    var commandPicker: CommandPicker?
    /// A choice that waits for the person's yes: a mode that stops the agent asking.
    var pendingChoice: PendingChoice?
    /// A /clear on its way: this session ends, a new one takes its place.
    var clearing = false
    /// The feed said the session is gone (a 404), whatever its last status said.
    var feedEnded = false
    /// The sessions screen's tab this screen is (D132), told when a new session takes its place.
    @ObservationIgnored weak var tabLink: SessionTabLink?

    @ObservationIgnored private var feed: AgentSessionFeed?
    @ObservationIgnored private var tasks: [Task<Void, Never>] = []
    @ObservationIgnored let memo = MarkdownMemo()
    /// The files' diffs the review opened, parsed once (D210).
    @ObservationIgnored let reviews: ReviewLoader
    /// The navigation of the window this screen is in (never the focused
    /// window's: the user may be in another window when a session starts).
    @ObservationIgnored private weak var nav: WorkspaceNav?

    init(workspace: WorkspaceModel, nav: WorkspaceNav, cwd: String?, sessionID: String?) {
        self.workspace = workspace
        self.nav = nav
        self.cwd = cwd
        self.sessionID = sessionID
        reviews = ReviewLoader(client: workspace.agents)
        openedByAgentView = sessionID == nil && (cwd.map { workspace.takeOpenedByAgentView($0) } ?? false)
        // The person's own words handed over by their workspace agent's
        // conversation (D233): they wait in the composer of the session the
        // person starts here — shown, never sent by being handed over.
        // (the launcher shows it; the session the person then starts is a new
        // screen, which takes it again by the session's id: create())
        if let words = sessionID.flatMap({ workspace.takePendingDraft(session: $0) }) ?? (sessionID == nil ? cwd.flatMap { workspace.takePendingDraft($0) } : nil) {
            draft = words
            suggested = words
        }
    }

    var client: AgentClient { workspace.agents }

    /// Where a review's diffs come from: the full-diff route while the session runs.
    var reviewSource: ReviewSource { ReviewSource(loader: reviews, session: sessionID, live: !rows.ended) }

    /// Opens the review of a change set, at a file (nil: its list).
    func openReview(_ set: ChangeSet, at index: Int?) {
        review = ReviewRequest(set: set, index: index)
    }
    var provider: AgentProvider? { providers.first { $0.id == providerID } }
    /// What the launcher offers (D340): the coding agents the person didn't
    /// hide, their default first. A session already running, or a past one
    /// resumed, is unaffected.
    var offered: [AgentProvider] { AgentOffer.offered(providers, savedDefault: startPrefs?.harness ?? "") }
    var hiddenNames: [String] { AgentOffer.hiddenNames(providers) }
    var state: AgentSessionState? { rows.loaded ? rows.state : nil }
    var ended: Bool { rows.ended }

    func load() async {
        do {
            async let prefs = client.prefs()
            providers = try await client.providers()
            startPrefs = await prefs
            if let id = sessionID {
                let snap = try await client.session(id)
                cwd = snap.session.cwd
                providerID = snap.session.provider
                homeIsFresh = snap.session.homeIsFresh
                startedSignedOut = snap.session.waitsForSignin
                attach(id)
                if waitsForSignin { await loadSignIns() }
            } else if let cwd {
                history = (try? await client.history(cwd: cwd)) ?? []
                // Eager: the session exists before the first prompt, so the
                // pickers and slash commands load while the user types (§13)
                // — never for a launcher the workspace agent's view opened.
                let offer = offered
                if AgentLaunch.startsAtOnce(providers: offer.count, openedByAgentView: openedByAgentView) {
                    await create(provider: offer[0].id)
                }
            }
        } catch {
            self.error = workspace.describe(error)
        }
    }

    /// The launcher's offer again (a change in Settings → Coding agents, D340).
    func reloadOffer() async {
        async let p: [AgentProvider]? = try? await client.providers()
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

    /// Events per page and the rows kept beyond the visible ones: xbind's
    /// default page and D130's margin. A Debug build takes
    /// -XbinAgentPageLimit / -XbinAgentKeepMargin, so a UI test crosses
    /// pages and unloads within a few screens.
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

    func attach(_ id: String) {
        stop()
        let f = AgentSessionFeed(client: client, sessionID: id, pageLimit: Self.pageLimit)
        feed = f
        feedEnded = false
        bottomTask = nil
        if !saidBottom { deliverBottom() }
        // A build chooser started this session with its first message: send
        // it now (the server waits for the agent's handshake); a failure
        // leaves it in the composer.
        if let first = workspace.takePendingPrompt(id) {
            draft = first
            Task { await send() }
        }
        tasks.append(Task { await f.run() })
        tasks.append(workspace.events.deliver(to: f)) // /ws/events session frames, catch-up after a gap
        tasks.append(LiveActivities.shared.follow(f, in: workspace)) // the turn's Live Activity (push.md §7)
        tasks.append(Task { [weak self] in
            for await w in await f.updates() {
                guard let self else { return }
                self.rows.apply(w, ended: self.feedEnded) // touches only the rows (and facts) that changed
                if self.rows.ended { self.saidSeen(ended: id) } // /clear's "Starting…" goes with a start that died
                let login = w.state.signIn(provider: self.provider, lastError: nil)
                if self.signInCommand != login { self.signInCommand = login }
            }
        })
        tasks.append(Task { [weak self] in
            for await s in await f.followStates() {
                guard let self else { return }
                switch s {
                case .failing(let why): self.streamProblem = "Can't follow the session (\(why)) — retrying"
                case .live: self.streamProblem = nil
                case .ended:
                    // gone (ended here, elsewhere, by the person's workspace agent, D321): the tab is in its ended state
                    // even when its last status never said so — xbind's answer was a 404
                    self.streamProblem = nil
                    self.feedEnded = true
                    self.rows.apply(self.rows.window, ended: true)
                    self.saidSeen(ended: id)
                case .connecting: break
                }
            }
        })
    }

    func stop() {
        tasks.forEach { $0.cancel() }
        tasks = []
    }

    func catchUp() async { await feed?.catchUp() }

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

    /// Whether the reader is at the bottom, as the list last said.
    @ObservationIgnored private var saidBottom = true
    @ObservationIgnored private var bottomTask: Task<Void, Never>?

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
        let margin = Self.keepMargin
        guard let feed, rows.rows.count > margin * 2, let span = rows.span(ids) else { return }
        Task { await feed.keep(visible: span.first, span.last, margin: margin) }
    }

    /// The pill: follow the bottom again (the tail is read again when it was unloaded).
    func jumpToLatest() {
        guard let feed else { return }
        Task { await feed.jumpToLatest() }
    }

    /// A card nested in a subagent's, open or folded.
    func nestedOpen(_ id: String) -> Binding<Bool> {
        Binding(get: { self.openNested.contains(id) },
                set: { if $0 { self.openNested.insert(id) } else { self.openNested.remove(id) } })
    }

    func send() async {
        // xbin's own command (D316): an exact one runs here — even while a message is on its way — and nothing is sent
        if runCommand() { return }
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        let files = attachments
        guard !text.isEmpty || !files.isEmpty else { return }
        // Not attached yet (the session still loading, or it failed to):
        // say so and keep the draft — never a Send that does nothing.
        guard let feed else {
            error = sessionID == nil ? "No session to send to yet" : "Still connecting to the session — try again in a moment"
            Haptics.failed()
            return
        }
        suggested = nil // the person pressed Send: the words are theirs now
        if let sessionID { _ = workspace.takePendingDraft(session: sessionID) } // (nothing of it waits for a later screen)
        draft = ""
        attachments = []
        do {
            if state?.isBusy == true, queueSupported {
                // the running turn takes it, or xbind holds it for its end (D197)
                _ = try await feed.queue(text, attachments: files.map(\.prompt))
            } else if files.isEmpty {
                _ = try await feed.send(text)
            } else {
                _ = try await feed.send(text, attachments: files.map(\.prompt))
            }
            Haptics.send()
        } catch {
            draft = text
            attachments = files + attachments
            if let e = error as? AgentAPIError, e.isNotFound, state?.isBusy == true, queueSupported {
                // an xbind before D197: messages go between turns only
                queueSupported = false
                self.error = "This workspace takes a message once the turn ends — send it then"
                Haptics.failed()
                return
            }
            self.error = describe(error)
            if let e = error as? AgentAPIError, e.looksLikeAuth {
                signInCommand = state?.signIn(provider: provider, lastError: e.message)
            }
        }
    }

    /// The attach button: the app's pickers; photos made model-ready
    /// (PromptAttachment.imagePlan). A photo is read up to 64 MiB and held
    /// to the 10 MiB file limit only once redrawn; anything else must fit
    /// as it is (PromptAttachment.readLimit/refusal). A file that can't go
    /// is left out and said; past the prompt's total the files stay (to
    /// remove some) and the limit is said.
    func pickAttachments() async {
        let room = PromptAttachment.maxCount - attachments.count
        guard room > 0 else {
            error = "\(PromptAttachment.maxCount) files at most in one message"
            return
        }
        let limits = PickLimits(file: PromptAttachment.readLimit(image: false), image: PromptAttachment.readLimit(image: true))
        let picked = await picker.pick(accept: nil, maxCount: room, limits: limits)
        var notes: [String] = []
        if let n = picker.notice { notes.append(n) }
        for f in picked {
            if let size = f.oversize {
                notes.append(AttachmentProblem.tooLargeToRead(name: f.name, bytes: size).description)
                continue
            }
            let ready = AgentImages.prepare(f)
            if let problem = PromptAttachment.refusal(name: ready.name, bytes: ready.data.count) {
                notes.append(problem.description)
                continue
            }
            attachments.append(PendingAttachment(file: ready))
        }
        if let problem = PromptAttachment.check(attachments.map(\.prompt)) { notes.append(problem.description) }
        if !notes.isEmpty { error = notes.joined(separator: "\n") }
    }

    func removeAttachment(_ id: String) {
        attachments.removeAll { $0.id == id }
    }

    func cancel() async { try? await feed?.cancel() }

    /// Stop (and /stop): what waits for the turn's end comes back into the
    /// composer first, then the turn is cancelled — nothing the person
    /// queued goes in behind their back (D197, the web's agent-queue.js).
    func stopTurn() async {
        guard let feed else { return }
        if !(state?.queue ?? []).isEmpty, queueSupported {
            do {
                putBack(try await feed.unqueueAll().map(\.text))
            } catch let e as AgentAPIError where e.isNotFound {
                // sent already, or taken back elsewhere: nothing to put back
            } catch {
                self.error = describe(error)
            }
        }
        try? await feed.cancel()
    }

    /// Held messages back into the composer, before what is typed there (the web's takeBack).
    private func putBack(_ texts: [String]) {
        let back = texts.filter { !$0.isEmpty }
        guard !back.isEmpty else { return }
        draft = (back + [draft]).filter { !$0.isEmpty }.joined(separator: "\n\n")
    }

    /// A held message's × (D197): taken back, whole, into the composer.
    func takeBack(_ qid: String) async {
        guard let feed else { return }
        do {
            putBack(try await feed.unqueue(qid).map(\.text))
        } catch let e as AgentAPIError where e.isNotFound {
            error = "It went in already"
        } catch {
            self.error = describe(error)
        }
    }

    /// A permission card's button (never answered for the user, D77). A
    /// plan rejected with feedback keeps the agent planning.
    func choose(_ card: PermissionCard, optionID: String, feedback: String) async {
        guard let feed, let choice = card.choices.first(where: { $0.id == optionID }) else { return }
        do {
            if card.isPlanApproval, !feedback.trimmingCharacters(in: .whitespaces).isEmpty {
                try await feed.keepPlanning(card, choice: choice, feedback: feedback)
            } else {
                try await feed.answer(card, choice: choice)
                if !choice.isReject { Haptics.approve() }
            }
        } catch {
            self.error = describe(error)
            Haptics.failed()
        }
    }

    func answer(_ card: QuestionCard, content: CoreJSON?) async {
        guard let feed else { return }
        var values: [String: AgentJSON] = [:]
        for (k, v) in content?.objectValue ?? [:] { if let a = AgentChat.agent(v) { values[k] = a } }
        do {
            try await feed.answer(card, action: content == nil ? .decline : .accept, values: values)
        } catch { self.error = describe(error) }
    }

    func set(_ picker: String, to value: String) async {
        do { try await feed?.set(picker, to: value) } catch { self.error = describe(error) }
    }

    /// Sets a session option, or throws why not (a command's pick says it).
    func setOption(_ id: String, to value: String) async throws {
        guard let feed else { throw AgentAPIError(status: 0, message: XbinCommands.Say.offline) }
        try await feed.set(id, to: value)
    }

    func end() async {
        guard let id = sessionID else { return }
        try? await client.end(id)
    }

    // MARK: a session the person's workspace agent started, signed out (D267)

    /// It waits for its person's sign-in: the directory says so now (a
    /// status event flips it), else the session's own row as it was read.
    var waitsForSignin: Bool {
        guard let id = sessionID else { return false }
        return workspace.sessions.first { $0.id == id }?.waitsForSignin ?? startedSignedOut
    }

    /// The person's saved sign-ins and what a session of theirs on this tile
    /// would get (`GET /agent/signins?tile=`).
    func loadSignIns() async {
        guard let cwd, let provider = providerID else { return }
        let j = await workspace.agent.signins(tile: cwd)
        let list = SavedSignIns.list(j)
        usableSignIn = SavedSignIns.usable(list, harness: provider)
        staleSignIn = usableSignIn == nil ? list.first { $0.harness == provider && $0.isDefault && !$0.serves() } : nil
        signInHere = SavedSignIns.here(j, harness: provider)
    }

    /// "Use my … sign-in in this session" — the person's own tap on xbin's
    /// own card, armed like Allow (D267): the session restarts with that
    /// sign-in (`POST …/restart {signin}`), its held brief goes in, and this
    /// screen follows the session that takes its place. xbind refuses it
    /// from anyone but the person (403), and where the rule keeps it out —
    /// the tile's source needs their trust, it expired — with its words
    /// (409), the session running on.
    func useSignIn(_ sg: SavedSignIn) async {
        guard let id = sessionID, !restarting else { return }
        restarting = true
        signInProblem = nil
        defer { restarting = false }
        do {
            let r = try await client.restart(id, RestartOptions(signin: sg.id))
            sessionID = r.session.id
            if !r.session.cwd.isEmpty { cwd = r.session.cwd }
            homeIsFresh = r.session.homeIsFresh
            startedSignedOut = r.session.waitsForSignin
            attach(r.session.id)
            replaced(id, by: r.session.id)
            Haptics.settle()
            await workspace.refreshSessions()
        } catch let e as AgentAPIError {
            await loadSignIns()
            // trusting a tile's source is answered on the web (the app has no trust card)
            signInProblem = e.isConflict && signInHere?.trust == true ? "\(e.description) \(AgentSigninWait.trustOnWeb)" : e.description
            Haptics.failed()
        } catch {
            signInProblem = workspace.describe(error)
            Haptics.failed()
        }
    }

    func describe(_ e: any Error) -> String {
        if let a = e as? AgentAPIError { return a.description }
        if let f = e as? FormError { return f.description }
        return workspace.describe(e)
    }

    /// A new session took this one's place (a sign-in restart, a /clear):
    /// this window's back, restore and Handoff, and the sessions screen's
    /// tab, name the session that runs.
    func replaced(_ old: String, by new: String) {
        nav?.restarted(from: old, to: new)
        tabLink?.shows(session: new)
    }
}

/// The ACP agent, full screen, transcript only (§13, §15): diffs, tool
/// output and the sign-in terminal open as sheets and come back.
struct AgentScreen: View {
    let workspace: WorkspaceModel
    var cwd: String?
    var sessionID: String?

    @State private var model: AgentScreenModel?
    /// This window's navigation.
    @Environment(WorkspaceNav.self) private var nav
    @State private var fullScreen = false
    @State private var signingIn = false
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.openURL) private var openURL
    /// Hosted as a tab of a tile's sessions screen (D132): nil for a screen
    /// of its own. A tab puts its items in the bar only while in front.
    @Environment(\.sessionTab) private var tab
    @Environment(\.panelActive) private var panelActive

    var body: some View {
        Group {
            if let m = model {
                if m.sessionID == nil { AgentLauncher(model: m) } else { session(m) }
            } else {
                ProgressView()
            }
        }
        .modifier(SessionTitle(title: model?.state?.title ?? "Agent" + (cwd.map { " · \(TileInfo.humanize($0))" } ?? "")))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar(fullScreen ? .hidden : .visible, for: .navigationBar)
        .task {
            if model == nil {
                let m = AgentScreenModel(workspace: workspace, nav: nav, cwd: cwd, sessionID: sessionID)
                m.tabLink = tab
                model = m
                await m.load()
            }
        }
        .onDisappear { model?.stop() }
        .onChange(of: scenePhase) { _, p in if p == .active { Task { await model?.catchUp() } } }
    }

    @ViewBuilder private func session(_ m: AgentScreenModel) -> some View {
        VStack(spacing: 0) {
            if m.waitsForSignin {
                // started by the person's workspace agent and signed out (D267): it waits for them — only they can sign it
                // in — its brief held; their saved sign-in, where one serves, goes in by their own tap here
                AgentSigninWait(model: m) { signingIn = true }
            } else if let login = m.signInCommand {
                VStack(alignment: .leading, spacing: 4) {
                    HStack {
                        Label("\(login.provider) needs you to sign in", systemImage: "person.badge.key")
                            .font(.subheadline)
                        Spacer()
                        Button("Sign in") { signingIn = true }.xbinPrimary()
                    }
                    // on the tile's fresh home the login is written there, where the
                    // tile's code can read it: said before the button is pressed (D255)
                    if m.homeIsFresh {
                        Text(AgentSignInWords.freshHome)
                            .font(.footnote)
                    }
                    // the truth about what this button does (D230): the app has no
                    // guided sign-in, so it signs in on this tile; a sign-in saved
                    // on the web is used here without any of this
                    Text(AgentSignInWords.tileOnly)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
                .padding(10)
                .background(XbinColor.warnBackground)
            }
            // Agent output sits on the panel, a person's turns on the inset
            // panel (product-ui 8).
            AgentTranscriptList(model: m)
                .background(XbinColor.surface)
                .sheet(item: Binding(get: { m.review }, set: { m.review = $0 })) { r in ChangeReviewSheet(request: r, source: m.reviewSource) }
            // the stream's trouble, an error, the ended state, xbin's slash menu and what a command came to (D316)
            AgentComposerLines(model: m)
            // a draft the workspace agent's view handed over: labelled as its
            // suggestion until the person edits or sends it (D233)
            AgentSuggestedDraft(model: m)
            composer(m)
        }
        .modifier(AttachPickers(picker: m.picker))
        .modifier(AgentCommandSheets(model: m))
        .toolbar {
            if tab == nil || panelActive {
            ToolbarItemGroup(placement: .primaryAction) {
                if let pickers = m.state?.pickers(provider: m.provider), !pickers.isEmpty {
                    Menu {
                        ForEach(pickers) { p in
                            Picker(selection: Binding(get: { p.current }, set: { v in Task { await m.set(p.id, to: v) } })) {
                                ForEach(p.values) { v in Text(verbatim: v.label).tag(v.value) }
                            } label: { Text(verbatim: p.label) }
                        }
                    } label: { Image(systemName: "slider.horizontal.3") }
                }
                Menu {
                    if tab == nil {
                        Button("Full screen", systemImage: "arrow.up.left.and.arrow.down.right") { fullScreen.toggle() }
                        Button("Terminal on this tile", systemImage: "apple.terminal") {
                            if let c = m.cwd { workspace.open(.terminal(cwd: c, session: nil), in: nav) }
                        }
                    }
                    Button("End session", systemImage: "stop.circle", role: .destructive) { Task { await m.end() } }
                } label: { Image(systemName: "ellipsis.circle") }
            }.preferVerticalBar()
            }
        }
        .overlay(alignment: .topTrailing) {
            if fullScreen {
                Button { fullScreen = false } label: {
                    Image(systemName: "arrow.down.right.and.arrow.up.left").padding(8).background(.ultraThinMaterial, in: Circle())
                }.padding(8)
            }
        }
        .sheet(item: Binding(get: { m.detail }, set: { m.detail = $0 })) { tool in ToolDetailSheet(tool: tool, source: m.reviewSource) }
        .fullScreenCover(isPresented: $signingIn) {
            if let c = m.cwd, let login = m.signInCommand {
                NavigationStack {
                    TerminalScreen(workspace: workspace, cwd: c, initialInput: login.command + "\n")
                        .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Done") { signingIn = false } } }
                }
            }
        }
    }

    /// Stop, while a turn runs (a plain function: a ViewBuilder can't
    /// assign): what waits comes back into the composer first (D197).
    private func stopAction(_ m: AgentScreenModel, busy: Bool) -> (@MainActor () -> Void)? {
        guard busy else { return nil }
        return { Task { await m.stopTurn() } }
    }

    @ViewBuilder private func composer(_ m: AgentScreenModel) -> some View {
        let busy = m.state?.isBusy ?? false
        let chips = m.attachments.map { ChatAttachment(id: $0.id, name: $0.file.name, mime: $0.file.mime) }
        // (the slash menu is the screen's own, over the composer: xbin's commands with the agent's — AgentCommandMenu)
        let c = ChatComposer(placeholder: m.ended ? "The session ended" : "Message the agent", busy: busy,
                             disabled: m.ended, attachments: chips, canAttach: !m.ended, slash: [],
                             sendWhileBusy: m.queueSupported && !m.ended)
        let held = m.state?.queue ?? []
        // what a command came to stays until the person types again
        let text = Binding(get: { m.draft }, set: { v in
            guard v != m.draft else { return }
            m.draft = v
            if m.said != nil, !v.isEmpty { m.said = nil }
        })
        let onSend: @MainActor (String) -> Void = { text in
            m.draft = text
            Task { await m.send() }
        }
        let onStop = stopAction(m, busy: busy)
        let onAttach: @MainActor () -> Void = { Task { await m.pickAttachments() } }
        let onRemove: @MainActor (String) -> Void = { id in m.removeAttachment(id) }
        // The send button needs text; files alone go with this chip.
        let sendFiles = m.draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !m.attachments.isEmpty && !m.ended
            && (!busy || m.queueSupported)
        if sendFiles || !held.isEmpty {
            ComposerView(composer: c, text: text, onSend: onSend, onStop: onStop, onAttach: onAttach,
                         onRemoveAttachment: onRemove) {
                // the messages held for the turn's end (D197): × takes one back
                ForEach(held) { q in QueuedChip(item: q) { Task { await m.takeBack(q.id) } } }
                if sendFiles {
                    Button {
                        Task { await m.send() }
                    } label: {
                        Label(m.attachments.count == 1 ? "Send the file" : "Send \(m.attachments.count) files",
                              systemImage: "arrow.up.circle.fill")
                    }
                    .xbinPrimary()
                    .controlSize(.small)
                }
            }
        } else {
            ComposerView(composer: c, text: text, onSend: onSend, onStop: onStop, onAttach: onAttach,
                         onRemoveAttachment: onRemove)
        }
    }
}

/// A session the person's workspace agent started whose coding agent is
/// signed out (D267): it waits for its person — the agent can't sign it in,
/// and is never handed a link, a code or a key — and the brief they approved
/// is held, sent once it is signed in. Where they have a saved sign-in that
/// would serve it, "Use my … sign-in in this session" puts it in: their own
/// tap, armed like Allow (600 ms after it shows, the app in front). Where
/// they have none, the sign-in is made on the web (the guided sign-in isn't
/// the app's), or on this tile in a terminal.
struct AgentSigninWait: View {
    let model: AgentScreenModel
    /// The tile's own sign-in, in a terminal (the app's existing one).
    let signInHere: () -> Void
    @State private var arming = AgentArming()
    @Environment(\.scenePhase) private var phase
    @Environment(SceneModel.self) private var scene: SceneModel?

    /// The web's words on the card of a session the agent started.
    static let held = "Your workspace agent started this session and reads what it prints: a sign-in goes into it only when you choose it here. A brief you approved for it that it couldn't take signed out is sent once it is signed in."
    /// The app's: where a sign-in is made when none is saved (D340: in
    /// Settings → Sign-ins — once saved it is offered here).
    static let onWeb = "Save a sign-in in Settings → Sign-ins and it is offered here, or open this session on the web: a sign-in made on its card there goes into it."
    static let trustOnWeb = "Whether you trust this tile's source is answered on the web, on this session's card."

    var body: some View {
        let m = model
        let name = m.provider?.name ?? StartWords.providerNames[m.providerID ?? ""] ?? m.providerID ?? ""
        let row = StartWords.signinRow(id: m.sessionID ?? "", tile: m.cwd ?? "", provider: m.providerID ?? "", providerName: m.provider?.name ?? "")
        VStack(alignment: .leading, spacing: 8) {
            Label { Text(verbatim: row.title).font(.subheadline.weight(.semibold)) } icon: { Image(systemName: "person.badge.key") }
                .accessibilityIdentifier("agent-signin-wait")
            AgentChipFlow(spacing: 10) {
                ForEach(Array((row.chips + row.parts).enumerated()), id: \.offset) { _, p in
                    Text(verbatim: p).font(.caption).foregroundStyle(XbinColor.muted)
                }
            }
            Text(verbatim: Self.held).font(.footnote).fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("agent-signin-held")
            if let sg = m.usableSignIn {
                if m.signInHere.map({ $0.inject }) ?? true {
                    Button { if arming.armed { Task { await m.useSignIn(sg) } } } label: {
                        Text(verbatim: "Use my \(sg.name) sign-in in this session").frame(maxWidth: .infinity, minHeight: 44)
                    }
                    .xbinPrimary()
                    .disabled(!arming.armed || m.restarting)
                    .accessibilityHint(arming.armed ? Text(verbatim: "") : Text("Available in a moment"))
                    .accessibilityIdentifier("agent-signin-use")
                    .onAppear { arming.arm(settle: 0.4) }
                } else if m.signInHere?.trust == true {
                    Text(verbatim: "On this tile xbin asks first whether you trust its source. \(Self.trustOnWeb)").font(.footnote)
                        .accessibilityIdentifier("agent-signin-trust")
                } else {
                    Text(verbatim: "Your saved sign-in \(sg.name) can't go into this session: \(m.signInHere?.why ?? "").").font(.footnote)
                        .accessibilityIdentifier("agent-signin-not-here")
                }
            } else {
                if let stale = m.staleSignIn {
                    // the default that can't serve any more: said, never offered (the web's card's words)
                    Text(verbatim: stale.refusedAt != nil ? "\(name) refused your saved sign-in \(stale.name) when a session last used it: sign in again — the new one becomes your default."
                         : "Your saved sign-in \(stale.name) expired: sign in again.").font(.footnote)
                        .accessibilityIdentifier("agent-signin-stale")
                }
                Text(verbatim: Self.onWeb).font(.footnote).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("agent-signin-on-web")
                // straight to this coding agent's sign-ins (D340); the card reads them again once one is saved
                if let p = m.providerID, !p.isEmpty {
                    Button("Save a sign-in in Settings") { scene?.openSettings(.signIns(p)) }
                        .xbinSecondary()
                        .accessibilityIdentifier("agent-signin-settings")
                }
                if m.signInCommand != nil {
                    Button("Sign in on this tile", action: signInHere).xbinSecondary()
                    Text(AgentSignInWords.tileOnly).font(.footnote).foregroundStyle(.secondary)
                    if m.homeIsFresh { Text(AgentSignInWords.freshHome).font(.footnote) }
                }
            }
            if let p = m.signInProblem {
                Label { Text(verbatim: p) } icon: { Image(systemName: "exclamationmark.octagon") }
                    .font(.footnote).foregroundStyle(XbinColor.danger)
                    .accessibilityIdentifier("agent-signin-problem")
            }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(XbinColor.warnBackground)
        .onChange(of: phase) { _, p in if p == .active { arming.arm() } else { arming.disarm() } }
        .onChange(of: m.usableSignIn?.id) { _, _ in arming.arm() }
        // a sign-in saved or changed in Settings (D340): what this card offers, read again
        .onChange(of: m.workspace.codingAgentsChanged) { _, _ in Task { await m.loadSignIns() } }
        .task(id: m.sessionID) { if m.usableSignIn == nil, m.signInHere == nil { await m.loadSignIns() } }
    }
}

/// The transcript: the loaded rows (a list that holds the reader's place
/// through loads and unloads, D130), the activity line, the jump-to-latest
/// pill. Its own view, so a keystroke in the composer re-renders none of it
/// and a structural change (a row added or unloaded) nothing else.
struct AgentTranscriptList: View {
    let model: AgentScreenModel

    var body: some View {
        let rows = model.rows
        TranscriptView(follow: true, older: rows.hasOlder, newer: rows.hasNewer, fresh: rows.fresh, idType: String.self,
                       onMore: { model.loadOlder() }, onNewer: { model.loadNewer() },
                       onScrolled: { model.atBottom($0) }, onVisible: { model.visible($0) },
                       onJump: { model.jumpToLatest() }) {
            ForEach(rows.rows) { row in AgentRowView(model: model, row: row) }
            AgentActivityLine(rows: rows)
        }
        #if DEBUG
        // The window as the UI tests read it (nothing for a person).
        .overlay(alignment: .topLeading) {
            let w = rows.window
            Color.clear.frame(width: 1, height: 1)
                .accessibilityElement()
                .accessibilityIdentifier("agent-window")
                .accessibilityLabel("rows \(rows.rows.count) segments \(w.segmentCount) following \(w.following) detached \(w.detached) fresh \(rows.fresh) older \(rows.hasOlder) newer \(rows.hasNewer) last \(w.lastSeq)")
        }
        #endif
    }
}

/// One row: observes its own item (and open state) only.
struct AgentRowView: View {
    let model: AgentScreenModel
    let row: AgentRow

    var body: some View {
        let r = row, rows = model.rows
        AgentItemView(model: model, item: row.item, isOpen: Binding(get: { r.isOpen }, set: { rows.setOpen(r, $0) }))
    }
}

/// The line under a running turn.
struct AgentActivityLine: View {
    let rows: AgentRows

    var body: some View {
        if let a = AgentChat.activity(rows.activity) { ActivityView(activity: a) }
    }
}

/// One transcript item as a renderer chat component. It reads the session's
/// status only where it matters (a run that may still stream, a thought
/// not done), so a status change re-renders those rows and no others.
struct AgentItemView: View {
    let model: AgentScreenModel
    let item: TranscriptItem
    /// A thought's or tool card's open state.
    let isOpen: Binding<Bool>

    var body: some View {
        let rows = model.rows
        switch item {
        case .message(let msg):
            MessageView(message: AgentChat.message(msg, status: msg.open ? rows.status : .idle, ended: msg.open && rows.ended,
                                                   agentName: rows.agentName ?? model.provider?.name ?? "Agent",
                                                   blocks: { model.memo.blocks(id: msg.id, text: $0) }),
                        onLink: { url in UIApplication.shared.open(url) }) {
                // Copy under the bubble (#34): an agent's Markdown as rich
                // text, with its lists, tables and links; a prompt as it is.
                if !msg.text.isEmpty { MessageCopyMenu(text: msg.text, markdown: msg.role != .user) }
            }
        case .thought(let t):
            ThinkingView(thinking: AgentChat.thinking(t, status: t.done ? .idle : rows.status, ended: !t.done && rows.ended),
                         isOpen: isOpen)
        case .tool(let t):
            ToolCardView(card: AgentChat.toolCard(t), isOpen: isOpen,
                         hasContent: AgentChat.hasContent(t), onOpen: { model.detail = t }) {
                ToolContentView(tool: t, model: model)
            }
        case .plan(let p):
            PlanView(plan: AgentChat.plan(p))
        case .permission(let p):
            ApprovalView(approval: AgentChat.approval(p)) { id, feedback in
                Task { await model.choose(p, optionID: id, feedback: feedback) }
            }
        case .question(let q):
            QuestionView(question: AgentChat.question(q), onSubmit: { content in
                Task { await model.answer(q, content: content) }
            }, onSkip: { Task { await model.answer(q, content: nil) } })
        case .changes(let c):
            // folded to its counts, open to its files; a file's diff opens in the review (D210)
            let set = ChangeSet(turn: c)
            ChangesCard(set: set, title: "This turn changed", isOpen: isOpen) { model.openReview(set, at: $0) }
        case .turnEnd(let d):
            StepView(step: AgentChat.divider(d))
        case .gap(let g):
            StepView(step: ChatStep(glyph: "…", text: g.label, tone: .muted))
        }
    }
}

/// What an opened tool card shows inline: its diff, the tail of its output
/// (ANSI already stripped to styled text), a subagent's own steps.
struct ToolContentView: View {
    let tool: ToolCall
    let model: AgentScreenModel

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let set = ChangeSet(tool: tool) {
                ChangedFilesList(set: set) { model.openReview(set, at: $0) }
            }
            if !tool.output.isEmpty {
                let v = tool.outputView(maxCharacters: 4000, maxLines: 30)
                Text(verbatim: v.tail.plain)
                    .font(.caption.monospaced())
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if v.hiddenLines > 0 {
                    Button("Show all (\(v.hiddenLines) more lines)") { model.detail = tool }.font(.caption)
                }
            } else if tool.diffs.isEmpty {
                ForEach(Array(tool.texts().enumerated()), id: \.offset) { _, s in
                    Text(verbatim: s).font(.callout).frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            if !tool.children.isEmpty {
                TranscriptView(follow: false, nested: true) {
                    ForEach(tool.children) { c in AgentItemView(model: model, item: c, isOpen: model.nestedOpen(c.id)) }
                }
            }
        }
    }
}

/// A tool call full screen: the whole output, every changed file (a file's
/// diff pushed, D210).
struct ToolDetailSheet: View {
    let tool: ToolCall
    let source: ReviewSource
    @State private var path: [Int] = []
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let set = ChangeSet(tool: tool)
        NavigationStack(path: $path) {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    if !tool.command.isEmpty {
                        Text(verbatim: tool.command).font(.callout.monospaced()).textSelection(.enabled)
                    }
                    if let set { ChangedFilesList(set: set, limit: 200) { i in path = [i ?? 0] } } // every file (xbind reports 200 at most)
                    if !tool.output.isEmpty {
                        Text(verbatim: tool.outputView(maxCharacters: 400_000).full.plain)
                            .font(.caption.monospaced())
                            .textSelection(.enabled)
                    }
                    if let raw = tool.rawInputText, tool.output.isEmpty, tool.diffs.isEmpty {
                        Text(verbatim: raw).font(.caption.monospaced()).textSelection(.enabled)
                    }
                }
                .padding()
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .navigationTitle(Text(verbatim: tool.headline))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
            .navigationDestination(for: Int.self) { i in
                if let set { FileReviewScreen(set: set, source: source, index: i, onDone: { dismiss() }) }
            }
        }
    }
}

/// A draft that came from the workspace agent's view (D233): what a model
/// wrote, so the app says whose it is — "Suggested by your agent's page —
/// not your words" — wherever it shows it, until the person edits it or
/// presses Send. Nothing sends it.
struct AgentSuggestedDraft: View {
    let model: AgentScreenModel
    /// The launcher has no composer yet: the text itself shows here.
    var showsText = false

    var body: some View {
        if model.suggestionShown {
            VStack(alignment: .leading, spacing: 4) {
                Label {
                    Text(verbatim: AgentBridge.draftLabel).font(.caption.weight(.bold))
                } icon: {
                    Image(systemName: "exclamationmark.bubble").font(.caption)
                }
                .foregroundStyle(XbinColor.warn)
                if showsText {
                    Text(verbatim: model.draft).font(.callout).lineLimit(8).frame(maxWidth: .infinity, alignment: .leading)
                        .padding(8).background(XbinColor.surface2, in: .xbinPlate)
                }
                Text(verbatim: AgentBridge.draftNote).font(.caption).foregroundStyle(XbinColor.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(XbinColor.warnBackground)
            .overlay(alignment: .leading) { Rectangle().fill(XbinColor.warn).frame(width: 3) }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("agent-draft-suggested")
        }
    }
}

/// No session yet: pick the agent (created eagerly), or resume one from
/// history (D75).
struct AgentLauncher: View {
    let model: AgentScreenModel

    var body: some View {
        List {
            if model.cwd == nil {
                Text("Open an agent from a tile (its menu → Agent here).").foregroundStyle(.secondary)
            }
            if model.suggestionShown {
                // what waits for the session picked below — shown, never sent by being handed over
                Section { AgentSuggestedDraft(model: model, showsText: true).listRowInsets(EdgeInsets()) }
            }
            Section("Start") {
                ForEach(model.offered) { p in
                    Button {
                        Task { await model.create(provider: p.id) }
                    } label: {
                        Label { Text(verbatim: p.name) } icon: { Image(systemName: XbinGlyphs.symbol("agent")) }
                    }
                    .disabled(model.starting || model.cwd == nil)
                    .accessibilityIdentifier("agent-start:\(p.id)")
                }
                // the ones the person hid (D340): named, and the way to the setting
                HiddenAgentsLine(names: model.hiddenNames, allHidden: model.offered.isEmpty)
            }
            if !model.history.isEmpty {
                Section("Resume") {
                    ForEach(model.history) { h in
                        Button {
                            Task { await model.create(provider: h.provider, resume: h.id) }
                        } label: {
                            VStack(alignment: .leading) {
                                Text(verbatim: h.name.isEmpty ? h.preview : h.name).lineLimit(2)
                                Text(verbatim: "\(h.provider) · \(h.turns) turns").font(.caption).foregroundStyle(.secondary)
                                // a resume xbind would refuse (D271): its words, and nothing to tap — the coding agent's own
                                // copy of the conversation isn't in the home a session gets now
                                if !h.resumeGone.isEmpty {
                                    Text(verbatim: "Can't be resumed: \(h.resumeGone)").font(.caption).foregroundStyle(XbinColor.warn)
                                        .fixedSize(horizontal: false, vertical: true)
                                        .accessibilityIdentifier("agent-resume-gone")
                                }
                            }
                        }
                        .disabled(!h.resumable || model.starting)
                    }
                }
            }
            if let e = model.error {
                // a start xbind refused, in its words (a limit: which, whose, what to do — D320): whole, selectable
                Section {
                    Text(verbatim: e).foregroundStyle(XbinColor.danger)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                        .accessibilityIdentifier("agent-start-error")
                }
            }
        }
        .overlay { if model.starting { ProgressView() } }
        .onChange(of: model.workspace.codingAgentsChanged) { _, _ in Task { await model.reloadOffer() } }
    }
}

/// A message held for the running turn's end (D197), over the composer:
/// what it says (a preview), and × to take it back into the composer.
struct QueuedChip: View {
    let item: QueuedMessage
    let onTakeBack: @MainActor () -> Void

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: XbinIcons.UI.queued).font(.caption).foregroundStyle(XbinColor.muted)
            Text(verbatim: item.text.isEmpty ? item.files.joined(separator: ", ") : item.text)
                .font(.footnote).lineLimit(1).truncationMode(.tail).frame(maxWidth: 220, alignment: .leading)
            Button(action: onTakeBack) {
                Image(systemName: "xmark").font(.caption2.weight(.bold)).foregroundStyle(XbinColor.muted)
                    .frame(width: 22, height: 22).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Take back")
        }
        .padding(.leading, 10)
        .padding(.trailing, 4)
        .padding(.vertical, 4)
        .background(XbinColor.surface, in: .xbinPlate)
        .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: "Queued: " + item.text))
        .accessibilityIdentifier("queued-chip")
    }
}

import Observation
import SwiftUI
import XbinAgent
import XbinCore
import XbinRenderer

/// The agent screen's sign-in line as a switch (D361; docs/agent-signins.md
/// → Switching an open session): what THIS open session runs on, and the
/// person's own switch to another of their saved sign-ins for its coding
/// agent, the CLI's own login in the home it mounts, or the workspace's
/// models. xbind decides what may be chosen (`GET /agent/signins?session=`
/// → `switch`; XbinCore `AgentSwitchWords`, the web's agent-switch-words.js);
/// this draws it and decides nothing. A choice restarts the session in
/// place (`POST …/restart {signin}`, AgentScreenModel.restart(signin:)): the
/// screen follows the session that takes its place; nothing else changes —
/// not the default, not the person's other sessions.
///
/// While a turn is at work the switch waits for it to end (the line with the
/// one working mark, Cancel, Switch now after a confirmation naming what is
/// lost), as the web's does. It waits on this screen only: leaving it drops
/// the wait (never a switch later, behind the person's back), which the
/// menu says; from the background, the catch-up's turn end runs it.
///
/// The person's own: the menu appears only where xbind answers it (anyone
/// else is refused the whole answer: no anchor), and nothing of it goes into
/// a notification, a widget, a Live Activity or the log (DEBUG: counts and
/// statuses only).
@MainActor
@Observable
final class AgentSigninSwitchModel {
    @ObservationIgnored weak var screen: AgentScreenModel?
    /// What the session may switch to, as xbind last answered; nil: no menu
    /// (an older xbind, someone else's session, a read that failed).
    private(set) var menu: AgentSwitchWords.Menu?
    private(set) var answer: SigninSwitch?
    /// The menu is up (a popover on iPad, a sheet on iPhone).
    var open = false
    /// A switch that waits for the turn's end.
    private(set) var pending: Pending?
    /// The row that waits for the tile's trust, tapped: what to do, under it.
    var trustShown: String?
    /// A switch that starts a new conversation, waiting for the person's yes.
    var asking: AgentSwitchWords.Row?
    /// Switch now, waiting for the person's yes.
    var askingNow = false
    /// Why the restart didn't go (xbind's words).
    private(set) var problem: String?
    private(set) var switching = false
    /// A sub-agent's or a scheduled job's run: its reason, shown by a tap on the plain line.
    var fixedShown = false
    /// Add a sign-in…: the Settings add sheet, over the menu.
    var adding: AddSignInSheet.Target?
    @ObservationIgnored private(set) var agents: CodingAgentsModel?
    /// What runs once the menu has closed (Sign-ins… opens Settings).
    @ObservationIgnored var afterClose: (@MainActor () -> Void)?
    /// The menu's size, measured where it is drawn (kept: the next open starts from it).
    private(set) var fit = MenuFit()

    struct Pending: Equatable {
        let session: String
        let use: String
        let label: String
    }

    /// The menu is as big as what it holds: the popover as wide as its
    /// rows need on one line (within bounds; a reason under a row wraps),
    /// the popover and the sheet as tall as the content — then it scrolls.
    struct MenuFit: Equatable {
        /// The content's height at the width it is drawn.
        var tall: CGFloat = 0
        /// The rows' and the actions' width, each on one line.
        var rows: CGFloat = 0
        /// The scroll view's safe-area insets, top and bottom together (the sheet's home indicator), and
        /// leading and trailing together (a popover's arrow on a side).
        var inset: CGFloat = 0
        var side: CGFloat = 0
        static let minWidth: CGFloat = 300, maxWidth: CGFloat = 520, maxHeight: CGFloat = 560
        /// Before the first measure: about five rows and the actions.
        static let guess: CGFloat = 320

        /// (a point spare: a row measured to the last fraction must not wrap on the rounding)
        var width: CGFloat { min(max((rows + side + 1).rounded(.up), Self.minWidth), Self.maxWidth) }
        /// The sheet's one detent: the content's height — the system adds the home indicator's inset
        /// under it (and keeps it on the screen).
        var sheetHeight: CGFloat { tall > 0 ? tall.rounded(.up) : Self.guess }
        /// The popover's: the content and whatever the scroll view insets it by.
        var popoverHeight: CGFloat { min(tall > 0 ? (tall + inset).rounded(.up) : Self.guess, Self.maxHeight) }
    }

    /// A measure of the menu; a change under half a point is none (no
    /// layout chasing its own rounding).
    func measure(_ k: WritableKeyPath<MenuFit, CGFloat>, _ v: CGFloat) {
        guard abs(fit[keyPath: k] - v) >= 0.5 else { return }
        fit[keyPath: k] = v
        #if DEBUG
        NSLog("xbin-switch fit: tall %.1f rows %.1f inset %.1f side %.1f", fit.tall, fit.rows, fit.inset, fit.side)
        #endif
    }

    var provider: String { screen?.provider?.name ?? "The agent" }

    /// The anchor's words: what the session runs on (nil: no menu, no anchor).
    var anchor: (label: String, kind: String)? {
        guard let menu, let answer else { return nil }
        return AgentSwitchWords.anchor(answer, menu: menu, provider: provider)
    }

    /// A turn is at work now: the screen's live state, else the menu's.
    var busy: Bool { screen?.state?.isBusy ?? menu?.busy ?? false }

    /// The session's tab on the web, where a tile's trust is answered.
    var webURL: URL? {
        guard let s = screen, let id = s.sessionID, let cwd = s.cwd else { return nil }
        return s.workspace.origin.url(path: AgentSwitchWords.webPath(tile: cwd, session: id))
    }

    /// Reads the session's `switch` — at the screen's open, at each tap on
    /// the anchor, after a switch (the new session). Asked on its own.
    func read() async {
        guard let s = screen, let id = s.sessionID, s.historyID == nil else {
            menu = nil
            answer = nil
            return
        }
        if let p = pending, p.session != id { pending = nil } // another session here now (a /clear): never carried over
        let j = await s.workspace.agent.signins(session: id)
        guard s.sessionID == id else { return } // a newer session since: its own read
        var sw = SigninSwitch.of(j)
        #if DEBUG
        // a test's knob (-XbinSwitchConversationNew YES): the answer says the conversation can't be kept — the
        // scripted agent always can, a real one sometimes can't
        if UserDefaults.standard.bool(forKey: "XbinSwitchConversationNew"), sw != nil { sw?.conversation = "new" }
        NSLog("xbin-switch read: %@, options %d, busy %d", sw == nil ? "none" : sw!.fixed.isEmpty ? "switch" : "fixed", sw?.options.count ?? 0, sw?.busy == true ? 1 : 0)
        #endif
        answer = sw
        menu = AgentSwitchWords.menu(sw, provider: provider, now: Date())
        if menu == nil { open = false }
    }

    func tapAnchor() {
        guard let menu else { return }
        if !menu.fixed.isEmpty {
            fixedShown.toggle()
            return
        }
        problem = nil
        trustShown = nil
        open = true
        Task { await read() }
    }

    /// A row tapped: what xbind's answer allows, nothing else.
    func choose(_ row: AgentSwitchWords.Row) {
        guard let menu else { return }
        switch AgentSwitchWords.choose(row, in: menu, busy: screen?.state?.isBusy) {
        case .none: return
        case .trustOnWeb: trustShown = trustShown == row.use ? nil : row.use
        case .afterTurn, .restart:
            if menu.note.isEmpty { commit(row) } else { asking = row } // a new conversation: asked first
        }
    }

    /// The choice goes: now, or held for the turn's end.
    func commit(_ row: AgentSwitchWords.Row) {
        asking = nil
        guard let menu, let id = screen?.sessionID else { return }
        open = false
        switch AgentSwitchWords.choose(row, in: menu, busy: screen?.state?.isBusy) {
        case .afterTurn(let use): pending = Pending(session: id, use: use, label: row.label)
        case .restart(let use): Task { await go(use) }
        case .none, .trustOnWeb: break
        }
    }

    func cancelPending() { pending = nil }

    /// Switch now, confirmed: the restart ends the turn.
    func switchNow() {
        guard let p = pending else { return }
        pending = nil
        Task { await go(p.use) }
    }

    /// The feed moved: the turn ended — the switch that waited goes; the session ended — it goes nowhere.
    func follow(busy: Bool, ended: Bool) {
        guard let p = pending else { return }
        if ended || p.session != screen?.sessionID {
            pending = nil
        } else if !busy {
            pending = nil
            Task { await go(p.use) }
        }
    }

    /// The screen went away: a switch that waited goes with it.
    func leave() {
        pending = nil
        open = false
        asking = nil
        askingNow = false
    }

    /// Add a sign-in…: the Settings add sheet for this coding agent, over
    /// the menu (the default changes only where the add sheet says so); where
    /// one can't be added here, Settings → Sign-ins says why.
    func add(orSettings: @escaping @MainActor () -> Void) async {
        guard let s = screen, let p = s.providerID else { return }
        let m = agents ?? CodingAgentsModel(workspace: s.workspace)
        agents = m
        await m.load()
        if let l = m.signins, l.whyNot.isEmpty, let h = l.harness(p), h.canAdd, h.guided || h.canPaste {
            adding = AddSignInSheet.Target(harness: h, start: h.guided ? .guided : .paste)
        } else {
            afterClose = orSettings
            open = false
        }
    }

    /// The menu closed: what waited for that.
    func closed() {
        let then = afterClose
        afterClose = nil
        then?()
    }

    private func go(_ use: String) async {
        guard let s = screen else { return }
        problem = nil
        switching = true
        defer { switching = false }
        do {
            try await s.restart(signin: use)
            #if DEBUG
            NSLog("xbin-switch restart: ok")
            #endif
        } catch {
            let e = error as? AgentAPIError
            #if DEBUG
            NSLog("xbin-switch restart: refused %d", e?.status ?? 0)
            #endif
            await read()
            var words = s.describe(error)
            // trusting a tile's source is answered on the web (the app has no trust card)
            if e?.isConflict == true, menu?.rows.first(where: { $0.use == use })?.trust != nil { words += " " + AgentSwitchWords.trustOnWeb }
            problem = words
            Haptics.failed()
        }
    }
}

/// The anchor at the leading edge of the usage header's row: what the
/// session runs on (its name, its kind as its own element) and a chevron —
/// the menu. A sub-agent's or a scheduled job's run: plain words, the
/// reason on a tap.
struct AgentSwitchAnchor: View {
    @Bindable var model: AgentSigninSwitchModel

    var body: some View {
        if let a = model.anchor, let menu = model.menu {
            let fixed = !menu.fixed.isEmpty
            Button { model.tapAnchor() } label: {
                HStack(spacing: 4) {
                    if model.switching { WorkingMark(size: 7) }
                    Text(verbatim: a.label).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.text)
                    if !a.kind.isEmpty { Text(verbatim: a.kind).font(.caption).foregroundStyle(XbinColor.muted) }
                    Image(systemName: fixed ? "info.circle" : "chevron.down").font(.caption2).foregroundStyle(XbinColor.muted)
                }
                .lineLimit(1)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(model.switching)
            .accessibilityLabel(Text(verbatim: [a.label, a.kind].filter { !$0.isEmpty }.joined(separator: ", ")))
            .accessibilityHint(Text(verbatim: fixed ? "Says why it isn't switched here" : "Switch what this session signs in with"))
            .accessibilityIdentifier(fixed ? "agent-signin-fixed" : "agent-signin-switch")
            // under the anchor, its arrow on its top edge pointing up at it: the anchor sits right under the top
            // bar, which the popover covered when the system put it beside the anchor (and squeezed above it
            // with the arrow on .bottom)
            .popover(isPresented: $model.open, arrowEdge: .top) { AgentSwitchMenu(model: model) }
        }
    }
}

/// Under the header: the switch that waits for the turn's end, a fixed
/// session's reason, a refusal — and the reads, keyed on the session shown.
struct AgentSwitchLines: View {
    @Bindable var model: AgentSigninSwitchModel
    /// The session and its coding agent: a read each time either changes.
    let key: String

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let p = model.pending {
                // on the words' first line: where they wrap (a narrow phone, a long name) the mark and the
                // actions stay with the line they belong to, not centred on the pair
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    WorkingMark()
                    Text(verbatim: AgentSwitchWords.pending(p.label)).font(.caption).foregroundStyle(XbinColor.text)
                        .accessibilityIdentifier("agent-switch-pending")
                    Spacer(minLength: 4)
                    Button(AgentSwitchWords.cancel) { model.cancelPending() }
                        .font(.caption).accessibilityIdentifier("agent-switch-cancel")
                    Button(AgentSwitchWords.switchNow) { model.askingNow = true }
                        .font(.caption.weight(.semibold)).accessibilityIdentifier("agent-switch-now")
                }
                .padding(.vertical, 2)
            }
            if model.fixedShown, let fixed = model.menu?.fixed, !fixed.isEmpty {
                // xbind's words lead the web's menu as its header; here they are a line of their own: a sentence
                Text(verbatim: fixed.prefix(1).uppercased() + fixed.dropFirst()).font(.caption).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("agent-switch-fixed-why")
            }
            if let problem = model.problem {
                Text(verbatim: problem).font(.caption).foregroundStyle(XbinColor.danger).fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("agent-switch-problem")
            }
        }
        .padding(.horizontal, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(XbinColor.surface)
        .task(id: key) { await model.read() }
        .alert(AgentSwitchWords.confirmTitle(model.pending?.label ?? ""), isPresented: $model.askingNow) {
            Button(AgentSwitchWords.confirmOk, role: .destructive) { model.switchNow() }
            Button(AgentSwitchWords.cancel, role: .cancel) {}
        } message: {
            Text(verbatim: AgentSwitchWords.confirmBody)
        }
    }
}

/// The menu: one row per option xbind answered (the one in use ticked; one
/// that can't be chosen greyed with its reason), what a switch does to the
/// conversation, then Add a sign-in… and Sign-ins….
struct AgentSwitchMenu: View {
    @Bindable var model: AgentSigninSwitchModel
    @Environment(\.openURL) private var openURL
    @Environment(SceneModel.self) private var scene: SceneModel?

    var body: some View {
        let asking = model.asking
        let fit = model.fit
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                Text(verbatim: AgentSwitchWords.title).font(.footnote.weight(.semibold)).foregroundStyle(XbinColor.muted)
                    .padding(.horizontal, 14).padding(.top, 14).padding(.bottom, 6)
                    .accessibilityAddTraits(.isHeader)
                if let menu = model.menu {
                    ForEach(menu.rows) { r in
                        row(r)
                        Divider().padding(.leading, 36)
                    }
                    if !menu.note.isEmpty { line(menu.note, "agent-switch-fresh") }
                    if model.busy {
                        line(AgentSwitchWords.busy, "agent-switch-busy")
                        line(AgentSwitchWords.leaveCancels, "agent-switch-leave")
                    }
                }
                footer
            }
            // its height at the width it is drawn: the popover and the sheet are this tall
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { model.measure(\.tall, $0) }
            .background(alignment: .topLeading) { sizer }
        }
        .scrollBounceBehavior(.basedOnSize)
        .onGeometryChange(for: CGFloat.self) { $0.safeAreaInsets.top + $0.safeAreaInsets.bottom } action: { model.measure(\.inset, $0) }
        .onGeometryChange(for: CGFloat.self) { $0.safeAreaInsets.leading + $0.safeAreaInsets.trailing } action: { model.measure(\.side, $0) }
        .accessibilityIdentifier("agent-switch-menu")
        // a popover takes its content's ideal size; a sheet is the screen's width, its one detent this tall
        .frame(idealWidth: fit.width, idealHeight: fit.popoverHeight)
        .background(XbinColor.surface)
        .presentationDetents([.height(fit.sheetHeight)])
        .presentationDragIndicator(.visible)
        .alert(AgentSwitchWords.freshTitle(asking?.label ?? ""), isPresented: Binding(get: { model.asking != nil }, set: { if !$0 { model.asking = nil } })) {
            Button(AgentSwitchWords.freshOk) { if let asking { model.commit(asking) } }
            Button(AgentSwitchWords.cancel, role: .cancel) { model.asking = nil }
        } message: {
            Text(verbatim: AgentSwitchWords.fresh)
        }
        .sheet(item: $model.adding, onDismiss: { Task { await model.read() } }) { t in
            if let agents = model.agents { AddSignInSheet(model: agents, harness: t.harness, start: t.start) }
        }
        .onDisappear { model.closed() }
    }

    @ViewBuilder private func row(_ r: AgentSwitchWords.Row) -> some View {
        if r.checked {
            // the one in use: ticked, not a button (nor greyed as one that can't be chosen)
            rowContent(r)
                .accessibilityElement(children: .combine)
                .accessibilityAddTraits(.isSelected)
                .accessibilityIdentifier("agent-switch-row-\(r.use)")
        } else {
            // one that can't be chosen: greyed as a disabled button, its note and why said
            Button { model.choose(r) } label: { rowContent(r) }
                .buttonStyle(.plain)
                .disabled(r.disabled)
                .accessibilityIdentifier("agent-switch-row-\(r.use)")
        }
        trustLine(r)
    }

    private func rowContent(_ r: AgentSwitchWords.Row) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: "checkmark").font(.footnote.weight(.semibold)).foregroundStyle(XbinColor.accent)
                .opacity(r.checked ? 1 : 0).frame(width: 14).accessibilityHidden(!r.checked)
            VStack(alignment: .leading, spacing: 2) {
                AgentChipFlow(spacing: 8) { chips(r) }
                if !r.why.isEmpty {
                    Text(verbatim: r.why).font(.caption2).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
                }
            }
            // the row's whole width to its words (a Spacer here took the stack's spacing too: 8 pt short, and a
            // first line measured to fit wrapped)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.horizontal, 14).padding(.vertical, 8)
        .contentShape(Rectangle())
    }

    /// A row's first line: its name, its kind, the plan and the meter, its note — each its own element.
    @ViewBuilder private func chips(_ r: AgentSwitchWords.Row) -> some View {
        Text(verbatim: r.label).font(.subheadline.weight(.semibold)).foregroundStyle(XbinColor.text)
        Text(verbatim: r.kind).font(.caption).foregroundStyle(XbinColor.muted)
        if !r.plan.isEmpty { Text(verbatim: r.plan).font(.caption).foregroundStyle(XbinColor.text) }
        if let m = r.meter { AgentSwitchMeter(meter: m) }
        if !r.note.isEmpty {
            Text(verbatim: r.note).font(.caption).foregroundStyle(r.disabled || r.trust != nil ? XbinColor.warn : XbinColor.muted)
        }
    }

    /// Never drawn: the rows' first lines and the actions, each on one line
    /// at the menu's insets — the popover's width is made from it.
    private var sizer: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(model.menu?.rows ?? []) { r in
                HStack(spacing: 8) { chips(r) }.padding(.leading, 36).padding(.trailing, 14)
            }
            HStack(spacing: 18) {
                Label(AgentSwitchWords.add, systemImage: "plus")
                Label(AgentSwitchWords.list, systemImage: "key")
            }
            .font(.subheadline).padding(.horizontal, 14)
        }
        .fixedSize()
        .hidden()
        .accessibilityHidden(true)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { model.measure(\.rows, $0) }
    }

    @ViewBuilder private func trustLine(_ r: AgentSwitchWords.Row) -> some View {
        if model.trustShown == r.use {
            // the app never answers the trust question: where it is asked, on the web
            VStack(alignment: .leading, spacing: 6) {
                Text(verbatim: AgentSwitchWords.trustOnWeb).font(.caption).foregroundStyle(XbinColor.text)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("agent-switch-trust-web")
                if let url = model.webURL {
                    Button(AgentSwitchWords.openOnWeb) { openURL(url) }
                        .xbinSecondary().controlSize(.small)
                        .accessibilityIdentifier("agent-switch-open-web")
                }
            }
            .padding(.leading, 36).padding(.trailing, 14).padding(.bottom, 8)
        }
    }

    private func line(_ words: String, _ id: String) -> some View {
        Text(verbatim: words).font(.caption).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 14).padding(.top, 8)
            .accessibilityIdentifier(id)
    }

    private var footer: some View {
        HStack(spacing: 18) {
            Button {
                let p = model.screen?.providerID
                Task { await model.add { [scene] in scene?.openSettings(.signIns(p)) } }
            } label: {
                Label(AgentSwitchWords.add, systemImage: "plus")
            }
            .accessibilityIdentifier("agent-switch-add")
            Button {
                let p = model.screen?.providerID
                model.afterClose = { [scene] in scene?.openSettings(.signIns(p)) }
                model.open = false
            } label: {
                Label(AgentSwitchWords.list, systemImage: "key")
            }
            .accessibilityIdentifier("agent-switch-list")
        }
        .font(.subheadline)
        .padding(.horizontal, 14).padding(.vertical, 12)
    }
}

/// A row's meter: the one closest to its limit — its label, then the amount in its tone.
struct AgentSwitchMeter: View {
    let meter: AgentSwitchWords.Meter

    var body: some View {
        HStack(spacing: 4) {
            Text(verbatim: meter.label).foregroundStyle(XbinColor.muted)
            Text(verbatim: meter.amount).monospacedDigit()
                .foregroundStyle(meter.tone == "bad" ? XbinColor.danger : meter.tone == "warn" ? XbinColor.warn : XbinColor.text)
        }
        .font(.caption)
        .lineLimit(1)
    }
}

import SwiftUI
import XbinRenderer
import XbinCore
import XbinTerm

/// Needs you (plans/native.md §4): what waits for the user across every
/// workspace — agent sessions waiting on a permission, a question or their
/// sign-in (from each workspace's session directory, kept live by its events
/// socket), and what their workspace agent asked. Tapping opens it in its
/// workspace, in this window.
///
/// The workspace agent's **Approvals** (D412) is the same list, with the
/// same rows, arming and several-at-once, of one workspace's agent alone:
/// what is pending — its requests, its proposals, the tile agents it
/// started that wait — over what is always allowed, each with Take back.
struct InboxView: View {
    /// Approvals, of this workspace's agent; nil: Needs you, of every one.
    var approvals: WorkspaceModel?
    @Environment(AppModel.self) private var app
    @Environment(SceneModel.self) private var scene
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openWindow) private var openWindow
    @Environment(\.supportsMultipleWindows) private var multipleWindows
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.scenePhase) private var phase
    /// A row's Deny, Send and Allow answer as the sheet's Allow does (D251
    /// review L1, D266): not before the moment after the list shows, and
    /// again whenever its rows, their order or what a row decides change —
    /// a row going moves another under the finger — or the app comes back.
    @State private var rowArming = AgentArming()
    /// A 409 {refusal} a row's Allow was answered with, by workspace: the
    /// agent stopped meanwhile — no row offers Allow, the list says why once.
    @State private var refused: [String: String] = [:]
    /// Several decided at once (D269): what is selected, in one workspace.
    @State private var selection = AgentSelection()
    /// The bar's buttons answer as Allow does: a moment after the selection,
    /// the list or the bar's sign-in warning last changed, the app in front.
    @State private var barArming = AgentArming()
    /// The bar's sign-in warning as it was last drawn (its key): a tap is
    /// refused where the warning the selection makes now is another (D268).
    @State private var drawnWarning = ""
    @State private var grouping = false
    /// A group decision's outcome, by workspace: its parts, each an element.
    @State private var outcome: [String: [String]] = [:]
    /// The workspace whose group decision just came back: the list scrolls its outcome line into view (it sits at
    /// the section's top, which a long list — an iPad's card — has scrolled away from where the bar was tapped).
    @State private var outcomeAt: String?
    @State private var outcomeStamp = 0

    /// Every row of the list, in order, and what each decides — the agent's
    /// and the sessions that wait, of every workspace: any of them coming or
    /// going, or a row gaining or losing its Allow, moves what is under the
    /// finger, so a change re-arms every row's buttons.
    private var order: [String] {
        listed.flatMap { w in
            w.agent.needs.map { "\(w.id)/\($0.kind.rawValue):\($0.id):\($0.decides):\(DecideWords.pickSig($0.decideRow(stopped: false)).hashValue)" }
                + sessions(w).map { "\(w.id)/session:\($0.id)" }
                + [stop(w).isEmpty ? "" : "\(w.id)/stopped"]
        }
    }

    /// The workspaces listed, and what waits in `w` beside its agent's requests.
    private var listed: [WorkspaceModel] { approvals.map { [$0] } ?? app.workspaces }
    private func sessions(_ w: WorkspaceModel) -> [TermDirectoryEntry] { approvals == nil ? w.needsYou : w.agent.waitingSessions }

    /// Why nothing can be allowed in `w` now ("" when it can): a row's 409,
    /// else xbind's state (Deny and Reject always work).
    private func stop(_ w: WorkspaceModel) -> String { refused[w.id] ?? DelegationWords.stopRefusal(w.agent.state) }

    // MARK: Several at once (D269)

    /// The rows of `w` as the selection reads them.
    private func decideRows(_ w: WorkspaceModel) -> [DecideRow] { w.agent.needs.map { $0.decideRow(stopped: !stop(w).isEmpty) } }

    /// What each row may be selected for now: none at an accessibility
    /// text size (each row is Review… alone there), nor with fewer than two
    /// rows that decide. (The app's rows show their text whole: a row that
    /// offers its Allow shows all it binds.)
    private func kinds(_ w: WorkspaceModel, _ rows: [DecideRow]) -> [String: String] {
        guard !typeSize.isAccessibilitySize, rows.filter({ !$0.deny.isEmpty }).count > 1 else { return [:] }
        var out: [String: String] = [:]
        for r in rows { let k = DecideWords.pickable(r); if !k.isEmpty { out[r.id] = k } }
        return out
    }

    /// The bar over `w`'s selection (nil: none, or below two).
    private func bar(_ w: WorkspaceModel) -> DecideWords.Bar? {
        guard selection.workspace == w.id else { return nil }
        let rows = decideRows(w)
        return DecideWords.barFor(rows, selected: selection.order, kinds: kinds(w, rows)) { id in DecideWords.carries(rows.first { $0.id == id }) }
    }

    /// The selection's sign-in warning now (its key; "" none).
    private var warningKey: String {
        listed.first { $0.id == selection.workspace }.flatMap { bar($0)?.signin?.key } ?? ""
    }

    /// Selects (or unselects) rows of `w`: each pinned to what its own
    /// Allow sends now — a selection in another workspace is cleared.
    private func select(_ w: WorkspaceModel, _ ids: [String], _ on: Bool) {
        let rows = decideRows(w), k = kinds(w, rows)
        var next = selection.workspace == w.id ? selection : AgentSelection(workspace: w.id)
        for id in ids {
            if on, let r = rows.first(where: { $0.id == id }), let kind = k[id] {
                next.set(id, kind == "allow" ? DecideWords.pickSig(r) : "deny")
            } else {
                next.remove(id)
            }
        }
        selection = next.order.isEmpty ? AgentSelection() : next
        outcome[w.id] = nil
    }

    /// A row that left, lost what it was selected for or now sends
    /// something else drops out of the selection.
    private func prune() {
        guard let w = listed.first(where: { $0.id == selection.workspace }) else { if !selection.order.isEmpty { selection = AgentSelection() }; return }
        let rows = decideRows(w), k = kinds(w, rows)
        var next = selection
        for id in selection.order {
            let r = rows.first { $0.id == id }
            let sig = selection.picks[id] ?? ""
            let keep = r.map { r in k[id] != nil && (sig == "deny" ? k[id] == "deny" : k[id] == "allow" && DecideWords.pickSig(r) == sig) } ?? false
            if !keep { next.remove(id) }
        }
        if next != selection { selection = next.order.isEmpty ? AgentSelection() : next }
    }

    /// The bar's Allow or Deny: each selected row decided exactly as its own
    /// button would — one ordinary decision at a time, in the list's order;
    /// one refused as changed is named with xbind's words and the rest are
    /// decided; once the agent is stopped the remaining allows are not sent.
    private func group(_ w: WorkspaceModel, allow: Bool) {
        guard barArming.armed, !grouping, selection.workspace == w.id else { return }
        let rows = decideRows(w), k = kinds(w, rows)
        let rs = rows.filter { selection.picks[$0.id] != nil }
        guard rs.count >= 2 else { return }
        if allow {
            // every one still offers its Allow and sends what it was selected for, and the warning is the one drawn
            guard rs.allSatisfy({ k[$0.id] == "allow" && DecideWords.pickSig($0) == selection.picks[$0.id] }), warningKey == drawnWarning else {
                prune()
                barArming.arm()
                return
            }
        }
        grouping = true
        outcome[w.id] = nil
        let agent = w.agent
        Task {
            var results: [DecideWords.Result] = []
            var stopped = false
            for r in rs {
                if allow {
                    guard !stopped else { results.append(.init(verb: "allow", title: r.title, ok: false, stopped: true)); continue }
                    guard let body = r.allow else { continue }
                    let out = await agent.approve(id: r.id, body: body, reread: false)
                    if case .stopped(let refusal, _) = out { stopped = true; refused[w.id] = refusal }
                    results.append(Self.result("allow", r.title, out))
                } else {
                    let out: DelegateOutcome
                    if r.kind == "changeset", let set = agent.changesets.first(where: { $0.id == r.id }) {
                        out = await agent.reject(set, reread: false)
                    } else if let req = agent.requests.first(where: { $0.id == r.id }) {
                        out = await agent.deny(req, reread: false)
                    } else {
                        out = .gone("")
                    }
                    results.append(Self.result("deny", r.title, out))
                }
            }
            await agent.afterGroup()
            grouping = false
            selection = AgentSelection() // (decided, or to look at again: nothing stays selected for a second tap)
            outcome[w.id] = DecideWords.outcome(results)
            outcomeAt = w.id
            outcomeStamp += 1
            if results.contains(where: \.ok) { Haptics.settle() }
        }
    }

    /// A notification's row opened here: what a tap on the notification does
    /// — its place, and the row opened (D347): a quiet one is over, any other
    /// stays in the list.
    private func openNotification(_ r: InboxRow, in w: WorkspaceModel) {
        Task { await w.inbox.markOpened(r.id) }
        // the partitions page lands on the card of the row's tile (a deleted one's own data: D352's tile.deleted-mine)
        if case .page(.partitions) = InboxPlace(link: r.link), !r.tile.isEmpty {
            w.openPage(.partitions, fragment: "tile=\(r.tile)", in: scene.nav(for: w))
            dismiss()
            return
        }
        scene.open(link: PushPayload(ws: "", kind: "", title: "", link: r.link).deepLink(appWorkspace: w.id))
        dismiss()
    }

    private static func result(_ verb: String, _ title: String, _ out: DelegateOutcome) -> DecideWords.Result {
        switch out {
        case .done: return .init(verb: verb, title: title, ok: true)
        case .gone(let why): return .init(verb: verb, title: title, ok: false, gone: true, error: why)
        case .changed(_, let why): return .init(verb: verb, title: title, ok: false, changed: true, error: why)
        case .stopped: return .init(verb: verb, title: title, ok: false, stopped: true)
        case .failed(let why), .stepUp(let why, _): return .init(verb: verb, title: title, ok: false, error: why)
        case .unseen: return .init(verb: verb, title: title, ok: false, error: "xbin wants it approved on its sheet")
        }
    }

    var body: some View {
        NavigationStack {
          ScrollViewReader { proxy in
            List {
                // phone notifications that aren't reaching this iPhone, said where the person looks (D394)
                if approvals == nil { PushInboxLines() }
                ForEach(listed) { w in
                    let waiting = sessions(w)
                    let asked = w.agent.needs
                    if !waiting.isEmpty || !asked.isEmpty {
                        Section {
                            // What the person's workspace agent asked (D233):
                            // approvals and proposed admin changes, oldest
                            // first, above the sessions. Every row that
                            // decides has Deny (Reject for a proposal) and
                            // Review…, the app's own sheet; a row that shows
                            // all its approval binds — a follow-up's text
                            // (D253), a call, a new tile, a page, a tool, a
                            // start as preselected (D266) — has its Allow
                            // too, armed like the sheet's. At an
                            // accessibility text size each row is Review…
                            // alone.
                            let stopped = stop(w)
                            if !stopped.isEmpty, asked.contains(where: { !$0.deny.isEmpty }) {
                                Label { Text(verbatim: DelegationWords.stopLine(stopped)).font(.callout) } icon: { Image(systemName: "pause.circle") }
                                    .foregroundStyle(XbinColor.warn)
                                    .accessibilityElement(children: .combine)
                                    .accessibilityIdentifier("inbox-stopped")
                            }
                            // several at once (D269): Select all, a run of one conversation's requests under one header,
                            // a box per row that decides, the outcome of the last group decision
                            let rows = decideRows(w), k = kinds(w, rows)
                            let canAllow = DecideWords.selectAll(rows, kinds: k)
                            let runs = DecideWords.groupsOf(rows) { id in asked.first { $0.id == id }?.conversation ?? "" }
                            if let parts = outcome[w.id], !parts.isEmpty {
                                VStack(alignment: .leading, spacing: 2) {
                                    ForEach(Array(parts.enumerated()), id: \.offset) { _, p in Text(verbatim: p).font(.callout) }
                                }
                                .accessibilityElement(children: .combine)
                                .accessibilityIdentifier("inbox-group-done")
                                .id("outcome:\(w.id)")
                            }
                            if canAllow.count > 1 {
                                Button(DecideWords.Group.selectAll(canAllow.count)) { select(w, canAllow.map(\.id), true) }
                                    .disabled(grouping)
                                    .accessibilityIdentifier("inbox-select-all")
                            }
                            ForEach(asked) { n in
                                if let run = runs.first(where: { $0.ids.first == n.id }), !k.isEmpty {
                                    let these = DecideWords.selectThese(run, rows, kinds: k)
                                    HStack {
                                        Text(verbatim: DecideWords.Group.from(run.count)).font(.caption).foregroundStyle(XbinColor.muted)
                                        Spacer(minLength: 4)
                                        if these.count > 1 {
                                            Button(DecideWords.Group.selectThese) { select(w, these.map(\.id), true) }
                                                .buttonStyle(.borderless).font(.caption).disabled(grouping)
                                                .accessibilityIdentifier("inbox-select-these:\(run.ids.first ?? "")")
                                        }
                                    }
                                    .accessibilityElement(children: .contain)
                                    .accessibilityIdentifier("inbox-group:\(run.ids.first ?? "")")
                                }
                                if !typeSize.isAccessibilitySize, n.kind != .retry, !n.deny.isEmpty || n.decides != "" {
                                    let on = selection.workspace == w.id && selection.picks[n.id] != nil
                                    AgentInlineRow(workspace: w, need: n, stopped: stopped, armed: rowArming.armed,
                                                   rearm: { rowArming.arm() }, onStopped: { refused[w.id] = $0 },
                                                   pick: k.isEmpty || n.deny.isEmpty ? nil : AgentRowPick(on: on, enabled: k[n.id] != nil && !grouping) { select(w, [n.id], !on) }) {
                                        scene.select(w.id)
                                        scene.review(n.review, afterInbox: true)
                                    }
                                } else {
                                    Button {
                                        scene.select(w.id)
                                        scene.review(n.review, afterInbox: true)
                                    } label: {
                                        // (at accessibility sizes Review… goes under the words: neither is squeezed)
                                        let row = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 6))
                                                                               : AnyLayout(HStackLayout(spacing: 8))
                                        row {
                                            VStack(alignment: .leading, spacing: 2) {
                                                Text(verbatim: n.title).foregroundStyle(XbinColor.text).multilineTextAlignment(.leading)
                                                // (each fact an element of its own)
                                                ForEach(Array(n.parts.enumerated()), id: \.offset) { _, p in
                                                    Text(verbatim: p).font(.caption.monospacedDigit()).foregroundStyle(XbinColor.muted).multilineTextAlignment(.leading)
                                                }
                                                if w.agent.heldHere.contains(n.id) { // (D381: said, never held here)
                                                    Text(verbatim: AgentBridge.holdRow).font(.caption).foregroundStyle(XbinColor.muted).multilineTextAlignment(.leading)
                                                }
                                            }
                                            .frame(maxWidth: .infinity, alignment: .leading)
                                            Text(verbatim: n.kind == .retry ? DelegationWords.tryAgain : "Review…").font(.callout.weight(.semibold)).foregroundStyle(XbinColor.accentText)
                                        }
                                    }
                                    .accessibilityIdentifier("inbox-\(n.kind.rawValue):\(n.id)")
                                }
                            }
                            ForEach(waiting) { s in
                                if s.waitsForSignin {
                                    // a tile agent the person's agent started, signed out (D267): only they can sign it in;
                                    // its brief goes in once they did — its screen says how
                                    AgentSigninRow(row: StartWords.signinRow(id: s.id, tile: s.cwd, more: s.on.others.count, provider: s.provider)) {
                                        scene.select(w.id)
                                        w.open(.agent(cwd: s.cwd, session: s.id), in: scene.nav(for: w))
                                        dismiss()
                                    }
                                } else {
                                    Button {
                                        scene.select(w.id)
                                        w.open(.agent(cwd: s.cwd, session: s.id), in: scene.nav(for: w))
                                        dismiss()
                                    } label: {
                                        VStack(alignment: .leading, spacing: 2) {
                                            Text(verbatim: s.title)
                                            FactsRow([s.on.several ? w.name(of: s.on) : TileInfo.humanize(s.cwd), s.waitingFor, s.startedByAgent ? "started by your agent" : ""])
                                                .font(.caption).foregroundStyle(.secondary)
                                        }
                                    }
                                    .contextMenu {
                                        if multipleWindows {
                                            Button("Open in New Window", systemImage: "macwindow.badge.plus") {
                                                dismiss()
                                                openWindow(value: WindowTarget(workspace: w.id, surface: .agent(cwd: s.cwd, session: s.id)))
                                            }
                                        }
                                    }
                                }
                            }
                        } header: {
                            if approvals == nil {
                                HStack { BrandIcon(workspace: w, size: 18); Text(verbatim: w.title) }
                            } else {
                                Text("Pending \(w.agent.count)")
                            }
                        }
                    }
                }
                if let w = approvals {
                    if w.agent.count == 0 {
                        Section("Pending") { Text("Nothing").foregroundStyle(XbinColor.muted).accessibilityIdentifier("approvals-none-pending") }
                    }
                    AgentStandingSection(workspace: w)
                } else {
                    if app.needsYouCount == 0 && !app.workspaces.contains(where: { $0.inbox.enabled }) {
                        ContentUnavailableView("Nothing needs you", systemImage: "checkmark.circle")
                    }
                    // the notification inbox (D347): each workspace's that has one, under what needs you
                    ForEach(app.workspaces.filter { $0.inbox.enabled }) { w in
                        InboxNotificationsSection(workspace: w, named: app.workspaces.count > 1) { r in openNotification(r, in: w) }
                    }
                }
            }
            // the bar over a selection (D269): sticky at the list's foot while something is selected
            .safeAreaInset(edge: .bottom) {
                if let w = listed.first(where: { $0.id == selection.workspace }), let b = bar(w) {
                    AgentSelectionBar(bar: b, names: { w.agent.signInName($0) }, armed: barArming.armed, working: grouping,
                                      clear: { selection = AgentSelection() },
                                      deny: { group(w, allow: false) }, allow: { group(w, allow: true) })
                }
            }
            .refreshable {
                refused = [:]
                for w in listed { await w.refreshSessions(); await w.agent.refresh(); await InboxNotifications.shared.sweep(w) }
            }
            .environment(\.defaultMinListRowHeight, 28) // (a part's heading stands over its rows)
            .concreteBackground()
            .navigationTitle(approvals == nil ? "Needs you" : "Approvals")
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
            .task {
                for w in listed {
                    await w.refreshSessions()
                    if approvals != nil { await w.agent.readApprovals() }
                    // which saved sign-in a follow-up's session carries, and which one a start's Start accepts (D268), by
                    // the person's own name for it
                    await w.agent.readSignInNames(for: w.agent.needs.map(\.signInId) + w.agent.needs.map { $0.allow?.signin?.id ?? "" })
                    await InboxNotifications.shared.sweep(w)
                    await PushHealth.shared.refresh(w) // the phone notifications' line above (D394)
                }
            }
            .onAppear { rowArming.arm(settle: 0.4); barArming.arm(settle: 0.4) }
            .onChange(of: order) { _, _ in
                rowArming.arm()
                prune()
                barArming.arm() // (the bar's buttons wait again too: D269)
            }
            .onChange(of: selection) { _, _ in barArming.arm() }
            // the bar's warning came, went, or says another count or sign-in: what Allow selected accepts changed (D268)
            .onChange(of: warningKey) { _, key in
                drawnWarning = key
                barArming.arm()
            }
            .onChange(of: phase) { _, p in
                if p == .active { rowArming.arm(); barArming.arm() } else { rowArming.disarm(); barArming.disarm() }
            }
            // a refusal a row was answered with holds until the state says the agent may act again
            .onChange(of: listed.map { DelegationWords.stopRefusal($0.agent.state) }) { _, _ in
                refused = refused.filter { id, _ in listed.first { $0.id == id }.map { !DelegationWords.stopRefusal($0.agent.state).isEmpty } ?? false }
            }
            // a group decision's outcome, said where the person looks: its line scrolled into view
            .onChange(of: outcomeStamp) { _, _ in
                guard let id = outcomeAt else { return }
                withAnimation { proxy.scrollTo("outcome:\(id)", anchor: .top) }
            }
          }
        }
    }
}

/// What is selected in Needs you (D269): one workspace's rows, in the order
/// they were selected, each pinned to what it was selected for — its own
/// Allow's body and text (``DecideWords/pickSig``), or "deny".
struct AgentSelection: Equatable {
    var workspace = ""
    private(set) var order: [String] = []
    private(set) var picks: [String: String] = [:]

    mutating func set(_ id: String, _ sig: String) {
        if picks[id] == nil { order.append(id) }
        picks[id] = sig
    }

    mutating func remove(_ id: String) {
        picks[id] = nil
        order.removeAll { $0 == id }
    }
}

/// A row's select box: whether it is selected, whether it may be now, and
/// the tap.
struct AgentRowPick {
    let on: Bool
    let enabled: Bool
    let toggle: () -> Void
}

/// A session the person's workspace agent started that waits for their
/// sign-in (D267), as its row: what it is, that their agent started it,
/// each fact an element of its own, and Sign in…, which opens the session's
/// own screen (its card there offers the person's saved sign-in).
struct AgentSigninRow: View {
    let row: BatchRow
    let open: () -> Void
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        Button(action: open) {
            let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 6)) : AnyLayout(HStackLayout(spacing: 8))
            layout {
                VStack(alignment: .leading, spacing: 4) {
                    Label { Text(verbatim: row.title).foregroundStyle(XbinColor.text).multilineTextAlignment(.leading) }
                        icon: { Image(systemName: "person.badge.key").foregroundStyle(XbinColor.warn) }
                    AgentChips(chips: row.chips)
                    ForEach(Array(row.parts.enumerated()), id: \.offset) { _, p in
                        Text(verbatim: p).font(.caption).foregroundStyle(XbinColor.muted).multilineTextAlignment(.leading)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                Text(verbatim: row.action).font(.callout.weight(.semibold)).foregroundStyle(XbinColor.accentText)
            }
        }
        .accessibilityIdentifier("inbox-signin:\(row.id)")
    }
}

/// A row of Needs you that decides (D251 B2, D253, D266): what it is, its
/// facts as chips, the line the approval binds drawn whole, its parts, ALL
/// of its text — a row is offered Allow only where it shows all of it
/// (StartWords.appInPlace, RowWords.appRowAllow) — when it was asked, and
/// Deny (Reject for a proposal), Review… and Allow, in that order. Allow
/// sends what the sheet would as it first shows, with the whole text's
/// length (xbind allows only all of it); what the row showed changed since:
/// the list is read again and xbind's words are on the row. While the agent
/// is stopped no row offers Allow; Deny stays.
struct AgentInlineRow: View {
    let workspace: WorkspaceModel
    let need: AgentNeed
    /// Why nothing can be allowed now ("" when it can).
    let stopped: String
    let armed: Bool
    /// What the row shows changed: the list's buttons wait again.
    let rearm: () -> Void
    /// A 409 {refusal}: the agent stopped meanwhile.
    let onStopped: (String) -> Void
    /// Its select box (D269): nil where the list offers none.
    var pick: AgentRowPick?
    let review: () -> Void
    @State private var working = false
    @State private var problem = ""
    /// "Ask for changes…" (D269): nil closed, else the words so far.
    @State private var note: String?

    /// The row may deny with words (D269): a request of a kind the app
    /// decides, or a proposal of the person's own (another person's request
    /// to an admin takes none) — where this xbind takes them.
    private var asks: Bool {
        guard workspace.agent.takesNote else { return false }
        if need.kind == .request { return need.deny == "Deny" }
        return need.kind == .changeset && need.deny == "Reject" && workspace.agent.changesets.first { $0.id == need.id }?.from.isEmpty == true
    }

    /// What the row allows, if anything (nil: Deny and Review… only).
    private var allowWords: (label: String, spoken: String)? {
        guard stopped.isEmpty else { return nil }
        if need.inline != nil { return ("Send", "Send: \(need.title)") }
        if let a = need.allow { return (a.label, "\(a.spoken): \(need.title)") }
        return nil
    }

    var body: some View {
        HStack(alignment: .top, spacing: 6) {
            if let pick { AgentSelectBox(on: pick.on, enabled: pick.enabled, title: need.title, id: need.id, toggle: pick.toggle) }
            content
        }
    }

    @ViewBuilder private var content: some View {
        let agent = workspace.agent
        VStack(alignment: .leading, spacing: 6) {
            // a plan that deletes or disables a tile (D353): the row says what is asked, in the danger tone
            if !need.danger.isEmpty {
                AgentTag(text: need.danger.uppercased(), symbol: "exclamationmark.triangle.fill", tone: "danger").accessibilityIdentifier("inbox-danger:\(need.id)")
            }
            Text(verbatim: need.title).font(.body.weight(.semibold)).foregroundStyle(XbinColor.text)
                .accessibilityIdentifier("inbox-title:\(need.id)")
            if !need.chips.isEmpty {
                AgentChips(chips: need.chips, signInName: agent.signInName(need.signInId), signInRefused: agent.signInRefused(need.signInId))
                    .accessibilityIdentifier("inbox-chips:\(need.id)")
            }
            if let a = need.allow { allowed(a) }
            if let inline = need.inline { text(inline.text, label: "", byXbin: inline.byXbin, empty: "", standing: inline.standing) }
            // when it was asked and expires, and that it replaces an earlier request: each its own element
            AgentChipFlow(spacing: 12, wraps: true) {
                ForEach(Array(need.parts.enumerated()), id: \.offset) { _, p in
                    // (one may be what the agent calls a start: its words, nothing hidden in them)
                    Text(AgentReveal.attributed(p, font: .caption.monospacedDigit())).foregroundStyle(XbinColor.muted)
                }
            }
            // filed in the conversation on screen while its turn still runs (D381): the agent may still change it — said
            // here; the row's buttons stay live (the way out: the view's word holds only the dock)
            if agent.heldHere.contains(need.id) {
                Text(verbatim: AgentBridge.holdRow).font(.caption).foregroundStyle(XbinColor.muted)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("inbox-held:\(need.id)")
            }
            if !problem.isEmpty {
                Label { Text(verbatim: problem) } icon: { Image(systemName: "exclamationmark.octagon") }
                    .font(.callout).foregroundStyle(XbinColor.danger)
                    .accessibilityIdentifier("inbox-problem:\(need.id)")
            }
            HStack(spacing: 8) {
                if !need.deny.isEmpty {
                    Button { deny() } label: { Text(verbatim: need.deny).frame(minWidth: 64, minHeight: 36) }
                        .xbinSecondary() // (a styled button: its own target in a list row)
                        .disabled(!armed || working)
                        .accessibilityHint(armed ? Text(verbatim: "") : Text("Available in a moment"))
                        .accessibilityIdentifier("inbox-deny:\(need.id)")
                }
                Button("Review…", action: review)
                    .buttonStyle(.borderless)
                    .frame(minHeight: 44)
                    .accessibilityIdentifier("inbox-\(need.kind.rawValue):\(need.id)")
                Spacer(minLength: 4)
                if let w = allowWords {
                    Button { allow() } label: { Text(verbatim: w.label).frame(minWidth: 64, minHeight: 36) }
                        .xbinPrimary()
                        .disabled(!armed || working)
                        .accessibilityLabel(Text(verbatim: w.spoken))
                        .accessibilityHint(armed ? Text(verbatim: "") : Text("Available in a moment"))
                        .accessibilityIdentifier(need.inline != nil ? "inbox-send:\(need.id)" : "inbox-allow:\(need.id)")
                }
            }
            // "Ask for changes…" (D269): on the row, a line of its own under its buttons (a phone's row has no room for a
            // fourth beside them); its field opens here, and its button is armed like the row's Deny
            if asks {
                AgentAskChanges(open: note != nil, id: "inbox-\(need.id)", disabled: working) { note = note == nil ? "" : nil }
                if note != nil {
                    AgentNoteBox(text: Binding(get: { note ?? "" }, set: { note = $0 }), label: need.kind == .changeset ? DecideWords.Note.reject : DecideWords.Note.deny,
                                 armed: armed, working: working, id: "inbox-\(need.id)") { words in deny(note: words) }
                }
            }
        }
        .padding(.vertical, 4)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("inbox-inline:\(need.id)")
    }

    /// What a request's own row shows beyond its chips (D266): the line the
    /// approval binds, drawn whole; its facts; its text.
    @ViewBuilder private func allowed(_ a: RowAllow) -> some View {
        // the sign-in its Start accepts (D268): the sheet's warning, on the row — Start uses it; starting it without is the
        // sheet's (Review…)
        if let si = a.signin {
            AgentSignInWarning(words: StartWords.offerWords(name: si.name, without: ""), name: workspace.agent.signInName(si.id),
                               refused: workspace.agent.signInRefused(si.id), id: "inbox-\(need.id)")
        }
        if !a.line.isEmpty {
            Text(AgentReveal.attributed(a.line, font: XbinFont.code)).textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("inbox-line:\(need.id)")
        }
        ForEach(Array(a.parts.enumerated()), id: \.offset) { _, p in
            Text(AgentReveal.attributed(p, font: .caption)).foregroundStyle(XbinColor.muted)
                .fixedSize(horizontal: false, vertical: true)
        }
        text(a.text, label: a.textLabel, byXbin: a.byXbin, empty: a.empty, standing: a.standing)
    }

    /// All of the text, the goal first: xbin's own brief's standing opening
    /// paragraph after it (the web's row, rowText). Empty: what the row says
    /// in its place.
    /// Under it, xbin's standing lines where xbind marked them at a brief's
    /// end (D270): one element, closed — not measured, not the row's text.
    @ViewBuilder private func text(_ text: String, label: String, byXbin: Bool, empty: String, standing: String = "") -> some View {
        if text.isEmpty {
            if !empty.isEmpty {
                Text(verbatim: "\(label): \(empty)").font(.caption).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("inbox-empty:\(need.id)")
            }
        } else {
            let t = StartWords.rowText(text, all: true, byXbin: byXbin)
            if !label.isEmpty { Text(verbatim: label).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted) }
            Text(AgentReveal.attributed(t.lead, font: XbinFont.code)).textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .padding(8).frame(maxWidth: .infinity, alignment: .leading)
                .background(XbinColor.surface2, in: .xbinPlate)
                .accessibilityLabel(Text(verbatim: "\(label.isEmpty ? StartWords.Sheet.messageRow : label): \(DelegationWords.revealed(t.lead))"))
                .accessibilityIdentifier("inbox-text:\(need.id)")
            if !t.opening.isEmpty {
                Text(verbatim: StartWords.Sheet.opensWith + t.opening).font(.caption).foregroundStyle(XbinColor.muted)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("inbox-opening:\(need.id)")
            }
            AgentStandingLines(standing: standing, id: "inbox-\(need.id)")
        }
    }

    private func allow() {
        guard armed, !working, stopped.isEmpty else { return }
        // all of the text is on the row (it is offered only where it fits whole): its whole length (D252, D266) — the
        // sheet's body as it first shows; a start's sign-in its warning named (D268)
        guard let body = need.allowBody else { return }
        working = true
        problem = ""
        Task {
            let out = await workspace.agent.approve(id: need.id, body: body)
            working = false
            switch out {
            case .done: Haptics.settle()
            case .gone: break // decided elsewhere, withdrawn or expired: the list reads it so
            case .changed(_, let why):
                // what the row showed changed since: nothing was decided — the list was read again; xbind's words here,
                // and every row waits again before it decides anything
                problem = why
                rearm()
            case .stopped(let refusal, _):
                // the agent stopped meanwhile: no row offers Allow, the list says why (the chrome's words, not the 409's)
                onStopped(refusal)
            case .failed(let why), .stepUp(let why, _): problem = why
            case .unseen: review()
            }
        }
    }

    /// Deny (Reject) — with `note`, the person's words for their agent (D269).
    private func deny(note words: String = "") {
        guard armed, !working else { return }
        working = true
        problem = ""
        Task {
            let out: DelegateOutcome
            if need.kind == .changeset {
                guard let set = workspace.agent.changesets.first(where: { $0.id == need.id }) else { working = false; return }
                out = await workspace.agent.reject(set, note: words)
            } else {
                guard let r = workspace.agent.requests.first(where: { $0.id == need.id }) else { working = false; return }
                out = await workspace.agent.deny(r, note: words)
            }
            working = false
            if case .failed(let why) = out { problem = why }
        }
    }
}

/// Settings: this window's workspace (account, devices and adding one,
/// push, native views, sign out, remove) and the app (lock, native views,
/// haptics, Handoff, Live Activities, predictive echo, the terminal
/// keyboard, the push relay), and About (the version, the open-source
/// licences: Licences.swift).
struct SettingsView: View {
    @Environment(AppModel.self) private var app
    @Environment(SceneModel.self) private var scene
    @Environment(\.dismiss) private var dismiss
    @State private var devices: [DeviceInfo] = []
    /// `{count, limit}` of the devices list (D204), when the workspace has one.
    @State private var deviceLimit: (count: Int, limit: Int)?
    @State private var confirmRemove = false
    @State private var addingDevice = false
    @State private var appLock = AppSettings.appLock
    @State private var predict = AppSettings.predictMode
    @State private var relay = AppSettings.pushRelay
    @State private var nativeViews = !AppSettings.nativeViewsOff
    @State private var preload = PreloadSetting.current
    @State private var haptics = AppSettings.haptics
    @State private var handoff = AppSettings.handoff
    @State private var liveActivities = LiveActivities.enabled
    /// Settings' own pages (Coding agents, Sign-ins: D340), by value.
    @State private var router = SettingsRouter()
    /// The workspace's coding agents, for those pages (read once they open).
    @State private var agents: CodingAgentsModel?

    var body: some View {
        NavigationStack(path: $router.path) {
            Form {
                if let w = scene.selected {
                    Section {
                        LabeledContent("Signed in as") { Text(verbatim: w.userLabel) }
                        LabeledContent("Server") { Text(verbatim: w.origin.origin).font(.callout.monospaced()) }
                        // How requests travel: the app tunnel, or the address (D204).
                        NavigationLink {
                            ConnectionView(workspace: w)
                        } label: {
                            LabeledContent("Connection") { Text(verbatim: w.connectionSummary) }
                        }
                        .accessibilityIdentifier("settings-connection")
                        LabeledContent("Sign-in") { Text(w.canResign ? "This device (Face ID)" : "Token (not renewed)") }
                        // xbind's partitions page (I13, D181): only where the
                        // workspace serves it and you see a partitioned tile.
                        if w.showsPartitionsEntry {
                            Button {
                                dismiss()
                                w.openPage(.partitions, in: scene.nav(for: w))
                            } label: {
                                Label {
                                    Text(verbatim: XbindPage.partitions.title)
                                } icon: {
                                    PartitionMark(size: 14)
                                }
                            }
                            .accessibilityHint("Your own data in each partitioned tile, the consents and personal binds you gave, sign-ins waiting for you and the switches you decide")
                        }
                        // deleted tiles held until their wipe (D351, D352): an admin's, and a tile manager's own
                        if TileManage.seesDeleted(w.whoami) {
                            NavigationLink { TilesDeletedView(workspace: w) } label: { Label(TileDeleteSay.screenTitle, systemImage: "trash") }
                                .accessibilityIdentifier("settings-deleted-tiles")
                        }
                    } header: { Text(verbatim: w.title) }

                    // the person's own coding agents and their saved sign-ins (D340)
                    Section {
                        NavigationLink(value: SettingsPage.codingAgents) {
                            Label(CodingAgents.Words.title, systemImage: "cpu")
                        }
                        .accessibilityIdentifier("settings-coding-agents")
                        NavigationLink(value: SettingsPage.signIns(nil)) {
                            HStack {
                                Label(CodingAgents.Words.signinsTitle, systemImage: "person.badge.key")
                                Spacer(minLength: 8)
                                let n = (agents?.signins?.all ?? []).filter { SignInWords.needsYou($0) }.count
                                if n > 0 {
                                    Text(verbatim: "\(n)").font(.caption.weight(.bold)).monospacedDigit()
                                        .padding(.horizontal, 6).padding(.vertical, 2)
                                        .liveMark(.needs)
                                        .accessibilityLabel(Text(verbatim: "\(n) need you"))
                                }
                            }
                        }
                        .accessibilityIdentifier("settings-signins")
                    } footer: {
                        Text("The one a new session starts with, the ones you are offered, and your saved sign-ins.")
                    }

                    Section {
                        ForEach(devices) { d in
                            HStack {
                                VStack(alignment: .leading) {
                                    Text(verbatim: d.name + (d.current ? " (this device)" : ""))
                                    FactsRow([d.platform, d.tunnel ? "tunnel" : "",
                                              "last used \(d.lastUsed.map { $0.formatted(.relative(presentation: .named)) } ?? "never")"])
                                        .font(.caption).foregroundStyle(.secondary)
                                }
                            }
                            .swipeActions {
                                if !d.current {
                                    Button("Remove", role: .destructive) {
                                        Task {
                                            _ = try? await w.auth.send(APIRequest("DELETE", "\(AppAuthRoute.devices)/\(URLComponent.encode(d.id))"))
                                            await loadDevices(w)
                                        }
                                    }
                                }
                            }
                        }
                        Button("Add another device…", systemImage: "qrcode") { addingDevice = true }
                    } header: { Text("Devices") } footer: {
                        if let l = deviceLimit {
                            Text(verbatim: "\(l.count) of \(l.limit) devices this workspace allows you. "
                                + "Shows a QR code the new device scans; it gets its own key and signs in with Face ID.")
                        } else {
                            Text("Shows a QR code the new device scans; it gets its own key and signs in with Face ID.")
                        }
                    }

                    if let gate = NativeRuntimeGate.workspace(nativeRuntime: w.whoami?.nativeRuntime, loaded: w.whoami != nil) {
                        Section {
                            Label { Text(verbatim: gate.explanation) } icon: { Image(systemName: "globe") }
                                .font(.footnote).foregroundStyle(.secondary)
                        } header: { Text("Native views") }
                    }

                    Section {
                        // the status line, the test with each phone's answer, Diagnostics (D394)
                        PushSettingsRows(workspace: w, devices: devices)
                        // the workspace agent on this phone (D241): its notifications, card and lock-screen actions
                        if w.agent.chip.shown {
                            NavigationLink { AgentNotifySettingsView(workspace: w) } label: {
                                Label { Text("Workspace agent") } icon: { AgentGlyph(size: 16).foregroundStyle(XbinColor.partAgent) }
                            }
                            .accessibilityIdentifier("settings-agent-notifications")
                        }
                        // the notification inbox's sources and their caps, shared with the web — a muted tile's way back (D347)
                        if w.inbox.enabled {
                            NavigationLink { InboxPrefsView(workspace: w) } label: {
                                Label("Sources and quiet hours", systemImage: "slider.horizontal.3")
                            }
                            .accessibilityIdentifier("settings-inbox-sources")
                        }
                    } header: { Text("Notifications") } footer: {
                        Text(PushManager.shared.relay == nil
                             ? "No push relay is configured for this build (set one below)."
                             : "Agent permissions, questions and finished turns, tiles that notify you, and the workspace's notices about your partitions and your account.")
                    }

                    Section {
                        Button("Sign out") { Task { w.clearDeviceCache(); await w.auth.signOut(); await w.refresh(.front) } }
                        Button("Remove this workspace…", role: .destructive) { confirmRemove = true }
                    }
                }

                Section("App") {
                    Toggle("Require Face ID to open", isOn: $appLock)
                        .onChange(of: appLock) { _, v in AppSettings.appLock = v }
                    Toggle("Native views", isOn: $nativeViews)
                        .onChange(of: nativeViews) { _, v in
                            AppSettings.nativeViewsOff = !v
                            app.runtimeSwitchChanged()
                        }
                    if let gate = app.runtimeGate, gate != .user {
                        Text(verbatim: gate.explanation).font(.footnote).foregroundStyle(.secondary)
                    }
                    // D348: the code of the tiles on the screen shown, fetched before they are opened
                    Picker("Preload code", selection: $preload) {
                        ForEach(PreloadSetting.allCases) { Text(verbatim: $0.title).tag($0) }
                    }
                    .onChange(of: preload) { _, v in PreloadSetting.current = v }
                    .accessibilityIdentifier("settings-preload")
                    Toggle("Haptics", isOn: $haptics)
                        .onChange(of: haptics) { _, v in AppSettings.haptics = v }
                    Toggle("Handoff", isOn: $handoff)
                        .onChange(of: handoff) { _, v in AppSettings.handoff = v }
                    Toggle("Live Activities", isOn: $liveActivities)
                        .onChange(of: liveActivities) { _, v in LiveActivities.enabled = v }
                    Picker("Predictive echo", selection: $predict) {
                        Text("Auto").tag("auto"); Text("On").tag("on"); Text("Off").tag("off")
                    }
                    .onChange(of: predict) { _, v in AppSettings.predictMode = v }
                    NavigationLink {
                        TerminalKeyboardSettingsView()
                    } label: {
                        Label("Terminal keyboard", systemImage: "keyboard")
                    }
                    TextField("Push relay URL", text: $relay)
                        .keyboardType(.URL).textInputAutocapitalization(.never).autocorrectionDisabled()
                        .onSubmit {
                            AppSettings.pushRelay = relay
                            Task { await PushManager.shared.start(); await PushManager.shared.maintainAll() }
                        }
                }

                Section("About") {
                    LabeledContent("Version") { Text(verbatim: AppInfo.version) }
                    NavigationLink {
                        LicencesView()
                    } label: {
                        Label("Open-source licences", systemImage: "doc.text")
                    }
                }
            }
            .keyboardHideButton()
            .concreteBackground()
            .navigationTitle("Settings")
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
            .navigationDestination(for: SettingsPage.self) { page in
                if let m = agentsModel { SettingsPageView(page: page, model: m) }
            }
            .task {
                // (the pages' model first: a page asked for — a launcher's line — opens on it at once)
                if let w = scene.selected, agentsModel == nil { agents = CodingAgentsModel(workspace: w) }
                if let p = scene.settingsPage {
                    scene.settingsPage = nil
                    router.path = [p]
                }
                if let w = scene.selected {
                    let m = agents
                    async let d: Void = loadDevices(w)
                    async let p: Void = w.probePartitionsPage()
                    await m?.load()
                    _ = await (d, p)
                }
            }
            .sheet(isPresented: $addingDevice, onDismiss: { if let w = scene.selected { Task { await loadDevices(w) } } }) {
                if let w = scene.selected { AddDeviceView(workspace: w) }
            }
            .confirmationDialog("Remove \(scene.selected?.title ?? "")?", isPresented: $confirmRemove, titleVisibility: .visible) {
                Button("Remove and revoke this device", role: .destructive) {
                    if let w = scene.selected { Task { await app.remove(w.id, removeDevice: true); dismiss() } }
                }
                Button("Remove from this app only") {
                    if let w = scene.selected { Task { await app.remove(w.id, removeDevice: false); dismiss() } }
                }
            } message: {
                Text("Its key, session and web data are deleted from this device.")
            }
        }
        .environment(router)
    }

    /// The coding agents' model of the workspace this window shows (a new
    /// one when the window shows another).
    private var agentsModel: CodingAgentsModel? {
        guard let w = scene.selected else { return nil }
        return agents?.workspace === w ? agents : nil
    }

    private func loadDevices(_ w: WorkspaceModel) async {
        guard let j = try? await w.auth.json(APIRequest("GET", AppAuthRoute.devices)) else { return }
        devices = DeviceInfo.list(json: j)
        deviceLimit = DeviceInfo.limit(json: j)
    }
}

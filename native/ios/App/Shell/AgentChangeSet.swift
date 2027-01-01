import SwiftUI
import XbinCore
import XbinRenderer

// An admin batch (D233; docs/protocol/delegation.md §Change sets): what an
// admin's agent proposed, reviewed in the app's own full-height sheet. An
// agent never calls the admin API — it proposes, the person ticks, xbind
// applies what they ticked, as them.
//
// Every line, its before and after, its effects, its warnings and notes are
// xbind's, written from the change itself; the agent's title and reasons
// are quoted as the agent's. Each line is drawn as elements, a fact once
// (D471; AgentPlanPicture.swift), xbind's whole sentences behind the card's
// info button; before and after stand under it only where the picture
// doesn't say them — before above after (a phone is narrow), in fixed
// places, never told apart by colour alone. A plan of three lines or more
// has its contents at the top, a row for each tile. An item with a warning
// starts unticked (a note leaves it ticked, D294); one xbind would refuse is
// shown with the reason and can't be ticked. Applying asks Face ID here, and
// still shows xbind's own recent-sign-in step when the server asks for it.
//
// A PLAN (set.plan; §Plans) is reviewed in the same sheet, by the rules the
// web's dialog follows (XbinCore PlanWords, held to agent-plan-words.js by
// vectors): its lines may create a tile or start a tile agent — drawn with
// the coding agent, the mode and the brief "sent exactly like this", as the
// start's own sheet draws them; a line says which lines it needs and which
// need it, and unticking it unticks those; a line that takes an admin's
// rights is marked — an admin who has not let their agent propose such
// changes is offered the switch here (it widens: armed), anyone else reads
// "needs an admin" and can ask one; an admin reviews such a request as
// coming from that person. A line of a kind this app doesn't know is shown
// and can't be ticked (the web's review of a newer xbind knows it). A start
// line that names the person's saved sign-in (D268) carries the start's red
// warning and no tick of its own: it starts ticked, and Apply — the footer
// beside it saying how many of the ticked lines run on the sign-in —
// accepts it for each; a quiet "Start without my sign-in" on the line opts
// that one out, and Apply waits again whenever that count moves. A line that
// asks for the tile's trust starts unticked and, from here, runs without the
// sign-in (the trust line is the web's review's). "Ask for changes…" (D269)
// rejects the person's own proposal with words for their agent.
//
// A plan that disables or deletes a tile (D353; AgentDangerSheet.swift)
// wears the danger frame — a red border, hazard bands top and bottom — under
// a plain headline: such a line is never ticked by anything; it is chosen by
// its own confirmation (the path typed, or a toggle naming the tile), and its
// red button on the line applies it with the other ticked lines, after Face
// ID and xbind's step-up. Decline holds the bar's primary place; the quiet
// Apply beside it applies the other lines and never this one. A line whose
// facts moved since it was proposed is shown anew, to confirm again.

struct AgentChangeSetSheet: View {
    let workspace: WorkspaceModel
    let id: String

    @Environment(SceneModel.self) private var scene
    @Environment(\.scenePhase) private var phase
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var set: AdminChangeSet?
    @State private var loaded = false
    @State private var ticks: Set<Int> = []
    @State private var arming = AgentArming()
    @State private var working = false
    @State private var problem: String?
    /// xbind asked for a recent sign-in: "password" | "signin".
    @State private var stepUp: String?
    @State private var password = ""
    @State private var wrongPassword = false
    /// A 409's refusal: the agent stopped while the review was open.
    @State private var refusal = ""
    /// The start lines' sign-in answers (D268): started without it.
    @State private var lines: [Int: PlanWords.LineSignin] = [:]
    /// "Ask for changes…" (D269): nil closed, else the words so far.
    @State private var note: String?

    /// The tiles of start lines on several that have been on screen (SeveralWords.planKey).
    @State private var seenTiles: Set<String> = []

    /// The lines whose Details are open, and the one the contents (or a line
    /// that needs it) just showed: edged for a moment, and where VoiceOver goes.
    @State private var details: Set<Int> = []
    @State private var shown: Int?
    @AccessibilityFocusState private var spokenLine: Int?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// A line's first row: the tick and the number stand on the picture's.
    @ScaledMetric(relativeTo: .subheadline) private var row: CGFloat = 26

    /// Briefs shown whole (a start line's "Show all").
    @State private var wholeBriefs: Set<Int> = []
    /// A line that disables or deletes a tile (D353): what its person typed
    /// or toggled, by line; its red button armed a moment after it is
    /// confirmed; what it does changed since it was proposed (xbind's 409);
    /// the red button made the apply under way (its step-up keeps it).
    @State private var given: [Int: String] = [:]
    @State private var goArming = AgentArming()
    @State private var stale = false
    @State private var dangerApply = false

    /// The results close themselves: every chosen line of the plan was
    /// applied and nothing is left to do here (PlanWords.closesItself).
    @State private var closing = false
    @State private var closeTask: Task<Void, Never>?

    /// Why nothing can be applied now ("" when it can): xbind's 409, else the
    /// state — the asker's agent's, for a request from someone else, which
    /// only xbind knows.
    private var stop: String {
        if !refusal.isEmpty { return refusal }
        return set?.from.isEmpty == false ? "" : DelegationWords.stopRefusal(workspace.agent.state)
    }

    private func asked(_ s: AdminChangeSet) -> Bool { !s.from.isEmpty }
    private var order: [Int] { ticks.sorted() }
    /// A ticked line starts an agent on tiles not all of which were on screen.
    private func unseen(_ s: AdminChangeSet) -> Bool { SeveralWords.planKeys(s, order).contains { !seenTiles.contains($0) } }

    /// The lines' sign-in answers as Apply sends them: a line that asks for
    /// its tile's trust runs without the sign-in from here — this app draws
    /// no trust line (the web's review's).
    private func signinLines(_ s: AdminChangeSet) -> [Int: PlanWords.LineSignin] {
        var out = lines
        for it in s.items where PlanWords.namesSignin(it) && PlanWords.asksTrust(it) { out[it.n, default: .init()].without = true }
        return out
    }

    /// How many of the ticked lines run on the person's sign-in once
    /// applied (the footer's count; 0 for admin changes).
    private var onSignin: Int {
        guard let s = set, s.plan, s.isProposed else { return 0 }
        return PlanWords.signinCount(s, ticks: order, lines: signinLines(s))
    }

    var body: some View {
        let framed = !DangerWords.of(set).isEmpty // (a danger line waits: the frame, D353)
        VStack(spacing: 0) {
            AgentTrustedBar(title: set?.plan == true ? PlanWords.planWords(set!, ticks: []).bar.uppercased() : "XBIN: ADMIN CHANGES",
                            asking: workspace.userLabel) { scene.agentReview = nil }
            if framed { AgentHazardBand(edge: "top") }
            if let s = set {
                if let kind = stepUp {
                    stepUpView(s, kind: kind)
                } else if s.isProposed {
                    review(s)
                } else {
                    results(s)
                }
            } else if loaded {
                AgentStateView(title: "Nothing to review", text: "These changes aren't waiting any more, or aren't yours.", more: "", retry: nil)
                Button { scene.agentReview = nil } label: { Text("Done").frame(maxWidth: .infinity, minHeight: 44) }
                    .xbinSecondary().padding(14)
            } else {
                ProgressView().controlSize(.large).frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            if framed { AgentHazardBand(edge: "bottom") }
        }
        .agentDangerFrame(framed)
        .background(XbinColor.background)
        .presentationDetents([.large])
        .modifier(GrantSheetSizing())
        .presentationDragIndicator(.hidden)
        .interactiveDismissDisabled(working)
        .task(id: id) {
            closeTask?.cancel()
            closing = false
            let s = await workspace.agent.changeset(id)
            set = s
            loaded = true
            lines = [:]
            note = nil
            seenTiles = []
            given = [:] // (a path typed for one set is never another's)
            stale = false
            details = []
            if let s {
                ticks = Set(s.plan ? PlanWords.planTicks(s) : DelegationWords.initialTicks(s))
                // the person's own names for the sign-ins its start lines name
                await workspace.agent.readSignInNames(for: s.items.compactMap { $0.start?["signInId"]?.stringValue })
            }
            arming.arm(settle: 0.4)
        }
        .onChange(of: phase) { _, p in if p == .active { arming.arm(); goArming.arm() } else { arming.disarm(); goArming.disarm() } }
        // what Apply accepts of the person's sign-in moved — a line ticked or unticked, started without or back: it waits
        // again (D268)
        .onChange(of: onSignin) { _, _ in arming.arm() }
        // what the person typed or toggled: the red button waits again, a moment after it matches (D353)
        .onChange(of: given) { _, _ in goArming.arm() }
    }

    // MARK: The review

    @ViewBuilder private func review(_ s: AdminChangeSet) -> some View {
        if DangerWords.of(s).isEmpty { plainReview(s) } else { dangerReview(s) }
    }

    /// A plan that disables or deletes a tile (D353): its danger lines
    /// first, each with its confirmation, the red button on the last of
    /// them; the plan's other lines after; Decline at the bar's primary place.
    @ViewBuilder private func dangerReview(_ s: AdminChangeSet) -> some View {
        let danger = DangerWords.of(s)
        let others = s.items.filter { !DangerWords.isDanger($0) }
        let ticked = order.filter { n in others.contains { $0.n == n } }
        let last = danger.last { $0.blocked.isEmpty }
        ScrollViewReader { at in ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                AgentDangerHeadline(set: s)
                if let line = s.replaces?.line, !line.isEmpty { AgentReplacesBanner(line: line) }
                if !s.title.isEmpty { AgentQuote(label: "The agent's title, not checked by xbin", text: s.title) }
                if stale {
                    Label { Text(verbatim: DangerWords.stale) } icon: { Image(systemName: "arrow.clockwise") }
                        .font(.callout.weight(.semibold)).foregroundStyle(XbinColor.danger)
                        .accessibilityIdentifier("danger-stale")
                }
                contents(s, at)
                ForEach(danger) { item in
                    AgentDangerCard(item: item, given: Binding(get: { given[item.n] ?? "" }, set: { given[item.n] = $0 }),
                                    adminTag: PlanWords.lineNotes(s, item: item).tag, working: working,
                                    go: item.n == last?.n ? AgentDangerGo(label: DangerWords.button(s, given: given, others: ticked.count),
                                                                         ready: DangerWords.armed(s, given: given), armed: goArming.armed && stop.isEmpty && !unseen(s),
                                                                         go: { decide(s, apply: true, danger: true) }) : nil)
                        .overlay { shownEdge(item.n) }
                        .id(lineID(item.n))
                }
                Text(verbatim: DangerWords.tap).font(.caption).foregroundStyle(XbinColor.muted)
                if !others.isEmpty {
                    Text("THE OTHER LINES OF THIS PLAN").font(.caption2.weight(.bold)).foregroundStyle(XbinColor.muted).padding(.top, 4)
                    ForEach(others) { item in itemCard(item, in: s) { show($0, at) } }
                }
                if let a = PlanWords.planWords(s, ticks: order).ask { askRow(s, a) }
                if let problem {
                    Label { Text(verbatim: problem) } icon: { Image(systemName: "exclamationmark.octagon") }
                        .font(.callout).foregroundStyle(XbinColor.danger)
                }
            }
            .padding(14)
            .frame(maxWidth: .infinity, alignment: .leading)
        } }
        let asks = workspace.agent.takesNote
        if asks, note != nil {
            AgentNoteBox(text: Binding(get: { note ?? "" }, set: { note = $0 }), label: DecideWords.Note.reject, working: working, id: "changeset") { words in
                decide(s, apply: false, note: words)
            }
            .padding(.horizontal, 14).padding(.vertical, 8)
            .background(XbinColor.surface)
            .overlay(alignment: .top) { Rectangle().fill(XbinColor.border).frame(height: 1) }
        }
        AgentDangerBar(others: ticked.isEmpty ? "" : DangerWords.others(ticked.count), armed: arming.armed && !unseen(s), working: working,
                       stopped: DelegationWords.stopLine(stop, changeset: true), askOpen: note != nil, onAsk: asks ? { note = note == nil ? "" : nil } : nil,
                       onDecline: { decide(s, apply: false) }, onOthers: { decide(s, apply: true) })
    }

    @ViewBuilder private func plainReview(_ s: AdminChangeSet) -> some View {
        let plan = s.plan ? PlanWords.planWords(s, ticks: order) : nil
        let w = DelegationWords.reviewWords(s, ticked: ticks.count)
        ScrollViewReader { at in ScrollView {
            VStack(alignment: .leading, spacing: 10) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: plan?.heading ?? w.heading).font(.title3.weight(.semibold)).accessibilityAddTraits(.isHeader)
                        .accessibilityIdentifier("changeset-heading")
                    Text(verbatim: plan?.intro ?? w.intro).font(.footnote).foregroundStyle(XbinColor.muted)
                }
                // it replaced an earlier proposal in one step (D265): xbind's sentence, as it is
                if let line = s.replaces?.line, !line.isEmpty { AgentReplacesBanner(line: line) }
                if !s.title.isEmpty {
                    AgentQuote(label: asked(s) ? "Their agent's title, not checked by xbin" : "The agent's title, not checked by xbin", text: s.title)
                }
                contents(s, at)
                ForEach(s.items) { item in itemCard(item, in: s) { show($0, at) } }
                if let hand = plan?.byHand, !hand.isEmpty {
                    Label { Text(verbatim: "Not undone by this. " + hand.joined(separator: ". ") + ".") } icon: { Image(systemName: "info.circle") }
                        .font(.callout).foregroundStyle(XbinColor.muted)
                }
                if let a = plan?.ask { askRow(s, a) }
                if let problem {
                    Label { Text(verbatim: problem) } icon: { Image(systemName: "exclamationmark.octagon") }
                        .font(.callout).foregroundStyle(XbinColor.danger)
                }
                Text(verbatim: plan?.footer ?? w.footer).font(.caption).foregroundStyle(XbinColor.muted)
                // the app applies a plan as proposed: where a binding's tile can be changed, it says so (D280)
                if !PlanWords.appPickFoot(s).isEmpty {
                    Text(verbatim: PlanWords.appPickFoot(s)).font(.caption).foregroundStyle(XbinColor.muted).accessibilityIdentifier("changeset-pick-foot")
                }
            }
            .padding(14)
            .frame(maxWidth: .infinity, alignment: .leading)
        } }
        // the ticked lines on the person's sign-in, said once more beside Apply (D268): Apply is the acceptance for each
        if onSignin > 0 {
            VStack(alignment: .leading, spacing: 4) {
                AgentTag(text: "YOUR SIGN-IN", symbol: "exclamationmark.triangle", tone: "danger")
                Text(verbatim: PlanWords.signinFoot(onSignin)).font(.callout.weight(.semibold)).fixedSize(horizontal: false, vertical: true)
            }
            .padding(.horizontal, 14).padding(.vertical, 8)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(XbinColor.dangerBackground)
            .overlay(alignment: .top) { Rectangle().fill(XbinColor.border).frame(height: 1) }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("changeset-signin-foot")
        }
        // "Ask for changes…" (D269): the person's own proposal, rejected with words for their agent — another person's
        // request to an admin takes none
        let asks = !asked(s) && workspace.agent.takesNote
        if asks, note != nil {
            AgentNoteBox(text: Binding(get: { note ?? "" }, set: { note = $0 }), label: DecideWords.Note.reject, working: working, id: "changeset") { words in
                decide(s, apply: false, note: words)
            }
            .padding(.horizontal, 14).padding(.vertical, 8)
            .background(XbinColor.surface)
            .overlay(alignment: .top) { Rectangle().fill(XbinColor.border).frame(height: 1) }
        }
        // ("Apply none" rejects: nothing is allowed by it, so it stays while stopped)
        AgentDecisionBar(deny: plan?.reject ?? "Reject all", allow: plan?.apply ?? w.apply, id: "changeset", armed: arming.armed && !unseen(s), working: working,
                         stopped: ticks.isEmpty ? "" : DelegationWords.stopLine(stop, changeset: true), note: unseen(s) ? SeveralWords.unseenPlan : "",
                         askOpen: note != nil, onAsk: asks ? { note = note == nil ? "" : nil } : nil,
                         onDeny: { decide(s, apply: false) }, onAllow: { decide(s, apply: !ticks.isEmpty) })
    }

    /// The lines that need an admin, and the person's own tap that sends
    /// them to the workspace's admins as a request from them.
    @ViewBuilder private func askRow(_ s: AdminChangeSet, _ a: PlanWords.Words.Ask) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(verbatim: a.text).font(.callout.weight(.semibold))
            Text(verbatim: a.why).font(.caption).foregroundStyle(XbinColor.muted)
            if a.can, stop.isEmpty {
                Button { ask(s) } label: { Text(verbatim: a.button).frame(maxWidth: .infinity, minHeight: 44) }
                    .xbinSecondary().disabled(working || !arming.armed)
                    .accessibilityIdentifier("changeset-ask-admin")
            }
        }
        .padding(12).frame(maxWidth: .infinity, alignment: .leading)
        .xbinCard()
    }

    private func ask(_ s: AdminChangeSet) {
        working = true
        problem = nil
        Task {
            defer { working = false }
            settle(await workspace.agent.ask(s))
        }
    }

    private func lineID(_ n: Int) -> String { "line-\(n)" }

    /// The plan by tile, where it has enough lines to lose one's way in.
    @ViewBuilder private func contents(_ s: AdminChangeSet, _ at: ScrollViewProxy) -> some View {
        if s.plan, s.items.count >= PlanPicture.contentsFrom {
            PlanContents(workspace: workspace, rows: PlanPicture.contents(s, ticks: order)) { show($0, at) }
        }
    }

    @ViewBuilder private func shownEdge(_ n: Int) -> some View {
        if shown == n { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.accent, lineWidth: 2).allowsHitTesting(false).accessibilityHidden(true) }
    }

    /// Line n in view, edged for a moment (its entry in the contents, or a line that needs it).
    private func show(_ n: Int, _ at: ScrollViewProxy) {
        withAnimation(reduceMotion ? nil : .default) { at.scrollTo(lineID(n), anchor: .top) }
        shown = n
        spokenLine = n
        Task {
            try? await Task.sleep(for: .seconds(1.2))
            if shown == n { shown = nil }
        }
    }

    /// One change: a tick box, its number and the line as elements (PlanPicture), one button; its info button; then
    /// what comes with it and the agent's reason (``lineRest``).
    @ViewBuilder private func itemCard(_ item: AdminChangeSet.Item, in s: AdminChangeSet, show: @escaping (Int) -> Void) -> some View {
        let total = s.items.count
        let on = ticks.contains(item.n)
        let notes = s.plan ? PlanWords.lineNotes(s, item: item) : (tag: "", needs: "", neededBy: "", why: "")
        // a ticked line can always be unticked; an unticked one only when nothing stands in its way
        let canTick = s.plan ? on || PlanWords.canTick(s, ticks: order, item: item) : DelegationWords.tickable(item)
        let p = PlanPicture(item, in: s)
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top, spacing: 4) {
                Button {
                    guard canTick else { return }
                    if s.plan {
                        ticks = Set(PlanWords.setTick(s, ticks: order, item.n, on: !on))
                    } else if on { ticks.remove(item.n) } else { ticks.insert(item.n) }
                    arming.arm() // the Apply button's meaning just changed
                } label: {
                    numbered(item.n, p) {
                        Image(systemName: !canTick ? "square.slash" : on ? "checkmark.square.fill" : "square")
                            .font(.title3)
                            .foregroundStyle(!canTick ? XbinColor.muted : on ? XbinColor.accent : XbinColor.text)
                    }
                    .contentShape(Rectangle().inset(by: -7)) // (one row of elements is less than a finger)
                }
                .buttonStyle(.plain)
                // one element a change: its number, whether it is ticked, xbind's line, its warnings, before and after
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: spoken(item, of: total, on: on, canTick: canTick, notes: [notes.tag, notes.why, notes.needs, notes.neededBy])))
                .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
                .accessibilityHint(canTick ? Text(on ? "Leaves it out" : "Includes it") : Text(verbatim: ""))
                .accessibilityIdentifier("changeset-tick-\(item.n)")
                .accessibilityFocused($spokenLine, equals: item.n)
                // (outermost: the element made above is the one that is dimmed)
                .disabled(!canTick)
                if !typeSize.isAccessibilitySize { PlanDetailsButton(n: item.n, open: $details).frame(minHeight: row) }
            }
            .overlay(alignment: .topTrailing) { if typeSize.isAccessibilitySize { PlanDetailsButton(n: item.n, open: $details).frame(minHeight: row) } }
            lineRest(item, p, in: s, show: show)
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .xbinCard()
        .overlay { shownEdge(item.n) }
        .id(lineID(item.n))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("changeset-line-\(item.n)")
    }

    /// The line's first row: what stands before it (its tick), its number, its picture — at an accessibility text size
    /// the picture under them, across the card.
    @ViewBuilder private func numbered(_ n: Int, _ p: PlanPicture, result: (word: String, icon: String, tone: String) = ("", "", ""), @ViewBuilder lead: () -> some View) -> some View {
        let number = Text(verbatim: "\(n)").font(.subheadline.monospacedDigit()).foregroundStyle(XbinColor.muted)
        if typeSize.isAccessibilitySize {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 8) { lead(); number; Spacer(minLength: 0) }
                PlanPictureLine(workspace: workspace, picture: p, result: result)
            }
        } else {
            HStack(alignment: .top, spacing: 7) {
                lead().frame(minHeight: row)
                number.frame(minHeight: row)
                PlanPictureLine(workspace: workspace, picture: p, result: result)
            }
        }
    }

    /// What is under a line's picture: its marks and whole warnings, its Details while they are open, xbind's notes, why it
    /// can't be applied, a start's rows, before and after where the picture doesn't say them, the other effects, and the
    /// agent's reason last.
    @ViewBuilder private func lineRest(_ item: AdminChangeSet.Item, _ p: PlanPicture, in s: AdminChangeSet, review: Bool = true, show: @escaping (Int) -> Void = { _ in }) -> some View {
        let notes = s.plan ? PlanWords.lineNotes(s, item: item) : (tag: "", needs: "", neededBy: "", why: "")
        let start = item.kind == "agent.start" ? PlanWords.startRows(item) : nil, mode = start?.modeText ?? ""
        PlanMarks(picture: p, n: item.n, admin: notes.tag, needs: review && s.plan ? item.needs : [], show: show)
        // its tile changed on the web's review before it was applied (D280): the line is the binding as applied
        if review, item.picked { AgentTag(text: PlanWords.appPickWord(item)).accessibilityIdentifier("changeset-picked-\(item.n)") }
        if details.contains(item.n) { PlanDetails(workspace: workspace, rows: p.details(item, in: s, mode: mode), n: item.n) }
        // xbind's notes (D294: an import's "CODE: …"): a warning's place, a note's quiet look — the line stays ticked
        ForEach(item.notes, id: \.self) { raw in
            let w = DelegationWords.note(raw)
            HStack(alignment: .firstTextBaseline, spacing: 5) {
                Image(systemName: XbinIcons.symbol(w.icon) ?? "info.circle").font(.caption)
                Text(verbatim: w.text).font(.footnote).fixedSize(horizontal: false, vertical: true)
            }
            .foregroundStyle(XbinColor.muted)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: w.tag == "NOTE" ? "Note: \(w.text)" : "Note, \(w.tag.lowercased()): \(w.text)"))
            .accessibilityIdentifier("changeset-note-\(item.n)")
        }
        if review, !item.blocked.isEmpty {
            Label { Text(verbatim: "Can't be applied. \(item.blocked)") } icon: { Image(systemName: "lock") }
                .font(.footnote.weight(.semibold)).foregroundStyle(XbinColor.warn)
        }
        if review, s.plan, PlanWords.lineState(item) == .unknown, !notes.why.isEmpty {
            Text(verbatim: notes.why).font(.footnote).foregroundStyle(XbinColor.muted).accessibilityIdentifier("changeset-why-\(item.n)")
        }
        if let start { startRows(item, start, in: s) }
        if p.states {
            VStack(alignment: .leading, spacing: 0) {
                beforeAfter("Before", item.before, fill: XbinColor.dangerBackground, id: "changeset-before-\(item.n)")
                Image(systemName: "arrow.down").font(.caption2).foregroundStyle(XbinColor.muted).padding(.leading, 10).padding(.vertical, 2)
                    .accessibilityHidden(true)
                beforeAfter("After", item.after, fill: XbinColor.okBackground, id: "changeset-after-\(item.n)")
            }
        }
        // (a start line's mode is its row's tag)
        ForEach(Array(p.facts.filter { $0 != mode || mode.isEmpty }.enumerated()), id: \.offset) { _, e in
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(verbatim: "•").accessibilityHidden(true)
                Text(verbatim: e).fixedSize(horizontal: false, vertical: true)
            }
            .font(.footnote).foregroundStyle(XbinColor.muted)
        }
        if !item.why.isEmpty {
            AgentHiddenNote(text: item.why)
            Text(AgentReveal.attributed("Agent’s reason, unchecked: ", font: .footnote, color: XbinColor.muted) + AgentReveal.attributed(item.why, font: .footnote))
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityLabel(Text(verbatim: "Agent’s reason, unchecked: \(DelegationWords.revealed(item.why))"))
                .accessibilityIdentifier("changeset-reason-\(item.n)")
        }
    }

    /// An agent.start line: the mode first, the coding agent, the network,
    /// and the brief as it will be sent — as the start's own sheet draws them.
    @ViewBuilder private func startRows(_ item: AdminChangeSet.Item, _ r: DelegationWords.SessionRows, in s: AdminChangeSet) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                AgentTag(text: r.modeTag) // a fact, never a warning (D251)
                if !r.modeName.isEmpty { Text(verbatim: r.modeName).font(XbinFont.code).foregroundStyle(XbinColor.muted) }
            }
            // (what the mode means is in the card's Details)
            let start = item.start ?? .object([:]), several = SeveralWords.tiles(start: start)
            if several.count > 1 { AgentTileRows(rows: several, seen: { seenTiles.insert(SeveralWords.planKey(item.n, $0)) }) }
            Text(verbatim: "Coding agent: \(r.agent)").font(.callout)
            if PlanWords.namesSignin(item), !PlanWords.asksTrust(item) {
                // the sign-in it names (D268): the start's warning, no tick of its own — Apply accepts it unless this line
                // starts without it (during the review only)
                let sid = start["signInId"]?.stringValue ?? ""
                let name = start["providerName"]?.stringValue ?? start["provider"]?.stringValue ?? ""
                let review = s.isProposed && !working
                AgentSignInWarning(words: StartWords.offerWords(name: name, without: start["signIn"]?.stringValue ?? ""),
                                   name: workspace.agent.signInName(sid), refused: workspace.agent.signInRefused(sid),
                                   without: lines[item.n]?.without == true,
                                   optOut: review ? { lines[item.n, default: .init()].without = $0 } : nil, id: "changeset-\(item.n)")
            } else if !r.signIn.isEmpty { // what it runs on (D230): a saved sign-in goes in only by a tick on the web's review
                Text(verbatim: [r.signIn.hasSuffix(".") ? r.signIn : r.signIn + ".", r.signInHolds, r.signInTrustWhose, r.signInTrust].filter { !$0.isEmpty }.joined(separator: " ")).font(.callout)
                    .accessibilityIdentifier("changeset-signin-\(item.n)")
            }
            Text(verbatim: r.network).font(.callout)
            // (the box: the text above xbin's standing lines where xbind marked them, D270)
            let brief = DelegationWords.briefShown(r, all: wholeBriefs.contains(item.n)), long = DelegationWords.lengthNote(brief)
            Text("What it will be told, sent exactly like this").font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
            if !r.briefBy.isEmpty { Text(verbatim: r.briefBy).font(.caption).accessibilityIdentifier("changeset-brief-by-\(item.n)") }
            AgentHiddenNote(text: r.brief)
            Text(AgentReveal.attributed(r.brief.isEmpty ? "Nothing: it starts without a first message." : brief.clipped ? brief.box + "…" : brief.box, font: XbinFont.code))
                .textSelection(.enabled)
                .padding(8).frame(maxWidth: .infinity, alignment: .leading)
                .background(XbinColor.surface2, in: .xbinPlate)
                .accessibilityIdentifier("changeset-brief-\(item.n)")
            AgentStandingLines(standing: brief.standing, id: "changeset-\(item.n)")
            if brief.clipped {
                Button { wholeBriefs.insert(item.n) } label: { Text(verbatim: long + ". Show all") }
                    .font(.caption).frame(minHeight: 44)
            } else if !long.isEmpty {
                Text(verbatim: long).font(.caption).foregroundStyle(XbinColor.muted)
            }
        }
        .accessibilityElement(children: .contain)
    }

    /// Before or After: its label beside the state — above it at an
    /// accessibility text size, where a beside column would break the label
    /// and squeeze an outline (the web's review always sets it above).
    private func beforeAfter(_ label: String, _ value: String?, fill: Color, id: String) -> some View {
        let tag = Text(verbatim: label.uppercased()).font(.caption2.weight(.bold)).foregroundStyle(XbinColor.muted)
        return Group {
            if typeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 2) {
                    tag
                    AgentStateText(value: value, id: id)
                }
            } else {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    tag.frame(width: 52, alignment: .leading)
                    AgentStateText(value: value, id: id)
                }
            }
        }
        .padding(8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(fill, in: .xbinPlate)
    }

    private func spoken(_ item: AdminChangeSet.Item, of total: Int, on: Bool, canTick: Bool, notes: [String] = []) -> String {
        var parts = ["Change \(item.n) of \(total), \(!canTick ? (item.blocked.isEmpty ? "can't be selected" : "can't be applied") : on ? "selected" : "not selected")", item.line]
        parts += notes.filter { !$0.isEmpty }
        for raw in item.warnings {
            let w = DelegationWords.warning(raw)
            parts.append("Warning, \(w.tag.lowercased()): \(w.text)")
        }
        for raw in item.notes {
            let w = DelegationWords.note(raw)
            parts.append(w.tag == "NOTE" ? "Note: \(w.text)" : "Note, \(w.tag.lowercased()): \(w.text)")
        }
        if !canTick, !item.blocked.isEmpty { parts.append(item.blocked) }
        if let b = item.before { parts.append("Before: \(b)") }
        if let a = item.after { parts.append("After: \(a)") }
        return parts.joined(separator: ". ")
    }

    // MARK: Deciding

    /// danger: the red button's apply — the ticked lines and each line that
    /// disables or deletes a tile its person confirmed (D353); otherwise never
    /// such a line, whatever was typed.
    private func decide(_ s: AdminChangeSet, apply: Bool, password: String = "", note words: String = "", danger: Bool = false) {
        if danger, !DangerWords.armed(s, given: given) { return }
        if apply, unseen(s) { return } // (its button says so)
        working = true
        problem = nil
        dangerApply = danger
        Task {
            defer { working = false }
            guard apply else {
                // "Apply none" and Reject all end the set rejected — with the person's words for their agent (D269)
                settle(await workspace.agent.reject(s, note: words))
                return
            }
            // The app's own gate first; the server's rule still stands after it. A line that disables or deletes a tile
            // always asks it (D353)
            let adminLine = !s.plan || asked(s) || s.items.contains { ticks.contains($0.n) && $0.admin }
            if password.isEmpty, AgentChoices.biometricsForAdminChanges, adminLine || danger {
                let reason = danger ? DangerWords.button(s, given: given) : "Apply \(ticks.count) \(s.plan && !asked(s) ? "" : "admin ")change\(ticks.count == 1 ? "" : "s") as you"
                guard await AgentGate.confirm(reason) else {
                    problem = "It wasn't you, so nothing was applied."
                    arming.arm()
                    goArming.arm()
                    return
                }
            }
            let chosen = danger ? DangerWords.chosen(s, ticks: order, given: given) : s.items.map(\.n).filter { ticks.contains($0) && !DangerWords.isDanger(s.items[$0 - 1]) }
            let confirm = danger ? DangerWords.body(s, given: given) : [:]
            // the start lines whose sign-in goes in — each warned one not started without (D268) — and what each showed
            let sl = s.plan ? PlanWords.signinLines(s, ticks: chosen, lines: signinLines(s)) : (signin: [], trust: [], seen: [:])
            settle(await workspace.agent.apply(s, items: chosen, password: password, signin: sl.signin, seen: sl.seen, confirm: confirm), chosen: chosen, danger: danger)
        }
    }

    private func settle(_ out: DelegateOutcome, chosen: [Int] = [], danger: Bool = false) {
        switch out {
        case .done(let j):
            stepUp = nil
            password = ""
            if let s = AdminChangeSet(json: j) {
                set = s
                // every chosen line applied, nothing left to do here: the results show for a moment and the
                // sheet closes itself — the plan's card in the conversation keeps them. A failure stays open, and so does a
                // tile deleted or switched off: where it comes back is said here (D353)
                if !danger, PlanWords.closesItself(s, chosen: chosen) {
                    closing = true
                    closeTask = Task {
                        try? await Task.sleep(for: .seconds(PlanWords.closeAfter))
                        if !Task.isCancelled, closing { scene.agentReview = nil }
                    }
                }
            } else { Task { set = await workspace.agent.changeset(id) } }
            Haptics.settle()
        case .stepUp(let kind, let wrong):
            stepUp = kind
            wrongPassword = wrong
            password = ""
        case .gone(let why):
            problem = "It no longer waits: \(why)"
            Task { set = await workspace.agent.changeset(id) }
        case .failed(let why):
            problem = why
        case .changed(let what, let why):
            // what a line showed changed since (its sign-in, D268): nothing was applied — read the set again, say why in
            // xbind's words, and Apply waits again
            problem = why
            if let changed = DangerWords.changedLines(what) { // a line that disables or deletes a tile, described as it is now (D353)
                stale = true
                stepUp = nil
                for n in changed { given[n] = nil }
                goArming.arm()
            }
            Task {
                if let fresh = await workspace.agent.changeset(id) {
                    set = fresh
                    ticks = Set(fresh.plan ? PlanWords.keepTicks(fresh, ticks: order) : order.filter { n in fresh.items.contains { $0.n == n && DelegationWords.tickable($0) } })
                    await workspace.agent.readSignInNames(for: fresh.items.compactMap { $0.start?["signInId"]?.stringValue })
                }
                arming.arm()
            }
        case .unseen:
            problem = "xbin refused it."
        case .stopped(let why, _):
            // stopped meanwhile: the reason shows where Apply was; nothing is sent again
            refusal = why
            stepUp = nil
            password = ""
        }
    }

    // MARK: The recent-sign-in step

    @ViewBuilder private func stepUpView(_ s: AdminChangeSet, kind: String) -> some View {
        let w = DelegationWords.stepUp(kind)
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text(verbatim: w.heading).font(.title3.weight(.semibold)).accessibilityAddTraits(.isHeader)
                    .accessibilityIdentifier("changeset-stepup")
                Text(verbatim: w.text)
                if w.password {
                    SecureField("Password", text: $password)
                        .textContentType(.password)
                        .accessibilityLabel("Your password")
                        .padding(10)
                        .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.borderStrong, lineWidth: 1) }
                        .accessibilityIdentifier("changeset-password")
                    if wrongPassword {
                        Label("That password was not accepted.", systemImage: "exclamationmark.octagon").font(.callout).foregroundStyle(XbinColor.danger)
                    }
                    Text("Signed in with single sign-on? Sign in again from Settings, then apply; this review keeps waiting.")
                        .font(.caption).foregroundStyle(XbinColor.muted)
                }
                Text("Your ticks are kept.").font(.caption).foregroundStyle(XbinColor.muted)
            }
            .padding(14)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        AgentDecisionBar(deny: "Not now", allow: w.action, id: "stepup", armed: w.password ? !password.isEmpty : true, working: working,
                         stopped: DelegationWords.stopLine(stop, changeset: true),
                         onDeny: { stepUp = nil; password = "" },
                         onAllow: {
                             if w.password {
                                 decide(s, apply: true, password: password, danger: dangerApply)
                             } else {
                                 // Sign in again, in the app's own flow; the proposal waits.
                                 scene.agentReview = nil
                                 scene.addRequest = .signInAgain(workspace: workspace.id, server: workspace.origin)
                             }
                         })
    }

    // MARK: Results

    @ViewBuilder private func results(_ s: AdminChangeSet) -> some View {
        let w = DelegationWords.resultsWords(s)
        let decided = s.state == .applied || s.state == .partial
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text(verbatim: decided ? w.title : stateTitle(s)).font(.title3.weight(.semibold)).accessibilityAddTraits(.isHeader)
                    .accessibilityIdentifier("changeset-results")
                if s.state == .unknown {
                    // a newer xbind's state: nothing here can decide it
                    Text(verbatim: DelegationWords.unknownState.text).font(.callout).accessibilityIdentifier("agent-unknown-state")
                }
                if !w.banner.isEmpty, decided {
                    Label { Text(verbatim: w.banner) } icon: { Image(systemName: "exclamationmark.triangle") }
                        .font(.callout.weight(.semibold))
                        .padding(10).frame(maxWidth: .infinity, alignment: .leading)
                        .background(XbinColor.warnBackground, in: .xbinPlate)
                }
                if s.plan, !PlanWords.waitingWordsInApp(s).isEmpty {
                    Text(verbatim: PlanWords.waitingWordsInApp(s)).font(.callout).foregroundStyle(XbinColor.muted).accessibilityIdentifier("changeset-waiting")
                }
                if s.plan, !PlanWords.askedWords(s).isEmpty {
                    Text(verbatim: PlanWords.askedWords(s)).font(.callout).foregroundStyle(XbinColor.muted).accessibilityIdentifier("changeset-asked")
                }
                ForEach(s.items) { item in resultCard(item, in: s) }
                if s.plan, decided, let a = PlanWords.planWords(s, ticks: []).ask { askRow(s, a) }
                if let problem {
                    Label { Text(verbatim: problem) } icon: { Image(systemName: "exclamationmark.octagon") }
                        .font(.callout).foregroundStyle(XbinColor.danger)
                }
            }
            .padding(14)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        VStack(spacing: 8) {
            if closing {
                // nothing to press: it closes by itself, and the conversation's card keeps the outcome
                Text(verbatim: PlanWords.closingWords).font(.callout).foregroundStyle(XbinColor.muted)
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                    .accessibilityIdentifier("changeset-closing")
            } else {
                if decided, !w.undo.isEmpty {
                    // Undo proposes a new set to review; it undoes nothing by itself.
                    Button { undo(s) } label: { Text(verbatim: w.undo).frame(maxWidth: .infinity, minHeight: 44) }
                        .xbinSecondary().disabled(working)
                        .accessibilityIdentifier("changeset-undo")
                }
                Button { scene.agentReview = nil } label: { Text(verbatim: s.plan && decided && !w.banner.isEmpty ? "Close" : "Done").frame(maxWidth: .infinity, minHeight: 44) }
                    .xbinPrimary()
                    .accessibilityIdentifier("changeset-done")
            }
        }
        .padding(.horizontal, 14).padding(.vertical, 10)
        .background(XbinColor.surface)
        .onDisappear { closeTask?.cancel() }
    }

    /// A decided line: its picture with its outcome, and xbind's text about that. One applied, or approved and waiting,
    /// is what the person read a moment ago: no more of it. Any other keeps all the review showed.
    @ViewBuilder private func resultCard(_ item: AdminChangeSet.Item, in s: AdminChangeSet) -> some View {
        let r = DelegationWords.resultOf(item), p = PlanPicture(item, in: s), told = item.result == "applied" || item.result == "waiting"
        let back = DangerWords.text(item), picked = PlanWords.appPickWord(item)
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top, spacing: 4) {
                numbered(item.n, p, result: (r.word, r.icon, r.tone)) { EmptyView() }
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(Text(verbatim: [item.line, r.word, picked].filter { !$0.isEmpty }.joined(separator: ". ")))
                    .accessibilityIdentifier("changeset-result-\(item.n)")
                if !typeSize.isAccessibilitySize { PlanDetailsButton(n: item.n, open: $details).frame(minHeight: row) }
            }
            .overlay(alignment: .topTrailing) { if typeSize.isAccessibilitySize { PlanDetailsButton(n: item.n, open: $details).frame(minHeight: row) } }
            // applied with the tile the person picked on the web (D280): the line above is the binding as applied
            if item.picked { AgentTag(text: picked).accessibilityIdentifier("changeset-picked-\(item.n)") }
            if !r.text.isEmpty { Text(verbatim: r.text).font(.footnote).foregroundStyle(r.tone == "danger" ? XbinColor.danger : XbinColor.muted) }
            if !back.isEmpty { // where a deleted tile is held, how it comes back (D353)
                Text(verbatim: back).font(.callout).accessibilityIdentifier("danger-done-\(item.n)")
            } else if item.result == "applied", !item.undoByHand.isEmpty {
                Text(verbatim: item.undoByHand + ".").font(.footnote).foregroundStyle(XbinColor.muted)
            }
            if !told {
                lineRest(item, p, in: s, review: false)
            } else if details.contains(item.n) {
                PlanDetails(workspace: workspace, rows: p.details(item, in: s, mode: item.kind == "agent.start" ? PlanWords.startRows(item)?.modeText ?? "" : ""), n: item.n)
            }
        }
        .padding(10).frame(maxWidth: .infinity, alignment: .leading)
        .xbinCard()
        .accessibilityElement(children: .contain)
    }

    private func stateTitle(_ s: AdminChangeSet) -> String {
        switch s.state {
        case .rejected, .expired, .withdrawn: return DelegationWords.endedWords(s)
        case .applying: return "Applying now…"
        case .unknown: return DelegationWords.unknownState.title
        default: return DelegationWords.resultsWords(s).title
        }
    }

    private func undo(_ s: AdminChangeSet) {
        working = true
        Task {
            let out = await workspace.agent.undo(s)
            working = false
            if case .done(let j) = out, let next = AdminChangeSet(json: j) {
                scene.agentReview = .changeset(next.id)
            } else if case .gone(let why) = out {
                problem = why
            } else if case .failed(let why) = out {
                problem = why
            }
        }
    }
}

/// A line's before or after as xbind wrote it, in the code face. An outline
/// (a screen's arrangement, D362: "Side by side:" with its 2-space indents)
/// is drawn a line a block, its indent kept as that many of the face's
/// blanks — so it scales with the text size — and a line too long for the
/// width hangs under its own text, never under the margin (the web's
/// review: bx-agent-changes.js `outlined`). Each line is an element of its
/// own (`<id>-<i>`); a state of one line is one text (`<id>`).
struct AgentStateText: View {
    let value: String?
    let id: String

    var body: some View {
        if let lines = DelegationWords.outline(value) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(lines.enumerated()), id: \.offset) { i, l in
                    HStack(alignment: .firstTextBaseline, spacing: 0) {
                        if l.indent > 0 {
                            Text(verbatim: String(repeating: "\u{00a0}", count: l.indent)).font(XbinFont.code).fixedSize().accessibilityHidden(true)
                        }
                        Text(verbatim: l.text).font(XbinFont.code).fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .accessibilityIdentifier("\(id)-\(i)")
                    }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            Text(verbatim: value ?? "—").font(XbinFont.code).frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityIdentifier(id)
        }
    }
}

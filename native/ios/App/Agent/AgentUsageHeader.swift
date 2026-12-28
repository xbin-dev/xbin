import SwiftUI
import XbinCore
import XbinRenderer
import XbinTerm

/// The agent screen's plan line (D360): the plan, then the meter that binds
/// (label, bar, amount, reset) — or "Plan limit reached" and when it resets,
/// in the danger tone (not the needs-you mark: nothing to do but wait) — and
/// how old it is. From the row this session reports into (`GET
/// /agent/usage?session=`), then that row's `agent-usage` events. Nothing on
/// a session that isn't the person's own, in view-as, or before its agent
/// said anything; never in a notification or a Live Activity.
///
/// xbind answers that route "none" until the session's sign-in is settled,
/// moments after its id is known: while the header has no key it asks again
/// — on its first load, on every `agent-usage` event and on its minute tick
/// (web/agent-usage.js, the same rule). A key, once answered for the
/// session shown, stays (a session's row never changes; a "none" — or an
/// ask that failed — coming back late never takes it away), and another
/// session clears it first.
struct AgentUsageHeader: View {
    let workspace: WorkspaceModel
    let session: String?
    /// The person's messages sent from this screen, read live (only the test knob reads it: the minute
    /// tick's ask runs on the view as it was when the session began).
    var sends: @MainActor () -> Int = { 0 }
    /// The sign-in line's switch (D361): its anchor leads the row — shown
    /// where xbind answered the session's menu, even when this header has
    /// nothing to say.
    var signin: AgentSigninSwitchModel? = nil
    /// The session's tiles: their icons lead the row, where it has several.
    var tiles = SessionTiles("")
    var openTiles: @MainActor () -> Void = {}
    @State private var key: String?
    /// The row's live count when the key was learnt: shown once said after
    /// that (or in the route's answer) — never a row kept from before.
    @State private var base = 0
    /// The session the asks are for (read live: the minute tick's ask runs on the view as it was when the
    /// session began, and an answer for a session no longer shown is dropped).
    @State private var askedFor: String?
    /// Asks made (the DEBUG log numbers them).
    @State private var asks = 0

    var body: some View {
        let usage = workspace.usage
        let shown = key.flatMap { k in (usage.said[k] ?? 0) > base ? usage.row(k) : nil }
        // (a container that is there with nothing in it: the asks below hang on it, not on the line they may draw)
        let h = AgentUsageWords.header(shown, now: usage.now)
        let anchored = signin?.menu != nil
        VStack(spacing: 0) {
            if h != nil || anchored || tiles.several {
                AgentChipFlow(spacing: 10) {
                    if tiles.several { SessionTilesButton(workspace: workspace, on: tiles, open: openTiles) }
                    if anchored, let signin { AgentSwitchAnchor(model: signin) }
                    if let h, !h.plan.isEmpty {
                        Text(verbatim: h.plan).font(.caption.weight(.semibold)).accessibilityIdentifier("agent-usage-plan")
                    }
                    if let e = h?.exceeded {
                        UsageExceededView(text: e.text, reset: e.reset)
                    } else if let m = h?.meter {
                        UsageMeterView(meter: m)
                    }
                    if let h, !h.seen.isEmpty {
                        Text(verbatim: h.seen).font(.caption2).foregroundStyle(XbinColor.subtle).accessibilityIdentifier("agent-usage-seen")
                    }
                }
                .padding(.horizontal, 10).padding(.vertical, 4)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(XbinColor.surface)
                .accessibilityElement(children: .contain)
                .accessibilityIdentifier("agent-usage-header")
            }
        }
        // a session (another one: its key cleared first): asked at once, then on the minute while it has none
        .task(id: session) {
            askedFor = session
            key = nil
            base = 0
            await ask()
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(60))
                usage.tick()
                if key == nil { await ask() }
            }
        }
        // each agent-usage event, while it has none
        .onChange(of: usage.heard) { _, _ in if key == nil { Task { await ask() } } }
    }

    private func ask() async {
        guard let s = askedFor else { return }
        asks += 1
        let mine = asks
        var k = await workspace.usage.key(forSession: s)
        #if DEBUG
        // a test's knob (-XbinUsageNoneUntilSends <n>): every ask is answered "none" until the person sent n
        // messages from this screen — the order of a session whose sign-in settles late, forced
        let n = UserDefaults.standard.integer(forKey: "XbinUsageNoneUntilSends")
        if n > 0, sends() < n { k = nil }
        #endif
        #if DEBUG
        NSLog("xbin-usage ask %d: key %@ (usage %@), said %d", mine, k?.key ?? "none", k?.usage == nil ? "no" : "yes", k.map { workspace.usage.said[$0.key] ?? 0 } ?? -1)
        #endif
        // an answer with a key for the session still shown, while it has none (any such answer: a session's row
        // never changes — waiting for the newest let a failed newer ask swallow every good one, 2026-12-17 m7)
        guard s == askedFor, key == nil, let k else { return }
        base = (workspace.usage.said[k.key] ?? 0) - (k.usage == nil ? 0 : 1)
        key = k.key
    }
}

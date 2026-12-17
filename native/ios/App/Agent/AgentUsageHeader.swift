import SwiftUI
import XbinCore
import XbinRenderer

/// The agent screen's plan line (D360): the plan, then the meter that binds
/// (label, bar, amount, reset) — or "Plan limit reached" and when it resets,
/// in the danger tone (not the needs-you mark: nothing to do but wait) — and
/// how old it is. From the row this session reports into (`GET
/// /agent/usage?session=`), then that row's `agent-usage` events. Nothing on
/// a session that isn't the person's own, in view-as, or before its agent
/// said anything; never in a notification or a Live Activity.
struct AgentUsageHeader: View {
    let workspace: WorkspaceModel
    let session: String?
    /// The session's last turn: a turn's end is when a coding agent reports.
    var turn: Int = 0
    @State private var key: String?
    /// The row's live count when the key was learnt: shown once said after
    /// that (or in the route's answer) — never a row kept from before.
    @State private var base = 0

    var body: some View {
        let usage = workspace.usage
        let shown = key.flatMap { k in (usage.said[k] ?? 0) > base ? usage.row(k) : nil }
        Group {
            if let h = AgentUsageWords.header(shown, now: usage.now) {
                AgentChipFlow(spacing: 10) {
                    if !h.plan.isEmpty {
                        Text(verbatim: h.plan).font(.caption.weight(.semibold)).accessibilityIdentifier("agent-usage-plan")
                    }
                    if let e = h.exceeded {
                        UsageExceededView(text: e.text, reset: e.reset)
                    } else if let m = h.meter {
                        UsageMeterView(meter: m)
                    }
                    if !h.seen.isEmpty {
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
        // the key once per session (and again after a turn, where none was known yet)
        .task(id: "\(session ?? "")#\(key == nil ? turn : 0)") {
            guard let s = session, key == nil, let k = await usage.key(forSession: s) else { return }
            base = (usage.said[k.key] ?? 0) - (k.usage == nil ? 0 : 1)
            key = k.key
        }
        .task(id: session) {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(60))
                usage.tick()
            }
        }
    }
}

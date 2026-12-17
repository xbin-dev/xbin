import SwiftUI
import XbinCore
import XbinRenderer

// Settings → Coding agents: a coding agent's own login in the person's home
// (Codex's "ChatGPT, signed in in your home", with Sign out) and what each
// sign-in last said of its account and plan usage (D360) — the plan, the
// account (its email, else its name), compact meters with their resets, the
// honest words for what can't be shown, and how old it is. Every fact an
// element of its own (no "·"); the person's alone (AgentUsageModel).

/// One meter: its label, a thin bar, the amount, its reset.
struct UsageMeterView: View {
    let meter: AgentUsageWords.Meter
    /// The list row's: label, bar and amount only.
    var compact = false

    var body: some View {
        HStack(spacing: 6) {
            Text(verbatim: meter.label).foregroundStyle(XbinColor.muted)
            if let f = meter.fill {
                ZStack(alignment: .leading) {
                    Capsule().fill(XbinColor.muted.opacity(0.25))
                    Capsule().fill(tone).frame(width: max(2, 44 * f / 100))
                }
                .frame(width: 44, height: 4)
                .accessibilityHidden(true)
            }
            Text(verbatim: meter.amount).monospacedDigit().foregroundStyle(meter.tone == "ok" ? XbinColor.text : tone)
            if !compact, !meter.reset.isEmpty { Text(verbatim: meter.reset).foregroundStyle(XbinColor.muted) }
        }
        .font(.caption)
        .lineLimit(1)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("usage-meter:\(meter.id)")
    }

    private var tone: Color { meter.tone == "bad" ? XbinColor.danger : meter.tone == "warn" ? XbinColor.warn : XbinColor.ok }
}

/// "Plan limit reached" and when it resets, in the danger tone.
struct UsageExceededView: View {
    let text: String
    let reset: String

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: "exclamationmark.octagon").accessibilityHidden(true)
            Text(verbatim: text)
            if !reset.isEmpty { Text(verbatim: reset).padding(.leading, 2) }
        }
        .font(.caption.weight(.semibold))
        .foregroundStyle(XbinColor.danger)
        // one element, "Plan limit reached, resets in …" (a container inside the list row's combined label dropped out of it)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("usage-exceeded")
    }
}

/// A sign-in's account and usage, opened: plan, account, the limit reached,
/// each meter, the note, how old it is.
struct UsageRowView: View {
    let row: AgentUsageWords.Row
    let id: String

    var body: some View {
        if !row.plan.isEmpty || !row.account.isEmpty || !row.meters.isEmpty || !row.note.isEmpty || row.exceeded != nil {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 8) {
                    if !row.plan.isEmpty {
                        Text(verbatim: row.plan).font(.caption.weight(.semibold)).accessibilityIdentifier("usage-plan:\(id)")
                    }
                    if !row.account.isEmpty {
                        // an email is cut in its middle, never wrapped
                        Text(verbatim: row.account).font(.caption).foregroundStyle(XbinColor.muted)
                            .lineLimit(1).truncationMode(.middle)
                            .accessibilityIdentifier("usage-account:\(id)")
                    }
                }
                if let e = row.exceeded { UsageExceededView(text: e.text, reset: e.reset) }
                ForEach(row.meters, id: \.id) { UsageMeterView(meter: $0) }
                HStack(spacing: 8) {
                    if !row.note.isEmpty {
                        Text(verbatim: row.note).font(.caption).foregroundStyle(XbinColor.muted).accessibilityIdentifier("usage-note:\(id)")
                    }
                    if !row.seen.isEmpty, !row.meters.isEmpty || !row.account.isEmpty {
                        Text(verbatim: row.seen).font(.caption2).foregroundStyle(XbinColor.subtle).accessibilityIdentifier("usage-seen:\(id)")
                    }
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("usage:\(id)")
        }
    }
}

/// The coding agent's line in the list: the meter that binds, or the limit
/// reached.
struct CodingAgentUsageLine: View {
    let usage: AgentUsage?
    let now: Date

    var body: some View {
        if let e = AgentUsageWords.exceededWords(usage, now: now) {
            UsageExceededView(text: e.text, reset: e.reset)
        } else if let m = AgentUsageWords.binding(usage, now: now) {
            UsageMeterView(meter: m, compact: true)
        }
    }
}

/// A CLI's own login in the person's home (GET /agent/signins `ownLogin`):
/// its words, its usage, and Sign out — the CLI's own logout line run for
/// them in a hidden shell on the tile xbin saw it on (HiddenShell).
struct OwnLoginRow: View {
    let model: CodingAgentsModel
    let harness: SignInsList.Harness
    let own: SignInsList.OwnLogin
    @State private var busy = false
    @State private var said = ""
    @State private var failed = false

    var body: some View {
        let usage = model.workspace.usage
        VStack(alignment: .leading, spacing: 6) {
            Label { Text(verbatim: DeviceSignInWords.ownText(own)).font(.body.weight(.semibold)) } icon: {
                Image(systemName: "person.crop.circle").foregroundStyle(XbinColor.ok)
            }
            .accessibilityIdentifier("own-login:\(harness.id)")
            Text(verbatim: DeviceSignInWords.ownTitle(own, name: harness.name)).font(.caption).foregroundStyle(XbinColor.muted)
                .fixedSize(horizontal: false, vertical: true)
            UsageRowView(row: AgentUsageWords.row(usage.row("home:\(harness.id)"), showEmail: usage.showEmail, now: usage.now), id: "home:\(harness.id)")
            HStack(spacing: 8) {
                if !own.logout.isEmpty, !own.tile.isEmpty {
                    Button(DeviceSignInWords.signOut) { Task { await signOut() } }
                        .xbinSecondary().controlSize(.small)
                        .disabled(busy)
                        .accessibilityIdentifier("own-login-signout:\(harness.id)")
                    if busy { ProgressView().controlSize(.small) }
                } else if !own.logout.isEmpty {
                    Text(verbatim: DeviceSignInWords.signOutByHand(own.logout)).font(.caption).foregroundStyle(XbinColor.muted)
                }
            }
            if !said.isEmpty {
                Text(verbatim: said).font(.footnote).foregroundStyle(failed ? XbinColor.danger : XbinColor.muted)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("own-login-said:\(harness.id)")
            }
        }
        .padding(.vertical, 4)
        .accessibilityElement(children: .contain)
    }

    private func signOut() async {
        busy = true
        defer { busy = false }
        do {
            let last = try await HiddenShell.run(model.workspace, tile: own.tile, line: own.logout)
            failed = false
            said = last.isEmpty ? "Signed out." : last
        } catch {
            failed = true
            said = "\(error)"
        }
        await model.reloadSignIns()
    }
}

/// "Show my account's email": this device's choice, at the end of the
/// coding agents' section.
struct ShowEmailSection: View {
    let usage: AgentUsageModel

    var body: some View {
        Section {
            Toggle(isOn: Binding(get: { usage.showEmail }, set: { usage.showEmail = $0 })) {
                Text(verbatim: AgentUsageWords.showEmail)
            }
            .accessibilityIdentifier("usage-show-email")
        } footer: {
            Text(verbatim: AgentUsageWords.showEmailAbout)
        }
    }
}

/// Reads the usage once, and keeps "resets in …" and "seen … ago" true
/// while the page shows (a minute's tick).
struct UsageFollow: ViewModifier {
    let usage: AgentUsageModel

    func body(content: Content) -> some View {
        content.task {
            await usage.load()
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(60))
                usage.tick()
            }
        }
    }
}

/// The list row's word on a CLI's own login in the home.
struct OwnLoginChip: View {
    let own: SignInsList.OwnLogin

    var body: some View {
        Label { Text(verbatim: DeviceSignInWords.ownText(own)).multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true) } icon: {
            Image(systemName: "person.crop.circle").accessibilityHidden(true)
        }
            .font(.caption)
            .multilineTextAlignment(.leading) // (a row's Button centres its lines otherwise)
            .frame(maxWidth: .infinity, alignment: .leading)
            .foregroundStyle(XbinColor.muted)
            .accessibilityIdentifier("coding-agent-own")
    }
}

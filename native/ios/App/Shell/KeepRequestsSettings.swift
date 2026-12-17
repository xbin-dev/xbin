import SwiftUI
import XbinCore
import XbinRenderer

/// Settings → Coding agents: "Keep my agent sessions' model requests for
/// Diagnose context" (D354), the web's words (web/keep-requests.js). On by
/// default; turning it off offers "Delete them" first, or "Keep them".
/// Where a workspace admin switched keeping off for everyone it is off and
/// says so.
struct KeepRequestsSection: View {
    let model: KeepRequestsModel

    var body: some View {
        let off = model.workspaceOff
        Section {
            Toggle(isOn: Binding(get: { model.on && !off }, set: { v in Task { await model.set(v) } })) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(verbatim: KeepRequests.name).font(.body.weight(.semibold))
                    Text(verbatim: off ? KeepRequests.offWorkspace : KeepRequests.about).font(.footnote).foregroundStyle(XbinColor.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityIdentifier("keep-requests-about")
                }
            }
            .disabled(off || model.prefs == nil || !model.busy.isEmpty)
            .accessibilityIdentifier("keep-requests")
            if model.asking, !model.on {
                VStack(alignment: .leading, spacing: 8) {
                    Text(verbatim: "\(KeepRequests.offSaid) \(KeepRequests.ask)").font(.footnote)
                        .fixedSize(horizontal: false, vertical: true)
                    HStack(spacing: 10) {
                        Button(KeepRequests.deleteWord) { Task { await model.deleteKept() } }
                            .xbinPrimary()
                            .accessibilityIdentifier("keep-requests-delete")
                        Button(KeepRequests.leaveWord) { model.leave() }
                            .buttonStyle(.bordered)
                            .accessibilityIdentifier("keep-requests-leave")
                    }
                    .disabled(!model.busy.isEmpty)
                }
                .padding(.vertical, 2)
                .accessibilityElement(children: .contain)
                .accessibilityIdentifier("keep-requests-ask")
            }
            if let s = model.said, s.of == "keep" {
                Label { Text(verbatim: s.text).fixedSize(horizontal: false, vertical: true) } icon: {
                    Image(systemName: XbinGlyphs.symbol(s.ok ? "ok" : "error"))
                }
                .font(.footnote)
                .foregroundStyle(s.ok ? XbinColor.ok : XbinColor.danger)
                .accessibilityIdentifier("keep-requests-said")
            }
        }
    }
}

/// The workspace's switch, in the admin's section (KEEP_WS): its name, what
/// it does, the switch "Keep for Diagnose context" — and "Set by your host"
/// where the host's file sets it.
struct KeepRequestsWorkspaceRow: View {
    let model: KeepRequestsModel

    var body: some View {
        if let keep = model.adminKeep {
            Toggle(isOn: Binding(get: { keep }, set: { v in Task { await model.setWorkspace(v) } })) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(verbatim: KeepRequests.wsName).font(.body.weight(.semibold))
                    HStack(spacing: 6) {
                        Text(verbatim: KeepRequests.wsLabel).font(.subheadline)
                        if model.hostLocked {
                            Text(verbatim: KeepRequests.wsHost).font(.caption.weight(.semibold))
                                .padding(.horizontal, 5).padding(.vertical, 1)
                                .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
                                .accessibilityIdentifier("keep-requests-host")
                        }
                    }
                    Text(verbatim: KeepRequests.wsAbout).font(.footnote).foregroundStyle(XbinColor.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .disabled(model.hostLocked || model.busy == "ws")
            .accessibilityIdentifier("keep-requests-workspace")
        }
    }
}

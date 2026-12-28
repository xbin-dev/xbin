import SwiftUI
import XbinCore
import XbinRenderer

/// Settings › the workspace › Notifications › Sources (D347): the person's
/// preferences of their inbox, shared with the web (`GET`/`PUT
/// /notifications/prefs`), saved as they change. Each source they heard from
/// — and each they capped that sends no more — with its cap: All (as it
/// sends), Up to normal, Quiet (kept, not counted, never pushed), Off
/// (nothing kept). A tile muted from a notification's "Mute this tile" is a
/// tile capped Quiet: All here is its way back. Quiet hours as xbind stores
/// them, saying that nothing follows them yet.
struct InboxPrefsView: View {
    let workspace: WorkspaceModel
    @State private var loaded = false

    var body: some View {
        let inbox = workspace.inbox
        Form {
            if let p = inbox.prefs {
                Section {
                    if p.listed.isEmpty {
                        Text("No notifications yet: a source shows here once it sends one.").foregroundStyle(XbinColor.muted)
                    }
                    ForEach(p.listed) { k in
                        InboxCapRow(workspace: workspace, known: k, cap: p.cap(k.source), caps: p.caps)
                    }
                } header: {
                    Text("Sources")
                } footer: {
                    Text("All: as a source sends them, important ones time-sensitive. Up to normal: an important one comes as normal. Quiet: kept in your inbox, not counted, not sent to your phones; a tile you muted from a notification is Quiet here: pick All to hear from it again. Off: nothing kept. Your web inbox uses the same settings.")
                }
                if inbox.stands == true {
                    Section {
                        // what finished: silently in Notification Center, or not on a phone at all (D438)
                        Picker("Finished work", selection: Binding(get: { p.phoneQuiet == "none" ? "none" : "silent" },
                                                                   set: { v in Task { await inbox.setPhoneQuiet(v) } })) {
                            ForEach(InboxWords.phoneQuiet, id: \.value) { Text(verbatim: $0.name).tag($0.value) }
                        }
                        .pickerStyle(.menu)
                        .accessibilityIdentifier("inbox-phone-quiet")
                    } header: { Text("On your phones") }
                }
                Section {
                    let q = InboxWords.quietHours(p.quietHours)
                    LabeledContent("Quiet hours") { Text(verbatim: q.value).monospacedDigit() }
                        .accessibilityIdentifier("inbox-quiet-hours")
                    Text(verbatim: q.note).font(.footnote).foregroundStyle(XbinColor.muted)
                        .accessibilityIdentifier("inbox-quiet-hours-note")
                }
            } else if loaded {
                Text(verbatim: inbox.problem.isEmpty ? "Your notification settings couldn't be read." : inbox.problem)
                    .foregroundStyle(XbinColor.danger)
            } else {
                Text("Reading your settings…").foregroundStyle(XbinColor.muted)
            }
            if inbox.prefs != nil, !inbox.problem.isEmpty {
                Label { Text(verbatim: inbox.problem) } icon: { Image(systemName: "exclamationmark.octagon") }
                    .font(.callout).foregroundStyle(XbinColor.danger)
            }
        }
        .concreteBackground()
        .navigationTitle("Notifications")
        .refreshable { await inbox.loadPrefs() }
        .task {
            await inbox.loadPrefs()
            loaded = true
        }
    }
}

/// One source and its cap: its name, what it is and how much it sent (each
/// its own element), the picker; a muted one says so.
private struct InboxCapRow: View {
    let workspace: WorkspaceModel
    let known: InboxPrefs.Known
    let cap: String
    let caps: [String]

    private var selection: Binding<String> {
        let w = workspace, source = known.source
        return Binding(get: { cap }, set: { c in Task { await w.inbox.setCap(source, c) } })
    }

    var body: some View {
        // the source on the left, its cap on the right, on one row
        HStack(alignment: .center, spacing: 8) {
            label.frame(maxWidth: .infinity, alignment: .leading)
            Picker(selection: selection) {
                ForEach(caps, id: \.self) { c in Text(InboxWords.cap(c).name).tag(c) }
            } label: {
                Text(verbatim: InboxWords.source(known.source, title: workspace.tile(known.tile)?.title))
            }
            .pickerStyle(.menu)
            .labelsHidden()
            .fixedSize()
            .accessibilityIdentifier("inbox-cap:\(known.source)")
        }
    }

    @ViewBuilder private var label: some View {
        let name: String = InboxWords.source(known.source, title: workspace.tile(known.tile)?.title)
        let what: String = InboxWords.sender(known.sender)
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                Text(verbatim: name).foregroundStyle(XbinColor.text)
                if InboxWords.muted(cap) { mutedChip }
            }
            if !what.isEmpty { Text(verbatim: what).font(.caption).foregroundStyle(XbinColor.muted) }
            if known.rows > 0 {
                Text(verbatim: known.rows == 1 ? "1 notification kept" : "\(known.rows) notifications kept")
                    .font(.caption).foregroundStyle(XbinColor.muted)
            }
        }
    }

    private var mutedChip: some View {
        Text(verbatim: cap == "off" ? "Off" : "Muted").font(.caption2.weight(.semibold))
            .padding(.horizontal, 5).padding(.vertical, 1)
            .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(XbinColor.muted.opacity(0.6), lineWidth: 1))
            .foregroundStyle(XbinColor.muted)
    }
}

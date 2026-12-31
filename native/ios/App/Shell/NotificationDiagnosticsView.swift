import SwiftUI
import UIKit
import XbinCore
import XbinRenderer

/// Settings → the workspace's Notifications, its first rows (D394): the
/// status line — the first thing that is wrong, with its fix —, Send a test
/// notification with each phone's answer, and Diagnostics. The rows that
/// were there before follow them in the section.
struct PushSettingsRows: View {
    let workspace: WorkspaceModel
    /// The Devices list's rows (the test's answers name the phones).
    var devices: [DeviceInfo] = []
    private var health: PushHealth { PushHealth.shared }

    var body: some View {
        let w = workspace
        let line = health.line(w)
        let working = health.working[w.id]
        PushStatusLineRow(line: line)
        PushFixRows(workspace: w, line: line)
        Button(PushDiagnosticsWords.sendTest) { Task { await health.sendTest(w) } }
            .disabled(working != nil || PushManager.shared.relayHost.isEmpty)
            .liveMark(working == PushDiagnosticsWords.sendTest ? .work : nil)
            .accessibilityIdentifier("push-test")
        // each phone's answer, a row each
        if let a = health.tests[w.id] { PushTestAnswerView(answer: a, workspace: w, devices: devices) }
        NavigationLink { NotificationDiagnosticsView(workspace: w) } label: {
            Label(PushDiagnosticsWords.diagnostics, systemImage: "stethoscope")
        }
        .accessibilityIdentifier("push-diagnostics")
        .task(id: w.id) { await health.refresh(w) }
    }
}

/// The status line's fix, a row of its own (Allow notifications, Open
/// Settings, Register again, an admin's Turn on), and what it was refused
/// with — in Settings and on the Diagnostics screen alike.
struct PushFixRows: View {
    let workspace: WorkspaceModel
    let line: PushStatusLine
    private var health: PushHealth { PushHealth.shared }

    var body: some View {
        let working = health.working[workspace.id]
        let label = PushDiagnosticsWords.fix(line.fix)
        if line.fix != .none {
            Button(label) { Task { await fix(line.fix) } }
                .disabled(working != nil)
                .liveMark(working != nil && working == label ? .work : nil)
                .accessibilityIdentifier("push-status-fix")
        }
        if let why = health.fixWords[workspace.id] {
            Text(verbatim: why).font(.footnote).foregroundStyle(XbinColor.warn).fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("push-status-fix-error")
        }
    }

    private func fix(_ f: PushStatusLine.Fix) async {
        switch f {
        case .none: break
        case .allow:
            await PushManager.shared.start()
            await health.refresh(workspace)
        case .openSettings:
            // (the completion form: in an async context the bare call is the SDK's async one)
            if let url = URL(string: UIApplication.openNotificationSettingsURLString) {
                UIApplication.shared.open(url, options: [:], completionHandler: nil)
            }
        case .registerAgain:
            await health.registerAgain(workspace)
        case .turnOn:
            await health.turnOn(workspace)
        }
    }
}

/// The notification inbox's first rows (Needs you): one quiet line per
/// workspace whose phone notifications aren't on — the status line's own
/// words — opening its Diagnostics, where the fix is. Nothing when they
/// are on, for a new install, or until the status is known; it is a row of
/// the list when it comes, nothing is kept for it before.
struct PushInboxLines: View {
    @Environment(AppModel.self) private var app
    private var health: PushHealth { PushHealth.shared }

    var body: some View {
        ForEach(app.workspaces) { w in
            if let line = health.inboxLine(w) {
                NavigationLink { NotificationDiagnosticsView(workspace: w) } label: {
                    Label {
                        VStack(alignment: .leading, spacing: 1) {
                            Text(verbatim: line.words).fixedSize(horizontal: false, vertical: true)
                            if app.workspaces.count > 1 { Text(verbatim: w.title).font(.caption).foregroundStyle(XbinColor.muted) }
                        }
                    } icon: {
                        Image(systemName: "bell.slash").foregroundStyle(XbinColor.warn)
                    }
                    .font(.footnote)
                }
                .accessibilityIdentifier("push-inbox-line")
            }
        }
    }
}

/// The status line: a mark, its words, when the error was seen, and — on,
/// but the last one didn't reach the phone — xbind's words for that.
struct PushStatusLineRow: View {
    let line: PushStatusLine

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Label {
                Text(verbatim: line.words).fixedSize(horizontal: false, vertical: true)
            } icon: {
                Image(systemName: line.ok ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                    .foregroundStyle(line.ok ? XbinColor.ok : XbinColor.warn)
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: line.words))
            .accessibilityIdentifier("push-status")
            if let at = line.at {
                Text(verbatim: PushWhen.relative(at)).font(.caption).foregroundStyle(.secondary)
                    .accessibilityIdentifier("push-status-at")
            }
            if !line.detail.isEmpty {
                Text(verbatim: line.detail).font(.caption).foregroundStyle(XbinColor.warn).fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("push-status-detail")
            }
        }
    }
}

/// The test's answer: each phone's words, verbatim — this device first.
struct PushTestAnswerView: View {
    let answer: PushTestAnswer
    let workspace: WorkspaceModel
    let devices: [DeviceInfo]

    var body: some View {
        if !answer.words.isEmpty {
            Text(verbatim: answer.words).font(.footnote).fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("push-test-answer")
        }
        let me = PushManager.shared.deviceID(workspace)
        ForEach(answer.phones.sorted { ($0.deviceId == me ? 0 : 1) < ($1.deviceId == me ? 0 : 1) }, id: \.deviceId) { p in
            VStack(alignment: .leading, spacing: 1) {
                Text(verbatim: name(p.deviceId, me: me)).font(.caption).foregroundStyle(.secondary)
                Text(verbatim: p.words.isEmpty ? PushDiagnosticsWords.result(p.result) : p.words).font(.footnote)
                    .foregroundStyle(p.ok ? XbinColor.text : p.waiting ? XbinColor.muted : XbinColor.warn)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("push-test-answer:\(p.deviceId)")
        }
    }

    private func name(_ id: String, me: String) -> String {
        if id == me { return PushDiagnosticsWords.thisDevice(AppInfo.device) }
        let n = devices.first { $0.id == id }?.name ?? ""
        return n.isEmpty ? PushDiagnosticsWords.short(id) : n
    }
}

/// Settings → Notifications → Diagnostics (D394): this device, this
/// workspace's registration, what this app received and did with it, the
/// workspace's own record, Register again, Copy diagnostics.
struct NotificationDiagnosticsView: View {
    let workspace: WorkspaceModel
    private var health: PushHealth { PushHealth.shared }
    @State private var copied = false

    var body: some View {
        let w = workspace
        let pm = PushManager.shared
        let steps = health.steps[w.id]
        let received = health.receivedRows(w)
        Form {
            Section {
                let line = health.line(w)
                PushStatusLineRow(line: line)
                PushFixRows(workspace: w, line: line)
            }
            Section {
                if let p = health.permission {
                    fact("Permission", PushDiagnosticsWords.status(p.status), id: "pd-permission")
                    fact("Lock screen", PushDiagnosticsWords.part(p.lockScreen, AppInfo.device), id: "pd-lock-screen")
                    fact("Notification Centre", PushDiagnosticsWords.part(p.notificationCenter, AppInfo.device), id: "pd-notification-centre")
                    fact("Banners", PushDiagnosticsWords.banners(p, AppInfo.device), id: "pd-banners")
                    fact("Sounds", PushDiagnosticsWords.part(p.sound, AppInfo.device), id: "pd-sounds")
                    fact("Through a Focus", PushDiagnosticsWords.part(p.timeSensitive, AppInfo.device), id: "pd-time-sensitive")
                    fact("Scheduled Summary", PushDiagnosticsWords.part(p.summary, AppInfo.device), id: "pd-summary")
                }
                step("Apple's token", PushDiagnosticsWords.token(pm.apnsToken, error: nil), health.steps.apns, failed: pm.apnsToken == nil,
                     id: "pd-token")
                fact("Environment", PushDiagnosticsWords.environment(production: AppInfo.apnsProduction), id: "pd-environment")
                fact("Relay", pm.relayHost.isEmpty ? "None" : pm.relayHost, id: "pd-relay")
                step("Relay handle", pm.state(w.id).handle == nil ? "None" : "Made", steps.relay, at: steps.handleAt,
                     failed: steps.relay?.ok == false, id: "pd-handle")
            } header: { Text(verbatim: PushDiagnosticsWords.thisDevice(AppInfo.device)) }
            Section {
                let d = health.device(w)
                step("Registered", health.registered(w).map { $0 ? "Yes" : "No" } ?? "Unknown", steps.xbind, at: d?.registeredAt,
                     failed: steps.xbind?.ok == false, id: "pd-registered")
                // put away on this phone, kept for when the workspace can be told (D438)
                if health.untold(w) > 0 { fact("Dismissed here, not told yet", "\(health.untold(w))", id: "pd-untold") }
                if let d {
                    fact("Kinds", d.kinds.isEmpty ? "All" : d.kinds.joined(separator: ", "), id: "pd-kinds")
                    fact("Encryption", d.encryption, id: "pd-encryption")
                    fact("Needs a new handle", PushDiagnosticsWords.yesNo(d.needsNewHandle), id: "pd-needs-handle")
                    fact("Last sent", d.lastSent.map(PushWhen.relative) ?? "Never", id: "pd-last-sent")
                    if !d.lastResult.isEmpty {
                        VStack(alignment: .leading, spacing: 2) {
                            fact("Last result", PushDiagnosticsWords.result(d.lastResult), id: "pd-last-result")
                            if !d.lastWords.isEmpty {
                                Text(verbatim: d.lastWords).font(.caption).foregroundStyle(d.lastResult == "ok" ? XbinColor.muted : XbinColor.warn)
                                    .fixedSize(horizontal: false, vertical: true).accessibilityIdentifier("pd-last-words")
                            }
                        }
                    }
                }
            } header: { Text("This workspace") }
            Section {
                if received.isEmpty {
                    Text("Nothing yet.").foregroundStyle(.secondary)
                }
                ForEach(Array(received.prefix(8))) { PushReceivedRowView(row: $0) }
                if received.count > 8 {
                    NavigationLink { PushReceivedListView(workspace: w) } label: { Text(verbatim: "All \(received.count) received") }
                        .accessibilityIdentifier("pd-received-all")
                }
            } header: { Text("Received") } footer: {
                Text("What this app did with the last 50 notifications it got. Titles and texts are never kept.")
            }
            if let log = health.log(w) {
                Section {
                    if log.isEmpty { Text("Nothing yet.").foregroundStyle(.secondary) }
                    ForEach(Array(log.prefix(8).enumerated()), id: \.offset) { i, e in PushRecordRowView(entry: e, index: i) }
                    if log.count > 8 {
                        NavigationLink { PushRecordListView(workspace: w) } label: { Text(verbatim: "All \(log.count) in the record") }
                            .accessibilityIdentifier("pd-record-all")
                    }
                } header: { Text("The workspace's record") }
            }
            Section {
                Button(PushDiagnosticsWords.registerAgain, systemImage: "arrow.clockwise") { Task { await health.registerAgain(w) } }
                    .disabled(health.working[w.id] != nil)
                    .liveMark(health.working[w.id] == PushDiagnosticsWords.registerAgain ? .work : nil)
                    .accessibilityIdentifier("pd-register-again")
                Button(copied ? "Copied" : PushDiagnosticsWords.copy, systemImage: copied ? "checkmark" : "doc.on.doc") {
                    UIPasteboard.general.string = health.report(w)
                    copied = true
                }
                .accessibilityIdentifier("pd-copy")
            } footer: {
                Text("The copy holds no token, key or handle beyond its first 8 characters: paste it into a bug report.")
            }
        }
        .concreteBackground()
        .navigationTitle(PushDiagnosticsWords.diagnostics)
        .refreshable { await health.refresh(w) }
        .task(id: w.id) {
            await health.refresh(w)
            // what arrives while the screen shows (the record is on this phone: a Keychain read)
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 2_000_000_000)
                health.reloadReceived()
            }
        }
    }

    /// A fact's row: one element, its title the label and its value the
    /// value (VoiceOver reads both; a test reads the value by `id`).
    private func fact(_ title: LocalizedStringKey, _ value: String, id: String) -> some View {
        LabeledContent(title) { Text(verbatim: value) }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(title))
            .accessibilityValue(value)
            .accessibilityIdentifier(id)
    }

    /// A step's row: its state, its error in the warning's colour, and when.
    private func step(_ title: LocalizedStringKey, _ value: String, _ s: PushStep?, at: Double? = nil, failed: Bool,
                      id: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            fact(title, value, id: id)
            if failed, let e = s?.error {
                Text(verbatim: e).font(.caption).foregroundStyle(XbinColor.warn).fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier(id + "-error")
            }
            if let t = failed ? s?.at : (at ?? s?.at) {
                Text(verbatim: PushWhen.relative(t)).font(.caption).foregroundStyle(.secondary)
            }
        }
    }
}

/// One notification this app handled: what came of it, then when and its kind.
struct PushReceivedRowView: View {
    let row: PushReceivedRow

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(verbatim: row.words(AppInfo.device)).foregroundStyle(row.outcome == .unopened ? XbinColor.warn : XbinColor.text)
                .fixedSize(horizontal: false, vertical: true)
            ForEach(row.pictureWords, id: \.self) { Text(verbatim: $0).font(.footnote).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true) }
            FactsRow([PushWhen.relative(row.at), PushDiagnosticsWords.kind(row.kind)]).font(.caption).foregroundStyle(.secondary)
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("pd-received:\(row.row.isEmpty ? row.id : row.row)")
    }
}

/// One notification of the workspace's record: xbind's words, then when and from.
struct PushRecordRowView: View {
    let entry: PushLogEntry
    let index: Int

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(verbatim: entry.words.isEmpty ? entry.state : entry.words).fixedSize(horizontal: false, vertical: true)
            if !entry.clearedWords.isEmpty {
                Text(verbatim: entry.clearedWords).font(.footnote).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
            }
            FactsRow([entry.at.map(PushWhen.relative) ?? "", entry.source, PushDiagnosticsWords.kind(entry.kind)])
                .font(.caption).foregroundStyle(.secondary)
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("pd-record:\(entry.row.isEmpty ? String(index) : entry.row)")
    }
}

/// Every notification the received record holds for the workspace.
struct PushReceivedListView: View {
    let workspace: WorkspaceModel
    private var health: PushHealth { PushHealth.shared }

    var body: some View {
        List { ForEach(health.receivedRows(workspace)) { PushReceivedRowView(row: $0) } }
            .navigationTitle("Received")
    }
}

/// The workspace's whole record (its last 50).
struct PushRecordListView: View {
    let workspace: WorkspaceModel
    private var health: PushHealth { PushHealth.shared }

    var body: some View {
        List { ForEach(Array((health.log(workspace) ?? []).enumerated()), id: \.offset) { i, e in PushRecordRowView(entry: e, index: i) } }
            .navigationTitle("The workspace's record")
    }
}

/// A time as the rows say it: "2 minutes ago".
enum PushWhen {
    static func relative(_ t: Double) -> String {
        Date(timeIntervalSince1970: t).formatted(.relative(presentation: .named))
    }
}

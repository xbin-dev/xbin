import SwiftUI
import UIKit
import XbinAgent
import XbinCore
import XbinRenderer

// A coding agent's device-code sign-in on its session (Codex's "Sign in with
// ChatGPT"; docs/agent-signins.md → "Codex: sign in with ChatGPT"): the
// session's adapter signs its CLI in, in the session's sandbox, and the login
// lands in the person's home. xbind hands the page and the one-time code to
// the person who asked, in the answer to their own POST …/signin/device
// alone — never an event, the history or another viewer — so this sheet
// draws them from that answer and nothing else. The code never goes to a
// log, a notification or the pasteboard without the person's tap (and then
// on this device only, until it expires), and it is blurred while the app
// isn't in front, as Add a device blurs its code. The page is a link only
// when xbind says so and it is the provider's own page, exactly; it opens in
// the system browser (Safari), never a web view of the app's. The web's card
// is web/agent-signin.js + agent-signin-device.js; the words are its own
// (XbinCore DeviceSignInWords, held to the web's by device-words.json).

extension AgentScreenModel {
    /// The provider's device sign-in this session can run now (the
    /// status's `login.device`), nil where it offers none.
    var deviceSignin: DeviceSignin? {
        signInCommand?.device.flatMap { DeviceSignin(json: AgentChat.core($0)) }
    }
}

/// What the sheet opens on, taken when the person taps (the login clears
/// once it is done; the sheet stays to say so).
struct DeviceSignInOpen: Identifiable {
    let id = UUID()
    let session: String
    let device: DeviceSignin
    let name: String
    let provider: String?

    /// nil: the session offers none now.
    @MainActor init?(_ m: AgentScreenModel) {
        guard let s = m.sessionID, let d = m.deviceSignin else { return nil }
        session = s
        device = d
        name = m.provider?.name ?? m.signInCommand?.provider ?? ""
        provider = m.providerID
    }
}

/// One session's device sign-in as its person runs it: start, the waiting
/// code (read again every 2 s while the sheet is up), cancel, the outcome.
@MainActor @Observable
final class DeviceSignInModel {
    enum Phase: Equatable { case idle, starting, waiting, done, failed, cancelled, notYours }

    let workspace: WorkspaceModel
    let session: String
    let device: DeviceSignin
    let name: String
    private(set) var phase: Phase = .idle
    /// The waiting code and its page: from xbind's answer alone.
    private(set) var state: DeviceState?
    /// The failed or refused words.
    private(set) var message = ""
    /// What a tap copied last ("code" | "link"), said on its button.
    private(set) var copied = ""
    @ObservationIgnored private var poll: Task<Void, Never>?

    init(workspace: WorkspaceModel, session: String, device: DeviceSignin, name: String) {
        self.workspace = workspace
        self.session = session
        self.device = device
        self.name = name
    }

    /// The code shown: xbind's, else the one in the adapter's message.
    var code: String { state.map { $0.code.isEmpty ? DeviceSignInWords.codeOf($0.message) : $0.code } ?? "" }
    var isLink: Bool { state?.isLink(device) ?? false }

    /// Opening the sheet: one under way (a reopened screen) is picked up;
    /// else, asked from the session's button, it starts at once.
    func pickUp(autostart: Bool) async {
        if let r = try? await workspace.auth.send(DelegateRoute.deviceSigninState(session: session)), r.isSuccess,
           let st = try? DeviceState(json: r.json()), st.state == "waiting" {
            apply(st)
            return
        }
        if autostart, phase == .idle { await start() }
    }

    func start() async {
        stop()
        phase = .starting
        message = ""
        copied = ""
        state = nil
        await answer(DelegateRoute.deviceSignin(session: session))
    }

    func cancel() async {
        stop()
        state = nil
        _ = try? await workspace.auth.send(DelegateRoute.deviceSigninCancel(session: session))
        phase = .cancelled
        message = DeviceSignInWords.cancelled
    }

    /// The sheet went: no more polling (the sign-in itself goes on — the
    /// web's card picks it up again too).
    func stop() {
        poll?.cancel()
        poll = nil
    }

    func copy(_ what: String) {
        let text = what == "code" ? code : (state?.url ?? "")
        guard !text.isEmpty else { return }
        // the person's tap: on this device only (no Handoff clipboard), gone when the code is
        var opts: [UIPasteboard.OptionsKey: Any] = [.localOnly: true]
        if let until = state?.until { opts[.expirationDate] = until }
        UIPasteboard.general.setItems([["public.utf8-plain-text": text]], options: opts) // UTType.utf8PlainText
        copied = what
    }

    private func answer(_ req: APIRequest) async {
        do {
            let r = try await workspace.auth.send(req)
            guard r.isSuccess else {
                let e = APIError(r)
                // not the person's own session in their own session (an admin, view-as): say so, offer nothing
                if r.status == 403 { phase = .notYours; message = e.message } else { phase = .failed; message = DeviceSignInWords.failed(e.message) }
                return
            }
            apply(DeviceState(json: try r.json()))
        } catch {
            phase = .failed
            message = DeviceSignInWords.failed(workspace.describe(error))
        }
    }

    private func apply(_ st: DeviceState) {
        switch st.state {
        case "waiting":
            if !st.url.isEmpty || !st.code.isEmpty || !st.message.isEmpty { state = st }
            phase = state == nil ? .starting : .waiting
            schedule()
        case "done":
            stop(); state = nil; phase = .done
        case "failed":
            stop(); state = nil; phase = .failed
            message = st.refused && !device.enable.isEmpty ? device.enable : DeviceSignInWords.failed(st.error)
        default: // none: it ended (its lifetime, a cancel elsewhere, the session)
            stop()
            if phase == .waiting || phase == .starting { phase = .cancelled; message = DeviceSignInWords.cancelled }
            state = nil
        }
    }

    private func schedule() {
        poll?.cancel()
        poll = Task { [weak self] in
            try? await Task.sleep(for: .seconds(2))
            guard !Task.isCancelled, let self else { return }
            guard let r = try? await self.workspace.auth.send(DelegateRoute.deviceSigninState(session: self.session)), r.isSuccess,
                  let j = try? r.json() else {
                if !Task.isCancelled { self.schedule() } // a dropped read: read again
                return
            }
            if !Task.isCancelled { self.apply(DeviceState(json: j)) }
        }
    }
}

/// The signed-out banner over a session's transcript. With a device sign-in
/// its one button is that (one tap: the sheet opens on it, started), the
/// terminal the quieter way beside it; without, the terminal as before.
struct AgentSignInBanner: View {
    let model: AgentScreenModel
    let login: LoginNeeded
    let device: () -> Void
    let terminal: () -> Void

    var body: some View {
        let d = model.deviceSignin
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Label("\(login.provider) needs you to sign in", systemImage: "person.badge.key")
                    .font(.subheadline)
                Spacer()
                if let d {
                    Button(d.label.isEmpty ? "Sign in" : d.label, action: device).xbinPrimary()
                        .accessibilityIdentifier("device-signin-banner")
                } else {
                    Button("Sign in", action: terminal).xbinPrimary()
                }
            }
            if d != nil {
                Text(verbatim: DeviceSignInWords.whereWords(model.provider?.name ?? login.provider))
                    .font(.footnote).foregroundStyle(.secondary)
                Button("Use a terminal instead", action: terminal).font(.footnote)
                    .accessibilityIdentifier("device-signin-banner-terminal")
            } else {
                // on the tile's fresh home the login is written there, where the
                // tile's code can read it: said before the button is pressed (D255)
                if model.homeIsFresh { Text(AgentSignInWords.freshHome).font(.footnote) }
                // the truth about the terminal button (D230); a sign-in saved on the web is used here without any of this
                Text(AgentSignInWords.tileOnly).font(.footnote).foregroundStyle(.secondary)
            }
        }
        .padding(10)
        .background(XbinColor.warnBackground)
    }
}

/// The sheet: the device sign-in first, preselected (Return starts it); the
/// page, the code large with Copy code, its lifetime counting down, the
/// CLI's own warning, under the one working mark; Cancel; each outcome in
/// the web's words, with Try again. Closing the sheet leaves it running.
struct DeviceSignInSheet: View {
    let workspace: WorkspaceModel
    let open: DeviceSignInOpen
    /// Asked from the session's button: it starts at once (one tap).
    var autostart = true
    let terminal: () -> Void
    private var device: DeviceSignin { open.device }
    private var name: String { open.name }
    private var provider: String? { open.provider }
    @State private var model: DeviceSignInModel?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.openURL) private var openURL
    @Environment(SceneModel.self) private var scene: SceneModel?

    var body: some View {
        NavigationStack {
            ScrollView {
                if let m = model { content(m).padding(16) } else { ProgressView().padding(32) }
            }
            .navigationTitle(Text(verbatim: "Sign in to \(name)"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close") { dismiss() }.accessibilityIdentifier("device-signin-close")
                }
            }
        }
        .presentationDetents([.medium, .large])
        .task {
            if model == nil {
                let m = DeviceSignInModel(workspace: workspace, session: open.session, device: device, name: name)
                model = m
                await m.pickUp(autostart: autostart)
            }
        }
        .onDisappear { model?.stop() }
    }

    @ViewBuilder private func content(_ m: DeviceSignInModel) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            status(m)
            switch m.phase {
            case .idle, .cancelled, .failed:
                if m.phase == .idle {
                    Text(verbatim: DeviceSignInWords.whereWords(name)).font(.footnote)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityIdentifier("device-signin-where")
                }
                Button { Task { await m.start() } } label: {
                    Text(verbatim: m.phase == .idle ? (device.label.isEmpty ? "Sign in" : device.label) : "Try again")
                        .frame(maxWidth: .infinity, minHeight: 36)
                }
                .xbinPrimary()
                .keyboardShortcut(.defaultAction)
                .accessibilityIdentifier(m.phase == .idle ? "device-signin-start" : "device-signin-retry")
                others()
            case .starting:
                HStack(spacing: 8) { ProgressView(); Text(verbatim: DeviceSignInWords.starting(name)).font(.footnote) }
                    .frame(maxWidth: .infinity, alignment: .leading).padding(.top, 4)
                    .liveMark(.agent)
            case .waiting:
                waiting(m)
            case .done:
                Button { dismiss() } label: { Text("Done").frame(maxWidth: .infinity, minHeight: 36) }
                    .xbinPrimary().keyboardShortcut(.defaultAction)
                    .accessibilityIdentifier("device-signin-done")
            case .notYours:
                EmptyView()
            }
        }
    }

    /// One line that says where it stands (the web card's status).
    private func status(_ m: DeviceSignInModel) -> some View {
        let (text, tone, symbol): (String, Color, String?) = switch m.phase {
        case .idle: ("Not signed in to \(name).", XbinColor.text, nil)
        case .starting: (DeviceSignInWords.starting(name), XbinColor.text, nil)
        case .waiting: (DeviceSignInWords.waiting, XbinColor.text, nil)
        case .done: (DeviceSignInWords.done(name), XbinColor.ok, "checkmark.circle")
        case .failed, .notYours: (m.message, XbinColor.danger, "exclamationmark.octagon")
        case .cancelled: (m.message, XbinColor.muted, nil)
        }
        return Label { Text(verbatim: text).fixedSize(horizontal: false, vertical: true) } icon: {
            if let symbol { Image(systemName: symbol).foregroundStyle(tone).accessibilityHidden(true) }
        }
        .font(.subheadline)
        .foregroundStyle(tone)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("device-signin-status")
        .accessibilityValue(Text(verbatim: "\(m.phase)"))
    }

    @ViewBuilder private func waiting(_ m: DeviceSignInModel) -> some View {
        let st = m.state
        let away = scenePhase != .active
        VStack(alignment: .leading, spacing: 10) {
            // the page: a link only when xbind says so and it is the provider's own, exactly
            if m.isLink, let s = st?.url, let url = URL(string: s) {
                HStack(spacing: 8) {
                    Button { openURL(url) } label: { Label(DeviceSignInWords.open, systemImage: "safari") }
                        .xbinPrimary()
                        .accessibilityIdentifier("device-signin-open")
                    Button { m.copy("link") } label: {
                        Label(m.copied == "link" ? DeviceSignInWords.copied : DeviceSignInWords.copyLink,
                              systemImage: m.copied == "link" ? "checkmark" : "doc.on.doc")
                    }
                    .xbinSecondary()
                    .accessibilityIdentifier("device-signin-copy-link")
                }
            } else {
                Text(verbatim: st?.url ?? "").font(XbinFont.code).textSelection(.enabled)
                    .accessibilityIdentifier("device-signin-url-plain")
                Label { Text(verbatim: DeviceSignInWords.notRecognised(device.page)).fixedSize(horizontal: false, vertical: true) } icon: {
                    Image(systemName: "exclamationmark.triangle").accessibilityHidden(true)
                }
                .font(.footnote).foregroundStyle(XbinColor.danger)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("device-signin-unrecognised")
            }
            // the code, large and selectable
            let code = m.code
            if !code.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text(verbatim: DeviceSignInWords.codeLabel).font(.caption).foregroundStyle(XbinColor.muted)
                    HStack(alignment: .firstTextBaseline, spacing: 12) {
                        Text(verbatim: code).font(.system(.title, design: .monospaced).weight(.semibold))
                            .textSelection(.enabled)
                            .lineLimit(1).minimumScaleFactor(0.6)
                            .accessibilityLabel(Text(verbatim: "\(DeviceSignInWords.codeLabel) \(code)"))
                            .accessibilityIdentifier("device-signin-code")
                        Button { m.copy("code") } label: {
                            Label(m.copied == "code" ? DeviceSignInWords.copied : DeviceSignInWords.copyCode,
                                  systemImage: m.copied == "code" ? "checkmark" : "doc.on.doc")
                        }
                        .xbinSecondary()
                        .accessibilityIdentifier("device-signin-copy-code")
                    }
                }
            } else {
                Text(verbatim: st?.message ?? "").font(.footnote).accessibilityIdentifier("device-signin-message")
            }
            HStack(spacing: 6) {
                Text(verbatim: DeviceSignInWords.lifetime(device.ttl)).accessibilityIdentifier("device-signin-lifetime")
                if let until = st?.until, until > .now {
                    Text("Expires in \(until, style: .timer)").monospacedDigit()
                        .foregroundStyle(XbinColor.muted)
                        .accessibilityIdentifier("device-signin-expires")
                }
            }
            .font(.footnote)
            if !device.warn.isEmpty {
                // the CLI's own warning, at full contrast
                Text(verbatim: device.warn).font(.footnote.weight(.semibold)).fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("device-signin-warn")
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(XbinColor.surface, in: RoundedRectangle(cornerRadius: 8))
        .liveMark(.agent)
        .privacySensitive()
        .blur(radius: away ? 20 : 0) // not left readable in the app switcher
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("device-signin-box")
        Button(role: .cancel) { Task { await m.cancel() } } label: { Text("Cancel").frame(maxWidth: .infinity, minHeight: 32) }
            .xbinSecondary()
            .accessibilityIdentifier("device-signin-cancel")
    }

    /// The other ways, quieter: a saved key in Settings, or the CLI's own
    /// login in a terminal on the tile.
    @ViewBuilder private func others() -> some View {
        VStack(alignment: .leading, spacing: 6) {
            if let p = provider, !p.isEmpty, let scene {
                Button("Paste a key instead") { dismiss(); scene.openSettings(.signIns(p)) }
                    .accessibilityIdentifier("device-signin-paste")
            }
            Button("Use a terminal instead") { dismiss(); terminal() }
                .accessibilityIdentifier("device-signin-terminal")
        }
        .font(.footnote)
    }
}

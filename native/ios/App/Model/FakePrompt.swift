// A stand-in for the system's Touch ID or Face ID prompt (D408): Debug
// builds on a simulator, with `-XbinFakePrompt YES`; nothing of it is in any
// other build. A simulator has no Secure Enclave and signs with a software
// key and no prompt, so no UI test there could see how many prompts the app
// asks for, or whose (XbinSignInPromptTests).
#if DEBUG && targetEnvironment(simulator)
import LocalAuthentication
import SwiftUI
import UIKit
import XbinCore
import XbinRenderer

/// It behaves as LocalAuthentication does where the app can tell:
///
/// - it lies over the whole app, in a window of its own that never becomes
///   the key one (the system's isn't the app's);
/// - a second prompt cancels the first ("Canceled by another
///   authentication."), and one in the background is refused;
/// - whenever one goes away the app is active again: what it does then runs
///   (``AppModel/sceneActive()``, the scene phase's own call).
///
/// The errors go through the app's own reading of them
/// (``EnclaveKeyStore/map(_:)``). Held against the system's own Face ID
/// prompt on a simulator with a face enrolled (2026-12-23): the one before
/// ends with LAError -4 as the next is asked for, and each that goes away
/// is an "active" of the scene.
@MainActor
@Observable
final class FakeSignInPrompt {
    static let shared = FakeSignInPrompt()
    nonisolated static let on = UserDefaults.standard.bool(forKey: "XbinFakePrompt")

    /// A prompt that was on screen: whose sign-in, and what became of it
    /// (`up` while it is there, then `confirmed`, `cancelled`, `replaced`
    /// by the next, `left` with the app).
    struct Shown {
        let account: String
        var end = "up"
    }

    /// Every prompt since the launch, first to last.
    private(set) var shown: [Shown] = []
    @ObservationIgnored private var up: (window: UIWindow, answer: CheckedContinuation<Void, any Error>)?

    private init() {
        NotificationCenter.default.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { Self.shared.end("left", LAError(.systemCancel), active: false) }
        }
    }

    /// Asks the person, where a test wants to be asked: returns once they
    /// confirmed, throws as the key would when they (or iOS) didn't. No
    /// `workspace`: the app's lock, listed as `lock`.
    nonisolated static func ask(_ reason: String, workspace: String?) async throws {
        guard on else { return }
        try await shared.show(reason, workspace: workspace)
    }

    private func show(_ reason: String, workspace: String?) async throws {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        guard let scene = scenes.first(where: { $0.activationState == .foregroundActive || $0.activationState == .foregroundInactive }) else {
            throw EnclaveKeyStore.map(LAError(.notInteractive))
        }
        end("replaced", LAError(.systemCancel))
        let account = workspace.map { AppModel.shared.workspace($0)?.record.user.id ?? $0 } ?? "lock"
        shown.append(Shown(account: account))
        tunnelLog("debug: fake prompt \(shown.count) up, \(reason) as \(account)", workspace: workspace)
        try await withCheckedThrowingContinuation { k in
            let w = Window(windowScene: scene)
            w.windowLevel = .alert + 1
            let host = UIHostingController(rootView: FakePromptView(reason: reason, account: account) { [weak self] yes in
                self?.end(yes ? "confirmed" : "cancelled", yes ? nil : LAError(.userCancel))
            })
            host.view.backgroundColor = .clear
            w.rootViewController = host
            up = (w, k)
            w.isHidden = false
        }
    }

    private func end(_ how: String, _ error: LAError?, active: Bool = true) {
        guard let (window, answer) = up else { return }
        up = nil
        window.isHidden = true
        shown[shown.count - 1].end = how
        tunnelLog("debug: fake prompt \(shown.count) \(how)")
        if let error { answer.resume(throwing: EnclaveKeyStore.map(error)) } else { answer.resume() }
        if active { AppModel.shared.sceneActive() }
    }

    /// What the tests read: whose workspace the window in front shows, then
    /// each prompt (`front=e2e|1 e2e confirmed|2 bob up`).
    var line: String {
        let front = AppModel.shared.focusedScene?.selected?.record.user.id ?? "-"
        return (["front=\(front)"] + shown.enumerated().map { "\($0.offset + 1) \($0.element.account) \($0.element.end)" }).joined(separator: "|")
    }

    private final class Window: UIWindow {
        override var canBecomeKey: Bool { false }
    }
}

private struct FakePromptView: View {
    let reason: String
    let account: String
    let answer: (Bool) -> Void

    var body: some View {
        ZStack {
            Rectangle().fill(.black.opacity(0.45)).ignoresSafeArea()
            VStack(spacing: 12) {
                Image(systemName: "touchid").font(.system(size: 44)).foregroundStyle(XbinColor.danger).accessibilityHidden(true)
                Text("Touch ID (test stand-in)").font(.headline)
                Text(verbatim: reason).font(.subheadline).accessibilityIdentifier("fake-prompt-reason")
                Text(verbatim: account).font(.footnote).foregroundStyle(.secondary).accessibilityIdentifier("fake-prompt-account")
                HStack(spacing: 12) {
                    Button("Cancel") { answer(false) }.buttonStyle(.bordered).accessibilityIdentifier("fake-prompt-cancel")
                    Button("Confirm") { answer(true) }.buttonStyle(.borderedProminent).accessibilityIdentifier("fake-prompt-confirm")
                }
                .padding(.top, 6)
            }
            .multilineTextAlignment(.center)
            .padding(24)
            .frame(maxWidth: 320)
            .background(XbinColor.surface, in: .xbinPlate)
            .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.borderStrong, lineWidth: 1))
        }
    }
}

/// The UI tests' probe: an element whose label is ``FakeSignInPrompt/line``
/// (as InboxProbe's), read again a few times a second.
struct FakePromptProbe: View {
    @State private var text = "-"

    var body: some View {
        Text(verbatim: text).font(.system(size: 2)).opacity(0.02).frame(width: 4, height: 4)
            .allowsHitTesting(false)
            .accessibilityLabel(Text(verbatim: text))
            .accessibilityIdentifier("fake-prompts")
            .task {
                while !Task.isCancelled {
                    text = FakeSignInPrompt.shared.line
                    try? await Task.sleep(nanoseconds: 200_000_000)
                }
            }
    }
}
#endif

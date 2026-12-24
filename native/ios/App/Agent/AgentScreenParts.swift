import SwiftUI
import UIKit
import XbinAgent
import XbinCore
import XbinRenderer

// The agent screen's parts around its transcript (split from
// AgentScreen.swift): the card of a session that waits for its person's
// sign-in, a draft the workspace agent's view handed over, the launcher of a
// screen with no session yet, and a message held for the turn's end.

/// A session the person's workspace agent started whose coding agent is
/// signed out (D267): it waits for its person — the agent can't sign it in,
/// and is never handed a link, a code or a key — and the brief they approved
/// is held, sent once it is signed in. Where they have a saved sign-in that
/// would serve it, "Use my … sign-in in this session" puts it in: their own
/// tap, armed like Allow (600 ms after it shows, the app in front). Where
/// they have none, the sign-in is made on the web (the guided sign-in isn't
/// the app's), or on this tile in a terminal.
struct AgentSigninWait: View {
    let model: AgentScreenModel
    /// The session's device sign-in (Codex: Sign in with ChatGPT), where it offers one.
    var device: (() -> Void)? = nil
    /// The tile's own sign-in, in a terminal (the app's existing one).
    let signInHere: () -> Void
    @State private var arming = AgentArming()
    @Environment(\.scenePhase) private var phase
    @Environment(SceneModel.self) private var scene: SceneModel?

    /// The web's words on the card of a session the agent started.
    static let held = "Your workspace agent started this session and reads what it prints: a sign-in goes into it only when you choose it here. A brief you approved for it that it couldn't take signed out is sent once it is signed in."
    /// The app's: where a sign-in is made when none is saved (D340: in
    /// Settings → Sign-ins — once saved it is offered here).
    static let onWeb = "Save a sign-in in Settings → Sign-ins and it is offered here, or open this session on the web: a sign-in made on its card there goes into it."
    static let trustOnWeb = "Whether you trust this tile's source is answered on the web, on this session's card."

    var body: some View {
        let m = model
        let name = m.provider?.name ?? StartWords.providerNames[m.providerID ?? ""] ?? m.providerID ?? ""
        let row = StartWords.signinRow(id: m.sessionID ?? "", tile: m.cwd ?? "", provider: m.providerID ?? "", providerName: m.provider?.name ?? "")
        VStack(alignment: .leading, spacing: 8) {
            Label { Text(verbatim: row.title).font(.subheadline.weight(.semibold)) } icon: { Image(systemName: "person.badge.key") }
                .accessibilityIdentifier("agent-signin-wait")
            AgentChipFlow(spacing: 10) {
                ForEach(Array((row.chips + row.parts).enumerated()), id: \.offset) { _, p in
                    Text(verbatim: p).font(.caption).foregroundStyle(XbinColor.muted)
                }
            }
            Text(verbatim: Self.held).font(.footnote).fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("agent-signin-held")
            if let sg = m.usableSignIn {
                if m.signInHere.map({ $0.inject }) ?? true {
                    Button { if arming.armed { Task { await m.useSignIn(sg) } } } label: {
                        Text(verbatim: "Use my \(sg.name) sign-in in this session").frame(maxWidth: .infinity, minHeight: 44)
                    }
                    .xbinPrimary()
                    .disabled(!arming.armed || m.restarting)
                    .accessibilityHint(arming.armed ? Text(verbatim: "") : Text("Available in a moment"))
                    .accessibilityIdentifier("agent-signin-use")
                    .onAppear { arming.arm(settle: 0.4) }
                } else if m.signInHere?.trust == true {
                    Text(verbatim: "On this tile xbin asks first whether you trust its source. \(Self.trustOnWeb)").font(.footnote)
                        .accessibilityIdentifier("agent-signin-trust")
                } else {
                    Text(verbatim: "\(sg.name) can't go into this session: \(m.signInHere?.why ?? "")").font(.footnote)
                        .accessibilityIdentifier("agent-signin-not-here")
                }
            } else {
                // the session's own sign-in, one tap, where it offers one (the web's card: device first)
                if let d = m.deviceSignin, let device {
                    Button(action: device) { Text(verbatim: d.label.isEmpty ? "Sign in" : d.label).frame(maxWidth: .infinity, minHeight: 44) }
                        .xbinPrimary()
                        .accessibilityIdentifier("device-signin-wait")
                    Text(verbatim: DeviceSignInWords.whereWords(name)).font(.footnote).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let stale = m.staleSignIn {
                    // the default that can't serve any more: said, never offered (the web's card's words)
                    Text(verbatim: stale.refusedAt != nil ? "\(name) refused your saved sign-in \(stale.name) when a session last used it: sign in again. The new one becomes your default."
                         : "Your saved sign-in \(stale.name) expired: sign in again.").font(.footnote)
                        .accessibilityIdentifier("agent-signin-stale")
                }
                Text(verbatim: Self.onWeb).font(.footnote).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("agent-signin-on-web")
                // straight to this coding agent's sign-ins (D340); the card reads them again once one is saved
                if let p = m.providerID, !p.isEmpty {
                    Button("Save a sign-in in Settings") { scene?.openSettings(.signIns(p)) }
                        .xbinSecondary()
                        .accessibilityIdentifier("agent-signin-settings")
                }
                if m.signInCommand != nil {
                    Button("Sign in on this tile", action: signInHere).xbinSecondary()
                    Text(AgentSignInWords.tileOnly).font(.footnote).foregroundStyle(.secondary)
                    if m.homeIsFresh { Text(AgentSignInWords.freshHome).font(.footnote) }
                }
            }
            if let p = m.signInProblem {
                Label { Text(verbatim: p) } icon: { Image(systemName: "exclamationmark.octagon") }
                    .font(.footnote).foregroundStyle(XbinColor.danger)
                    .accessibilityIdentifier("agent-signin-problem")
            }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(XbinColor.warnBackground)
        .onChange(of: phase) { _, p in if p == .active { arming.arm() } else { arming.disarm() } }
        .onChange(of: m.usableSignIn?.id) { _, _ in arming.arm() }
        // a sign-in saved or changed in Settings (D340): what this card offers, read again
        .onChange(of: m.workspace.codingAgentsChanged) { _, _ in Task { await m.loadSignIns() } }
        .task(id: m.sessionID) { if m.usableSignIn == nil, m.signInHere == nil { await m.loadSignIns() } }
    }
}

/// A draft that came from the workspace agent's view (D233): what a model
/// wrote, so the app says whose it is — "Suggested by your agent's page —
/// not your words" — wherever it shows it, until the person edits it or
/// presses Send. Nothing sends it.
struct AgentSuggestedDraft: View {
    let model: AgentScreenModel
    /// The launcher has no composer yet: the text itself shows here.
    var showsText = false

    var body: some View {
        if model.suggestionShown {
            VStack(alignment: .leading, spacing: 4) {
                Label {
                    Text(verbatim: AgentBridge.draftLabel).font(.caption.weight(.bold))
                } icon: {
                    Image(systemName: "exclamationmark.bubble").font(.caption)
                }
                .foregroundStyle(XbinColor.warn)
                if showsText {
                    Text(verbatim: model.draft).font(.callout).lineLimit(8).frame(maxWidth: .infinity, alignment: .leading)
                        .padding(8).background(XbinColor.surface2, in: .xbinPlate)
                }
                Text(verbatim: AgentBridge.draftNote).font(.caption).foregroundStyle(XbinColor.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(XbinColor.warnBackground)
            .overlay(alignment: .leading) { Rectangle().fill(XbinColor.warn).frame(width: 3) }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("agent-draft-suggested")
        }
    }
}

/// No session yet: pick the agent (created eagerly), or resume one from
/// history (D75).
struct AgentLauncher: View {
    let model: AgentScreenModel

    var body: some View {
        List {
            if model.cwd == nil {
                Text("Open an agent from a tile (its menu → Agent here).").foregroundStyle(.secondary)
            }
            if model.suggestionShown {
                // what waits for the session picked below — shown, never sent by being handed over
                Section { AgentSuggestedDraft(model: model, showsText: true).listRowInsets(EdgeInsets()) }
            }
            Section("Start") {
                ForEach(model.offered) { p in
                    Button {
                        Task { await model.create(provider: p.id) }
                    } label: {
                        Label { Text(verbatim: p.name) } icon: { Image(systemName: XbinGlyphs.symbol("agent")) }
                    }
                    .disabled(model.starting || model.cwd == nil)
                    .accessibilityIdentifier("agent-start:\(p.id)")
                }
                // the ones the person hid (D340): named, and the way to the setting
                HiddenAgentsLine(names: model.hiddenNames, allHidden: model.offered.isEmpty && !model.hiddenNames.isEmpty)
                // the ones that can't start here, each with xbind's reason (D229, D342: xbin Agent without a model)
                ForEach(model.notOffered, id: \.self) { line in
                    Text(verbatim: line).font(.footnote).foregroundStyle(XbinColor.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityIdentifier("agent-not-offered")
                }
            }
            if !model.history.isEmpty {
                Section("Resume") {
                    ForEach(model.history) { h in
                        Button {
                            Task { await model.create(provider: h.provider, resume: h.id) }
                        } label: {
                            VStack(alignment: .leading) {
                                Text(verbatim: h.name.isEmpty ? h.preview : h.name).lineLimit(2)
                                FactsRow([h.provider, "\(h.turns) turn\(h.turns == 1 ? "" : "s")"]).font(.caption).foregroundStyle(.secondary)
                                // a resume xbind would refuse (D271): its words, and nothing to tap — the coding agent's own
                                // copy of the conversation isn't in the home a session gets now
                                if !h.resumeGone.isEmpty {
                                    Text(verbatim: "Can't be resumed: \(h.resumeGone)").font(.caption).foregroundStyle(XbinColor.warn)
                                        .fixedSize(horizontal: false, vertical: true)
                                        .accessibilityIdentifier("agent-resume-gone")
                                }
                            }
                        }
                        .disabled(!h.resumable || model.starting)
                    }
                }
            }
            if let e = model.error {
                // a start xbind refused, in its words (a limit: which, whose, what to do — D320): whole, selectable
                Section {
                    Text(verbatim: e).foregroundStyle(XbinColor.danger)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                        .accessibilityIdentifier("agent-start-error")
                }
            }
        }
        .overlay { if model.starting { ProgressView() } }
        .onChange(of: model.workspace.codingAgentsChanged) { _, _ in Task { await model.reloadOffer() } }
    }
}

/// A message held for the running turn's end (D197), over the composer:
/// what it says (a preview), and × to take it back into the composer.
struct QueuedChip: View {
    let item: QueuedMessage
    let onTakeBack: @MainActor () -> Void

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: XbinIcons.UI.queued).font(.caption).foregroundStyle(XbinColor.muted)
            Text(verbatim: item.text.isEmpty ? item.files.joined(separator: ", ") : item.text)
                .font(.footnote).lineLimit(1).truncationMode(.tail).frame(maxWidth: 220, alignment: .leading)
            Button(action: onTakeBack) {
                Image(systemName: "xmark").font(.caption2.weight(.bold)).foregroundStyle(XbinColor.muted)
                    .frame(width: 22, height: 22).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Take back")
        }
        .padding(.leading, 10)
        .padding(.trailing, 4)
        .padding(.vertical, 4)
        .background(XbinColor.surface, in: .xbinPlate)
        .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: "Queued: " + item.text))
        .accessibilityIdentifier("queued-chip")
    }
}

/// A conversation before its last words are there (D416): the house's grey
/// layout (D313) where they will be, at the list's end — a message's lines,
/// two calls, the closing line. Still, no spinner and no working mark.
struct AgentFirstWords: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Spacer(minLength: 0)
            VStack(alignment: .leading, spacing: 8) {
                line(0.3, 8)
                line(1, 10)
                line(0.92, 10)
                line(0.62, 10)
            }
            ForEach(0..<2, id: \.self) { _ in
                RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1).frame(height: 42)
                    .overlay(alignment: .leading) { line(0.4, 10).padding(.horizontal, 14) }
            }
            line(0.5, 10)
        }
        .padding(.horizontal, 16)
        .padding(.bottom, 24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .allowsHitTesting(false)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: MediaWords.loading))
        .accessibilityIdentifier("agent-first-words")
    }

    private func line(_ share: CGFloat, _ height: CGFloat) -> some View {
        GeometryReader { g in Rectangle().fill(XbinColor.fill).frame(width: g.size.width * share) }.frame(height: height)
    }
}

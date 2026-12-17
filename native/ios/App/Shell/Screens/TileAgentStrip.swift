import SwiftUI
import UIKit
import XbinCore
import XbinRenderer
import XbinTerm

/// A tile says that a coding agent is working on it (D301): on the tile's
/// screen, a strip of the app's chrome along the bottom edge — under the
/// tile's page or native view, never over it (the tile is that much
/// shorter while it shows, and the tile can't draw in it) — saying what one
/// of the person's own coding agents is doing there, by the web's rule
/// (XbinTerm's ``TileAgentNote``): the coding agent's name, its state in
/// words, "started by your workspace agent", its last line when there is
/// room, how many have something to say, the button that opens the session
/// — the app's agent screen for it, as the Needs-you inbox and the
/// workspace agent's cards open one — and ×, which hides it in that state.
/// Nothing at all while there is nothing to say.
struct TileAgentStrip: View {
    let workspace: WorkspaceModel
    let tile: TileInfo

    @State private var viewer = UUID()
    /// The tile's saves held while an agent works on it (D344), read while
    /// an agent session of the person's is on the tile.
    @State private var hold: TileHoldModel?
    @Environment(WorkspaceNav.self) private var nav
    /// The tile's panel is in front, the app active: the last line is
    /// asked for only then.
    @Environment(\.panelActive) private var panelActive
    @Environment(\.scenePhase) private var phase

    var body: some View {
        let note = workspace.agentNote(for: tile.path)
        let shown = note.shown
        let visible = panelActive && phase == .active
        VStack(spacing: 0) {
            // (always there: the strip's appearing is the screen's, not the note's)
            Color.clear.frame(height: 0)
            // "Reload held" and Reload now: the page doesn't reload while the agent works (D344)
            if let hold { TileHoldBar(model: hold) }
            if let shown {
                let name = note.name(shown.session.provider)
                TileAgentStripRow(shown: shown, name: name, tileName: tile.title, open: {
                    note.opened(shown.session.id)
                    workspace.open(.agent(cwd: tile.path, session: shown.session.id), in: nav)
                }, dismiss: {
                    note.dismiss(shown.session.id)
                })
                .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .frame(maxWidth: .infinity)
        .animation(.snappy, value: shown?.session.id)
        .onAppear { note.attach(viewer, visible: visible) }
        .onDisappear { note.detach(viewer) }
        .onChange(of: visible) { _, now in note.setVisible(viewer, now) }
        // the session list loaded after the strip appeared (a launch straight into the tile)
        .onChange(of: workspace.tileSessions[tile.path]?.agents ?? 0) { _, n in note.agentsListed(n) }
        .task(id: (workspace.tileSessions[tile.path]?.agents ?? 0) > 0) {
            guard (workspace.tileSessions[tile.path]?.agents ?? 0) > 0 else { hold = nil; return }
            let h = TileHoldModel(tile: tile.path, workspace: workspace)
            hold = h
            await h.load()
            await h.follow()
        }
        // VoiceOver hears the note when it comes or says something new (the
        // web's live region): the name and the words.
        .onChange(of: shown.map { "\($0.session.id) \($0.state.rawValue)" }, initial: true) { _, now in
            guard now != nil, visible, let shown else { return }
            TileAgentStripRow.announce("\(note.name(shown.session.provider)) \(shown.state.words.word)")
        }
    }
}

/// The strip's row: one line of words and the buttons, a second line for
/// who started it and its last line; at accessibility text sizes the words
/// wrap and the buttons go under them.
struct TileAgentStripRow: View {
    let shown: TileAgentNoteStore.Shown
    let name: String
    let tileName: String
    let open: () -> Void
    let dismiss: () -> Void

    @Environment(\.dynamicTypeSize) private var typeSize
    @ScaledMetric(relativeTo: .subheadline) private var minHeight: CGFloat = 48

    var body: some View {
        let state = shown.state
        let words = state.words
        Group {
            if typeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 6) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        mark(state)
                        Text("\(Text(verbatim: name).fontWeight(.semibold)) \(Text(verbatim: words.word).foregroundStyle(tone(state)))")
                            .font(.footnote)
                    }
                    secondary(lines: 3)
                    HStack(spacing: 8) {
                        countChip
                        Spacer(minLength: 0)
                        openButton(words)
                        dismissButton
                    }
                }
                .padding(.vertical, 8)
            } else {
                HStack(spacing: 10) {
                    mark(state)
                    VStack(alignment: .leading, spacing: 1) {
                        // the name and the state stay; where there is little room the name shortens and the state says
                        // its short word (the web's narrow strip)
                        ViewThatFits(in: .horizontal) {
                            HStack(spacing: 6) {
                                Text(verbatim: name).fontWeight(.semibold).fixedSize()
                                Text(verbatim: words.word).foregroundStyle(tone(state)).fixedSize()
                            }
                            HStack(spacing: 6) {
                                Text(verbatim: name).fontWeight(.semibold).lineLimit(1).truncationMode(.tail)
                                // (VoiceOver says the whole words)
                                Text(verbatim: words.short).foregroundStyle(tone(state)).fixedSize()
                                    .accessibilityLabel(Text(verbatim: words.word))
                            }
                        }
                        .font(.footnote)
                        secondary(lines: 1)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    countChip
                    openButton(words)
                    dismissButton
                }
                .padding(.vertical, 4)
            }
        }
        // (× keeps its own 40 pt of room on a line; at the largest sizes it sits on the buttons' row, off the edge)
        .padding(.leading, 14).padding(.trailing, typeSize.isAccessibilitySize ? 14 : 4)
        .frame(maxWidth: .infinity, minHeight: minHeight, alignment: .leading)
        .background(state.needsYou ? XbinColor.warnBackground : XbinColor.surface, ignoresSafeAreaEdges: .bottom)
        .overlay(alignment: .top) { Rectangle().fill(XbinColor.border).frame(height: 1).accessibilityHidden(true) }
        .overlay(alignment: .top) { if state == .working { WorkingLine() } }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("agent-note")
    }

    /// Who started it and its last line, each its own element: the origin
    /// first, the line where there is room.
    @ViewBuilder private func secondary(lines: Int) -> some View {
        let s = shown.session
        let origin = s.startedByAgent ? TileAgentNote.originWords : ""
        let last = s.last.trimmingCharacters(in: .whitespacesAndNewlines)
        let originText = Text(verbatim: origin).foregroundStyle(shown.state.needsYou ? XbinColor.muted : XbinColor.subtle)
        let lastText = Text(verbatim: last).foregroundStyle(XbinColor.muted)
        if !origin.isEmpty || !last.isEmpty {
            Group {
                if lines > 1 {
                    VStack(alignment: .leading, spacing: 2) {
                        if !origin.isEmpty { originText }
                        if !last.isEmpty { lastText.lineLimit(lines) }
                    }
                } else if origin.isEmpty {
                    lastText.lineLimit(1).truncationMode(.tail)
                } else if last.isEmpty {
                    originText.lineLimit(1).truncationMode(.tail)
                } else {
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 8) {
                            originText.fixedSize()
                            lastText.lineLimit(1).truncationMode(.tail).frame(minWidth: 72, idealWidth: 72, maxWidth: .infinity, alignment: .leading)
                        }
                        originText.lineLimit(1).truncationMode(.tail)
                    }
                }
            }
            .font(.caption)
        }
    }

    @ViewBuilder private func mark(_ state: AgentNoteState) -> some View {
        Group {
            switch state {
            case .working: WorkingMark(size: 9)
            case .answer, .signin: Image(systemName: "bell.fill").foregroundStyle(XbinColor.warn)
            case .error: Image(systemName: XbinGlyphs.symbol("error")).foregroundStyle(XbinColor.danger)
            case .finished: Image(systemName: XbinGlyphs.symbol("ok")).foregroundStyle(XbinColor.ok)
            }
        }
        .font(.subheadline.weight(.semibold))
        .frame(width: 18)
        .accessibilityHidden(true)
    }

    private func tone(_ state: AgentNoteState) -> Color {
        switch state.words.tone {
        case .warn: return XbinColor.warn
        case .danger: return XbinColor.danger
        case .ok, .work: return XbinColor.muted
        }
    }

    @ViewBuilder private var countChip: some View {
        if shown.count > 1 {
            Text(verbatim: "\(shown.count) agents")
                .font(.caption.monospacedDigit()).foregroundStyle(XbinColor.muted)
                .padding(.horizontal, 6).padding(.vertical, 2)
                .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
                .fixedSize()
        }
    }

    @ViewBuilder private func openButton(_ words: AgentNoteWords) -> some View {
        let label = Text(verbatim: words.button).font(.subheadline.weight(shown.state.needsYou ? .semibold : .regular))
        Group {
            if shown.state.needsYou {
                Button(action: open) { label }.xbinPrimary()
            } else {
                Button(action: open) { label }.xbinSecondary()
            }
        }
        .fixedSize()
        // "Answer Claude Code on Notes", "Sign in to Claude Code on Notes"
        .accessibilityLabel(Text(verbatim: "\(words.verb) \(name) on \(tileName)"))
        .accessibilityIdentifier("agent-note-open")
    }

    private var dismissButton: some View {
        Button(action: dismiss) {
            Image(systemName: "xmark").font(.footnote.weight(.semibold)).foregroundStyle(XbinColor.muted)
                .frame(width: 40, height: 44).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(verbatim: "Dismiss the note about \(name) on \(tileName)"))
        .accessibilityIdentifier("agent-note-dismiss")
    }

    /// VoiceOver says it (a polite announcement).
    static func announce(_ text: String) {
        AccessibilityNotification.Announcement(text).post()
    }
}

/// Something works on it: a small square in the agents' colour whose fill
/// breathes (the web's .an-pulse); filled and still under Reduce Motion.
/// The strip's mark and the Home rows' and cards' session badge.
struct WorkingMark: View {
    var size: CGFloat = 8
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var lit = false

    /// The UI tests (Debug's -XbinUITesting) see it still: XCUITest waits
    /// for the app to idle before every step, and a repeating animation
    /// never does (the terminal's caret, TerminalController.uiTesting).
    static var held: Bool {
        #if DEBUG
        return UserDefaults.standard.bool(forKey: "XbinUITesting")
        #else
        return false
        #endif
    }

    var body: some View {
        let still = reduceMotion || Self.held
        Rectangle()
            .fill(XbinColor.partAgent.opacity(still || lit ? 1 : 0))
            .overlay(Rectangle().strokeBorder(XbinColor.partAgent, lineWidth: 1))
            .frame(width: size, height: size)
            .onAppear {
                guard !still else { return }
                withAnimation(.easeInOut(duration: 0.8).repeatForever(autoreverses: true)) { lit = true }
            }
            .accessibilityHidden(true)
    }
}

/// The working strip's top edge: a line in the agents' colour that keeps
/// moving along it (the web's: the one thing on a tile whose page hasn't
/// changed yet that says something is being done to it); a still line
/// under Reduce Motion. The one "working" mark (D313) — in the accent where
/// the work isn't a coding agent's (a backend building, a refresh: D348).
struct WorkingLine: View {
    var color: Color = XbinColor.partAgent
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var going = false

    var body: some View {
        GeometryReader { g in
            if reduceMotion || WorkingMark.held {
                Rectangle().fill(color.opacity(0.6)).frame(height: 2)
            } else {
                Rectangle().fill(color)
                    .frame(width: g.size.width * 0.3, height: 2)
                    .offset(x: going ? g.size.width : -g.size.width * 0.3)
                    .onAppear {
                        withAnimation(.easeInOut(duration: 2.2).repeatForever(autoreverses: false)) { going = true }
                    }
            }
        }
        .frame(height: 2)
        .clipped()
        .accessibilityHidden(true)
    }
}

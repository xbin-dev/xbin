import SwiftUI

/// What hosts terminal and agent views as tabs: a tile's sessions screen
/// (D132, TileWorkspaceScreen's model).
@MainActor
protocol SessionTabHost: AnyObject {
    /// The tab's view shows session `id` (a new shell's arrives with its
    /// session frame; a shell restarted in place gets another).
    func tab(_ key: String, showsSession id: String)
    /// The tab's view's own title changed (a shell's OSC title, an agent
    /// session's title).
    func tab(_ key: String, title: String)
    /// Shows another session of the tile in its tab (a sub-agent's card's
    /// Open, D345): whether the screen has it.
    func showSession(_ id: String) -> Bool
    /// The tab's view starts a session in the place of the one it shows
    /// (/clear), or has: until the tab is that one's, a listing that has it
    /// already makes no tab for it.
    func tab(_ key: String, startsAnother: Bool)
}

/// A terminal or agent hosted as a tab of a tile's sessions screen rather
/// than as a screen of its own. The screen hands the view one in the
/// environment (`\.sessionTab`); the view tells the screen what it shows.
/// Hidden tabs stay mounted, like the web window's hidden panes; the tab in
/// front gets `\.panelActive` (the keyboard, VoiceOver) and puts its items
/// in the bar.
@MainActor
final class SessionTabLink {
    let key: String
    weak var host: (any SessionTabHost)?

    init(key: String, host: any SessionTabHost) {
        self.key = key
        self.host = host
    }

    /// The conversation's last page is on screen, or it had its time (D416):
    /// what else the sessions screen asks for doesn't stand before it.
    private var opened = false
    private var waiting: [Int: CheckedContinuation<Void, Never>] = [:]

    func hasOpened() {
        opened = true
        for c in waiting.values { c.resume() }
        waiting = [:]
    }

    /// Returns once it has, after four seconds all the same.
    func untilOpened() async {
        guard !opened else { return }
        let n = waiting.count
        let late = Task { [weak self] in
            try? await Task.sleep(for: .seconds(4))
            if !Task.isCancelled { self?.hasOpened() }
        }
        await withCheckedContinuation { waiting[n] = $0 }
        late.cancel()
    }

    func shows(session id: String) { host?.tab(key, showsSession: id) }
    func startsAnother(_ on: Bool) { host?.tab(key, startsAnother: on) }
    func titled(_ title: String) { host?.tab(key, title: title) }
    /// Another session of the tile in front, in its tab (false: not here).
    func show(other id: String) -> Bool { host?.showSession(id) ?? false }
}

private struct SessionTabKey: EnvironmentKey {
    static let defaultValue: SessionTabLink? = nil
}

extension EnvironmentValues {
    /// The tab a terminal or agent view is hosted as (nil: a screen of its
    /// own, as before).
    var sessionTab: SessionTabLink? {
        get { self[SessionTabKey.self] }
        set { self[SessionTabKey.self] = newValue }
    }
}

/// A terminal's or agent's title: the navigation title of a screen of its
/// own; hosted as a tab, told to the sessions screen instead, which shows
/// the title of the tab in front (every mounted tab setting one would
/// fight over the bar).
struct SessionTitle: ViewModifier {
    let title: String
    @Environment(\.sessionTab) private var tab

    func body(content: Content) -> some View {
        if let tab {
            content.onChange(of: title, initial: true) { _, t in tab.titled(t) }
        } else {
            content.navigationTitle(Text(verbatim: title))
        }
    }
}

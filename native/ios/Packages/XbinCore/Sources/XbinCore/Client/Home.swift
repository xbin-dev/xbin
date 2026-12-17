import Foundation

// The app's Home (plans/native.md §4, D125; D348): the first level lists
// the app's OWN screens — mobile screens, never the web's — by section as
// the web sidebar groups them:
//
// - **Mine**: the person's mobile screens (the `layout` pref's screens with
//   `mode: "mobile"`), inside the personal folders filing them (`#mobile:<id>`;
//   an org's mobile screen filed there by `#orgscreen:<id>`); the rest at
//   the section's top.
// - **one per org** (named from `whoami.orgs`): the org's mobile screens
//   (`orgMobile`), inside the org's shared folder set when it files them.
//
// Web screens and the workspace's seed screen are not on Home: they are
// what "From a web screen…" copies (``webScreens``). After the update a
// person has no mobile screen, and Home says so. A screen lists the tiles
// the person can see (the catalog), in its cards' order. Folders that hold
// no screen stay out: tiles are found by search and "All tiles".

public struct HomeModel: Sendable, Equatable {
    public struct Folder: Sendable, Equatable, Identifiable {
        public var id: String
        public var name: String
        /// The folder's emoji, as the web sidebar shows it (nil: none).
        public var icon: String?
        public var screens: [ScreenInfo]
        public var children: [Folder]
    }

    public struct Section: Sendable, Equatable, Identifiable {
        /// `mine`, `org:<id>`.
        public var id: String
        public var title: String
        public var folders: [Folder]
        /// Screens not in any of the section's folders.
        public var screens: [ScreenInfo]
    }

    /// The workspace default screen's id (it has none of its own).
    public static let defaultScreenID = "default"

    public var sections: [Section]
    /// Every mobile screen once, in Home's order (Mine, then orgs).
    public var screens: [ScreenInfo]
    /// The web screens a mobile one may be copied from ("From a web
    /// screen…"): the person's, the orgs', and the workspace default while
    /// the person has none of their own (what their web shell then shows).
    public var webScreens: [ScreenInfo]

    public init(sections: [Section] = [], screens: [ScreenInfo] = [], webScreens: [ScreenInfo] = []) {
        self.sections = sections
        self.screens = screens
        self.webScreens = webScreens
    }

    public init(catalog: Catalog, layout: PersonalLayout, shared: SharedScreens, whoami: Whoami?) {
        let visible = Set(catalog.listed.map(\.path))
        func seen(_ s: ScreenInfo) -> ScreenInfo {
            var s = s
            s.tiles = s.tiles.filter { visible.contains($0) }
            s.cards = s.cards.filter { visible.contains($0.path) }
            return s
        }
        // A mobile screen keeps every card placed on it: one whose tile is
        // switched off, or gone (or not shared with the person), is drawn as
        // what it is (MobileCardKind), never dropped from the screen.
        let personal = layout.mobile
        let org = shared.orgMobile
        let personalByID = Dictionary(personal.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        let orgByID = Dictionary(org.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })

        /// The screen an item names, if it names one that exists.
        func resolve(_ item: String, personalItems: Bool) -> ScreenInfo? {
            if item.hasPrefix("#orgscreen:") { return orgByID[String(item.dropFirst("#orgscreen:".count))] }
            if item.hasPrefix(MobileLayout.folderPrefix) {
                let id = String(item.dropFirst(MobileLayout.folderPrefix.count))
                return personalItems ? personalByID[id] : orgByID[id]
            }
            return nil
        }
        /// The folder tree under `parent`, keeping only folders that hold a
        /// screen (themselves or below); `filed` collects what they hold.
        func tree(_ folders: [FolderInfo], parent: String?, personalItems: Bool, filed: inout Set<String>,
                  depth: Int = 0) -> [Folder] {
            guard depth < 32 else { return [] } // a cycle in hand-edited data
            var out: [Folder] = []
            for f in folders where f.parent == parent {
                var seenHere = Set<String>()
                let screens = f.items.compactMap { resolve($0, personalItems: personalItems) }.filter { seenHere.insert($0.id).inserted }
                let children = tree(folders, parent: f.id, personalItems: personalItems, filed: &filed, depth: depth + 1)
                guard !screens.isEmpty || !children.isEmpty else { continue }
                for s in screens { filed.insert(s.id) }
                out.append(Folder(id: f.id, name: f.name, icon: f.icon, screens: screens, children: children))
            }
            return out
        }

        var sections: [Section] = []
        var all: [ScreenInfo] = []
        func add(_ s: ScreenInfo) { if !all.contains(where: { $0.id == s.id && $0.kind == s.kind }) { all.append(s) } }

        // Mine.
        var filedMine = Set<String>()
        let mineFolders = tree(layout.folders, parent: nil, personalItems: true, filed: &filedMine)
        let mineRoot = personal.filter { !filedMine.contains($0.id) }
        if !mineFolders.isEmpty || !mineRoot.isEmpty {
            sections.append(Section(id: "mine", title: "Mine", folders: mineFolders, screens: mineRoot))
            Self.walk(mineFolders) { add($0) }
            mineRoot.forEach(add)
        }

        // One per org: whoami's order, then any other org with screens.
        var orgIDs = (whoami?.orgs ?? []).map(\.id)
        for s in org { if let o = s.org, !orgIDs.contains(o) { orgIDs.append(o) } }
        let names = Dictionary((whoami?.orgs ?? []).map { ($0.id, $0.displayName) }, uniquingKeysWith: { a, _ in a })
        for id in orgIDs {
            let screens = org.filter { $0.org == id }
            guard !screens.isEmpty else { continue }
            var filed = Set<String>()
            let own = Set(screens.map(\.id))
            let folders = tree(shared.folders["org:\(id)"] ?? [], parent: nil, personalItems: false, filed: &filed)
                .compactMap { Self.keeping($0, own) }
            sections.append(Section(id: "org:\(id)", title: names[id] ?? id, folders: folders,
                                    screens: screens.filter { !filed.contains($0.id) }))
            Self.walk(folders) { add($0) }
            screens.forEach(add)
        }
        self.sections = sections
        self.screens = all

        // What "From a web screen…" offers.
        var web = layout.screens.map(seen) + shared.org.map(seen)
        if layout.screens.isEmpty, let d = shared.workspaceDefault {
            web.insert(seen(ScreenInfo(id: Self.defaultScreenID, name: "Home", kind: .workspaceDefault, tiles: d)), at: 0)
        }
        webScreens = web
    }

    private static func walk(_ folders: [Folder], _ f: (ScreenInfo) -> Void) {
        for d in folders {
            d.screens.forEach(f)
            walk(d.children, f)
        }
    }

    /// `f` with only the screens in `ids` (an org's folder set filing another
    /// org's screen shows it under that org, not here); nil when emptied.
    private static func keeping(_ f: Folder, _ ids: Set<String>) -> Folder? {
        var f = f
        f.screens = f.screens.filter { ids.contains($0.id) }
        f.children = f.children.compactMap { keeping($0, ids) }
        return f.screens.isEmpty && f.children.isEmpty ? nil : f
    }

    public func screen(_ id: String) -> ScreenInfo? { screens.first { $0.id == id } }

    /// Whether the person has any mobile screen (Home's empty state when not).
    public var isEmpty: Bool { screens.isEmpty }

    /// The screen a tile sits on, for where "back" goes from it: `current`
    /// when it's there, else the first screen (Home's order) that has it;
    /// nil (Home) when none does. `tiles` gives a screen's tiles as the
    /// phone shows them (the phone arrangement may add or hide some).
    public func screenID(containing path: String, preferring current: String?,
                         tiles: (ScreenInfo) -> [String] = { $0.tiles }) -> String? {
        if let current, let s = screen(current), tiles(s).contains(path) { return current }
        return screens.first { tiles($0).contains(path) }?.id
    }
}

#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// `tabs style="bar"` that is a tile's whole view, in the app's own stack
// (XbinRenderOptions.hostNavigation). There is one navigation bar, the app's,
// and nothing a screen inside a TabView says of a bar reaches it: a stack of
// the tab's own drew neither a title nor a button (a chat's Move was nowhere,
// 2026-12-25). So the bar of the screen in front is said beside the TabView,
// what a tab's `nav` pushes goes onto the app's stack, over the tabs, and a
// bottom toolbar stands above the tab bar.

/// A tab's content there: its screen, or its `nav`'s.
struct HostedTabPane: View {
    let tab: XbinNode
    /// The tab in front: only its `nav` pushes.
    let current: Bool
    @Environment(\.xbin) private var cx
    @Environment(\.xbinImages) private var images
    @Environment(\.xbinCompact) private var compact

    var body: some View {
        if TabsState.screen(tab) == nil {
            TabPane(tab: tab)
        } else if tab.children[0].type == "nav" {
            HostedNav(node: tab.children[0], carried: CarriedXbinEnvironment(cx: cx, images: images, compact: compact),
                      topSheets: false, tab: true, current: current)
        } else {
            NodeView(node: tab.children[0]).environment(\.xbinNav, XbinNavFlags(inNavigation: true, inTab: true))
        }
    }
}

/// The bar of the screen in front, said for it beside the TabView: a view of
/// its own by screen, so the tabs keep theirs as the bar changes.
struct TabScreenBar: View {
    let tabs: XbinNode

    var body: some View {
        if let screen = TabsState(tabs).current.flatMap(TabsState.screen) {
            Color.clear.modifier(ScreenBar(node: screen, inTab: true)).id(screen.id)
        }
    }
}

/// The search of a screen in a tab opens from the bar: iOS puts the field at
/// the screen's foot, and there it stood under the tabs.
struct TabSearch: ViewModifier {
    let active: Bool

    func body(content: Content) -> some View {
        if active {
            content.searchToolbarBehavior(.minimize)
                .toolbar { DefaultToolbarItem(kind: .search, placement: .topBarTrailing) }
        } else {
            content
        }
    }
}

/// A `toolbar place="bottom"` of a screen in a tab: its items spread out above
/// the tab bar, each on glass as the system's own bar has them, words bare.
struct TabBottomBar: View {
    let items: [XbinNode]

    var body: some View {
        HStack(spacing: 0) {
            ForEach(Array(items.enumerated()), id: \.element.id) { i, item in
                if i > 0 { Spacer(minLength: 8) }
                if item.type == "text" {
                    BarWords(node: item)
                } else {
                    NodeView(node: item).fixedSize()
                        .padding(.horizontal, 12)
                        .frame(minWidth: 44, minHeight: 44)
                        .glassEffect(.regular.interactive(), in: Capsule())
                }
            }
        }
        .environment(\.xbinPlacement, .toolbar)
        .frame(maxWidth: .infinity)
        .padding(.horizontal, 20)
        .padding(.bottom, 8)
        .dynamicTypeSize(...DynamicTypeSize.xxxLarge) // (as the bars)
    }
}
#endif

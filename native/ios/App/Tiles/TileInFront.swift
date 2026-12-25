import SwiftUI
import XbinRenderer

/// Tells a tile's tree whether its panel is the one in front: a panel kept
/// aside has no keys on a hardware keyboard (a button's `shortcut`, D419).
struct TileInFront: ViewModifier {
    @Environment(\.panelActive) private var panelActive

    func body(content: Content) -> some View {
        content.environment(\.xbinInFront, panelActive)
    }
}

import Foundation

// What an agent's conversation is drawn with (D425: the renderer's Chat/Steps.swift, Chat/MessageFoot.swift):
// words that cross-fade in place, a fold whose end is told, a pointer over a message.

public struct ContentTransition: Equatable, Sendable {
    public static let identity = ContentTransition(), opacity = ContentTransition(), interpolate = ContentTransition()
    public static func numericText(countsDown: Bool = false) -> ContentTransition { ContentTransition() }
    public static func symbolEffect(_ effect: ReplaceSymbolEffect) -> ContentTransition { ContentTransition() }
}
public struct ReplaceSymbolEffect: Sendable {}
extension ReplaceSymbolEffect { public static var replace: ReplaceSymbolEffect { ReplaceSymbolEffect() } }

extension Animation {
    public static func easeOut(duration: TimeInterval) -> Animation { Animation() }
}
extension AnyTransition {
    public static func scale(scale: CGFloat, anchor: UnitPoint = .center) -> AnyTransition { AnyTransition() }
}
extension View {
    public func contentTransition(_ transition: ContentTransition) -> some View { _V(self) }
    public func onHover(perform action: @escaping (Bool) -> Void) -> some View { _V(self) }
}
public struct HoverEffect: Sendable { public static let automatic = HoverEffect(), highlight = HoverEffect(), lift = HoverEffect() }
extension View { public func hoverEffect(_ effect: HoverEffect = .automatic) -> some View { _V(self) } }
public enum AnimationCompletionCriteria: Sendable { case logicallyComplete, removed }
public func withAnimation<Result>(_ animation: Animation? = .default, completionCriteria: AnimationCompletionCriteria = .logicallyComplete,
                                  _ body: () throws -> Result, completion: @escaping () -> Void) rethrows -> Result { try body() }
extension View { public func toolbarVisibility(_ visibility: Visibility, for bars: ToolbarPlacement...) -> some View { _V(self) } }

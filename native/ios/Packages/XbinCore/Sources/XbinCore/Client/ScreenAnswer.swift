import Foundation

/// The answer of a screen that isn't the app's (the system's list of
/// contacts, D419): what it said, or `otherwise` once it has gone without a
/// word. Such a screen may be swiped away and not tell, go with the screen
/// under it, or never have come up; whoever asked must hear all the same, or
/// the button that asked stays dead.
@MainActor
public final class ScreenAnswer<Value: Sendable> {
    private var said: Value?
    private let otherwise: Value

    public init(otherwise: Value) { self.otherwise = otherwise }

    /// What was chosen; the first word counts.
    public func say(_ v: Value) { if said == nil { said = v } }

    /// Waits for it: until something is said, or the screen has gone —
    /// `isUp` false `patience` times running, for one may go first and speak
    /// just after — or hasn't come up in `start` looks (a system's screen is
    /// another process: the list of contacts took 2.2 s the first time).
    public func wait(every pause: Duration = .milliseconds(100), start: Int = 100, patience: Int = 5, isUp: @MainActor () -> Bool) async -> Value {
        var seen = false, away = 0
        while said == nil, away < (seen ? patience : start), !Task.isCancelled {
            if isUp() { (seen, away) = (true, 0) } else { away += 1 }
            try? await Task.sleep(for: pause)
        }
        return said ?? otherwise
    }

    /// Until `isUp` is false, `most` looks at the most: what comes next is
    /// shown over what was under it.
    public static func gone(every pause: Duration = .milliseconds(50), most: Int = 60, isUp: @MainActor () -> Bool) async {
        for _ in 0..<most where isUp() { try? await Task.sleep(for: pause) }
    }
}

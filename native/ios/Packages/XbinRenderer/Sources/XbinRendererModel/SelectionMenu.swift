import Foundation
import XbinCore

/// An item of a tile's own in the menu over selected words (`selectionMenu`
/// on `text`, `markdown`, `message` and `canvas`, D419): Quote, Make a task.
public struct SelectionItem: Sendable, Hashable, Identifiable {
    public let id: String
    public let label: String
    /// An icon name of the vocabulary.
    public let icon: String?

    public init(id: String, label: String, icon: String? = nil) {
        self.id = id
        self.label = label
        self.icon = icon
    }
}

public enum SelectionMenu {
    /// How many items a tile has in the menu.
    public static let most = 4
    /// The longest selection reported, in UTF-16 units.
    public static let longest = 20_000

    /// A node's `selectionMenu`: the items with an id and a label, the first four.
    public static func items(_ p: Props) -> [SelectionItem] {
        p.objects("selectionMenu").compactMap { o in
            guard let id = Props.text(o["id"]), !id.isEmpty, let label = Props.text(o["label"]), !label.isEmpty else { return nil }
            return SelectionItem(id: id, label: label, icon: Props.text(o["icon"]))
        }
        .prefix(most).map { $0 }
    }

    /// The words as they are reported: at most ``longest`` units, never half a character.
    public static func clip(_ s: String) -> String {
        guard s.utf16.count > longest else { return s }
        let end = s.utf16.index(s.startIndex, offsetBy: longest)
        return String(s[..<s.rangeOfComposedCharacterSequence(at: end).lowerBound])
    }

    /// The payload of `selection`.
    public static func payload(_ id: String, _ text: String) -> JSONValue {
        ["id": .string(id), "text": .string(clip(text))]
    }
}

import SwiftUI
import XbinCore
import XbinRenderer

/// A mobile screen being edited (D348): its cards in order, each with its
/// size — what Done (or leaving the screen) writes, by the protocol page's
/// rules (WorkspaceModel.saveCards).
@MainActor
@Observable
final class MobileScreenEditor {
    let screen: ScreenInfo
    var cards: [MobileCard]
    /// Shown as a list (the accessible path) instead of the grid.
    var asList = false

    init(screen: ScreenInfo, cards: [MobileCard]) {
        self.screen = screen
        self.cards = cards
    }

    func index(_ path: String) -> Int? { cards.firstIndex { $0.path == path } }

    func move(_ path: String, to target: Int) {
        guard let i = index(path) else { return }
        let c = cards.remove(at: i)
        cards.insert(c, at: min(max(0, target), cards.count))
    }

    func move(_ path: String, by delta: Int) {
        guard let i = index(path) else { return }
        move(path, to: i + delta)
    }

    func remove(_ path: String) { cards.removeAll { $0.path == path } }

    func add(_ path: String, size: CardSpan) {
        guard index(path) == nil else { return }
        cards.append(MobileCard(path: path, size: size))
    }

    func setSize(_ path: String, _ size: CardSpan) {
        if let i = index(path) { cards[i].size = size }
    }
}

/// The accessible way to edit a screen (D348): its cards as a list — drag
/// to reorder, each card's columns and rows by steppers, remove — with
/// VoiceOver actions on every row.
struct ScreenListEditor: View {
    let workspace: WorkspaceModel
    @Bindable var editor: MobileScreenEditor
    let columns: Int

    var body: some View {
        List {
            Section {
                ForEach(editor.cards) { c in row(c) }
                    .onMove { from, to in
                        guard let f = from.first else { return }
                        let path = editor.cards[f].path
                        editor.move(path, to: to > f ? to - 1 : to)
                    }
            } header: {
                Text("Cards")
            } footer: {
                Text("Drag to reorder. A card's size is in columns and rows of the grid; the tile may limit it.")
            }
        }
        .environment(\.editMode, .constant(.active))
    }

    private func row(_ c: MobileCard) -> some View {
        let title = workspace.tile(c.path)?.title ?? TileInfo.humanize(c.path)
        let size = workspace.cardSize(c)
        let p = workspace.tile(c.path)?.mobile?.card
        return VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 10) {
                Button { withAnimation { editor.remove(c.path) } } label: {
                    Image(systemName: "minus.circle.fill").symbolRenderingMode(.palette).foregroundStyle(.white, .red).font(.title3)
                }
                .buttonStyle(.borderless)
                .accessibilityLabel(Text("Remove \(title)"))
                Text(verbatim: title).lineLimit(1)
                Spacer(minLength: 4)
            }
            stepper("Columns", value: "\(size.span)", label: "Columns of \(title)",
                    up: { editor.setSize(c.path, MobileGrid.resized(size, dSpan: 1, proposal: p, columns: MobileGrid.maxSpan)) },
                    down: { editor.setSize(c.path, MobileGrid.resized(size, dSpan: -1, proposal: p, columns: MobileGrid.maxSpan)) })
            stepper("Rows", value: size.rows.map { "\($0)" } ?? "auto", label: "Rows of \(title)",
                    up: { editor.setSize(c.path, MobileGrid.resized(size, dRows: 1, proposal: p, columns: MobileGrid.maxSpan)) },
                    down: { editor.setSize(c.path, MobileGrid.resized(size, dRows: -1, proposal: p, columns: MobileGrid.maxSpan)) })
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: "\(title), \(CardSizeWords.words(size))"))
        .accessibilityIdentifier("edit-row:\(c.path)")
    }
}

extension ScreenListEditor {
    /// One of a row's sizes: its word, its value, the stepper.
    fileprivate func stepper(_ word: LocalizedStringKey, value: String, label: String, up: @escaping () -> Void,
                             down: @escaping () -> Void) -> some View {
        HStack(spacing: 8) {
            Text(word).font(.footnote).foregroundStyle(.secondary)
            Spacer(minLength: 4)
            Text(verbatim: value).font(.footnote.monospacedDigit().weight(.semibold))
            Stepper {
                Text(verbatim: label)
            } onIncrement: {
                up()
            } onDecrement: {
                down()
            }
            .labelsHidden()
            .accessibilityValue(Text(verbatim: value))
        }
        .padding(.leading, 34)
    }
}

/// A card's size in words: "2 columns by 3 rows".
enum CardSizeWords {
    static func words(_ s: CardSpan) -> String {
        let cols = s.span == 1 ? "1 column" : "\(s.span) columns"
        guard let r = s.rows else { return "\(cols), as tall as its content" }
        return "\(cols) by \(r == 1 ? "1 row" : "\(r) rows")"
    }
}

/// A screen's name and emoji (D348): the emoji keyboard on a field that
/// keeps one emoji (``ScreenIcon``), the name beside it.
struct ScreenNameSheet: View {
    let title: String
    let name: String
    let icon: String?
    let save: (_ name: String, _ icon: String) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var newName = ""
    @State private var newIcon = ""
    @FocusState private var focused: Bool

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Name", text: $newName)
                        .focused($focused)
                        .submitLabel(.done)
                        .accessibilityIdentifier("screen-name")
                    TextField("Emoji", text: $newIcon)
                        .accessibilityIdentifier("screen-emoji")
                        .onChange(of: newIcon) { _, v in
                            // one emoji: the last one typed or pasted wins; anything else is dropped
                            if !v.isEmpty, !ScreenIcon.isValid(v) {
                                newIcon = v.reversed().map(String.init).first(where: ScreenIcon.isValid) ?? ""
                            }
                        }
                } footer: {
                    Text("One emoji, shown beside the name on Home.")
                }
            }
            .concreteBackground()
            .navigationTitle(Text(verbatim: title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save") {
                        save(newName, newIcon)
                        dismiss()
                    }
                    .fontWeight(.semibold)
                    .disabled(newName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
            .onAppear {
                newName = name
                newIcon = icon ?? ""
                focused = true
            }
        }
        .presentationDetents([.medium])
    }
}

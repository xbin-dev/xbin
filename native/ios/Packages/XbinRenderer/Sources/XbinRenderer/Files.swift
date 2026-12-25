#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

/// `files` (D419): files of the tile's as rows, chips or square thumbnails,
/// each with its kind's icon, its size, how far its upload is, or why it
/// failed. A tap opens one in the system's viewer, at the others beside it
/// (``XbinServices/openFiles``), unless the tile answers `open`; a long press
/// shares, saves or copies it; on an iPad it can be dragged into another app.
struct FilesNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @ScaledMetric(relativeTo: .footnote) private var square: CGFloat = 100

    var body: some View {
        let items = FileItem.list(node.props)
        switch FileItem.Style(node.props) {
        case .list:
            if placement == .list {
                ForEach(items) { row($0, items) } // each its own row of the list
            } else {
                let plate = placement != .card
                VStack(spacing: 0) {
                    ForEach(items) { f in
                        if f.index > 0 { Divider().padding(.leading, plate ? 60 : 48) }
                        row(f, items).padding(.horizontal, plate ? 12 : 0).padding(.vertical, 8)
                    }
                }
                .background(plate ? XbinColor.surface : Color.clear, in: .xbinPlate)
            }
        case .chips:
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) { ForEach(items) { chip($0, items) } }
            }
        case .grid:
            LazyVGrid(columns: [GridItem(.adaptive(minimum: square), spacing: 10, alignment: .top)], alignment: .leading, spacing: 12) {
                ForEach(items) { cell($0, items) }
            }
        }
    }

    private func row(_ f: FileItem, _ all: [FileItem]) -> some View {
        HStack(spacing: 12) {
            opener(f, all) {
                HStack(spacing: 12) {
                    FileFace(file: f, side: 36)
                    VStack(alignment: .leading, spacing: 2) {
                        WrappingText(text: f.name).foregroundStyle(XbinColor.text).lineLimit(2).truncationMode(.middle).multilineTextAlignment(.leading)
                        FileFacts(file: f).font(.footnote)
                        if let p = f.progress, f.error.isEmpty { ProgressView(value: p).progressViewStyle(.linear).tint(XbinColor.accent) }
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            remove(f)
        }
    }

    private func chip(_ f: FileItem, _ all: [FileItem]) -> some View {
        HStack(spacing: 4) {
            opener(f, all) {
                HStack(spacing: 8) {
                    FileFace(file: f, side: 30)
                    VStack(alignment: .leading, spacing: 0) {
                        Text(verbatim: f.name).font(.footnote.weight(.semibold)).foregroundStyle(XbinColor.text).lineLimit(1).truncationMode(.middle)
                        FileFacts(file: f).font(.caption)
                    }
                    .frame(maxWidth: 220, alignment: .leading)
                    .fixedSize(horizontal: true, vertical: false)
                }
                .padding(5).padding(.trailing, 5)
                .contentShape(Rectangle())
            }
            remove(f)
        }
        .background(XbinColor.surface, in: .xbinPlate)
        .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1) }
    }

    private func cell(_ f: FileItem, _ all: [FileItem]) -> some View {
        opener(f, all) {
            VStack(alignment: .leading, spacing: 4) {
                Color.clear.aspectRatio(1, contentMode: .fit)
                    .overlay { GeometryReader { g in FileFace(file: f, side: g.size.width) } }
                WrappingText(text: f.name).font(.footnote).foregroundStyle(XbinColor.text).lineLimit(2).truncationMode(.middle).multilineTextAlignment(.leading)
                FileFacts(file: f).font(.caption)
                if let p = f.progress, f.error.isEmpty { ProgressView(value: p).progressViewStyle(.linear).tint(XbinColor.accent) }
            }
            .contentShape(Rectangle())
        }
        .overlay(alignment: .topTrailing) { remove(f, plate: true) }
    }

    /// The file's own button: what a tap and a long press do, and the same
    /// for VoiceOver.
    private func opener<L: View>(_ f: FileItem, _ all: [FileItem], @ViewBuilder label: () -> L) -> some View {
        let listens = node.listens(to: "open")
        let opens = listens || (f.isThere && cx?.services.openFiles != nil)
        let tap: @MainActor () -> Void = { if opens { open(f, all) } }
        var remove: (@MainActor () -> Void)?
        if node.listens(to: "remove") { remove = { tell("remove", f) } }
        return Button { tap() } label: { label() }
            .buttonStyle(FilePress(opens: opens))
            .modifier(FileMenu(file: f, cx: cx, remove: remove))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: f.spoken))
            .accessibilityAddTraits(opens ? .isButton : [])
            .accessibilityIdentifier("file:\(f.fileID)")
            .modifier(FileVoiceActions(file: f, cx: cx, open: opens ? tap : nil))
    }

    private func open(_ f: FileItem, _ all: [FileItem]) {
        if node.listens(to: "open") { return tell("open", f) }
        let there = all.filter(\.isThere)
        guard let i = there.firstIndex(of: f) else { return }
        cx?.services.openFiles?(there.map(\.ref), i)
    }

    private func tell(_ event: String, _ f: FileItem) { cx?.emit(node, event, ["id": .string(f.fileID)]) }

    @ViewBuilder private func remove(_ f: FileItem, plate: Bool = false) -> some View {
        if node.listens(to: "remove") {
            Button { tell("remove", f) } label: {
                Image(systemName: XbinIcons.UI.close).font(.caption.weight(.bold)).foregroundStyle(plate ? XbinColor.text : XbinColor.muted)
                    .frame(width: 26, height: 26)
                    .background(plate ? XbinColor.surface : Color.clear, in: .xbinPlate)
                    .frame(width: 40, height: 40)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text(verbatim: "Remove \(f.name)"))
        }
    }
}

extension FileItem {
    var ref: XbinFileRef { XbinFileRef(src: src, name: name, mime: mime.isEmpty ? nil : mime) }
}

/// A file under the finger. One that can't be opened (on its way, failed)
/// answers no touch and keeps its colours: its words are what matters.
private struct FilePress: ButtonStyle {
    let opens: Bool

    func makeBody(configuration: Configuration) -> some View {
        configuration.label.opacity(opens && configuration.isPressed ? 0.55 : 1)
    }
}

/// The words under a file's name.
private struct FileFacts: View {
    let file: FileItem

    var body: some View {
        FactsRow(file.facts).foregroundStyle(file.error.isEmpty ? XbinColor.muted : XbinColor.toneText(.danger))
            .monospacedDigit()
    }
}

/// A file's square: its kind's icon, over it a small copy of a picture. The
/// square is there before the picture is.
private struct FileFace: View {
    let file: FileItem
    let side: CGFloat
    @Environment(\.xbinImages) private var images
    @State private var picture: UIImage?

    var body: some View {
        let failed = !file.error.isEmpty
        Rectangle().fill(XbinColor.fill)
            .frame(width: side, height: side)
            .overlay {
                if let picture {
                    Image(uiImage: picture).resizable().scaledToFill()
                } else {
                    Image(systemName: failed ? "exclamationmark.triangle" : file.kind.symbol)
                        .font(side > 60 ? .title2 : .body)
                        .foregroundStyle(failed ? XbinColor.toneText(.danger) : XbinColor.muted)
                }
            }
            .clipShape(.xbinPlate)
            .task(id: file.thumbnail) {
                let src = file.thumbnail
                guard !src.isEmpty, side > 0 else { picture = nil; return }
                let p = await (images ?? XbinImages(load: nil)).thumbnail(src, side: max(side, 60))
                if !Task.isCancelled { picture = p }
            }
    }
}

/// What a long press on a file offers; on an iPad the file can be dragged.
private struct FileMenu: ViewModifier {
    let file: FileItem
    let cx: XbinRenderContext?
    let remove: (@MainActor () -> Void)?

    func body(content: Content) -> some View {
        let act = file.isThere ? cx?.services.fileAction : nil
        if act != nil || remove != nil {
            menu(content, act).modifier(FileDrag(file: file, drag: file.isThere ? cx?.services.dragFile : nil))
        } else {
            content
        }
    }

    private func menu(_ content: Content, _ act: (@MainActor (XbinFileRef, XbinFileAction) -> Void)?) -> some View {
        content.contextMenu {
            if let act {
                ForEach(FileMenu.actions(file), id: \.self) { a in
                    Button(a.title, systemImage: a.symbol) { act(file.ref, a) }
                }
            }
            if let remove { Button(role: .destructive) { remove() } label: { Label("Remove", systemImage: "trash") } }
        }
    }

    static func actions(_ f: FileItem) -> [XbinFileAction] { f.kind == .image ? [.share, .save, .copy] : [.share, .save] }
}

private struct FileDrag: ViewModifier {
    let file: FileItem
    let drag: (@MainActor (XbinFileRef) -> NSItemProvider?)?

    func body(content: Content) -> some View {
        if let drag {
            content.onDrag { drag(file.ref) ?? NSItemProvider() }
        } else {
            content
        }
    }
}

extension XbinFileAction {
    var title: String {
        switch self {
        case .share: return "Share"
        case .save: return "Save to Files"
        case .copy: return "Copy"
        }
    }
    var symbol: String {
        switch self {
        case .share: return "square.and.arrow.up"
        case .save: return "folder"
        case .copy: return "doc.on.doc"
        }
    }
}

/// The long press's actions, as VoiceOver's own.
private struct FileVoiceActions: ViewModifier {
    let file: FileItem
    let cx: XbinRenderContext?
    let open: (@MainActor () -> Void)?

    func body(content: Content) -> some View {
        let act = file.isThere ? cx?.services.fileAction : nil
        content
            .accessibilityAction { open?() }
            .accessibilityActions {
                if let act {
                    ForEach(FileMenu.actions(file), id: \.self) { a in
                        Button(a.title) { act(file.ref, a) }
                    }
                }
            }
    }
}
#endif

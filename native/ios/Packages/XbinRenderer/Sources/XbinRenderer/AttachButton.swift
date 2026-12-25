#if canImport(UIKit)
import SwiftUI
import UIKit
import UniformTypeIdentifiers
import XbinCore
import XbinRendererModel

// `button` rev 6 `attach` (D419): a tap picks files, the app uploads each to
// a path of the tile's own, by a composer's rules, and each answer is
// reported as `uploaded`. And what is pasted or dropped into a text: a file
// goes up the same way, words stay words.

/// The uploads an `attach` button has under way: it shows them itself.
@MainActor
@Observable
final class AttachRun {
    private(set) var busy = false
    private(set) var progress: XbinAttachProgress?

    /// Runs `button`'s request; `source`: the one chosen in its menu;
    /// `shown`: the button shows how far it is (else the app does: one in a
    /// swipe or a menu is gone by then).
    func start(_ button: XbinNode, cx: XbinRenderContext?, source: AttachSource? = nil, shown: Bool = true) {
        guard !busy, let attach = cx?.services.attach, var r = Attach.request(button) else { return }
        if let source { r.from = [source] }
        if shown { r.onProgress = { [weak self] p in self?.progress = p } }
        r.onUploaded = { [weak cx] f in Attach.report(f, on: button, cx: cx) }
        busy = true
        let request = r
        Task { @MainActor in
            for f in await attach(request) { Attach.report(f, on: button, cx: cx) }
            busy = false
            progress = nil
        }
    }

    /// "42%", or "2 of 5" of several; empty while the files are picked.
    var words: String {
        guard let p = progress else { return "" }
        return p.count > 1 ? "\(p.index + 1) of \(p.count)" : XbinKit.percent(p.fraction)
    }
}

@MainActor
enum Attach {
    /// What `button`'s `attach` asks for; nil without one, or without a path.
    static func request(_ button: XbinNode) -> XbinAttachRequest? {
        guard let a = button.props.object("attach"), let path = Props.text(a["path"]), !path.isEmpty else { return nil }
        var r = XbinAttachRequest(key: button.key, method: Props.text(a["method"]) ?? "PUT", path: path, accept: Props(a).nonEmpty("accept"))
        r.from = AttachSource.list(a["from"])
        r.multiple = a["multiple"]?.boolValue ?? true
        return r
    }

    /// The menu of an `attach` button: where from, when there is more than
    /// one place; empty: a tap opens it at once.
    static func menu(_ button: XbinNode, cx: XbinRenderContext?) -> [AttachSource] {
        guard let r = request(button), let sources = cx?.services.attachSources?(r), sources.count > 1 else { return [] }
        return sources
    }

    static func report(_ f: XbinUpload, on node: XbinNode, cx: XbinRenderContext?) {
        cx?.emit(node, "uploaded", ["name": .string(f.name), "response": f.response])
    }

    /// A composer's upload target; nil without one.
    static func request(composer n: XbinNode) -> XbinAttachRequest? {
        guard let u = n.props.object("upload"), let path = Props.text(u["path"]), !path.isEmpty else { return nil }
        return XbinAttachRequest(key: n.key, method: Props.text(u["method"]) ?? "PUT", path: path, accept: n.props.nonEmpty("accept"))
    }

    /// What a text does with files pasted or dropped into it: they go to
    /// `target` (a composer itself, or the `attach` button beside a multiline
    /// field, ``AttachTarget``), which reports them. Nil: words alone.
    static func paste(to target: XbinNode?, cx: XbinRenderContext?) -> (@MainActor ([NSItemProvider]) -> Void)? {
        guard let target, let upload = cx?.services.attachPasted,
              let r = target.type == "composer" ? request(composer: target) : request(target) else { return nil }
        return { [weak cx] items in
            Task { @MainActor in
                for f in await upload(r, items) { report(f, on: target, cx: cx) }
            }
        }
    }
}

/// A button, or — of an `attach` with several sources — the same button as a
/// menu of them.
struct PressOrMenu<L: View>: View {
    let role: ButtonRole?
    let sources: [AttachSource]
    /// It is a row of a list by itself: the whole row opens the menu, as it
    /// presses a button (a Menu answers on its label alone).
    var row = false
    let press: @MainActor () -> Void
    let pick: @MainActor (AttachSource) -> Void
    @ViewBuilder let label: () -> L

    var body: some View {
        if sources.isEmpty {
            Button(role: role) { press() } label: { label() }
        } else {
            Menu {
                ForEach(sources, id: \.self) { s in Button(s.title, systemImage: s.symbol) { pick(s) } }
            } label: {
                if row {
                    label().frame(maxWidth: .infinity, alignment: .leading).padding(Self.edge).contentShape(Rectangle())
                } else {
                    label()
                }
            }
            .menuStyle(.button)
            .padding(row ? -Self.edge : 0) // (over the row's own margins: the row stays as tall)
        }
    }

    private static var edge: CGFloat { 16 }
}

/// How far a button's uploads are, in the button's own colour.
struct UploadRing: View {
    /// 0 to 1.
    let value: Double
    @ScaledMetric(relativeTo: .footnote) private var side: CGFloat = 16

    var body: some View {
        ZStack {
            Circle().stroke(.foreground, lineWidth: side * 3 / 16).opacity(0.3)
            Circle().trim(from: 0, to: max(0.04, value)).stroke(.foreground, lineWidth: side * 3 / 16).rotationEffect(.degrees(-90))
        }
        .padding(side * 3 / 32)
        .frame(width: side, height: side)
        .accessibilityHidden(true)
    }
}

// MARK: - a paste, a drop

/// Tells a file from words in what is pasted or dropped into a text view,
/// and hands the files over (``PastedItem``): a paste by ``offered`` and
/// ``paste(into:)``, which the text view asks (it offers Paste for words
/// alone by itself), a drop as its paste delegate.
@MainActor
final class PasteFiles: NSObject, UITextPasteDelegate {
    /// Takes the files; nil: the text view is as the system made it.
    var take: (@MainActor ([NSItemProvider]) -> Void)?
    private var given: [NSItemProvider] = []

    /// What a text that takes files says it can be given: words, and data of
    /// any kind.
    static let accepts = [UTType.text.identifier, UTType.image.identifier, UTType.fileURL.identifier, UTType.data.identifier]

    /// Turns it on or off on `v`.
    func follow(_ v: XbinTextView, _ take: (@MainActor ([NSItemProvider]) -> Void)?) {
        self.take = take
        v.files = self
        guard (take != nil) != (v.pasteDelegate === self) else { return }
        v.pasteDelegate = take == nil ? nil : self
        v.pasteConfiguration = take == nil ? nil : UIPasteConfiguration(acceptableTypeIdentifiers: Self.accepts)
    }

    /// There is a file to paste, and someone takes it: the edit menu says
    /// Paste, and ⌘V works. (The pasteboard's types: reading those asks the
    /// person nothing.)
    var offered: Bool { take != nil && !Self.split(.general).files.isEmpty }

    /// Pastes when a file is among what is pasted: the files are handed
    /// over, the words beside them go in at the caret. False: words alone,
    /// the text view's own paste.
    func paste(into v: UITextView) -> Bool {
        let board = UIPasteboard.general
        let (files, words) = Self.split(board)
        guard let take, !files.isEmpty else { return false }
        let said = words.compactMap { w -> String? in
            switch board.values(forPasteboardType: w.type, inItemSet: IndexSet(integer: w.at))?.first {
            case let s as String: return s
            case let u as URL: return u.absoluteString
            case let d as Data: return String(data: d, encoding: .utf8)
            default: return nil
            }
        }
        if !said.isEmpty { v.insertText(said.joined(separator: "\n")) }
        let all = board.itemProviders
        take(files.compactMap { all.indices.contains($0) ? all[$0] : nil })
        return true
    }

    private static func split(_ board: UIPasteboard) -> (files: [Int], words: [(at: Int, type: String)]) {
        PastedItem.split(board.types(forItemSet: nil) ?? [], conforms: conforms)
    }

    func textPasteConfigurationSupporting(_ v: any UITextPasteConfigurationSupporting, transform item: any UITextPasteItem) {
        let p = item.itemProvider
        guard take != nil, Self.fileType(p) != nil else { return item.setDefaultResult() }
        item.setNoResult()
        given.append(p)
        guard given.count == 1 else { return }
        // (the items of one paste come one by one, in one turn of the run loop)
        Task { @MainActor in
            let all = given
            given = []
            take?(all)
        }
    }

    static func fileType(_ p: NSItemProvider) -> String? { PastedItem.fileType(p.registeredTypeIdentifiers, conforms: conforms) }

    private static func conforms(_ a: String, _ b: String) -> Bool {
        guard let a = UTType(a), let b = UTType(b) else { return a == b }
        return a.conforms(to: b)
    }
}
#endif

#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

/// `image`: loaded by the app with the frame token (``XbinServices/imageData``)
/// or decoded from a `data:` source; `preview` opens it in Quick Look. Its box
/// is there before it is, and the same after (``PictureBox``). Rev 2 `low`, a
/// small copy by the same loader and rules, stands in the box until `src`
/// takes its place, and stays when `src` can't be loaded.
struct ImageNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinImages) private var images
    @State private var drawn: Drawn?
    /// `src` can't be loaded or decoded.
    @State private var failed = false
    @State private var preview: URL?

    /// What is in the box, and which source it came from.
    private struct Drawn {
        var src: String
        var loaded: XbinImages.Loaded
    }

    var body: some View {
        let p = node.props
        let src = p.string("src") ?? "", low = p.string("low") ?? ""
        let alt = p.string("alt") ?? ""
        let previews = p.bool("preview") && drawn != nil
        let tappable = previews || node.listens(to: "tap")
        ImageBox(image: drawn?.loaded.image, box: PictureBox(height: XbinHeight(p.string("height")), w: p.number("w"), h: p.number("h")),
                 fill: p.string("aspect") == "fill", standing: low.isEmpty || drawn?.src == src ? nil : failed ? .failed : .onItsWay)
            .contentShape(Rectangle())
            .onTapGesture {
                guard tappable else { return }
                if previews, let drawn { preview = QuickLookFile.write(drawn.src == src ? drawn.loaded.data : Self.enlarged(drawn.loaded, p.number("w"), p.number("h")), name: alt) }
                if node.listens(to: "tap") { cx?.emit(node, "tap") }
            }
            .accessibilityElement()
            .accessibilityLabel(Text(verbatim: alt))
            .accessibilityAddTraits(tappable ? [.isImage, .isButton] : .isImage)
            .task(id: [src, low]) { await load(src, low, alt) }
            .modifier(QuickLookModifier(url: $preview))
    }

    /// A small copy at the size of the picture it stands for (1600 points
    /// at most): Quick Look shows one as small as it is, and the picture that
    /// takes its place would jump.
    private static func enlarged(_ l: XbinImages.Loaded, _ w: Double?, _ h: Double?) -> Data {
        guard let w, let h, w > Double(l.image.size.width), h >= 1 else { return l.data }
        let k = min(1, 1600 / max(w, h)), size = CGSize(width: w * k, height: h * k)
        let f = UIGraphicsImageRendererFormat()
        f.scale = 1
        return UIGraphicsImageRenderer(size: size, format: f).jpegData(withCompressionQuality: 0.8) { _ in l.image.draw(in: CGRect(origin: .zero, size: size)) }
    }

    /// The picture, the small copy first where there is one and the picture
    /// isn't at hand. What was in the box stays until the first of them is there.
    private func load(_ src: String, _ low: String, _ alt: String) async {
        failed = false
        if !low.isEmpty, images?.kept(src) == nil, let l = await XbinImages.load(low, with: images) {
            guard !Task.isCancelled else { return }
            drawn = Drawn(src: low, loaded: l)
        }
        guard !src.isEmpty else { return } // (the tile doesn't know it yet)
        let l = await XbinImages.load(src, with: images)
        guard !Task.isCancelled else { return }
        if let l {
            drawn = Drawn(src: src, loaded: l)
            if preview != nil { preview = QuickLookFile.write(l.data, name: alt) } // (opened with the copy: the picture takes its place there too)
        } else {
            failed = true
            if drawn?.src != low { drawn = nil }
        }
    }
}

/// A picture, or the plate it will lie on, in its box.
private struct ImageBox: View {
    enum Standing { case onItsWay, failed }

    let image: UIImage?
    let box: PictureBox
    let fill: Bool
    /// A small copy stands in for the picture: it is on its way, or can't be had.
    let standing: Standing?

    var body: some View {
        sized
            .overlay {
                if let image {
                    if fill { Image(uiImage: image).resizable().scaledToFill() } else { Image(uiImage: image).resizable().scaledToFit() }
                } else {
                    Rectangle().fill(XbinColor.fill)
                        .overlay { Image(systemName: XbinIcons.UI.image).foregroundStyle(XbinColor.muted) }
                }
            }
            .overlay(alignment: .bottomTrailing) {
                if let standing {
                    Text(verbatim: standing == .failed ? "The picture did not load" : "Loading…")
                        .font(.caption).foregroundStyle(XbinColor.text)
                        .padding(.horizontal, 8).padding(.vertical, 3)
                        .background(XbinColor.surface, in: .xbinPlate)
                        .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1) }
                        .padding(8)
                }
            }
            .clipShape(RoundedRectangle.xbinPlate)
    }

    @ViewBuilder private var sized: some View {
        switch box {
        case .tall(let h): Color.clear.frame(maxWidth: .infinity).frame(height: h)
        case .shape(let w, let h): Color.clear.aspectRatio(w / h, contentMode: .fit).frame(maxWidth: w)
        }
    }
}
#endif

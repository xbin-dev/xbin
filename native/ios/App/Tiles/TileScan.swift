import SwiftUI
import UIKit
import VisionKit
import XbinCore
import XbinRenderer

/// `xbin.native.scan` (D422): the camera, for one QR or bar code, on a screen
/// that says whose it is — the scanner that adds a workspace is another
/// (ScannerAndSSO.swift: the same camera view). The tile gets the code's text
/// and kind and nothing of the camera's. A code of xbin's own (an enrolment,
/// a pairing, an invite, a sign-in: ``NativeScan/isOwn(_:)``) stays the
/// person's: the screen says so and goes on looking.
@MainActor
enum TileScan {
    struct Code { var text: String; var format: String }

    static var available: Bool {
        (DataScannerViewController.isSupported && DataScannerViewController.isAvailable) || !demo.isEmpty
    }

    /// Debug builds' `-XbinScanDemo "<code>|<code>"`: a simulator has no camera;
    /// the codes stand on the screen instead and a tap reads one (UI tests).
    static var demo: [String] {
        #if DEBUG
        return (UserDefaults.standard.string(forKey: "XbinScanDemo") ?? "").split(separator: "|").map(String.init)
        #else
        return []
        #endif
    }

    static func present(for tile: String, over top: UIViewController, done: @escaping @MainActor (Code?) -> Void) -> UIViewController {
        let host = UIHostingController(rootView: AnyView(EmptyView()))
        let once = OneAnswer<Code?>(otherwise: nil, done)
        host.rootView = AnyView(TileScanView(tile: tile, demo: demo) { [weak host] code in
            once.say(code)
            host?.dismiss(animated: true)
        }.tint(XbinColor.accentText))
        host.overrideUserInterfaceStyle = .dark // a camera's picture, or black, under its bar
        top.present(host, animated: true)
        return host
    }
}

private struct TileScanView: View {
    let tile: String
    let demo: [String]
    let done: (TileScan.Code?) -> Void
    @State private var refused = false

    var body: some View {
        NavigationStack {
            ZStack {
                Color.black.ignoresSafeArea()
                if demo.isEmpty {
                    QRScanner(bars: true) { read($0, $1) }.ignoresSafeArea(edges: .bottom)
                } else {
                    VStack(spacing: 16) {
                        ForEach(demo, id: \.self) { code in
                            Button(code) { _ = read(code, "qr") }.foregroundStyle(.white)
                        }
                    }
                }
            }
            .overlay(alignment: .bottom) {
                if refused {
                    Label {
                        Text(verbatim: "An xbin sign-in code: \(tile) can't have it").fixedSize(horizontal: false, vertical: true)
                    } icon: { Image(systemName: "lock").foregroundStyle(XbinColor.warn) }
                    .font(.subheadline)
                    .foregroundStyle(XbinColor.text)
                    .padding(12)
                    .background(XbinColor.surface, in: .xbinPlate)
                    .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
                    .padding(16)
                    .accessibilityIdentifier("scan-refused")
                }
            }
            .navigationTitle(Text(verbatim: TileInfo.humanize(tile)))
            .navigationSubtitle(Text(verbatim: "Scan a code for \(tile)"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { done(nil) } } }
        }
        .onDisappear { done(nil) } // swiped away (said once: a code read before stands)
    }

    private func read(_ text: String, _ format: String) -> Bool {
        if NativeScan.isOwn(text) {
            if !refused { AccessibilityNotification.Announcement("An xbin sign-in code: \(tile) can't have it").post() }
            refused = true
            Haptics.play(.warning as NativeHaptic)
            return false
        }
        Haptics.play(.success as NativeHaptic)
        done(TileScan.Code(text: String(text.prefix(NativeScan.textMax)), format: format))
        return true
    }
}

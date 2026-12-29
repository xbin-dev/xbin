#!/bin/sh
# native/tools/app-stubcheck/run.sh — type-check the app files that only
# Xcode can build (SwiftUI, UIKit, WebKit, PhotosUI, SwiftTerm's view) on
# Linux, against stubs of the SDK, in Swift 6 mode (README.md):
#
#   - every App/Model and App/Shell file (the shell: windows, the panels,
#     Home and the screens, the events socket, the kill switch, Handoff,
#     haptics, settings, onboarding, the app tunnel's runtime) but the five
#     that need Apple-only frameworks (AppTransport, DeviceKeys,
#     ScannerAndSSO; LoopbackForwarder: Network, TunnelEndpoint: IrohLib)
#     and TunnelPairing (CryptoKit; native/tools/app-check compiles and runs it);
#   - FILES below: what the app does when a tile's code asks (TileCalls,
#     TileToast, TileUndo: D421; TileScan and TileEventSheet need VisionKit
#     and EventKitUI: stand-ins), a native tile's hatches (terminal, canvas, attach; the
#     key row's bar and the view's sync to its buffer, D331, they share
#     with the shell's terminal), a screen's TileCard and the Agent tab
#     (its review screens, D210, included).
#
# The stubs are layered: swiftui-stubcheck's (the renderer's SwiftUI and
# UIKit), term-stubcheck's (the terminal's UIKit and SwiftUI, SwiftTerm's
# API), then Stubs/ here (the SwiftUI and UIKit the app adds, WebKit,
# CoreImage, PhotosUI, UniformTypeIdentifiers) and
# Stubs/App/AppStubs.swift (stand-ins for the app types of the files not
# compiled here). The real XbinCore, XbinTerm and XbinAgent and the
# renderer's views (as swiftui-stubcheck prepares them) are linked, so the
# app's files meet the packages as they are.
#
#   run.sh [--sendable-bindings] [build-dir]
#
# --sendable-bindings: Binding(get:set:)'s closures @Sendable (the strictest
# reading of the SDK).
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../../.." && pwd)
strict=0
if [ "${1:-}" = "--sendable-bindings" ]; then strict=1; shift; fi
out=${1:-${TMPDIR:-/tmp}/xbin-app-stubcheck}
app=$repo/native/ios/App
term=$repo/native/tools/term-stubcheck/Stubs
FILES="Tiles/Dictation.swift Tiles/TileCalls.swift Tiles/TileToast.swift Tiles/TileUndo.swift Tiles/TileContactPicker.swift
Tiles/TileAttach.swift Tiles/TilePickers.swift Tiles/TileFiles.swift Tiles/TileMedia.swift Tiles/TileFilePreview.swift Tiles/TileFileLooks.swift Tiles/TileTerminal.swift Tiles/TileCanvas.swift Tiles/LetterCanvas.swift Tiles/TileHatches.swift
Tiles/Widgets/TileCard.swift Tiles/Widgets/CardActions.swift Terminal/KeyRow.swift Terminal/TerminalLook.swift Terminal/SessionTab.swift
Terminal/TerminalViewSync.swift Terminal/SwiftTermLines.swift Agent/AgentAttachments.swift Agent/AgentChat.swift Agent/AgentScreen.swift Agent/AgentScreenLoad.swift Agent/AgentProbes.swift Agent/AgentScreenParts.swift Agent/AgentSubagents.swift Agent/AgentReview.swift Agent/AgentCommands.swift
Agent/AgentToolViews.swift Agent/AgentPermGroup.swift Agent/AgentFlow.swift Agent/AgentFlowParts.swift Agent/AgentFlowSheet.swift Agent/AgentPlay.swift Agent/AgentDiagnose.swift Agent/AgentTraceSheet.swift Agent/AgentTraceWhy.swift Agent/AgentNotices.swift
Agent/AgentPictures.swift Agent/AgentMedia.swift Agent/AgentLargeMedia.swift Agent/AgentDeviceSignIn.swift Agent/AgentUsageHeader.swift Agent/AgentSigninSwitch.swift Agent/AgentTiles.swift Agent/AgentGoesOn.swift Terminal/HiddenShell.swift Terminal/WebSocketTransport.swift"

# The renderer's stubs and checkable sources.
"$repo/native/tools/swiftui-stubcheck/run.sh" --sources-only "$out/renderer"
mkdir -p "$out/Sources"
rm -rf "$out/Sources/"*
for m in UIKit SwiftUI Charts QuickLook UniformTypeIdentifiers AVFoundation AVKit CoreLocation MapKit XbinRendererModel XbinRendererCheck; do cp -R "$out/renderer/Sources/$m" "$out/Sources/"; done
# …the terminal's…
cp "$term/UIKitTerm.swift" "$out/Sources/UIKit/"
cp "$term/SwiftUITerm.swift" "$out/Sources/SwiftUI/"
mkdir -p "$out/Sources/SwiftTerm"
cp "$term/SwiftTerm.swift" "$out/Sources/SwiftTerm/"
# …and the app's.
cp "$here/Stubs/UIKit/"*.swift "$out/Sources/UIKit/"
cp "$here/Stubs/SwiftUI/"*.swift "$out/Sources/SwiftUI/"
cp "$here/Stubs/AVFoundation/"*.swift "$out/Sources/AVFoundation/"
for m in WebKit CoreImage PhotosUI Speech VisionKit Contacts ContactsUI; do cp -R "$here/Stubs/$m" "$out/Sources/"; done
# The SDK runs a view's refreshable action on the main actor.
sed -i.orig 's/public func refreshable(action:/public func refreshable(@_inheritActorContext action:/' "$out/Sources/SwiftUI/Modifiers.swift"
if [ "$strict" = 1 ]; then
  sed -i.orig 's/public init(get: @escaping () -> Value, set: @escaping (Value) -> Void)/public init(get: @escaping @Sendable () -> Value, set: @escaping @Sendable (Value) -> Void)/' \
    "$out/Sources/SwiftUI/State.swift"
fi
rm -f "$out/Sources/SwiftUI/"*.orig
mkdir -p "$out/Sources/AppCheck"
cp "$here/Stubs/App/AppStubs.swift" "$out/Sources/AppCheck/"

# The app's files, each with `import UIKit` first (the stub re-exports
# FoundationNetworking, which URLSession needs on Linux); Objective-C
# selectors become stub values (no ObjC runtime here); the renderer module
# is XbinRendererCheck here and does not re-export its model.
copy() {
  { echo "import UIKit"
    sed -E -e '/^import CoreImage\.CIFilterBuiltins$/d' -e '/^import UIKit\.UIGestureRecognizerSubclass$/d' \
      -e 's/#selector\(([^()]*(\([^()]*\))?)\)/Selector("\1")/g' -e 's/@objc //' \
      -e 's/^import XbinRenderer$/import XbinRendererCheck\
import XbinRendererModel/' "$1"
  } >"$out/Sources/AppCheck/$(basename "$1")"
}
for f in "$app"/Model/*.swift "$app"/Shell/*.swift "$app"/Shell/Screens/*.swift; do
  case "$(basename "$f")" in AppTransport.swift|DeviceKeys.swift|ScannerAndSSO.swift|TunnelPairing.swift|LoopbackForwarder.swift|TunnelEndpoint.swift) continue ;; esac
  copy "$f"
done
for f in $FILES; do copy "$app/$f"; done

cat >"$out/Package.swift" <<PKG
// swift-tools-version: 6.2
// Generated by native/tools/app-stubcheck/run.sh — do not edit.
import PackageDescription
let package = Package(
    name: "app-stubcheck",
    platforms: [.macOS(.v26)],
    dependencies: [
        .package(path: "$repo/native/ios/Packages/XbinCore"),
        .package(path: "$repo/native/ios/Packages/XbinTerm"),
        .package(path: "$repo/native/ios/Packages/XbinAgent"),
    ],
    targets: [
        .target(name: "UIKit", dependencies: ["UniformTypeIdentifiers"]),
        .target(name: "UniformTypeIdentifiers"),
        .target(name: "SwiftUI", dependencies: ["UIKit", "UniformTypeIdentifiers"]),
        .target(name: "Charts", dependencies: ["SwiftUI"]),
        .target(name: "QuickLook", dependencies: ["SwiftUI"]),
        .target(name: "WebKit", dependencies: ["UIKit"]),
        .target(name: "CoreImage", dependencies: ["UIKit"]),
        .target(name: "PhotosUI", dependencies: ["SwiftUI", "UniformTypeIdentifiers"]),
        .target(name: "AVFoundation", dependencies: ["UIKit"]),
        .target(name: "AVKit", dependencies: ["AVFoundation", "UIKit"]),
        .target(name: "CoreLocation"),
        .target(name: "MapKit", dependencies: ["CoreLocation", "SwiftUI"]),
        .target(name: "Contacts"),
        .target(name: "ContactsUI", dependencies: ["Contacts", "UIKit"]),
        .target(name: "Speech", dependencies: ["AVFoundation"]),
        .target(name: "VisionKit", dependencies: ["UIKit"]),
        .target(name: "SwiftTerm", dependencies: ["UIKit"], swiftSettings: [.swiftLanguageMode(.v5)]),
        .target(name: "XbinRendererModel", dependencies: [.product(name: "XbinCore", package: "XbinCore")]),
        .target(name: "XbinRendererCheck", dependencies: [
            "SwiftUI", "UIKit", "Charts", "QuickLook", "UniformTypeIdentifiers", "AVFoundation", "AVKit", "CoreLocation", "MapKit",
            "XbinRendererModel", .product(name: "XbinCore", package: "XbinCore"),
        ]),
        .target(name: "AppCheck", dependencies: [
            "UIKit", "SwiftUI", "WebKit", "CoreImage", "PhotosUI", "UniformTypeIdentifiers", "SwiftTerm", "Speech", "AVFoundation", "QuickLook", "VisionKit", "Contacts", "ContactsUI",
            "XbinRendererModel", "XbinRendererCheck",
            .product(name: "XbinCore", package: "XbinCore"),
            .product(name: "XbinTerm", package: "XbinTerm"),
            .product(name: "XbinAgent", package: "XbinAgent"),
        ]),
    ],
    swiftLanguageModes: [.v6]
)
PKG
# The stub SwiftUI as the iOS 27.0 SDK's (its module version: the iPhone Duo
# code's gate reads it, VerticalBar.swift; a module without one passes it).
cd "$out" && swift build --target AppCheck -Xswiftc -user-module-version -Xswiftc 8.0.84

// Snapshots of every fixture (plans/native.md §17, native/AGENTS.md): each
// native/fixtures/<name>/expected.json drawn by XbinTreeView at 390×844
// points (a widget fixture — data.json `widget` — as its card on a 390-point
// strip of a phone screen, compact, D125), scale 2, light and dark, at three Dynamic Type sizes — default
// (Large), large (xxxLarge, the size the reference renderer's "large"
// screenshots use, so the two compare like for like) and ax2
// (accessibility2, the overflow test) — written as
// <name>-<light|dark>-<default|large|ax2>.png to SNAPSHOT_DIR; a fixture
// with a `split` is also drawn as an iPad shows it (1180×820 points, a
// regular width: two columns, D189), light and dark at the default size, as
// <name>-<light|dark>-ipad.png (the
// Apple CI passes TEST_RUNNER_SNAPSHOT_DIR, which xcodebuild hands the test
// process as SNAPSHOT_DIR). Nothing is compared: the PNGs are for eyes and
// the web-vs-iOS contact sheet. Without a snapshot directory every fixture
// is still rendered once (a crash test) and nothing is written.
//
// Two ways to run: as the XbinRenderer package's tests (no host app — the
// windows are offscreen and drawn with layer.render, which skips Liquid
// Glass, materials and vibrancy: bar items come out white), and compiled
// into native/ios/project.yml's XbinSnapshotTests (XBIN_SNAPSHOT_HOST), hosted
// by an empty app, where the windows are made with UIWindow(windowScene:)
// on its scene and drawn with drawHierarchy as the screen shows them
// (ci-hosted-snapshots.sh).
//
// UIKit only (the Apple CI runs this on a simulator); elsewhere the file is
// empty.
#if canImport(UIKit)
#if canImport(CoreText)
import CoreText
#endif
import Foundation
import SwiftUI
import Testing
import UIKit
import XbinCore
import XbinRenderer
import XbinRendererModel

@MainActor
@Suite struct SnapshotTests {
    static let size = CGSize(width: 390, height: 844)
    /// An 11-inch iPad in landscape (points): where a `split` shows both columns.
    static let tabletSize = CGSize(width: 1180, height: 820)
    static let scale: CGFloat = 2

    /// Where PNGs go, or nil (render only).
    static var outputDirectory: URL? {
        let env = ProcessInfo.processInfo.environment
        for name in ["SNAPSHOT_DIR", "TEST_RUNNER_SNAPSHOT_DIR"] {
            if let dir = env[name], !dir.isEmpty { return URL(fileURLWithPath: dir) }
        }
        return nil
    }

    /// The app's bundled faces (App/Resources/Fonts, D185, D305: Atkinson
    /// Hyperlegible Next for large titles, Atkinson Hyperlegible Mono for
    /// mono, JetBrains Mono for what it lacks), registered for
    /// this process from the source tree beside the fixtures, so the PNGs
    /// show the type the app draws (neither the package nor the host app
    /// bundles them).
    static func registerFaces(_ set: FixtureSet) {
        let fonts = set.root.deletingLastPathComponent().appendingPathComponent("ios/App/Resources/Fonts")
        let urls = XbinFaces.files.map { fonts.appendingPathComponent($0) }
            .filter { FileManager.default.fileExists(atPath: $0.path) }
        #if canImport(CoreText)
        if !urls.isEmpty { CTFontManagerRegisterFontURLs(urls as CFArray, .process, true, nil) }
        #endif
    }

    /// A map is MapKit's only where there is an app (the hosted run).
    static func options(now: Date, onAppStack: Bool = false) -> XbinRenderOptions {
        var o = XbinRenderOptions(inlineSheets: true, hostNavigation: onAppStack, now: now)
        #if !XBIN_SNAPSHOT_HOST
        o.maps = false
        #endif
        return o
    }

    /// A split with a `nav` in its detail. A stack of its own there is a
    /// stack inside a stack, which SwiftUI closes at once: the phone's
    /// picture showed the list. The app gives such a one its own stack.
    static func detailIsNav(_ n: Node) -> Bool {
        if n.type == "split" { return n.children.count > 1 && n.children[1].type == "nav" }
        return n.children.contains(where: detailIsNav)
    }

    /// Drawn in place, over the tree (`inlineSheets`): under what is pushed onto an app's stack it wouldn't be seen.
    static func sheetIsOpen(_ n: Node) -> Bool {
        n.type == "sheet" && n.props["open"] == .bool(true) || n.children.contains(where: sheetIsOpen)
    }

    @Test func everyFixture() throws {
        // the live mark's line (D324) drawn still, as under the UI tests: a moving one is caught wherever it happens
        // to be — off the edge at its first frame — and two runs would differ
        UserDefaults.standard.set(true, forKey: "XbinUITesting")
        let set = try #require(XbinFixtures.locate(from: #filePath), "native/fixtures not found")
        // SNAPSHOT_ONLY (TEST_RUNNER_SNAPSHOT_ONLY; mac-remote.sh's XBIN_SNAPSHOT_ONLY): a targeted run — the
        // fixtures whose names contain one of its comma-separated words
        let only = (ProcessInfo.processInfo.environment["SNAPSHOT_ONLY"] ?? "").split(separator: ",").map(String.init).filter { !$0.isEmpty }
        let names = try set.names().filter { n in only.isEmpty || only.contains { n.contains($0) } }
        #expect(!names.isEmpty)
        let out = Self.outputDirectory
        if let out { try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true) }
        // UTC, as shots.mjs pins the reference's browser, so a chart's time
        // axis reads the same hours on both sides (the hosted runner's
        // Pacific time put the charts fixture 7 h off). Swift Charts formats
        // dates in the system zone: neither the environment's zone and
        // calendar nor NSTimeZone.default moved it, so TZ is set and the
        // system zone re-read.
        setenv("TZ", "UTC", 1)
        tzset()
        Self.registerFaces(set)
        NSTimeZone.resetSystemTimeZone()
        NSTimeZone.default = TimeZone(identifier: "UTC") ?? .gmt
        let variants: [(ColorScheme, String, DynamicTypeSize, String)] = out == nil
            ? [(.light, "light", .large, "default")]
            : [(.light, "light", .large, "default"), (.dark, "dark", .large, "default"),
               (.light, "light", .xxxLarge, "large"), (.dark, "dark", .xxxLarge, "large"),
               (.light, "light", .accessibility2, "ax2"), (.dark, "dark", .accessibility2, "ax2")]
        var written = 0
        for name in names {
            // A split, as an iPad shows it (a regular width: two columns).
            let root = try set.expected(name).root
            if XbinFixtures.types(root).contains("split"), let out {
                for (scheme, schemeTag) in [(ColorScheme.light, "light"), (.dark, "dark")] {
                    let store = try XbinFixtures.store(name, in: set)
                    let view = XbinTreeView(store: store, send: { _ in }, services: XbinServices(attach: { _ in [] }),
                                            options: XbinRenderOptions(inlineSheets: true))
                        .environment(\.locale, Locale(identifier: "en_US"))
                        .environment(\.colorScheme, scheme)
                        .environment(\.dynamicTypeSize, .large)
                        .environment(\.horizontalSizeClass, .regular)
                    if let png = Snapshot.png(of: view, size: Self.tabletSize, scale: Self.scale, scheme: scheme, type: .large) {
                        try png.write(to: out.appendingPathComponent("\(name)-\(schemeTag)-ipad.png"))
                        written += 1
                    }
                }
            }
            for (scheme, schemeTag, type, typeTag) in variants {
                let store = try XbinFixtures.store(name, in: set)
                // An attach service that uploads nothing, so a composer with
                // an upload target shows its attach button, as the
                // reference's does (the app's pickers never open here).
                let services = XbinServices(attach: { _ in [] })
                // en_US, as shots.mjs pins the reference's browser (the
                // time zone is the process's, above).
                // A widget fixture (data.json `widget`) is a card on a strip
                // of a phone screen, where the grid puts it: one column of
                // two, or both.
                let widget = try XbinFixtures.widgetSize(name, in: set)
                // A card fixture (data.json `card`, D350) is the card's body on
                // a strip of a phone screen, as shots.mjs draws it; every
                // fixture's `time`s read its pinned clock.
                let card = try XbinFixtures.cardBox(name, in: set)
                let now = try XbinFixtures.now(name, in: set)
                let view = Group {
                    if let card {
                        CardStrip(store: store, box: card, now: now)
                    } else if let widget {
                        WidgetStrip(store: store, size: widget)
                    } else if Self.detailIsNav(root), !Self.sheetIsOpen(root) {
                        NavigationStack {
                            XbinTreeView(store: store, send: { _ in }, services: services, options: Self.options(now: now, onAppStack: true))
                        }
                    } else {
                        XbinTreeView(store: store, send: { _ in }, services: services, options: Self.options(now: now))
                    }
                }
                    .environment(\.locale, Locale(identifier: "en_US"))
                    .environment(\.colorScheme, scheme)
                    .environment(\.dynamicTypeSize, type)
                let size = card.map { CardStrip.size($0, type) } ?? (widget == nil ? Self.size : WidgetStrip.size(type))
                let png = Snapshot.png(of: view, size: size, scale: Self.scale, scheme: scheme, type: type)
                #expect(png != nil, "\(name) \(schemeTag) \(typeTag) rendered nothing")
                if let out, let png {
                    try png.write(to: out.appendingPathComponent("\(name)-\(schemeTag)-\(typeTag).png"))
                    written += 1
                }
            }
        }
        if let out { print("snapshots: \(written) PNG in \(out.path)") }
    }

    @Test func chatComponentsStandAlone() {
        // The agent screen uses the components without a tree.
        let view = VStack(spacing: 12) {
            MessageView(message: ChatMessage(id: "m", role: .assistant, text: "", markdown: Markdown.blocks(
                try? JSONValue(parsing: #"[{"t":"paragraph","c":[{"t":"strong","c":[{"t":"text","text":"Hi"}]}]}]"#))))
            ComposerView(composer: ChatComposer(slash: [SlashCommand(name: "/deploy")]), text: .constant("/d"), onSend: { _ in })
            QuestionView(question: ChatQuestion(id: "q", title: "Pick", form: QuestionForm(schema: nil)), onSubmit: { _ in })
            DiffView(diff: ChatDiff(files: [.init(path: "a.go", added: 2, removed: 1)], patch: "@@ -1 +1 @@\n-a\n+b\n"))
        }
        #expect(Snapshot.png(of: view, size: Self.size, scale: 1, scheme: .light, type: .large) != nil)
    }

    /// The workspace agent's components (D233) without a tree, as the app's
    /// own chrome may build them — at the default size and at an
    /// accessibility size, where a card's buttons, the connection line's
    /// segments and a question's buttons stack (a crash and layout test;
    /// the fixtures `workspace-agent` and `workspace-agent-empty` are what
    /// eyes compare).
    @Test func workspaceAgentComponentsStandAlone() throws {
        let schema = try JSONValue(parsing: #"{"x-order":["which","whichOther","notify"],"properties":{"which":{"type":"string","title":"Which invoices?","enum":["The three that are overdue","Everything since Monday"]},"whichOther":{"type":"string","title":"Something else"},"notify":{"type":"string","title":"Who should hear?","enum":["Nobody yet","Finance"]}}}"#)
        let form = QuestionForm(schema: schema)
        let question = ChatQuestion(id: "q", title: "Before the links are rebuilt", form: form,
                                    options: QuestionOptions(style: .rows, other: ["which": "whichOther"], paged: true,
                                                             submitLabel: "Answer", skipLabel: "Skip — let the agent look around first"))
        let plan = ChatPlan(entries: [.init(text: "Look at Orders’ export", status: .completed),
                                      .init(text: "Rebuild the customer links in Invoices", status: .pending)],
                            title: "Plan", numbered: true,
                            tags: [.init(text: "done", icon: "check", tone: .ok), .init(text: "asks you", icon: "shield", tone: .warn)],
                            note: "Saying go ahead starts step 1. It does not approve step 2: it asks when it is reached.")
        let empty = TranscriptEmpty(title: "Ask for an outcome", text: "The workspace agent plans the work.",
                                    lists: [.init(id: 0, title: "It can", items: ["Look across your 14 connected tiles"])],
                                    suggestionsTitle: "Try one — from your tiles",
                                    suggestions: [.init(id: "fix", kind: "Fix", text: "Team calendar’s last sync failed. Find out why.")])
        let composer = ChatComposer(placeholder: "Ask for an outcome…",
                                    context: [ChatContextChip(id: "apps/ledger", label: "About Ledger — not connected", tone: .warn)],
                                    replies: [ChatReply(id: "go", label: "Go ahead"), ChatReply(id: "change", label: "Change the plan")],
                                    hint: "Say what you want and how you’ll know it’s done.")
        for type in [DynamicTypeSize.large, .accessibility2] {
            let view = VStack(spacing: 0) {
                ConnectionView(connection: ConnectionModel(connected: "14 tiles in 3 orgs", not: "6 not connected", model: "big", isPrivate: true),
                               onTap: {}, onModel: {})
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) {
                        PlanView(plan: plan)
                        CardView(card: CardModel(title: "Ledger is blocked by a rule", subtitle: "Finance allows private models only.",
                                                 icon: "lock", tone: .warn, badge: "Finance", note: "A rule set by an admin."),
                                 buttonCount: 2) {
                            Text(verbatim: "big is not private.")
                        } buttons: {
                            Button("Change the model…") {}
                            Button("Open scope") {}
                        }
                        QuestionView(question: question, onSubmit: { _ in }, onSkip: {})
                        TranscriptEmptyView(empty: empty) { _ in }
                    }
                    .padding()
                }
                ComposerView(composer: composer, text: .constant(""), onSend: { _ in },
                             extras: ComposerExtras(onContext: { _ in }, onRemoveContext: { _ in }, onReply: { _ in }))
            }
            .environment(\.dynamicTypeSize, type)
            #expect(Snapshot.png(of: view, size: Self.size, scale: 1, scheme: .dark, type: type) != nil)
        }
    }
}

/// A widget fixture as a phone screen shows it: the card at its size in a
/// 390-point-wide strip of the screen's background, with the screen's
/// margins around it — taller at a larger text size, as the card grows
/// with it (D128).
@MainActor
struct WidgetStrip: View {
    static func size(_ type: DynamicTypeSize) -> CGSize {
        let scale = UIFontMetrics(forTextStyle: .body).scaledValue(
            for: 100, compatibleWith: UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(type))) / 100
        return CGSize(width: 390, height: XbinWidgetMetrics.cardHeight(textScale: scale) + 2 * XbinWidgetMetrics.margin)
    }
    let store: TreeStore
    let size: CardSize

    var body: some View {
        let width = XbinWidgetMetrics.cardWidth(size, screenWidth: 390)
        XbinTreeView(store: store, send: { _ in }, options: XbinRenderOptions(compact: size))
            .xbinWidgetCard()
            .frame(width: width)
            .padding(XbinWidgetMetrics.margin)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background(XbinColor.background)
    }
}

/// A card fixture as a mobile screen shows it (D350): the card's body — its
/// content inset 8 on the card's surface — in a 390-point-wide strip of the
/// screen's background with the screen's margin round it, grown by whole
/// rows at a larger text size (XbinCardGrid.grownRows), as shots.mjs draws
/// the reference's. The title bar is the app's chrome, not drawn here.
@MainActor
struct CardStrip: View {
    static func size(_ box: NativeCardBox, _ type: DynamicTypeSize) -> CGSize {
        CGSize(width: 390, height: bodyHeight(box, type) + 2 * XbinCardGrid.margin)
    }
    static func bodyHeight(_ box: NativeCardBox, _ type: DynamicTypeSize) -> CGFloat {
        let scale = UIFontMetrics(forTextStyle: .body).scaledValue(
            for: 100, compatibleWith: UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(type))) / 100
        guard case .count(let rows) = box.rows else { return CGFloat(XbinCardGrid.bodySize(box).height) }
        let r = XbinCardGrid.grownRows(rows, textScale: Double(scale))
        return CGFloat(XbinCardGrid.height(rows: r) - XbinCardGrid.titleBar)
    }
    let store: TreeStore
    let box: NativeCardBox
    let now: Date
    @Environment(\.dynamicTypeSize) private var type

    var body: some View {
        let (w, _) = XbinCardGrid.bodySize(box)
        XbinTreeView(store: store, send: { _ in }, options: XbinRenderOptions(card: box, now: now))
            .xbinCardInset()
            .frame(width: CGFloat(w), height: Self.bodyHeight(box, type))
            .background(XbinColor.surface)
            .clipShape(RoundedRectangle.xbinPlate)
            .padding(XbinCardGrid.margin)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background(XbinColor.background)
    }
}

/// Renders a view to PNG: hosted in a window and drawn — with drawHierarchy
/// on the host app's scene, else by its layer tree — so UIKit-backed pieces
/// (lists, fields, navigation bars) are captured, which `ImageRenderer`
/// draws as placeholders; `ImageRenderer` is the last resort.
@MainActor
enum Snapshot {
    static func png<V: View>(of view: V, size: CGSize, scale: CGFloat, scheme: ColorScheme, type: DynamicTypeSize) -> Data? {
        hosted(view, size: size, scale: scale, scheme: scheme, type: type) ?? rendered(view, size: size, scale: scale)
    }

    static func hosted<V: View>(_ view: V, size: CGSize, scale: CGFloat, scheme: ColorScheme, type: DynamicTypeSize) -> Data? {
        let controller = UIHostingController(rootView: view.frame(width: size.width, height: size.height))
        // Lay the tree out in exactly size.width × size.height, like the
        // reference renderer's viewport: an offscreen window's safe area is
        // whatever the simulator makes of a window without a scene, and a
        // 844-point frame inside a smaller safe area overflowed it (the
        // docked composer was cut off at the bottom).
        controller.safeAreaRegions = []
        let style: UIUserInterfaceStyle = scheme == .dark ? .dark : .light
        controller.overrideUserInterfaceStyle = style
        controller.traitOverrides.preferredContentSizeCategory = UIContentSizeCategory(type)
        let (window, onScene) = makeWindow(size: size)
        window.overrideUserInterfaceStyle = style
        window.rootViewController = controller
        window.isHidden = false
        controller.view.frame = window.bounds
        controller.view.setNeedsLayout()
        controller.view.layoutIfNeeded()
        // Let SwiftUI settle: lists, navigation bars, scroll anchors, tasks.
        for _ in 0..<6 { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
        controller.view.layoutIfNeeded()
        let format = UIGraphicsImageRendererFormat()
        format.scale = scale
        format.opaque = true
        var how = "layer.render"
        let image = UIGraphicsImageRenderer(size: size, format: format).image { ctx in
            // drawHierarchy draws what the screen shows (glass, materials,
            // vibrancy) but needs a window on a scene; layer.render works
            // off screen, as swift-snapshot-testing does, without those.
            if onScene && window.drawHierarchy(in: window.bounds, afterScreenUpdates: true) {
                how = "drawHierarchy"
            } else {
                window.layer.render(in: ctx.cgContext)
            }
        }
        if !loggedMode {
            loggedMode = true
            print("snapshot: drawn with \(how); window safe area \(window.safeAreaInsets)")
        }
        window.isHidden = true
        window.rootViewController = nil
        return image.pngData()
    }

    /// Whether the drawing mode was logged (once per run).
    static var loggedMode = false

    /// The window to draw in, and whether it is on a window scene: the
    /// snapshot host app's scene (`UIWindow(windowScene:)`) when the tests
    /// run there, or any app's scene they run in; else offscreen.
    static func makeWindow(size: CGSize) -> (UIWindow, Bool) {
        let frame = CGRect(origin: .zero, size: size)
        if let scene = windowScene() {
            let window = UIWindow(windowScene: scene)
            window.frame = frame
            return (window, true)
        }
        // The package's own run has no app, so no scene to make a window
        // on: only the scene-less initializer iOS 26 deprecated is left.
        let maker: OffscreenWindowMaking.Type = OffscreenWindow.self
        return (maker.window(frame), false)
    }

    /// A connected window scene: the host app's, once it has connected
    /// (the tests may start first); none without an app.
    static func windowScene() -> UIWindowScene? {
        #if XBIN_SNAPSHOT_HOST
        let deadline = Date().addingTimeInterval(15)
        repeat {
            if let scene = connectedScene() { return scene }
            RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        } while Date() < deadline
        print("snapshot: the host app has no window scene; drawing offscreen")
        return nil
        #else
        // A hostless test bundle has no UIApplication to ask.
        guard Bundle.main.bundleURL.pathExtension == "app" else { return nil }
        return connectedScene()
        #endif
    }

    static func connectedScene() -> UIWindowScene? {
        UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
    }

    static func rendered<V: View>(_ view: V, size: CGSize, scale: CGFloat) -> Data? {
        let renderer = ImageRenderer(content: view.frame(width: size.width, height: size.height))
        renderer.scale = scale
        renderer.proposedSize = ProposedViewSize(size)
        return renderer.uiImage?.pngData()
    }
}
/// A window without a scene, for the hostless package run only. Reached
/// through a protocol so the deprecated initializer is named in one
/// deprecated place (every scene that exists gets init(windowScene:)).
@MainActor
private protocol OffscreenWindowMaking {
    static func window(_ frame: CGRect) -> UIWindow
}

@MainActor
private enum OffscreenWindow: OffscreenWindowMaking {
    @available(iOS, deprecated: 26.0, message: "only where no window scene exists (tests without an app)")
    static func window(_ frame: CGRect) -> UIWindow { UIWindow(frame: frame) }
}
#endif

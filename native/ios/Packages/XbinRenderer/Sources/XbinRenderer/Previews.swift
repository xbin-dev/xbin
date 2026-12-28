#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// A fixture (`native/fixtures/<name>/expected.json`, plans/native.md §17)
/// drawn by ``XbinTreeView`` — for `#Preview`s and a debug gallery. The
/// fixture is found from `filePath` (the caller's `#filePath`: previews run
/// on the Mac that has the checkout) or `FIXTURES_DIR`. Open sheets draw
/// inline by default so a preview shows them. A widget fixture (data.json
/// `widget`) is drawn as its card, compact, as a phone screen shows it.
public struct XbinFixturePreview: View {
    let name: String
    let filePath: String
    let options: XbinRenderOptions

    public init(_ name: String, filePath: String = #filePath, inlineSheets: Bool = true) {
        self.name = name
        self.filePath = filePath
        options = XbinRenderOptions(inlineSheets: inlineSheets)
    }

    public var body: some View {
        if let set = XbinFixtures.locate(from: filePath), let store = try? XbinFixtures.store(name, in: set) {
            if let size = try? XbinFixtures.widgetSize(name, in: set) {
                GeometryReader { g in
                    XbinTreeView(store: store, send: { call in print("xbn:", call.javaScript) },
                                 options: XbinRenderOptions(compact: size))
                        .xbinWidgetCard()
                        .frame(width: XbinWidgetMetrics.cardWidth(size, screenWidth: g.size.width))
                        .padding(XbinWidgetMetrics.margin)
                }
                .background(XbinColor.background)
            } else {
                XbinTreeView(store: store, send: { call in print("xbn:", call.javaScript) }, options: options)
            }
        } else {
            ContentUnavailableView("Fixture \(name) not found", systemImage: "questionmark.folder",
                                   description: Text(verbatim: "native/fixtures above \(filePath)"))
        }
    }
}

// One preview per fixture (PreviewCoverageTests checks that none is missing).
#Preview("agent-box") { XbinFixturePreview("agent-box") }
#Preview("agent-box-writing") { XbinFixturePreview("agent-box-writing") }
#Preview("agent-dock") { XbinFixturePreview("agent-dock") }
#Preview("agent-dock-kinds") { XbinFixturePreview("agent-dock-kinds") }
#Preview("agent-dock-places") { XbinFixturePreview("agent-dock-places") }
#Preview("approval-looks") { XbinFixturePreview("approval-looks") }
#Preview("buttons") { XbinFixturePreview("buttons") }
#Preview("calls") { XbinFixturePreview("calls") }
#Preview("charts") { XbinFixturePreview("charts") }
#Preview("chat-media") { XbinFixturePreview("chat-media") }
#Preview("chat-people") { XbinFixturePreview("chat-people") }
#Preview("chat-people-old-app") { XbinFixturePreview("chat-people-old-app") }
#Preview("chat-tools") { XbinFixturePreview("chat-tools") }
#Preview("chat-transcript") { XbinFixturePreview("chat-transcript") }
#Preview("transcript-line") { XbinFixturePreview("transcript-line") }
#Preview("composer-controls") { XbinFixturePreview("composer-controls") }
#Preview("controls") { XbinFixturePreview("controls") }
#Preview("diff-pages") { XbinFixturePreview("diff-pages") }
#Preview("doc-reader") { XbinFixturePreview("doc-reader") }
#Preview("drawer") { XbinFixturePreview("drawer") }
#Preview("escape-hatches") { XbinFixturePreview("escape-hatches") }
#Preview("file-tree") { XbinFixturePreview("file-tree") }
#Preview("files") { XbinFixturePreview("files") }
#Preview("folded-actions") { XbinFixturePreview("folded-actions") }
#Preview("highlights") { XbinFixturePreview("highlights") }
#Preview("rows-index") { XbinFixturePreview("rows-index") }
#Preview("rows-layout") { XbinFixturePreview("rows-layout") }
#Preview("rows-live") { XbinFixturePreview("rows-live") }
#Preview("rows-mail") { XbinFixturePreview("rows-mail") }
#Preview("rows-pictures") { XbinFixturePreview("rows-pictures") }
#Preview("rows-select") { XbinFixturePreview("rows-select") }
#Preview("separators-chat") { XbinFixturePreview("separators-chat") }
#Preview("icons") { XbinFixturePreview("icons") }
#Preview("ime-field") { XbinFixturePreview("ime-field") }
#Preview("field-gallery") { XbinFixturePreview("field-gallery") }
#Preview("field-code") { XbinFixturePreview("field-code") }
#Preview("field-days") { XbinFixturePreview("field-days") }
#Preview("mail-compose") { XbinFixturePreview("mail-compose") }
#Preview("mail-compose-old-app") { XbinFixturePreview("mail-compose-old-app") }
#Preview("mail-recipients") { XbinFixturePreview("mail-recipients") }
#Preview("mail-edits") { XbinFixturePreview("mail-edits") }
#Preview("mail-letter") { XbinFixturePreview("mail-letter") }
#Preview("markdown") { XbinFixturePreview("markdown") }
#Preview("media") { XbinFixturePreview("media") }
#Preview("message-files") { XbinFixturePreview("message-files") }
#Preview("old-app") { XbinFixturePreview("old-app") }
#Preview("old-app-agent") { XbinFixturePreview("old-app-agent") }
#Preview("notices-empty-progress") { XbinFixturePreview("notices-empty-progress") }
#Preview("menu-choices") { XbinFixturePreview("menu-choices") }
#Preview("pager-cards") { XbinFixturePreview("pager-cards") }
#Preview("pager-letters") { XbinFixturePreview("pager-letters") }
#Preview("picker-styles") { XbinFixturePreview("picker-styles") }
#Preview("search-tokens") { XbinFixturePreview("search-tokens") }
#Preview("search-tokens-plain") { XbinFixturePreview("search-tokens-plain") }
#Preview("sheet-hold-fit") { XbinFixturePreview("sheet-hold-fit") }
#Preview("search-toolbars") { XbinFixturePreview("search-toolbars") }
#Preview("sections-rows") { XbinFixturePreview("sections-rows") }
#Preview("settings-form") { XbinFixturePreview("settings-form") }
#Preview("settings-form-old-app") { XbinFixturePreview("settings-form-old-app") }
#Preview("sheet-open") { XbinFixturePreview("sheet-open") }
#Preview("sheet-stack") { XbinFixturePreview("sheet-stack") }
#Preview("sound-film-map") { XbinFixturePreview("sound-film-map") }
#Preview("split") { XbinFixturePreview("split") }
#Preview("split-collapse") { XbinFixturePreview("split-collapse") }
#Preview("split-single") { XbinFixturePreview("split-single") }
#Preview("stack-layout") { XbinFixturePreview("stack-layout") }
#Preview("steps-kinds") { XbinFixturePreview("steps-kinds") }
#Preview("steps-live") { XbinFixturePreview("steps-live") }
#Preview("steps-old-app") { XbinFixturePreview("steps-old-app") }
#Preview("steps-open") { XbinFixturePreview("steps-open") }
#Preview("structure-nav") { XbinFixturePreview("structure-nav") }
#Preview("tabs") { XbinFixturePreview("tabs") }
#Preview("tabs-bar") { XbinFixturePreview("tabs-bar") }
#Preview("text") { XbinFixturePreview("text") }
#Preview("tile-calendar") { XbinFixturePreview("tile-calendar") }
#Preview("tile-chat") { XbinFixturePreview("tile-chat") }
#Preview("tile-chat-failed") { XbinFixturePreview("tile-chat-failed") }
#Preview("tile-chat-list") { XbinFixturePreview("tile-chat-list") }
#Preview("tile-egress-approver") { XbinFixturePreview("tile-egress-approver") }
#Preview("tile-egress-approver-one") { XbinFixturePreview("tile-egress-approver-one") }
#Preview("tile-egress-approver-view-only") { XbinFixturePreview("tile-egress-approver-view-only") }
#Preview("tile-llm-gw") { XbinFixturePreview("tile-llm-gw") }
#Preview("tile-llm-gw-models") { XbinFixturePreview("tile-llm-gw-models") }
#Preview("tile-prometheus-viewer") { XbinFixturePreview("tile-prometheus-viewer") }
#Preview("tile-prometheus-viewer-metric") { XbinFixturePreview("tile-prometheus-viewer-metric") }
#Preview("tile-s3-archiver") { XbinFixturePreview("tile-s3-archiver") }
#Preview("tile-s3-archiver-settings") { XbinFixturePreview("tile-s3-archiver-settings") }
#Preview("tile-s3-archiver-tile") { XbinFixturePreview("tile-s3-archiver-tile") }
#Preview("tile-sandbox-terminal") { XbinFixturePreview("tile-sandbox-terminal") }
#Preview("tile-sandbox-terminal-keys") { XbinFixturePreview("tile-sandbox-terminal-keys") }
#Preview("tile-sandbox-terminal-screen") { XbinFixturePreview("tile-sandbox-terminal-screen") }
#Preview("tile-traefik") { XbinFixturePreview("tile-traefik") }
#Preview("tile-traefik-site") { XbinFixturePreview("tile-traefik-site") }
#Preview("tile-webhooks") { XbinFixturePreview("tile-webhooks") }
#Preview("tile-webhooks-delivery") { XbinFixturePreview("tile-webhooks-delivery") }
#Preview("tile-webhooks-not-kept") { XbinFixturePreview("tile-webhooks-not-kept") }
#Preview("tile-webhooks-old-app") { XbinFixturePreview("tile-webhooks-old-app") }
#Preview("tile-webhooks-secret") { XbinFixturePreview("tile-webhooks-secret") }
#Preview("tile-counter-go") { XbinFixturePreview("tile-counter-go") }
#Preview("tile-devbox") { XbinFixturePreview("tile-devbox") }
#Preview("tile-mail") { XbinFixturePreview("tile-mail") }
#Preview("tile-mail-letter") { XbinFixturePreview("tile-mail-letter") }
#Preview("tile-mail-html") { XbinFixturePreview("tile-mail-html") }
#Preview("tile-mail-compose") { XbinFixturePreview("tile-mail-compose") }
#Preview("tile-mail-select") { XbinFixturePreview("tile-mail-select") }
#Preview("tile-mail-assistant") { XbinFixturePreview("tile-mail-assistant") }
#Preview("widget-counter") { XbinFixturePreview("widget-counter") }
#Preview("widget-wide") { XbinFixturePreview("widget-wide") }
// the control kit (D350): its cards and its gallery
#Preview("card-charts") { XbinFixturePreview("card-charts") }
#Preview("card-controls") { XbinFixturePreview("card-controls") }
#Preview("card-controls-small") { XbinFixturePreview("card-controls-small") }
#Preview("card-loading") { XbinFixturePreview("card-loading") }
#Preview("card-ops") { XbinFixturePreview("card-ops") }
#Preview("card-ops-medium") { XbinFixturePreview("card-ops-medium") }
#Preview("card-ops-small") { XbinFixturePreview("card-ops-small") }
#Preview("card-people") { XbinFixturePreview("card-people") }
#Preview("card-people-small") { XbinFixturePreview("card-people-small") }
#Preview("card-stepper") { XbinFixturePreview("card-stepper") }
#Preview("kit-gallery") { XbinFixturePreview("kit-gallery") }
#Preview("kit-moments") { XbinFixturePreview("kit-moments") }
#Preview("kit-moments-old-app") { XbinFixturePreview("kit-moments-old-app") }
#Preview("card-schedule") { XbinFixturePreview("card-schedule") }
#Preview("old-app-kit") { XbinFixturePreview("old-app-kit") }
#Preview("tile-counter-card") { XbinFixturePreview("tile-counter-card") }
#Preview("tile-counter-card-small") { XbinFixturePreview("tile-counter-card-small") }
#Preview("tile-agent-card") { XbinFixturePreview("tile-agent-card") }
#Preview("tile-agent-card-small") { XbinFixturePreview("tile-agent-card-small") }
#Preview("tile-agent-card-large") { XbinFixturePreview("tile-agent-card-large") }
#Preview("tile-agent-card-old-kit") { XbinFixturePreview("tile-agent-card-old-kit") }
#Preview("tile-calendar-card") { XbinFixturePreview("tile-calendar-card") }
#Preview("tile-calendar-card-small") { XbinFixturePreview("tile-calendar-card-small") }
#Preview("tile-calendar-day") { XbinFixturePreview("tile-calendar-day") }
#Preview("tile-calendar-new") { XbinFixturePreview("tile-calendar-new") }
#Preview("tile-calendar-week") { XbinFixturePreview("tile-calendar-week") }
#Preview("tile-calendar-card-old-kit") { XbinFixturePreview("tile-calendar-card-old-kit") }
#Preview("tile-chat-card") { XbinFixturePreview("tile-chat-card") }
#Preview("tile-egress-approver-card") { XbinFixturePreview("tile-egress-approver-card") }
#Preview("tile-llm-gw-card") { XbinFixturePreview("tile-llm-gw-card") }
#Preview("tile-prometheus-viewer-card") { XbinFixturePreview("tile-prometheus-viewer-card") }
#Preview("tile-s3-archiver-card") { XbinFixturePreview("tile-s3-archiver-card") }
#Preview("tile-sandbox-terminal-card") { XbinFixturePreview("tile-sandbox-terminal-card") }
#Preview("tile-traefik-card") { XbinFixturePreview("tile-traefik-card") }
#Preview("tile-webhooks-card") { XbinFixturePreview("tile-webhooks-card") }
#Preview("tile-email-card") { XbinFixturePreview("tile-email-card") }
#Preview("tile-email") { XbinFixturePreview("tile-email") }
#Preview("tile-email-card-small") { XbinFixturePreview("tile-email-card-small") }
#Preview("tile-email-compose") { XbinFixturePreview("tile-email-compose") }
#Preview("tile-email-letter") { XbinFixturePreview("tile-email-letter") }
#Preview("tile-email-card-refused") { XbinFixturePreview("tile-email-card-refused") }
#Preview("tile-coding-sandbox-card") { XbinFixturePreview("tile-coding-sandbox-card") }
#Preview("tile-coding-sandbox-box") { XbinFixturePreview("tile-coding-sandbox-box") }
#Preview("tile-coding-sandbox") { XbinFixturePreview("tile-coding-sandbox") }
#Preview("tile-coding-sandbox-card-small") { XbinFixturePreview("tile-coding-sandbox-card-small") }
#Preview("tile-coding-sandbox-card-ungranted") { XbinFixturePreview("tile-coding-sandbox-card-ungranted") }
#Preview("tile-coding-sandbox-new") { XbinFixturePreview("tile-coding-sandbox-new") }
#Preview("tile-coding-sandbox-settings") { XbinFixturePreview("tile-coding-sandbox-settings") }
#Preview("tile-scm-github-card") { XbinFixturePreview("tile-scm-github-card") }
#Preview("tile-scm-github") { XbinFixturePreview("tile-scm-github") }
#Preview("tile-scm-github-card-small") { XbinFixturePreview("tile-scm-github-card-small") }
#Preview("tile-scm-github-card-old-kit") { XbinFixturePreview("tile-scm-github-card-old-kit") }
#Preview("tile-scm-github-card-unset") { XbinFixturePreview("tile-scm-github-card-unset") }
#Preview("tile-scm-github-card-unset-signin") { XbinFixturePreview("tile-scm-github-card-unset-signin") }
#Preview("tile-scm-github-failing") { XbinFixturePreview("tile-scm-github-failing") }
#Preview("tile-scm-github-files") { XbinFixturePreview("tile-scm-github-files") }
#Preview("tile-scm-github-pull") { XbinFixturePreview("tile-scm-github-pull") }
#Preview("tile-scm-github-signin") { XbinFixturePreview("tile-scm-github-signin") }
#Preview("tile-messaging-bridge-card") { XbinFixturePreview("tile-messaging-bridge-card") }
#Preview("tile-messaging-bridge") { XbinFixturePreview("tile-messaging-bridge") }
#Preview("tile-messaging-bridge-card-small") { XbinFixturePreview("tile-messaging-bridge-card-small") }
#Preview("tile-messaging-bridge-connect") { XbinFixturePreview("tile-messaging-bridge-connect") }
#Preview("tile-messaging-bridge-talk") { XbinFixturePreview("tile-messaging-bridge-talk") }
#Preview("tile-starter-card") { XbinFixturePreview("tile-starter-card") }
#Preview("tile-starter") { XbinFixturePreview("tile-starter") }
#Preview("tile-starter-card-wide") { XbinFixturePreview("tile-starter-card-wide") }
#Preview("tile-admin-card") { XbinFixturePreview("tile-admin-card") }
#Preview("tile-admin") { XbinFixturePreview("tile-admin") }
#Preview("tile-admin-card-small") { XbinFixturePreview("tile-admin-card-small") }
#Preview("tile-admin-grant") { XbinFixturePreview("tile-admin-grant") }
#Preview("tile-admin-tile") { XbinFixturePreview("tile-admin-tile") }
#Preview("words-selected") { XbinFixturePreview("words-selected") }
#Preview("workspace-agent") { XbinFixturePreview("workspace-agent") }
#Preview("workspace-agent-empty") { XbinFixturePreview("workspace-agent-empty") }
#Preview("workspace-agent-starting") { XbinFixturePreview("workspace-agent-starting") }
#Preview("workspace-agent-summarised") { XbinFixturePreview("workspace-agent-summarised") }
#Preview("workspace-agent-tile-agents") { XbinFixturePreview("workspace-agent-tile-agents") }

#Preview("chat components") {
    ScrollView {
        VStack(alignment: .leading, spacing: 14) {
            MessageView(message: ChatMessage(id: "u", role: .user, sender: "Ana", text: "Why is checkout slow?", time: "18:02"))
            ThinkingView(thinking: ChatThinking(id: "t", text: "Check the idle timeout.", seconds: 4), isOpen: .constant(true))
            ToolCardView(card: ChatToolCard(id: "c", title: "go test ./...", icon: "terminal", state: .error,
                                            chips: [ChatChip(text: "exit 1", tone: .danger)]),
                         isOpen: .constant(true)) {
                CodeBlock(text: "--- FAIL: TestIdleReuse (0.21s)")
            }
            PlanView(plan: ChatPlan(entries: [.init(text: "Fix", status: .completed), .init(text: "Test", status: .inProgress)]))
            ApprovalView(approval: ChatApproval(id: "a", title: "Run a shell command", text: "rm legacy.go",
                                                options: [ApprovalOption(id: "y", label: "Allow once", kind: "allow_once"),
                                                          ApprovalOption(id: "n", label: "Reject", kind: "reject_once")])) { _, _ in }
            StepView(step: ChatStep(glyph: "✓", text: "Rolled back", tone: .ok))
            ActivityView(activity: ChatActivity(text: "Comparing configs…", live: true))
        }
        .padding()
    }
}

// The workspace agent's components (D233), as the app's own screens may
// build them from plain models.
#Preview("workspace agent components") {
    VStack(spacing: 0) {
        ConnectionView(connection: ConnectionModel(connected: "14 tiles in 3 orgs", not: "6 not connected", model: "big"),
                       onTap: {}, onModel: {})
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                PlanView(plan: ChatPlan(entries: [.init(text: "Look at Orders’ export", status: .completed),
                                                  .init(text: "Rebuild the customer links in Invoices", status: .pending)],
                                        title: "Plan", numbered: true,
                                        tags: [.init(text: "done", icon: "check", tone: .ok), .init(text: "asks you", icon: "shield", tone: .warn)],
                                        note: "Saying go ahead starts step 1. It does not approve step 2: it asks when it is reached."))
                CardView(card: CardModel(title: "Ledger is blocked by a rule", icon: "lock", tone: .warn, badge: "Finance",
                                         note: "This is a rule set by an admin, not something the agent can work around."),
                         buttonCount: 2) {
                    Text(verbatim: "Finance allows private models only.").font(.subheadline)
                } buttons: {
                    Button("Change the model…") {}.xbinSecondary()
                    Button("Open scope") {}.xbinSecondary()
                }
                TrustedPlaceholder(title: XbinTrustedNode.request(id: "rq_1", kind: "call").placeholderTitle, session: false)
                TrustedPlaceholder(title: XbinTrustedNode.session(id: "ts_1", tile: "apps/orders").placeholderTitle, session: true)
                TranscriptEmptyView(empty: TranscriptEmpty(
                    title: "Ask for an outcome", text: "The workspace agent plans the work and asks you before anything changes.",
                    lists: [.init(id: 0, title: "It can", items: ["Look across your 14 connected tiles", "Remember what you tell it"])],
                    suggestionsTitle: "Try one — from your tiles",
                    suggestions: [.init(id: "fix", kind: "Fix", text: "Team calendar’s last sync failed. Find out why.")])) { _ in }
            }
            .padding()
        }
        ComposerView(composer: ChatComposer(placeholder: "Ask for an outcome…",
                                            context: [ChatContextChip(id: "apps/orders", label: "About Orders", icon: "box")],
                                            replies: [ChatReply(id: "go", label: "Go ahead"), ChatReply(id: "change", label: "Change the plan")],
                                            hint: "Say what you want and how you’ll know it’s done."),
                     text: .constant(""), onSend: { _ in },
                     extras: ComposerExtras(onContext: { _ in }, onRemoveContext: { _ in }, onReply: { _ in }))
    }
}
#endif

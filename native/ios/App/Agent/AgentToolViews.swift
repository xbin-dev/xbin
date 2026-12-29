import SwiftUI
import UIKit
import XbinAgent
import XbinCore
import XbinRenderer
import XbinTerm

// A tool card's views (moved out of AgentScreen.swift, which keeps the
// screen and its rows): what an opened card shows inline, and the call
// full screen.

/// What an opened tool card shows inline: its diff, the tail of its output
/// (ANSI already stripped to styled text), a subagent's own steps.
struct ToolContentView: View {
    let tool: ToolCall
    let model: AgentScreenModel
    @Environment(\.sessionTiles) private var on

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            // the pictures it showed the agent (D398): what an image read's card is about
            if Media.shows(tool) { CallImagesView(tool: tool, media: model.media) }
            if let set = ChangeSet(tool: tool, tiles: on.wire ?? []) {
                ChangedFilesList(set: set) { model.openReview(set, at: $0) }
            }
            if !tool.output.isEmpty {
                let v = tool.outputView(maxCharacters: 4000, maxLines: 30)
                Text(verbatim: v.tail.plain)
                    .font(.caption.monospaced())
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if v.hiddenLines > 0 {
                    Button("Show all (\(v.hiddenLines) more lines)") { model.detail = tool }.font(.caption)
                }
            } else if tool.diffs.isEmpty, tool.images.isEmpty || tool.kind != .read {
                ForEach(Array(tool.texts().enumerated()), id: \.offset) { _, s in
                    Text(verbatim: s).font(.callout).frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            if !tool.children.isEmpty {
                TranscriptView(follow: false, nested: true) {
                    ForEach(tool.children) { c in AgentItemView(model: model, item: c, isOpen: model.nestedOpen(c.id)) }
                }
            }
        }
    }
}

/// A tool call full screen: the whole output, every changed file (a file's
/// diff pushed, D210).
struct ToolDetailSheet: View {
    let tool: ToolCall
    let source: ReviewSource
    @State private var path: [Int] = []
    @Environment(\.dismiss) private var dismiss
    @Environment(\.sessionTiles) private var on

    var body: some View {
        let set = ChangeSet(tool: tool, tiles: on.wire ?? [])
        NavigationStack(path: $path) {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    if !tool.command.isEmpty {
                        Text(verbatim: tool.command).font(.callout.monospaced()).textSelection(.enabled)
                    }
                    if let set { ChangedFilesList(set: set, limit: 200) { i in path = [i ?? 0] } } // every file (xbind reports 200 at most)
                    if !tool.output.isEmpty {
                        Text(verbatim: tool.outputView(maxCharacters: 400_000).full.plain)
                            .font(.caption.monospaced())
                            .textSelection(.enabled)
                    }
                    if let raw = tool.rawInputText, tool.output.isEmpty, tool.diffs.isEmpty {
                        Text(verbatim: raw).font(.caption.monospaced()).textSelection(.enabled)
                    }
                }
                .padding()
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .navigationTitle(Text(verbatim: tool.headline))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
            .navigationDestination(for: Int.self) { i in
                if let set { FileReviewScreen(set: set, source: source, index: i, onDone: { dismiss() }) }
            }
        }
    }
}

import SwiftUI
import XbinCore
import XbinRenderer

/// "Reload held" (D344; the web's tile-window status bar chip,
/// frame-hold.js): while a coding agent works on the tile its saves wait
/// for the end of its turn — this says so with the number of changed files,
/// and Reload now builds and reloads it at once, one tap, wearing the
/// working mark until xbind answers; a failed build says its phase and the
/// first line of the error under it. Nothing while the tile isn't held with
/// files waiting. Each fact its own element (no "·").
struct TileHoldBar: View {
    let model: TileHoldModel
    @ScaledMetric(relativeTo: .subheadline) private var minHeight: CGFloat = 40

    var body: some View {
        if model.shown, let h = model.hold {
            let working = model.busy || h.building
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 8) {
                    Image(systemName: model.error.isEmpty ? "pause.circle" : "exclamationmark.octagon")
                        .foregroundStyle(model.error.isEmpty ? XbinColor.muted : XbinColor.danger)
                        .accessibilityHidden(true)
                    Text(verbatim: TileHoldWords.label).font(.subheadline.weight(.semibold))
                    Text(verbatim: TileHoldWords.files(h.changed)).font(.caption.monospacedDigit()).foregroundStyle(XbinColor.muted)
                        .accessibilityIdentifier("tile-hold-files")
                    Spacer(minLength: 8)
                    Button(working ? TileHoldWords.reloading : TileHoldWords.reloadNow) { Task { await model.reloadNow() } }
                        .xbinSecondary()
                        .controlSize(.small)
                        .disabled(working)
                        .accessibilityLabel(Text(verbatim: TileHoldWords.reloadNow))
                        .accessibilityValue(Text(verbatim: working ? TileHoldWords.reloading : ""))
                        .accessibilityIdentifier("tile-hold-reload")
                }
                if !model.error.isEmpty {
                    Text(verbatim: model.error).font(.footnote).foregroundStyle(XbinColor.danger)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                        .accessibilityIdentifier("tile-hold-error")
                }
            }
            .padding(.horizontal, 12).padding(.vertical, 6)
            .frame(maxWidth: .infinity, minHeight: minHeight, alignment: .leading)
            .background(XbinColor.surface)
            .liveMark(working ? .work : nil)
            .accessibilityElement(children: .contain)
            .accessibilityLabel(Text(verbatim: "\(TileHoldWords.label), \(TileHoldWords.files(h.changed))"))
            .accessibilityHint(Text(verbatim: TileHoldWords.explanation(h, more: model.more)))
            .accessibilityIdentifier("tile-hold")
        }
    }
}

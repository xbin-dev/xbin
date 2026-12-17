import SwiftUI
import XbinCore
import XbinRenderer

/// "Why?" about one message, in the compact sheet (D355, D356): the
/// question, the model the server's offer names first and the budget an
/// answer may spend — said before it starts, never the app's own numbers —
/// then its progress with the one working mark and Stop, then the answer's
/// claims, each verified citation a quoted block and a claim without one
/// "not supported by the request". Where the source starts no analysis (a
/// tile agent session in this release answers `unsupported`) it says so.
struct TraceWhySection: View {
    let model: TraceSheetModel

    var body: some View {
        @Bindable var m = model
        Section(TraceWords.why) {
            if let refused = m.analysesRefused {
                Text(verbatim: refused).font(.footnote).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("trace-why-refused")
            } else if let offer = m.analyses.offer {
                if m.asking == nil {
                    TextField("What do you want to know?", text: $m.question, axis: .vertical)
                        .lineLimit(1...4)
                        .accessibilityIdentifier("trace-why-question")
                    VStack(alignment: .leading, spacing: 2) {
                        Text(verbatim: "Model: \(offer.pick)").font(.caption.monospaced())
                        Text(verbatim: "Asking why: \(TraceFormat.budget(offer.why)). On your quota.").font(.caption)
                    }
                    .foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("trace-why-budget")
                    Button("Ask") { Task { await m.ask() } }
                        .xbinPrimary()
                        .disabled(m.question.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        .accessibilityIdentifier("trace-why-ask")
                }
                if let a = m.asking {
                    HStack(spacing: 8) {
                        Text(verbatim: "Asking: \(a.progress.isEmpty ? a.status : a.progress)"
                             + (a.used.map { ", " + TraceFormat.used($0, of: m.askBudget) } ?? ""))
                            .font(.footnote).lineLimit(2)
                        Spacer(minLength: 0)
                        Button("Stop", role: .destructive) { Task { await m.stop() } }
                            .controlSize(.small)
                            .accessibilityIdentifier("trace-why-stop")
                    }
                    .padding(.vertical, 4)
                    .liveMark(.work)
                    .accessibilityIdentifier("trace-why-working")
                }
            } else {
                Text(verbatim: TraceFormat.refusedUnsupported).font(.footnote).foregroundStyle(XbinColor.muted)
            }
            if let p = m.askProblem {
                Text(verbatim: p).font(.footnote).foregroundStyle(XbinColor.danger)
            }
            if let a = m.answer, a.status == "done" {
                ForEach(Array(a.claims.enumerated()), id: \.offset) { _, c in TraceClaimRow(claim: c) }
            }
        }
    }
}

/// One claim: its words, then each verified citation as a quoted block.
private struct TraceClaimRow: View {
    let claim: TraceClaim
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(verbatim: claim.text).font(.subheadline)
            if claim.supported {
                ForEach(Array(claim.verified.enumerated()), id: \.offset) { _, c in
                    Text(verbatim: c.quote)
                        .font(.footnote)
                        .padding(.leading, 8)
                        .overlay(alignment: .leading) { Rectangle().fill(XbinColor.border).frame(width: 2) }
                        .accessibilityLabel(Text(verbatim: "Quoted from the request: \(c.quote)"))
                }
            } else {
                Text(verbatim: TraceFormat.notSupported).font(.caption.weight(.semibold))
                    .padding(.horizontal, 6).padding(.vertical, 2)
                    .background(XbinColor.danger.opacity(0.12), in: .xbinPlate)
                    .foregroundStyle(XbinColor.danger)
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("trace-claim")
    }
}

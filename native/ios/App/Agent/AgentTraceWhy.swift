import SwiftUI
import XbinCore
import XbinRenderer

/// "Why?" about one message, in the compact sheet (D355, D356): the
/// question, the model the server's offer names first and the budget an
/// answer may spend — said before it starts, never the app's own numbers —
/// then its progress with the one working mark and Stop, then the answer's
/// claims, each citation a quoted block marked verified, verified and moved,
/// or not supported, a claim without a verified one "not supported by the
/// request", and the citations the host rejected (analyses.js `citeView`,
/// `rejected`). Where the source starts no analysis it says why, in the
/// refusal's own words (D356: xbind's for a tile agent session).
struct TraceWhySection: View {
    let model: TraceSheetModel

    var body: some View {
        @Bindable var m = model
        Section(TraceWords.why) {
            if let refused = m.analysesRefused {
                Text(verbatim: refused).font(.footnote).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("trace-why-refused")
            } else if let offer = m.analyses.offer {
                // what it is about (D366): the element, as the web's form and answer show it
                TraceAboutRows(open: m.open)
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
                    // a failed or stopped Why: said once, with Ask again (the same question about the same element)
                    if let a = m.answer, let words = a.endWords {
                        TraceEndedRow(chip: a.endChip ?? "", words: words, note: a.againNote)
                    }
                    Button(m.answer?.ended == true ? m.answer?.againLabel ?? "Ask again" : "Ask") { Task { await m.ask() } }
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
                Text(verbatim: TraceFormat.refused(code: "unsupported", why: "")).font(.footnote).foregroundStyle(XbinColor.muted)
            }
            if let p = m.askProblem {
                Text(verbatim: p).font(.footnote).foregroundStyle(XbinColor.danger)
            }
            if let a = m.answer, a.status == "done" {
                ForEach(Array(a.claims.enumerated()), id: \.offset) { _, c in TraceClaimRow(claim: c) }
                if !a.rejected.isEmpty { TraceRejectedRow(cites: a.rejected) }
            }
        }
    }
}

/// "About message m40." and the element under its label — its first lines,
/// Show all (analyses.js `elementView`); "not kept" where the screen that
/// asked had no text for it.
private struct TraceAboutRows: View {
    let open: TraceOpen
    @State private var all = false

    var body: some View {
        let words = TraceAbout.words(open.at)
        if !words.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                Text(verbatim: words).font(.caption).foregroundStyle(XbinColor.muted)
                if let a = open.about {
                    HStack {
                        Text(verbatim: a.label).font(.caption2.weight(.semibold)).foregroundStyle(XbinColor.muted)
                        Spacer(minLength: 0)
                        if a.isLong {
                            Button(all ? "Show less" : "Show all") { all.toggle() }
                                .font(.caption2.weight(.semibold)).buttonStyle(.borderless)
                                .accessibilityIdentifier("trace-about-all")
                        }
                    }
                    Text(verbatim: a.text.isEmpty ? TraceAbout.notKept : all ? a.text : a.head)
                        .font(.footnote.monospaced())
                        .foregroundStyle(a.text.isEmpty ? XbinColor.muted : XbinColor.text)
                        .padding(8)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(XbinColor.fill, in: .xbinPlate)
                        .textSelection(.enabled)
                        .accessibilityIdentifier("trace-about-text")
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("trace-about")
        }
    }
}

/// A Why that failed or was stopped: its chip, why (once), and what Ask
/// again does.
private struct TraceEndedRow: View {
    let chip: String
    let words: String
    let note: String

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(verbatim: chip).font(.caption2.weight(.semibold))
                .padding(.horizontal, 6).padding(.vertical, 1)
                .background(XbinColor.danger.opacity(0.12), in: .xbinPlate)
                .foregroundStyle(XbinColor.danger)
            Text(verbatim: words).font(.footnote).foregroundStyle(XbinColor.danger)
                .accessibilityIdentifier("trace-why-ended")
            Text(verbatim: note).font(.caption).foregroundStyle(XbinColor.muted)
        }
        .accessibilityElement(children: .combine)
    }
}

/// One claim: its words, a claim without a verified citation marked so,
/// then each citation as a quoted block with its mark.
private struct TraceClaimRow: View {
    let claim: TraceClaim
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(verbatim: claim.text).font(.subheadline)
            if !claim.supported { TraceNotSupported() }
            ForEach(Array(claim.cites.enumerated()), id: \.offset) { _, c in TraceQuote(quote: c.quote, mark: TraceFormat.citeMark(c), ok: c.ok) }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("trace-claim")
    }
}

/// "not supported by the request", on the danger tint.
private struct TraceNotSupported: View {
    var body: some View {
        Text(verbatim: TraceFormat.notSupported).font(.caption.weight(.semibold))
            .padding(.horizontal, 6).padding(.vertical, 2)
            .background(XbinColor.danger.opacity(0.12), in: .xbinPlate)
            .foregroundStyle(XbinColor.danger)
    }
}

/// A quoted block and its mark beneath (verified, verified and moved, not supported, or why it was rejected).
private struct TraceQuote: View {
    let quote: String
    let mark: String
    let ok: Bool
    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(verbatim: quote).font(.footnote).foregroundStyle(ok ? XbinColor.text : XbinColor.muted)
            Text(verbatim: mark).font(.caption2).foregroundStyle(ok ? XbinColor.muted : XbinColor.danger)
        }
        .padding(.leading, 8)
        .overlay(alignment: .leading) { Rectangle().fill(ok ? XbinColor.border : XbinColor.danger.opacity(0.5)).frame(width: 2) }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text(verbatim: "Quoted from the request: \(quote). \(mark)"))
        .accessibilityIdentifier(ok ? "trace-cite-ok" : "trace-cite-no")
    }
}

/// The citations the host rejected in the last round, each with why.
private struct TraceRejectedRow: View {
    let cites: [TraceCite]
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(verbatim: TraceFormat.rejectedTitle).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
            ForEach(Array(cites.enumerated()), id: \.offset) { _, c in TraceQuote(quote: c.quote, mark: c.why, ok: false) }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("trace-rejected")
    }
}

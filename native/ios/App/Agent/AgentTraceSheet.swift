import Observation
import SwiftUI
import XbinCore
import XbinRenderer

// The compact sheet (D355, iPhone): "Diagnose context"'s first stop on a
// phone, the web debugger one tap further. What it shows is what xbind
// serves for a tile agent session (docs/protocol/trace.md): the truth of
// what xbind holds (exact, reconstructed, as xbind saw it over ACP,
// unknown), the totals, the context's size per call with its compactions,
// the findings — where the source runs its detectors (`caps.findings`;
// elsewhere they are JavaScript and run in the full debugger, which the
// sheet says) — and the newest finished overview's phases. "Why?" on a
// message asks an analysis where the source serves one (`caps.analyse`,
// the offer's first model, the budget said before starting), and says so
// plainly where it doesn't. Read with the device's session: a session's
// trace is its own person's, and the app is that person.

/// Where the full debugger should open from the sheet: a node and a view.
struct TraceJump { var at: String; var view: String }

@MainActor
@Observable
final class TraceSheetModel {
    let workspace: WorkspaceModel
    let open: TraceOpen
    private(set) var head: TraceHead?
    private(set) var curve = TraceCurve()
    /// nil: the source runs no detectors (the full debugger does).
    private(set) var findings: [TraceFinding]?
    private(set) var analyses = TraceAnalyses()
    /// Why analyses can't be asked here, in the web's words (nil: they can).
    private(set) var analysesRefused: String?
    private(set) var failed: String?
    /// The head was refused as a read this source doesn't serve (a session
    /// xbind keeps no model requests of): said quietly — it is no failure,
    /// the full debugger draws what xbind saw over ACP.
    private(set) var onlyACP = false
    private(set) var loaded = false

    // Why? on a message
    var question = ""
    private(set) var asking: TraceAnalysis?
    private(set) var askBudget: TraceBudget?
    private(set) var answer: TraceAnalysis?
    private(set) var askProblem: String?
    @ObservationIgnored private var poll: Task<Void, Never>?

    init(workspace: WorkspaceModel, open: TraceOpen) {
        self.workspace = workspace
        self.open = open
        if open.view == "why" { question = "Why did the agent write this here?" }
    }

    /// The message a Why? is about (`msg:<id>` → its id), "" for none.
    var whyMsg: String { open.view == "why" && open.at.hasPrefix("msg:") ? String(open.at.dropFirst(4)) : "" }

    private func get(_ req: APIRequest?) async -> (JSONValue?, TraceRefusal?) {
        guard let req else { return (nil, TraceRefusal(code: "bad_request", error: "not a trajectory")) }
        do {
            let r = try await workspace.auth.send(req)
            if let refusal = TraceRefusal.of(r) { return (nil, refusal) }
            return (try? r.json(), nil)
        } catch {
            return (nil, TraceRefusal(code: "offline", error: workspace.describe(error)))
        }
    }

    func load() async {
        let (h, refused) = await get(TraceRoute.head(open.target))
        guard let h else {
            onlyACP = refused?.code == "unsupported"
            failed = refused?.words ?? "xbind could not be reached."
            // Why? on a message of a session xbind keeps no requests of: not available, in the refusal's own words
            if onlyACP, let r = refused { analysesRefused = TraceFormat.refused(code: r.code, why: r.why) }
            loaded = true
            return
        }
        let hd = TraceHead(json: h)
        head = hd
        async let c = get(TraceRoute.calls(open.target))
        async let f: (JSONValue?, TraceRefusal?) = hd.caps.findings ? get(TraceRoute.findings(open.target)) : (nil, nil)
        async let a = get(TraceRoute.analyses(open.target))
        let (cj, _) = await c
        curve = TraceCurve(json: cj)
        let (fj, _) = await f
        findings = hd.caps.findings ? TraceFinding.list(fj) : nil
        let (aj, ar) = await a
        analyses = TraceAnalyses(json: aj)
        // a refusal in its own words (a session whose requests were not kept says so); a head that says no, plainly —
        // Why? is offered only where caps.analyse is true (D356; xbind's for a tile agent session)
        if let ar { analysesRefused = TraceFormat.refused(code: ar.code, why: ar.why) }
        else if !hd.caps.analyse { analysesRefused = TraceFormat.cannotStart(source: hd.source, xbind: open.pageFragment != nil) }
        loaded = true
    }

    /// "Why?": an analysis of kind why about the message, on the model the
    /// offer names first; its progress read until it ends.
    func ask() async {
        guard asking == nil, let offer = analyses.offer else { return }
        let q = question.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty else { askProblem = "Say what you want to know: the question is what the analyst answers."; return }
        askProblem = nil
        answer = nil
        askBudget = offer.why
        let (j, refused) = await get(TraceRoute.why(open.target, question: q, model: offer.pick, msg: whyMsg))
        guard let id = j?["id"]?.stringValue else {
            askProblem = refused.map { TraceFormat.refused(code: $0.code, why: $0.why) } ?? "It didn't start."
            return
        }
        askBudget = TraceBudget(json: j?["budget"]) ?? askBudget
        asking = TraceAnalysis(json: ["id": .string(id), "kind": "why", "status": .string(j?["status"]?.stringValue ?? "queued")])
        poll?.cancel()
        poll = Task { [weak self] in await self?.follow(id) }
    }

    private func follow(_ id: String) async {
        while !Task.isCancelled {
            try? await Task.sleep(nanoseconds: 1_500_000_000)
            let (j, _) = await get(TraceRoute.analysis(open.target, id))
            guard let a = TraceAnalysis(json: j) else { continue }
            if a.running { asking = a; continue }
            asking = nil
            answer = a // a failed or stopped one is said once, by its ended block (TraceWhySection)
            return
        }
    }

    func stop() async {
        guard let id = asking?.id else { return }
        _ = await get(TraceRoute.stop(open.target, id))
    }

    func close() { poll?.cancel() }
}

struct TraceSheetView: View {
    let workspace: WorkspaceModel
    let open: TraceOpen
    let openFull: (TraceJump?) -> Void
    @State private var model: TraceSheetModel?

    var body: some View {
        NavigationStack {
            Group {
                if let m = model, m.loaded { content(m) } else { TraceSheetLoading() }
            }
            .navigationTitle(TraceWords.item)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(TraceWords.openFull) { openFull(model?.whyMsg.isEmpty == false ? TraceJump(at: open.at, view: "why") : nil) }
                        .accessibilityIdentifier("trace-open-full")
                }
            }
        }
        .presentationDetents([.medium, .large])
        .task {
            if model == nil {
                let m = TraceSheetModel(workspace: workspace, open: open)
                model = m
                await m.load()
            }
        }
        .onDisappear { model?.close() }
    }

    @ViewBuilder private func content(_ m: TraceSheetModel) -> some View {
        List {
            if let f = m.failed {
                Section {
                    if m.onlyACP {
                        let t = TraceFormat.truthOf("acp", notes: 0)
                        VStack(alignment: .leading, spacing: 4) {
                            Text(verbatim: t.label).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.info)
                                .accessibilityIdentifier("trace-truth")
                            Text(verbatim: f).font(.callout).foregroundStyle(XbinColor.muted).accessibilityIdentifier("trace-failed")
                        }
                    } else {
                        Text(verbatim: f).font(.callout).foregroundStyle(XbinColor.danger).accessibilityIdentifier("trace-failed")
                    }
                }
                if m.head == nil, !m.whyMsg.isEmpty, let r = m.analysesRefused {
                    Section(TraceWords.why) {
                        Text(verbatim: r).font(.footnote).foregroundStyle(XbinColor.muted).accessibilityIdentifier("trace-why-refused")
                    }
                }
            }
            if let h = m.head {
                Section {
                    TraceHeadRow(head: h, title: open.title)
                    TraceFactsGrid(facts: h.facts(findings: m.findings))
                    if h.calls > 0 {
                        TraceSparkline(curve: m.curve, window: h.window)
                    } else {
                        Text(verbatim: TraceWords.noCalls).font(.footnote).foregroundStyle(XbinColor.muted)
                    }
                }
                if !m.whyMsg.isEmpty { TraceWhySection(model: m) }
                Section("Findings") { findings(m) }
                if let o = TraceAnalysis.newestOverview(m.analyses.items) {
                    Section("How it went") {
                        ForEach(Array(o.phases.enumerated()), id: \.offset) { _, p in
                            VStack(alignment: .leading, spacing: 2) {
                                HStack(spacing: 6) {
                                    Text(verbatim: p.title).font(.subheadline.weight(.semibold))
                                    Text(verbatim: p.kind).font(.caption2.weight(.semibold)).textCase(.uppercase).foregroundStyle(XbinColor.muted)
                                    Spacer(minLength: 0)
                                    Text(verbatim: p.from == p.to ? "call \(p.from)" : "calls \(p.from)–\(p.to)").font(.caption.monospacedDigit())
                                        .foregroundStyle(XbinColor.muted)
                                }
                                if !p.summary.isEmpty { Text(verbatim: p.summary).font(.footnote) }
                                if !p.outcome.isEmpty { Text(verbatim: p.outcome).font(.footnote).foregroundStyle(XbinColor.muted) }
                            }
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .environment(\.defaultMinListRowHeight, 32)
    }

    @ViewBuilder private func findings(_ m: TraceSheetModel) -> some View {
        if let list = m.findings {
            if list.isEmpty {
                Text(verbatim: TraceWords.noFindings).font(.footnote).foregroundStyle(XbinColor.muted)
            }
            ForEach(list) { f in
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Image(systemName: XbinGlyphs.status(f.severity == "bad" ? "error" : f.severity == "warn" ? "warn" : "info").symbol)
                        .foregroundStyle(f.severity == "bad" ? XbinColor.danger : f.severity == "warn" ? XbinColor.warn : XbinColor.info)
                        .accessibilityLabel(Text(verbatim: f.severity))
                    VStack(alignment: .leading, spacing: 2) {
                        Text(verbatim: f.title + (f.possible ? " (possible)" : "")).font(.subheadline)
                        if !f.text.isEmpty { Text(verbatim: f.text).font(.footnote).foregroundStyle(XbinColor.muted) }
                    }
                }
                .accessibilityIdentifier("trace-finding")
            }
        } else {
            Button { openFull(TraceJump(at: "", view: "findings")) } label: {
                Text(verbatim: TraceWords.findingsInFull).font(.footnote).multilineTextAlignment(.leading)
            }
            .accessibilityIdentifier("trace-findings-full")
        }
    }
}

/// The sheet's grey layout while the head is read.
private struct TraceSheetLoading: View {
    var body: some View {
        List {
            Section {
                ForEach(0..<4, id: \.self) { i in
                    RoundedRectangle(cornerRadius: 3).fill(XbinColor.fill).frame(width: i == 0 ? 180 : nil, height: i == 3 ? 56 : 14)
                }
            }
            Section { ForEach(0..<3, id: \.self) { _ in RoundedRectangle(cornerRadius: 3).fill(XbinColor.fill).frame(height: 14) } }
        }
        .listStyle(.insetGrouped)
        .accessibilityLabel(Text(verbatim: TraceWords.loading))
    }
}

/// The agent, the title and the truth chip, with what the whole trajectory can't show.
private struct TraceHeadRow: View {
    let head: TraceHead
    let title: String
    var body: some View {
        let t = head.truthChip
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                Text(verbatim: head.title.isEmpty ? title : head.title).font(.headline).lineLimit(2)
                Spacer(minLength: 0)
                Text(verbatim: t.label).font(.caption.weight(.semibold))
                    .padding(.horizontal, 6).padding(.vertical, 2)
                    .background(tone(t.tone).opacity(0.14), in: .xbinPlate)
                    .foregroundStyle(tone(t.tone))
                    .accessibilityLabel(Text(verbatim: t.long))
                    .accessibilityIdentifier("trace-truth")
            }
            if !head.agent.isEmpty || !head.models.isEmpty {
                HStack(spacing: 6) {
                    if !head.agent.isEmpty { Text(verbatim: head.agent) }
                    ForEach(head.models, id: \.self) { Text(verbatim: $0).font(XbinFont.code) }
                }
                .font(.caption).foregroundStyle(XbinColor.muted)
            }
            Text(verbatim: t.long).font(.caption).foregroundStyle(XbinColor.muted)
            ForEach(head.notes, id: \.self) { n in
                Text(verbatim: n).font(.caption).foregroundStyle(XbinColor.muted)
            }
        }
    }
    private func tone(_ t: String) -> Color {
        switch t { case "ok": return XbinColor.ok; case "warn": return XbinColor.warn; case "info": return XbinColor.info; default: return XbinColor.muted }
    }
}

/// The totals as label and value cells: each fact an element of its own.
private struct TraceFactsGrid: View {
    let facts: [TraceFact]
    var body: some View {
        LazyVGrid(columns: [GridItem(.adaptive(minimum: 84), spacing: 8, alignment: .leading)], alignment: .leading, spacing: 6) {
            ForEach(Array(facts.enumerated()), id: \.offset) { _, f in
                VStack(alignment: .leading, spacing: 0) {
                    Text(verbatim: f.value).font(.subheadline.monospacedDigit().weight(.semibold))
                    // the small words beside the value (the web head's: "84% cached", "12k missed", "no miss")
                    if !f.small.isEmpty {
                        Text(verbatim: f.small).font(.caption2.monospacedDigit()).foregroundStyle(f.warn ? XbinColor.warn : XbinColor.muted)
                    }
                    Text(verbatim: f.label).font(.caption2).foregroundStyle(XbinColor.muted)
                }
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("trace-fact:\(f.label)")
            }
        }
        .accessibilityIdentifier("trace-totals")
    }
}

/// The context's size per call: a line, its compactions as ticks, the
/// window as a dashed rule when known.
private struct TraceSparkline: View {
    let curve: TraceCurve
    let window: Int?
    var body: some View {
        let peak = max(curve.peak, window ?? 0, 1)
        VStack(alignment: .leading, spacing: 2) {
            ZStack {
                if let w = window { TraceRule(y: Double(w) / Double(peak)).stroke(XbinColor.muted.opacity(0.6), style: StrokeStyle(lineWidth: 1, dash: [3, 3])) }
                TraceTicks(at: curve.compactions, count: curve.tokens.count).stroke(XbinColor.warn, lineWidth: 1)
                TraceLine(values: curve.tokens, peak: peak).stroke(XbinColor.accent, lineWidth: 1.5)
            }
            .frame(height: 56)
            HStack {
                Text(verbatim: "context per call, peak \(TraceFormat.tok(Double(curve.peak)))" + (window.map { " of \(TraceFormat.tok(Double($0)))" } ?? ""))
                Spacer(minLength: 0)
                if !curve.compactions.isEmpty { Text(verbatim: TileDeleteWords.plural(curve.compactions.count, "compaction")).foregroundStyle(XbinColor.warn) }
            }
            .font(.caption2).foregroundStyle(XbinColor.muted)
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("trace-curve")
    }
}

/// The context line: each known value a point, in call order.
private struct TraceLine: Shape {
    let values: [Int]
    let peak: Int
    func path(in r: CGRect) -> Path {
        var p = Path()
        let n = values.count
        var started = false
        for (i, v) in values.enumerated() where v >= 0 {
            let x = n == 1 ? r.midX : r.minX + r.width * CGFloat(i) / CGFloat(n - 1)
            let pt = CGPoint(x: x, y: r.maxY - r.height * CGFloat(v) / CGFloat(max(peak, 1)))
            if started { p.addLine(to: pt) } else { p.move(to: pt); started = true }
        }
        return p
    }
}

/// The compactions: a tick at each call a compaction came right before.
private struct TraceTicks: Shape {
    let at: [Int]
    let count: Int
    func path(in r: CGRect) -> Path {
        var p = Path()
        for i in at {
            let x = count <= 1 ? r.midX : r.minX + r.width * CGFloat(i) / CGFloat(count - 1)
            p.move(to: CGPoint(x: x, y: r.minY))
            p.addLine(to: CGPoint(x: x, y: r.maxY))
        }
        return p
    }
}

/// The window: a rule at its share of the height.
private struct TraceRule: Shape {
    let y: Double
    func path(in r: CGRect) -> Path {
        var p = Path()
        let yy = r.maxY - r.height * CGFloat(min(max(y, 0), 1))
        p.move(to: CGPoint(x: r.minX, y: yy))
        p.addLine(to: CGPoint(x: r.maxX, y: yy))
        return p
    }
}

import SwiftUI
import XbinCore
import XbinRenderer

/// The Delete… sheet (D351; the web's <bx-tile-delete>, its words): the
/// plan from the preview before anything is typed — what stops, every
/// binding and grant unbound by name, what is held and until when, people's
/// data in it, what is never held and what a restore doesn't bring back —
/// or why this tile can't be deleted. Then the path typed (no autocorrect,
/// no capitals); for a workspace admin "Wipe now instead of in 7 days",
/// unticked, with the plain words of what that destroys and the path typed
/// again. The red button is never the default, never reachable by Return,
/// and answers a tap only once it has been there a moment.
struct TileDeleteSheet: View {
    let workspace: WorkspaceModel
    let tile: String
    let done: (JSONValue?) -> Void
    @State private var model: TileDeleteModel?
    @State private var armed = false
    @State private var arming: Task<Void, Never>?
    @FocusState private var typedFocus: Bool
    enum Field { case typed, again }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    if let m = model {
                        switch m.state {
                        case .loading: loading
                        case .missing: say("\(TileDeleteWords.missing("delete")) \(TileDeleteSay.missingTail)", danger: false)
                        case .failed: say(m.error, danger: true)
                        case .refused:
                            say(m.preview?.refusal ?? "", danger: true).accessibilityIdentifier("tile-delete-refusal")
                            if let h = m.preview?.hint, !h.isEmpty { Text(verbatim: h).font(.callout) }
                        case .ready, .busy:
                            if let p = m.preview { plan(m, p) }
                        }
                    } else {
                        loading
                    }
                }
                .padding(16)
                .frame(maxWidth: 640, alignment: .leading)
                .frame(maxWidth: .infinity)
            }
            .background(XbinColor.background)
            .navigationTitle(Text(verbatim: model?.state == .refused ? TileDeleteSay.refusedTitle(tile) : TileDeleteSay.title(tile)))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(model?.state == .ready || model?.state == .busy || model?.state == .loading ? TileDeleteSay.cancel : TileDeleteSay.close) { done(nil) }
                        .disabled(model?.state == .busy)
                        .accessibilityIdentifier("tile-delete-cancel")
                }
            }
        }
        .interactiveDismissDisabled(model?.state == .busy)
        .task {
            if model == nil {
                let m = TileDeleteModel(workspace: workspace, tile: tile)
                model = m
                await m.load()
                if m.state == .ready { typedFocus = true }
            }
        }
        .onChange(of: model?.body) { _, b in rearm(b != nil) }
    }

    /// The button answers only a moment after the typed path makes it ready.
    private func rearm(_ ready: Bool) {
        arming?.cancel()
        armed = false
        guard ready else { return }
        arming = Task { try? await Task.sleep(nanoseconds: 600_000_000); if !Task.isCancelled { armed = true } }
    }

    private var loading: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(verbatim: TileDeleteSay.reading(tile)).font(.callout).foregroundStyle(XbinColor.muted)
            ForEach(0..<6, id: \.self) { i in
                RoundedRectangle(cornerRadius: 3).fill(XbinColor.fill).frame(height: 12).frame(maxWidth: i % 3 == 2 ? 200 : .infinity)
            }
        }
        .accessibilityElement(children: .combine)
    }

    private func say(_ text: String, danger: Bool) -> some View {
        Label { Text(verbatim: text).fixedSize(horizontal: false, vertical: true) } icon: {
            Image(systemName: XbinGlyphs.symbol(danger ? "error" : "info"))
        }
        .font(.callout)
        .foregroundStyle(danger ? XbinColor.danger : XbinColor.text)
    }

    private func head(_ t: String, _ count: String? = nil) -> some View {
        HStack(spacing: 6) {
            Text(verbatim: t).font(.subheadline.weight(.semibold))
            if let count { Text(verbatim: count).font(.caption).foregroundStyle(XbinColor.muted) }
        }
        .accessibilityAddTraits(.isHeader)
        .padding(.top, 4)
    }

    private func lines(_ items: [String], _ symbol: String, tone: Color = XbinColor.muted) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(Array(items.enumerated()), id: \.offset) { _, s in
                Label { Text(verbatim: s).fixedSize(horizontal: false, vertical: true) } icon: { Image(systemName: symbol).foregroundStyle(tone) }
                    .font(.callout)
            }
        }
    }

    @ViewBuilder private func plan(_ m: TileDeleteModel, _ p: TileDeleteWords.Preview) -> some View {
        @Bindable var m = m
        let busy = m.state == .busy
        let on = TileDeleteWords.date(p.wipeAt), inN = TileDeleteWords.until(p.wipeAt, now: Date().timeIntervalSince1970 * 1000)
        Text(verbatim: TileDeleteSay.lead(date: on, until: inN)).font(.callout).fixedSize(horizontal: false, vertical: true)
            .accessibilityIdentifier("tile-delete-lead")
        ForEach(Array(p.warnings.enumerated()), id: \.offset) { _, w in
            Label { Text(verbatim: w.text).fixedSize(horizontal: false, vertical: true) } icon: { Image(systemName: XbinGlyphs.symbol("warn")) }
                .font(.callout).foregroundStyle(XbinColor.warn)
        }
        head(TileDeleteSay.stopsNow)
        lines(p.stops, "pause")
        let nb = p.consumers.count + p.own.count, ng = p.grants.count
        head("Unbound and revoked", "\(TileDeleteWords.plural(nb, "binding")), \(TileDeleteWords.plural(ng, "grant"))")
        if nb + ng == 0 {
            Text(verbatim: TileDeleteSay.nothingBound).font(.callout).foregroundStyle(XbinColor.muted)
        } else {
            VStack(alignment: .leading, spacing: 4) {
                // (each line only a workspace admin may put back after this person's restore is marked, with xbind's words)
                ForEach(Array((p.consumers + p.own).enumerated()), id: \.offset) { i, b in
                    UnboundLine(symbol: i < p.consumers.count ? "link" : "powerplug", from: i < p.consumers.count ? b.consumer : "", pill: b.slot,
                                verb: TileDeleteSay.boundTo, to: b.provider, extra: b.route, needsAdmin: b.needsAdmin, why: b.why)
                }
                ForEach(Array(p.grants.enumerated()), id: \.offset) { _, g in
                    UnboundLine(symbol: "key", from: g.from, pill: "", verb: TileDeleteSay.mayUse, to: g.target, extra: g.role,
                                needsAdmin: g.needsAdmin, why: g.why)
                }
            }
            .accessibilityElement(children: .contain) // (its lines keep their own identifiers)
            .accessibilityIdentifier("tile-delete-unbound")
            Text(verbatim: TileDeleteSay.offeredBack(except: p.needsAdmin)).font(.footnote).foregroundStyle(XbinColor.muted)
                .accessibilityIdentifier("tile-delete-offered")
        }
        head(TileDeleteSay.heldUntil(on))
        Text(verbatim: p.held).font(.callout).fixedSize(horizontal: false, vertical: true)
        if !p.people.isEmpty { Text(verbatim: p.people).font(.footnote).foregroundStyle(XbinColor.muted) }
        if !p.partitions.isEmpty {
            Label { Text(verbatim: p.partitions).fixedSize(horizontal: false, vertical: true) } icon: { Image(systemName: "person.2") }.font(.callout)
        }
        if !p.notHeld.isEmpty {
            head(TileDeleteSay.neverHeld)
            lines(p.notHeld, "info.circle")
        }
        head(TileDeleteSay.notBack)
        lines(p.notBack, "xmark")
        Divider().overlay(XbinColor.danger)
        if let wipe = p.wipeNow {
            Toggle(isOn: $m.wipeNow) { Text(verbatim: TileDeleteSay.wipeNowToggle).font(.callout.weight(.semibold)) }
                .tint(XbinColor.danger)
                .disabled(busy)
                .accessibilityIdentifier("tile-delete-wipe-now")
            if m.wipeNow {
                VStack(alignment: .leading, spacing: 8) {
                    lines(wipe, "exclamationmark.triangle.fill", tone: XbinColor.danger)
                    typedField(TileDeleteSay.typeAgain(tile), text: $m.typedWipe, field: .again, busy: busy, id: "tile-delete-typed-again")
                }
                .padding(10)
                .background(XbinColor.dangerBackground, in: .xbinPlate)
                .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.danger, lineWidth: 1) }
            }
        }
        typedField(TileDeleteSay.typeToDelete(tile), text: $m.typed, field: .typed, busy: busy, id: "tile-delete-typed")
        if !m.error.isEmpty { say(m.error, danger: true).accessibilityIdentifier("tile-delete-error") }
        // the red button: at the leading edge, never the default, never Return's
        Button {
            guard armed, m.canDelete else { return }
            Task { if let ans = await m.delete() { done(ans) } }
        } label: {
            Label { Text(verbatim: busy ? TileDeleteSay.deleting : TileDeleteSay.deleteButton(tile, wipeNow: m.wipeNow)) } icon: { Image(systemName: "trash") }
                .frame(minHeight: 44)
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius))
        .tint(XbinColor.danger)
        .foregroundStyle(XbinColor.dangerInk)
        .disabled(!m.canDelete || !armed || busy)
        .accessibilityIdentifier("tile-delete-go")
    }

    private func typedField(_ label: String, text: Binding<String>, field: Field, busy: Bool, id: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(verbatim: label).font(.callout.weight(.semibold))
            TextField(tile, text: text)
                .font(XbinFont.code)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                
                .submitLabel(.done)
                .onSubmit { typedFocus = false } // Return never deletes: it puts the keyboard away
                .modifier(TypedFocus(on: field == .typed, focus: $typedFocus))
                .disabled(busy)
                .padding(10)
                .overlay { RoundedRectangle.xbinPlate.strokeBorder(TileDeleteWords.typedOK(tile, text.wrappedValue) ? XbinColor.danger : XbinColor.borderStrong, lineWidth: 1) }
                .accessibilityLabel(Text(verbatim: label))
                .accessibilityIdentifier(id)
        }
    }
}

/// One binding or grant a delete unbinds, by name: each part an element.
/// needsAdmin: only a workspace admin may put it back after this person's
/// restore — its mark, and xbind's words under it.
struct UnboundLine: View {
    let symbol: String
    let from: String
    let pill: String
    let verb: String
    let to: String
    let extra: String
    var needsAdmin = false
    var why = ""
    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline, spacing: 5) {
                Image(systemName: symbol).foregroundStyle(XbinColor.muted)
                if !from.isEmpty { Text(verbatim: from).font(XbinFont.code) }
                if !pill.isEmpty { Pill(text: pill) }
                Text(verbatim: verb).font(.caption).foregroundStyle(XbinColor.muted)
                Text(verbatim: to).font(XbinFont.code)
                if !extra.isEmpty { Pill(text: extra) }
            }
            if needsAdmin {
                Label { Text(verbatim: TileDeleteSay.needsAdminMark) } icon: { Image(systemName: "lock") }
                    .font(.caption.weight(.semibold)).foregroundStyle(XbinColor.warn)
                if !why.isEmpty { Text(verbatim: why).font(.caption).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true) }
            }
        }
        .font(.callout)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier(needsAdmin ? "unbound-needs-admin" : "unbound-line")
    }
}

private struct Pill: View {
    let text: String
    var body: some View {
        Text(verbatim: text).font(.caption.weight(.semibold))
            .padding(.horizontal, 5).padding(.vertical, 1)
            .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
    }
}

/// The first typed field takes the caret when the plan is shown.
private struct TypedFocus: ViewModifier {
    let on: Bool
    var focus: FocusState<Bool>.Binding
    func body(content: Content) -> some View {
        if on { content.focused(focus) } else { content }
    }
}

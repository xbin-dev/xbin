import SwiftUI
import XbinCore
import XbinRenderer

/// Deleted tiles (D351, D352; the admin console's tab, its words): each
/// record with who deleted it and when, its wipe as a date and a countdown,
/// its state — scheduled, waiting 24 hours, wiping, failed with why. Restore
/// then the re-apply checklist, every row preselected, one button; for a
/// workspace admin Postpone (days) and Wipe now (red, the path typed), and
/// the recovery archive "Download on the web" — a large download with a
/// password, which the admin console's tab makes. A person whose own data a
/// deleted partitioned tile holds sees its row, and downloads theirs from
/// Your partitions.
struct TilesDeletedView: View {
    let workspace: WorkspaceModel
    var focus: String?
    @State private var model: TilesDeletedModel?
    @State private var open: Set<String> = []
    @State private var postponing: DeletedTile?
    @State private var wiping: DeletedTile?
    @State private var landed = false
    @Environment(SceneModel.self) private var scene
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        Group {
            if let m = model { content(m) } else { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity) }
        }
        .navigationTitle(TileDeleteSay.screenTitle)
        .navigationBarTitleDisplayMode(.inline)
        .task {
            if model == nil {
                let m = TilesDeletedModel(workspace: workspace)
                model = m
                await m.load()
                land(m)
            }
        }
        .onDisappear { model?.stop() }
        .sheet(item: Binding(get: { model?.restored.map { RestoredItem(id: $0.record.id) } }, set: { if $0 == nil { model?.restored = nil } })) { _ in
            if let m = model { RestoredSheet(model: m) }
        }
        .sheet(item: $postponing) { r in if let m = model { PostponeSheet(model: m, record: r) } }
        .sheet(item: $wiping) { r in if let m = model { WipeSheet(model: m, record: r) } }
    }

    private struct RestoredItem: Identifiable { var id: String }

    /// The record a link names: opened and in view, once; gone, said.
    private func land(_ m: TilesDeletedModel) {
        guard let f = focus, !landed else { return }
        landed = true
        if m.records.contains(where: { $0.id == f }) { open.insert(f) } else if m.state == .ready { m.note = (false, TileDeleteSay.linkGone) }
    }

    @ViewBuilder private func content(_ m: TilesDeletedModel) -> some View {
        ScrollViewReader { proxy in
            List {
                Section {
                    Text(verbatim: TileDeleteSay.screenAbout).font(.footnote).foregroundStyle(XbinColor.muted)
                    if let n = m.note {
                        Label { Text(verbatim: n.text).fixedSize(horizontal: false, vertical: true) } icon: {
                            Image(systemName: XbinGlyphs.symbol(n.ok ? "ok" : "warn"))
                        }
                        .font(.footnote).foregroundStyle(n.ok ? XbinColor.ok : XbinColor.warn)
                        .accessibilityIdentifier("deleted-note")
                    }
                }
                switch m.state {
                case .loading:
                    Section { ForEach(0..<3, id: \.self) { _ in RoundedRectangle(cornerRadius: 3).fill(XbinColor.fill).frame(height: 14) } }
                case .missing:
                    Section { Text(verbatim: TileDeleteWords.missing("list")).font(.callout) }
                case .failed:
                    Section { Text(verbatim: m.error).font(.callout).foregroundStyle(XbinColor.danger) }
                case .ready:
                    if m.records.isEmpty {
                        Section { Text(verbatim: TileDeleteSay.empty).font(.callout).foregroundStyle(XbinColor.muted).accessibilityIdentifier("deleted-empty") }
                    }
                    ForEach(m.records) { r in Section { row(m, r) }.id(r.id) }
                    if !m.unreadable.isEmpty {
                        Section(TileDeleteSay.unreadable) {
                            ForEach(m.unreadable, id: \.0) { u in Text(verbatim: "\(u.0) \(u.1)").font(.footnote) }
                        }
                    }
                }
            }
            .listStyle(.insetGrouped)
            .environment(\.defaultMinListRowHeight, 32)
            .refreshable { await m.load() }
            .onAppear { if let f = focus { proxy.scrollTo(f, anchor: .center) } }
        }
    }

    @ViewBuilder private func row(_ m: TilesDeletedModel, _ r: DeletedTile) -> some View {
        let v = m.view(r)
        let busy = m.busy == r.id
        let isOpen = open.contains(r.id)
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Button {
                    if isOpen { open.remove(r.id) } else { open.insert(r.id) }
                } label: {
                    Image(systemName: isOpen ? "chevron.down" : "chevron.right").font(.caption.weight(.semibold)).frame(width: 14)
                }
                .buttonStyle(.borderless)
                .accessibilityLabel(Text(verbatim: "details of \(r.tile)"))
                Text(verbatim: r.tile).font(XbinFont.code.weight(.semibold)).lineLimit(1)
                Spacer(minLength: 4)
                HStack(spacing: 3) {
                    if v.tone == "danger" { Image(systemName: XbinGlyphs.symbol("error")) } else if v.tone == "warn" { Image(systemName: "clock") }
                    Text(verbatim: v.word)
                }
                .font(.caption.weight(.semibold))
                .foregroundStyle(v.tone == "danger" ? XbinColor.danger : v.tone == "warn" ? XbinColor.warn : XbinColor.muted)
                .accessibilityIdentifier("deleted-state")
            }
            .liveMark(v.working ? .work : nil)
            HStack(spacing: 10) {
                if !r.mine {
                    VStack(alignment: .leading, spacing: 0) {
                        Text(verbatim: r.by).font(.caption)
                        Text(verbatim: TileDeleteWords.ago(r.when, now: m.now)).font(.caption2).foregroundStyle(XbinColor.muted)
                    }
                }
                Spacer(minLength: 0)
                VStack(alignment: .trailing, spacing: 0) {
                    Text(verbatim: TileDeleteWords.dateTime(v.wipeAt)).font(.caption.monospacedDigit())
                    Text(verbatim: TileDeleteWords.until(v.wipeAt, now: m.now)).font(.caption2)
                        .foregroundStyle(v.tone == "warn" ? XbinColor.warn : XbinColor.muted)
                        .accessibilityIdentifier("deleted-countdown")
                }
            }
            if v.tone == "danger" { Text(verbatim: v.detail).font(.caption).foregroundStyle(XbinColor.danger).accessibilityIdentifier("deleted-why") }
            if isOpen { details(r, v) }
            acts(m, r, v, busy: busy)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("deleted-row:\(r.id)")
    }

    @ViewBuilder private func details(_ r: DeletedTile, _ v: TileDeleteWords.RecordView) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            if v.tone != "danger" { Text(verbatim: v.detail).font(.caption).foregroundStyle(XbinColor.muted) }
            if !r.mine {
                let u = r.unbound
                Text(verbatim: "\(TileDeleteSay.unboundByDelete): \(TileDeleteWords.plural(u.bindings.count, "binding")), \(TileDeleteWords.plural(u.grants.count, "grant"))")
                    .font(.caption.weight(.semibold))
                ForEach(Array(u.bindings.enumerated()), id: \.offset) { _, b in
                    UnboundLine(symbol: b.mine ? "powerplug" : "link", from: b.consumer, pill: b.slot, verb: TileDeleteSay.boundTo, to: b.provider, extra: b.route)
                }
                ForEach(Array(u.grants.enumerated()), id: \.offset) { _, g in
                    UnboundLine(symbol: "key", from: g.from, pill: "", verb: TileDeleteSay.mayUse, to: g.target, extra: g.role)
                }
                ForEach(r.kept, id: \.self) { Text(verbatim: $0).font(.caption).foregroundStyle(XbinColor.muted) }
            }
        }
    }

    @ViewBuilder private func acts(_ m: TilesDeletedModel, _ r: DeletedTile, _ v: TileDeleteWords.RecordView, busy: Bool) -> some View {
        if r.mine {
            Button(TileDeleteSay.yourData) {
                dismiss()
                workspace.openPage(.partitions, fragment: "tile=\(r.tile)", in: scene.nav(for: workspace))
            }
            .font(.footnote)
        } else {
            HStack(spacing: 8) {
                Button(busy ? TileDeleteSay.restoring : TileDeleteSay.restore) { Task { await m.restore(r) } }
                    .buttonStyle(.bordered).controlSize(.small).disabled(!v.restore || busy)
                    .accessibilityIdentifier("deleted-restore")
                if m.isAdmin {
                    Button(TileDeleteSay.postpone) { postponing = r }
                        .buttonStyle(.bordered).controlSize(.small).disabled(!v.postpone || busy)
                        .accessibilityIdentifier("deleted-postpone")
                    Spacer(minLength: 0)
                    Button(TileDeleteSay.wipeNow, role: .destructive) { wiping = r }
                        .buttonStyle(.bordered).controlSize(.small).tint(XbinColor.danger).disabled(!v.wipe || busy)
                        .accessibilityIdentifier("deleted-wipe")
                }
            }
            if m.isAdmin, v.archive {
                // the recovery archive: a large download with a password — the admin console's tab makes it, on the web
                Button {
                    dismiss()
                    workspace.open(.tile("tiles/admin", fragment: "deleted=\(r.id)"), in: scene.nav(for: workspace))
                } label: {
                    VStack(alignment: .leading, spacing: 1) {
                        Label(TileDeleteSay.downloadOnWeb, systemImage: "arrow.down.circle").font(.footnote)
                        Text(verbatim: TileDeleteSay.downloadOnWebAbout).font(.caption2).foregroundStyle(XbinColor.muted)
                            .multilineTextAlignment(.leading)
                    }
                }
                .buttonStyle(.borderless)
                .accessibilityIdentifier("deleted-archive")
            }
        }
    }
}

/// After a restore: the bindings and grants the delete unbound, every one
/// preselected, re-applied as the person with one button.
private struct RestoredSheet: View {
    let model: TilesDeletedModel
    @State private var rows: [TileDeleteWords.OfferRow] = []
    @State private var results: [TileDeleteWords.Result]?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let r = model.restored
        NavigationStack {
            List {
                Section {
                    Text(verbatim: r.map { TileDeleteWords.restoredLine($0.answer) } ?? "").font(.headline).accessibilityIdentifier("restored-line")
                    let apply = rows.filter { $0.kind != .admin }
                    if apply.isEmpty {
                        Text(verbatim: TileDeleteSay.restoredNothing).font(.callout).foregroundStyle(XbinColor.muted)
                    } else {
                        Text(verbatim: results.map { TileDeleteWords.reapplySummary(rows, $0) + "." } ?? TileDeleteSay.restoredAsk).font(.callout)
                            .accessibilityIdentifier("restored-summary")
                    }
                }
                Section {
                    ForEach(rows) { row in
                        if row.kind != .admin {
                            let out = results?.first { $0.key == row.key }
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                if let out {
                                    Image(systemName: XbinGlyphs.symbol(out.ok ? "ok" : "error")).foregroundStyle(out.ok ? XbinColor.ok : XbinColor.danger)
                                } else {
                                    Toggle("re-apply", isOn: Binding(get: { row.checked }, set: { v in
                                        if let i = rows.firstIndex(where: { $0.key == row.key }) { rows[i].checked = v }
                                    })).labelsHidden().disabled(model.busy == "reapply")
                                }
                                VStack(alignment: .leading, spacing: 2) {
                                    if let b = row.binding {
                                        UnboundLine(symbol: "link", from: b.consumer, pill: b.slot, verb: TileDeleteSay.boundTo, to: b.provider, extra: b.route)
                                    } else if let g = row.grant {
                                        UnboundLine(symbol: "key", from: g.from, pill: "", verb: TileDeleteSay.mayUse, to: g.target, extra: g.role)
                                    }
                                    if let out, !out.ok { Text(verbatim: out.error).font(.caption).foregroundStyle(XbinColor.danger) }
                                }
                            }
                            .accessibilityIdentifier("restored-row")
                        }
                    }
                }
                let admin = rows.filter { $0.kind == .admin }
                if !admin.isEmpty {
                    Section(TileDeleteSay.adminOnly) { ForEach(admin) { Text(verbatim: $0.text).font(.footnote) } }
                }
            }
            .navigationTitle(TileDeleteSay.restore)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if results != nil {
                    ToolbarItem(placement: .confirmationAction) { Button(TileDeleteSay.close) { dismiss() } }
                } else {
                    ToolbarItem(placement: .cancellationAction) { Button(TileDeleteSay.skip) { dismiss() }.disabled(model.busy == "reapply") }
                    ToolbarItem(placement: .confirmationAction) {
                        let n = rows.filter { $0.checked && $0.kind != .admin }.count
                        Button(model.busy == "reapply" ? TileDeleteSay.reapplying : TileDeleteSay.reapply(n)) {
                            Task {
                                model.restored?.rows = rows
                                results = await model.reapply()
                            }
                        }
                        .disabled(n == 0 || model.busy == "reapply")
                        .accessibilityIdentifier("restored-reapply")
                    }
                }
            }
        }
        .onAppear { if rows.isEmpty { rows = r?.rows ?? [] } }
    }
}

/// Postpone the wipe: whole days, 1 to 30.
private struct PostponeSheet: View {
    let model: TilesDeletedModel
    let record: DeletedTile
    @State private var days = ""
    @State private var error: String?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let at = model.view(record).wipeAt
        let n = TileDeleteWords.postponeDays(days)
        NavigationStack {
            Form {
                Text(verbatim: TileDeleteSay.postponeDue(TileDeleteWords.dateTime(at), TileDeleteWords.until(at, now: model.now))).font(.callout)
                TextField(TileDeleteSay.daysLater, text: $days).keyboardType(.numberPad).accessibilityIdentifier("postpone-days")
                Text(verbatim: n > 0 ? TileDeleteSay.movesTo(TileDeleteWords.dateTime(TileDeleteWords.postponedTo(at, days: n, now: model.now))) : TileDeleteSay.wholeDays)
                    .font(.footnote).foregroundStyle(XbinColor.muted)
                if let error { Text(verbatim: error).font(.footnote).foregroundStyle(XbinColor.danger) }
            }
            .navigationTitle(Text(verbatim: TileDeleteSay.postponeTitle(record.tile)))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(TileDeleteSay.cancel) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button(model.busy == record.id ? TileDeleteSay.postponing : TileDeleteSay.postponeButton(n)) {
                        Task { error = await model.postpone(record, days: n); if error == nil { dismiss() } }
                    }
                    .disabled(n == 0 || model.busy == record.id)
                    .accessibilityIdentifier("postpone-go")
                }
            }
        }
        .presentationDetents([.medium])
    }
}

/// Wipe now: what it destroys, plainly; the path typed; the red button.
private struct WipeSheet: View {
    let model: TilesDeletedModel
    let record: DeletedTile
    @State private var typed = ""
    @State private var error: String?
    @State private var armed = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let ok = TileDeleteWords.typedOK(record.tile, typed)
        let busy = model.busy == record.id
        NavigationStack {
            Form {
                Section {
                    Text(verbatim: TileDeleteSay.wipeInstead(TileDeleteWords.date(model.view(record).wipeAt))).font(.callout)
                    ForEach(Array(TileDeleteWords.wipeNow(record: record.json).enumerated()), id: \.offset) { _, s in
                        Label { Text(verbatim: s).fixedSize(horizontal: false, vertical: true) } icon: {
                            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(XbinColor.danger)
                        }
                        .font(.callout)
                    }
                    Text(verbatim: TileDeleteSay.keepACopy).font(.footnote).foregroundStyle(XbinColor.muted)
                }
                Section(TileDeleteSay.typeToWipe(record.tile)) {
                    TextField(record.tile, text: $typed)
                        .font(XbinFont.code).textInputAutocapitalization(.never).autocorrectionDisabled()
                        .submitLabel(.done)
                        .disabled(busy)
                        .accessibilityIdentifier("wipe-typed")
                    if let error { Text(verbatim: error).font(.footnote).foregroundStyle(XbinColor.danger) }
                    Button {
                        guard ok, armed else { return }
                        Task { error = await model.wipe(record, typed: typed); if error == nil { dismiss() } }
                    } label: {
                        Text(verbatim: busy ? TileDeleteSay.wiping : TileDeleteSay.wipeButton(record.tile)).frame(minHeight: 40)
                    }
                    .buttonStyle(.borderedProminent).tint(XbinColor.danger).foregroundStyle(XbinColor.dangerInk)
                    .disabled(!ok || !armed || busy)
                    .accessibilityIdentifier("wipe-go")
                }
            }
            .navigationTitle(Text(verbatim: TileDeleteSay.wipeTitle(record.tile)))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button(TileDeleteSay.cancel) { dismiss() }.disabled(busy) } }
        }
        .onChange(of: ok) { _, v in
            armed = false
            if v { Task { try? await Task.sleep(nanoseconds: 600_000_000); if TileDeleteWords.typedOK(record.tile, typed) { armed = true } } }
        }
    }
}

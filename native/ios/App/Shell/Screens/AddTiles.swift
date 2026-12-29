import SwiftUI
import XbinCore
import XbinRenderer
import XbinTerm

/// "Add tiles": the further tiles a session has. One press each for the set
/// of last time, what calls the tile, what it calls and its folder; then
/// every tile the person may know, neighbours first, with a tick, one that
/// can't be added grey with xbind's word. From the launcher closing it keeps
/// the ticks; over a running session `add` opens it again with them.
struct AddTilesSheet: View {
    @Bindable var model: TilePickModel
    /// Over a running session: its Add.
    var add: (@MainActor () -> Void)?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let p = model.pick
        NavigationStack {
            List {
                if p.search.isEmpty, !p.groups.isEmpty {
                    Section {
                        ForEach(p.groups) { g in group(g) }
                    }
                }
                Section {
                    ForEach(p.shown) { r in row(r) }
                    if model.loaded, p.shown.isEmpty { Text("No tiles").foregroundStyle(XbinColor.muted) }
                    if !model.loaded, model.problem == nil { ProgressView().frame(maxWidth: .infinity) }
                    if let problem = model.problem {
                        Text(verbatim: problem).font(.footnote).foregroundStyle(XbinColor.danger).fixedSize(horizontal: false, vertical: true)
                            .accessibilityIdentifier("add-tiles-problem")
                    }
                }
            }
            .environment(\.defaultMinListRowHeight, 40)
            .concreteBackground()
            .searchable(text: $model.pick.search, placement: .navigationBarDrawer(displayMode: .always), prompt: "Search tiles")
            .searchPresentationToolbarBehavior(.avoidHidingContent) // (the count and Done stay while one searches)
            .autocorrectionDisabled()
            .textInputAutocapitalization(.never)
            .navigationTitle(p.picked.isEmpty ? "Add tiles" : p.room > 0 ? p.tiles.countWords : "\(p.tiles.countWords), the most")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if let add {
                    ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                    ToolbarItem(placement: .confirmationAction) {
                        Button(p.added.isEmpty ? "Add" : "Add \(p.added.count)") { dismiss(); add() }
                            .disabled(p.added.isEmpty)
                            .accessibilityIdentifier("add-tiles-add")
                    }
                } else {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { dismiss() }.accessibilityIdentifier("add-tiles-done")
                    }
                }
            }
        }
        .onAppear { model.pick.opened() }
        .task { await model.load() }
    }

    private func group(_ g: TilePick.Group) -> some View {
        Button { model.pick.toggle(g) } label: {
            HStack(spacing: 10) {
                tick(g.on)
                Text(verbatim: g.words).foregroundStyle(XbinColor.text)
                Spacer(minLength: 4)
                Text(verbatim: "\(g.tiles.count)").font(.callout.monospacedDigit()).foregroundStyle(XbinColor.muted)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .compactRow()
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(g.on ? .isSelected : [])
        .accessibilityIdentifier("add-tiles-group:\(g.id)")
    }

    private func row(_ r: TilePickRow) -> some View {
        let p = model.pick, on = p.isPicked(r.tile), open = p.isOpen(r), why = p.why(r)
        return Group {
            // one that can't be ticked is no button: dimmed as one, its word couldn't be read
            if open {
                Button { model.pick.toggle(r.tile) } label: { content(r, on: on, open: open, why: why) }.buttonStyle(.plain)
            } else {
                content(r, on: on, open: open, why: why)
            }
        }
        .compactRow()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: ([r.name, r.tile, r.relation] + (r.others.isEmpty ? [] : ["edited by \(r.others.joined(separator: ", "))"]) + [why])
            .filter { !$0.isEmpty }.joined(separator: ", ")))
        .accessibilityAddTraits((open ? AccessibilityTraits.isButton : []).union(on ? .isSelected : []))
        .accessibilityIdentifier("add-tile:\(r.tile)")
    }

    private func content(_ r: TilePickRow, on: Bool, open: Bool, why: String) -> some View {
        HStack(spacing: 10) {
            tick(on).opacity(open || on ? 1 : 0.4)
            TilePlate(workspace: model.workspace, path: r.tile, points: 22, place: "pick", dim: !open && !on) { LiveSquare(on: true) }
                .frame(minWidth: 22)
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 8) {
                    Text(verbatim: r.name).foregroundStyle(open || on ? XbinColor.text : XbinColor.muted).lineLimit(1)
                    if !r.relation.isEmpty { Text(verbatim: r.relation).font(.caption).foregroundStyle(XbinColor.muted).fixedSize() }
                }
                Text(verbatim: r.tile).font(.caption.monospaced()).foregroundStyle(XbinColor.muted).lineLimit(1).truncationMode(.head)
                if !why.isEmpty, !r.can { // (no room for more: the title says it once)
                    Text(verbatim: why).font(.caption).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
                }
            }
            Spacer(minLength: 4)
            if !r.others.isEmpty {
                HStack(spacing: 4) {
                    Image(systemName: "person.2")
                    Text(verbatim: r.othersWord).lineLimit(1)
                }
                .font(.caption).foregroundStyle(XbinColor.muted).frame(maxWidth: 96, alignment: .trailing)
            }
        }
        .contentShape(Rectangle())
    }

    private func tick(_ on: Bool) -> some View {
        Image(systemName: on ? "checkmark.square.fill" : "square").foregroundStyle(on ? XbinColor.accent : XbinColor.muted)
            .accessibilityHidden(true)
    }
}

/// The launcher's tiles beside its own: each with its ×, the rest behind a
/// number that opens the list.
struct PickedTilesView: View {
    @Bindable var model: TilePickModel
    let more: @MainActor () -> Void
    /// Shown one by one up to here.
    static let shown = 7

    var body: some View {
        let on = model.pick.tiles
        let few = on.others.count > Self.shown + 1 ? Array(on.others.prefix(Self.shown)) : on.others
        AgentChipFlow(spacing: 6) {
            chip(on.first, on.label(of: on.first), drop: nil)
            ForEach(few, id: \.self) { t in chip(t, on.label(of: t)) { model.pick.drop(t) } }
            if few.count < on.others.count {
                Button(action: more) {
                    Text(verbatim: "+\(on.others.count - few.count)").font(.footnote.monospacedDigit().weight(.semibold)).foregroundStyle(XbinColor.muted)
                        .padding(.horizontal, 8).frame(minHeight: 30).xbinCard()
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text(verbatim: "\(on.others.count - few.count) more tiles"))
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("launcher-tiles")
    }

    private func chip(_ tile: String, _ name: String, drop: (@MainActor () -> Void)?) -> some View {
        HStack(spacing: 6) {
            TilePlate(workspace: model.workspace, path: tile, points: 16, relativeTo: .footnote, place: "chip")
            Text(verbatim: name).font(.footnote).foregroundStyle(XbinColor.text).lineLimit(1)
            if let drop {
                Button(action: drop) {
                    Image(systemName: "xmark").font(.caption2.weight(.bold)).foregroundStyle(XbinColor.muted)
                        .frame(width: 26, height: 30).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text(verbatim: "Remove \(name)"))
                .accessibilityIdentifier("launcher-tile-drop:\(tile)")
            }
        }
        .padding(.leading, 8).padding(.trailing, drop == nil ? 8 : 0)
        .frame(minHeight: 30)
        .xbinCard()
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("launcher-tile:\(tile)")
    }
}

/// Before a session on several tiles, some of which others can change: which
/// home it gets, asked once for all of them. The fresh one is the ready
/// answer; trusting is warned and armed (a moment after it shows, and again
/// when a tile changed under it).
struct TilesHomeSheet: View {
    let model: TilesHomeModel
    @State private var arming = AgentArming()
    @Environment(\.scenePhase) private var phase

    var body: some View {
        let q = model.question, n = q?.tiles.count ?? 0
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    Text(verbatim: TilesHomeQuestion.Words.intro(q?.tiles ?? [], now: q?.changeable ?? true)).font(.callout).fixedSize(horizontal: false, vertical: true)
                    ForEach(q?.tiles ?? []) { t in tile(t) }
                    if !model.problem.isEmpty {
                        Label { Text(verbatim: model.problem) } icon: { Image(systemName: XbinGlyphs.symbol("error")) }
                            .font(.footnote).foregroundStyle(XbinColor.danger)
                            .accessibilityIdentifier("tiles-home-problem")
                    }
                    choice(TilesHomeQuestion.Words.freshLine(talk: q?.talk ?? false)) {
                        Button { model.answer(.fresh) } label: { Text(verbatim: TilesHomeQuestion.Words.fresh).frame(maxWidth: .infinity, minHeight: 34) }
                            .xbinPrimary()
                            .accessibilityIdentifier("tiles-home-fresh")
                    }
                    if let q, q.forbidden.isEmpty {
                        choice(TilesHomeQuestion.Words.risk(n), warn: true) {
                            Button { if arming.armed { model.answer(.trust) } } label: {
                                Label(TilesHomeQuestion.Words.trust(q.tiles), systemImage: "exclamationmark.triangle").frame(maxWidth: .infinity, minHeight: 34)
                            }
                            .xbinSecondary().tint(XbinColor.warn)
                            .widens(armed: arming.armed)
                            .accessibilityIdentifier("tiles-home-trust")
                        }
                    } else if let q {
                        Text(verbatim: q.forbidden).font(.footnote).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
                    }
                }
                .padding(16)
                .disabled(model.busy)
            }
            .background(XbinColor.background)
            .navigationTitle(TilesHomeQuestion.Words.title(n))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { model.answer(nil) } } }
        }
        .presentationDetents([.large]) // (both answers in view, with what each comes to)
        .accessibilityIdentifier("tiles-home")
        .onAppear { arming.arm(settle: 0.4) }
        .onChange(of: q?.id) { _, _ in arming.arm() }
        .onChange(of: phase) { _, p in if p == .active { arming.arm() } else { arming.disarm() } }
    }

    private func tile(_ t: TileHomeQuestion) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                Text(verbatim: t.name.isEmpty ? t.tile : t.name).font(.subheadline.weight(.semibold))
                if !t.name.isEmpty { Text(verbatim: t.tile).font(.caption.monospaced()).foregroundStyle(XbinColor.muted).lineLimit(1).truncationMode(.head) }
            }
            ForEach(t.facts, id: \.label) { f in
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(verbatim: f.label).font(.caption).foregroundStyle(XbinColor.muted)
                    Text(verbatim: f.people.joined(separator: ", ")).font(.caption).fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .xbinCard()
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("tiles-home-tile:\(t.tile)")
    }

    private func choice<B: View>(_ line: String, warn: Bool = false, @ViewBuilder button: () -> B) -> some View {
        // what it comes to stands over the button: half a sheet that shows the button shows it too
        VStack(alignment: .leading, spacing: 6) {
            Text(verbatim: line).font(.footnote).foregroundStyle(warn ? XbinColor.warn : XbinColor.muted).fixedSize(horizontal: false, vertical: true)
            button()
        }
    }
}

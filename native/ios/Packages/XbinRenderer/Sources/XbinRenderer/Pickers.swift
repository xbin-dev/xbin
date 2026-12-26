#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// A picker's rev 4 (D419): chips, a sheet of options, a drum, several chosen
// at once, an option's line, count, colour and heading. What a tap makes of
// the choice, the sections and the search are the model's (PickerState,
// PickerOptions); the styles from before are Controls.swift's.

/// A picker's label over its options, with its tip.
struct PickerHeading: View {
    let node: XbinNode
    let label: String

    var body: some View {
        HStack(spacing: 4) {
            Text(verbatim: label).font(.footnote).foregroundStyle(XbinColor.muted)
            NodeTip(node: node, label: label)
        }
    }
}

/// `style="chips"`: a line of square chips that scrolls sideways — a list's
/// filters, labels. The chosen one is filled, heavier and marked as selected;
/// it is kept in view.
struct ChipsPicker: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinConfirm) private var confirm
    @Environment(\.xbinPlacement) private var placement

    var body: some View {
        let state = PickerState(node)
        VStack(alignment: .leading, spacing: 0) {
            if !state.label.isEmpty { PickerHeading(node: node, label: state.label).padding(.leading, placement == .list ? 16 : 0) }
            ScrollViewReader { proxy in
                SidewaysScroll {
                    HStack(spacing: 8) {
                        ForEach(state.options) { o in
                            Chip(option: o, on: state.isOn(o)) {
                                if let e = state.tap(o) { cx?.act(node, e.type, e.payload, confirm: confirm) }
                            }
                        }
                    }
                }
                .onAppear { if let on = state.options.first(where: state.isOn) { proxy.scrollTo(on.id) } }
                .onChange(of: state.chosen) { was, now in
                    if let new = now.first(where: { !was.contains($0) }) { withAnimation { proxy.scrollTo(new) } }
                }
            }
        }
        .modifier(SidewaysRow())
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: state.label))
    }
}

private struct Chip: View {
    let option: PickerOption
    let on: Bool
    let tap: () -> Void

    var body: some View {
        let color = option.tone.map(XbinColor.tone)
        Button(action: tap) {
            HStack(spacing: 6) {
                if let symbol = XbinIcons.symbol(option.icon) {
                    Image(systemName: symbol).foregroundStyle(on ? XbinColor.onTint : color ?? XbinColor.accentText)
                }
                Text(verbatim: option.label).fontWeight(on ? .semibold : .medium)
                if let badge = option.badge {
                    Text(verbatim: badge).font(.footnote.weight(.semibold)).monospacedDigit().foregroundStyle(on ? XbinColor.onTint : XbinColor.muted)
                }
            }
            .font(.subheadline)
            .foregroundStyle(on ? XbinColor.onTint : XbinColor.text)
            .lineLimit(1)
            .padding(.horizontal, 12)
            .padding(.vertical, 4)
            .frame(minHeight: 32)
            .background(on ? color ?? XbinColor.accent : XbinColor.surface, in: .xbinPlate)
            .overlay { if !on { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1) } }
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(verbatim: option.badge.map { "\(option.label), \($0)" } ?? option.label))
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// One option as a row — in the sheet, or inline: its icon, its label over
/// its line, its count, a tick when it is chosen.
struct ChoiceRow: View {
    let option: PickerOption
    let on: Bool
    let tap: () -> Void
    @ScaledMetric(relativeTo: .body) private var side: CGFloat = 26

    var body: some View {
        Button(action: tap) {
            HStack(spacing: 12) {
                if let symbol = XbinIcons.symbol(option.icon) {
                    Image(systemName: symbol).foregroundStyle(XbinColor.tone(option.tone ?? .accent)).frame(width: min(side, 40))
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: option.label).foregroundStyle(XbinColor.text)
                    if let detail = option.detail { Text(verbatim: detail).font(.footnote).foregroundStyle(XbinColor.muted) }
                }
                .multilineTextAlignment(.leading)
                Spacer(minLength: 0)
                if let badge = option.badge { Text(verbatim: badge).monospacedDigit().foregroundStyle(XbinColor.muted) }
                Image(systemName: XbinIcons.UI.checkmark).fontWeight(.semibold).foregroundStyle(XbinColor.accentText).opacity(on ? 1 : 0)
            }
            .contentShape(Rectangle())
        }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// `style="inline"` where the options have more than a label, or several are
/// chosen: each a row in place, under its heading.
struct InlineOptions: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinConfirm) private var confirm
    @Environment(\.xbinPlacement) private var placement

    var body: some View {
        let state = PickerState(node)
        if placement == .list {
            if !state.label.isEmpty { PickerHeading(node: node, label: state.label) }
            ForEach(PickerOptions.sections(state.options)) { s in
                if !s.title.isEmpty { heading(s.title) }
                ForEach(s.options) { row($0, state) }
            }
        } else {
            // a cell of a card (a section of a sheet that fits what it holds) has the card's inset and plate
            let inset: CGFloat = placement == .card ? 0 : 16
            VStack(alignment: .leading, spacing: 6) {
                if !state.label.isEmpty { PickerHeading(node: node, label: state.label).padding(.horizontal, inset) }
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(PickerOptions.sections(state.options)) { s in
                        if !s.title.isEmpty { heading(s.title).padding(.horizontal, inset).padding(.top, 10) }
                        ForEach(s.options) { o in
                            if o.id != state.options.first?.id { Divider().padding(.leading, inset) }
                            row(o, state).buttonStyle(.plain).padding(.horizontal, inset).padding(.vertical, 11)
                        }
                    }
                }
                .background(placement == .card ? Color.clear : XbinColor.surface, in: RoundedRectangle.xbinPlate)
            }
        }
    }

    private func heading(_ t: String) -> some View {
        Text(verbatim: t).font(.footnote).foregroundStyle(XbinColor.muted).accessibilityAddTraits(.isHeader)
    }

    private func row(_ o: PickerOption, _ state: PickerState) -> some View {
        ChoiceRow(option: o, on: state.isOn(o)) {
            if let e = state.tap(o) { cx?.act(node, e.type, e.payload, confirm: confirm) }
        }
    }
}

/// `style="wheel"`: the system's drum, under its label.
struct WheelPicker: View {
    let node: XbinNode
    let selection: Binding<JSONValue>

    var body: some View {
        let state = PickerState(node)
        VStack(alignment: .leading, spacing: 0) {
            if !state.label.isEmpty { PickerHeading(node: node, label: state.label) }
            Picker(selection: selection) {
                ForEach(state.options) { o in PickerOptionLabel(option: o).tag(o.value) }
            } label: {
                Text(verbatim: state.label)
            }
            .pickerStyle(.wheel)
            .labelsHidden()
            .frame(maxWidth: .infinity)
            .frame(height: 170)
        }
    }
}

/// `style="sheet"`: a row that says the choice and opens the options in a
/// sheet, by section, with a search over more than twelve. One: a tap
/// chooses it and closes. Several: ticked as they are tapped, and reported
/// once, when the sheet closes (Done, or a swipe down).
struct SheetPicker: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinConfirm) private var confirm
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var open = false
    /// Of several: the chosen ones as the sheet opened, and as they are ticked in it.
    @State private var from: [JSONValue] = []
    @State private var draft: [JSONValue] = []

    var body: some View {
        let state = PickerState(node)
        let tipped = !inBar && XbinTip(node.props["tip"]) != nil
        HStack(spacing: 4) {
            if tipped {
                Text(verbatim: state.label).accessibilityHidden(true).onTapGesture { show(state) }
                NodeTip(node: node, label: state.label)
            }
            Button { show(state) } label: { face(state, label: tipped ? "" : state.label).contentShape(Rectangle()) }
                .foregroundStyle(XbinColor.text)
                .accessibilityLabel(Text(verbatim: state.label))
                .accessibilityValue(state.words)
        }
        .modifier(FreePlate(on: placement == .free || placement == .dock))
        .sheet(isPresented: $open, onDismiss: { if PickerState(node).multiple { several() } }) {
            PickSheet(label: state.label, options: state.options, multiple: state.multiple, chosen: $draft) { o in
                if let e = PickerState(node).tap(o) { cx?.act(node, e.type, e.payload, confirm: confirm) }
            }
            .modifier(FrontLayer())
            .environment(\.xbin, cx)
        }
    }

    private func show(_ state: PickerState) {
        from = state.chosen
        draft = state.chosen
        open = true
    }

    private func several() {
        if draft != from { cx?.act(node, "select", ["values": .array(draft)], confirm: confirm) }
    }

    private var inBar: Bool { placement == .toolbar || placement == .controls }

    @ViewBuilder private func face(_ state: PickerState, label: String) -> some View {
        let icon = state.multiple ? nil : XbinIcons.symbol(state.options.first(where: state.isOn)?.icon)
        let value = HStack(spacing: 6) {
            if let icon { Image(systemName: icon) }
            Text(verbatim: state.words.isEmpty ? "—" : state.words).lineLimit(inBar ? 1 : 2)
        }
        if inBar {
            HStack(spacing: 4) {
                value
                Image(systemName: XbinIcons.UI.pickerChevrons).font(.caption2.weight(.semibold))
            }
            .foregroundStyle(XbinColor.accentText)
            .font(.subheadline.weight(.medium))
        } else {
            let chevron = Image(systemName: XbinIcons.UI.chevronForward).font(.footnote.weight(.semibold)).foregroundStyle(.tertiary)
            if typeSize.isAccessibilitySize {
                HStack {
                    VStack(alignment: .leading, spacing: 4) {
                        if !label.isEmpty { Text(verbatim: label) }
                        value.foregroundStyle(XbinColor.muted)
                    }
                    Spacer(minLength: 8)
                    chevron
                }
            } else {
                HStack(spacing: 8) {
                    Text(verbatim: label).layoutPriority(1)
                    Spacer(minLength: 8)
                    value.foregroundStyle(XbinColor.muted).multilineTextAlignment(.trailing)
                    chevron
                }
            }
        }
    }
}

/// On a scroll screen a control that opens stands on a plate of its own.
private struct FreePlate: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        content
            .buttonStyle(.plain)
            .padding(.horizontal, on ? 12 : 0)
            .padding(.vertical, on ? 11 : 0)
            .background(on ? XbinColor.surface : Color.clear, in: .xbinPlate)
    }
}

/// The options of a ``SheetPicker``.
private struct PickSheet: View {
    let label: String
    let options: [PickerOption]
    let multiple: Bool
    @Binding var chosen: [JSONValue]
    /// One was chosen (not of several: those are the binding's).
    let pick: (PickerOption) -> Void
    @State private var query = ""
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let many = options.count > PickerOptions.searchPast
        let hits = PickerOptions.filter(options, query)
        NavigationStack {
            ScrollViewReader { proxy in
                List {
                    ForEach(PickerOptions.sections(hits)) { s in
                        Section {
                            ForEach(s.options) { o in
                                ChoiceRow(option: o, on: chosen.contains(o.value)) { choose(o) }.id(o.id)
                            }
                        } header: {
                            if !s.title.isEmpty { Text(verbatim: s.title) }
                        }
                    }
                }
                .concreteBackground()
                .modifier(SheetFitMeasure(active: !many))
                .overlay { if hits.isEmpty { Text("No matches").foregroundStyle(XbinColor.muted) } }
                .modifier(OpensAt(row: options.first { chosen.contains($0.value) }?.id, active: query.isEmpty, proxy: proxy))
            }
            .modifier(SearchWhenMany(on: many, query: $query))
            .navigationTitle(label)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if multiple {
                    ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
                } else {
                    ToolbarItem(placement: .cancellationAction) {
                        Button { dismiss() } label: { Image(systemName: XbinIcons.UI.close) }.accessibilityLabel("Close")
                    }
                }
            }
        }
        .modifier(SheetDetents(detents: many ? [.large] : [.fit, .large]))
        .tint(XbinColor.tint)
    }

    private func choose(_ o: PickerOption) {
        if multiple {
            chosen = PickerOptions.toggle(chosen, o.value, in: options)
        } else {
            chosen = [o.value]
            pick(o)
            dismiss()
        }
    }
}

/// The list opens at `row`. Once more at each size it is given, until a
/// finger moves it: an iPad's sheet gets its size after it appeared, and a
/// list told only then, while it still had room for every row, stayed at
/// its start in the smaller one, the chosen option out of sight.
private struct OpensAt<ID: Hashable>: ViewModifier {
    let row: ID?
    let active: Bool
    let proxy: ScrollViewProxy
    @State private var moved = false

    func body(content: Content) -> some View {
        content
            .onAppear { go() }
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { _ in go() }
            .onScrollPhaseChange { _, now in if now == .tracking || now == .interacting { moved = true } }
    }

    private func go() {
        guard active, !moved, let row else { return }
        proxy.scrollTo(row, anchor: .center)
    }
}

private struct SearchWhenMany: ViewModifier {
    let on: Bool
    let query: Binding<String>

    func body(content: Content) -> some View {
        if on { content.searchable(text: query, placement: .navigationBarDrawer(displayMode: .always)) } else { content }
    }
}

/// The options of a menu picker: under their headings where they have some.
struct PickerOptionItems: View {
    let options: [PickerOption]

    var body: some View {
        let sections = PickerOptions.sections(options)
        if sections.count == 1, sections[0].title.isEmpty {
            ForEach(options) { o in PickerOptionLabel(option: o).tag(o.value) }
        } else {
            ForEach(sections) { s in
                Section {
                    ForEach(s.options) { o in PickerOptionLabel(option: o).tag(o.value) }
                } header: {
                    if !s.title.isEmpty { Text(verbatim: s.title) }
                }
            }
        }
    }
}

struct PickerOptionLabel: View {
    let option: PickerOption

    var body: some View {
        if let symbol = XbinIcons.symbol(option.icon) {
            Label(option.label, systemImage: symbol)
        } else {
            Text(verbatim: option.label)
        }
    }
}
#endif

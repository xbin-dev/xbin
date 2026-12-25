import SwiftUI
import XbinCore
import XbinRenderer

/// A tile's buttons on its notification, under its row in the app's inbox
/// (D423; the web's /vendor/inbox-acts.js): the phone's own notification has
/// the same ones. One that takes words opens a field in place and keeps what
/// was typed until it is sent. While one runs — pressed here, on the web, on
/// the lock screen — it wears the working mark and none can be pressed;
/// done, the row leaves the inbox; a failure is said under the buttons, in
/// xbind's words.
struct InboxRowActs: View {
    let row: InboxRow
    let inbox: InboxModel
    /// Opens the place a row's link names, and reads the row.
    let open: (InboxRow) -> Void
    @State private var reply = ""
    @State private var text = ""
    @FocusState private var writing: Bool

    var body: some View {
        let look = InboxActsLook(row, here: inbox.acts[row.id])
        VStack(alignment: .leading, spacing: 4) {
            if let a = row.actions.first(where: { $0.id == reply && $0.input != nil }), let i = a.input {
                field(a, i, busy: !look.busy.isEmpty)
            } else {
                AgentChipFlow(spacing: 6, wraps: true) {
                    ForEach(row.actions, id: \.id) { a in button(a, busy: look.busy) }
                }
            }
            if !look.why.isEmpty {
                Text(verbatim: look.why).font(.caption).foregroundStyle(XbinColor.danger)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("inbox-act-why:\(row.id)")
            }
        }
        .padding(.leading, 22)
        .padding(.bottom, 4)
        // (a container: each button and the words keep their own names)
        .accessibilityElement(children: .contain)
    }

    private func button(_ a: NoticeAction, busy: String) -> some View {
        Button(role: a.destructive ? .destructive : nil) {
            if !a.open.isEmpty {
                var there = row
                there.link = a.open
                open(there)
            } else if a.input != nil {
                reply = a.id
                writing = true
            } else {
                press(a)
            }
        } label: {
            // (not a Label: a list gives one its own columns, and the button grows with them)
            HStack(spacing: 5) {
                if let symbol = XbinIcons.symbols[a.icon] { Image(systemName: symbol).font(.footnote).accessibilityHidden(true) }
                Text(verbatim: a.label).multilineTextAlignment(.leading)
            }
            .foregroundStyle(a.destructive ? XbinColor.danger : XbinColor.text)
        }
        .xbinSecondary().controlSize(.small)
        .tint(a.destructive ? XbinColor.danger : XbinColor.text)
        .disabled(!busy.isEmpty)
        .liveMark(busy == a.id ? .work : nil)
        .accessibilityValue(Text(verbatim: busy == a.id ? "Working" : ""))
        .accessibilityIdentifier("inbox-act:\(row.id):\(a.id)")
    }

    private func field(_ a: NoticeAction, _ i: NoticeAction.Input, busy: Bool) -> some View {
        let words = text.trimmingCharacters(in: .whitespacesAndNewlines)
        return HStack(alignment: .bottom, spacing: 6) {
            TextField(i.placeholder.isEmpty ? a.label : i.placeholder, text: $text, axis: .vertical)
                .lineLimit(1...5)
                .focused($writing)
                .padding(8)
                .background(XbinColor.background, in: .xbinPlate)
                .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.borderStrong, lineWidth: 1))
                .accessibilityIdentifier("inbox-act-field:\(row.id)")
            Button { press(a, words) } label: { Text(verbatim: i.button) }
                .xbinSecondary().controlSize(.small)
                .disabled(words.isEmpty)
                .accessibilityIdentifier("inbox-act-send:\(row.id)")
            Button { reply = "" } label: { Image(systemName: XbinIcons.UI.close) }
                .buttonStyle(.borderless)
                .frame(minWidth: 32, minHeight: 32)
                .accessibilityLabel(Text("Close"))
        }
        .disabled(busy)
        .liveMark(busy ? .work : nil)
    }

    private func press(_ a: NoticeAction, _ words: String = "") {
        let act = NoticeAct(row: row.id, count: row.count, action: a, text: words)
        Task {
            if case .failed = await inbox.act(act) { return } // the words stay in the field
            reply = ""
            text = ""
            AgentNotifications.shared.updateBadge()
        }
    }
}

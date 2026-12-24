import SwiftUI
import XbinCore
import XbinRenderer
import XbinRendererModel

// The app's own names with what they mean behind an info button (D414):
// labels, values and states are in the open; a sentence is asked for.

/// A setting's name and its tip, a page of the docs behind it where there is one.
struct TipLabel: View {
    let name: String
    let tip: String
    /// A page of the docs (`/docs/<page>.md#<anchor>`), opened in `workspace`.
    var doc: String?
    var workspace: WorkspaceModel?
    var strong = false

    var body: some View {
        HStack(spacing: 2) {
            Text(verbatim: name).fontWeight(strong ? .semibold : nil)
            XbinTipButton(XbinTip(text: tip, doc: workspace == nil ? nil : doc), label: name, openDocs: workspace.map(Docs.opener))
        }
        .textCase(nil)
    }
}

/// A switch with its tip after its name: one switch to VoiceOver, the tip a button of its own.
struct TipToggle: View {
    let name: String
    let tip: String
    var doc: String?
    var workspace: WorkspaceModel?
    var strong = false
    /// A state's words under the name ("" none): why it can't be changed, never what it means.
    var state = ""
    let isOn: Binding<Bool>

    var body: some View {
        Toggle(isOn: isOn) {
            VStack(alignment: .leading, spacing: 2) {
                TipLabel(name: name, tip: tip, doc: doc, workspace: workspace, strong: strong)
                if !state.isEmpty {
                    Text(verbatim: state).font(.footnote).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }
}

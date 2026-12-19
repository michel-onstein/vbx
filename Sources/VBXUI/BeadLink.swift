import SwiftUI
import VBXAppCore

/// A reference to a bead that opens it.
///
/// Every place that names a bead as a link goes through here, so there is one
/// navigation rule: select the bead and show the list it is selected in
/// (``ProjectStore/openBead(_:)``). A hand-written
/// `Button { store.select(id:) }` selected the bead and left the user on a
/// surface that may not show it — only the Alerts copy ever switched.
///
/// The caller supplies the appearance (and `.buttonStyle`), as it would for a
/// `Button`; ``init(id:font:)`` is the common case, the id in monospace.
struct BeadLink<Content: View>: View {
    @EnvironmentObject var store: ProjectStore
    let id: String
    @ViewBuilder var content: () -> Content

    var body: some View {
        Button {
            store.openBead(id)
        } label: {
            content()
        }
    }
}

extension BeadLink where Content == Text {
    /// The bead's id as a link-style button.
    init(id: String, font: Font = .caption.monospaced()) {
        self.init(id: id) { Text(id).font(font) }
    }
}

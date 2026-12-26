import AppKit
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
        .linkCursor()
    }
}

/// An `NSView` that asks AppKit for the pointing hand over its whole bounds.
///
/// A cursor rect, not an `onHover` push/pop: AppKit owns the balance, so a
/// view that disappears under the pointer cannot leave the hand pushed.
/// `.pointerStyle(.link)` would do, but needs macOS 15 and the target is 14.
final class LinkCursorView: NSView {
    override func resetCursorRects() {
        addCursorRect(bounds, cursor: .pointingHand)
    }

    override func hitTest(_ point: NSPoint) -> NSView? { nil }
}

private struct LinkCursorArea: NSViewRepresentable {
    func makeNSView(context: Context) -> LinkCursorView { LinkCursorView() }
    func updateNSView(_ nsView: LinkCursorView, context: Context) {
        nsView.window?.invalidateCursorRects(for: nsView)
    }
}

extension View {
    /// Shows the pointing hand over this view: it is a link.
    ///
    /// ``BeadLink`` applies it, and so does any other link-like control
    /// (a URL `Link`), so a call site cannot forget it.
    func linkCursor() -> some View {
        background(LinkCursorArea())
    }
}

extension BeadLink where Content == Text {
    /// The bead's id as a link-style button.
    init(id: String, font: Font = .caption.monospaced()) {
        self.init(id: id) { Text(id).font(font) }
    }
}

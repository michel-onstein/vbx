import AppKit
import SwiftUI
import Testing
import VBXAppCore

@testable import VBXUI

/// Every bead link shows the pointing hand (vbx-1jeo).
///
/// A synthetic hover cannot prove the cursor, so these assert the structure:
/// the hosted `BeadLink` carries a cursor-rect view that asks for the hand
/// over its bounds, and does not intercept clicks.
@MainActor
@Suite("Bead link pointer")
struct BeadLinkPointerTests {

    private func cursorViews(in view: NSView) -> [LinkCursorView] {
        var found: [LinkCursorView] = []
        if let v = view as? LinkCursorView { found.append(v) }
        for sub in view.subviews { found += cursorViews(in: sub) }
        return found
    }

    private func host<V: View>(_ view: V) -> NSHostingView<AnyView> {
        let host = NSHostingView(rootView: AnyView(view.frame(width: 120, height: 30)))
        host.frame = CGRect(x: 0, y: 0, width: 120, height: 30)
        let window = NSWindow(
            contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.2))
        host.layoutSubtreeIfNeeded()
        return host
    }

    @Test("A BeadLink carries a pointing-hand cursor view")
    func beadLinkHasCursorView() throws {
        let store = ProjectStore()
        let hosted = host(BeadLink(id: "vbx-1jeo").environmentObject(store))
        let view = try #require(cursorViews(in: hosted).first, "BeadLink has no cursor view")
        #expect(view.bounds.width > 0 && view.bounds.height > 0)
        #expect(view.hitTest(NSPoint(x: 5, y: 5)) == nil, "the cursor view must not take clicks")
    }

    @Test("linkCursor() works on a non-BeadLink view")
    func modifierOnPlainView() {
        let hosted = host(Text("https://example.com").linkCursor())
        #expect(!cursorViews(in: hosted).isEmpty)
    }
}

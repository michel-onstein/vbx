import AppKit
import VBXAppCore
import VBXCore
import SwiftUI
import Testing

@testable import VBXUI

/// The pointer and tooltip over a linked bead id.
///
/// `vbx-tdk` shipped believing the attribute approach worked, because the
/// tests asserted what SwiftUI was *told* rather than what AppKit received.
/// These assert the second thing: where the cursor rect actually lands, in
/// the overlay the app really hosts.
@MainActor
@Suite("Bead link cursors")
struct BeadLinkCursorTests {

    private let titles = ["vbx-8ou": "Bind git correlation engine through the bridge"]

    /// Hosts prose and returns the host, laid out.
    private func hosted(
        _ source: String, width: CGFloat = 420, height: CGFloat = 80
    ) -> NSHostingView<AnyView> {
        let view = MarkdownText(source: source, beadTitles: titles)
            .frame(width: width, alignment: .leading)
        let host = NSHostingView(rootView: AnyView(view))
        host.frame = CGRect(x: 0, y: 0, width: width, height: height)

        let window = NSWindow(
            contentRect: host.frame, styleMask: [.borderless],
            backing: .buffered, defer: false)
        window.contentView = host
        window.setFrame(host.frame, display: true)
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.4))
        host.layoutSubtreeIfNeeded()
        return host
    }

    /// The overlays the hosted prose carries. They are vbx's own views, so
    /// walking for them depends on nothing SwiftUI keeps private.
    private func overlays(in view: NSView) -> [BeadLinkCursorView] {
        var found: [BeadLinkCursorView] = []
        if let overlay = view as? BeadLinkCursorView { found.append(overlay) }
        for sub in view.subviews { found += overlays(in: sub) }
        return found
    }

    private let sentence = "work on vbx-8ou first to unblock this"

    @Test("A cursor rect covers the linked id, in the real hosted view")
    func cursorRectCoversTheLink() throws {
        // vbx-20f: on macOS 27 the old overlay looked for SwiftUI's private
        // backing NSTextField, found none, and produced no rects at all. This
        // runs the overlay as the app hosts it and fails if it has nothing.
        let host = hosted(sentence)
        let overlay = try #require(overlays(in: host).first, "the linked prose has no cursor overlay")
        let rects = overlay.linkRects
        #expect(rects.count == 1, "expected one link rect, got \(rects.count)")

        let link = try #require(rects.first)
        #expect(link.bead == "vbx-8ou")
        #expect(link.rect.width > 0 && link.rect.height > 0, "the rect is empty")

        // It must cover the id rather than the whole line: the phrase is much
        // longer than the id, so a rect spanning the text would mean the
        // pointer changed over ordinary prose too.
        #expect(
            link.rect.width < overlay.bounds.width * 0.4,
            "rect spans \(link.rect.width) of \(overlay.bounds.width) — that is the whole line")
        // And it starts after "work on ", not at the leading edge, and inside
        // the text rather than off its end.
        #expect(link.rect.minX > overlay.bounds.width * 0.1, "the rect starts before the id")
        #expect(link.rect.maxX <= overlay.bounds.width, "the rect runs past the text")
    }

    @Test("The overlay's layout agrees with SwiftUI's", arguments: [
        ("work on vbx-8ou first to unblock this", 420.0),
        (Array(repeating: "a dependency on vbx-8ou keeps this waiting", count: 4)
            .joined(separator: ", "), 220.0),
    ])
    func layoutAgreesWithSwiftUI(source: String, width: Double) throws {
        // The rects are only right if this layout wraps where SwiftUI did.
        // The overlay is exactly the Text's size, so the height SwiftUI gave
        // it is the height of SwiftUI's lines: one line fewer or more here
        // moves every rect below the disagreement.
        let host = hosted(source, width: width, height: 300)
        let overlay = try #require(overlays(in: host).first)
        let laidOut = BeadLinkCursorView.layout(overlay.text, width: overlay.bounds.width)
        #expect(
            abs(laidOut.height - overlay.bounds.height) < 2,
            "vbx lays the text out \(laidOut.height)pt tall, SwiftUI \(overlay.bounds.height)pt")
        #expect(!laidOut.links.isEmpty)
        #expect(laidOut.links.allSatisfy { overlay.bounds.contains($0.rect.insetBy(dx: 0.5, dy: 0.5)) })
    }

    @Test("An id that wraps onto a later line gets its rect there")
    func wrappedLinkIsBelowTheFirstLine() throws {
        let source = "a long run of ordinary prose comes first, and only then vbx-8ou"
        let host = hosted(source, width: 160, height: 300)
        let overlay = try #require(overlays(in: host).first)
        let link = try #require(overlay.linkRects.first)
        #expect(link.rect.minY >= link.rect.height * 0.9, "the id's rect is on the first line")
    }

    @Test("Each Markdown block carries its own overlay")
    func markdownBlocksAreCovered() throws {
        let source = "# Plan\n\nfirst paragraph\n\n- blocked by vbx-8ou\n- and nothing else"
        let host = hosted(source, height: 200)
        let found = overlays(in: host)
        #expect(found.count == 1, "only the list item links a bead, found \(found.count) overlays")
        #expect(found.first?.linkRects.map(\.bead) == ["vbx-8ou"])
    }

    @Test("Prose with no known bead gets no overlay")
    func unknownIDGetsNothing() {
        // A stale id stays plain text, so there is nothing to point at.
        #expect(overlays(in: hosted("vbx-nope was closed long ago")).isEmpty)
    }

    @Test("The overlay never takes a click")
    func overlayIsTransparentToClicks() {
        // The link underneath has to stay clickable and the text selectable.
        let view = BeadLinkCursorView()
        view.frame = CGRect(x: 0, y: 0, width: 200, height: 40)
        #expect(view.hitTest(NSPoint(x: 100, y: 20)) == nil)
    }
}

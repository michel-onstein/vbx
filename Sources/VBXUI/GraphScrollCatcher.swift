import AppKit
import SwiftUI

/// Turns two-finger scrolling over the graph into a pan.
///
/// ## Why this is AppKit
///
/// SwiftUI has a gesture for a pinch (``MagnifyGesture``) and none for a
/// scroll. `ScrollView` is not the missing piece: the graph's camera is a
/// transform inside a `Canvas`, not a scrolled subview, and wrapping it would
/// hand the offset to a container that knows nothing about the zoom.
///
/// ## Why a view that hit-tests for scrolls only
///
/// A scroll event is delivered to the view the pointer is over: the window
/// hit-tests its content at the event's location and sends `scrollWheel(with:)`
/// to whatever answers. So the catcher answers — but only while the event being
/// dispatched *is* a scroll. For a click, a drag, a hover or a pinch it returns
/// `nil` and the hit test falls through to SwiftUI beneath it, so selection,
/// the drag-pan and the pinch stay SwiftUI's gestures and nothing has to be
/// forwarded along the responder chain (ADR-014 is the record of what that
/// costs).
///
/// The window's own dispatch is the route because it is the route macOS
/// guarantees. This used to be an `NSEvent` local monitor that matched a
/// scroll against the catcher by `event.window` and `locationInWindow` — a
/// second copy of the scoping AppKit already does when it dispatches — and in
/// the running app a two-finger swipe moved nothing (vbx-81d6). Delivered by
/// the window, a scroll cannot be matched to the wrong window or the wrong
/// rectangle: the window that got it is the one it is dispatched in, and the
/// view under the pointer is the one it goes to.
struct GraphScrollCatcher: NSViewRepresentable {
    /// Called with the pan, in screen points, for each scroll event over the
    /// view.
    var onScroll: (CGSize) -> Void

    func makeNSView(context: Context) -> ScrollCatchingView {
        let view = ScrollCatchingView()
        view.onScroll = onScroll
        return view
    }

    func updateNSView(_ nsView: ScrollCatchingView, context: Context) {
        // The closure captures this render's state, so it has to be replaced
        // rather than installed once: a stale one pans a camera that no longer
        // exists.
        nsView.onScroll = onScroll
    }

    /// A rectangle that takes scrolls and never a click.
    final class ScrollCatchingView: NSView {
        var onScroll: ((CGSize) -> Void)?

        /// Answers a hit test only while a scroll is being dispatched.
        ///
        /// AppKit hit-tests for a scroll with `NSApp.currentEvent` set to the
        /// scroll, and for a click, a hover or a cursor update with that event
        /// instead — so the current event is what tells the two apart.
        override func hitTest(_ point: NSPoint) -> NSView? {
            GraphScrollCatcher.takes(NSApp.currentEvent) ? super.hitTest(point) : nil
        }

        override func scrollWheel(with event: NSEvent) {
            guard let onScroll else { return super.scrollWheel(with: event) }
            // Consumed: not passed up, so nothing enclosing the graph scrolls
            // as well.
            onScroll(GraphScrollCatcher.translation(of: event))
        }
    }

    /// Whether the catcher answers a hit test made while `event` is dispatched.
    ///
    /// A scroll only. A click, a drag, a hover and a pinch (`.magnify`) belong
    /// to SwiftUI's gestures on the canvas beneath.
    static func takes(_ event: NSEvent?) -> Bool {
        event?.type == .scrollWheel
    }

    /// The pan one scroll event asks for, in screen points.
    ///
    /// A trackpad reports precise deltas already measured in points, and adding
    /// them to the pan is what makes the graph follow the fingers. A mouse
    /// wheel reports *lines*, and a line is not a distance: unscaled, a notch
    /// moves the graph by a point and the wheel looks broken. 16 points is a
    /// line of body text, which is the unit the number is counting.
    static func translation(of event: NSEvent) -> CGSize {
        let scale: CGFloat = event.hasPreciseScrollingDeltas ? 1 : 16
        return CGSize(
            width: event.scrollingDeltaX * scale,
            height: event.scrollingDeltaY * scale)
    }
}

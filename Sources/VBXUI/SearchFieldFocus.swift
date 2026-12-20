import AppKit

/// Find… (⌘F): moves focus into the toolbar's "Search beads" field.
///
/// SwiftUI's `searchFocused` is macOS 15; the app targets 14, so the field is
/// found in the window's view tree instead.
@MainActor
public enum SearchFieldFocus {
    /// Handles ⌘F for the key window. Returns whether it did anything.
    ///
    /// A focused text view with its own find (a sheet's editor, say) keeps the
    /// key: the action is forwarded to it rather than stolen.
    @discardableResult
    public static func perform(in window: NSWindow? = NSApp.keyWindow) -> Bool {
        guard let window else { return false }
        if let textView = window.firstResponder as? NSTextView,
           textView.usesFindBar || textView.usesFindPanel,
           !isSearchEditor(textView, in: window) {
            let item = NSMenuItem()
            item.tag = NSTextFinder.Action.showFindInterface.rawValue
            textView.performTextFinderAction(item)
            return true
        }
        return focus(in: window)
    }

    /// Makes the window's search field first responder.
    @discardableResult
    public static func focus(in window: NSWindow) -> Bool {
        guard let field = searchField(in: window) else { return false }
        return window.makeFirstResponder(field)
    }

    /// The search field in a window's toolbar or content, if it has one.
    public static func searchField(in window: NSWindow) -> NSSearchField? {
        // The toolbar lives above `contentView`, in the frame view.
        search(window.contentView?.superview ?? window.contentView)
    }

    private static func search(_ view: NSView?) -> NSSearchField? {
        guard let view else { return nil }
        if let field = view as? NSSearchField { return field }
        for sub in view.subviews { if let f = search(sub) { return f } }
        return nil
    }

    /// The shared field editor of the search field is an `NSTextView` too.
    private static func isSearchEditor(_ view: NSTextView, in window: NSWindow) -> Bool {
        guard let field = searchField(in: window) else { return false }
        return view.delegate === field || view.isDescendant(of: field)
    }
}

import AppKit
import Testing
import VBXAppCore
@testable import VBXUI

/// Find… (⌘F) focuses the search field, and is enabled only where it exists.
@MainActor
@Suite("Search field focus")
struct SearchFieldFocusTests {
    @Test("Find is enabled once a workspace is open, on every surface")
    func enabledPerSurface() async {
        let store = await Fixture.loadedStore()
        for surface in ViewSurface.allCases {
            store.surface = surface
            #expect(store.isSearchFieldPresent, "\(surface)")
        }
    }

    @Test("Find is disabled with no workspace open")
    func disabledWithoutWorkspace() {
        let store = ProjectStore()
        #expect(!store.isSearchFieldPresent)
    }

    @Test("focus moves first responder into the search field")
    func focusesField() {
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 300, height: 100),
                              styleMask: [.titled], backing: .buffered, defer: false)
        let container = NSView(frame: window.contentRect(forFrameRect: window.frame))
        let other = NSTextField(frame: NSRect(x: 0, y: 50, width: 200, height: 22))
        let search = NSSearchField(frame: NSRect(x: 0, y: 0, width: 200, height: 22))
        container.addSubview(other)
        container.addSubview(search)
        window.contentView = container
        #expect(SearchFieldFocus.searchField(in: window) === search)
        #expect(SearchFieldFocus.focus(in: window))
        #expect(window.firstResponder === search.currentEditor())
    }

    @Test("no search field, no focus")
    func noField() {
        let window = NSWindow(contentRect: .zero, styleMask: [.titled], backing: .buffered, defer: false)
        #expect(!SearchFieldFocus.focus(in: window))
    }
}

import AppKit
import Testing

@testable import VBXUI

@MainActor
@Suite("Terminal keys are scoped to their window")
struct TerminalKeyWindowTests {
    private func window() -> NSWindow {
        NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 100, height: 100),
            styleMask: [.titled], backing: .buffered, defer: true)
    }

    @Test("A key in the catcher's own window is handled")
    func ownWindow() {
        let a = window()
        #expect(TerminalKeyCatcher.owns(eventWindow: a, catcherWindow: a))
    }

    @Test("A key in another window is left to that window's monitor")
    func otherWindow() {
        let a = window()
        let b = window()
        #expect(!TerminalKeyCatcher.owns(eventWindow: b, catcherWindow: a))
        #expect(!TerminalKeyCatcher.owns(eventWindow: nil, catcherWindow: a))
    }

    @Test("A catcher with no window owns nothing")
    func detached() {
        #expect(!TerminalKeyCatcher.owns(eventWindow: window(), catcherWindow: nil))
        #expect(!TerminalKeyCatcher.owns(eventWindow: nil, catcherWindow: nil))
    }
}

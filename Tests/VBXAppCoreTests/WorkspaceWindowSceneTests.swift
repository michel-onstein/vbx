import Foundation
import Testing

@testable import VBXAppCore

/// A window's scene value follows the workspace it shows (vbx-500).
///
/// The bug: the value was written once, after launch discovery, and every
/// later switch — the open panel, Choose Workspace…, a `vbx://` link — went
/// through `open(path:)` on the store and left it alone. A window keyed `/a`
/// and switched to `/b` was restored as `/a`, was raised by Recent ▸ a while
/// showing `/b`, and Recent ▸ b opened a second store on `/b`. SwiftUI's raise
/// and restore cannot run headless, so these assert what they are fed: the
/// value the window holds, and that it is the string the menu offers.
private func fixture(_ name: String) -> String {
    URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("Fixtures/\(name)")
        .path
}

@MainActor
private func storeWithOwnRecents() -> ProjectStore {
    let defaults = UserDefaults(suiteName: "vbx-scene-\(UUID().uuidString)")!
    let store = ProjectStore()
    store.recents = RecentWorkspaces(defaults: defaults, key: "recentWorkspaces")
    return store
}

/// What the window does: write the store's opened path into its scene value
/// whenever it changes.
@MainActor
private func sceneValue(after store: ProjectStore, current: String?) -> String? {
    WorkspaceWindowScene.value(current: current, opened: store.openedPath)
}

@MainActor
@Test("Switching a window's workspace rewrites its scene value, so relaunch restores the new one")
func switchRewritesSceneValue() async throws {
    let store = storeWithOwnRecents()
    let a = fixture("demo")
    let b = fixture("readiness")

    await store.open(path: a)
    var value = sceneValue(after: store, current: nil)
    #expect(value == a)

    // File ▸ Open… to `/b`, on the same store.
    await store.open(path: b)
    value = sceneValue(after: store, current: value)
    #expect(value == b)
    // Restoration hands the value back, and the window reopens `/b`.
    #expect(WorkspaceWindowScene.launch(for: value) == .restore(b))
}

@MainActor
@Test("The scene value is the string Recent Workspaces offers for the workspace shown")
func sceneValueMatchesRecentsEntry() async throws {
    let store = storeWithOwnRecents()
    let a = fixture("demo")
    // A spelling `open(path:)` accepts but the menu would not offer.
    let b = fixture("readiness") + "/./"

    await store.open(path: a)
    var value = sceneValue(after: store, current: nil)
    await store.open(path: b)
    value = sceneValue(after: store, current: value)

    let entries = store.recents.paths
    // Recent ▸ b: `openWindow(value:)` with this string must match this
    // window, or a second store opens on the workspace it already shows.
    #expect(entries.first == value)
    // Recent ▸ a: no longer this window's value, so it is not raised showing
    // `/b` — a window for `/a` opens instead.
    #expect(entries.contains(a))
    #expect(value != a)
}

@MainActor
@Test("A failed open keeps the window's scene value")
func failedOpenKeepsSceneValue() async throws {
    let store = storeWithOwnRecents()
    let a = fixture("demo")
    await store.open(path: a)
    var value = sceneValue(after: store, current: nil)

    let missing = NSTemporaryDirectory() + "vbx-scene-missing-\(UUID().uuidString)"
    await store.open(path: missing)
    #expect(store.openedPath == nil)
    value = sceneValue(after: store, current: value)
    #expect(value == a)
}

@Test("New Window's value presents the panel; a nil value runs launch discovery")
func launchActionPerValue() {
    let token = WorkspaceWindowScene.newWindowValue()
    #expect(WorkspaceWindowScene.launch(for: token) == .choose)
    #expect(WorkspaceWindowScene.launch(for: nil) == .discover)
    #expect(WorkspaceWindowScene.launch(for: "/a") == .restore("/a"))
    // Unique per call: a shared constant would make the second ⌘N raise the
    // first empty window rather than open another.
    #expect(WorkspaceWindowScene.newWindowValue() != token)
    // Never a path, so it cannot be restored or matched as a workspace.
    #expect(!token.hasPrefix("/"))
}

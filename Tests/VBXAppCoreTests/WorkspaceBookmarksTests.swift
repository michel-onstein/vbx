import Foundation
import Testing

@testable import VBXAppCore

/// Security-scoped bookmarks for granted workspaces (ADR-031).
///
/// A security-scoped bookmark can be created and resolved outside a sandbox
/// too, so these exercise the real Foundation calls rather than a stand-in.
/// What only a sandbox shows — that a path without a started grant is
/// unreadable — cannot be asserted from a test process.
private func isolatedBookmarks() -> WorkspaceBookmarks {
    let defaults = UserDefaults(suiteName: "vbx-bookmarks-\(UUID().uuidString)")!
    return WorkspaceBookmarks(defaults: defaults, key: "workspaceBookmarks")
}

private func temporaryFolder(_ tag: String = "folder") throws -> URL {
    let url = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-bookmark-\(tag)-\(UUID().uuidString)")
    try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
    return url
}

/// A writable copy of the demo workspace.
private func demoCopy() throws -> URL {
    let fixture = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("Fixtures/demo/.beads/issues.jsonl")
    let dir = try temporaryFolder("demo")
    let beads = dir.appendingPathComponent(".beads")
    try FileManager.default.createDirectory(at: beads, withIntermediateDirectories: true)
    try FileManager.default.copyItem(at: fixture, to: beads.appendingPathComponent("issues.jsonl"))
    return dir
}

@Test("A remembered grant resolves back to its folder and starts access")
func rememberedGrantResolves() throws {
    let bookmarks = isolatedBookmarks()
    let folder = try temporaryFolder()
    defer { try? FileManager.default.removeItem(at: folder) }

    #expect(bookmarks.remember(folder))
    let access = try #require(bookmarks.access(folder.path))
    #expect(access.isActive)
    #expect(
        RecentWorkspaces.standardized(access.url.resolvingSymlinksInPath().path)
            == RecentWorkspaces.standardized(folder.resolvingSymlinksInPath().path))
    access.end()
    // Ending twice must not stop the system's count a second time.
    access.end()
}

@Test("A folder's grant covers what is inside it, and nothing beside it")
func grantCoversDescendantsOnly() throws {
    let bookmarks = isolatedBookmarks()
    let folder = try temporaryFolder()
    defer { try? FileManager.default.removeItem(at: folder) }
    bookmarks.remember(folder)

    #expect(bookmarks.access(folder.appendingPathComponent(".beads").path) != nil)
    // A sibling whose name merely starts with the folder's is not inside it.
    #expect(bookmarks.access(folder.path + "-other") == nil)
    #expect(bookmarks.access("/nowhere/at/all") == nil)
    #expect(WorkspaceBookmarks.covers("/a/b", "/a/b"))
    #expect(WorkspaceBookmarks.covers("/a/b", "/a/b/c"))
    #expect(!WorkspaceBookmarks.covers("/a/b", "/a/bc"))
}

@Test("Grants are kept newest first, once each, and bounded")
func grantsAreBounded() throws {
    let bookmarks = isolatedBookmarks()
    let folders = try (0...WorkspaceBookmarks.limit).map { try temporaryFolder("n\($0)") }
    defer { folders.forEach { try? FileManager.default.removeItem(at: $0) } }

    for folder in folders { bookmarks.remember(folder) }
    bookmarks.remember(folders[folders.count - 2])

    let paths = bookmarks.paths
    #expect(paths.count == WorkspaceBookmarks.limit)
    #expect(paths.first == RecentWorkspaces.standardized(folders[folders.count - 2].path))
    #expect(Set(paths).count == paths.count)
    // The oldest fell off the end.
    #expect(!paths.contains(RecentWorkspaces.standardized(folders[0].path)))

    bookmarks.clear()
    #expect(bookmarks.paths.isEmpty)
}

/// The access the store holds is what every write happens under, so it has to
/// last exactly as long as the workspace is open.
@MainActor
@Test("The store holds the workspace's grant for the session, and drops it on switch and close")
func storeHoldsGrantForSession() async throws {
    let first = try demoCopy()
    let second = try demoCopy()
    defer {
        try? FileManager.default.removeItem(at: first)
        try? FileManager.default.removeItem(at: second)
    }
    let store = ProjectStore()
    store.skipPhase2 = true
    store.recents = RecentWorkspaces(
        defaults: UserDefaults(suiteName: "vbx-recents-\(UUID().uuidString)")!,
        key: "recentWorkspaces")
    store.bookmarks = isolatedBookmarks()
    store.bookmarks.remember(first)

    await store.open(path: first.path)
    #expect(store.loadError == nil)
    let held = try #require(store.workspaceAccess)
    #expect(held.isActive)

    // A workspace with no grant holds none; outside a sandbox it needs none.
    await store.open(path: second.path)
    #expect(store.loadError == nil)
    #expect(store.workspaceAccess == nil)

    await store.open(path: first.path)
    #expect(store.workspaceAccess != nil)
    await store.close()
    #expect(store.workspaceAccess == nil)
}

/// Discovery probes a remembered workspace before opening it, and in a
/// sandbox the probe itself needs the grant.
@MainActor
@Test("Launch discovery opens a granted workspace and holds its grant")
func discoveryUsesGrant() async throws {
    let folder = try demoCopy()
    defer { try? FileManager.default.removeItem(at: folder) }
    let store = ProjectStore()
    store.skipPhase2 = true
    store.recents = RecentWorkspaces(
        defaults: UserDefaults(suiteName: "vbx-recents-\(UUID().uuidString)")!,
        key: "recentWorkspaces")
    store.bookmarks = isolatedBookmarks()
    store.bookmarks.remember(folder)
    store.recents.record(folder.path)

    await store.openInitialWorkspace(
        arguments: [], environment: [:], currentDirectory: "/", probe: store.grantedProbe)
    #expect(store.openedPath == RecentWorkspaces.standardized(folder.path))
    #expect(store.workspaceAccess?.isActive == true)
    await store.close()
}

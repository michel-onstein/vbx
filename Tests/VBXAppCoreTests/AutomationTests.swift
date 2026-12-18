import VBXCore
import CoreSpotlight
import Foundation
import Testing

@testable import VBXAppCore

private typealias Bead = VBXCore.Issue

private var fixturePath: String {
    URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("Fixtures/demo")
        .path
}

// MARK: - URL scheme

@MainActor
@Test("A vbx URL selects the bead it names")
func urlSelectsBead() async throws {
    let store = ProjectStore()
    await store.open(path: fixturePath)

    let url = try #require(BeadURL.open(bead: "vbx-3"))
    let handled = await store.open(url: url)

    #expect(handled)
    #expect(store.focusedID == "vbx-3")
    await store.close()
}

@MainActor
@Test("A vbx URL naming an unknown bead changes nothing")
func urlWithUnknownBead() async throws {
    let store = ProjectStore()
    await store.open(path: fixturePath)
    store.select(id: "vbx-3")

    let url = try #require(BeadURL.open(bead: "vbx-nope"))
    let handled = await store.open(url: url)

    // A stale link must not clear the selection, in a URL exactly as in prose.
    #expect(!handled)
    #expect(store.focusedID == "vbx-3")
    await store.close()
}

@MainActor
@Test("A foreign URL is declined so the system can handle it")
func foreignURL() async throws {
    let store = ProjectStore()
    await store.open(path: fixturePath)

    let url = try #require(URL(string: "https://example.com/open?bead=vbx-3"))
    let handled = await store.open(url: url)

    #expect(!handled)
    await store.close()
}

@MainActor
@Test("A workspace URL opens that workspace")
func urlOpensWorkspace() async throws {
    let store = ProjectStore()
    let url = try #require(BeadURL.open(bead: "vbx-3", workspace: fixturePath))

    let handled = await store.open(url: url)

    #expect(handled)
    #expect(store.isLoaded)
    #expect(store.focusedID == "vbx-3")
    await store.close()
}

// MARK: - Spotlight

@Test("A Spotlight activation resolves to its workspace and bead")
func spotlightActivation() {
    let id = SpotlightIndexer.identifier(workspace: "/w/.beads/issues.jsonl", id: "vbx-3")
    let userInfo: [AnyHashable: Any] = [CSSearchableItemActivityIdentifier: id]
    let target = SpotlightIndexer.target(from: userInfo)
    #expect(target?.workspace == "/w/.beads/issues.jsonl")
    #expect(target?.id == "vbx-3")
}

@Test(
    "A Spotlight activation with nothing usable resolves to nothing",
    arguments: [
        [:] as [AnyHashable: Any],
        [CSSearchableItemActivityIdentifier: ""],
        [CSSearchableItemActivityIdentifier: "vbx-3"],
        ["some-other-key": "vbx-3"],
    ])
func spotlightActivationWithoutID(userInfo: [AnyHashable: Any]) {
    #expect(SpotlightIndexer.target(from: userInfo) == nil)
}

@Test("The same bead id in two workspaces is two Spotlight items in two domains")
func spotlightWorkspacesDoNotCollide() {
    #expect(
        SpotlightIndexer.identifier(workspace: "/a", id: "x-1")
            != SpotlightIndexer.identifier(workspace: "/b", id: "x-1"))
    #expect(SpotlightIndexer.domain(for: "/a") != SpotlightIndexer.domain(for: "/b"))
    #expect(SpotlightIndexer.domain(for: "/a") == SpotlightIndexer.domain(for: "/a"))
}

@Test("A reload removes the ids that vanished, and clears a domain it has not seen")
func spotlightPlan() {
    // vbx-kbr: indexSearchableItems upserts, so a deleted bead stayed findable.
    #expect(
        SpotlightIndexer.plan(previous: ["a", "b", "c"], current: ["a", "c", "d"])
            == .init(clearDomain: false, remove: ["b"]))
    #expect(
        SpotlightIndexer.plan(previous: nil, current: ["a"])
            == .init(clearDomain: true, remove: []))
}

@MainActor
@Test("A Spotlight activation selects the bead")
func spotlightSelects() async {
    let store = ProjectStore()
    await store.open(path: fixturePath)

    let source = store.info?.source ?? ""
    func activation(_ workspace: String, _ id: String) -> [AnyHashable: Any] {
        [CSSearchableItemActivityIdentifier: SpotlightIndexer.identifier(workspace: workspace, id: id)]
    }
    #expect(store.openSpotlightItem(activation(source, "vbx-3")))
    #expect(store.focusedID == "vbx-3")
    // An id the workspace does not hold leaves the selection alone.
    #expect(!store.openSpotlightItem(activation(source, "ghost-1")))
    #expect(store.focusedID == "vbx-3")
    // Another workspace's bead is not this window's to open.
    #expect(!store.openSpotlightItem(activation("/elsewhere", "vbx-1")))
    #expect(store.focusedID == "vbx-3")

    await store.close()
}

@Test("Indexing is inert without a bundle identifier")
func spotlightIsInert() async {
    // The test process has no bundle id, and CSSearchableIndex.default()
    // needs one. Indexing must be a no-op, not a crash — it is a
    // convenience, never a requirement.
    let indexer = SpotlightIndexer()
    await indexer.index(
        [Issue(id: "a", title: "Alpha", status: .open, priority: 1)],
        workspace: "/tmp/x")
    await indexer.clear()
    #expect(Bool(true))
}

// MARK: - Command line tool

@Test("Linking the tool creates a symlink and replaces an existing one")
func linkCommandLineTool() throws {
    let manager = FileManager.default
    let directory = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-cli-test-\(UUID().uuidString)")
    try manager.createDirectory(at: directory, withIntermediateDirectories: true)
    defer { try? manager.removeItem(at: directory) }

    let source = directory.appendingPathComponent("vbx-cli")
    try "#!/bin/sh\n".write(to: source, atomically: true, encoding: .utf8)
    let destination = directory.appendingPathComponent("bin/vbx-cli")
    try manager.createDirectory(
        at: destination.deletingLastPathComponent(), withIntermediateDirectories: true)

    let first = CommandLineTool.link(source: source, destination: destination)
    #expect(first == .installed(path: destination.path))
    let resolved = try manager.destinationOfSymbolicLink(atPath: destination.path)
    #expect(resolved == source.path)

    // Running it again repoints an existing link rather than refusing —
    // which is usually the whole reason to run it twice.
    let second = CommandLineTool.link(source: source, destination: destination)
    #expect(second == .installed(path: destination.path))
}

@Test("Linking reports a failure rather than trapping")
func linkFailure() {
    let source = URL(fileURLWithPath: "/tmp/vbx-cli-does-not-matter")
    // A destination inside a directory that does not exist cannot be created.
    let destination = URL(fileURLWithPath: "/nonexistent-root-\(UUID().uuidString)/vbx-cli")

    let result = CommandLineTool.link(source: source, destination: destination)
    guard case .failed = result else {
        Issue.record("expected a failure, got \(result)")
        return
    }
}

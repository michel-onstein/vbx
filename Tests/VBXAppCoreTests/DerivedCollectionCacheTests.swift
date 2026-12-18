import Combine
import Foundation
import Testing
import VBXCore

@testable import VBXAppCore

// The store's derived collections are cached (vbx-x7b): `visibleIssues` is a
// filter, rank and sort, and views read it several times per body. Each cache
// must be cleared by every input it is derived from, or a stale list is drawn.

private func scratchWorkspace() throws -> URL {
    let source = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("Fixtures/demo/.beads/issues.jsonl")
    let dir = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-cache-\(UUID().uuidString)")
    let beads = dir.appendingPathComponent(".beads")
    try FileManager.default.createDirectory(at: beads, withIntermediateDirectories: true)
    try FileManager.default.copyItem(at: source, to: beads.appendingPathComponent("issues.jsonl"))
    return dir
}

@MainActor
private func openedStore() async throws -> (ProjectStore, URL) {
    let dir = try scratchWorkspace()
    let store = ProjectStore()
    await store.open(path: dir.path)
    return (store, dir)
}

@MainActor
@Test("Repeated reads of visibleIssues compute once")
func visibleIssuesIsMemoised() async throws {
    let (store, dir) = try await openedStore()
    defer { try? FileManager.default.removeItem(at: dir) }
    _ = store.visibleIssues
    let before = store.visibleIssuesComputeCount
    for _ in 0..<5 { _ = store.visibleIssues }
    #expect(store.visibleIssuesComputeCount == before)
    await store.close()
}

@MainActor
@Test("Every input of visibleIssues invalidates the cache")
func visibleIssuesInvalidatedByEachInput() async throws {
    let (store, dir) = try await openedStore()
    defer { try? FileManager.default.removeItem(at: dir) }

    func expectRecompute(_ what: String, _ change: () -> Void) {
        _ = store.visibleIssues
        let before = store.visibleIssuesComputeCount
        change()
        _ = store.visibleIssues
        #expect(store.visibleIssuesComputeCount == before + 1, "\(what) must invalidate")
    }

    expectRecompute("query") { store.query.searchText = "cache" }
    expectRecompute("repoFilter") { store.repoFilter = ["nowhere"] }
    expectRecompute("searchMode") { store.searchMode = .hybrid }
    expectRecompute("searchMinScore") { store.searchMinScore = 0.5 }

    // `issues` (and with it the actionable set and metrics) changes on a real
    // reload.
    let file = dir.appendingPathComponent(".beads/issues.jsonl")
    let original = try String(contentsOf: file, encoding: .utf8)
    let added = original
        + #"{"id":"vbx-99","title":"Added later","status":"open","issue_type":"task","priority":2}"#
        + "\n"
    store.query = IssueQuery()
    store.repoFilter = []
    store.searchMode = .text
    store.searchMinScore = nil
    let count = store.visibleIssues.count
    try added.write(to: file, atomically: true, encoding: .utf8)
    #expect(await store.reload())
    #expect(store.visibleIssues.count == count + 1)
    await store.close()
}

@MainActor
@Test("The id and dependents indexes follow the issues")
func indexesMatchABruteForceScan() async throws {
    let (store, dir) = try await openedStore()
    defer { try? FileManager.default.removeItem(at: dir) }

    func check() {
        #expect(store.issuesByID.count == store.issues.count)
        for issue in store.issues {
            let expected = store.issues.filter { c in
                c.dependencies.contains { $0.dependsOnID == issue.id }
            }.map(\.id)
            #expect(store.dependents(of: issue).map(\.id) == expected)
            #expect(store.beadTitles[issue.id] == issue.title)
        }
    }
    check()

    let file = dir.appendingPathComponent(".beads/issues.jsonl")
    let original = try String(contentsOf: file, encoding: .utf8)
    let first = try #require(store.issues.first)
    let added = original
        + #"{"id":"vbx-99","title":"Added later","status":"open","issue_type":"task","priority":2,"dependencies":[{"issue_id":"vbx-99","depends_on_id":""#
        + first.id + #"","type":"blocks","created_at":"2026-01-01T00:00:00Z"}]}"# + "\n"
    try added.write(to: file, atomically: true, encoding: .utf8)
    #expect(await store.reload())
    check()
    #expect(store.dependents(of: first).contains { $0.id == "vbx-99" })
    #expect(store.issuesByID["vbx-99"] != nil)
    #expect(store.select(id: "vbx-99"))
    await store.close()
}

@MainActor
@Test("A hash-gated no-op reload publishes nothing")
func noOpReloadPublishesNothing() async throws {
    let (store, dir) = try await openedStore()
    defer { try? FileManager.default.removeItem(at: dir) }

    // The first reload may publish once: `info` still carries `changed` from
    // the open.
    _ = await store.reload()

    var fired = 0
    let sub = store.objectWillChange.sink { fired += 1 }
    let changed = await store.reload()
    #expect(!changed)
    #expect(fired == 0, "an unchanged reload published \(fired) times")
    sub.cancel()
    await store.close()
}

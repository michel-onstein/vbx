import VBXCore
import Foundation
import Testing

@testable import VBXAppCore

private var fixturesDirectory: URL {
    URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("Fixtures")
}

private struct Boom: Error, LocalizedError {
    var errorDescription: String? { "boom" }
}

/// A one-shot latch a test holds a read at, and releases when it is ready.
@MainActor
private final class Gate {
    private(set) var entered = false
    private var continuation: CheckedContinuation<Void, Never>?

    func wait() async {
        entered = true
        await withCheckedContinuation { continuation = $0 }
    }

    func release() {
        continuation?.resume()
        continuation = nil
    }
}

@MainActor
private func waitUntil(_ condition: () -> Bool) async {
    var tries = 0
    while !condition(), tries < 500 {
        try? await Task.sleep(for: .milliseconds(10))
        tries += 1
    }
}

@MainActor
@Test("A failed open leaves no report of the workspace it left")
func failedOpenReplacesTheScope() async throws {
    let store = ProjectStore()
    store.skipPhase2 = true
    await store.open(path: fixturesDirectory.appendingPathComponent("sprints").path)
    #expect(!store.sprints.sprints.isEmpty, "premise: the sprints fixture has sprints")
    store.selectedSprintID = store.sprints.sprints[0].id
    store.injectedFailures[.alerts] = Boom()
    await store.reload(force: true)
    #expect(store.unavailable[.alerts] != nil, "premise: a failure is on record")

    await store.open(path: fixturesDirectory.appendingPathComponent("no-such-workspace").path)

    #expect(store.loadError != nil, "premise: the open failed")
    #expect(store.sprints.sprints.isEmpty)
    #expect(store.selectedSprintID.isEmpty)
    #expect(store.unavailable.isEmpty, "failures of the workspace left are still on record")
    #expect(store.labelAnalysis == .empty)
    #expect(store.repos == .empty)
    await store.close()
}

@MainActor
@Test("A read answered after another workspace opened publishes nothing into it")
func lateLabelFlowAnswerIsRefused() async throws {
    let store = ProjectStore()
    store.skipPhase2 = true
    await store.open(path: fixturesDirectory.appendingPathComponent("demo").path)

    // A reload of the first workspace is held at its label flow read.
    let gate = Gate()
    store.answerGate[.labelFlow] = { await gate.wait() }
    let stale = Task { await store.reload(force: true) }
    await waitUntil { gate.entered }
    #expect(gate.entered, "premise: the read is in flight")

    // Another workspace opens and finishes while it waits.
    store.answerGate[.labelFlow] = nil
    await store.open(path: fixturesDirectory.appendingPathComponent("sprints").path)
    #expect(store.unavailable.isEmpty, "premise: the new workspace loaded cleanly")
    let expectedFlow = store.labelFlow

    // The late read now fails. Were it published, the failure would be
    // recorded against the new workspace and its flow overwritten.
    store.injectedFailures[.labelFlow] = Boom()
    gate.release()
    await stale.value

    #expect(store.unavailable[.labelFlow] == nil, "a late failure was recorded against the new workspace")
    #expect(store.labelFlow == expectedFlow, "a late answer overwrote the new workspace's report")
    await store.close()
}

@MainActor
@Test("A triage answered after another workspace opened is not published into it")
func lateTriageAnswerIsRefused() async throws {
    let store = ProjectStore()
    store.skipPhase2 = true
    await store.open(path: fixturesDirectory.appendingPathComponent("demo").path)
    #expect(!store.triage.recommendations.isEmpty, "premise: the demo ranks beads")

    let gate = Gate()
    store.answerGate[.triage] = { await gate.wait() }
    let stale = Task { await store.reload(force: true) }
    await waitUntil { gate.entered }
    #expect(gate.entered, "premise: the read is in flight")

    store.answerGate[.triage] = nil
    // A workspace with nothing in it to rank.
    let empty = FileManager.default.temporaryDirectory
        .appendingPathComponent("vbx-scope-\(UUID().uuidString)")
    try FileManager.default.createDirectory(
        at: empty.appendingPathComponent(".beads"), withIntermediateDirectories: true)
    try Data().write(to: empty.appendingPathComponent(".beads/issues.jsonl"))
    defer { try? FileManager.default.removeItem(at: empty) }
    await store.open(path: empty.path)
    #expect(store.triage.recommendations.isEmpty, "premise: nothing to rank in the new workspace")

    gate.release()
    await stale.value

    #expect(store.triage.recommendations.isEmpty, "the previous workspace's ranking crossed the switch")
    await store.close()
}

@Test("A reload with a changed title is searchable by the new title")
@MainActor
func reloadRebuildsSearchKeys() async throws {
    let dir = FileManager.default.temporaryDirectory
        .appendingPathComponent("vbx-searchkeys-\(UUID().uuidString)")
    try FileManager.default.createDirectory(
        at: dir.appendingPathComponent(".beads"), withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let file = dir.appendingPathComponent(".beads/issues.jsonl")
    func record(_ title: String) -> Data {
        Data("""
            {"id": "sk-1", "title": "\(title)", "description": "", "status": "open", "issue_type": "task", "priority": 2, "created_at": "2026-05-02T09:00:00Z", "updated_at": "2026-06-01T12:00:00Z"}

            """.utf8)
    }
    try record("Zebra crossing").write(to: file)

    let store = ProjectStore()
    store.skipPhase2 = true
    await store.open(path: dir.path)
    store.query.filter = .all
    store.query.searchText = "zebra"
    #expect(store.visibleIssues.map(\.id) == ["sk-1"])

    try record("Walrus harbour").write(to: file)
    await store.reload(force: true)
    store.query.searchText = "walrus"
    #expect(store.visibleIssues.map(\.id) == ["sk-1"], "the key cache still held the old title")
    store.query.searchText = "zebra"
    #expect(store.visibleIssues.isEmpty)
    await store.close()
}

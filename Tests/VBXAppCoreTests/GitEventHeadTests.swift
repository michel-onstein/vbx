import Foundation
import Testing
import VBXCore

@testable import VBXAppCore

/// A `.git` event re-walks the history and recomputes the uncommitted marks
/// only when a `HEAD` moved (vbx-s58).
///
/// The watch covers the whole `.git` directory, so an index rewrite — `git
/// status`, `git add`, an IDE polling — used to run the full correlation walk
/// every time, holding every other engine call for the window behind it.

private let firstBead =
    #"{"id":"t-1","title":"First","status":"open","issue_type":"task","priority":1,"created_at":"2026-01-01T00:00:00Z"}"#

/// Runs git with a fixed identity, so the test depends on nothing the machine
/// has configured.
private func git(_ arguments: [String], in directory: URL) throws {
    let environment = [
        "GIT_AUTHOR_NAME": "Fixture", "GIT_AUTHOR_EMAIL": "fixture@example.invalid",
        "GIT_COMMITTER_NAME": "Fixture", "GIT_COMMITTER_EMAIL": "fixture@example.invalid",
    ].merging(ProcessInfo.processInfo.environment) { mine, _ in mine }
    let process = Process()
    process.executableURL = URL(fileURLWithPath: "/usr/bin/env")
    process.arguments = ["git", "-c", "commit.gpgsign=false"] + arguments
    process.currentDirectoryURL = directory
    process.environment = environment
    process.standardOutput = Pipe()
    process.standardError = Pipe()
    try process.run()
    process.waitUntilExit()
    if process.terminationStatus != 0 {
        throw CocoaError(.executableLoad, userInfo: [NSLocalizedDescriptionKey: "git \(arguments) failed"])
    }
}

@MainActor
private func eventually(timeout: TimeInterval = 20, _ condition: @MainActor () -> Bool) async -> Bool {
    let deadline = Date().addingTimeInterval(timeout)
    while Date() < deadline {
        if condition() { return true }
        try? await Task.sleep(for: .milliseconds(50))
    }
    return condition()
}

@MainActor
@Test("An index-only .git change walks nothing; a commit re-walks")
func onlyAMovedHeadRewalks() async throws {
    let root = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-head-\(UUID().uuidString)")
    defer { try? FileManager.default.removeItem(at: root) }
    let beads = root.appendingPathComponent(".beads")
    try FileManager.default.createDirectory(at: beads, withIntermediateDirectories: true)
    try (firstBead + "\n").write(
        to: beads.appendingPathComponent("issues.jsonl"), atomically: true, encoding: .utf8)
    try git(["init", "-q"], in: root)
    try git(["add", "-A"], in: root)
    try git(["commit", "-qm", "Add the beads"], in: root)

    let store = ProjectStore()
    store.skipPhase2 = true
    var walks = 0
    store.historyOverride = { _ in
        walks += 1
        return .empty
    }
    await store.open(path: root.path)
    #expect(store.isLoaded)
    #expect(await eventually { walks == 1 && store.historyLoaded }, "the open's walk never ran")

    // Staging rewrites the index and moves no HEAD.
    try "staged\n".write(
        to: root.appendingPathComponent("notes.txt"), atomically: true, encoding: .utf8)
    try git(["add", "notes.txt"], in: root)
    let refreshesBefore = store.headRefreshes
    await store.gitDidChange()
    // Long enough for the watcher's own debounced event to have arrived too.
    try await Task.sleep(for: .milliseconds(800))
    #expect(store.headRefreshes == refreshesBefore, "an index-only change recomputed the marks")
    #expect(walks == 1, "an index-only change re-walked the history (\(walks) walks)")

    try git(["commit", "-qm", "Add notes"], in: root)
    await store.gitDidChange()
    #expect(store.headRefreshes == refreshesBefore + 1, "a commit did not recompute the marks")
    #expect(await eventually { walks == 2 }, "a commit did not re-walk the history (\(walks) walks)")

    // And the same HEAD again is nothing.
    await store.gitDidChange()
    try await Task.sleep(for: .milliseconds(800))
    #expect(walks == 2, "a repeated event for the same HEAD re-walked (\(walks) walks)")

    await store.close()
}

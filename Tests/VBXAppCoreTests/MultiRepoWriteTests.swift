import Foundation
import Testing
import VBXCore

@testable import VBXAppCore

/// Editing in a multi-repository workspace (vbx-jwag).
///
/// The app once refused every edit there, because it could not tell which
/// member's tracker a bead lives in. The engine now reports each member's
/// directory, and a write is pinned to the member owning the bead — never to
/// another, and never to a guess.

private func bead(_ id: String, _ title: String) -> String {
    #"{"id":"\#(id)","title":"\#(title)","status":"open","issue_type":"task","priority":2,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}"#
}

private func twoMemberWorkspace() throws -> URL {
    let root = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-jwag-\(UUID().uuidString)")
    for (member, title) in [("api", "API endpoint"), ("web", "Web form")] {
        let beads = root.appendingPathComponent(member).appendingPathComponent(".beads")
        try FileManager.default.createDirectory(at: beads, withIntermediateDirectories: true)
        try (bead("1", title) + "\n").write(
            to: beads.appendingPathComponent("issues.jsonl"), atomically: true, encoding: .utf8)
    }
    let bv = root.appendingPathComponent(".bv")
    try FileManager.default.createDirectory(at: bv, withIntermediateDirectories: true)
    var yaml = "name: Two repositories\nrepos:\n"
    for member in ["api", "web"] {
        yaml += "  - name: \(member)\n    path: \(member)\n    prefix: \"\(member)-\"\n"
    }
    try yaml.write(
        to: bv.appendingPathComponent("workspace.yaml"), atomically: true, encoding: .utf8)
    return root
}

private func resolved(_ path: String) -> String {
    URL(fileURLWithPath: path).resolvingSymlinksInPath().standardizedFileURL.path
}

/// Records every workspace `br` was run in, answering success (and `show`
/// with nothing, so the guard falls back to the stamp it was handed).
private final class Calls: @unchecked Sendable {
    private let lock = NSLock()
    private var _workspaces: [String] = []
    var workspaces: [String] { lock.withLock { _workspaces } }
    func record(_ workspace: String) { lock.withLock { _workspaces.append(workspace) } }
}

@MainActor
private func openStore(_ root: URL, calls: Calls) async -> ProjectStore {
    let store = ProjectStore()
    store.skipPhase2 = true
    store.writer = BeadWriter(
        locate: { "/fake/br" },
        runner: { _, workspace in
            calls.record(workspace)
            return .init(status: 0, standardOutput: "", standardError: "")
        })
    await store.open(path: root.path)
    return store
}

@MainActor
@Test("A bead's edit is written to the member owning it, and to no other")
func editGoesToTheOwningMember() async throws {
    let root = try twoMemberWorkspace()
    defer { try? FileManager.default.removeItem(at: root) }
    let calls = Calls()
    let store = await openStore(root, calls: calls)
    #expect(store.isLoaded)
    #expect(store.repos.isWorkspace)
    #expect(store.canEditBeads, "\(store.editingUnavailableReason ?? "")")
    #expect(store.editingUnavailableReason(for: ["api-1", "web-1"]) == nil)

    #expect(await store.setPriority(0, for: "web-1"))
    #expect(await store.setTitle("Web form, renamed", for: "api-1"))
    let seen = calls.workspaces.map(resolved)
    let web = resolved(root.appendingPathComponent("web").path)
    let api = resolved(root.appendingPathComponent("api").path)
    #expect(seen.contains(web))
    #expect(seen.contains(api))
    // Each command ran in exactly its own member: the first only in web.
    #expect(seen.first == web)

    await store.close()
}

@MainActor
@Test("A label change over a selection spanning members runs once per member")
func labelSpansMembers() async throws {
    let root = try twoMemberWorkspace()
    defer { try? FileManager.default.removeItem(at: root) }
    let calls = Calls()
    let store = await openStore(root, calls: calls)

    #expect(await store.setLabel("urgent", on: ["api-1", "web-1"], present: true))
    #expect(Set(calls.workspaces.map(resolved)).count == 2)
    #expect(calls.workspaces.count == 2)

    await store.close()
}

@MainActor
@Test("A bead matching no member stays read-only, with a reason naming it")
func unownedBeadIsRefused() async throws {
    let root = try twoMemberWorkspace()
    defer { try? FileManager.default.removeItem(at: root) }
    let calls = Calls()
    let store = await openStore(root, calls: calls)

    let reason = store.editingUnavailableReason(for: ["zzz-9"])
    #expect(reason?.contains("zzz-9") == true, "\(reason ?? "nil")")
    #expect(store.writeWorkspace(for: "zzz-9") == nil)
    #expect(await store.setPriority(0, for: "zzz-9") == false)
    #expect(calls.workspaces.isEmpty, "a write was sent to \(calls.workspaces)")
    #expect(store.operationError?.contains("zzz-9") == true)

    await store.close()
}

@Test("RepoInfo decodes the member's path, and tolerates its absence")
func repoInfoDecodesPath() throws {
    let with = try JSONDecoder().decode(
        RepoInfo.self, from: Data(#"{"name":"api","prefix":"api-","path":"/w/api"}"#.utf8))
    #expect(with.path == "/w/api")
    let without = try JSONDecoder().decode(
        RepoInfo.self, from: Data(#"{"name":"api","prefix":"api-"}"#.utf8))
    #expect(without.path.isEmpty)
}

@MainActor
@Test("A single-bead priority edit refuses a closed bead, as the other edits do (vbx-vx1)")
func singleBeadPriorityRefusesClosedBead() async throws {
    let root = try twoMemberWorkspace()
    defer { try? FileManager.default.removeItem(at: root) }
    let api = root.appendingPathComponent("api/.beads/issues.jsonl")
    let closed = bead("1", "API endpoint").replacingOccurrences(
        of: #""status":"open""#, with: #""status":"closed","closed_at":"2026-01-02T00:00:00Z""#)
    try (closed + "\n").write(to: api, atomically: true, encoding: .utf8)
    let calls = Calls()
    let store = await openStore(root, calls: calls)

    #expect(await store.setPriority(0, for: "api-1") == false)
    #expect(await store.setTitle("Renamed", for: "api-1") == false)
    #expect(calls.workspaces.isEmpty, "a write was sent to \(calls.workspaces)")
    #expect(store.operationError?.contains("closed") == true, "\(store.operationError ?? "nil")")

    await store.close()
}

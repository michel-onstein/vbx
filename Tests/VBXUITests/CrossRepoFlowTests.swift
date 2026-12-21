import SwiftUI
import Testing
import VBXAppCore
import VBXCore

@testable import VBXUI

/// The Insights panel for the engine's `cross_repo_flow` (vbx-v71u.8).
@MainActor
@Suite("Cross-repository flow")
struct CrossRepoFlowTests {

    /// `api-1` is blocked by `web-1`: one handoff, web to api.
    private func workspace() throws -> URL {
        let root = URL(fileURLWithPath: NSTemporaryDirectory())
            .appendingPathComponent("vbx-crossflow-\(UUID().uuidString)")
        let manager = FileManager.default
        func write(_ name: String, _ content: String) throws {
            let dir = root.appendingPathComponent("\(name)/.beads")
            try manager.createDirectory(at: dir, withIntermediateDirectories: true)
            try content.write(
                to: dir.appendingPathComponent("issues.jsonl"), atomically: true, encoding: .utf8)
        }
        try write(
            "api",
            #"{"id":"1","title":"API endpoint","status":"open","issue_type":"task","priority":1,"#
                + #""dependencies":[{"issue_id":"1","depends_on_id":"web-1","type":"blocks"}]}"#
                + "\n")
        try write(
            "web",
            #"{"id":"1","title":"Web form","status":"open","issue_type":"task","priority":0}"# + "\n")
        let config = root.appendingPathComponent(".bv")
        try manager.createDirectory(at: config, withIntermediateDirectories: true)
        try """
            name: Flow workspace
            repos:
              - name: api
                path: api
                prefix: "api-"
              - name: web
                path: web
                prefix: "web-"
            """.write(
                to: config.appendingPathComponent("workspace.yaml"),
                atomically: true, encoding: .utf8)
        return root
    }

    @Test("Decodes cross_repo_flow out of project_health")
    func decodes() throws {
        let json = #"""
            {"recommendations":[],"quick_wins":[],"blockers_to_clear":[],
             "project_health":{"cross_repo_flow":{"repos":["api","web"],
               "dependencies":[{"from_repo":"web","to_repo":"api","issue_count":1,
                 "issue_ids":["api-1"],"blocker_ids":["web-1"]}],
               "total_cross_repo_deps":1,"bottleneck_repos":["web"],
               "top_handoff_blockers":[{"issue_id":"web-1","title":"Web form",
                 "source_repo":"web","blocked_repos":["api"],"blocked_count":1,
                 "blocked_ids":["api-1"],"claimable":true}]}}}
            """#
        let triage = try JSONDecoder().decode(Triage.self, from: Data(json.utf8))
        let flow = try #require(triage.crossRepoFlow)
        #expect(flow.totalCrossRepoDeps == 1)
        #expect(flow.dependencies.first?.fromRepo == "web")
        #expect(flow.topHandoffBlockers.first?.id == "web-1")
        // A single-repository triage carries none.
        let plain = try JSONDecoder().decode(Triage.self, from: Data(#"{"project_health":{}}"#.utf8))
        #expect(plain.crossRepoFlow == nil)
    }

    @Test("A workspace with cross-repo blocking shows its handoffs in Insights")
    func workspaceShowsHandoffs() async throws {
        let root = try workspace()
        defer { try? FileManager.default.removeItem(at: root) }
        let store = ProjectStore()
        await store.open(path: root.path)
        await store.computePhase2()

        #expect(store.repos.isWorkspace)
        let flow = try #require(store.triage.crossRepoFlow, "the engine reported no flow")
        #expect(flow.dependencies.map(\.id) == ["web->api"])
        #expect(flow.topHandoffBlockers.map(\.id) == ["web-1"])

        let result = try Snapshot.render(
            CrossRepoFlowPanel().environmentObject(store).padding(),
            name: "cross-repo-flow", size: CGSize(width: 420, height: 260))
        #expect(result.inkCoverage() > 0.01, "the cross-repo panel looks blank")
        await store.close()
    }

    @Test("A single-repository workspace has no cross-repo panel")
    func singleRepoHidesPanel() async {
        let store = await Fixture.loadedStore()
        #expect(!store.repos.isWorkspace)
        #expect(store.triage.crossRepoFlow == nil)
        await store.close()
    }
}

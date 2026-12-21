import Foundation
import SwiftUI
import Testing
import VBXCore
import VBXEngine

@testable import VBXAppCore
@testable import VBXUI

/// The multi-select what-if in the inspector: the engine's batch result, shown
/// as it came, and an unavailable state when the call fails (vbx-v71u.4).
@MainActor
@Suite("Batch what-if")
struct BatchWhatIfTests {

    @Test("Decoding keeps the synergy figure and the beads it frees")
    func decodesSynergy() throws {
        let json = """
            {"issue_ids":["a","b"],"issues":[{"issue_id":"a","title":"A","status":"open","priority":1},
            {"issue_id":"b","title":"B","status":"closed","priority":2,"already_closed":true}],
            "active_count":1,"synergy_unblocks":1,"synergy_issue_ids":["c"],
            "delta":{"direct_unblocks":2,"transitive_unblocks":3,"blocked_reduction":2,
            "depth_reduction":0.5,"unblocked_issue_ids":["c","d"],"parallelization_gain":1,
            "explanation":"Completing this unblocks 2"}}
            """
        let batch = try JSONDecoder().decode(WhatIfBatch.self, from: Data(json.utf8))
        #expect(batch.synergyUnblocks == 1)
        #expect(batch.synergyIssueIDs == ["c"])
        #expect(batch.activeCount == 1)
        #expect(batch.delta.unblockedIssueIDs == ["c", "d"])
        #expect(batch.delta.parallelizationGain == 1)
        #expect(batch.issues.last?.alreadyClosed == true)
    }

    @Test("The store asks the engine for the whole selection")
    func engineAnswers() async throws {
        let store = await Fixture.loadedStore()
        let batch = try #require(await store.whatIf(["vbx-4", "vbx-12"]))
        #expect(batch.issueIDs == ["vbx-4", "vbx-12"])
        #expect(batch.activeCount == 2)
        #expect(Set(batch.delta.unblockedIssueIDs) == ["vbx-18", "vbx-9"], "\(batch)")
        #expect(store.unavailableReason(.whatIf) == nil)
        await store.close()
    }

    @Test("One bead is not a batch")
    func singleBeadIsNoBatch() async throws {
        let store = await Fixture.loadedStore()
        #expect(await store.whatIf(["vbx-4"]) == nil)
        #expect(store.unavailableReason(.whatIf) == nil)
        await store.close()
    }

    @Test("A failed call is unavailable, never zero unblocks")
    func failureIsUnavailable() async throws {
        let store = await Fixture.loadedStore()
        store.injectedFailures[.whatIf] = UnavailableReportTests.failure(.whatIf)
        #expect(await store.whatIf(["vbx-4", "vbx-12"]) == nil)
        #expect(store.unavailableReason(.whatIf) != nil)
        await store.close()
    }

    @Test("The inspector draws the batch result for a multi-selection")
    func inspectorDrawsBatch() async throws {
        let store = await Fixture.loadedStore()
        store.selection = ["vbx-4", "vbx-12"]
        let batch = try #require(await store.whatIf(["vbx-4", "vbx-12"]))
        let size = CGSize(width: 420, height: 400)
        let result = try Snapshot.render(
            WhatIfResultBody(result: batch).environmentObject(store).padding(14),
            name: "batch-whatif", size: size)
        #expect(result.inkCoverage() > 0.01, "batch what-if looks blank")
        await store.close()
    }

    @Test("A failed batch draws the unavailable label")
    func unavailableDrawn() async throws {
        let store = await Fixture.loadedStore()
        store.injectedFailures[.whatIf] = UnavailableReportTests.failure(.whatIf)
        store.selection = ["vbx-4", "vbx-12"]
        _ = await store.whatIf(["vbx-4", "vbx-12"])
        let size = CGSize(width: 420, height: 200)
        let result = try Snapshot.render(
            BatchWhatIfView(ids: ["vbx-4", "vbx-12"]).environmentObject(store),
            name: "batch-whatif-unavailable", size: size)
        // .task does not run in a snapshot; the store already holds the reason.
        #expect(result.inkCoverage() > 0.01)
        await store.close()
    }
}

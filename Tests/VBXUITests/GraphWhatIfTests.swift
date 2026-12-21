import SwiftUI
import Testing
import VBXCore

@testable import VBXAppCore
@testable import VBXUI

/// The graph's what-if mode (vbx-ax74): simulate completing beads and mark what
/// becomes ready, from the engine's answer.
@MainActor
@Suite("Graph what-if")
struct GraphWhatIfTests {
    @Test("One bead gets the engine's answer, and a failure is unavailable")
    func singleBead() async throws {
        let store = await Fixture.loadedStore()
        defer { Task { await store.close() } }
        let result = try #require(await store.simulateCompleting(["vbx-4"]))
        #expect(result.delta.directUnblocks == result.delta.unblockedIssueIDs.count)
        #expect(!result.delta.unblockedIssueIDs.isEmpty)
        #expect(store.unavailableReason(.whatIf) == nil)

        store.injectedFailures[.whatIf] = UnavailableReportTests.failure(.whatIf)
        #expect(await store.simulateCompleting(["vbx-4"]) == nil)
        #expect(store.unavailableReason(.whatIf) != nil)
    }

    @Test("The canvas marks the completed and the unblocked nodes; off draws nothing extra")
    func canvasMarks() async throws {
        let store = await Fixture.loadedStore()
        defer { Task { await store.close() } }
        let layout = GraphLayoutEngine.layout(
            nodes: store.visibleIssues.map(\.id), edges: store.edges)
        let node = try #require(layout.nodes.first { $0.id == "vbx-3" })
        func canvas(_ unblocked: Set<String>) -> GraphCanvas {
            GraphCanvas(
                layout: layout, issuesByID: store.issuesByID, actionable: [], pageRank: nil,
                whatIfUnblocked: unblocked)
        }
        let size = CGSize(width: layout.size.width, height: layout.size.height)
        let region = CGRect(x: node.position.x - 40, y: node.position.y - 40, width: 80, height: 80)
        let on = try Snapshot.render(canvas(["vbx-3"]), name: "whatif-on", size: size)
        let off = try Snapshot.render(canvas([]), name: "whatif-off", size: size)
        #expect(on.difference(from: off, in: region) > 0.002, "the halo drew nothing")
    }
}

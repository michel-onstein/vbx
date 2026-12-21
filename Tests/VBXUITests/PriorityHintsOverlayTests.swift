import SwiftUI
import Testing
@testable import VBXAppCore
import VBXCore

@testable import VBXUI

/// The graph's priority-hints overlay (vbx-ncte): the engine's suggestions,
/// drawn on the nodes they name.
@MainActor
@Suite("Priority hints overlay")
struct PriorityHintsOverlayTests {
    @Test("A node the engine asks to re-prioritise is marked; the overlay off draws nothing extra")
    func canvasMarksHintedNode() async throws {
        let store = await Fixture.loadedStore()
        defer { Task { await store.close() } }
        let layout = GraphLayoutEngine.layout(
            nodes: store.visibleIssues.map(\.id), edges: store.edges)
        let node = try #require(layout.nodes.first { $0.id == "vbx-3" })
        let hint = PriorityHint(
            id: "vbx-3", currentPriority: 2, suggestedPriority: 0, confidence: 0.9,
            direction: .increase)
        func canvas(_ hints: [String: PriorityHint]) -> GraphCanvas {
            GraphCanvas(
                layout: layout, issuesByID: store.issuesByID, actionable: [], pageRank: nil,
                priorityHints: hints)
        }
        let size = CGSize(width: layout.size.width, height: layout.size.height)
        // The badge sits on the node's upper right, its text beside it.
        let region = CGRect(x: node.position.x, y: node.position.y - 34, width: 60, height: 30)

        let on = try Snapshot.render(canvas(["vbx-3": hint]), name: "hints-on", size: size)
        let off = try Snapshot.render(canvas([:]), name: "hints-off", size: size)
        #expect(on.difference(from: off, in: region) > 0.002, "the hint drew nothing")
    }

    @Test("The store reads the hints once, from the engine, and a failure is unavailable")
    func storeReadsHints() async throws {
        let store = await Fixture.loadedStore()
        defer { Task { await store.close() } }
        #expect(store.priorityHints == nil)
        await store.loadPriorityHints()
        #expect(store.priorityHints?.recommendations.isEmpty == false)
        #expect(store.unavailableReason(.priorityHints) == nil)

        store.injectedFailures[.priorityHints] = UnavailableReportTests.failure(.priorityHints)
        await store.loadPriorityHints()
        #expect(store.unavailableReason(.priorityHints) != nil)
    }
}

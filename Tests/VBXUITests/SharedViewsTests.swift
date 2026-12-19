import SwiftUI
import Testing
import VBXCore

@testable import VBXUI

@MainActor
@Suite("Shared views")
struct SharedViewsTests {

    @Test("Pinned and hooked share one tint, so the chip and the graph agree")
    func pinnedAndHookedAreTeal() {
        #expect(IssueStatus.pinned.tint == .teal)
        #expect(IssueStatus.hooked.tint == .teal)
        // The graph used to give these `.secondary`.
        #expect(IssueStatus.pinned.graphFill == IssueStatus.pinned.tint)
    }

    @Test("A closed node recedes; every other node is its status tint")
    func graphFill() {
        #expect(IssueStatus.closed.graphFill == Color.green.opacity(0.55))
        #expect(IssueStatus.review.graphFill == IssueStatus.review.tint)
    }

    @Test("The legend names review and deferred, which the graph draws")
    func legendCoversDrawnStatuses() {
        #expect(IssueStatus.graphLegend.contains(.review))
        #expect(IssueStatus.graphLegend.contains(.deferred))
        #expect(Set(IssueStatus.graphLegend).count == IssueStatus.graphLegend.count)
    }

    @Test("A stat draws its value and caption")
    func statDraws() throws {
        let result = try Snapshot.render(
            StatView(value: "42", label: "open").padding(4),
            name: "stat-view",
            size: CGSize(width: 80, height: 50)
        )
        #expect(result.inkCoverage() > 0.01)
    }

    @Test("Labels drawn twice on one bead both get a pill")
    func duplicateLabelsKeepBothPills() throws {
        let one = try Snapshot.render(
            LabelPills(labels: ["engine"]).padding(4),
            name: "label-pills-one",
            size: CGSize(width: 200, height: 28)
        )
        let two = try Snapshot.render(
            LabelPills(labels: ["engine", "engine"]).padding(4),
            name: "label-pills-duplicate",
            size: CGSize(width: 200, height: 28)
        )
        #expect(two.inkCoverage() > one.inkCoverage())
    }
}

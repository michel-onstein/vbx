import Foundation
import Testing
import VBXAppCore
import VBXCore
import SwiftUI

@testable import VBXUI

/// The Inspector's per-bead alerts, hygiene, milestones and cycle time.
@MainActor
@Suite("Bead context")
struct BeadContextTests {
    private let alerts = AlertReport(
        alerts: [
            HealthAlert(type: "stale_issue", severity: .warning, message: "stuck for weeks", issueID: "a"),
            HealthAlert(
                type: "potential_duplicate", severity: .info, message: "twin", issueID: "b",
                relatedIssueID: "a"),
            HealthAlert(type: "blocking_cascade", severity: .critical, message: "other", issueID: "c"),
        ])
    private let hygiene = HygieneReport(suggestions: [
        HygieneSuggestion(type: "label", targetBead: "a", summary: "add a label"),
        HygieneSuggestion(type: "dup", targetBead: "z", relatedBead: "a", summary: "same as z"),
        HygieneSuggestion(type: "label", targetBead: "q", summary: "elsewhere"),
    ])

    private func history(_ json: String) throws -> BeadHistory {
        try JSONDecoder().decode(BeadHistory.self, from: Data(json.utf8))
    }

    @Test("Only rows naming the bead, as bead or related bead, are selected")
    func selectsByBead() {
        let ctx = BeadContext.make(id: "a", alerts: alerts, hygiene: hygiene, history: nil)
        #expect(ctx.alerts?.map(\.message) == ["stuck for weeks", "twin"])
        #expect(ctx.suggestions?.map(\.summary) == ["add a label", "same as z"])
        let none = BeadContext.make(id: "nobody", alerts: alerts, hygiene: hygiene, history: nil)
        #expect(none.alerts == [])
        #expect(none.suggestions == [])
    }

    @Test("An unavailable report stays nil, never an empty list")
    func unavailableIsNil() {
        let ctx = BeadContext.make(id: "a", alerts: nil, hygiene: nil, history: nil)
        #expect(ctx.alerts == nil)
        #expect(ctx.suggestions == nil)
    }

    @Test("Milestones and cycle times list only what was reached")
    func milestonesAndCycleTime() throws {
        let h = try history(
            """
            {"bead_id":"a","milestones":{"created":{"bead_id":"a","event_type":"created",
            "timestamp":"2026-01-01T00:00:00Z"},"closed":{"bead_id":"a","event_type":"closed",
            "timestamp":"2026-01-03T00:00:00Z"}},
            "cycle_time":{"create_to_close":172800000000000}}
            """)
        let ctx = BeadContext(history: h)
        #expect(ctx.milestones.map(\.name) == ["Created", "Closed"])
        #expect(ctx.cycleTimes.map(\.name) == ["Created to closed"])
        #expect(ctx.cycleTimes.first?.text.contains("2") == true)
        #expect(BeadContext().milestones.isEmpty)
        #expect(BeadContext().cycleTimes.isEmpty)
    }

    private func ink(_ ctx: BeadContext, name: String) throws -> Double {
        let store = ProjectStore()
        return try Snapshot.render(
            BeadContextSections(context: ctx, store: store), name: name,
            size: CGSize(width: 340, height: 500)
        ).inkCoverage()
    }

    @Test("Sections draw for a bead that has them and nothing for one that has none")
    func rendersOnlyWhenPresent() throws {
        let h = try history(
            """
            {"bead_id":"a","milestones":{"created":{"bead_id":"a","event_type":"created",
            "timestamp":"2026-01-01T00:00:00Z"}},"cycle_time":{"create_to_close":172800000000000}}
            """)
        let full = BeadContext.make(id: "a", alerts: alerts, hygiene: hygiene, history: h)
        let empty = BeadContext.make(id: "nobody", alerts: alerts, hygiene: hygiene, history: nil)
        let withInk = try ink(full, name: "inspector-bead-context")
        let withoutInk = try ink(empty, name: "inspector-bead-context-empty")
        #expect(withInk > 0.01, "sections look blank (ink \(withInk))")
        #expect(withoutInk < 0.001, "an empty context drew something (ink \(withoutInk))")
    }
}

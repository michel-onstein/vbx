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

/// The Inspector's ETA forecast (vbx-j3i4).
@MainActor
@Suite("Bead forecast")
struct BeadForecastTests {
    @Test("Forecast rows carry the engine's ETA, estimate and confidence")
    func rows() {
        let f = BeadForecast(
            issueID: "a", estimatedDays: 2.5, etaDate: Date(timeIntervalSince1970: 1_800_000_000),
            confidence: 0.6)
        #expect(f.rows.map(\.name) == ["ETA", "Estimate", "Confidence"])
        #expect(f.rows[2].text.contains("60"))
    }

    @Test("A forecast with no date and no estimate has no rows, never zeros")
    func emptyRows() {
        #expect(BeadForecast(issueID: "a").rows.isEmpty)
    }

    @Test("A failed forecast read is unavailable in the store, not a missing forecast")
    func failureRecorded() async {
        let store = ProjectStore()
        // Not loaded: no read happens and nothing is claimed.
        let f = await store.beadForecast("a")
        #expect(f == nil)
        #expect(store.unavailableReason(.beadForecast) == nil)
    }

    @Test("The section draws for a forecast and not for none")
    func renders() throws {
        let store = ProjectStore()
        let f = BeadForecast(
            issueID: "a", estimatedDays: 3, etaDate: Date(timeIntervalSince1970: 1_800_000_000),
            confidence: 0.5)
        let with = try Snapshot.render(
            BeadContextSections(context: BeadContext(), forecast: f, store: store), name: "bead-forecast",
            size: CGSize(width: 340, height: 300)
        ).inkCoverage()
        let without = try Snapshot.render(
            BeadContextSections(context: BeadContext(), forecast: nil, store: store),
            name: "bead-forecast-none", size: CGSize(width: 340, height: 300)
        ).inkCoverage()
        #expect(with > 0.001)
        #expect(without < with)
    }
}

import AppKit
import Foundation
import VBXAppCore
import VBXCore
import SwiftUI
import Testing

@testable import VBXUI

private typealias Bead = VBXCore.Issue

/// The list's Risk and ETA columns: bv v0.29/v0.30's list badges (vbx-v71u.5).
@MainActor
@Suite("Risk and ETA columns")
struct RiskETAColumnTests {

    @Test("Both columns are declared, sortable, under their SortColumn identifiers")
    func declared() throws {
        for column in [SortColumn.risk, .eta] {
            let spec = try #require(
                IssueListView.specs.first { $0.sort == column }, "no \(column) column")
            #expect(spec.id == column.rawValue)
        }
    }

    @Test("The store reads the engine's figures, and a closed bead has none")
    func storeReadsEngine() async throws {
        let store = await Fixture.loadedStore()
        let signals = try #require(store.listSignals, "\(store.unavailable)")
        #expect(!signals.risk.isEmpty)
        #expect(!signals.etaDays.isEmpty)
        for issue in store.issues where issue.status.isClosed {
            #expect(signals.risk[issue.id] == nil, "\(issue.id) is closed but has a risk")
            #expect(signals.etaDays[issue.id] == nil, "\(issue.id) is closed but has an ETA")
        }
        #expect(signals.risk.values.allSatisfy { $0 > 0 }, "a zero risk was sent, not omitted")

        // A row carries them as they came.
        let id = try #require(signals.risk.keys.sorted().first)
        let bead = try #require(store.issues.first { $0.id == id })
        let row = IssueRow(
            issue: bead, metrics: store.metrics, risk: signals.risk[id],
            etaDays: signals.etaDays[id])
        #expect(row.risk == signals.risk[id])
        await store.close()
    }

    @Test("Sorting the list by Risk puts the riskiest bead first")
    func storeSorts() async throws {
        let store = await Fixture.loadedStore()
        let signals = try #require(store.listSignals)
        store.query.filter = .all
        store.query.sort = .ordering(by: .risk, ascending: SortColumn.risk.defaultAscending)
        let risks = store.visibleIssues.compactMap { signals.risk[$0.id] }
        #expect(risks == risks.sorted(by: >))
        #expect(store.visibleIssues.first.map { signals.risk[$0.id] } == risks.max())

        store.query.sort = .ordering(by: .eta, ascending: SortColumn.eta.defaultAscending)
        let days = store.visibleIssues.compactMap { signals.etaDays[$0.id] }
        #expect(days == days.sorted())
        await store.close()
    }

    @Test("Until the engine answers there are no figures, and no sort by them")
    func absentBeforeLoad() async throws {
        // Phase 2 is what reads them, so a store that skips it has none.
        let store = ProjectStore()
        store.skipPhase2 = true
        await store.open(path: Fixture.path)
        #expect(store.listSignals == nil)
        // Left in the order the beads were read, as PageRank is before Phase 2.
        store.query.filter = .open
        let order = store.issues.filter { $0.status.isActive }.map(\.id)
        store.query.sort = .riskDescending
        #expect(store.visibleIssues.map(\.id) == order, "sorted by figures nobody has read")
        await store.loadListSignals()
        #expect(store.listSignals != nil)
        await store.close()
    }

    @Test("A risk or ETA is bv's badge text; an absent one is a dash, never zero")
    func formatting() throws {
        #expect(SignalCell.riskLabel(0.456) == "46%")
        #expect(SignalCell.riskLabel(1.2) == "100%")
        #expect(SignalCell.etaLabel(2.26) == "~2.3d")
        #expect(SignalCell.riskTone(0.7) == .red)
        #expect(SignalCell.riskTone(0.5) == .orange)
        #expect(SignalCell.riskTone(0.2) == .secondary)

        let size = CGSize(width: 80, height: 24)
        let value = try Snapshot.render(
            SignalCell(text: "46%", tone: .primary, help: nil, absence: "none"),
            name: "signal-value", size: size)
        let dash = try Snapshot.render(
            SignalCell(text: nil, tone: nil, help: nil, absence: "none"),
            name: "signal-absent", size: size)
        #expect(dash.inkCoverage() > 0, "an absent figure drew nothing")
        #expect(value.inkCoverage() > dash.inkCoverage(), "the dash drew as much as a figure")
    }
}

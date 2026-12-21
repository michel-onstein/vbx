import Foundation
import Testing

@testable import VBXCore

private typealias Bead = VBXCore.Issue

/// bv v0.29/v0.30's `Risk ↓` and `ETA ↑` as list orderings (vbx-v71u.5).
@Suite("Risk and ETA sorting")
struct RiskETASortTests {

    /// Five beads: three with figures, an open one with none and a closed one
    /// with none, so where absent beads land is visible.
    private static let beads: [Bead] = [
        Issue(id: "a", title: "A", status: .open, priority: 2),
        Issue(id: "b", title: "B", status: .open, priority: 1),
        Issue(id: "c", title: "C", status: .inProgress, priority: 3),
        Issue(id: "d", title: "D", status: .closed, priority: 0),
        Issue(id: "e", title: "E", status: .open, priority: 4),
    ]

    private static let signals = ListSignals(
        risk: ["a": 0.2, "b": 0.7, "c": 0.5],
        etaDays: ["a": 3.5, "b": 0.5, "c": 12])

    private func ids(_ mode: SortMode, signals: ListSignals? = signals) -> [String] {
        IssueQuery(filter: .all, sort: mode)
            .apply(to: Self.beads, signals: signals)
            .map(\Bead.id)
    }

    @Test("A first click sorts in bv's direction: riskiest and soonest first")
    func bvDirection() {
        #expect(!SortColumn.risk.defaultAscending)
        #expect(SortColumn.eta.defaultAscending)
        let risk = SortMode.ordering(by: .risk, ascending: SortColumn.risk.defaultAscending)
        let eta = SortMode.ordering(by: .eta, ascending: SortColumn.eta.defaultAscending)
        #expect(risk.displayName == "Risk ↓")
        #expect(eta.displayName == "ETA ↑")
        // Absent last: the open bead before the closed one, as bv orders them.
        #expect(ids(risk) == ["b", "c", "a", "e", "d"])
        #expect(ids(eta) == ["b", "a", "c", "e", "d"])
    }

    @Test("Reversed, a bead with no figure still sorts last — absent is not zero")
    func absentStaysLast() {
        #expect(ids(.riskAscending) == ["a", "c", "b", "e", "d"])
        #expect(ids(.etaDescending) == ["c", "a", "b", "e", "d"])
    }

    @Test("The orderings are inert until the engine has answered")
    func inertWithoutSignals() {
        for mode in [SortMode.riskDescending, .riskAscending, .etaAscending, .etaDescending] {
            #expect(mode.requiresListSignals)
            #expect(ids(mode, signals: nil) == ["a", "b", "c", "d", "e"], "\(mode)")
        }
        for column in SortColumn.allCases {
            #expect(column.requiresListSignals == (column == .risk || column == .eta))
        }
    }

    @Test("The engine's payload decodes, keyed as it sends it")
    func decodes() throws {
        let json = Data(#"{"risk":{"x":0.5},"eta_days":{"x":2.25}}"#.utf8)
        let decoded = try JSONDecoder().decode(ListSignals.self, from: json)
        #expect(decoded == ListSignals(risk: ["x": 0.5], etaDays: ["x": 2.25]))
    }
}

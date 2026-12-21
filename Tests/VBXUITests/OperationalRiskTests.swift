import Foundation
import VBXAppCore
import VBXCore
import SwiftUI
import Testing

@testable import VBXUI

/// Insights' High-Risk Watchlist and collateral-ranked cycle cuts: bv 0.28 and
/// 0.29's operational-risk panels (vbx-v71u.9).
@MainActor
@Suite("Operational risk panels")
struct OperationalRiskTests {

    /// A copy of the demo with a two-bead dependency cycle appended.
    static func cyclicStore() async throws -> (store: ProjectStore, directory: URL) {
        let directory = try Fixture.copy(prefix: "vbx-cycle")
        let file = directory.appendingPathComponent(".beads/issues.jsonl")
        var text = try String(contentsOf: file, encoding: .utf8)
        if !text.hasSuffix("\n") { text += "\n" }
        func row(_ id: String, blockedBy other: String) -> String {
            "{\"id\": \"\(id)\", \"title\": \"Cycle \(id)\", \"status\": \"open\", "
                + "\"issue_type\": \"task\", \"priority\": 1, "
                + "\"created_at\": \"2026-05-01T09:00:00Z\", \"updated_at\": \"2026-08-01T09:00:00Z\", "
                + "\"dependencies\": [{\"issue_id\": \"\(id)\", \"depends_on_id\": \"\(other)\", "
                + "\"type\": \"blocks\", \"created_at\": \"2026-05-01T09:00:00Z\"}]}\n"
        }
        text += row("vbx-cyc1", blockedBy: "vbx-cyc2") + row("vbx-cyc2", blockedBy: "vbx-cyc1")
        try text.write(to: file, atomically: true, encoding: .utf8)
        let store = ProjectStore()
        await store.open(path: directory.path)
        await store.computePhase2()
        return (store, directory)
    }

    @Test("The store reads the watchlist and a cycle's cuts from the engine")
    func storeReadsEngine() async throws {
        let (store, directory) = try await Self.cyclicStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        let risk = try #require(store.operationalRisk, "\(store.unavailable)")
        #expect(!risk.highRisk.isEmpty)
        #expect(risk.highRisk.count <= 10)
        let scores = risk.highRisk.map(\.compositeRisk)
        #expect(scores == scores.sorted(by: >))

        let cuts = try #require(risk.cycleCuts)
        #expect(cuts.isUsable)
        #expect(cuts.cycleCount >= 1)
        let cut = try #require(cuts.cuts.first)
        #expect(["vbx-cyc1", "vbx-cyc2"].contains(cut.from))
        #expect(["vbx-cyc1", "vbx-cyc2"].contains(cut.to))
        #expect(cut.impact >= 1)
        #expect(cut.removeToken == "remove:\(cut.from):\(cut.to)")
        await store.close()
    }

    @Test("A workspace without a cycle has no cut, and says so")
    func noCycle() async throws {
        let store = await Fixture.loadedStore()
        let cuts = try #require(store.operationalRisk?.cycleCuts, "\(store.unavailable)")
        #expect(cuts.cycleCount == 0)
        #expect(cuts.cuts.isEmpty)
        await store.close()
    }

    @Test("Both panels draw the engine's data")
    func panelsDraw() async throws {
        let (store, directory) = try await Self.cyclicStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        let size = CGSize(width: 520, height: 300)
        let region = CGRect(origin: .zero, size: size)
        let watch = try Snapshot.render(
            HighRiskPanel().environmentObject(store), name: "operational-risk-watchlist", size: size)
        #expect(watch.inkCoverage(in: region) > 0.01, "watchlist drew nothing")
        let cuts = try Snapshot.render(
            CycleCutsPanel().environmentObject(store), name: "operational-risk-cycle-cuts",
            size: size)
        #expect(cuts.inkCoverage(in: region) > 0.01, "cycle cuts drew nothing")

        // Not the panel's no-cycle state.
        let (clean, _) = (await Fixture.loadedStore(), ())
        let none = try Snapshot.render(
            CycleCutsPanel().environmentObject(clean), name: "operational-risk-no-cycle",
            size: size)
        #expect(cuts.difference(from: none, in: region) > 0.002)
        await store.close()
        await clean.close()
    }

    @Test("The payload decodes with its optional parts absent")
    func decoding() throws {
        let empty = try JSONDecoder().decode(OperationalRisk.self, from: Data("{}".utf8))
        #expect(empty.highRisk.isEmpty)
        #expect(empty.cycleCuts == nil)

        let json = """
            {"high_risk": [{"issue_id": "a-1", "title": "T", "status": "open",
              "composite_risk": 0.4, "explanation": "why"}],
             "advanced_insights": {"cycle_break": {
               "status": {"state": "skipped", "reason": "too large"},
               "cycle_count": 3,
               "suggestions": [{"edge_from": "a", "edge_to": "b", "impact": 2,
                 "collateral": 1, "rationale": "r"}]}}}
            """
        let risk = try JSONDecoder().decode(OperationalRisk.self, from: Data(json.utf8))
        #expect(risk.highRisk.first?.issueID == "a-1")
        #expect(risk.highRisk.first?.compositeRisk == 0.4)
        let cuts = try #require(risk.cycleCuts)
        #expect(!cuts.isUsable)
        #expect(cuts.reason == "too large")
        #expect(cuts.cuts.first?.collateral == 1)
    }
}

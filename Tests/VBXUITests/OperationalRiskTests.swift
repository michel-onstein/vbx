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

    @Test("The store reads bv 0.30's top-k set, k-paths and parallel cut")
    func advancedInsights() async throws {
        let store = await Fixture.loadedStore()
        let risk = try #require(store.operationalRisk, "\(store.unavailable)")
        let topK = try #require(risk.topK)
        #expect(topK.status.isUsable)
        #expect(!topK.items.isEmpty)
        #expect(topK.items.map(\.marginalGain).reduce(0, +) == topK.totalGain)
        let paths = try #require(risk.kPaths)
        #expect(paths.paths.first.map { $0.length == $0.issueIDs.count } == true)
        let cut = try #require(risk.parallelCut)
        #expect(cut.suggestions.first.map { $0.parallelGain >= 1 } == true)
        await store.close()
    }

    @Test("The advanced-insight panels draw the engine's data")
    func advancedPanelsDraw() async throws {
        let store = await Fixture.loadedStore()
        let size = CGSize(width: 520, height: 260)
        let region = CGRect(origin: .zero, size: size)
        let panels: [(String, AnyView)] = [
            ("top-k", AnyView(TopKPanel().environmentObject(store))),
            ("k-paths", AnyView(KPathsPanel().environmentObject(store))),
            ("parallel-cut", AnyView(ParallelCutPanel().environmentObject(store))),
        ]
        for (name, view) in panels {
            let image = try Snapshot.render(view, name: "advanced-insights-\(name)", size: size)
            #expect(image.inkCoverage(in: region) > 0.01, "\(name) drew nothing")
        }
        await store.close()
    }

    @Test("The advanced insights decode, and a skipped section is not usable")
    func advancedDecoding() throws {
        let json = """
            {"advanced_insights": {
              "topk_set": {"status": {"state": "available", "capped": true},
                "items": [{"id": "a", "title": "A", "marginal_gain": 3, "unblocks": ["b"]}],
                "total_gain": 3},
              "k_paths": {"status": {"state": "skipped", "reason": "too large"},
                "paths": [{"rank": 1, "length": 2, "issue_ids": ["a", "b"]}]},
              "parallel_cut": {"status": {"state": "computed"},
                "suggestions": [{"id": "a", "title": "A", "parallel_gain": 2,
                  "enabled_tracks": ["b", "c"]}], "max_parallel": 4}}}
            """
        let risk = try JSONDecoder().decode(OperationalRisk.self, from: Data(json.utf8))
        #expect(risk.topK?.items.first?.marginalGain == 3)
        #expect(risk.topK?.status.capped == true)
        #expect(risk.kPaths?.status.isUsable == false)
        #expect(risk.kPaths?.status.reason == "too large")
        #expect(risk.kPaths?.paths.first?.issueIDs == ["a", "b"])
        #expect(risk.parallelCut?.suggestions.first?.enabledTracks == ["b", "c"])
        #expect(risk.parallelCut?.maxParallel == 4)
    }
}

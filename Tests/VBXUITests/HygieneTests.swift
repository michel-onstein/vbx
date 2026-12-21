import Foundation
import SwiftUI
import Testing
import VBXAppCore
import VBXCore

@testable import VBXUI

/// The Alerts panel's Hygiene tab: bv 0.30's suggestions (vbx-v71u.12).
@MainActor
@Suite("Hygiene tab")
struct HygieneTests {

    @Test("The store reads the demo's hygiene findings from the engine")
    func storeReadsEngine() async throws {
        let store = await Fixture.loadedStore()
        await store.loadHygiene()
        let report = try #require(store.hygiene, "\(store.unavailable)")
        #expect(!report.suggestions.isEmpty)
        let label = try #require(report.suggestions.first { $0.type == "label_suggestion" })
        #expect(label.targetBead == "vbx-3")
        #expect(label.confidence > 0 && label.confidence <= 1)
        #expect(store.unavailableReason(.hygiene) == nil)
        await store.close()
    }

    @Test("A payload decodes, keeps an unknown type, and drops a blank command")
    func decodes() throws {
        let json = """
            {"suggestions":{"suggestions":[
              {"type":"potential_duplicate","target_bead":"a-1","related_bead":"a-2",
               "summary":"Dup","reason":"same title","confidence":0.9,"action_command":" br dep add a-1 a-2 "},
              {"type":"brand_new","target_bead":"a-3","summary":"New","confidence":0.5,"action_command":"  "}
            ]}}
            """
        let report = try JSONDecoder().decode(HygieneReport.self, from: Data(json.utf8))
        #expect(report.suggestions.count == 2)
        #expect(report.suggestions[0].actionCommand == "br dep add a-1 a-2")
        #expect(report.suggestions[0].typeDisplayName == "Possible duplicate")
        #expect(report.suggestions[1].actionCommand == nil)
        #expect(report.suggestions[1].typeDisplayName == "Brand New")
        #expect(report.types == ["potential_duplicate", "brand_new"])
        let empty = try JSONDecoder().decode(HygieneReport.self, from: Data("{}".utf8))
        #expect(empty.suggestions.isEmpty)
    }

    @Test("The tab draws the engine's findings")
    func tabDrawsFindings() async throws {
        let store = await Fixture.loadedStore()
        await store.loadHygiene()
        #expect(store.hygiene?.suggestions.isEmpty == false)
        let size = CGSize(width: 820, height: 400)
        let result = try Snapshot.render(
            AlertsView(tab: .hygiene).environmentObject(store), name: "alerts-hygiene", size: size)
        // The list, below the header; the header alone would clear a
        // whole-image threshold.
        let list = CGRect(x: 0, y: 60, width: size.width, height: size.height - 60)
        #expect(result.inkCoverage(in: list) > 0.004, "hygiene list drew nothing: \(result.inkCoverage(in: list))")
        await store.close()
    }
}

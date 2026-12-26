import AppKit
import SwiftUI
import Testing
import VBXAppCore
import VBXCore

@testable import VBXUI

@MainActor
@Suite("Inspector starts at the top (vbx-v5n5)")
struct InspectorTopAlignmentTests {
    /// The header (id and status chip) draws in the top band of a pane taller
    /// than the content, and nothing is centred away from it. Scoped to the
    /// band: the whole-image figure would pass for a header drawn anywhere.
    @Test("The header's ink sits in the top band for the selected bead")
    func headerInTopBand() async throws {
        let store = await Fixture.loadedStore()
        store.select(id: store.visibleIssues[0].id)

        let size = CGSize(width: 340, height: 1400)
        let result = try Snapshot.render(
            InspectorView().environmentObject(store),
            name: "inspector-top-aligned", size: size)
        #expect(result.inkCoverage(in: CGRect(x: 0, y: 0, width: 340, height: 70)) > 0.01)
        await store.close()
    }

    /// Selecting another bead after the first still draws its header at the
    /// top, not at the previous bead's offset.
    @Test("A second selection also opens at the top")
    func secondSelectionAtTop() async throws {
        let store = await Fixture.loadedStore()
        store.select(id: store.visibleIssues[0].id)
        store.select(id: store.visibleIssues[1].id)

        let result = try Snapshot.render(
            InspectorView().environmentObject(store),
            name: "inspector-top-aligned-second", size: CGSize(width: 340, height: 900))
        #expect(result.inkCoverage(in: CGRect(x: 0, y: 0, width: 340, height: 70)) > 0.01)
        await store.close()
    }
}

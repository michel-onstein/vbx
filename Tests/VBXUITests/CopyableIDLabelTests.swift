import SwiftUI
import Testing

@testable import VBXUI

@MainActor
@Suite("Inspector copy-ID button")
struct CopyableIDLabelTests {
    @Test("The button is drawn without hovering")
    func iconVisibleWithoutHover() async throws {
        let store = await Fixture.loadedStore()
        let view = HStack {
            CopyableIDLabel(id: "vbx-a", store: store)
            Spacer()
        }
        .padding(.leading, 4)
        let result = try Snapshot.render(view, name: "copyable-id-label", size: CGSize(width: 120, height: 24))

        // "vbx-a" at caption size is ~35pt wide; the icon sits right of it.
        #expect(result.inkCoverage(in: CGRect(x: 0, y: 0, width: 40, height: 24)) > 0.01, "id not drawn")
        #expect(
            result.inkCoverage(in: CGRect(x: 44, y: 0, width: 30, height: 24)) > 0.01,
            "copy icon not drawn without hover")
        await store.close()
    }

    @Test("The confirmation swaps the symbol to a checkmark")
    func confirmationSymbol() {
        #expect(CopyableIDLabel.symbol(copied: false) == "doc.on.doc")
        #expect(CopyableIDLabel.symbol(copied: true) == "checkmark")
    }
}

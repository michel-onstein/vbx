import AppKit
import SwiftUI
import Testing
import VBXAppCore
import VBXCore

@testable import VBXUI

/// `updateNSView` runs on every state change in the enclosing view, and a
/// column drag fires a resize notification per pixel. None of that may cost a
/// menu rebuild, a layout write or a reload each time (vbx-amp5).
@MainActor
@Suite("BeadTable update churn")
struct UpdateChurnTests {

    private final class Box { var layout = BeadTableLayout(); var writes = 0 }

    private func makeTable(_ box: Box) -> BeadTable {
        BeadTable(
            rows: [], specs: IssueListView.specs,
            selection: .constant([]), sort: .constant(.default),
            layout: Binding(
                get: { box.layout }, set: { box.layout = $0; box.writes += 1 }),
            canSort: { _ in true },
            content: { _, _ in AnyView(EmptyView()) },
            editableText: { _, row in row.issue.title },
            commitText: { _, _, _ in false },
            valueMenu: { _, _ in nil },
            rowMenu: { _ in nil },
            editRefusal: { _ in nil },
            uncommittedReason: { _ in nil })
    }

    private func host(_ box: Box) -> (BeadTable.Coordinator, NSTableView) {
        let table = makeTable(box)
        let coordinator = BeadTable.Coordinator(table)
        let view = NSTableView()
        coordinator.table = view
        coordinator.rebuildColumns()
        return (coordinator, view)
    }

    @Test("The header menu is rebuilt only when the layout changes")
    func menuRebuiltOnLayoutChange() {
        let box = Box()
        let (coordinator, _) = host(box)
        let built = coordinator.headerMenuBuilds
        var layout = box.layout
        layout.sanitize(against: IssueListView.specs)
        for _ in 0..<5 { coordinator.applyVisibility(layout: layout) }
        #expect(coordinator.headerMenuBuilds == built, "an unchanged layout rebuilt the menu")

        layout.hidden.insert(SortColumn.pageRank.rawValue)
        coordinator.applyVisibility(layout: layout)
        #expect(coordinator.headerMenuBuilds == built + 1)
    }

    @Test("A drag writes the layout once, when it ends")
    func widthsCommitAtEndOfDrag() throws {
        let box = Box()
        let (coordinator, view) = host(box)
        let column = try #require(view.tableColumns.first)
        coordinator.isDragging = { true }
        for width in stride(from: 100.0, through: 300.0, by: 1) {
            column.width = CGFloat(width)
            coordinator.tableViewColumnDidResize(
                Notification(
                    name: NSTableView.columnDidResizeNotification, object: view,
                    userInfo: ["NSTableColumn": column]))
        }
        #expect(box.writes == 0, "widths were written during the drag")

        coordinator.isDragging = { false }
        coordinator.commitPendingWidths()
        #expect(box.writes == 1)
        #expect(box.layout.widths[column.identifier.rawValue] == Double(column.width))
    }

    @Test("The fingerprint is a single stable hash")
    func fingerprintIsOneHash() {
        let (coordinator, _) = host(Box())
        #expect(coordinator.fingerprint(of: []) == coordinator.fingerprint(of: []))
    }
}

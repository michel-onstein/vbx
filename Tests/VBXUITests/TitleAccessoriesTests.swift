import AppKit
import SwiftUI
import Testing
import VBXAppCore
import VBXCore

@testable import VBXUI

/// The Title column's badges, drawn in a real `BeadTable`.
///
/// The column is an editable `NSTextField`, which `viewFor` returns before the
/// hosted path, so the badges the list once drew from a hosted `titleCell`
/// never appeared (vbx-l1j). The badge views were tested standalone, which is
/// why nothing failed. These render the table.
@MainActor
@Suite("Title column accessories")
struct TitleAccessoriesTests {

    private static let marker = Color(red: 1, green: 0, blue: 0)
    private static let titleID = SortColumn.title.rawValue

    private func makeTable(
        rows: [IssueRow], accessories: @escaping (BeadColumnSpec, IssueRow) -> CellAccessories
    ) -> BeadTable {
        BeadTable(
            rows: rows, specs: IssueListView.specs,
            selection: .constant([]), sort: .constant(.default),
            layout: .constant(BeadTableLayout()),
            canSort: { _ in true },
            content: { _, _ in AnyView(EmptyView()) },
            editableText: { _, row in row.issue.title },
            commitText: { _, _, _ in false },
            valueMenu: { _, _ in nil },
            rowMenu: { _ in nil },
            editRefusal: { _ in nil },
            uncommittedReason: { _ in nil },
            accessories: accessories)
    }

    private func tables(in view: NSView) -> [NSTableView] {
        var found: [NSTableView] = []
        if let table = view as? NSTableView { found.append(table) }
        for sub in view.subviews { found += tables(in: sub) }
        return found
    }

    @Test("A badge in the Title column is drawn by the real table, and fingerprinted")
    func badgeIsDrawnInTheTable() async throws {
        let store = await Fixture.loadedStore()
        let beads = Array(store.visibleIssues.prefix(2))
        try #require(beads.count == 2)
        let rows = beads.map { IssueRow(issue: $0, metrics: store.metrics) }
        let badged = beads[0].id

        func accessories(_ spec: BeadColumnSpec, _ row: IssueRow) -> CellAccessories {
            guard spec.id == Self.titleID, row.id == badged else { return .none }
            return CellAccessories(
                leading: AnyView(Self.marker.frame(width: 24, height: 12)),
                trailing: AnyView(Self.marker.frame(width: 24, height: 12)),
                key: "badge")
        }

        let size = CGSize(width: 1400, height: 300)
        let host = NSHostingView(
            rootView: AnyView(
                makeTable(rows: rows, accessories: accessories)
                    .frame(width: size.width, height: size.height)))
        host.frame = CGRect(origin: .zero, size: size)
        let window = NSWindow(
            contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.5))

        let table = try #require(tables(in: host).first, "the table did not render")
        let column = try #require(
            table.tableColumns.firstIndex { $0.identifier.rawValue == Self.titleID })
        let image = try ViewCapture.image(of: host)

        func rect(row: Int, trailing: Bool) -> CGRect {
            let cell = table.frameOfCell(atColumn: column, row: row)
            let x = trailing ? cell.maxX - 4 - 24 : cell.minX + 4
            return host.convert(
                CGRect(x: x, y: cell.minY, width: 24, height: cell.height), from: table)
        }
        let marked = rows.firstIndex { $0.id == badged }!
        let plain = 1 - marked

        // The trailing end, where the plain row's short title never reaches.
        // The 24x12 marker fills half of this 24x24 region. "> 0" is not
        // enough: at 2x the row separator alone is one pixel row in 48
        // (0.02), which let a badge parked right after the title pass locally
        // and fail on CI's 1x capture (vbx-bfk).
        #expect(
            image.inkCoverage(in: rect(row: marked, trailing: true)) > 0.25,
            "the trailing accessory was not drawn at the cell's trailing end")
        #expect(
            image.inkCoverage(in: rect(row: plain, trailing: true)) == 0,
            "an unbadged row draws something at the trailing end")
        // The leading end: a solid block, against the plain row's title glyphs.
        #expect(
            image.inkCoverage(in: rect(row: marked, trailing: false))
                > image.inkCoverage(in: rect(row: plain, trailing: false)),
            "the leading accessory was not drawn")

        // The fingerprint follows what the accessories depend on.
        let coordinator = BeadTable.Coordinator(
            makeTable(rows: rows, accessories: accessories))
        let withBadge = coordinator.fingerprint(of: rows)
        let without = BeadTable.Coordinator(makeTable(rows: rows, accessories: { _, _ in CellAccessories.none }))
            .fingerprint(of: rows)
        #expect(withBadge != without, "a badge that appears does not reload the row")
    }
}

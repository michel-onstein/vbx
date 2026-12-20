import AppKit
import SwiftUI
import Testing
import VBXAppCore
import VBXCore

@testable import VBXUI

private typealias Bead = VBXCore.Issue

/// The toolbar search marks its matches wherever a bead's text is drawn
/// (vbx-ybyh). Each surface is rendered with the search and again with it
/// cleared, and the highlight's own colour is counted in the matched region —
/// ink alone would count the text that is there either way.
@MainActor
@Suite("Search highlighting", .serialized)
struct SearchHighlightTests {
    /// Enough of the region in the highlight's yellow to be a mark, not noise.
    private static let marked = 0.01

    @Test("The list marks matches in the ID and title cells, and clearing clears them")
    func list() async throws {
        let store = await Fixture.loadedStore()
        defer { Task { await store.close() } }
        let size = CGSize(width: 1000, height: 520)
        // Below the header; the ID and title columns. See `IssueListView.specs`:
        // a 10pt gutter, then the ID; the P and type columns, then the title.
        // The first two rows, which the search ranks first; short of the
        // actionable bolt, which is yellow too.
        let idColumn = CGRect(x: 28, y: 30, width: 105, height: 46)
        let titleColumn = CGRect(x: 225, y: 30, width: 320, height: 46)

        store.query.searchText = "graph"
        #expect(!store.visibleIssues.isEmpty)
        let titles = try Snapshot.render(
            IssueListView().environmentObject(store), name: "search-list-title", size: size)
        #expect(titles.highlightCoverage(in: titleColumn) > Self.marked, "no mark in the title column")

        store.query.searchText = "vbx-1"
        let ids = try Snapshot.render(
            IssueListView().environmentObject(store), name: "search-list-id", size: size)
        #expect(ids.highlightCoverage(in: idColumn) > Self.marked, "no mark in the ID column")

        store.query.searchText = ""
        let cleared = try Snapshot.render(
            IssueListView().environmentObject(store), name: "search-list-cleared", size: size)
        #expect(cleared.highlightCoverage(in: idColumn) < 0.001)
        #expect(cleared.highlightCoverage(in: titleColumn) < 0.001)
    }

    @Test("The inspector marks matches in the title")
    func inspector() async throws {
        let store = await Fixture.loadedStore()
        defer { Task { await store.close() } }
        store.select(id: "vbx-3")  // "Swift facade over the C ABI"
        let size = CGSize(width: 340, height: 640)
        // The title's line, below the ID and status chip.
        let header = CGRect(x: 10, y: 32, width: 230, height: 30)

        store.query.searchText = "facade"
        let searched = try Snapshot.render(
            InspectorView().environmentObject(store), name: "search-inspector", size: size)
        #expect(searched.highlightCoverage(in: header) > Self.marked, "no mark in the title")

        store.query.searchText = ""
        let cleared = try Snapshot.render(
            InspectorView().environmentObject(store), name: "search-inspector-cleared", size: size)
        #expect(cleared.highlightCoverage(in: header) < 0.001)
    }

    @Test("A board card marks matches in its ID and title")
    func boardCard() async throws {
        let store = await Fixture.loadedStore()
        defer { Task { await store.close() } }
        let bead = try #require(store.issuesByID["vbx-5"])  // "Kanban board"
        let size = CGSize(width: 260, height: 110)
        let card = { BoardCard(issue: bead).environmentObject(store).padding(8) }
        // The ID and title lines, short of the priority at the trailing edge.
        let whole = CGRect(x: 10, y: 10, width: 140, height: 40)

        store.query.searchText = "kanban"
        let title = try Snapshot.render(card(), name: "search-board-title", size: size)
        #expect(title.highlightCoverage(in: whole) > Self.marked, "no mark in the title")

        store.query.searchText = "vbx-5"
        let id = try Snapshot.render(card(), name: "search-board-id", size: size)
        #expect(id.highlightCoverage(in: whole) > Self.marked, "no mark in the ID")

        store.query.searchText = ""
        let cleared = try Snapshot.render(card(), name: "search-board-cleared", size: size)
        #expect(cleared.highlightCoverage(in: whole) < 0.001)
    }

    @Test("The graph marks matches behind a node's label")
    func graph() async throws {
        let store = await Fixture.loadedStore()
        defer { Task { await store.close() } }
        let layout = GraphLayoutEngine.layout(
            nodes: store.visibleIssues.map(\.id), edges: store.edges)
        let node = try #require(layout.nodes.first { $0.id == "vbx-3" })
        func canvas(_ query: String) -> GraphCanvas {
            GraphCanvas(
                layout: layout, issuesByID: store.issuesByID, actionable: [],
                pageRank: nil, searchText: query)
        }
        let size = CGSize(width: layout.size.width, height: layout.size.height)
        // The label sits below the uniform 16pt node.
        let label = CGRect(x: node.position.x - 30, y: node.position.y + 18, width: 60, height: 16)

        let searched = try Snapshot.render(canvas("vbx-3"), name: "search-graph", size: size)
        #expect(searched.highlightCoverage(in: label) > Self.marked, "no mark behind the label")

        let cleared = try Snapshot.render(canvas(""), name: "search-graph-cleared", size: size)
        #expect(cleared.highlightCoverage(in: label) < 0.001)
    }

    @Test("The search is in the row fingerprint, so typing reloads the table")
    func fingerprint() async throws {
        let store = await Fixture.loadedStore()
        defer { Task { await store.close() } }
        let rows = store.visibleIssues.map { IssueRow(issue: $0, metrics: .empty, commitCount: nil) }
        func print(_ query: String) -> Int {
            let table = BeadTable(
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
                highlightQuery: query)
            return BeadTable.Coordinator(table).fingerprint(of: rows)
        }
        #expect(print("graph") != print(""))
        #expect(print("graph") != print("grap"))
        #expect(
            DrawnContext(filteredLabels: [], hasGitRepository: true, pageRankStatus: nil, searchText: "x")
                != DrawnContext(filteredLabels: [], hasGitRepository: true, pageRankStatus: nil))
    }
}

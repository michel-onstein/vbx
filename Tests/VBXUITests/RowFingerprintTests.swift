import Foundation
import SwiftUI
import Testing
import VBXAppCore
import VBXCore

@testable import VBXUI

private typealias Bead = VBXCore.Issue

/// One case per input a cell draws, because the fingerprint is what decides
/// whether the table reloads and a drawn input outside it goes stale on screen
/// until the row scrolls away and back (vbx-x7e).
@MainActor
@Suite("BeadTable row fingerprint")
struct RowFingerprintTests {
    private func fingerprint(
        _ rows: [IssueRow], refusal: String? = nil, context: AnyHashable = AnyHashable(0)
    ) -> [BeadTable.RowFingerprint] {
        let table = BeadTable(
            rows: rows, specs: IssueListView.specs,
            selection: .constant([]), sort: .constant(.default),
            layout: .constant(BeadTableLayout()),
            canSort: { _ in true },
            content: { _, _ in AnyView(EmptyView()) },
            editableText: { _, row in row.issue.title },
            commitText: { _, _, _ in },
            valueMenu: { _, _ in nil },
            rowMenu: { _ in nil },
            editRefusal: { _ in refusal },
            uncommittedReason: { _ in nil },
            drawnContext: context)
        return BeadTable.Coordinator(table).fingerprint(of: rows)
    }

    private func base() async throws -> (Bead, GraphMetrics) {
        let store = await Fixture.loadedStore()
        defer { Task { await store.close() } }
        let bead = try #require(store.visibleIssues.first)
        return (bead, .empty)
    }

    private func row(
        _ bead: Bead, _ metrics: GraphMetrics = .empty, commits: Int? = nil
    ) -> IssueRow {
        IssueRow(issue: bead, metrics: metrics, commitCount: commits)
    }

    @Test("An unchanged row has an unchanged fingerprint")
    func stable() async throws {
        let (bead, metrics) = try await base()
        #expect(fingerprint([row(bead, metrics)]) == fingerprint([row(bead, metrics)]))
    }

    @Test("Labels, type and dates are in the fingerprint")
    func recordFields() async throws {
        let (bead, metrics) = try await base()
        let before = fingerprint([row(bead, metrics)])

        var labelled = bead
        labelled.labels.append("x7e-added")
        #expect(fingerprint([row(labelled, metrics)]) != before, "a new label")

        var retyped = bead
        retyped.type = bead.type == .bug ? .task : .bug
        #expect(fingerprint([row(retyped, metrics)]) != before, "a new type")

        var created = bead
        created.createdAt = Date(timeIntervalSince1970: 1)
        #expect(fingerprint([row(created, metrics)]) != before, "createdAt")

        var updated = bead
        updated.updatedAt = Date(timeIntervalSince1970: 2)
        #expect(fingerprint([row(updated, metrics)]) != before, "updatedAt")
    }

    @Test("Blocks and blocked-by counts are in the fingerprint")
    func dependencyCounts() async throws {
        let (bead, _) = try await base()
        var blocking = GraphMetrics.empty
        blocking.inDegree[bead.id] = 3
        var waiting = GraphMetrics.empty
        waiting.outDegree[bead.id] = 2
        let none = fingerprint([row(bead)])
        #expect(fingerprint([row(bead, blocking)]) != none, "blocks")
        #expect(fingerprint([row(bead, waiting)]) != none, "blocked by")
    }

    @Test("PageRank arriving after Phase 2 is in the fingerprint")
    func pageRank() async throws {
        let (bead, _) = try await base()
        var ranked = GraphMetrics.empty
        ranked.pageRank = [bead.id: 0.5]
        #expect(fingerprint([row(bead, ranked)]) != fingerprint([row(bead)]))
    }

    @Test("The PageRank status is in the fingerprint")
    func pageRankStatus() {
        let ready = DrawnContext(
            filteredLabels: [], hasGitRepository: true,
            pageRankStatus: MetricStatusEntry(state: .computed))
        let skipped = DrawnContext(
            filteredLabels: [], hasGitRepository: true,
            pageRankStatus: MetricStatusEntry(state: .skipped, reason: "too large"))
        #expect(ready != skipped)
    }

    @Test("The commit count and the git repository are in the fingerprint")
    func commits() async throws {
        let (bead, metrics) = try await base()
        let unread = fingerprint([row(bead, metrics)])
        #expect(fingerprint([row(bead, metrics, commits: 4)]) != unread, "the history walk landing")

        func context(git: Bool) -> AnyHashable {
            AnyHashable(
                DrawnContext(filteredLabels: [], hasGitRepository: git, pageRankStatus: nil))
        }
        #expect(
            fingerprint([row(bead, metrics)], context: context(git: true))
                != fingerprint([row(bead, metrics)], context: context(git: false)),
            "hasGitRepository")
    }

    @Test("The sidebar's label filter is in the fingerprint")
    func filteredLabels() async throws {
        let (bead, metrics) = try await base()
        func context(_ labels: Set<String>) -> AnyHashable {
            AnyHashable(
                DrawnContext(
                    filteredLabels: labels, hasGitRepository: true, pageRankStatus: nil))
        }
        #expect(
            fingerprint([row(bead, metrics)], context: context([]))
                != fingerprint([row(bead, metrics)], context: context(["backend"])))
    }

    @Test("The edit refusal behind the tooltip is in the fingerprint")
    func editRefusal() async throws {
        let (bead, metrics) = try await base()
        #expect(
            fingerprint([row(bead, metrics)])
                != fingerprint([row(bead, metrics)], refusal: "closed beads are read-only"))
    }
}

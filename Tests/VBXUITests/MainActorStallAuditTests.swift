import AppKit
import Foundation
import SwiftUI
import Testing
import VBXAppCore
import VBXCore

@testable import VBXUI

/// The longest the main actor went without servicing its queue while an
/// action ran (vbx-m39s.2).
///
/// A timer on the main queue fires every few milliseconds; the widest gap
/// between two firings is the longest stretch the main thread was busy with
/// something else — the length of the beachball a user would have seen. An
/// action that awaits the engine suspends, and the timer fires through it; one
/// that computes on the main actor holds it, and the gap grows with the work.
@MainActor
final class MainActorStallProbe {
    private var timer: DispatchSourceTimer?
    private var last = CFAbsoluteTimeGetCurrent()
    private(set) var longest: TimeInterval = 0

    func start() {
        longest = 0
        last = CFAbsoluteTimeGetCurrent()
        let timer = DispatchSource.makeTimerSource(queue: .main)
        timer.schedule(deadline: .now(), repeating: .milliseconds(5))
        timer.setEventHandler { [weak self] in
            MainActor.assumeIsolated {
                guard let self else { return }
                let now = CFAbsoluteTimeGetCurrent()
                self.longest = max(self.longest, now - self.last)
                self.last = now
            }
        }
        timer.resume()
        self.timer = timer
    }

    /// Stops the probe and returns the longest stall, counting the stretch
    /// since the last firing — an action that ends in a long synchronous step
    /// would otherwise never be charged for it.
    func stop() -> TimeInterval {
        timer?.cancel()
        timer = nil
        return max(longest, CFAbsoluteTimeGetCurrent() - last)
    }

    /// Runs `action` under the probe: its wall time, and its longest stall.
    static func measure(
        _ action: @MainActor () async -> Void
    ) async -> (total: TimeInterval, stall: TimeInterval) {
        let probe = MainActorStallProbe()
        // Let the timer fire once, so the first gap is not the test's own setup.
        probe.start()
        try? await Task.sleep(for: .milliseconds(20))
        let start = CFAbsoluteTimeGetCurrent()
        await action()
        let total = CFAbsoluteTimeGetCurrent() - start
        return (total, probe.stop())
    }
}

/// A workspace large enough to show what scales: `count` beads over a pool of
/// labels, each bead blocked by up to two earlier ones and parented under an
/// epic, written as the JSONL the engine reads.
enum LargeWorkspace {
    static func make(beads count: Int, labels labelCount: Int = 60) throws -> URL {
        let directory = URL(fileURLWithPath: NSTemporaryDirectory())
            .appendingPathComponent("vbx-large-\(UUID().uuidString)")
        let beads = directory.appendingPathComponent(".beads")
        try FileManager.default.createDirectory(at: beads, withIntermediateDirectories: true)

        let statuses = ["open", "open", "open", "in_progress", "blocked", "closed", "closed"]
        let types = ["task", "task", "feature", "bug", "chore"]
        var lines: [String] = []
        lines.reserveCapacity(count)
        for index in 0..<count {
            let id = "lg-\(index)"
            let day = 1 + index % 28
            let created = String(format: "2026-0%d-%02dT09:00:00Z", 1 + index % 9, day)
            var record: [String: Any] = [
                "id": id,
                "title": "Large bead \(index): \(["engine", "list", "graph", "export"][index % 4]) work",
                "description": "Generated for the main-actor audit. Bead \(index) of \(count).",
                "status": statuses[index % statuses.count],
                "issue_type": index % 50 == 0 ? "epic" : types[index % types.count],
                "priority": index % 5,
                "created_at": created,
                "updated_at": created,
                "labels": [
                    "label-\(index % labelCount)", "label-\((index * 7 + 3) % labelCount)",
                ],
                "assignee": "agent-\(index % 12)",
            ]
            if statuses[index % statuses.count] == "closed" { record["closed_at"] = created }
            var dependencies: [[String: Any]] = []
            func depend(on other: Int, _ type: String) {
                guard other >= 0, other != index else { return }
                dependencies.append([
                    "issue_id": id, "depends_on_id": "lg-\(other)", "type": type,
                    "created_at": created,
                ])
            }
            if index > 0 { depend(on: (index * 31 + 7) % index, "blocks") }
            if index > 10, index % 3 == 0 { depend(on: index - 1 - (index % 10), "blocks") }
            if index % 50 != 0 { depend(on: (index / 50) * 50, "parent-child") }
            if !dependencies.isEmpty { record["dependencies"] = dependencies }
            let data = try JSONSerialization.data(withJSONObject: record, options: [.sortedKeys])
            lines.append(String(decoding: data, as: UTF8.self))
        }
        try (lines.joined(separator: "\n") + "\n").write(
            to: beads.appendingPathComponent("issues.jsonl"), atomically: true, encoding: .utf8)
        // Committed, so the dirty state and the history walk have a HEAD.
        for arguments in [["init", "-q"], ["add", "-A"], ["commit", "-qm", "Closes lg-5: large"]] {
            let process = Process()
            process.executableURL = URL(fileURLWithPath: "/usr/bin/env")
            process.arguments = ["git"] + arguments
            process.currentDirectoryURL = directory
            process.environment = [
                "GIT_AUTHOR_NAME": "Fixture", "GIT_AUTHOR_EMAIL": "fixture@example.invalid",
                "GIT_COMMITTER_NAME": "Fixture", "GIT_COMMITTER_EMAIL": "fixture@example.invalid",
                "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null",
            ].merging(ProcessInfo.processInfo.environment) { mine, _ in mine }
            process.standardOutput = Pipe()
            process.standardError = Pipe()
            try process.run()
            process.waitUntilExit()
        }
        return directory
    }
}

/// The audit of vbx-m39s.2: what each action costs the main actor on a large
/// workspace.
///
/// The guarded tests hold the fixes this bead made; ``audit()`` prints the
/// whole table when `VBX_STALL_AUDIT` is set, and is skipped otherwise so the
/// suite does not pay for every surface on every run.
@MainActor
@Suite("Main-actor stalls on a large workspace", .serialized)
struct MainActorStallAuditTests {

    static func render(_ view: some View, size: CGSize = CGSize(width: 1100, height: 800)) {
        let host = NSHostingView(rootView: AnyView(view))
        host.frame = CGRect(origin: .zero, size: size)
        let window = NSWindow(
            contentRect: host.frame, styleMask: [.titled], backing: .buffered, defer: false)
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        window.displayIfNeeded()
        window.contentView = nil
    }

    static func openLarge(beads: Int) async throws -> (ProjectStore, URL) {
        let directory = try LargeWorkspace.make(beads: beads)
        let store = ProjectStore()
        store.loadsHistoryEagerly = false
        await store.open(path: directory.path)
        return (store, directory)
    }

    @Test(
        "Audit: every action's main-actor stall on a large workspace",
        .enabled(if: ProcessInfo.processInfo.environment["VBX_STALL_AUDIT"] != nil))
    func audit() async throws {
        let count = Int(ProcessInfo.processInfo.environment["VBX_STALL_AUDIT"] ?? "") ?? 3000
        // Each row is written as it is measured, so an action that never
        // finishes still leaves the rows before it.
        let output = NSTemporaryDirectory() + "vbx-stall-audit.md"
        var table = "| Action (\(count) beads) | Total | Longest main-actor stall |\n|---|---|---|\n"
        try table.write(toFile: output, atomically: true, encoding: .utf8)
        func record(_ name: String, _ result: (total: TimeInterval, stall: TimeInterval)) {
            let row = String(format: "| %@ | %.2f s | %.3f s |\n", name, result.total, result.stall)
            print(row, terminator: "")
            table += row
            try? table.write(toFile: output, atomically: true, encoding: .utf8)
        }

        let directory = try LargeWorkspace.make(beads: count)
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = ProjectStore()
        store.loadsHistoryEagerly = false

        record("Open workspace (incl. Phase 2)", await MainActorStallProbe.measure {
            await store.open(path: directory.path)
        })
        record("Reload (forced)", await MainActorStallProbe.measure {
            _ = await store.reload(force: true)
        })
        record("Dirty state", await MainActorStallProbe.measure {
            await store.refreshDirtyState()
        })
        record("Alerts", await MainActorStallProbe.measure { await store.refreshAlerts() })
        record("Search 'graph' (list filter)", await MainActorStallProbe.measure {
            store.query.searchText = "graph"
            _ = store.visibleIssues
        })
        record("Clear search", await MainActorStallProbe.measure {
            store.query.searchText = ""
            _ = store.visibleIssues
        })
        record("History walk", await MainActorStallProbe.measure {
            await store.loadHistory(refresh: true)
        })
        let ids = store.visibleIssues.map(\.id)
        let edges = store.edges
        record("Graph layout (detached)", await MainActorStallProbe.measure {
            _ = await Task.detached { GraphLayoutEngine.layout(nodes: ids, edges: edges) }.value
        })

        let surfaces: [(String, AnyView)] = [
            ("Surface: List", AnyView(IssueListView())),
            ("Surface: Board", AnyView(BoardView())),
            ("Surface: Graph", AnyView(GraphView())),
            ("Surface: Tree", AnyView(TreeView())),
            ("Surface: Insights", AnyView(InsightsView())),
            ("Surface: Plan", AnyView(PlanView())),
            ("Surface: Labels", AnyView(LabelsView())),
            ("Surface: Flow", AnyView(FlowMatrixView())),
            ("Surface: Attention", AnyView(AttentionView())),
            ("Surface: History", AnyView(HistoryView())),
            ("Surface: Alerts", AnyView(AlertsView())),
            ("Surface: Sprint", AnyView(SprintView())),
            ("Sidebar", AnyView(SidebarView())),
            ("Inspector", AnyView(InspectorView())),
        ]
        store.selection = ["lg-1"]
        for (name, view) in surfaces {
            record(name, await MainActorStallProbe.measure {
                Self.render(view.environmentObject(store))
            })
        }

        // Last: on a large workspace the engine's report intel can run for
        // minutes (off the main actor, but long).
        record("Render report (export)", await MainActorStallProbe.measure {
            _ = await store.renderReport(ReportRequest())
        })
        await store.close()
    }
}

extension MainActorStallAuditTests {
    /// The two surfaces the audit found holding the main actor longest. Alerts
    /// laid every row out eagerly — 5 s at 3,000 beads, now 0.06 s; List is
    /// an `NSTableView` and takes about 0.4 s, which this keeps from growing.
    @Test("Selecting List or Alerts on a large workspace does not hold the main actor")
    func largeSurfaces() async throws {
        let (store, directory) = try await Self.openLarge(beads: 3000)
        defer { try? FileManager.default.removeItem(at: directory) }
        store.selection = ["lg-1"]

        let list = await MainActorStallProbe.measure {
            Self.render(IssueListView().environmentObject(store))
        }
        #expect(list.stall < 1.5, "the List surface held the main actor for \(list.stall)s")

        #expect(!store.alerts.alerts.isEmpty, "the large workspace raised no alerts to draw")
        let alerts = await MainActorStallProbe.measure {
            Self.render(AlertsView().environmentObject(store))
        }
        #expect(alerts.stall < 1.0, "the Alerts surface held the main actor for \(alerts.stall)s")
        await store.close()
    }

    @Test("The probe charges a synchronous stretch on the main actor, and not an await")
    func probeMeasuresStalls() async {
        let busy = await MainActorStallProbe.measure {
            let end = CFAbsoluteTimeGetCurrent() + 0.2
            while CFAbsoluteTimeGetCurrent() < end {}
        }
        #expect(busy.stall >= 0.19)
        let waiting = await MainActorStallProbe.measure {
            try? await Task.sleep(for: .milliseconds(200))
        }
        #expect(waiting.total >= 0.19)
        #expect(waiting.stall < 0.1, "an await was charged as a stall: \(waiting.stall)s")
    }
}

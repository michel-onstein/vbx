import VBXCore
import Foundation
import Testing

@testable import VBXEngine

/// These tests exercise the real Go engine through the C ABI, so they also
/// serve as the bridge's integration check: memory ownership, envelope
/// decoding, error propagation and cancellation-free lifecycle.
private var fixturePath: String {
    // Tests/VBXEngineTests/EngineTests.swift -> package root -> Fixtures/demo
    URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("Fixtures/demo")
        .path
}

@Test("Opening a fixture reports its resolved source and hash")
func openReportsInfo() async throws {
    let engine = BeadsEngine()
    let info = try await engine.open(path: fixturePath)
    defer { Task { await engine.close() } }

    #expect(info.issueCount == 18)
    #expect(info.kind == .jsonl)
    #expect(info.source.hasSuffix("issues.jsonl"))
    #expect(!info.dataHash.isEmpty)
    #expect(info.displayName == "demo")
}

@Test("Dropped records cross the bridge as load stats, and a clean load has none")
func loadStatsCrossTheBridge() async throws {
    let dropped = URL(fileURLWithPath: fixturePath)
        .deletingLastPathComponent()
        .appendingPathComponent("dropped")
        .path
    let engine = BeadsEngine()
    let info = try await engine.open(path: dropped, skipPhase2: true)
    // bv 0.25.2's load_stats over Fixtures/dropped: four kept, the malformed
    // line and the invalid record dropped (vbx-dv5).
    let stats = try #require(info.loadStats)
    #expect(stats.valid == 4)
    #expect(stats.errors == 2)
    #expect(stats.skipped == 0)
    #expect(stats.warnings.count == 2)
    #expect(info.issueCount == 4)
    await engine.close()

    let clean = BeadsEngine()
    let demo = try await clean.open(path: fixturePath, skipPhase2: true)
    #expect(demo.loadStats == nil)
    await clean.close()
}

// vbx-6su: triage, plan, alerts and metrics gained bv's robot envelope at the
// payload's top level. The app decodes the same four payloads, so the envelope
// keys have to sit beside the fields it reads rather than wrap them.
@Test("Triage, plan, alerts and metrics carry the envelope and still decode for the app")
func envelopedPayloadsStillDecode() async throws {
    let dropped = URL(fileURLWithPath: fixturePath)
        .deletingLastPathComponent()
        .appendingPathComponent("dropped")
        .path
    let engine = BeadsEngine()
    _ = try await engine.open(path: dropped, skipPhase2: true)
    defer { Task { await engine.close() } }

    for method in ["triage", "plan", "alerts", "metrics"] {
        let data = try await engine.rawJSON(method)
        let payload = try #require(try JSONSerialization.jsonObject(with: data) as? [String: Any])
        for key in ["generated_at", "data_hash", "output_format", "source_path", "source_kind",
                    "scope_hash", "load_stats"]
        {
            #expect(payload[key] != nil, "\(method) has no \(key)")
        }
        #expect(payload["triage"] == nil && payload["plan"] == nil, "\(method) nests its payload")
    }

    // The typed decodes the app makes, over the same enveloped payloads.
    let triage = try await engine.triage()
    #expect(!triage.recommendations.isEmpty)
    let plan = try await engine.executionPlan()
    #expect(plan.totalActionable > 0)
    let alerts = try await engine.alerts()
    #expect(alerts.summary.total == alerts.alerts.count)
    let metrics = try await engine.metrics()
    #expect(metrics.nodeCount == 4)
}

@Test("The engine answers the priority hints, decoded from bv's recommendations")
func priorityHintsDecode() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)
    defer { Task { await engine.close() } }

    let hints = try await engine.priorityHints()
    #expect(!hints.recommendations.isEmpty)
    let first = try #require(hints.recommendations.first)
    #expect(!first.id.isEmpty)
    #expect(first.confidence > 0)
}

@Test("A load's stderr crosses the bridge as bv prints it, and a clean load has none")
func loadStderrCrossesTheBridge() async throws {
    let dropped = URL(fileURLWithPath: fixturePath)
        .deletingLastPathComponent()
        .appendingPathComponent("dropped")
        .path
    let engine = BeadsEngine()
    let info = try await engine.open(path: dropped, skipPhase2: true)
    // bv 0.25.2 outside robot mode over Fixtures/dropped: both loader
    // warnings, which vbx-cli prints before a feedback verdict or an export
    // (vbx-1l6).
    #expect(info.loadStderr.count == 2)
    #expect(info.loadStderr.allSatisfy { $0.hasPrefix("Warning: skipping ") })
    #expect(info.loadStderr.first?.contains("line 5") == true)
    #expect(info.loadStderr.last?.contains("line 6") == true)
    await engine.close()

    let clean = BeadsEngine()
    let demo = try await clean.open(path: fixturePath, skipPhase2: true)
    #expect(demo.loadStderr.isEmpty)
    await clean.close()
}

/// A copy of `Fixtures/dropped-workspace` outside any checkout, so discovery
/// from its root reaches no `.beads` — inside this repository it would reach
/// the repository's own.
private func copiedWorkspace() throws -> URL {
    let source = URL(fileURLWithPath: fixturePath)
        .deletingLastPathComponent()
        .appendingPathComponent("dropped-workspace")
    let root = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-discovery-\(UUID().uuidString)")
    try FileManager.default.copyItem(at: source, to: root)
    return root
}

@Test("Discovery prefers a reachable .beads to a workspace; --workspace overrides it")
func workspaceDiscoveryCrossesTheBridge() async throws {
    let root = try copiedWorkspace()
    defer { try? FileManager.default.removeItem(at: root) }
    let config = root.appendingPathComponent(".bv/workspace.yaml").path

    // No .beads reachable: the workspace, found by discovery.
    let engine = BeadsEngine()
    let discovered = try await engine.open(path: root.path, skipPhase2: true)
    #expect(discovered.source.hasSuffix(".bv/workspace.yaml"))
    #expect(discovered.kind == .workspace)
    await engine.close()

    // The root gains a .beads of its own: bv takes it, and so does vbx.
    try FileManager.default.copyItem(
        at: URL(fileURLWithPath: fixturePath).appendingPathComponent(".beads"),
        to: root.appendingPathComponent(".beads"))
    let single = try await engine.open(path: root.path, skipPhase2: true)
    #expect(single.source.hasSuffix("issues.jsonl"))
    #expect(single.issueCount == 18)
    await engine.close()

    // vbx-cli's --workspace reaches the engine and skips discovery.
    let explicit = try await engine.open(path: root.path, skipPhase2: true, workspace: config)
    #expect(explicit.source == config)
    await engine.close()
}

@Test("vbx-cli's feedback flags run after discovery, as bv 0.27 answers them")
func feedbackCommandFollowsDiscovery() async throws {
    // vbx-v1t: bv 0.27 discovers the workspace before it answers
    // --feedback-accept, so a verdict on a member's bead is found and its
    // feedback.json is the one beside the configuration.
    let root = try copiedWorkspace()
    defer { try? FileManager.default.removeItem(at: root) }
    let config = root.appendingPathComponent(".bv/workspace.yaml").path

    let engine = BeadsEngine()
    let opened = try await engine.open(
        path: root.path, skipPhase2: true, workspace: config, feedbackCommand: true)
    #expect(opened.source == config)
    let shown = try await engine.triageFeedback()
    #expect(shown.path.hasSuffix("/.bv/feedback.json"), "\(shown.path)")
    #expect(!FileManager.default.fileExists(atPath: root.appendingPathComponent(".beads").path))
    await engine.close()
}

@Test("A workspace's feedback.json is the one beside its configuration, ")
func workspaceFeedbackIsBesideTheConfiguration() async throws {
    // vbx-15s, redrawn by bv 0.27: a workspace's feedback lives in `.bv`.
    let root = try copiedWorkspace()
    defer { try? FileManager.default.removeItem(at: root) }
    let notes = root.appendingPathComponent("notes")
    try FileManager.default.createDirectory(at: notes, withIntermediateDirectories: false)
    let config = root.appendingPathComponent(".bv/workspace.yaml").path

    let engine = BeadsEngine()
    _ = try await engine.open(path: notes.path, skipPhase2: true, workspace: config)
    let path = try await engine.triageFeedback().path
    #expect(path.hasSuffix("/.bv/feedback.json"), Comment(rawValue: path))
    await engine.close()
}

@Test("Issues cross the bridge with their fields intact")
func issuesDecode() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)
    let issues = try await engine.issues()

    #expect(issues.count == 18)

    let facade = try #require(issues.first { $0.id == "vbx-3" })
    #expect(facade.title == "Swift facade over the C ABI")
    #expect(facade.status == .inProgress)
    #expect(facade.labels.contains("swift"))
    #expect(facade.estimatedMinutes == 480)
    #expect(facade.dependencies.contains { $0.dependsOnID == "vbx-2" })

    // Dates must survive the JSON round-trip, not silently become nil.
    #expect(facade.createdAt != nil)
    #expect(facade.updatedAt != nil)

    await engine.close()
}

@Test("Phase 1 metrics are present immediately after open")
func phase1Immediate() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath, skipPhase2: true)
    let metrics = try await engine.metrics()

    #expect(metrics.nodeCount == 18)
    #expect(metrics.edgeCount > 0)
    #expect(!metrics.topologicalOrder.isEmpty)
    // vbx-3 is depended on by many other beads.
    #expect(metrics.blocks("vbx-3") >= 5)

    await engine.close()
}

@Test("Skipping Phase 2 yields no metric values at all")
func skipPhase2LeavesNoValues() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath, skipPhase2: true)
    let metrics = try await engine.metrics()

    // The whole point: absent, not zero. A zero would read as "not important".
    #expect(metrics.pageRank == nil)
    #expect(metrics.betweenness == nil)

    await engine.close()
}

/// The first recommendation's `actions.unavailable_reason`, read raw.
private func firstUnavailableReason(liveTrackerActions: Bool?) async throws -> String? {
    let engine = BeadsEngine()
    if let liveTrackerActions {
        _ = try await engine.open(
            path: fixturePath, skipPhase2: true, liveTrackerActions: liveTrackerActions)
    } else {
        _ = try await engine.open(path: fixturePath, skipPhase2: true)
    }
    defer { Task { await engine.close() } }
    let data = try await engine.rawJSON("triage")
    let triage = try #require(try JSONSerialization.jsonObject(with: data) as? [String: Any])
    let recommendations = try #require(triage["recommendations"] as? [[String: Any]])
    let actions = try #require(recommendations.first?["actions"] as? [String: Any])
    return actions["unavailable_reason"] as? String
}

@Test("The app's default open never resolves a live tracker; the CLI's does")
func liveTrackerActionsCrossTheBridge() async throws {
    // The default is the app's: the engine binds no tracker and says so.
    let app = try await firstUnavailableReason(liveTrackerActions: nil)
    #expect(app == "live tracker actions are resolved by vbx-cli, not the app")

    // The CLI's setting reaches the engine and runs bv's own resolution, which
    // refuses the demo fixture for want of tracker metadata — before it would
    // ever run `br`. A different reason is the proof the flag crossed the ABI.
    let cli = try await firstUnavailableReason(liveTrackerActions: true)
    #expect(cli == "source has no readable tracker metadata")
}

@Test("cass is vbx-cli's alone: the app's open refuses, the CLI's reaches bv's answer")
func cassCrossesTheBridgeOnlyForTheCLI() async throws {
    // The app's open: the method refuses rather than looking for the program.
    let app = BeadsEngine()
    _ = try await app.open(path: fixturePath, skipPhase2: true)
    defer { Task { await app.close() } }
    await #expect(throws: (any Error).self) {
        _ = try await app.rawJSON("cass", request: ["id": "vbx-3"])
    }

    // The CLI's open answers, whether or not cass is installed here: a status
    // and an (empty or ranked) session list, never a refusal.
    let cli = BeadsEngine()
    _ = try await cli.open(path: fixturePath, skipPhase2: true, cass: true)
    defer { Task { await cli.close() } }
    let data = try await cli.rawJSON("cass", request: ["id": "vbx-3"])
    let payload = try #require(try JSONSerialization.jsonObject(with: data) as? [String: Any])
    #expect(payload["bead_id"] as? String == "vbx-3")
    #expect(payload["cass_status"] is String)
    #expect(payload["sessions"] is [Any])
}

/// Exports the demo, from a copy holding a `.bv/hooks.yaml` whose pre-export
/// hook leaves a marker; returns the engine's refusal, if any, and whether the
/// marker was left. No digest is supplied, so bv v0.27.0 refuses to run a hook.
private func exportWithHook(exportHooks: Bool?) async throws -> (refusal: String?, ran: Bool) {
    let dir = FileManager.default.temporaryDirectory
        .appendingPathComponent("vbx-hooks-\(UUID().uuidString)")
    defer { try? FileManager.default.removeItem(at: dir) }
    try FileManager.default.createDirectory(
        at: dir.appendingPathComponent(".bv"), withIntermediateDirectories: true)
    try FileManager.default.copyItem(
        at: URL(fileURLWithPath: fixturePath).appendingPathComponent(".beads"),
        to: dir.appendingPathComponent(".beads"))
    try """
    hooks:
      pre-export:
        - name: marker
          command: 'touch "$BV_EXPORT_PATH.ran"'
    """.write(to: dir.appendingPathComponent(".bv/hooks.yaml"), atomically: true, encoding: .utf8)

    let engine = BeadsEngine()
    if let exportHooks {
        _ = try await engine.open(path: dir.path, skipPhase2: true, exportHooks: exportHooks)
    } else {
        _ = try await engine.open(path: dir.path, skipPhase2: true)
    }
    defer { Task { await engine.close() } }
    let report = dir.appendingPathComponent("report.md").path
    var refusal: String?
    do {
        _ = try await engine.rawJSON(
            "export_report", request: ["path": report, "hooks_dir": dir.path])
    } catch EngineError.callFailed(_, let message) {
        refusal = message
    }
    return (refusal, FileManager.default.fileExists(atPath: report + ".ran"))
}

@Test("The app's default open never runs an export hook; the CLI's does")
func exportHooksCrossTheBridge() async throws {
    // A hook is a repository-configured subprocess the App Sandbox forbids,
    // so the app's default must not even read the hook file.
    let app = try await exportWithHook(exportHooks: nil)
    #expect(app.refusal == nil)
    #expect(!app.ran)

    // vbx-cli's setting reaches the engine, which reads the hooks and, with no
    // reviewed digest, refuses in bv's words before anything runs.
    let cli = try await exportWithHook(exportHooks: true)
    #expect(cli.refusal?.contains("project hooks are not trusted") == true)
    #expect(!cli.ran)
}

@Test("Phase 2 metrics arrive and rank the deepest blocker highest")
func phase2Metrics() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)
    let metrics = try await engine.waitForPhase2()

    #expect(metrics.phase2Ready)
    let pageRank = try #require(metrics.pageRank)
    #expect(pageRank.count == 18)

    // vbx-3 blocks the most work, so it must carry the highest PageRank.
    let top = pageRank.max { $0.value < $1.value }
    #expect(top?.key == "vbx-3")

    #expect(metrics.status?.pageRank?.state == .computed)

    await engine.close()
}

@Test("Actionable excludes anything with an unresolved blocker")
func actionableSet() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)
    let actionable = try await engine.actionableIDs()
    let issues = try await engine.issues()
    let byID = Dictionary(uniqueKeysWithValues: issues.map { ($0.id, $0) })

    #expect(!actionable.isEmpty)
    for id in actionable {
        let issue = try #require(byID[id])
        // bv gates actionability on "not closed-like", not on "open", so a bead
        // whose *status* reads blocked or deferred is still actionable when
        // nothing actually blocks it. Only closed work is excluded.
        #expect(!issue.status.isClosed)
        #expect(!issue.status.isTombstone)

        // The real invariant: no blocking dependency is still unresolved.
        for dep in issue.blockingDependencies {
            if let blocker = byID[dep.dependsOnID] {
                #expect(blocker.status.isClosed, "\(id) is actionable but blocked by open \(blocker.id)")
            }
        }
    }
    await engine.close()
}

@Test("Unblocks reports what closing a bead would free")
func unblocks() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)

    // Closing vbx-3 should unblock the views that wait on it.
    let freed = try await engine.unblocks("vbx-3")
    #expect(freed.contains("vbx-4"))
    #expect(freed.contains("vbx-5"))

    await engine.close()
}

@Test("The execution plan groups actionable work into tracks")
func executionPlan() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)
    let plan = try await engine.executionPlan()

    #expect(!plan.tracks.isEmpty)
    // Decoding must actually populate items; bv names them track_id/items, and
    // getting those keys wrong yields silently empty tracks.
    #expect(plan.tracks.allSatisfy { !$0.items.isEmpty })
    #expect(plan.totalActionable > 0)

    let planned = Set(plan.tracks.flatMap { $0.items.map(\.id) })
    let actionable = try await engine.actionableIDs()
    #expect(planned == actionable, "every actionable bead belongs to exactly one track")

    // The summary must name a real bead.
    if !plan.highestImpact.isEmpty {
        #expect(planned.contains(plan.highestImpact))
    }

    await engine.close()
}

@Test("A label scopes triage and the plan to bv's label subgraph")
func labelScopedTriageAndPlan() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)

    // bv over the demo: --robot-plan --label engine plans vbx-3 alone,
    // and bv 0.27.0's --robot-triage --label engine recommends vbx-3 alone.
    let plan = try await engine.executionPlan(label: "engine")
    #expect(plan.tracks.flatMap { $0.items.map(\.id) } == ["vbx-3"])
    let triage = try await engine.triage(label: "engine")
    #expect(triage.recommendations.map(\.id) == ["vbx-3"])

    // An unknown label is the empty selection, not the whole project.
    #expect(try await engine.executionPlan(label: "no-such-label").tracks.isEmpty)
    #expect(try await engine.triage(label: "no-such-label").recommendations.isEmpty)

    // No label, or an empty one, is the whole project.
    #expect(try await engine.executionPlan(label: "").totalActionable
        == engine.executionPlan().totalActionable)
    #expect(try await engine.executionPlan().totalActionable > 1)

    await engine.close()
}

@Test("An alert label keeps only the alerts on beads carrying it, as bv's --alert-label")
func alertLabelFiltersAlerts() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)

    let all = try await engine.alerts()
    let engineAlerts = try await engine.alerts(alertLabel: "engine")
    let labelled = Set(try await engine.issues().filter { $0.labels.contains("engine") }.map(\.id))

    // Regression (vbx-jnm): every alert was kept whatever the label.
    #expect(!engineAlerts.alerts.isEmpty)
    #expect(engineAlerts.alerts.count < all.alerts.count)
    #expect(engineAlerts.alerts.allSatisfy { labelled.contains($0.issueID) })
    #expect(try await engine.alerts(alertLabel: "no-such-label").alerts.isEmpty)
    #expect(try await engine.alerts(alertLabel: "").alerts.count == all.alerts.count)

    await engine.close()
}

@Test("A capacity label simulates only the beads carrying it, as bv's --capacity-label")
func capacityLabelFiltersTheSimulation() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)

    let all = try await engine.capacity(agents: 1)
    let ui = try await engine.capacity(agents: 1, capacityLabel: "ui")

    // Regression (vbx-ko1): `label` was capacity's filter and judged readiness
    // inside it, so ui beads waiting on an engine bead looked ready.
    #expect(ui.label == "ui")
    #expect(ui.openIssueCount > 0 && ui.openIssueCount < all.openIssueCount)
    #expect(ui.actionable.isEmpty)
    #expect(all.actionable == ["vbx-12", "vbx-14", "vbx-3"])
    let unknown = try await engine.capacity(agents: 1, capacityLabel: "no-such-label")
    #expect(unknown.openIssueCount == 0 && unknown.criticalPath.isEmpty)

    await engine.close()
}

@Test("Graph edges are returned for the dependency DAG")
func graphEdges() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)
    let edges = try await engine.graphEdges()

    #expect(!edges.isEmpty)
    #expect(edges.contains { $0.from == "vbx-3" && $0.to == "vbx-2" })

    await engine.close()
}

// MARK: - Error handling

@Test("Opening a directory with no bead data throws rather than crashing")
func openMissingWorkspace() async {
    let engine = BeadsEngine()
    await #expect(throws: (any Error).self) {
        try await engine.open(path: NSTemporaryDirectory() + "/vbx-does-not-exist-\(UUID())")
    }
}

@Test("Calling before opening throws notOpen")
func callBeforeOpen() async {
    let engine = BeadsEngine()
    await #expect(throws: (any Error).self) {
        try await engine.issues()
    }
}

@Test("An unknown method surfaces the engine's error, not a crash")
func unknownMethod() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)

    await #expect(throws: (any Error).self) {
        _ = try await engine.rawJSON("definitely_not_a_method")
    }
    await engine.close()
}

@Test("Repeated open/close cycles do not leak or corrupt state")
func repeatedOpenClose() async throws {
    // Each iteration allocates and frees engine-side buffers; running several
    // rounds catches double-free and use-after-free in the bridge.
    for _ in 0..<5 {
        let engine = BeadsEngine()
        let info = try await engine.open(path: fixturePath)
        #expect(info.issueCount == 18)
        _ = try await engine.issues()
        _ = try await engine.metrics()
        await engine.close()
    }
}

@Test("Reload produces the same hash for unchanged data")
func reloadIsStable() async throws {
    let engine = BeadsEngine()
    let first = try await engine.open(path: fixturePath)
    let second = try await engine.reload()

    // The data hash is the reload gate; identical input must hash identically.
    #expect(first.dataHash == second.dataHash)

    await engine.close()
}

@Test("The correlation report is reachable from the fixture workspace")
func historyReachable() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath, skipPhase2: true)
    defer { Task { await engine.close() } }

    // The fixture lives inside this repository, so the object-store walk has
    // real history to read. If this throws, the message says why — a checkout
    // with no .git is the one legitimate reason. bv's correlator describes
    // the walk by its limit, and the fixture's beads file has a history of
    // its own, so its beads carry events.
    let report = try await engine.history(limit: 50)
    #expect(report.gitRange == "limit 50 commits")
    let events = report.histories.values.reduce(0) { $0 + $1.events.count }
    #expect(events > 0, "no bead events; range=\(report.gitRange)")
}

// Regression (vbx-850): the Swift copy of bv's IsBlocking drifted from the
// engine when bv v0.25.0 made waits-for and conditional-blocks blocking. This
// pins the two together by asking the engine itself: for every dependency
// type bv defines (plus the legacy empty type and a custom one), a bead whose
// only dependency is an open bead of that type is actionable exactly when
// Swift says the type does not block.
@Test("Swift's isBlocking agrees with the engine for every dependency type")
func blockingAgreesWithEngine() async throws {
    // bv v0.25.2 pkg/model/types.go: DepBlocks … DepDiscoveredFrom.
    let types = [
        "blocks", "conditional-blocks", "waits-for", "related", "parent-child",
        "discovered-from", "", "custom-link",
    ]
    let root = FileManager.default.temporaryDirectory
        .appendingPathComponent("vbx-blocking-\(UUID().uuidString)")
    let beads = root.appendingPathComponent(".beads")
    try FileManager.default.createDirectory(at: beads, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: root) }

    func row(_ fields: [String: Any]) throws -> String {
        String(decoding: try JSONSerialization.data(withJSONObject: fields, options: .sortedKeys), as: UTF8.self)
    }
    let stamp = "2026-10-01T09:00:00Z"
    var lines: [String] = []
    for (n, type) in types.enumerated() {
        lines.append(try row([
            "id": "b-\(n)", "title": "Blocker \(n)", "status": "open", "issue_type": "task",
            "priority": 2, "created_at": stamp, "updated_at": stamp,
        ]))
        lines.append(try row([
            "id": "t-\(n)", "title": "Dependent via '\(type)'", "status": "open", "issue_type": "task",
            "priority": 2, "created_at": stamp, "updated_at": stamp,
            "dependencies": [[
                "issue_id": "t-\(n)", "depends_on_id": "b-\(n)", "type": type, "created_at": stamp,
            ]],
        ]))
    }
    try (lines.joined(separator: "\n") + "\n")
        .write(to: beads.appendingPathComponent("issues.jsonl"), atomically: true, encoding: .utf8)

    let engine = BeadsEngine()
    _ = try await engine.open(path: root.path, skipPhase2: true)
    let actionable = try await engine.actionableIDs()
    let issues = try await engine.issues()
    await engine.close()

    for (n, type) in types.enumerated() {
        let dependent = try #require(issues.first { $0.id == "t-\(n)" })
        let dep = try #require(dependent.dependencies.first, "the '\(type)' edge was dropped")
        #expect(dep.type.rawValue == type)
        // Engine: blocked iff not actionable. Swift: blocked iff isBlocking.
        #expect(
            actionable.contains("t-\(n)") == !dep.type.isBlocking,
            "'\(type)': engine says \(actionable.contains("t-\(n)") ? "actionable" : "blocked"), Swift isBlocking=\(dep.type.isBlocking)")
    }
    // The pair that motivated this test, stated outright.
    #expect(!actionable.contains("t-1"), "conditional-blocks must block")
    #expect(!actionable.contains("t-2"), "waits-for must block")
}

@Test("A TOON re-encode restamps the envelope's output_format, and only where the engine set one")
func toonRestampsOutputFormat() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)
    defer { Task { await engine.close() } }

    let data = try await engine.rawJSON("suggest")
    let payload = try #require(try JSONSerialization.jsonObject(with: data) as? [String: Any])
    #expect(payload["output_format"] as? String == "json")
    #expect(payload["source_kind"] as? String == "jsonl_local")
    #expect((payload["scope_hash"] as? String)?.count == 64)

    // Restamped in place by the engine's TOON method; vbx-cli hands it the
    // payload's bytes, not a rebuilt dictionary (vbx-kp8c).
    let toon = try await engine.toon(data, outputFormat: "toon")
    #expect(toon.contains("output_format: toon"))
    #expect(!toon.contains("output_format: json"))
    #expect(try await engine.toon(data).contains("output_format: json"))

    // No envelope, nothing invented.
    let bare = try await engine.toon(Data(#"{"ids":["a"]}"#.utf8), outputFormat: "toon")
    #expect(!bare.contains("output_format"))
    let list = try await engine.toon(Data("[1,2]".utf8), outputFormat: "toon")
    #expect(!list.contains("output_format"))
}

// vbx-kp8c: the payload is the engine's bytes, sliced out of the envelope —
// never decoded into Swift values and re-serialised, which reordered keys per
// process, escaped `/` as `\/` and printed 0.1 as 0.10000000000000001.
@Test("The envelope's data is the engine's bytes, verbatim")
func envelopeDataIsVerbatim() throws {
    let payload = #"{"z":1,"a":"http://x/y","g":0.1,"n":[1,{"q":"}],\"x"}],"big":18446744073709551615}"#
    let envelope = try EngineEnvelope.parse(Data(#"{"data":\#(payload),"ok":true}"#.utf8))
    #expect(envelope.ok)
    #expect(envelope.data.map { String(decoding: $0, as: UTF8.self) } == payload)

    // The other fields, in any order and with space between tokens.
    let failed = try EngineEnvelope.parse(Data(#" { "ok" : false , "error" : "boom" } "#.utf8))
    #expect(failed == EngineEnvelope(ok: false, error: "boom"))
    let opened = try EngineEnvelope.parse(Data(#"{"handle":7,"ok":true}"#.utf8))
    #expect(opened == EngineEnvelope(ok: true, handle: 7))
    let null = try EngineEnvelope.parse(Data(#"{"data":null,"ok":true}"#.utf8))
    #expect(null.data == nil)
    let scalar = try EngineEnvelope.parse(Data(#"{"data":0.1,"ok":true}"#.utf8))
    #expect(scalar.data == Data("0.1".utf8))
}

@Test("A malformed envelope is an error, not an empty payload")
func malformedEnvelopeThrows() {
    for text in [
        "", "[]", #"{"data":{}}"#, #"{"ok":true"#, #"{"ok":"yes"}"#,
        #"{"ok":true,"data":{"a":1}"#, #"{"ok":true,"data":"open}"#, #"{"ok":true} x"#,
    ] {
        #expect(throws: (any Error).self, "\(text)") { try EngineEnvelope.parse(Data(text.utf8)) }
    }
}

@Test("An engine payload reaches the caller in Go's spelling, not Foundation's")
func enginePayloadIsGoSpelling() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)
    defer { Task { await engine.close() } }

    let text = String(decoding: try await engine.rawJSON("suggest"), as: UTF8.self)
    // Go escapes no slash; JSONSerialization escaped every one in the path.
    #expect(text.contains(#""source_path":"/"#))
    #expect(!text.contains(#"\/"#))
    // The envelope leads, in bv's struct order (vbx-wlri).
    let keys = ["generated_at", "data_hash", "output_format", "source_path", "source_kind", "scope_hash"]
    #expect(Array(topLevelKeys(of: Data(text.utf8)).prefix(keys.count)) == keys)
}

/// The keys of a JSON object's top level, in the order its bytes spell them.
private func topLevelKeys(of data: Data) -> [String] {
    var keys: [String] = []
    var depth = 0
    var inString = false
    var escaped = false
    var current = [UInt8]()
    var stringStart = false
    for byte in data {
        if inString {
            if escaped { escaped = false; current.append(byte); continue }
            if byte == UInt8(ascii: "\\") { escaped = true; current.append(byte); continue }
            if byte == UInt8(ascii: "\"") {
                inString = false
                if depth == 1 { stringStart = true }
                continue
            }
            current.append(byte)
            continue
        }
        switch byte {
        case UInt8(ascii: "\""):
            inString = true
            current = []
        case UInt8(ascii: "{"), UInt8(ascii: "["): depth += 1
        case UInt8(ascii: "}"), UInt8(ascii: "]"): depth -= 1
        case UInt8(ascii: ":") where stringStart && depth == 1:
            keys.append(String(decoding: current, as: UTF8.self))
            stringStart = false
        default: if byte != 32 { stringStart = false }
        }
    }
    return keys
}

// bv v0.26.0 writes the envelope's fields first, in RobotEnvelope's struct
// order, then the payload's; the keys below are what its --robot-triage and
// --robot-graph print on Fixtures/demo, minus the ones vbx does not port
// (version, source_authority, authority_hash — ADR-023). The graph leads
// with generated_at like every other command (vbx-cofd). vbx-wlri.
@Test("The envelope's keys lead the payload in bv's order", arguments: ["triage", "graph_export"])
func envelopeKeysLeadInBVsOrder(method: String) async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: fixturePath)
    defer { Task { await engine.close() } }

    let keys = topLevelKeys(of: try await engine.rawJSON(method))
    let bv = ["generated_at", "data_hash", "output_format", "source_path", "source_kind", "scope_hash"]
    #expect(Array(keys.prefix(bv.count)) == bv)
    #expect(keys.count == Set(keys).count, "no key is written twice")
}

// vbx-rt3: recording a triage verdict is an engine call like any other, so it
// crosses the C ABI, writes `.beads/feedback.json` through bv's own functions,
// and reaches triage only through the reload the app's file watch triggers.
@Test("A triage verdict is written through the bridge and picked up by the next reload")
func triageFeedbackRecordsThroughTheBridge() async throws {
    let source = URL(fileURLWithPath: fixturePath)
        .deletingLastPathComponent()
        .appendingPathComponent("feedback-few/.beads")
    let root = FileManager.default.temporaryDirectory
        .appendingPathComponent("vbx-feedback-\(UUID().uuidString)")
    try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: root) }
    try FileManager.default.copyItem(at: source, to: root.appendingPathComponent(".beads"))

    let engine = BeadsEngine()
    _ = try await engine.open(path: root.path)
    defer { Task { await engine.close() } }

    struct Reply: Decodable {
        struct Block: Decodable {
            let applied: Bool
            let totalEvents: Int
            enum CodingKeys: String, CodingKey {
                case applied
                case totalEvents = "total_events"
            }
        }
        let feedback: Block
        let message: String
        let path: String
        let score: Double?
    }
    func call(_ method: String, _ request: [String: Any]? = nil) async throws -> Reply {
        try JSONDecoder().decode(Reply.self, from: try await engine.rawJSON(method, request: request))
    }

    let shown = try await call("triage_feedback")
    #expect(shown.feedback.totalEvents == 2 && !shown.feedback.applied)

    let recorded = try await call("triage_feedback_record", ["id": "fb-5", "action": "accept"])
    #expect(recorded.feedback.totalEvents == 3 && recorded.feedback.applied)
    #expect(recorded.message.hasPrefix("Recorded accept feedback for fb-5 (score: "))
    #expect(recorded.score != nil)
    let written = try Data(contentsOf: URL(fileURLWithPath: recorded.path))
    let file = try #require(try JSONSerialization.jsonObject(with: written) as? [String: Any])
    #expect((file["events"] as? [Any])?.count == 3)

    // The reload the file watch would trigger sees the write as a change.
    let reload = try await engine.rawJSON("reload")
    let changed = try #require(try JSONSerialization.jsonObject(with: reload) as? [String: Any])
    #expect(changed["changed"] as? Bool == true)

    await #expect(throws: EngineError.self) {
        _ = try await engine.rawJSON(
            "triage_feedback_record", request: ["id": "no-such-bead", "action": "accept"])
    }
}

// vbx-fb7q: a row with no updated_at crosses the bridge as Go's zero time; the
// app must see an absent date, and the record must still load.
@Test("A record without timestamps loads with absent dates, not year 1")
func recordWithoutTimestampsHasNoDates() async throws {
    let dir = FileManager.default.temporaryDirectory
        .appendingPathComponent("vbx-zero-time-\(UUID().uuidString)")
    let beads = dir.appendingPathComponent(".beads")
    try FileManager.default.createDirectory(at: beads, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let row = #"{"id":"z-1","title":"No dates","status":"open","issue_type":"task","priority":2}"#
    try row.write(to: beads.appendingPathComponent("issues.jsonl"), atomically: true, encoding: .utf8)

    let engine = BeadsEngine()
    _ = try await engine.open(path: dir.path, skipPhase2: true)
    let bead = try #require(try await engine.issues().first { $0.id == "z-1" })
    #expect(bead.createdAt == nil)
    #expect(bead.updatedAt == nil)
    #expect(bead.updatedAtStamp == nil)
    await engine.close()
}

@Test("bv's self-description answers from a session that loaded no workspace (vbx-vk5k)")
func selfDescriptionNeedsNoWorkspace() async throws {
    let engine = BeadsEngine()
    try await engine.openDescribing()
    defer { Task { await engine.close() } }

    let capabilities = try await engine.rawJSON("describe", request: ["what": "capabilities"])
    let manifest = try #require(
        try JSONSerialization.jsonObject(with: capabilities) as? [String: Any])
    #expect(manifest["tool"] as? String == "bv")
    #expect((manifest["commands"] as? [Any])?.isEmpty == false)

    // An unknown docs topic is a payload with `error`, which vbx-cli prints
    // and exits 2 for, as bv does.
    let docs = try await engine.rawJSON("describe", request: ["what": "docs", "topic": "gide"])
    #expect(payloadError(docs) == "Unknown topic: gide")

    // Anything that reads a workspace is refused rather than answered empty.
    await #expect(throws: (any Error).self) { _ = try await engine.rawJSON("issues") }

    // The payload re-encodes as TOON through the same session.
    let toon = try await engine.toon(capabilities, outputFormat: "toon")
    #expect(toon.contains("tool: bv"))
}

private func payloadError(_ data: Data) -> String? {
    (try? JSONSerialization.jsonObject(with: data) as? [String: Any])?["error"] as? String
}

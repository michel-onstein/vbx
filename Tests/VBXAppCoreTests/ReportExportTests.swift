import VBXCore
import Foundation
import Testing

@testable import VBXAppCore

/// File ▸ Export Report: the store's half, which the sheet calls. The save
/// panel itself cannot run headlessly, so rendering and saving are separate
/// steps and each is exercised here.
private var fixturePath: String {
    URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("Fixtures/demo")
        .path
}

@MainActor
private func loadedStore() async -> ProjectStore {
    let store = ProjectStore()
    store.skipPhase2 = true
    await store.open(path: fixturePath)
    return store
}

@MainActor
@Test("The app can export each of bv's four formats", arguments: ReportFormat.allCases)
func appExportsEachFormat(format: ReportFormat) async throws {
    let store = await loadedStore()
    let report = try #require(
        await store.renderReport(ReportRequest(format: format, includeGraph: format.fixedGraph)))
    #expect(report.format == format.rawValue)
    #expect(store.reportError == nil)

    let out = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-app-report-\(UUID()).\(format.fileExtension)")
    defer { try? FileManager.default.removeItem(at: out) }
    #expect(store.saveReport(report, to: out))
    #expect(try String(contentsOf: out, encoding: .utf8) == report.content)
    #expect(store.lastExportPath == out.path)

    await store.close()
}

@MainActor
@Test("The app titles a report after its workspace unless told otherwise")
func appReportTitle() async throws {
    let store = await loadedStore()
    let report = try #require(await store.renderReport(ReportRequest()))
    #expect(report.content.hasPrefix("# demo — Bead Report\n"))

    let named = try #require(await store.renderReport(ReportRequest(title: "Mine")))
    #expect(named.content.hasPrefix("# Mine\n"))
    await store.close()
}

@MainActor
@Test("A template chosen in the app renders the report")
func appReportTemplate() async throws {
    let store = await loadedStore()
    let template = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-app-template-\(UUID()).md")
    defer { try? FileManager.default.removeItem(at: template) }
    try "{{.Title}} has {{len .Issues}} beads\n".write(to: template, atomically: true, encoding: .utf8)

    let report = try #require(await store.renderReport(ReportRequest(template: template.path)))
    #expect(report.content == "demo — Bead Report has 18 beads\n")
    await store.close()
}

@MainActor
@Test("A rejected export is reported in the sheet, not as a load error")
func appReportError() async throws {
    let store = await loadedStore()
    let report = await store.renderReport(ReportRequest(format: .mermaid, includeGraph: false))
    #expect(report == nil)
    #expect(store.reportError?.contains("Mermaid export requires include_graph=true") == true)
    #expect(store.loadError == nil)

    // The next good render clears it.
    _ = await store.renderReport(ReportRequest())
    #expect(store.reportError == nil)
    await store.close()
}

@MainActor
@Test("An export reaches the save panel, and one cancelled while rendering does not (vbx-m39s.2)")
func cancelledExportAsksForNoDestination() async throws {
    let store = await loadedStore()
    var asked: [String] = []
    store.reportDestinationOverride = { name, _ in
        asked.append(name)
        return nil
    }

    // Not cancelled: the render finishes and the panel is asked for a place.
    #expect(await store.exportReport(ReportRequest(format: .markdown)) == false)
    #expect(asked.count == 1)

    // Cancelled — the user pressed Cancel while the engine rendered: the
    // result is dropped and no panel appears after the sheet has gone.
    let task = Task { await store.exportReport(ReportRequest(format: .markdown)) }
    task.cancel()
    #expect(await task.value == false)
    #expect(asked.count == 1, "a cancelled export still asked where to save")
    await store.close()
}

@MainActor
@Test("File ▸ Export Priority Brief writes bv's brief where the user chooses")
func appExportsThePriorityBrief() async throws {
    let store = await loadedStore()
    let out = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-app-brief-\(UUID()).md")
    defer { try? FileManager.default.removeItem(at: out) }
    var offered: String?
    store.briefDestinationOverride = { name in
        offered = name
        return out
    }
    #expect(await store.exportPriorityBrief())
    #expect(offered == "demo-priority-brief.md")
    #expect(store.reportError == nil)
    #expect(store.lastExportPath == out.path)
    let text = try String(contentsOf: out, encoding: .utf8)
    #expect(text.contains("Priority Brief"))
    await store.close()
}

@MainActor
@Test("Cancelling the priority brief's save panel writes nothing")
func cancellingThePriorityBriefWritesNothing() async throws {
    let store = await loadedStore()
    store.briefDestinationOverride = { _ in nil }
    #expect(await store.exportPriorityBrief() == false)
    #expect(store.lastExportPath == nil)
    await store.close()
}

@MainActor
@Test("Copy AGENTS.md Blurb puts bv's versioned blurb on the pasteboard")
func appCopiesTheAgentsBlurb() async throws {
    let store = await loadedStore()
    var copied: String?
    store.pasteboardWriter = { copied = $0 }
    let text = try #require(await store.copyAgentsBlurb())
    #expect(copied == text)
    #expect(text.hasPrefix("<!-- bv-agent-instructions-v"))
    #expect(text.contains("<!-- end-bv-agent-instructions -->"))
    await store.close()
}

@MainActor
@Test("File ▸ Export Graph writes bv's interactive page where the user chooses")
func appExportsTheGraph() async throws {
    let store = await loadedStore()
    let out = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-app-graph-\(UUID()).html")
    defer { try? FileManager.default.removeItem(at: out) }
    var offered: String?
    store.graphDestinationOverride = { name in
        offered = name
        return out
    }
    #expect(await store.exportGraph())
    #expect(offered == "demo-graph.html")
    #expect(store.reportError == nil)
    #expect(store.lastExportPath == out.path)
    let text = try String(contentsOf: out, encoding: .utf8)
    #expect(text.contains("const DATA = "))
    #expect(text.contains("\"vbx-3\""))
    await store.close()
}

@MainActor
@Test("Cancelling the graph's save panel writes nothing")
func cancellingTheGraphExportWritesNothing() async throws {
    let store = await loadedStore()
    store.graphDestinationOverride = { _ in nil }
    #expect(await store.exportGraph() == false)
    #expect(store.lastExportPath == nil)
    await store.close()
}

@MainActor
@Test("File ▸ Export Ready-Work Script writes an executable bv script")
func appExportsTheReadyScript() async throws {
    let store = await loadedStore()
    let out = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-app-script-\(UUID()).sh")
    defer { try? FileManager.default.removeItem(at: out) }
    var offered: String?
    store.scriptDestinationOverride = { name in
        offered = name
        return out
    }
    #expect(await store.exportReadyScript())
    #expect(offered == "demo-ready.sh")
    #expect(store.reportError == nil)
    let text = try String(contentsOf: out, encoding: .utf8)
    #expect(text.hasPrefix("#!/usr/bin/env bash\nset -euo pipefail\n"))
    #expect(text.contains("# Generated by bv --emit-script at "))
    let mode = try FileManager.default.attributesOfItem(atPath: out.path)[.posixPermissions] as? Int
    #expect(mode == 0o755)
    await store.close()
}

@MainActor
@Test("The ready-work script takes the shell the caller names")
func readyScriptHonoursTheShell() async throws {
    let store = await loadedStore()
    let out = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("vbx-app-script-\(UUID()).fish")
    defer { try? FileManager.default.removeItem(at: out) }
    store.scriptDestinationOverride = { _ in out }
    #expect(await store.exportReadyScript(format: "fish"))
    let text = try String(contentsOf: out, encoding: .utf8)
    #expect(text.hasPrefix("#!/usr/bin/env fish\n"))
    await store.close()
}

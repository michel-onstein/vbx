import VBXAppCore
import VBXCore
import SwiftUI
import Testing

@testable import VBXUI

/// File ▸ Export Report's sheet.
@MainActor
@Suite("Report export sheet")
struct ReportExportSheetTests {

    private let template = URL(fileURLWithPath: "/tmp/report.tmpl")

    @Test("Markdown sends the graph choice and the template")
    func markdownRequest() {
        let sheet = ReportExportSheet(format: .markdown, includeGraph: false, template: template)
        #expect(sheet.request == ReportRequest(
            format: .markdown, includeGraph: false, template: template.path))
    }

    @Test("A format with no graph choice sends the one it forces, and no template")
    func forcedGraph() {
        let csv = ReportExportSheet(format: .csv, includeGraph: true, template: template)
        #expect(csv.request == ReportRequest(format: .csv, includeGraph: false))

        let mermaid = ReportExportSheet(format: .mermaid, includeGraph: false, template: template)
        #expect(mermaid.request == ReportRequest(format: .mermaid, includeGraph: true))

        let json = ReportExportSheet(format: .json, includeGraph: false, template: template)
        #expect(json.request == ReportRequest(format: .json, includeGraph: false))
    }

    @Test("Every request the sheet can send renders", arguments: ReportFormat.allCases)
    func everyRequestRenders(format: ReportFormat) async throws {
        let store = await Fixture.loadedStore()
        for includeGraph in [true, false] {
            let sheet = ReportExportSheet(format: format, includeGraph: includeGraph)
            let report = await store.renderReport(sheet.request)
            #expect(report?.format == format.rawValue, "\(store.reportError ?? "")")
        }
        await store.close()
    }

    @Test("The sheet renders")
    func rendersSheet() async throws {
        let store = await Fixture.loadedStore()
        let result = try Snapshot.render(
            ReportExportSheet(format: .markdown, template: template).environmentObject(store),
            name: "report-export-sheet",
            size: CGSize(width: 480, height: 320)
        )
        #expect(result.inkCoverage() > 0.01, "sheet drew nothing")
        await store.close()
    }

    @Test("While the engine renders, the sheet says so (vbx-m39s.2)")
    func busySheetShowsProgress() async throws {
        let store = await Fixture.loadedStore()
        let size = CGSize(width: 480, height: 320)
        let idle = try Snapshot.render(
            ReportExportSheet(format: .markdown).environmentObject(store),
            name: "report-export-sheet-idle", size: size)
        let busy = try Snapshot.render(
            ReportExportSheet(format: .markdown, busy: true).environmentObject(store),
            name: "report-export-sheet-busy", size: size)
        // The button bar, where the progress line is drawn: the left half of
        // the bottom 60 points, which is empty while the sheet is idle.
        let bar = CGRect(x: 0, y: size.height - 60, width: size.width / 2, height: 60)
        #expect(busy.inkCoverage(in: bar) > idle.inkCoverage(in: bar) + 0.005,
            "the busy sheet drew no progress in its button bar")
        await store.close()
    }
}

import AppKit
import Foundation
import SwiftUI
import Testing
import VBXAppCore
import VBXCore

@testable import VBXUI

/// The not-ready labels setting and the badge it drives (vbx-v71u.7). The
/// verdict is the engine's: the store hands it the labels and draws the ids it
/// returns, so nothing here matches a label in Swift.
@MainActor
@Suite("Not-ready labels")
struct NotReadyLabelsTests {
    private func freshDefaults() -> UserDefaults {
        let name = "vbx-notready-\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: name)!
        defaults.removePersistentDomain(forName: name)
        return defaults
    }

    private func openStore(_ defaults: UserDefaults?) async -> ProjectStore {
        let store = ProjectStore(defaults: defaults)
        store.skipPhase2 = true
        await store.open(path: Fixture.readinessPath)
        return store
    }

    @Test("no labels, no badge")
    func noLabelsNoBadge() async {
        let store = await openStore(nil)
        defer { Task { await store.close() } }
        #expect(store.notReady.isEmpty)
    }

    @Test("setting the labels reaches the engine and the verdict is read back")
    func settingReachesEngine() async {
        let store = await openStore(nil)
        defer { Task { await store.close() } }
        await store.setNotReadyLabels(" Control ")
        #expect(store.notReadyLabels == "Control")
        // rdy-18 carries the label too but is closed, so the engine withholds nothing from it.
        #expect(store.notReady == ["rdy-1", "rdy-19", "rdy-20"])
        await store.setNotReadyLabels("")
        #expect(store.notReady.isEmpty)
    }

    @Test("the setting is stored per workspace and applied when it is next opened")
    func roundTripsThroughDefaults() async {
        let defaults = freshDefaults()
        let first = await openStore(defaults)
        await first.setNotReadyLabels("control")
        await first.close()

        let second = await openStore(defaults)
        defer { Task { await second.close() } }
        #expect(second.notReadyLabels == "control")
        #expect(second.notReady == ["rdy-1", "rdy-19", "rdy-20"])
    }

    @Test("the badge is in the row fingerprint, so the table reloads when it appears")
    func fingerprintFollowsTheBadge() async throws {
        let store = await openStore(nil)
        defer { Task { await store.close() } }
        let bead = try #require(store.issuesByID["rdy-1"])

        func fingerprint(notReady: Bool) -> Int {
            let rows = [IssueRow(issue: bead, metrics: store.metrics, isNotReady: notReady)]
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
                uncommittedReason: { _ in nil })
            return BeadTable.Coordinator(table).fingerprint(of: rows)
        }
        #expect(fingerprint(notReady: true) != fingerprint(notReady: false))
    }

    @Test("the badge draws ink")
    func badgeDraws() throws {
        let host = NSHostingView(rootView: NotReadyBadge().padding(8).background(Color.white))
        host.frame = CGRect(x: 0, y: 0, width: 120, height: 30)
        let window = NSWindow(
            contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.appearance = NSAppearance(named: .aqua)
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        let rep = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: rep)
        var inked = 0
        for x in 0..<rep.pixelsWide {
            for y in 0..<rep.pixelsHigh {
                if let c = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB), c.redComponent > c.blueComponent + 0.2 {
                    inked += 1
                }
            }
        }
        #expect(inked > 0, "the not-ready badge drew nothing")
    }
}

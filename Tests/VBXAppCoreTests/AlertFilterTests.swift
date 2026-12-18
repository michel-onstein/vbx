import Foundation
import Testing
import VBXCore

@testable import VBXAppCore

private var fixture: String {
    URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("Fixtures/demo")
        .path
}

private let critical = HealthAlert(
    type: "new_cycle", severity: .critical, message: "cycle", issueID: "vbx-1")
private let stale = HealthAlert(
    type: "stale_issue", severity: .warning, message: "old", issueID: "vbx-2",
    labels: ["ui"])

/// Applies the filters the way the engine does, over a fixed set of alerts.
private func filtered(
    _ all: [HealthAlert], _ severity: AlertSeverity?, _ type: String?, _ label: String?
) -> AlertReport {
    AlertReport(
        alerts: all.filter {
            (severity == nil || $0.severity == severity)
                && (type == nil || $0.type == type)
                && (label == nil || $0.allLabels.contains(label!))
        })
}

@MainActor
private func store(
    alerts: @escaping () -> [HealthAlert], delivered: @escaping ([HealthAlert]) -> Void
) async -> ProjectStore {
    let store = ProjectStore()
    store.skipPhase2 = true
    await store.open(path: fixture)
    store.notifyOnCriticalAlerts = true
    store.alertSource = { severity, type, label in
        filtered(alerts(), severity, type, label)
    }
    store.alertDelivery = { delivered($0) }
    return store
}

@MainActor
@Suite("Alert filters")
struct AlertFilterTests {
    @Test("A filter round trip announces nothing a second time")
    func roundTripDoesNotRepeat() async {
        var delivered: [[String]] = []
        let store = await store(alerts: { [critical, stale] }) { delivered.append($0.map(\.id)) }
        await store.refreshAlerts()
        #expect(delivered.count == 1)

        store.alertSeverityFilter = .warning
        await store.refreshAlerts()
        store.alertSeverityFilter = nil
        await store.refreshAlerts()
        #expect(delivered.count == 1, "standing critical announced again: \(delivered)")
        await store.close()
    }

    @Test("A new critical is announced even while a filter excludes criticals")
    func newCriticalUnderFilter() async {
        var delivered: [[String]] = []
        var current = [stale]
        let store = await store(alerts: { current }) { delivered.append($0.map(\.id)) }
        store.alertSeverityFilter = .warning
        await store.refreshAlerts()
        #expect(delivered.isEmpty)

        current = [stale, critical]
        await store.refreshAlerts()
        #expect(delivered == [[critical.id]])
        #expect(store.alerts.alerts.map(\.id) == [stale.id])
        await store.close()
    }

    @Test("A failed read does not make every standing critical new")
    func failedReadKeepsSeen() async {
        var delivered = 0
        let store = await store(alerts: { [critical] }) { _ in delivered += 1 }
        await store.refreshAlerts()
        #expect(delivered == 1)

        store.injectedFailures[.alerts] = NSError(domain: "test", code: 1)
        await store.refreshAlerts()
        store.injectedFailures = [:]
        await store.refreshAlerts()
        #expect(delivered == 1)
        await store.close()
    }

    @Test("The menus and the empty-state verdict read the unfiltered report")
    func menusFromUnfiltered() async {
        let store = await store(alerts: { [critical, stale] }) { _ in }
        store.alertTypeFilter = "stale_issue"
        await store.refreshAlerts()
        #expect(store.alerts.types == ["stale_issue"])
        #expect(Set(store.unfilteredAlerts.types) == ["new_cycle", "stale_issue"])

        store.alertTypeFilter = nil
        store.alertSeverityFilter = .info
        await store.refreshAlerts()
        #expect(store.alerts.alerts.isEmpty)
        #expect(store.alertFiltersActive)
        #expect(store.unfilteredAlerts.alerts.count == 2)
        await store.close()
    }

    @Test("A notification's bead id is read from its userInfo")
    func notificationBeadID() {
        #expect(AlertNotificationDelegate.beadID(in: ["bead": "vbx-9"]) == "vbx-9")
        #expect(AlertNotificationDelegate.beadID(in: ["bead": ""]) == nil)
        #expect(AlertNotificationDelegate.beadID(in: [:]) == nil)
    }
}

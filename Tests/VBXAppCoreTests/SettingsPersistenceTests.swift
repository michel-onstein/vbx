import Foundation
import Testing

@testable import VBXAppCore

@MainActor
@Suite("Settings persistence")
struct SettingsPersistenceTests {
    private func freshDefaults() -> UserDefaults {
        let name = "vbx-settings-\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: name)!
        defaults.removePersistentDomain(forName: name)
        return defaults
    }

    @Test("a new store sees the stored values (vbx-nmm)")
    func newStoreSeesStoredValues() {
        let defaults = freshDefaults()
        let first = ProjectStore(defaults: defaults)
        #expect(first.terminalKeysEnabled)
        #expect(!first.skipPhase2)
        #expect(!first.notifyOnCriticalAlerts)

        first.terminalKeysEnabled = false
        first.skipPhase2 = true
        first.notifyOnCriticalAlerts = true

        let second = ProjectStore(defaults: defaults)
        #expect(!second.terminalKeysEnabled)
        #expect(second.skipPhase2)
        #expect(second.notifyOnCriticalAlerts)
    }

    @Test("a store without defaults persists nothing")
    func inMemoryStoreDoesNotPersist() {
        let defaults = freshDefaults()
        let store = ProjectStore()
        store.skipPhase2 = true
        #expect(!ProjectStore(defaults: defaults).skipPhase2)
    }
}

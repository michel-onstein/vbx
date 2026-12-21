import Foundation
@testable import VBXAppCore
import VBXCore
import VBXEngine
import Testing

@testable import VBXUI

/// Adding and removing a dependency from the Inspector: the engine's
/// `check_dep` verdict comes first, and an unavailable check is never "safe"
/// (vbx-v71u.3).
@MainActor
@Suite("Dependency editing")
struct DependencyEditingTests {

    @Test("The argument vectors put the dependent first")
    func argumentVectorsArePinned() {
        #expect(
            BeadWriter.addDependencyArguments("vbx-14", dependsOn: "vbx-12")
                == ["dep", "add", "vbx-14", "vbx-12", "--type", "blocks", "--json"])
        #expect(
            BeadWriter.removeDependencyArguments("vbx-14", dependsOn: "vbx-12")
                == ["dep", "remove", "vbx-14", "vbx-12", "--json"])
    }

    @Test("An add is checked by the engine, then written, then removed the same way")
    func addAndRemoveRoundTrip() async throws {
        let (store, directory) = try await Fixture.writableStore()
        defer {
            store.stopWatching()
            try? FileManager.default.removeItem(at: directory)
        }
        let add = try #require(await store.checkDependency("vbx-14", dependsOn: "vbx-12", remove: false))
        #expect(add.isAllowed && !add.wouldCycle && !add.alreadyExists, "\(add)")
        #expect(await store.applyDependency(add), "\(String(describing: store.operationError))")
        let after = try #require(store.issues.first { $0.id == "vbx-14" })
        #expect(after.dependencies.contains { $0.dependsOnID == "vbx-12" })

        // vbx-12 blocks vbx-6 too, so removing vbx-14's edge unblocks nothing
        // and the engine says the edge is there to remove.
        let removal = try #require(await store.checkDependency("vbx-14", dependsOn: "vbx-12", remove: true))
        #expect(removal.isRemoval && removal.isAllowed, "\(removal)")
        #expect(await store.applyDependency(removal))
        let gone = try #require(store.issues.first { $0.id == "vbx-14" })
        #expect(!gone.dependencies.contains { $0.dependsOnID == "vbx-12" })
    }

    @Test("A removal reports what it would unblock, from the engine")
    func removalNamesUnblockedBeads() async throws {
        let (store, directory) = try await Fixture.writableStore()
        defer {
            store.stopWatching()
            try? FileManager.default.removeItem(at: directory)
        }
        // vbx-18 waits only on vbx-4, which is open: dropping the edge frees it.
        let removal = try #require(await store.checkDependency("vbx-18", dependsOn: "vbx-4", remove: true))
        #expect(removal.newlyUnblocked == ["vbx-18"], "\(removal)")
        #expect(removal.consequences.contains { $0.contains("vbx-18") })
    }

    @Test("An edge that would close a cycle is refused, and nothing is written")
    func cycleIsRefused() async throws {
        let (store, directory) = try await Fixture.writableStore()
        defer {
            store.stopWatching()
            try? FileManager.default.removeItem(at: directory)
        }
        // vbx-4 already waits on vbx-3, so vbx-3 waiting on vbx-4 is a cycle.
        let check = try #require(await store.checkDependency("vbx-3", dependsOn: "vbx-4", remove: false))
        #expect(check.wouldCycle && !check.cyclePath.isEmpty, "\(check)")
        #expect(!(await store.applyDependency(check)))
        let bead = try #require(store.issues.first { $0.id == "vbx-3" })
        #expect(!bead.dependencies.contains { $0.dependsOnID == "vbx-4" })
    }

    @Test("A check the engine could not answer is unavailable, never safe")
    func unavailableCheck() async throws {
        let (store, directory) = try await Fixture.writableStore()
        defer {
            store.stopWatching()
            try? FileManager.default.removeItem(at: directory)
        }
        store.injectedFailures[.dependencyCheck] = EngineError.callFailed(
            method: "check_dep", message: "injected failure")
        let check = await store.checkDependency("vbx-14", dependsOn: "vbx-12", remove: false)
        #expect(check == nil)
        #expect(store.unavailableReason(.dependencyCheck) != nil)
    }

    @Test("A verdict the engine did not allow is never written")
    func disallowedVerdictIsNotWritten() async throws {
        let (store, directory) = try await Fixture.writableStore()
        defer {
            store.stopWatching()
            try? FileManager.default.removeItem(at: directory)
        }
        let missing = DependencyCheck(
            fromID: "vbx-14", toID: "vbx-zz", canAdd: false, missingIDs: ["vbx-zz"])
        #expect(!(await store.applyDependency(missing)))
        let absent = DependencyCheck(
            operation: "remove", fromID: "vbx-14", toID: "vbx-12", canAdd: false, canRemove: false)
        #expect(!absent.isAllowed)
        #expect(!(await store.applyDependency(absent)))
    }

    @Test("The graph's menu lists a bead's blocking edges, cycle edges first")
    func graphMenuListsRemovableEdges() {
        let edges = [
            GraphEdge(from: "a", to: "z", type: .blocks),
            GraphEdge(from: "a", to: "b", type: .blocks),
            GraphEdge(from: "a", to: "r", type: .related),
            GraphEdge(from: "b", to: "a", type: .blocks),
        ]
        let entries = GraphDependencyMenu.removable(
            for: "a", edges: edges, cycles: [["a", "b"]])
        #expect(entries.map(\.target) == ["b", "z"])
        #expect(entries.map(\.inCycle) == [true, false])
        #expect(entries[0].title == "b (cycle cut)")
        #expect(GraphDependencyMenu.removable(for: "q", edges: edges, cycles: []).isEmpty)
    }
}

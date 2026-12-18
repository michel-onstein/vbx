@testable import VBXAppCore
import VBXCore
import Testing

@testable import VBXUI

/// A call that arrives while the same work is running must not be dropped
/// (vbx-pvb): the running call repeats until what it answered is what is asked.
@MainActor
@Suite("Coalesced reruns")
struct CoalescedRerunTests {

    /// Holds a call open until the test lets it go.
    private actor Gate {
        private var waiter: CheckedContinuation<Void, Never>?
        private var open = false
        func wait() async {
            if open { return }
            await withCheckedContinuation { waiter = $0 }
        }
        func release() {
            open = true
            waiter?.resume()
            waiter = nil
        }
    }

    /// Yields until `condition` holds, so a test does not race a task.
    private func until(_ condition: () -> Bool) async {
        for _ in 0..<2000 where !condition() { try? await Task.sleep(for: .milliseconds(5)) }
    }

    private func results(for text: String) -> SearchResults {
        var r = SearchResults()
        r.query = text
        r.mode = .hybrid
        r.results = [SearchHit(issueID: "x-\(text)", score: 1)]
        return r
    }

    @Test("A query changed while a search is in flight is searched again")
    func queryChangedMidFlight() async {
        let store = await Fixture.loadedStore()
        let gate = Gate()
        var searched: [String] = []
        store.searchOverride = { [self] text in
            searched.append(text)
            if searched.count == 1 { await gate.wait() }
            return results(for: text)
        }
        store.searchMode = .hybrid
        store.query.searchText = "auth"
        let first = Task { await store.runEngineSearch() }
        await until { searched.count == 1 }

        // The second keystroke arrives before the first round trip returns.
        store.query.searchText = "auth token"
        await store.runEngineSearch()
        #expect(searched == ["auth"])
        #expect(store.searchInFlight)

        await gate.release()
        await first.value

        #expect(searched == ["auth", "auth token"])
        #expect(store.searchResults.query == "auth token")
        #expect(!store.searchInFlight)
        await store.close()
    }

    @Test("Results for other text are not the ranking shown")
    func staleResultsAreNotUsed() async {
        let store = await Fixture.loadedStore()
        store.searchOverride = { [self] text in results(for: text) }
        store.searchMode = .hybrid
        store.query.searchText = "auth"
        await store.runEngineSearch()
        #expect(store.isUsingEngineSearch)

        store.query.searchText = "auth token"
        #expect(!store.isUsingEngineSearch)
        await store.close()
    }

    @Test("A history refresh asked for mid-walk runs after it")
    func refreshMidWalk() async {
        let store = await Fixture.loadedStore()
        let gate = Gate()
        var refreshes: [Bool] = []
        store.historyOverride = { refresh in
            refreshes.append(refresh)
            if refreshes.count == 1 { await gate.wait() }
            return .empty
        }
        // The open starts a walk of its own, which may be the one that is
        // running here; either way one walk is held open on the gate.
        let first = Task { await store.loadHistory(refresh: true) }
        await until { refreshes.count == 1 }
        #expect(store.historyLoading)

        // A commit lands mid-walk and asks for a fresh report.
        await store.loadHistory(refresh: true)
        #expect(refreshes == [true])

        await gate.release()
        await first.value
        await until { !store.historyLoading }
        #expect(refreshes == [true, true])
        await store.close()
    }
}

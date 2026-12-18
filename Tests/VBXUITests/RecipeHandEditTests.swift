import Foundation
import Testing
import VBXAppCore
import VBXCore

private typealias Bead = VBXCore.Issue

/// A hand edit of the query ends an applied recipe, and a reload re-applies one.
///
/// While a recipe is applied the list is the engine's selection, and the
/// filter, labels and sort are ignored. Every writer of `query` but one used
/// to leave the recipe in place, so the edit moved a highlight or a chevron and
/// changed nothing on screen; and the selection was computed once, so a bead
/// closed outside vbx stayed listed. See BUGS.md, 2026-12-18 (vbx-53i).
@MainActor
@Suite("Recipes and hand edits")
struct RecipeHandEditTests {

    @Test("Choosing Closed in the sidebar ends the recipe and lists closed beads")
    func filterEditClearsRecipe() async {
        let store = await Fixture.loadedStore()
        await store.applyRecipe(named: "actionable")
        #expect(store.activeRecipe != nil, "premise: a recipe is active")

        // What SidebarView's filter row does.
        store.query.filter = .closed

        #expect(store.activeRecipe == nil)
        #expect(store.recipeIDs == nil)
        let visible = store.visibleIssues
        #expect(!visible.isEmpty, "premise: the fixture has closed beads")
        #expect(visible.allSatisfy { $0.status.isClosed }, "the list ignored the filter")
        await store.close()
    }

    @Test("Sorting by a column header ends the recipe and reorders the list")
    func sortEditClearsRecipe() async {
        let store = await Fixture.loadedStore()
        await store.applyRecipe(named: "actionable")
        #expect(store.activeRecipe != nil, "premise: a recipe is active")

        // What BeadTable's header click does.
        store.query.sort = .titleAscending

        #expect(store.activeRecipe == nil)
        let titles = store.visibleIssues.map { $0.title.lowercased() }
        #expect(titles.count > 1)
        #expect(titles == titles.sorted(), "the order did not follow the header")
        await store.close()
    }

    @Test("Show in list from Labels lands on the label's beads, not the recipe's")
    func showLabelClearsRecipe() async throws {
        let store = await Fixture.loadedStore()
        await store.applyRecipe(named: "actionable")
        #expect(store.activeRecipe != nil, "premise: a recipe is active")
        let label = try #require(store.issues.flatMap(\.labels).first)

        store.showLabelInList(label)

        #expect(store.activeRecipe == nil)
        let visible = store.visibleIssues
        #expect(!visible.isEmpty)
        #expect(visible.allSatisfy { $0.labels.contains(label) })
        let expected = Set(store.issues.filter { $0.labels.contains(label) }.map(\.id))
        #expect(Set(visible.map(\.id)) == expected)
        await store.close()
    }

    @Test("Typing a search keeps the recipe")
    func searchEditKeepsRecipe() async {
        let store = await Fixture.loadedStore()
        await store.applyRecipe(named: "actionable")

        store.query.searchText = "a"
        store.query.searchText = ""

        #expect(store.activeRecipe?.name == "actionable")
        #expect(store.visibleIssues.map(\Bead.id) == store.recipeIDs)
        await store.close()
    }

    @Test("A bead closed by br leaves an applied recipe on the next reload")
    func reloadReappliesRecipe() async throws {
        let br = try #require(BeadWriter.locateBR(), "br was not found")
        let (store, directory) = try await Fixture.writableStore()
        defer { try? FileManager.default.removeItem(at: directory) }
        await store.applyRecipe(named: "actionable")
        let target = try #require(store.recipeIDs?.first)
        let surface = store.surface
        // The bead watch is live in a test store, so without this the close
        // fires a reload of its own. That one takes the engine's "changed"
        // and the explicit reload below then finds nothing new and returns
        // at the hash gate — before the watch's reload has re-applied the
        // recipe — so the assertions raced it and flaked under a full
        // parallel run. With the watch stopped, the reload below is the only
        // one, and it is the hash-gated path a real `br` edit takes.
        store.stopWatching()

        _ = try await BeadWriter.run([br, "close", target], in: directory.path)
        await store.reload()

        #expect(store.issues.first { $0.id == target }?.status.isClosed == true,
                "premise: the close reached the store")
        #expect(store.activeRecipe?.name == "actionable", "the reload dropped the recipe")
        #expect(store.recipeIDs?.contains(target) == false, "the closed bead is still listed")
        #expect(!store.visibleIssues.map(\Bead.id).contains(target))
        #expect(store.surface == surface)
        await store.close()
    }
}

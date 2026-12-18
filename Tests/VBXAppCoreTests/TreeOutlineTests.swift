import Testing
import VBXCore

@testable import VBXAppCore

private typealias Bead = VBXCore.Issue

private func bead(_ id: String, blockedBy: [(String, DependencyType)] = []) -> Bead {
    Bead(
        id: id, title: id,
        dependencies: blockedBy.map { Dependency(issueID: id, dependsOnID: $0.0, type: $0.1) })
}

/// Stands in for the engine's open-blocker count: every blocking row counts.
private func count(_ beads: [Bead]) -> (String) -> Int {
    let byID = Dictionary(uniqueKeysWithValues: beads.map { ($0.id, $0) })
    return { byID[$0]?.blockingDependencies.count ?? 0 }
}

@Test("A two-bead cycle with no entry is promoted to a root and marked (vbx-tit)")
func cycleIsPromoted() {
    let beads = [
        bead("a", blockedBy: [("b", .blocks)]),
        bead("b", blockedBy: [("a", .blocks)]),
        bead("c", blockedBy: [("b", .blocks)]),
    ]
    let outline = TreeOutline(visible: beads, blockedBy: count(beads))
    #expect(outline.roots.map(\.id) == ["a"])
    #expect(outline.cycleRootIDs == ["a"])
    #expect(outline.children(of: beads[1]).map(\.id).sorted() == ["a", "c"])
}

@Test("Beads only reachable through a cycle appear; ordinary roots are not marked")
func ordinaryRootsUnmarked() {
    let beads = [
        bead("root"),
        bead("child", blockedBy: [("root", .blocks)]),
    ]
    let outline = TreeOutline(visible: beads, blockedBy: count(beads))
    #expect(outline.roots.map(\.id) == ["root"])
    #expect(outline.cycleRootIDs.isEmpty)
}

@Test("A related dependent and a hidden bead are not children")
func childrenAreBlockingAndVisible() {
    let parent = bead("p")
    let blocked = bead("blocked", blockedBy: [("p", .blocks)])
    let related = bead("related", blockedBy: [("p", .related)])
    let outline = TreeOutline(visible: [parent, blocked, related], blockedBy: count([parent, blocked, related]))
    #expect(outline.children(of: parent).map(\.id) == ["blocked"])
    // `closed` is filtered out of `visible`, so it is simply absent.
    let hidden = bead("hidden", blockedBy: [("p", .blocks)])
    let narrowed = TreeOutline(visible: [parent, blocked], blockedBy: count([parent, blocked, hidden]))
    #expect(narrowed.children(of: parent).map(\.id) == ["blocked"])
}

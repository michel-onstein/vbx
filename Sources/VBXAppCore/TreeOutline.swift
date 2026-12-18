import VBXCore

/// The rule behind the dependency Tree: which beads are roots and which beads
/// hang under one. Pure over the visible set so it is testable without a view.
///
/// A root is a bead nothing visible blocks. A bead in a dependency cycle with
/// no way in from outside is blocked by a member of its own cycle, so it fails
/// that test and would vanish — together with everything reachable only
/// through it. One member of each such cycle is promoted to a root instead and
/// flagged in ``cycleRootIDs``, so the Tree says there is a cycle rather than
/// silently omitting it.
public struct TreeOutline: Sendable {
    /// Entry points, in the order of the visible list.
    public let roots: [Issue]
    /// The roots that were promoted to break an unrooted cycle.
    public let cycleRootIDs: Set<String>

    private let childrenByID: [String: [Issue]]

    /// - Parameters:
    ///   - visible: the beads currently shown, in display order.
    ///   - blockedBy: the engine's count of open blockers for a bead.
    public init(visible: [Issue], blockedBy: (String) -> Int) {
        let visibleIDs = Set(visible.map(\.id))
        // Children are the visible beads with a *blocking* dependency on the
        // parent: a `related` or `parent-child` row is not "waiting on" it.
        var children: [String: [Issue]] = [:]
        for issue in visible {
            for dep in issue.blockingDependencies where visibleIDs.contains(dep.dependsOnID) {
                children[dep.dependsOnID, default: []].append(issue)
            }
        }
        // A bead repeating a blocker row appears once under it.
        for (id, list) in children {
            var seen = Set<String>()
            children[id] = list.filter { seen.insert($0.id).inserted }
        }

        func reach(from start: String, into set: inout Set<String>) {
            var stack = [start]
            while let id = stack.popLast() {
                for child in children[id] ?? [] where set.insert(child.id).inserted {
                    stack.append(child.id)
                }
            }
        }

        var roots = visible.filter { issue in
            blockedBy(issue.id) == 0
                || !issue.blockingDependencies.contains { visibleIDs.contains($0.dependsOnID) }
        }
        var reached = Set(roots.map(\.id))
        for root in roots { reach(from: root.id, into: &reached) }

        // Whatever is still unreached sits behind a cycle with no outside
        // entry. Promote a bead that is itself on a cycle; the rest of the
        // unreached beads are downstream of one and arrive through it.
        var promoted = Set<String>()
        for issue in visible where !reached.contains(issue.id) {
            var downstream = Set<String>()
            reach(from: issue.id, into: &downstream)
            guard downstream.contains(issue.id) else { continue }
            promoted.insert(issue.id)
            reached.insert(issue.id)
            reached.formUnion(downstream)
        }
        if !promoted.isEmpty {
            // Keep the display order of the visible list.
            roots = visible.filter { issue in
                promoted.contains(issue.id) || roots.contains { $0.id == issue.id }
            }
        }

        self.roots = roots
        self.cycleRootIDs = promoted
        self.childrenByID = children
    }

    /// The beads waiting on `issue`: visible beads with a blocking dependency on it.
    public func children(of issue: Issue) -> [Issue] {
        childrenByID[issue.id] ?? []
    }
}

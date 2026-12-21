import Foundation

/// The engine's verdict on one proposed dependency edit — bv's
/// `--robot-check-dep` result for a single edge (`from:to` to add,
/// `remove:from:to` to remove).
///
/// Every field is the engine's: vbx never decides here whether an edge would
/// close a cycle or unblock a bead (ADR-001). A field the engine omitted is
/// absent, not false, so `canRemove` and `exists` are optional.
public struct DependencyCheck: Decodable, Sendable, Hashable {
    public var operation: String?
    /// The bead that would depend on `toID`.
    public var fromID: String
    public var toID: String
    public var canAdd: Bool
    public var canRemove: Bool?
    public var exists: Bool?
    public var alreadyExists: Bool
    public var wouldCycle: Bool
    public var cyclePath: [String]
    public var newlyUnblocked: [String]
    public var wouldBlockActionable: Bool
    public var crossRepo: Bool
    public var missingIDs: [String]
    public var warning: String?

    private enum CodingKeys: String, CodingKey {
        case operation, exists, warning
        case fromID = "from_id"
        case toID = "to_id"
        case canAdd = "can_add"
        case canRemove = "can_remove"
        case alreadyExists = "already_exists"
        case wouldCycle = "would_cycle"
        case cyclePath = "cycle_path"
        case newlyUnblocked = "newly_unblocked"
        case wouldBlockActionable = "would_block_actionable"
        case crossRepo = "cross_repo"
        case missingIDs = "missing_ids"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        operation = try c.decodeIfPresent(String.self, forKey: .operation)
        fromID = try c.decodeIfPresent(String.self, forKey: .fromID) ?? ""
        toID = try c.decodeIfPresent(String.self, forKey: .toID) ?? ""
        canAdd = try c.decodeIfPresent(Bool.self, forKey: .canAdd) ?? false
        canRemove = try c.decodeIfPresent(Bool.self, forKey: .canRemove)
        exists = try c.decodeIfPresent(Bool.self, forKey: .exists)
        alreadyExists = try c.decodeIfPresent(Bool.self, forKey: .alreadyExists) ?? false
        wouldCycle = try c.decodeIfPresent(Bool.self, forKey: .wouldCycle) ?? false
        cyclePath = try c.decodeIfPresent([String].self, forKey: .cyclePath) ?? []
        newlyUnblocked = try c.decodeIfPresent([String].self, forKey: .newlyUnblocked) ?? []
        wouldBlockActionable =
            try c.decodeIfPresent(Bool.self, forKey: .wouldBlockActionable) ?? false
        crossRepo = try c.decodeIfPresent(Bool.self, forKey: .crossRepo) ?? false
        missingIDs = try c.decodeIfPresent([String].self, forKey: .missingIDs) ?? []
        warning = try c.decodeIfPresent(String.self, forKey: .warning)
    }

    public init(
        operation: String? = nil, fromID: String, toID: String, canAdd: Bool = true,
        canRemove: Bool? = nil, exists: Bool? = nil, alreadyExists: Bool = false,
        wouldCycle: Bool = false, cyclePath: [String] = [], newlyUnblocked: [String] = [],
        wouldBlockActionable: Bool = false, crossRepo: Bool = false,
        missingIDs: [String] = [], warning: String? = nil
    ) {
        self.operation = operation
        self.fromID = fromID
        self.toID = toID
        self.canAdd = canAdd
        self.canRemove = canRemove
        self.exists = exists
        self.alreadyExists = alreadyExists
        self.wouldCycle = wouldCycle
        self.cyclePath = cyclePath
        self.newlyUnblocked = newlyUnblocked
        self.wouldBlockActionable = wouldBlockActionable
        self.crossRepo = crossRepo
        self.missingIDs = missingIDs
        self.warning = warning
    }

    public var isRemoval: Bool { operation == "remove" }

    /// Whether the engine says the edit may go ahead. A removal is allowed
    /// only on the engine's `can_remove`; an add on `can_add`.
    public var isAllowed: Bool { isRemoval ? canRemove == true : canAdd }

    /// What the edit would do, as the lines the confirmation sheet shows — in
    /// the engine's words, ordered by how much they should stop the user.
    public var consequences: [String] {
        var lines: [String] = []
        if !missingIDs.isEmpty {
            lines.append("Not in this workspace: \(missingIDs.joined(separator: ", ")).")
        }
        if wouldCycle {
            let path = cyclePath.isEmpty ? "" : " (\(cyclePath.joined(separator: " → ")))"
            lines.append("This would create a dependency cycle\(path).")
        }
        if isRemoval {
            if canRemove == false { lines.append("\(fromID) does not depend on \(toID).") }
        } else if alreadyExists {
            lines.append("\(fromID) already depends on \(toID).")
        }
        if !newlyUnblocked.isEmpty {
            lines.append("Would unblock \(newlyUnblocked.joined(separator: ", ")).")
        }
        if wouldBlockActionable {
            lines.append("\(fromID) is ready now and would become blocked.")
        }
        if crossRepo { lines.append("The beads are in different repositories.") }
        if let warning, !warning.isEmpty { lines.append(warning) }
        return lines
    }
}

/// bv's `--robot-check-dep` result: one verdict per proposed edge.
public struct DependencyCheckReport: Decodable, Sendable, Hashable {
    public var allSafe: Bool
    public var checkedCount: Int
    public var cycleCount: Int
    public var results: [DependencyCheck]

    private enum CodingKeys: String, CodingKey {
        case results
        case allSafe = "all_safe"
        case checkedCount = "checked_count"
        case cycleCount = "cycle_count"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        allSafe = try c.decodeIfPresent(Bool.self, forKey: .allSafe) ?? false
        checkedCount = try c.decodeIfPresent(Int.self, forKey: .checkedCount) ?? 0
        cycleCount = try c.decodeIfPresent(Int.self, forKey: .cycleCount) ?? 0
        results = try c.decodeIfPresent([DependencyCheck].self, forKey: .results) ?? []
    }

    public init(allSafe: Bool, results: [DependencyCheck]) {
        self.allSafe = allSafe
        self.checkedCount = results.count
        self.cycleCount = results.filter(\.wouldCycle).count
        self.results = results
    }
}

import Foundation

/// The engine's batch what-if: bv's `--robot-whatif` with several ids —
/// what completing all of them together would unblock.
///
/// Every figure is the engine's (ADR-001). `synergyUnblocks` counts the beads
/// only the whole batch frees, not any one member alone; Swift formats and
/// never recomputes it.
public struct WhatIfBatch: Decodable, Sendable, Hashable {
    public struct Item: Decodable, Sendable, Hashable, Identifiable {
        public var id: String { issueID }
        public var issueID: String
        public var title: String
        public var status: String
        public var priority: Int
        public var alreadyClosed: Bool

        private enum CodingKeys: String, CodingKey {
            case title, status, priority
            case issueID = "issue_id"
            case alreadyClosed = "already_closed"
        }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            issueID = try c.decodeIfPresent(String.self, forKey: .issueID) ?? ""
            title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
            status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
            priority = try c.decodeIfPresent(Int.self, forKey: .priority) ?? 0
            alreadyClosed = try c.decodeIfPresent(Bool.self, forKey: .alreadyClosed) ?? false
        }

        public init(
            issueID: String, title: String = "", status: String = "open", priority: Int = 2,
            alreadyClosed: Bool = false
        ) {
            self.issueID = issueID
            self.title = title
            self.status = status
            self.priority = priority
            self.alreadyClosed = alreadyClosed
        }
    }

    public struct Delta: Decodable, Sendable, Hashable {
        public var directUnblocks: Int
        public var transitiveUnblocks: Int
        public var blockedReduction: Int
        public var depthReduction: Double
        public var estimatedDaysSaved: Double?
        public var unblockedIssueIDs: [String]
        public var parallelizationGain: Int?
        public var explanation: String

        private enum CodingKeys: String, CodingKey {
            case explanation
            case directUnblocks = "direct_unblocks"
            case transitiveUnblocks = "transitive_unblocks"
            case blockedReduction = "blocked_reduction"
            case depthReduction = "depth_reduction"
            case estimatedDaysSaved = "estimated_days_saved"
            case unblockedIssueIDs = "unblocked_issue_ids"
            case parallelizationGain = "parallelization_gain"
        }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            directUnblocks = try c.decodeIfPresent(Int.self, forKey: .directUnblocks) ?? 0
            transitiveUnblocks = try c.decodeIfPresent(Int.self, forKey: .transitiveUnblocks) ?? 0
            blockedReduction = try c.decodeIfPresent(Int.self, forKey: .blockedReduction) ?? 0
            depthReduction = try c.decodeIfPresent(Double.self, forKey: .depthReduction) ?? 0
            estimatedDaysSaved = try c.decodeIfPresent(Double.self, forKey: .estimatedDaysSaved)
            unblockedIssueIDs =
                try c.decodeIfPresent([String].self, forKey: .unblockedIssueIDs) ?? []
            parallelizationGain = try c.decodeIfPresent(Int.self, forKey: .parallelizationGain)
            explanation = try c.decodeIfPresent(String.self, forKey: .explanation) ?? ""
        }

        public init(
            directUnblocks: Int = 0, transitiveUnblocks: Int = 0, blockedReduction: Int = 0,
            depthReduction: Double = 0, estimatedDaysSaved: Double? = nil,
            unblockedIssueIDs: [String] = [], parallelizationGain: Int? = nil,
            explanation: String = ""
        ) {
            self.directUnblocks = directUnblocks
            self.transitiveUnblocks = transitiveUnblocks
            self.blockedReduction = blockedReduction
            self.depthReduction = depthReduction
            self.estimatedDaysSaved = estimatedDaysSaved
            self.unblockedIssueIDs = unblockedIssueIDs
            self.parallelizationGain = parallelizationGain
            self.explanation = explanation
        }
    }

    public var issueIDs: [String]
    public var issues: [Item]
    /// Selected beads the engine found no record for.
    public var missingIDs: [String]
    /// Beads in the batch that are still open, so completing them changes something.
    public var activeCount: Int
    /// How many beads only the whole batch unblocks.
    public var synergyUnblocks: Int
    public var synergyIssueIDs: [String]
    public var delta: Delta

    private enum CodingKeys: String, CodingKey {
        case issues, delta
        case issueIDs = "issue_ids"
        case missingIDs = "missing_ids"
        case activeCount = "active_count"
        case synergyUnblocks = "synergy_unblocks"
        case synergyIssueIDs = "synergy_issue_ids"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        issueIDs = try c.decodeIfPresent([String].self, forKey: .issueIDs) ?? []
        issues = try c.decodeIfPresent([Item].self, forKey: .issues) ?? []
        missingIDs = try c.decodeIfPresent([String].self, forKey: .missingIDs) ?? []
        activeCount = try c.decodeIfPresent(Int.self, forKey: .activeCount) ?? 0
        synergyUnblocks = try c.decodeIfPresent(Int.self, forKey: .synergyUnblocks) ?? 0
        synergyIssueIDs = try c.decodeIfPresent([String].self, forKey: .synergyIssueIDs) ?? []
        delta = try c.decodeIfPresent(Delta.self, forKey: .delta) ?? Delta()
    }

    public init(
        issueIDs: [String], issues: [Item] = [], missingIDs: [String] = [], activeCount: Int = 0,
        synergyUnblocks: Int = 0, synergyIssueIDs: [String] = [], delta: Delta = Delta()
    ) {
        self.issueIDs = issueIDs
        self.issues = issues
        self.missingIDs = missingIDs
        self.activeCount = activeCount
        self.synergyUnblocks = synergyUnblocks
        self.synergyIssueIDs = synergyIssueIDs
        self.delta = delta
    }
}

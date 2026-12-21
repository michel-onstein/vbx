import Foundation

/// A scored recommendation: what the engine thinks is worth doing next, and why.
public struct Recommendation: Codable, Sendable, Hashable, Identifiable {
    public var id: String
    public var title: String
    public var status: IssueStatus
    public var priority: Int
    public var labels: [String]
    /// Composite impact score — PageRank, betweenness, blocker ratio,
    /// staleness and priority, weighted by the engine.
    public var score: Double
    /// Human-readable next action.
    public var action: String
    /// Why this scored where it did.
    public var reasons: [String]
    public var unblocksIDs: [String]
    public var blockedBy: [String]

    private enum CodingKeys: String, CodingKey {
        case id, title, status, priority, labels, score, action, reasons
        case unblocksIDs = "unblocks_ids"
        case blockedBy = "blocked_by"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        status = IssueStatus(rawValue: try c.decodeIfPresent(String.self, forKey: .status) ?? "open")
        priority = try c.decodeIfPresent(Int.self, forKey: .priority) ?? 0
        labels = try c.decodeIfPresent([String].self, forKey: .labels) ?? []
        score = try c.decodeIfPresent(Double.self, forKey: .score) ?? 0
        action = try c.decodeIfPresent(String.self, forKey: .action) ?? ""
        reasons = try c.decodeIfPresent([String].self, forKey: .reasons) ?? []
        unblocksIDs = try c.decodeIfPresent([String].self, forKey: .unblocksIDs) ?? []
        blockedBy = try c.decodeIfPresent([String].self, forKey: .blockedBy) ?? []
    }

    public init(
        id: String, title: String, status: IssueStatus = .open, priority: Int = 0,
        labels: [String] = [], score: Double = 0, action: String = "",
        reasons: [String] = [], unblocksIDs: [String] = [], blockedBy: [String] = []
    ) {
        self.id = id
        self.title = title
        self.status = status
        self.priority = priority
        self.labels = labels
        self.score = score
        self.action = action
        self.reasons = reasons
        self.unblocksIDs = unblocksIDs
        self.blockedBy = blockedBy
    }
}

/// A cheap task that unlocks disproportionate downstream work.
public struct QuickWin: Codable, Sendable, Hashable, Identifiable {
    public var id: String
    public var title: String
    public var score: Double
    public var reason: String
    public var unblocksIDs: [String]

    private enum CodingKeys: String, CodingKey {
        case id, title, score, reason
        case unblocksIDs = "unblocks_ids"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        score = try c.decodeIfPresent(Double.self, forKey: .score) ?? 0
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
        unblocksIDs = try c.decodeIfPresent([String].self, forKey: .unblocksIDs) ?? []
    }
}

/// Something that blocks significant downstream work.
public struct BlockerItem: Codable, Sendable, Hashable, Identifiable {
    public var id: String
    public var title: String
    public var unblocksCount: Int
    public var unblocksIDs: [String]
    /// Whether this blocker can itself be worked on right now.
    public var actionable: Bool
    public var blockedBy: [String]

    private enum CodingKeys: String, CodingKey {
        case id, title, actionable
        case unblocksCount = "unblocks_count"
        case unblocksIDs = "unblocks_ids"
        case blockedBy = "blocked_by"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        unblocksCount = try c.decodeIfPresent(Int.self, forKey: .unblocksCount) ?? 0
        unblocksIDs = try c.decodeIfPresent([String].self, forKey: .unblocksIDs) ?? []
        actionable = try c.decodeIfPresent(Bool.self, forKey: .actionable) ?? false
        blockedBy = try c.decodeIfPresent([String].self, forKey: .blockedBy) ?? []
    }
}

/// The engine's triage: what to work on next, and what is holding things up.
public struct Triage: Codable, Sendable, Hashable {
    public var recommendations: [Recommendation]
    public var quickWins: [QuickWin]
    public var blockersToClear: [BlockerItem]
    /// The triage feedback this ranking was scored with — bv's `feedback`
    /// block. Absent, as bv omits it, until a verdict has been recorded.
    public var feedback: TriageFeedback?
    /// Blocking handoffs between the repositories of a workspace — bv's
    /// `project_health.cross_repo_flow`. Nil, as bv omits it, for a
    /// single-repository project or one with no active cross-repo blocker.
    public var crossRepoFlow: CrossRepoFlow?

    private enum CodingKeys: String, CodingKey {
        case recommendations, feedback
        case projectHealth = "project_health"
        case quickWins = "quick_wins"
        case blockersToClear = "blockers_to_clear"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        recommendations = try c.decodeIfPresent([Recommendation].self, forKey: .recommendations) ?? []
        quickWins = try c.decodeIfPresent([QuickWin].self, forKey: .quickWins) ?? []
        blockersToClear = try c.decodeIfPresent([BlockerItem].self, forKey: .blockersToClear) ?? []
        feedback = try c.decodeIfPresent(TriageFeedback.self, forKey: .feedback)
        crossRepoFlow = try c.decodeIfPresent(
            ProjectHealthFlow.self, forKey: .projectHealth)?.crossRepoFlow
    }

    /// Only the slice of `project_health` this type reads.
    private struct ProjectHealthFlow: Codable {
        var crossRepoFlow: CrossRepoFlow?
        private enum CodingKeys: String, CodingKey { case crossRepoFlow = "cross_repo_flow" }
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(recommendations, forKey: .recommendations)
        try c.encode(quickWins, forKey: .quickWins)
        try c.encode(blockersToClear, forKey: .blockersToClear)
        try c.encodeIfPresent(feedback, forKey: .feedback)
        if let crossRepoFlow {
            try c.encode(ProjectHealthFlow(crossRepoFlow: crossRepoFlow), forKey: .projectHealth)
        }
    }

    public init(
        recommendations: [Recommendation] = [], quickWins: [QuickWin] = [],
        blockersToClear: [BlockerItem] = [], feedback: TriageFeedback? = nil,
        crossRepoFlow: CrossRepoFlow? = nil
    ) {
        self.crossRepoFlow = crossRepoFlow
        self.recommendations = recommendations
        self.quickWins = quickWins
        self.blockersToClear = blockersToClear
        self.feedback = feedback
    }

    public static let empty = Triage()

    public var isEmpty: Bool {
        recommendations.isEmpty && quickWins.isEmpty && blockersToClear.isEmpty
    }
}

/// A blocking handoff between two repositories: `fromRepo` holds the
/// blockers, `toRepo` the work they hold up.
public struct RepoHandoff: Codable, Sendable, Hashable, Identifiable {
    public var fromRepo: String
    public var toRepo: String
    public var issueCount: Int
    public var issueIDs: [String]
    public var blockerIDs: [String]
    public var id: String { "\(fromRepo)->\(toRepo)" }

    private enum CodingKeys: String, CodingKey {
        case fromRepo = "from_repo", toRepo = "to_repo", issueCount = "issue_count"
        case issueIDs = "issue_ids", blockerIDs = "blocker_ids"
    }

    public init(
        fromRepo: String = "", toRepo: String = "", issueCount: Int = 0,
        issueIDs: [String] = [], blockerIDs: [String] = []
    ) {
        self.fromRepo = fromRepo
        self.toRepo = toRepo
        self.issueCount = issueCount
        self.issueIDs = issueIDs
        self.blockerIDs = blockerIDs
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        fromRepo = try c.decodeIfPresent(String.self, forKey: .fromRepo) ?? ""
        toRepo = try c.decodeIfPresent(String.self, forKey: .toRepo) ?? ""
        issueCount = try c.decodeIfPresent(Int.self, forKey: .issueCount) ?? 0
        issueIDs = try c.decodeIfPresent([String].self, forKey: .issueIDs) ?? []
        blockerIDs = try c.decodeIfPresent([String].self, forKey: .blockerIDs) ?? []
    }
}

/// An issue in one repository that directly blocks open work in others.
public struct RepoHandoffBlocker: Codable, Sendable, Hashable, Identifiable {
    public var id: String
    public var title: String
    public var sourceRepo: String
    public var blockedRepos: [String]
    public var blockedCount: Int
    public var blockedIDs: [String]
    public var claimable: Bool

    private enum CodingKeys: String, CodingKey {
        case id = "issue_id", title, claimable
        case sourceRepo = "source_repo", blockedRepos = "blocked_repos"
        case blockedCount = "blocked_count", blockedIDs = "blocked_ids"
    }

    public init(
        id: String = "", title: String = "", sourceRepo: String = "",
        blockedRepos: [String] = [], blockedCount: Int = 0, blockedIDs: [String] = [],
        claimable: Bool = false
    ) {
        self.id = id
        self.title = title
        self.sourceRepo = sourceRepo
        self.blockedRepos = blockedRepos
        self.blockedCount = blockedCount
        self.blockedIDs = blockedIDs
        self.claimable = claimable
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        sourceRepo = try c.decodeIfPresent(String.self, forKey: .sourceRepo) ?? ""
        blockedRepos = try c.decodeIfPresent([String].self, forKey: .blockedRepos) ?? []
        blockedCount = try c.decodeIfPresent(Int.self, forKey: .blockedCount) ?? 0
        blockedIDs = try c.decodeIfPresent([String].self, forKey: .blockedIDs) ?? []
        claimable = try c.decodeIfPresent(Bool.self, forKey: .claimable) ?? false
    }
}

/// bv's `cross_repo_flow`: every handoff, the repositories that hold the most
/// of them up, and the issues behind them.
public struct CrossRepoFlow: Codable, Sendable, Hashable {
    public var repos: [String]
    public var dependencies: [RepoHandoff]
    public var totalCrossRepoDeps: Int
    public var bottleneckRepos: [String]
    public var topHandoffBlockers: [RepoHandoffBlocker]

    private enum CodingKeys: String, CodingKey {
        case repos, dependencies
        case totalCrossRepoDeps = "total_cross_repo_deps"
        case bottleneckRepos = "bottleneck_repos"
        case topHandoffBlockers = "top_handoff_blockers"
    }

    public init(
        repos: [String] = [], dependencies: [RepoHandoff] = [], totalCrossRepoDeps: Int = 0,
        bottleneckRepos: [String] = [], topHandoffBlockers: [RepoHandoffBlocker] = []
    ) {
        self.repos = repos
        self.dependencies = dependencies
        self.totalCrossRepoDeps = totalCrossRepoDeps
        self.bottleneckRepos = bottleneckRepos
        self.topHandoffBlockers = topHandoffBlockers
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repos = try c.decodeIfPresent([String].self, forKey: .repos) ?? []
        dependencies = try c.decodeIfPresent([RepoHandoff].self, forKey: .dependencies) ?? []
        totalCrossRepoDeps = try c.decodeIfPresent(Int.self, forKey: .totalCrossRepoDeps) ?? 0
        bottleneckRepos = try c.decodeIfPresent([String].self, forKey: .bottleneckRepos) ?? []
        topHandoffBlockers =
            try c.decodeIfPresent([RepoHandoffBlocker].self, forKey: .topHandoffBlockers) ?? []
    }
}

/// bv's triage feedback summary: how many accept / ignore verdicts are on
/// file, and whether the weights they adjust are applied yet.
///
/// Every field is the engine's. `applied` in particular is not derived here
/// from `totalEvents >= minSamples`: the rule is bv's, and so is the number.
public struct TriageFeedback: Codable, Sendable, Hashable {
    public var enabled: Bool
    /// Whether the adjusted weights scored this ranking.
    public var applied: Bool
    /// Verdicts needed before the weights apply — bv's MinFeedbackSamples.
    public var minSamples: Int
    public var totalEvents: Int
    public var acceptedCount: Int
    public var ignoredCount: Int

    private enum CodingKeys: String, CodingKey {
        case enabled, applied
        case minSamples = "min_samples"
        case totalEvents = "total_events"
        case acceptedCount = "accepted_count"
        case ignoredCount = "ignored_count"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        enabled = try c.decodeIfPresent(Bool.self, forKey: .enabled) ?? false
        applied = try c.decodeIfPresent(Bool.self, forKey: .applied) ?? false
        minSamples = try c.decodeIfPresent(Int.self, forKey: .minSamples) ?? 0
        totalEvents = try c.decodeIfPresent(Int.self, forKey: .totalEvents) ?? 0
        acceptedCount = try c.decodeIfPresent(Int.self, forKey: .acceptedCount) ?? 0
        ignoredCount = try c.decodeIfPresent(Int.self, forKey: .ignoredCount) ?? 0
    }

    public init(
        enabled: Bool = false, applied: Bool = false, minSamples: Int = 0,
        totalEvents: Int = 0, acceptedCount: Int = 0, ignoredCount: Int = 0
    ) {
        self.enabled = enabled
        self.applied = applied
        self.minSamples = minSamples
        self.totalEvents = totalEvents
        self.acceptedCount = acceptedCount
        self.ignoredCount = ignoredCount
    }
}

/// A verdict on one triage recommendation.
public enum TriageVerdict: String, Codable, Sendable, Hashable {
    /// A good pick: bv's `--feedback-accept`.
    case accept
    /// Not now: bv's `--feedback-ignore`.
    case ignore
}

/// What the engine's feedback methods return: the state after the operation,
/// and bv's own message for the same flag.
public struct TriageFeedbackResult: Codable, Sendable, Hashable {
    public var feedback: TriageFeedback
    public var message: String
    /// The feedback.json read and, for a write, written.
    public var path: String

    private enum CodingKeys: String, CodingKey { case feedback, message, path }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        feedback =
            try c.decodeIfPresent(TriageFeedback.self, forKey: .feedback) ?? TriageFeedback()
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
    }
}
